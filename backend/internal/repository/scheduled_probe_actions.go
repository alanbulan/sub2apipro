package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// Serialize with plan edits and other probes of this account. Only the worker
// that changes an active account to inactive may enqueue a notification.
func (r *scheduledTestPlanRepository) DisableForDegradedProbe(ctx context.Context, plan *service.ScheduledTestPlan, result *service.ScheduledTestResult) (int64, error) {
	if result.Status != "failed" || result.ErrorMessage != "state_degraded" {
		return 0, nil
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var target string
	err = tx.QueryRowContext(ctx, `
		SELECT COALESCE(pelican_config->>'degraded_webhook_url','') FROM scheduled_test_plans
		WHERE id = $1 AND account_id = $2 AND updated_at = $3 AND enabled
		  AND pelican_config->>'question_kind' = 'state_probe'
		  AND pelican_config->>'disable_on_degraded' = 'true'
		FOR UPDATE`, plan.ID, plan.AccountID, plan.UpdatedAt).Scan(&target)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil // Edited, paused or deleted while the probe was in flight.
	}
	if err != nil {
		return 0, err
	}
	var accountID int64
	err = tx.QueryRowContext(ctx, `
		UPDATE accounts SET status = 'inactive', schedulable = FALSE, updated_at = NOW()
		WHERE id = $1 AND deleted_at IS NULL AND status = 'active'
		  AND platform = 'openai' AND type IN ('oauth','setup-token')
		RETURNING id`, plan.AccountID).Scan(&accountID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if err := enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountChanged, &accountID, nil, nil); err != nil {
		return 0, err
	}
	result.PlanID = plan.ID
	saved, err := insertScheduledResult(ctx, tx, result)
	if err != nil {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO scheduled_probe_actions (result_id, delivery_status, webhook_url)
		VALUES ($1, CASE WHEN $2::text = '' THEN 'disabled' ELSE 'pending' END, NULLIF($2, ''))`, saved.ID, target)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	// Immediately invalidate sticky and in-process snapshots. The scheduler outbox
	// also refreshes affected groups if Redis is temporarily unavailable.
	if r.cache != nil {
		cacheCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		if err := r.cache.DeleteAccount(cacheCtx, accountID); err != nil {
			logger.LegacyPrintf("repository.scheduled_probe", "account=%d snapshot invalidation failed: %v", accountID, err)
		}
	}
	return saved.ID, nil
}

const probeWebhookAttemptLimit = 3

// A lease lets the next tick resume after a restart. The result ID is also the
// receiver's idempotency key if the server stops after sending the POST.
func (r *scheduledTestPlanRepository) ClaimProbeWebhook(ctx context.Context, resultID int64) (*service.ProbeWebhook, error) {
	event := &service.ProbeWebhook{}
	// An expired final lease means the last delivery could not be confirmed.
	// Retire it even if that worker exited before writing its receipt.
	err := r.db.QueryRowContext(ctx, `
		WITH expired AS (
			UPDATE scheduled_probe_actions SET delivery_status = 'failed', webhook_url = NULL
			WHERE delivery_status = 'pending' AND next_attempt_at <= NOW() AND attempts >= $2
			  AND ($1::bigint = 0 OR result_id = $1)
		), due AS (
			SELECT result_id FROM scheduled_probe_actions
			WHERE delivery_status = 'pending' AND next_attempt_at <= NOW() AND attempts < $2
			  AND ($1::bigint = 0 OR result_id = $1)
			ORDER BY next_attempt_at, result_id LIMIT 1 FOR UPDATE SKIP LOCKED
		)
		UPDATE scheduled_probe_actions a SET attempts = a.attempts + 1, next_attempt_at = NOW() + interval '45 seconds'
		FROM due JOIN scheduled_test_results r ON r.id = due.result_id JOIN scheduled_test_plans p ON p.id = r.plan_id
		WHERE a.result_id = due.result_id
		RETURNING a.result_id, p.id, p.account_id, r.finished_at, a.webhook_url, a.attempts`, resultID, probeWebhookAttemptLimit).
		Scan(&event.ResultID, &event.PlanID, &event.AccountID, &event.DetectedAt, &event.URL, &event.Attempt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return event, err
}

func (r *scheduledTestPlanRepository) FinishProbeWebhook(ctx context.Context, event *service.ProbeWebhook, sent bool) error {
	status := "pending"
	if sent {
		status = "sent"
	} else if event.Attempt >= probeWebhookAttemptLimit {
		status = "failed"
	}
	_, err := r.db.ExecContext(ctx, `
		UPDATE scheduled_probe_actions SET delivery_status = $3,
		    webhook_url = CASE WHEN $3 = 'pending' THEN webhook_url END,
		    next_attempt_at = NOW() + interval '1 minute'
		WHERE result_id = $1 AND attempts = $2 AND delivery_status = 'pending'`, event.ResultID, event.Attempt, status)
	return err
}
