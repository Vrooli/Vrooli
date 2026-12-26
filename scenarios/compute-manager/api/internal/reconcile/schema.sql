-- What a connected provider account holds that Compute Manager did not rent:
-- servers, and disks, addresses and images nothing uses. A row is only a
-- record. Nothing is ever deleted because it is listed here.
CREATE TABLE IF NOT EXISTS provider_found (
  provider_id TEXT NOT NULL,
  -- server, disk, address or image.
  kind TEXT NOT NULL,
  resource_id TEXT NOT NULL,
  name TEXT NOT NULL DEFAULT '',
  region TEXT NOT NULL DEFAULT '',
  size TEXT NOT NULL DEFAULT '',
  address TEXT NOT NULL DEFAULT '',
  -- The size as the provider sells it, prices included.
  offer_json TEXT NOT NULL DEFAULT '{}',
  bytes BIGINT NOT NULL DEFAULT 0,
  -- Empty currency means the price is not known.
  monthly_currency TEXT NOT NULL DEFAULT '',
  monthly_micros BIGINT NOT NULL DEFAULT 0,
  -- The ended rental it came with, when that is known.
  rental_id TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL DEFAULT '',
  first_seen_at TEXT NOT NULL,
  last_seen_at TEXT NOT NULL,
  -- Set once the provider answers "not found" for this exact id.
  gone_at TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (provider_id, kind, resource_id)
);

-- How the last comparison with each provider went.
CREATE TABLE IF NOT EXISTS provider_comparisons (
  provider_id TEXT PRIMARY KEY,
  tried_at TEXT NOT NULL,
  good_at TEXT NOT NULL DEFAULT '',
  problem TEXT NOT NULL DEFAULT ''
);
