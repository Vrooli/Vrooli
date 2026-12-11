CREATE TABLE IF NOT EXISTS plan_state (
  workspace_id TEXT PRIMARY KEY,
  revision INTEGER NOT NULL,
  metadata_json TEXT NOT NULL,
  unresolved_json TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS plan_occurrences (
  workspace_id TEXT NOT NULL,
  date TEXT NOT NULL,
  slot_name TEXT NOT NULL,
  mode TEXT NOT NULL,
  quantity TEXT NOT NULL,
  household_quantity TEXT NOT NULL DEFAULT '',
  recipe_id TEXT NOT NULL,
  recipe_revision INTEGER NOT NULL DEFAULT 0,
  recipe_name TEXT NOT NULL,
  reason TEXT NOT NULL,
  locked INTEGER NOT NULL DEFAULT 0,
  user_selected INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (workspace_id, date, slot_name),
  FOREIGN KEY (workspace_id) REFERENCES plan_state(workspace_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_plan_occurrences_date ON plan_occurrences(workspace_id, date);

CREATE TABLE IF NOT EXISTS plan_prep_withdrawals (
  workspace_id TEXT NOT NULL,
  date TEXT NOT NULL,
  slot_name TEXT NOT NULL,
  generation INTEGER NOT NULL,
  workspace_revision INTEGER NOT NULL,
  plan_revision INTEGER NOT NULL,
  PRIMARY KEY (workspace_id, date, slot_name, generation),
  FOREIGN KEY (workspace_id) REFERENCES workspaces(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS plan_prior_demand (
  workspace_id TEXT PRIMARY KEY,
  current_revision INTEGER NOT NULL,
  prior_occurrences_json TEXT NOT NULL,
  FOREIGN KEY (workspace_id) REFERENCES plan_state(workspace_id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS plan_leftover_links (
  workspace_id TEXT NOT NULL,
  date TEXT NOT NULL,
  slot_name TEXT NOT NULL,
  source_date TEXT NOT NULL,
  source_slot_name TEXT NOT NULL,
  PRIMARY KEY (workspace_id, date, slot_name)
);

CREATE TABLE IF NOT EXISTS plan_apply_receipts (
  workspace_id TEXT NOT NULL,
  expected_revision INTEGER NOT NULL,
  payload_hash TEXT NOT NULL,
  applied_revision INTEGER NOT NULL,
  PRIMARY KEY (workspace_id, expected_revision, payload_hash)
);

CREATE TABLE IF NOT EXISTS plan_slot_revisions (
  workspace_id TEXT NOT NULL,
  date TEXT NOT NULL,
  slot_name TEXT NOT NULL,
  revision INTEGER NOT NULL,
  PRIMARY KEY (workspace_id, date, slot_name),
  FOREIGN KEY (workspace_id) REFERENCES plan_state(workspace_id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS plan_swap_undo (
  workspace_id TEXT NOT NULL,
  undo_id TEXT NOT NULL,
  applied_revision INTEGER NOT NULL,
  undone_revision INTEGER,
  snapshot_json TEXT NOT NULL,
  evidence TEXT NOT NULL,
  PRIMARY KEY (workspace_id, undo_id),
  UNIQUE (workspace_id, applied_revision),
  FOREIGN KEY (workspace_id) REFERENCES plan_state(workspace_id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS plan_migrations (
  name TEXT PRIMARY KEY,
  applied_at TEXT NOT NULL
);
