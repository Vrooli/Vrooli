CREATE TABLE IF NOT EXISTS pm_vaults (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    name TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'locked',
    key_version INTEGER NOT NULL DEFAULT 1,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(workspace_id, name)
);

CREATE TABLE IF NOT EXISTS pm_workspace_enrollments (
    workspace_id TEXT PRIMARY KEY,
    status TEXT NOT NULL DEFAULT 'enrolled',
    enrolled_by TEXT NOT NULL,
    enrolled_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS pm_workspace_members (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    principal_id TEXT NOT NULL,
    role TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'active',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    revoked_at TIMESTAMP,
    UNIQUE(workspace_id, principal_id)
);

CREATE TABLE IF NOT EXISTS pm_owner_tokens (
    token_digest TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    principal_id TEXT NOT NULL,
    role TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'active',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    revoked_at TIMESTAMP
);

CREATE TABLE IF NOT EXISTS pm_machine_principals (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    machine_id TEXT NOT NULL,
    label TEXT NOT NULL,
    token_digest TEXT NOT NULL UNIQUE,
    status TEXT NOT NULL DEFAULT 'active',
    created_by TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    revoked_at TIMESTAMP,
    UNIQUE(workspace_id, machine_id)
);

CREATE INDEX IF NOT EXISTS pm_machine_principals_workspace_idx
    ON pm_machine_principals(workspace_id, status);

CREATE TABLE IF NOT EXISTS pm_native_host_enrollments (
    workspace_id TEXT NOT NULL,
    extension_id TEXT NOT NULL,
    origin TEXT NOT NULL,
    enrolled_by TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'active',
    enrolled_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    revoked_at TIMESTAMP,
    PRIMARY KEY (workspace_id, extension_id)
);

CREATE INDEX IF NOT EXISTS pm_native_host_enrollments_origin_idx
    ON pm_native_host_enrollments(workspace_id, origin, status);

-- One row per agent: a "planet". Runs come and go; a planet stays. It is keyed
-- by what a run's signed identity token says about the worker -- the tool and
-- the project (the line of work its conversation belongs to) -- so later runs
-- of the same tool on the same project join the planet it already has. Grants
-- and asks point at the planet, so access outlives a single run.
CREATE TABLE IF NOT EXISTS pm_planets (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    tool TEXT NOT NULL,
    project TEXT NOT NULL DEFAULT '',
    principal_id TEXT NOT NULL,
    name TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'new',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    confirmed_at TIMESTAMP,
    stopped_at TIMESTAMP,
    UNIQUE(workspace_id, tool, project)
);

CREATE INDEX IF NOT EXISTS pm_planets_workspace_idx
    ON pm_planets(workspace_id, status);

CREATE TABLE IF NOT EXISTS pm_items (
    id TEXT PRIMARY KEY,
    vault_id TEXT NOT NULL REFERENCES pm_vaults(id) ON DELETE CASCADE,
    workspace_id TEXT NOT NULL,
    item_type TEXT NOT NULL,
    name TEXT NOT NULL,
    username TEXT,
    uri TEXT,
    folder TEXT,
    tags TEXT NOT NULL DEFAULT '[]',
    favorite BOOLEAN NOT NULL DEFAULT FALSE,
    trashed BOOLEAN NOT NULL DEFAULT FALSE,
    -- The dial on every login: only_me (default) | some_agents | every_agent.
    -- Everything starts at only_me, so an agent is told no such login exists
    -- until the owner shares it.
    who TEXT NOT NULL DEFAULT 'only_me',
    -- A login that can send, publish, delete or buy for you, or is a main
    -- email, bank or card. It may never be handed to every agent.
    acts_for_you BOOLEAN NOT NULL DEFAULT FALSE,
    password_changed_at TIMESTAMP,
    version INTEGER NOT NULL DEFAULT 1,
    encrypted_payload TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS pm_items_vault_idx ON pm_items(vault_id, trashed, updated_at);
CREATE INDEX IF NOT EXISTS pm_items_workspace_idx ON pm_items(workspace_id, name);

CREATE TABLE IF NOT EXISTS pm_idempotency (
    workspace_id TEXT NOT NULL,
    idempotency_key TEXT NOT NULL,
    item_id TEXT NOT NULL REFERENCES pm_items(id) ON DELETE CASCADE,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (workspace_id, idempotency_key)
);

CREATE TABLE IF NOT EXISTS pm_item_history (
    id TEXT PRIMARY KEY,
    item_id TEXT NOT NULL REFERENCES pm_items(id) ON DELETE CASCADE,
    version INTEGER NOT NULL,
    encrypted_payload TEXT NOT NULL,
    changed_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    changed_by TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS pm_grants (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    vault_id TEXT NOT NULL,
    item_id TEXT,
    parent_grant_id TEXT,
    principal_type TEXT NOT NULL,
    principal_id TEXT NOT NULL,
    selector_mode TEXT NOT NULL DEFAULT 'current_snapshot',
    members TEXT NOT NULL DEFAULT '[]',
    operations TEXT NOT NULL DEFAULT '[]',
    target TEXT,
    expires_at TIMESTAMP,
    status TEXT NOT NULL DEFAULT 'active',
    one_use BOOLEAN NOT NULL DEFAULT FALSE,
    use_count INTEGER NOT NULL DEFAULT 0,
    -- A rolling grant is the design's "Always": it has no fixed end, but it
    -- lapses after 30 quiet days, so every protected use rolls the window
    -- forward. It replaces the old "permanent" grant, which lasted 100 years.
    rolling BOOLEAN NOT NULL DEFAULT FALSE,
    created_by TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS pm_access_requests (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    grant_id TEXT REFERENCES pm_grants(id) ON DELETE CASCADE,
    item_id TEXT NOT NULL,
    operation TEXT NOT NULL,
    request_digest TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending',
    requested_by TEXT NOT NULL,
    kind TEXT NOT NULL DEFAULT 'job',
    origin TEXT NOT NULL DEFAULT '',
    username TEXT NOT NULL DEFAULT '',
    sensitive_action TEXT NOT NULL DEFAULT '',
    refused_id TEXT NOT NULL DEFAULT '',
    replaces_id TEXT,
    reason TEXT,
    -- "How long: Always": a yes creates rolling grants that lapse only after
    -- 30 quiet days, instead of grants that expire with the ask.
    rolling BOOLEAN NOT NULL DEFAULT FALSE,
    decided_by TEXT,
    decision_reason TEXT,
    expires_at TIMESTAMP NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    decided_at TIMESTAMP
);

CREATE TABLE IF NOT EXISTS pm_access_request_idempotency (
    workspace_id TEXT NOT NULL,
    requester_id TEXT NOT NULL,
    idempotency_key TEXT NOT NULL,
    request_id TEXT NOT NULL REFERENCES pm_access_requests(id) ON DELETE CASCADE,
    request_digest TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (workspace_id, requester_id, idempotency_key)
);

CREATE INDEX IF NOT EXISTS pm_access_request_idempotency_request_idx
    ON pm_access_request_idempotency (request_id);

-- One row per place a job asked for. A request lists its places here so one yes
-- can cover a whole job; the request digest covers the ordered list, so a change
-- to any place voids the yes.
CREATE TABLE IF NOT EXISTS pm_access_request_items (
    request_id TEXT NOT NULL REFERENCES pm_access_requests(id) ON DELETE CASCADE,
    position INTEGER NOT NULL,
    item_id TEXT NOT NULL,
    operation TEXT NOT NULL,
    item_revision INTEGER NOT NULL DEFAULT 0,
    sensitive BOOLEAN NOT NULL DEFAULT FALSE,
    grant_id TEXT,
    PRIMARY KEY (request_id, position)
);

CREATE TABLE IF NOT EXISTS pm_assurance_tokens (
    digest TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    actor_id TEXT NOT NULL,
    operation TEXT NOT NULL,
    request_digest TEXT NOT NULL,
    expires_at TIMESTAMP NOT NULL,
    consumed_at TIMESTAMP
);

CREATE TABLE IF NOT EXISTS pm_audit_events (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    actor_id TEXT NOT NULL,
    action TEXT NOT NULL,
	item_id TEXT,
	request_id TEXT,
	correlation_id TEXT NOT NULL DEFAULT '',
	event_key TEXT NOT NULL DEFAULT '',
	outcome TEXT NOT NULL,
	decision TEXT NOT NULL DEFAULT '',
	destination TEXT NOT NULL DEFAULT '',
	detail TEXT,
	integrity_hash TEXT NOT NULL DEFAULT '',
	integrity_status TEXT NOT NULL DEFAULT 'unknown',
	created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS pm_broker_sessions (
    id TEXT PRIMARY KEY,
    token_digest TEXT NOT NULL UNIQUE,
    workspace_id TEXT NOT NULL,
    actor_id TEXT NOT NULL,
    run_id TEXT NOT NULL DEFAULT '',
    grant_id TEXT NOT NULL,
    item_id TEXT NOT NULL,
    target_origin TEXT NOT NULL,
    resolved_ips TEXT NOT NULL DEFAULT '',
    expires_at TIMESTAMP NOT NULL,
    status TEXT NOT NULL DEFAULT 'active',
    one_use BOOLEAN NOT NULL DEFAULT FALSE,
    use_count INTEGER NOT NULL DEFAULT 0,
    recovery_epoch INTEGER NOT NULL DEFAULT 1,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS pm_recovery_state (
    workspace_id TEXT PRIMARY KEY,
    epoch INTEGER NOT NULL DEFAULT 1,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS pm_export_handles (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    vault_id TEXT NOT NULL,
    format TEXT NOT NULL,
    capability_digest TEXT NOT NULL,
    encrypted_payload TEXT NOT NULL,
    expires_at TIMESTAMP NOT NULL,
    used_at TIMESTAMP
);

CREATE TABLE IF NOT EXISTS pm_sources (
    id TEXT PRIMARY KEY,
    workspace_id TEXT NOT NULL,
    kind TEXT NOT NULL,
    label TEXT NOT NULL,
    endpoint TEXT,
    bootstrap_ref TEXT,
    capabilities TEXT NOT NULL DEFAULT '{}',
    status TEXT NOT NULL DEFAULT 'unverified',
    last_error TEXT,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS pm_source_bindings (
    item_id TEXT PRIMARY KEY REFERENCES pm_items(id) ON DELETE CASCADE,
    source_id TEXT NOT NULL REFERENCES pm_sources(id) ON DELETE RESTRICT,
    external_ref TEXT NOT NULL,
    source_revision TEXT,
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(source_id, external_ref)
);

-- Pending candidates stay out of ordinary item reads, exports and history.
-- The current version and this row are swapped in one transaction only
-- after a successful independent sign-in.
CREATE TABLE IF NOT EXISTS pm_password_rotations (
    item_id TEXT PRIMARY KEY REFERENCES pm_items(id) ON DELETE CASCADE,
    receipt_id TEXT NOT NULL UNIQUE,
    revision INTEGER NOT NULL,
    status TEXT NOT NULL,
    encrypted_candidate TEXT NOT NULL
);

-- All values are integer millionths of a US dollar. Repricing a call must
-- not reset today's spend. The broker reserves before transmitting.
CREATE TABLE IF NOT EXISTS pm_key_limits (
    workspace_id TEXT NOT NULL,
    item_id TEXT NOT NULL REFERENCES pm_items(id) ON DELETE CASCADE,
    daily_limit BIGINT NOT NULL CHECK (daily_limit >= 0),
    max_cost BIGINT NOT NULL CHECK (max_cost >= 0),
    day_utc TEXT NOT NULL,
    reserved BIGINT NOT NULL CHECK (reserved >= 0),
    PRIMARY KEY (workspace_id, item_id)
);

CREATE TABLE IF NOT EXISTS pm_agent_rules (
    workspace_id TEXT NOT NULL,
    agent_id TEXT NOT NULL,
    item_id TEXT NOT NULL,
    mode TEXT NOT NULL CHECK(mode IN ('ask_first','never','always')),
    expires_unix BIGINT NOT NULL DEFAULT 0,
    PRIMARY KEY(workspace_id, agent_id, item_id)
);

-- One serialization point per workspace for rule changes and job issuance.
CREATE TABLE IF NOT EXISTS pm_agent_policy (
    workspace_id TEXT PRIMARY KEY,
    generation BIGINT NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS pm_provider_receipts (
    source_id TEXT NOT NULL REFERENCES pm_items(id) ON DELETE CASCADE,
    revision INTEGER NOT NULL,
    action TEXT NOT NULL,
    receipt_id TEXT NOT NULL UNIQUE,
    status TEXT NOT NULL,
    result_id TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (source_id,revision,action)
);

-- A human step never grants access to a credential. A transaction reference
-- may be consumed at most once in the workspace, even across two asks.
CREATE TABLE IF NOT EXISTS pm_job_steps (
    request_id TEXT PRIMARY KEY REFERENCES pm_access_requests(id) ON DELETE CASCADE,
    workspace_id TEXT NOT NULL,
    session_id TEXT NOT NULL DEFAULT '',
    proposal TEXT NOT NULL DEFAULT '',
    result TEXT NOT NULL DEFAULT '',
    consumed_reference TEXT,
    UNIQUE(workspace_id, consumed_reference)
);
