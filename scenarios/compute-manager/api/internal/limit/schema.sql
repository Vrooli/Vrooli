-- What a person allows Compute Manager to spend in one calendar month. No row
-- means nobody has chosen one, and then nothing that costs money can start.
CREATE TABLE IF NOT EXISTS spending_limit (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  currency TEXT NOT NULL,
  micros BIGINT NOT NULL,
  set_by TEXT NOT NULL,
  set_at TEXT NOT NULL
);

-- Everything that costs money or has been promised, one row each. A row is
-- written in the same transaction as the intent it pays for.
CREATE TABLE IF NOT EXISTS spending_commitments (
  id TEXT PRIMARY KEY,
  rental_id TEXT NOT NULL DEFAULT '',
  price_json TEXT NOT NULL,
  -- Empty while it is only promised and has not begun.
  from_at TEXT NOT NULL,
  -- Empty while there is no end.
  until_at TEXT NOT NULL DEFAULT '',
  -- True until the provider confirms the end. An open row that is past its end
  -- still counts up.
  open BOOLEAN NOT NULL,
  -- The provider's own figure for the whole row, once there is one.
  actual_json TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_spending_commitments_rental ON spending_commitments(rental_id);
CREATE INDEX IF NOT EXISTS idx_spending_commitments_until ON spending_commitments(open, until_at);
