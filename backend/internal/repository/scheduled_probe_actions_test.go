package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestCanonicalMigrationScheduledProbeActions(t *testing.T) {
	dsn := os.Getenv("CANONICAL_UPGRADE_DSN")
	if dsn == "" {
		t.Skip("isolated Actions PostgreSQL required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	admin, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer func() { _ = admin.Close() }()
	name := fmt.Sprintf("probe_actions_%d", time.Now().UnixNano())
	_, err = admin.ExecContext(ctx, "CREATE DATABASE "+name)
	require.NoError(t, err)
	defer func() { _, _ = admin.Exec("DROP DATABASE " + name + " WITH (FORCE)") }()
	u, err := url.Parse(dsn)
	require.NoError(t, err)
	u.Path = "/" + name
	db, err := sql.Open("postgres", u.String())
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	require.NoError(t, ApplyMigrations(ctx, db))
	_, err = db.ExecContext(ctx, `INSERT INTO accounts(id,name,platform,type,status,schedulable,credentials) VALUES
		(1,'owner','openai','oauth','active',true,'{}'),(2,'other','openai','oauth','active',true,'{}')`)
	require.NoError(t, err)
	plans := &scheduledTestPlanRepository{db: db}
	results := &scheduledTestResultRepository{db: db}
	now := time.Now().UTC()
	const target = "https://notify.example.org/hook?token=private"
	plan, err := plans.Create(ctx, &service.ScheduledTestPlan{
		AccountID: 1, ModelID: "fixture", Enabled: true, CronExpression: "@every 7m", MaxResults: 10, NextRunAt: &now,
		PelicanConfig:     &service.PelicanTestConfig{QuestionKind: "state_probe", ParallelCount: 1},
		DisableOnDegraded: true, DegradedWebhookURL: target,
	})
	require.NoError(t, err)
	require.True(t, plan.DegradedWebhookConfigured)
	require.Equal(t, target, plan.DegradedWebhookURL)
	encoded, err := json.Marshal(plan)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "private")
	result := service.ScheduledTestResult{Status: "failed", ErrorMessage: "state_degraded", StartedAt: now, FinishedAt: now, PelicanConfig: plan.PelicanConfig}
	paused := *plan
	paused.Enabled = false
	updated, err := plans.Update(ctx, &paused)
	require.NoError(t, err)
	id, err := plans.DisableForDegradedProbe(ctx, plan, &result)
	require.NoError(t, err)
	require.Zero(t, id, "a paused plan cannot disable an account")
	updated.Enabled = true
	plan, err = plans.Update(ctx, updated)
	require.NoError(t, err)
	claimed, err := plans.ClaimRun(ctx, plan.ID, now.Add(time.Second), now.Add(10*time.Minute))
	require.NoError(t, err)
	require.True(t, claimed)

	type outcome struct {
		id  int64
		err error
	}
	winners := make(chan outcome, 2)
	for range 2 {
		go func(copy service.ScheduledTestResult) {
			id, err := plans.DisableForDegradedProbe(ctx, plan, &copy)
			winners <- outcome{id, err}
		}(result)
	}
	first, second := <-winners, <-winners
	require.NoError(t, first.err)
	require.NoError(t, second.err)
	require.NotEqual(t, first.id == 0, second.id == 0)
	id = first.id + second.id
	require.NoError(t, plans.UpdateAfterRun(ctx, plan.ID, now, now.Add(7*time.Minute), plan.UpdatedAt))
	var statuses string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT string_agg(status || '/' || schedulable::text, ',' ORDER BY id) FROM accounts WHERE id IN (1,2)`).Scan(&statuses))
	require.Equal(t, "inactive/false,active/true", statuses)
	due, err := plans.ListDue(ctx, now.Add(time.Hour))
	require.NoError(t, err)
	require.Empty(t, due)
	for attempt := 1; attempt <= 3; attempt++ {
		event, err := plans.ClaimProbeWebhook(ctx, 0)
		require.NoError(t, err)
		require.NotNil(t, event)
		require.Equal(t, target, event.URL)
		require.Equal(t, id, event.ResultID)
		require.Equal(t, attempt, event.Attempt)
		other, err := plans.ClaimProbeWebhook(ctx, id)
		require.NoError(t, err)
		require.Nil(t, other)
		require.NoError(t, plans.FinishProbeWebhook(ctx, event, false))
		_, err = db.ExecContext(ctx, "UPDATE scheduled_probe_actions SET next_attempt_at = NOW() WHERE result_id = $1", id)
		require.NoError(t, err)
	}
	remaining, err := plans.ClaimProbeWebhook(ctx, 0)
	require.NoError(t, err)
	require.Nil(t, remaining)
	rows, err := results.ListByPlanID(ctx, plan.ID, 10, false)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "failed", rows[0].DegradedAction)
	var secretRetained bool
	require.NoError(t, db.QueryRowContext(ctx, `SELECT webhook_url IS NOT NULL OR pelican_config::text LIKE '%private%'
		FROM scheduled_probe_actions JOIN scheduled_test_results ON id = result_id WHERE id = $1`, id).Scan(&secretRetained))
	require.False(t, secretRetained)

	// Reproduce a process exit between the last POST and the database receipt.
	_, err = db.ExecContext(ctx, `UPDATE scheduled_probe_actions SET delivery_status='pending',
		webhook_url=$2, next_attempt_at=NOW() WHERE result_id=$1`, id, target)
	require.NoError(t, err)
	remaining, err = plans.ClaimProbeWebhook(ctx, 0)
	require.NoError(t, err)
	require.Nil(t, remaining, "an expired final lease must not cause a fourth POST")
	var retired bool
	require.NoError(t, db.QueryRowContext(ctx, `SELECT webhook_url IS NULL AND delivery_status='failed'
		FROM scheduled_probe_actions WHERE result_id=$1`, id).Scan(&retired))
	require.True(t, retired)
}
