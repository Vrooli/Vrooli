CREATE TABLE IF NOT EXISTS device_control_audits (
 id TEXT PRIMARY KEY, actor TEXT NOT NULL, device_id TEXT NOT NULL, transport TEXT NOT NULL DEFAULT '', causation_id TEXT NOT NULL DEFAULT '', lease_id TEXT NOT NULL,
 verb TEXT NOT NULL, outcome TEXT NOT NULL, created_at TEXT NOT NULL, redaction_verified INTEGER NOT NULL,
 operation_id TEXT NOT NULL DEFAULT '',
 details_json TEXT NOT NULL DEFAULT '',
 redaction_opted_out INTEGER NOT NULL DEFAULT 0, profile_id TEXT NOT NULL DEFAULT '',
 interactive INTEGER NOT NULL DEFAULT 0, evidence_backed INTEGER NOT NULL DEFAULT 0,
 method TEXT NOT NULL DEFAULT '', attempts INTEGER NOT NULL DEFAULT 0,
 provider_state TEXT NOT NULL DEFAULT '', before_lock_state TEXT NOT NULL DEFAULT '',
 after_lock_state TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS device_control_transport_profiles (
 device_id TEXT NOT NULL, serial TEXT NOT NULL, strategy_id TEXT NOT NULL,
 transport TEXT NOT NULL, endpoint TEXT NOT NULL, updated_at TEXT NOT NULL,
 profile_json TEXT NOT NULL DEFAULT '',
 selected INTEGER NOT NULL DEFAULT 0 CHECK(selected IN (0, 1)),
 PRIMARY KEY (device_id, strategy_id, transport)
);

CREATE TABLE IF NOT EXISTS device_control_identity_claims (
 device_id TEXT NOT NULL, kind TEXT NOT NULL, value TEXT NOT NULL,
 strategy_id TEXT NOT NULL, evidence TEXT NOT NULL,
 PRIMARY KEY (device_id, kind, value)
);

CREATE TABLE IF NOT EXISTS device_control_identity_merges (
 canonical_id TEXT NOT NULL, member_id TEXT NOT NULL,
 claim_kind TEXT NOT NULL, claim_value TEXT NOT NULL,
 claim_strategy_id TEXT NOT NULL, claim_evidence TEXT NOT NULL,
 canonical_snapshot TEXT NOT NULL, member_snapshot TEXT NOT NULL,
 merged_at TEXT NOT NULL,
 PRIMARY KEY (canonical_id, member_id)
);

CREATE TABLE IF NOT EXISTS device_control_identity_aliases (
 canonical_id TEXT NOT NULL, alias_id TEXT NOT NULL,
 created_at TEXT NOT NULL,
 PRIMARY KEY (canonical_id, alias_id)
);

CREATE TABLE IF NOT EXISTS device_control_command_receipts (
 device_id TEXT NOT NULL, transport TEXT NOT NULL, idempotency_key TEXT NOT NULL,
 step_kind TEXT NOT NULL, run_id TEXT NOT NULL, outcome TEXT NOT NULL,
 created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
 PRIMARY KEY (device_id, transport, idempotency_key)
);

CREATE TABLE IF NOT EXISTS device_control_webview_attachments (
 attachment_id TEXT PRIMARY KEY, device_id TEXT NOT NULL, actor TEXT NOT NULL,
 lease_id TEXT NOT NULL, transport TEXT NOT NULL, strategy_id TEXT NOT NULL,
 serial TEXT NOT NULL DEFAULT '', phase TEXT NOT NULL DEFAULT 'active',
 endpoint_json TEXT NOT NULL, created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS device_control_sessions (
 id TEXT PRIMARY KEY, device_id TEXT NOT NULL, actor TEXT NOT NULL,
 state TEXT NOT NULL, lease_digest TEXT NOT NULL DEFAULT '', kill_reason TEXT NOT NULL DEFAULT '',
 expires_at TEXT NOT NULL, created_at TEXT NOT NULL, observation_only INTEGER NOT NULL DEFAULT 0,
 bridge_device_id TEXT NOT NULL DEFAULT '', bridge_host_id TEXT NOT NULL DEFAULT '',
 bridge_kind TEXT NOT NULL DEFAULT '', bridge_serial TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS device_control_sessions_device ON device_control_sessions(device_id,state);
CREATE INDEX IF NOT EXISTS device_control_held_sessions ON device_control_sessions(expires_at) WHERE state='held';

CREATE TABLE IF NOT EXISTS device_control_agent_sessions (
 id TEXT PRIMARY KEY, owner TEXT NOT NULL, device_id TEXT NOT NULL,
 state TEXT NOT NULL, revision INTEGER NOT NULL,
 session_json TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS device_control_agent_sessions_owner ON device_control_agent_sessions(owner, updated_at DESC);

CREATE TABLE IF NOT EXISTS device_control_routed_guests (
 reach_id TEXT PRIMARY KEY, node_id TEXT NOT NULL, actor TEXT NOT NULL,
 device_serial TEXT NOT NULL, device_name TEXT NOT NULL, device_model TEXT NOT NULL DEFAULT '',
 owner TEXT NOT NULL, pool_key TEXT NOT NULL DEFAULT '',
 studio INTEGER NOT NULL DEFAULT 0 CHECK(studio IN (0, 1)),
 expires_at TEXT NOT NULL, binding_json TEXT NOT NULL DEFAULT '',
 plan_json TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS device_control_routed_guests_pool ON device_control_routed_guests(owner,pool_key) WHERE pool_key<>'';
