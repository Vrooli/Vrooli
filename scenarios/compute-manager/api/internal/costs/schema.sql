-- What each provider says one resource cost over one stretch of time. It takes
-- the place of our own count.
CREATE TABLE IF NOT EXISTS provider_charges (
  provider_id TEXT NOT NULL,
  kind TEXT NOT NULL,
  resource_id TEXT NOT NULL,
  name TEXT NOT NULL DEFAULT '',
  from_at TEXT NOT NULL,
  to_at TEXT NOT NULL,
  currency TEXT NOT NULL,
  micros BIGINT NOT NULL,
  -- compute-manager/v1/shared Basis: the provider's usage, or its bill.
  basis INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_provider_charges_time ON provider_charges(provider_id, from_at);

-- How the last read of those figures went.
CREATE TABLE IF NOT EXISTS provider_charge_reads (
  provider_id TEXT PRIMARY KEY,
  good_at TEXT NOT NULL DEFAULT '',
  problem TEXT NOT NULL DEFAULT ''
);
