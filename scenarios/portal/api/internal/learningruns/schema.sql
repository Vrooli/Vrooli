CREATE TABLE IF NOT EXISTS portal_learning_runs (
    id TEXT PRIMARY KEY,
    actor TEXT NOT NULL,
    request_id TEXT NOT NULL,
    intent_digest TEXT NOT NULL,
    intent_json TEXT NOT NULL,
    status TEXT NOT NULL,
    program_id TEXT NOT NULL DEFAULT '',
    program_digest TEXT NOT NULL DEFAULT '',
    comparison_digest TEXT NOT NULL DEFAULT '',
    report_json TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    UNIQUE(actor, request_id)
);
CREATE INDEX IF NOT EXISTS idx_portal_learning_runs_actor_created
    ON portal_learning_runs(actor, created_at DESC);
