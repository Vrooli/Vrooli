CREATE TABLE IF NOT EXISTS workspace_target_actors (
    owner_key TEXT NOT NULL,
    provider TEXT NOT NULL CHECK (provider IN ('browser', 'device')),
    target_id TEXT NOT NULL,
    run_id TEXT NOT NULL,
    session_id TEXT NOT NULL,
    PRIMARY KEY (owner_key, provider, target_id, run_id)
);

CREATE TABLE IF NOT EXISTS workspace_conversation_targets (
    owner_key TEXT NOT NULL,
    session_id TEXT NOT NULL,
    provider TEXT NOT NULL CHECK (provider IN ('browser', 'device')),
    target_id TEXT NOT NULL,
    PRIMARY KEY (owner_key, session_id)
);

CREATE INDEX IF NOT EXISTS workspace_conversation_targets_by_target
    ON workspace_conversation_targets (owner_key, provider, target_id, session_id);
