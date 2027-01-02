CREATE TABLE IF NOT EXISTS shopping_checks (
  workspace_id TEXT NOT NULL,
  line_key TEXT NOT NULL,
  checked INTEGER NOT NULL DEFAULT 0,
  updated_at TEXT NOT NULL,
  PRIMARY KEY(workspace_id, line_key)
);

CREATE TABLE IF NOT EXISTS shopping_have_this (
  workspace_id TEXT NOT NULL,
  line_key TEXT NOT NULL,
  asserted INTEGER NOT NULL DEFAULT 1,
  updated_at TEXT NOT NULL,
  PRIMARY KEY(workspace_id,line_key)
);

CREATE TABLE IF NOT EXISTS shopping_purchase_reviews (
  workspace_id TEXT NOT NULL,
  review_id TEXT NOT NULL,
  payload_hash TEXT NOT NULL,
  created_at TEXT NOT NULL,
  PRIMARY KEY(workspace_id,review_id)
);

CREATE TABLE IF NOT EXISTS shopping_purchase_review_lines (
  workspace_id TEXT NOT NULL,
  review_id TEXT NOT NULL,
  line_key TEXT NOT NULL,
  item_id TEXT NOT NULL,
  amount TEXT NOT NULL,
  unit TEXT NOT NULL,
  price TEXT NOT NULL,
  omitted INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY(workspace_id,review_id,line_key),
  FOREIGN KEY(workspace_id,review_id) REFERENCES shopping_purchase_reviews(workspace_id,review_id)
);

CREATE TABLE IF NOT EXISTS shopping_purchase_recoveries (
  workspace_id TEXT NOT NULL,
  review_id TEXT NOT NULL,
  replacement_review_id TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  PRIMARY KEY(workspace_id,review_id),
  FOREIGN KEY(workspace_id,review_id) REFERENCES shopping_purchase_reviews(workspace_id,review_id)
);

CREATE TABLE IF NOT EXISTS shopping_manual_items (
  workspace_id TEXT NOT NULL,
  line_key TEXT NOT NULL,
  label TEXT NOT NULL,
  amount TEXT NOT NULL,
  unit TEXT NOT NULL,
  aisle TEXT NOT NULL,
  removed INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  PRIMARY KEY(workspace_id,line_key)
);

CREATE TABLE IF NOT EXISTS shopping_aisle_orders (
  workspace_id TEXT PRIMARY KEY,
  aisle_order_json TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS shopping_line_aisles (
  workspace_id TEXT NOT NULL,
  line_key TEXT NOT NULL,
  aisle TEXT NOT NULL,
  PRIMARY KEY(workspace_id,line_key)
);

CREATE INDEX IF NOT EXISTS shopping_purchase_review_lines_by_line
  ON shopping_purchase_review_lines(workspace_id,line_key);

CREATE TABLE IF NOT EXISTS shopping_pickups (
  workspace_id TEXT NOT NULL,
  pickup_id TEXT NOT NULL,
  line_key TEXT NOT NULL,
  item_id TEXT NOT NULL,
  label TEXT NOT NULL,
  amount TEXT NOT NULL,
  unit TEXT NOT NULL,
  stock_compatible INTEGER NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('pending','superseded','cleared','claimed')),
  PRIMARY KEY (workspace_id,pickup_id)
);

CREATE TABLE IF NOT EXISTS shopping_pickup_need_snapshots (
  workspace_id TEXT NOT NULL,
  pickup_id TEXT NOT NULL,
  planned_need TEXT NOT NULL,
  unit TEXT NOT NULL,
  PRIMARY KEY (workspace_id,pickup_id),
  FOREIGN KEY (workspace_id,pickup_id) REFERENCES shopping_pickups(workspace_id,pickup_id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX IF NOT EXISTS shopping_pickups_current
  ON shopping_pickups(workspace_id,line_key) WHERE status='pending';

CREATE TABLE IF NOT EXISTS shopping_purchase_line_details (
  workspace_id TEXT NOT NULL,
  review_id TEXT NOT NULL,
  line_key TEXT NOT NULL,
  pickup_id TEXT NOT NULL DEFAULT '',
  purchase_only INTEGER NOT NULL DEFAULT 0,
  label TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (workspace_id,review_id,line_key),
  FOREIGN KEY (workspace_id,review_id,line_key)
    REFERENCES shopping_purchase_review_lines(workspace_id,review_id,line_key)
);
