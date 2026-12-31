-- Operator-owned device type setup tasks. Inputs are the operator's own
-- description and fixed grant; the Agent Manager owns the run and its receipts.
CREATE TABLE IF NOT EXISTS device_type_setups (
  owner TEXT NOT NULL,
  id TEXT NOT NULL,
  description TEXT NOT NULL,
  grants TEXT NOT NULL,
  status TEXT NOT NULL,
  execution_id TEXT NOT NULL DEFAULT '',
  result TEXT NOT NULL DEFAULT '',
  error TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY(owner, id)
);
CREATE INDEX IF NOT EXISTS device_type_setup_order ON device_type_setups(owner, created_at DESC);
