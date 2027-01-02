-- Destinations table — owned by internal/destinations/. Embedded by schema.go
-- and applied via database.EnsureSchemas at boot through the modulecatalog.AllSchemas
-- registry. Keyed by name: a destination is a unique kopia repository. Times
-- are RFC3339Nano strings matching the wire format and the time.Time round-trip
-- in sqlite.go::scanDest. CREATE ... IF NOT EXISTS so re-runs are no-ops.
CREATE TABLE IF NOT EXISTS destinations (
  id                   TEXT PRIMARY KEY,
  name                 TEXT NOT NULL UNIQUE,
  backend_kind         TEXT NOT NULL,
  -- location is the operator-facing bundle root; repository_location is the
  -- concrete kopia repository path nested inside it (filesystem) or the same
  -- SFTP/S3 repository locator. Split so a detached drive shows the human bundle root.
  location             TEXT NOT NULL,
  relative_path        TEXT NOT NULL DEFAULT '',
  repository_location  TEXT NOT NULL DEFAULT '',
  cap_bytes            INTEGER NOT NULL DEFAULT 0,
  cap_policy           TEXT NOT NULL DEFAULT 'alert_block',
  encryption_algorithm TEXT NOT NULL DEFAULT '',
  provisioning_state   TEXT NOT NULL DEFAULT 'ready',
  secret_ref           TEXT NOT NULL DEFAULT '',
  device_path          TEXT NOT NULL DEFAULT '',
  device_mountpoint    TEXT NOT NULL DEFAULT '',
  device_label         TEXT NOT NULL DEFAULT '',
  device_filesystem    TEXT NOT NULL DEFAULT '',
  device_total_bytes   INTEGER NOT NULL DEFAULT 0,
  device_model         TEXT NOT NULL DEFAULT '',
  device_serial        TEXT NOT NULL DEFAULT '',
  device_uuid          TEXT NOT NULL DEFAULT '',
  device_observed_at   TEXT NOT NULL DEFAULT '',
  created_at           TEXT NOT NULL,
  updated_at           TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_destinations_name ON destinations(name);

-- What was last seen of each repository: its size, what could not be read, when
-- it was cleaned up and how long it took to open. Finding that out takes
-- minutes, so backups and the UI use this row and its times.
CREATE TABLE IF NOT EXISTS destination_measurements (
  destination_id TEXT PRIMARY KEY,
  size_bytes     INTEGER NOT NULL DEFAULT 0,
  blob_count     INTEGER NOT NULL DEFAULT 0,
  free_bytes     INTEGER NOT NULL DEFAULT 0,
  measured_at    TEXT NOT NULL DEFAULT '',
  damage         TEXT NOT NULL DEFAULT '',
  damage_at      TEXT NOT NULL DEFAULT '',
  cleaned_at     TEXT NOT NULL DEFAULT '',
  clean_seen_at  TEXT NOT NULL DEFAULT '',
  clean_held     TEXT NOT NULL DEFAULT '',
  opening_ms     INTEGER NOT NULL DEFAULT 0
);
