CREATE TABLE IF NOT EXISTS instance_intents (
  id TEXT PRIMARY KEY,
  idempotency_key TEXT NOT NULL UNIQUE,
  requested_by TEXT NOT NULL DEFAULT '',
  provider TEXT NOT NULL,
  spec_json TEXT NOT NULL DEFAULT '{}',
  reservation_id TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL DEFAULT 'reserving',
  instance_id TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  resolved_at TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS instances (
  id TEXT PRIMARY KEY,
  provider TEXT NOT NULL,
  provider_instance_id TEXT NOT NULL,
  state TEXT NOT NULL,
  region TEXT NOT NULL DEFAULT '',
  size TEXT NOT NULL DEFAULT '',
  image TEXT NOT NULL DEFAULT '',
  address TEXT NOT NULL DEFAULT '',
  bridge_machine_id TEXT NOT NULL DEFAULT '',
  tenant TEXT NOT NULL DEFAULT '',
  tags_json TEXT NOT NULL DEFAULT '{}',
  expires_at TEXT NOT NULL,
  created_at TEXT NOT NULL,
  running_at TEXT NOT NULL DEFAULT '',
  destroyed_at TEXT NOT NULL DEFAULT ''
, reservation_id TEXT NOT NULL DEFAULT '', ssh_user TEXT NOT NULL DEFAULT '', ssh_port INTEGER NOT NULL DEFAULT 0, spend_idempotency_key TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS managed_acquisitions (
  idempotency_key TEXT PRIMARY KEY,
  request_digest TEXT NOT NULL,
  instance_id TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL,
  reason TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS managed_enrollments (
  idempotency_key TEXT PRIMARY KEY,
  request_digest TEXT NOT NULL,
  acquisition_idempotency_key TEXT NOT NULL,
  instance_id TEXT NOT NULL,
  state TEXT NOT NULL,
  bridge_machine_id TEXT NOT NULL DEFAULT '',
  bridge_operation_id TEXT NOT NULL DEFAULT '',
  reason TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS release_operations (
  idempotency_key TEXT PRIMARY KEY,
  owner TEXT NOT NULL,
  instance_id TEXT NOT NULL,
  provider TEXT NOT NULL,
  provider_instance_id TEXT NOT NULL,
  action TEXT NOT NULL,
  state TEXT NOT NULL,
  reason TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS renewal_operations (
  idempotency_key TEXT PRIMARY KEY,
  owner TEXT NOT NULL,
  instance_id TEXT NOT NULL,
  provider TEXT NOT NULL,
  provider_instance_id TEXT NOT NULL,
  prior_expires_at TEXT NOT NULL,
  requested_until TEXT NOT NULL,
  spend_idempotency_key TEXT NOT NULL,
  quote_fingerprint TEXT NOT NULL,
  state TEXT NOT NULL,
  reason TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS adopted_vps_instances (
  instance_id TEXT PRIMARY KEY,
  display_name TEXT NOT NULL DEFAULT '',
  adoption_state TEXT NOT NULL,
  credential_step_ref TEXT NOT NULL DEFAULT '',
  evidence_verified BOOLEAN NOT NULL DEFAULT FALSE,
  spend_idempotency_key TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS reservations (
  id TEXT PRIMARY KEY,
  intent_id TEXT NOT NULL,
  instance_id TEXT NOT NULL DEFAULT '',
  supersedes TEXT NOT NULL DEFAULT '',
  meter_key TEXT NOT NULL,
  state TEXT NOT NULL,
  held_at TEXT NOT NULL,
  settled_at TEXT NOT NULL DEFAULT '',
  quantity INTEGER NOT NULL DEFAULT 0
, expires_at TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS spend_quotes (
  id TEXT PRIMARY KEY,
  idempotency_key TEXT NOT NULL UNIQUE,
  provider TEXT NOT NULL,
  region TEXT NOT NULL,
  size TEXT NOT NULL,
  ipv4 BOOLEAN NOT NULL,
  term TEXT NOT NULL,
  currency TEXT NOT NULL,
  monthly_minor BIGINT NOT NULL,
  tax_basis TEXT NOT NULL,
  source_version TEXT NOT NULL,
  observed_at TEXT NOT NULL,
  expires_at TEXT NOT NULL,
  state TEXT NOT NULL,
  reason TEXT NOT NULL DEFAULT '',
  quote_json TEXT NOT NULL,
  created_at TEXT NOT NULL
, offer_id TEXT NOT NULL DEFAULT '', server_minor BIGINT NOT NULL DEFAULT 0, ipv4_minor BIGINT NOT NULL DEFAULT 0, source_url TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS spend_admissions (
  idempotency_key TEXT PRIMARY KEY,
  quote_id TEXT NOT NULL,
  cap_currency TEXT NOT NULL,
  cap_monthly_minor BIGINT NOT NULL,
  cap_tax_basis TEXT NOT NULL,
  decision TEXT NOT NULL,
  reason TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS usage_records (
  id TEXT PRIMARY KEY,
  instance_id TEXT NOT NULL,
  tenant TEXT NOT NULL DEFAULT '',
  quantity INTEGER NOT NULL DEFAULT 0,
  started_at TEXT NOT NULL,
  ended_at TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS enrollment_queue (
  id TEXT PRIMARY KEY,
  instance_id TEXT NOT NULL,
  host TEXT NOT NULL,
  user_name TEXT NOT NULL DEFAULT 'root',
  state TEXT NOT NULL DEFAULT 'pending',
  last_error TEXT NOT NULL DEFAULT '',
  attempts INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
, machine_id TEXT NOT NULL DEFAULT '');
