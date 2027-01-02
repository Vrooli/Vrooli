CREATE TABLE IF NOT EXISTS drafts (
  id TEXT PRIMARY KEY,
  campaign_id TEXT NOT NULL,
  post_type_id TEXT NOT NULL,
  lane TEXT NOT NULL DEFAULT '',
  sku TEXT NOT NULL DEFAULT '',
  scenario_name TEXT NOT NULL DEFAULT '',
  body TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

-- Intake mode is explicit and durable. A blank native post_type_id must never
-- be guessed to mean a supported one-off; only this marker opens that path.
CREATE TABLE IF NOT EXISTS draft_intake_modes (
  draft_id TEXT PRIMARY KEY REFERENCES drafts(id),
  mode TEXT NOT NULL CHECK (mode = 'one_off')
);

CREATE TABLE IF NOT EXISTS draft_events (
  id TEXT PRIMARY KEY,
  draft_id TEXT NOT NULL REFERENCES drafts(id),
  event TEXT NOT NULL,
  from_status TEXT NOT NULL,
  to_status TEXT NOT NULL,
  occurred_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS draft_events_draft_id_idx ON draft_events(draft_id, occurred_at);

CREATE TABLE IF NOT EXISTS draft_slots (
  draft_id TEXT PRIMARY KEY REFERENCES drafts(id),
  campaign_id TEXT NOT NULL,
  channel TEXT NOT NULL,
  format TEXT NOT NULL,
  released_at TEXT
);

-- The relation is owned by artifacts. Project rows are owned by the future
-- projects domain; this is a soft reference so domains can bootstrap alone.
-- Older drafts with no relation stay explicitly unresolved rather than being
-- guessed into a project during bootstrap.
CREATE TABLE IF NOT EXISTS draft_project_refs (
  draft_id TEXT PRIMARY KEY REFERENCES drafts(id),
  project_id TEXT NOT NULL
);

-- A successful create can be replayed after an ambiguous client response
-- without creating a duplicate draft or reserving another campaign slot.
CREATE TABLE IF NOT EXISTS draft_create_operations (
  idempotency_key TEXT PRIMARY KEY,
  request_fingerprint TEXT NOT NULL,
  draft_id TEXT NOT NULL REFERENCES drafts(id),
  created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS draft_revisions (
  id TEXT PRIMARY KEY,
  draft_id TEXT NOT NULL REFERENCES drafts(id),
  body TEXT NOT NULL,
  actor_kind TEXT NOT NULL,
  capacity TEXT NOT NULL,
  created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS draft_revisions_draft_id_idx ON draft_revisions(draft_id, created_at);

-- Agent Manager dispatches are immutable editorial provenance. They never
-- confer approval authority and contain no agent transcript or credentials.
CREATE TABLE IF NOT EXISTS draft_agent_commissions (
  id TEXT PRIMARY KEY,
  draft_id TEXT NOT NULL REFERENCES drafts(id),
  action TEXT NOT NULL CHECK (action IN ('draft', 'evidence-hunt', 'review')),
  task_id TEXT NOT NULL,
  run_id TEXT NOT NULL UNIQUE,
  status TEXT NOT NULL,
  created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS draft_agent_commissions_draft_idx ON draft_agent_commissions(draft_id, created_at);
CREATE TABLE IF NOT EXISTS draft_agent_adoptions (
  commission_id TEXT PRIMARY KEY REFERENCES draft_agent_commissions(id),
  draft_id TEXT NOT NULL REFERENCES drafts(id),
  run_id TEXT NOT NULL,
  adopted_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS draft_approvals (
  draft_id TEXT PRIMARY KEY REFERENCES drafts(id),
  actor_kind TEXT NOT NULL,
  capacity TEXT NOT NULL,
  approved_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS draft_release_targets (
  draft_id TEXT PRIMARY KEY REFERENCES drafts(id),
  identity_id TEXT NOT NULL,
  lane TEXT NOT NULL,
  eligibility TEXT NOT NULL,
  checked_at TEXT NOT NULL
);

-- Content Desk stores only Asset Studio metadata references. Asset bytes and
-- provenance remain owned by Asset Studio.
CREATE TABLE IF NOT EXISTS draft_attachments (
  id TEXT PRIMARY KEY,
  draft_id TEXT NOT NULL REFERENCES drafts(id),
  asset_id TEXT NOT NULL,
  role TEXT NOT NULL,
  aspect_ratio TEXT NOT NULL,
  alt_text TEXT NOT NULL,
  position INTEGER NOT NULL CHECK (position >= 0),
  created_at TEXT NOT NULL,
  UNIQUE(draft_id, position)
);
CREATE INDEX IF NOT EXISTS draft_attachments_draft_idx ON draft_attachments(draft_id, position);

-- Guarded handbacks retain only the fingerprint and immutable revision reference.
CREATE TABLE IF NOT EXISTS draft_body_operations (
  operation_key TEXT PRIMARY KEY,
  fingerprint TEXT NOT NULL,
  revision_id TEXT NOT NULL REFERENCES draft_revisions(id)
);

-- Draft attachments are the editable slot projection. Never infer provenance
-- for a migrated, unpinned attachment. Before/after snapshots contain metadata
-- only and permit comparison even after a later replacement in the same slot.
CREATE TABLE IF NOT EXISTS draft_attachment_pins (
  attachment_id TEXT PRIMARY KEY REFERENCES draft_attachments(id),
  pin_json TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS draft_revision_context (
  revision_id TEXT PRIMARY KEY REFERENCES draft_revisions(id),
  attachments_json TEXT NOT NULL,
  creative_json TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS draft_studio_returns (
  id TEXT PRIMARY KEY,
  draft_id TEXT NOT NULL REFERENCES drafts(id),
  base_revision_id TEXT NOT NULL REFERENCES draft_revisions(id),
  candidate_json TEXT NOT NULL,
  operation_key TEXT NOT NULL UNIQUE,
  fingerprint TEXT NOT NULL,
  created_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS draft_studio_returns_idx ON draft_studio_returns(draft_id,created_at);
CREATE TABLE IF NOT EXISTS draft_studio_decisions (
  return_id TEXT PRIMARY KEY REFERENCES draft_studio_returns(id),
  disposition TEXT NOT NULL CHECK (disposition IN ('adopted','declined')),
  revision_id TEXT REFERENCES draft_revisions(id),
  correction TEXT NOT NULL,
  operation_key TEXT NOT NULL UNIQUE,
  fingerprint TEXT NOT NULL,
  created_at TEXT NOT NULL
);

-- A cut and its selected thumbnail and captions share one operation and
-- one successor. A retry resolves via the principal take's operation key.
CREATE TABLE IF NOT EXISTS draft_studio_companions (
  return_id TEXT PRIMARY KEY REFERENCES draft_studio_returns(id),
  principal_id TEXT NOT NULL REFERENCES draft_studio_decisions(return_id),
  CHECK (return_id <> principal_id)
);

-- An editorial decision is reusable only as evidence of reviewed wording.
-- Each destination decision instead refers to one immutable, versioned payload.
CREATE TABLE IF NOT EXISTS draft_release_decisions (
  id TEXT PRIMARY KEY,
  draft_id TEXT NOT NULL REFERENCES drafts(id),
  revision_id TEXT NOT NULL REFERENCES draft_revisions(id),
  package_digest TEXT NOT NULL,
  package_json TEXT NOT NULL,
  actor TEXT NOT NULL,
  approved_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS draft_release_decisions_idx ON draft_release_decisions(draft_id,approved_at);
CREATE TABLE IF NOT EXISTS draft_release_observations (
  observation_id TEXT PRIMARY KEY,
  receipt_id TEXT NOT NULL,
  decision_id TEXT NOT NULL REFERENCES draft_release_decisions(id),
  record_id TEXT NOT NULL,
  evidence_json TEXT NOT NULL,
  observed_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS draft_release_observations_idx ON draft_release_observations(receipt_id);

-- Save the explicit request key before calling Channel Manager. An ambiguous
-- response is retried only by the caller, with that exact key and decision.
CREATE TABLE IF NOT EXISTS draft_release_submissions (
  decision_id TEXT PRIMARY KEY REFERENCES draft_release_decisions(id),
  operation_key TEXT NOT NULL UNIQUE,
  receipt_id TEXT UNIQUE,
  created_at TEXT NOT NULL
);
