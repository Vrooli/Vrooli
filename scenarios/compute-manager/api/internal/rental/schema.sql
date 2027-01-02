-- One row for each computer rented from a provider. It is written before the
-- provider is asked, so a lost reply is looked up and never bought twice. The
-- id is part of the mark the server carries.
CREATE TABLE IF NOT EXISTS rentals (
  id TEXT PRIMARY KEY,
  request_key TEXT NOT NULL UNIQUE,
  owner TEXT NOT NULL,
  name TEXT NOT NULL DEFAULT '',
  -- person, deployment or service: who looks after it.
  purpose TEXT NOT NULL,
  provider TEXT NOT NULL,
  -- compute-manager/v1/shared Payer. Never worked out from the provider.
  payer INTEGER NOT NULL,
  state TEXT NOT NULL,
  mark TEXT NOT NULL DEFAULT '',
  server_id TEXT NOT NULL DEFAULT '',
  region TEXT NOT NULL DEFAULT '',
  size TEXT NOT NULL DEFAULT '',
  image TEXT NOT NULL DEFAULT '',
  address TEXT NOT NULL DEFAULT '',
  bridge_machine_id TEXT NOT NULL DEFAULT '',
  reservation_id TEXT NOT NULL DEFAULT '',
  starts_at TEXT NOT NULL,
  started_at TEXT NOT NULL DEFAULT '',
  -- The latest it may run. Empty only when kept is true.
  ends_at TEXT NOT NULL DEFAULT '',
  kept BOOLEAN NOT NULL DEFAULT FALSE,
  ended_at TEXT NOT NULL DEFAULT '',
  detail_json TEXT NOT NULL,
  version INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  CHECK (kept OR ends_at <> '')
);
CREATE INDEX IF NOT EXISTS idx_rentals_state_ends ON rentals(state, ends_at);
CREATE INDEX IF NOT EXISTS idx_rentals_owner_created ON rentals(owner, created_at);
CREATE INDEX IF NOT EXISTS idx_rentals_machine ON rentals(bridge_machine_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_rentals_server ON rentals(provider, server_id) WHERE server_id <> '';

-- What the provider gave each rental, by exact id, and the proof it is gone.
CREATE TABLE IF NOT EXISTS rental_resources (
  rental_id TEXT NOT NULL,
  kind TEXT NOT NULL,
  provider_resource_id TEXT NOT NULL,
  confirmed_gone_at TEXT NOT NULL DEFAULT '',
  -- this_computer, watcher or provider.
  confirmed_by TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  PRIMARY KEY (rental_id, kind, provider_resource_id)
);

-- One row for each change someone asked for or the clock made.
CREATE TABLE IF NOT EXISTS rental_operations (
  id TEXT PRIMARY KEY,
  request_key TEXT NOT NULL UNIQUE,
  digest TEXT NOT NULL DEFAULT '',
  owner TEXT NOT NULL,
  rental_id TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL,
  -- compute-manager/v1/rental OperationState.
  state INTEGER NOT NULL,
  reason TEXT NOT NULL DEFAULT '',
  asked_by TEXT NOT NULL,
  detail_json TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_rental_operations_rental ON rental_operations(rental_id, created_at);
CREATE INDEX IF NOT EXISTS idx_rental_operations_state ON rental_operations(state, updated_at);
-- One review makes at most one operation, however often it is pressed.
CREATE UNIQUE INDEX IF NOT EXISTS idx_rental_operations_review ON rental_operations(digest) WHERE substr(digest,1,3)='r2-';

-- What was shown to someone, so that Apply does exactly that.
CREATE TABLE IF NOT EXISTS rental_reviews (
  digest TEXT PRIMARY KEY,
  actor TEXT NOT NULL,
  change_json TEXT NOT NULL,
  expires_at TEXT NOT NULL
);

-- One row. Its version numbers the list a watcher holds. Writing it first
-- takes the write lock before a transaction reads anything.
CREATE TABLE IF NOT EXISTS rental_list (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  version INTEGER NOT NULL
);

-- Joining a rented computer to Bridge, at most once for each server it has.
CREATE TABLE IF NOT EXISTS rental_joins (
  run_id TEXT PRIMARY KEY,
  rental_id TEXT NOT NULL,
  request_key TEXT NOT NULL UNIQUE,
  digest TEXT NOT NULL DEFAULT '',
  -- working, unclear, ready or blocked.
  state TEXT NOT NULL,
  bridge_machine_id TEXT NOT NULL DEFAULT '',
  bridge_operation_id TEXT NOT NULL DEFAULT '',
  -- True while Bridge may have been asked and its answer is not known. It is
  -- not asked again until it is.
  asked BOOLEAN NOT NULL DEFAULT FALSE,
  tries INTEGER NOT NULL DEFAULT 0,
  reason TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
