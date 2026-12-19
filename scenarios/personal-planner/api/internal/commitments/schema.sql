CREATE TABLE IF NOT EXISTS commitments (
  id TEXT PRIMARY KEY,
  result TEXT NOT NULL,
  definition_of_done TEXT NOT NULL DEFAULT '',
  promised_boundary TEXT NOT NULL,
  timezone TEXT NOT NULL,
  beneficiary TEXT NOT NULL DEFAULT '',
  assumptions TEXT NOT NULL DEFAULT '',
  scope_exclusions TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL,
  risk TEXT NOT NULL,
  acknowledgment_status TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  revision INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_commitments_state_boundary ON commitments(state, promised_boundary);
CREATE TABLE IF NOT EXISTS commitment_revisions (
  id TEXT PRIMARY KEY,
  commitment_id TEXT NOT NULL,
  promised_boundary TEXT NOT NULL,
  assumptions TEXT NOT NULL DEFAULT '',
  scope_exclusions TEXT NOT NULL DEFAULT '',
  reason TEXT NOT NULL DEFAULT '',
  acknowledgment_status TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  revision INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_commitment_revisions_commitment ON commitment_revisions(commitment_id, revision DESC);
-- Relationship revisions are separate from promise revisions/history.
CREATE TABLE IF NOT EXISTS commitment_work_links (
  commitment_id TEXT PRIMARY KEY NOT NULL,
  revision INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS commitment_work_items (
  commitment_id TEXT NOT NULL,
  work_item_id TEXT NOT NULL,
  PRIMARY KEY(commitment_id, work_item_id)
);
CREATE INDEX IF NOT EXISTS idx_commitment_work_items_work ON commitment_work_items(work_item_id, commitment_id);
-- What a promise serves and follows, kept beside the portable v1 promise row.
-- upstream_decision records the Portfolio fact (kind:date) the owner already
-- answered, so "Source changed" appears again only when Portfolio moves again.
CREATE TABLE IF NOT EXISTS commitment_links (
  commitment_id TEXT PRIMARY KEY REFERENCES commitments(id),
  goal_id TEXT NOT NULL DEFAULT '',
  portfolio_ref TEXT NOT NULL DEFAULT '',
  upstream_decision TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_commitment_links_goal ON commitment_links(goal_id) WHERE goal_id<>'';
