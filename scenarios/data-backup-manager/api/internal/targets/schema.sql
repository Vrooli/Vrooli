-- Targets table — owned by internal/targets/. Embedded by schema.go and
-- applied via database.EnsureSchemas at boot through the modulecatalog.AllSchemas
-- registry. Keyed by (owner, name): an owning scenario re-registers
-- idempotently on boot, so the unique constraint is what makes the catalog
-- reconstructable. Times are RFC3339Nano strings matching the wire format and
-- the time.Time round-trip in sqlite.go::scanTarget. CREATE ... IF NOT EXISTS
-- so re-runs are no-ops.
CREATE TABLE IF NOT EXISTS targets (
  id          TEXT PRIMARY KEY,
  owner       TEXT NOT NULL,
  name        TEXT NOT NULL,
  source_kind TEXT NOT NULL,
  locator     TEXT NOT NULL,
  critical    INTEGER NOT NULL DEFAULT 0,
  -- part_of is the target this one belongs to: a live database of an entry that
  -- is registered. It goes wherever that target goes. Empty for all others.
  part_of     TEXT NOT NULL DEFAULT '',
  created_at  TEXT NOT NULL,
  updated_at  TEXT NOT NULL,
  UNIQUE (owner, name)
);

-- Parts that somebody took out of the backups. Nothing registers them again by
-- itself; registering one by hand ends that.
CREATE TABLE IF NOT EXISTS refused_parts (
  owner      TEXT NOT NULL,
  locator    TEXT NOT NULL,
  refused_at TEXT NOT NULL,
  PRIMARY KEY (owner, locator)
);

CREATE INDEX IF NOT EXISTS idx_targets_owner ON targets(owner, name);
