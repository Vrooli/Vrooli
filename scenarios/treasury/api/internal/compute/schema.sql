-- What a person lets one agent spend on rented computers, and what the agent
-- reported. No other part of Treasury reads these tables, so nothing in them can
-- reach a wallet or a payment rail.
CREATE TABLE IF NOT EXISTS compute_allowances (
    agent_profile TEXT PRIMARY KEY CHECK (length(trim(agent_profile)) > 0),
    enabled INTEGER NOT NULL,
    weekly_minor INTEGER NOT NULL CHECK (weekly_minor >= 0),
    ask_above_minor INTEGER NOT NULL CHECK (ask_above_minor >= 0),
    currency TEXT NOT NULL,
    set_by TEXT NOT NULL,
    updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS compute_spends (
    id TEXT PRIMARY KEY,
    agent_profile TEXT NOT NULL,
    agent_run_id TEXT NOT NULL,
    amount_minor INTEGER NOT NULL CHECK (amount_minor > 0),
    currency TEXT NOT NULL,
    provider TEXT NOT NULL,
    review_digest TEXT NOT NULL,
    summary TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('approved','pending','declined','expired')),
    resolver TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_compute_spends_profile ON compute_spends(agent_profile, created_at);

-- What Compute Manager said for good about one review: what it cost, or that it
-- was never used. A row is written once. Its spends count no more than this,
-- and its digest buys nothing again.
CREATE TABLE IF NOT EXISTS compute_spend_costs (
    review_digest TEXT PRIMARY KEY,
    currency TEXT NOT NULL,
    state TEXT NOT NULL CHECK (state IN ('final','unused')),
    cost_minor INTEGER NOT NULL CHECK (cost_minor >= 0),
    settled_at INTEGER NOT NULL
);
