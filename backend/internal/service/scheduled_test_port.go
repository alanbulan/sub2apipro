package service

import (
	"context"
	"time"
)

// PelicanTestConfig contains only IQ inputs. Operational policy is intentionally absent.
type PelicanTestConfig struct {
	RuleName        string `json:"rule_name,omitempty"`
	QuestionKind    string `json:"question_kind,omitempty"`
	Prompt          string `json:"prompt"`
	ReasoningEffort string `json:"reasoning_effort"`
	ParallelCount   int    `json:"parallel_count"`
	ModelID         string `json:"model_id,omitempty"`
}

// ScheduledTestPlan represents a scheduled test plan domain model.
type ScheduledTestPlan struct {
	DisableOnDegraded         bool               `json:"disable_on_degraded"`
	DegradedWebhookURL        string             `json:"-"`
	DegradedWebhookConfigured bool               `json:"degraded_webhook_configured"`
	PelicanConfig             *PelicanTestConfig `json:"pelican_config,omitempty"`
	ID                        int64              `json:"id"`
	AccountID                 int64              `json:"account_id"`
	ModelID                   string             `json:"model_id"`
	CronExpression            string             `json:"cron_expression"`
	Enabled                   bool               `json:"enabled"`
	MaxResults                int                `json:"max_results"`
	AutoRecover               bool               `json:"auto_recover"`
	LastRunAt                 *time.Time         `json:"last_run_at"`
	NextRunAt                 *time.Time         `json:"next_run_at"`
	CreatedAt                 time.Time          `json:"created_at"`
	UpdatedAt                 time.Time          `json:"updated_at"`
}

// ScheduledTestResult represents a single test execution result.
type ScheduledTestResult struct {
	DegradedAction string             `json:"degraded_action,omitempty"`
	PelicanConfig  *PelicanTestConfig `json:"pelican_config,omitempty"`
	ID             int64              `json:"id"`
	PlanID         int64              `json:"plan_id"`
	Status         string             `json:"status"`
	ResponseText   string             `json:"response_text"`
	ErrorMessage   string             `json:"error_message"`
	LatencyMs      int64              `json:"latency_ms"`
	StartedAt      time.Time          `json:"started_at"`
	FinishedAt     time.Time          `json:"finished_at"`
	CreatedAt      time.Time          `json:"created_at"`
}

// ScheduledTestPlanRepository defines the data access interface for test plans.
type ScheduledTestPlanRepository interface {
	DisableForDegradedProbe(ctx context.Context, plan *ScheduledTestPlan, result *ScheduledTestResult) (int64, error)
	ClaimProbeWebhook(ctx context.Context, resultID int64) (*ProbeWebhook, error)
	FinishProbeWebhook(ctx context.Context, event *ProbeWebhook, sent bool) error
	Create(ctx context.Context, plan *ScheduledTestPlan) (*ScheduledTestPlan, error)
	GetByID(ctx context.Context, id int64) (*ScheduledTestPlan, error)
	ListByAccountID(ctx context.Context, accountID int64) ([]*ScheduledTestPlan, error)
	ListDue(ctx context.Context, now time.Time) ([]*ScheduledTestPlan, error)
	Update(ctx context.Context, plan *ScheduledTestPlan) (*ScheduledTestPlan, error)
	Delete(ctx context.Context, id int64) error
	UpdateAfterRun(ctx context.Context, id int64, lastRunAt time.Time, nextRunAt time.Time, startedVersion ...time.Time) error
}

// PelicanHistoryResult contains only the account name needed by the IQ record cards.
type PelicanHistoryResult struct {
	ScheduledTestResult
	AccountID   int64  `json:"account_id"`
	AccountName string `json:"account_name"`
}
type PelicanHistoryPage struct {
	Items      []*PelicanHistoryResult `json:"items"`
	NextCursor int64                   `json:"next_cursor"`
}

// ScheduledTestResultRepository defines the data access interface for test results.
type ScheduledTestResultRepository interface {
	GetResult(ctx context.Context, planID, resultID int64) (*ScheduledTestResult, error)
	ListPelicanHistory(ctx context.Context, beforeID int64, limit int, accountID int64) ([]*PelicanHistoryResult, error)
	Create(ctx context.Context, result *ScheduledTestResult) (*ScheduledTestResult, error)
	ListByPlanID(ctx context.Context, planID int64, limit int, includeContent ...bool) ([]*ScheduledTestResult, error)
	PruneOldResults(ctx context.Context, planID int64, keepCount int) error
}
