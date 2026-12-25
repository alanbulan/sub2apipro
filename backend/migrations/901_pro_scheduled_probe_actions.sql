-- One receipt per account transition. The URL is only needed while delivery is pending.
CREATE TABLE IF NOT EXISTS scheduled_probe_actions (
    result_id BIGINT PRIMARY KEY REFERENCES scheduled_test_results(id) ON DELETE CASCADE,
    delivery_status TEXT NOT NULL CHECK (delivery_status IN ('disabled', 'pending', 'sent', 'failed')),
    webhook_url TEXT,
    attempts INTEGER NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_scheduled_probe_actions_due
    ON scheduled_probe_actions(next_attempt_at) WHERE delivery_status = 'pending';
