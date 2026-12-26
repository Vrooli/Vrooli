CREATE TABLE IF NOT EXISTS inventory_events (
  workspace_id TEXT NOT NULL,
  event_id TEXT NOT NULL,
  kind TEXT NOT NULL,
  item_id TEXT NOT NULL DEFAULT '',
  batch_id TEXT NOT NULL DEFAULT '',
  amount TEXT NOT NULL,
  amount_mode TEXT NOT NULL DEFAULT 'exact',
  expression TEXT NOT NULL DEFAULT '',
  storage TEXT NOT NULL DEFAULT '',
  best_before_date TEXT NOT NULL DEFAULT '',
  use_soon INTEGER NOT NULL DEFAULT 0,
  lot_id TEXT NOT NULL DEFAULT '',
  unit TEXT NOT NULL,
  recipe_id TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  PRIMARY KEY(workspace_id, event_id)
);
CREATE INDEX IF NOT EXISTS idx_inventory_events_workspace_time ON inventory_events(workspace_id, created_at, event_id);
CREATE TABLE IF NOT EXISTS inventory_batches (
  workspace_id TEXT NOT NULL,
  batch_id TEXT NOT NULL,
  recipe_id TEXT NOT NULL DEFAULT '',
  recipe_revision INTEGER NOT NULL DEFAULT 0,
  yield_amount TEXT NOT NULL,
  available_amount TEXT NOT NULL,
  unit TEXT NOT NULL,
  PRIMARY KEY(workspace_id, batch_id)
);
CREATE TABLE IF NOT EXISTS inventory_batch_preparations (
  workspace_id TEXT NOT NULL,
  batch_id TEXT NOT NULL,
  event_id TEXT NOT NULL,
  initial_yield TEXT NOT NULL,
  raw_event_ids TEXT NOT NULL,
  PRIMARY KEY(workspace_id, batch_id),
  UNIQUE(workspace_id, event_id)
);
CREATE TABLE IF NOT EXISTS inventory_preparation_costs (
  workspace_id TEXT NOT NULL,
  batch_id TEXT NOT NULL,
  snapshot TEXT NOT NULL,
  PRIMARY KEY(workspace_id, batch_id)
);
CREATE TABLE IF NOT EXISTS inventory_prepared_intakes (
  workspace_id TEXT NOT NULL,
  event_id TEXT NOT NULL,
  meal_date TEXT NOT NULL,
  meal_slot TEXT NOT NULL,
  recipe_revision INTEGER NOT NULL,
  correction_of TEXT NOT NULL DEFAULT '',
  measured_yield TEXT NOT NULL,
  PRIMARY KEY(workspace_id, event_id)
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_prepared_intake_correction ON inventory_prepared_intakes(workspace_id, correction_of) WHERE correction_of <> '';
CREATE INDEX IF NOT EXISTS idx_prepared_intake_meal ON inventory_prepared_intakes(workspace_id, meal_date, meal_slot);
CREATE TABLE IF NOT EXISTS inventory_receipt_proposals (
  workspace_id TEXT NOT NULL,
  proposal_id TEXT NOT NULL,
  source_id TEXT NOT NULL,
  transaction_id TEXT NOT NULL,
  line_key TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  item_id TEXT NOT NULL,
  amount TEXT NOT NULL,
  unit TEXT NOT NULL,
  price TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL,
  event_id TEXT NOT NULL,
  created_at TEXT NOT NULL,
  applied_at TEXT NOT NULL DEFAULT '',
  PRIMARY KEY(workspace_id, proposal_id),
  UNIQUE(workspace_id, source_id, transaction_id, line_key)
);
CREATE INDEX IF NOT EXISTS idx_inventory_receipt_proposals_workspace_status ON inventory_receipt_proposals(workspace_id, status, created_at);
