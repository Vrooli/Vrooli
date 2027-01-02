-- Canonical outreach SQLite schema v4 (generated from the scoped store).
-- Safe/idempotent creation: existing tables are preserved; legacy upgrades are applied by outreach_store._migrate.

CREATE TABLE IF NOT EXISTS approvals (
  proposal_id TEXT PRIMARY KEY,
  campaign_id TEXT NOT NULL,
  lead_id TEXT NOT NULL,
  draft_id TEXT,
  draft_revision TEXT,
  state TEXT NOT NULL CHECK (state IN ('prepared_not_submitted','submitted_for_review','approved','declined','expired')),
  source_receipt TEXT,
  decision_ref TEXT,
  decided_by TEXT,
  decided_at TEXT,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  kind TEXT NOT NULL DEFAULT 'first_touch',
  response_draft_id INTEGER
);

CREATE TABLE IF NOT EXISTS audit_log (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  at TEXT NOT NULL,
  actor TEXT NOT NULL,
  action TEXT NOT NULL,
  entity TEXT,
  entity_id TEXT,
  details_json TEXT
);

CREATE TABLE IF NOT EXISTS campaigns (
  id TEXT PRIMARY KEY,
  line TEXT,
  project TEXT,
  title TEXT,
  status TEXT NOT NULL,
  offer_json TEXT,
  audience_json TEXT,
  approval_json TEXT,
  sequence_ids_json TEXT,
  source_log_json TEXT,
  evidence_refs_json TEXT,
  proof_assets_json TEXT,
  origin_policy TEXT,
  raw_sha256 TEXT,
  imported_at TEXT,
  qualification_json TEXT
);

CREATE TABLE IF NOT EXISTS conversation_state (
  campaign_id TEXT NOT NULL,
  lead_id TEXT NOT NULL,
  strategy TEXT,
  sequence_id TEXT,
  phase TEXT NOT NULL DEFAULT 'prepared_not_approved',
  branch_state TEXT,
  current_node_id TEXT,
  active_thread_id TEXT,
  last_contact_at TEXT,
  last_reply_class TEXT,
  updated_at TEXT,
  PRIMARY KEY (campaign_id, lead_id)
);

CREATE TABLE IF NOT EXISTS deliveries (
  command_id TEXT PRIMARY KEY,
  proposal_id TEXT,
  campaign_id TEXT NOT NULL,
  lead_id TEXT NOT NULL,
  draft_revision TEXT,
  state TEXT NOT NULL CHECK (state IN ('delivered','failed','uncertain')),
  source_receipt TEXT,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS events (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  campaign_id TEXT,
  lead_id TEXT,
  kind TEXT NOT NULL,
  actor TEXT NOT NULL,
  payload_json TEXT,
  created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS experiment_assignments (
  experiment_id TEXT NOT NULL,
  campaign_id TEXT NOT NULL,
  lead_id TEXT NOT NULL,
  arm TEXT NOT NULL,
  strategy TEXT,
  sequence_id TEXT,
  assigned_at TEXT NOT NULL,
  PRIMARY KEY (experiment_id, lead_id)
);

CREATE TABLE IF NOT EXISTS experiments (
  id TEXT PRIMARY KEY,
  campaign_id TEXT NOT NULL,
  name TEXT,
  mode TEXT NOT NULL CHECK (mode IN ('observational_strategy','randomized_sequence')),
  arms_json TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'prepared',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS lead_gate_evidence (
  campaign_id TEXT NOT NULL,
  lead_id TEXT NOT NULL,
  gate TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('pass','fail','unknown')),
  evidence_ref TEXT NOT NULL,
  evidence_date TEXT NOT NULL,
  note TEXT,
  recorded_by TEXT NOT NULL,
  recorded_at TEXT NOT NULL,
  PRIMARY KEY (campaign_id, lead_id, gate)
);

CREATE TABLE IF NOT EXISTS leads (
  campaign_id TEXT NOT NULL,
  lead_id TEXT NOT NULL,
  identity_ref TEXT,
  display_label TEXT,
  organization TEXT,
  county TEXT,
  towns_json TEXT,
  tier TEXT,
  score INTEGER,
  score_components_json TEXT,
  score_basis TEXT,
  strategy TEXT,
  gates_json TEXT,
  status TEXT NOT NULL,
  origin TEXT NOT NULL DEFAULT 'unknown',
  source_family TEXT,
  source_date TEXT,
  public_contact TEXT,
  notes TEXT,
  imported_at TEXT,
  updated_at TEXT,
  PRIMARY KEY (campaign_id, lead_id)
);

CREATE TABLE IF NOT EXISTS meta (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS outcomes (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  campaign_id TEXT NOT NULL,
  lead_id TEXT,
  kind TEXT NOT NULL CHECK (kind IN ('meeting','proposal','win','operator_minutes','agent_minutes','note')),
  value REAL,
  evidence TEXT,
  actor TEXT NOT NULL,
  created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS response_drafts (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  campaign_id TEXT NOT NULL,
  lead_id TEXT NOT NULL,
  reply_class TEXT NOT NULL,
  branch_node_id TEXT,
  branch_state TEXT,
  body TEXT NOT NULL,
  missing_tokens_json TEXT,
  state TEXT NOT NULL DEFAULT 'draft_for_operator_review',
  created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS sequence_versions (
  sequence_id TEXT NOT NULL,
  sha256 TEXT NOT NULL,
  raw_json TEXT NOT NULL,
  recorded_at TEXT NOT NULL,
  note TEXT,
  PRIMARY KEY (sequence_id, sha256)
);

CREATE TABLE IF NOT EXISTS sequences (
  id TEXT PRIMARY KEY,
  campaign_id TEXT,
  title TEXT,
  schema_variant TEXT,
  status TEXT,
  channel TEXT,
  sha256 TEXT NOT NULL,
  raw_json TEXT NOT NULL,
  imported_at TEXT
);

CREATE TABLE IF NOT EXISTS suppressions (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  kind TEXT NOT NULL CHECK (kind IN ('email','domain','lead_id','campaign')),
  value TEXT NOT NULL,
  reason TEXT NOT NULL,
  source TEXT NOT NULL,
  permanent INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL,
  created_by TEXT NOT NULL,
  UNIQUE(kind, value)
);

CREATE TABLE IF NOT EXISTS schema_migrations (
  version INTEGER PRIMARY KEY,
  applied_at TEXT NOT NULL,
  note TEXT
);
