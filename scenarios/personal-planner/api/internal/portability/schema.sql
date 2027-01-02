CREATE TABLE IF NOT EXISTS workspace_restore_receipts (
  digest TEXT PRIMARY KEY,
  restored_at TEXT NOT NULL
);
