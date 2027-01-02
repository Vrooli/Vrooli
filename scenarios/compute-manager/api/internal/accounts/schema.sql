-- What the person allowed at each provider, and what the last check found. The
-- row stays after a disconnect, so coming back restores everything.
CREATE TABLE IF NOT EXISTS provider_accounts (
  provider_id TEXT PRIMARY KEY,
  -- compute-manager/v1/accounts Permission.
  permission INTEGER NOT NULL,
  -- ok, missing, refused or unreachable. Empty until the key was tried.
  key_state TEXT NOT NULL DEFAULT '',
  problem TEXT NOT NULL DEFAULT '',
  key_allows INTEGER NOT NULL DEFAULT 0,
  -- The provider's own name for the account the key opens.
  account TEXT NOT NULL DEFAULT '',
  regions_json TEXT NOT NULL DEFAULT '[]',
  checked_at TEXT NOT NULL DEFAULT '',
  -- When the permission last changed.
  changed_at TEXT NOT NULL
);

-- Steps on the provider's own site that only the person can confirm.
CREATE TABLE IF NOT EXISTS provider_setup_steps (
  provider_id TEXT NOT NULL,
  step_id TEXT NOT NULL,
  ask_id TEXT NOT NULL,
  event_time TEXT NOT NULL,
  state TEXT NOT NULL,
  answer TEXT NOT NULL DEFAULT '',
  detail TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL,
  PRIMARY KEY(provider_id, step_id),
  UNIQUE(ask_id)
);

-- The price another app's order is checked against, by region and size.
CREATE TABLE IF NOT EXISTS provider_setup_prices (
  provider_id TEXT NOT NULL,
  region TEXT NOT NULL,
  size TEXT NOT NULL,
  offer_id TEXT NOT NULL DEFAULT '',
  currency TEXT NOT NULL,
  server_minor INTEGER NOT NULL,
  ipv4_minor INTEGER NOT NULL,
  tax_basis TEXT NOT NULL,
  source_url TEXT NOT NULL,
  source_version TEXT NOT NULL,
  observed_at TEXT NOT NULL,
  expires_at TEXT NOT NULL,
  provenance_json TEXT NOT NULL DEFAULT '',
  provenance_fingerprint TEXT NOT NULL DEFAULT '',
  PRIMARY KEY(provider_id, region, size)
);
