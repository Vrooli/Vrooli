CREATE TABLE IF NOT EXISTS ai_batch_deliveries (
    operation_id TEXT PRIMARY KEY,
    account_id TEXT NOT NULL,
    actor_id TEXT NOT NULL,
    app_key TEXT NOT NULL,
    feature_id TEXT NOT NULL,
    input_sha256 TEXT NOT NULL,
    meter_version TEXT NOT NULL,
    units_per_credit BIGINT NOT NULL CHECK (units_per_credit > 0),
    units BIGINT NOT NULL CHECK (units > 0),
    reserved_credits BIGINT NOT NULL CHECK (reserved_credits > 0),
    max_cost_micros BIGINT NOT NULL CHECK (max_cost_micros > 0),
    phase TEXT NOT NULL CHECK (phase IN ('queued', 'running', 'ready', 'acking', 'delivered', 'releasing', 'released')),
    processed_units BIGINT NOT NULL DEFAULT 0,
    provider_receipt_id TEXT NOT NULL DEFAULT '',
    settlement_model TEXT NOT NULL DEFAULT '',
    settlement_provider TEXT NOT NULL DEFAULT '',
    settlement_cost_micros BIGINT NOT NULL DEFAULT 0,
    acknowledged_at TIMESTAMPTZ,
    recovery_attempted_at TIMESTAMPTZ,
    recovery_claim_until TIMESTAMPTZ,
    result_json TEXT NOT NULL DEFAULT '',
    expires_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS ai_batch_deliveries_expiry ON ai_batch_deliveries(expires_at)
WHERE phase NOT IN ('released', 'delivered') OR result_json <> '';
CREATE INDEX IF NOT EXISTS ai_batch_deliveries_pending_recovery ON ai_batch_deliveries(recovery_attempted_at, operation_id)
WHERE phase IN ('acking', 'releasing');

CREATE TABLE IF NOT EXISTS ai_batch_pre_admission_cancellations (
    operation_id TEXT NOT NULL,
    account_id TEXT NOT NULL,
    actor_id TEXT NOT NULL,
    app_key TEXT NOT NULL,
    feature_id TEXT NOT NULL,
    livemode BOOLEAN NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (operation_id, account_id, actor_id, app_key, feature_id, livemode)
);
CREATE INDEX IF NOT EXISTS ai_batch_pre_admission_cancellations_expiry
ON ai_batch_pre_admission_cancellations(livemode, expires_at);
