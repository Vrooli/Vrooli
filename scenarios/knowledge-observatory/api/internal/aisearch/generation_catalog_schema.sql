-- KO-owned durable catalog for ai-go Qdrant generations.
CREATE TABLE IF NOT EXISTS ko_qdrant_generation_catalog (
  generation_id TEXT PRIMARY KEY,
  owner TEXT NOT NULL,
  namespace TEXT NOT NULL,
  alias_name TEXT NOT NULL,
  collection_name TEXT NOT NULL UNIQUE,
  state TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  record_json TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS ko_qdrant_generation_catalog_lookup
  ON ko_qdrant_generation_catalog(namespace, alias_name, created_at, generation_id);

CREATE UNIQUE INDEX IF NOT EXISTS ko_qdrant_generation_catalog_one_active
  ON ko_qdrant_generation_catalog(namespace, alias_name)
  WHERE state = 'active';

CREATE TRIGGER IF NOT EXISTS ko_qdrant_generation_catalog_validate_insert
BEFORE INSERT ON ko_qdrant_generation_catalog
BEGIN
  SELECT CASE WHEN NEW.state NOT IN ('building', 'candidate', 'active', 'retired', 'protected', 'expired', 'failed', 'quarantined', 'deleted')
    THEN RAISE(ABORT, 'invalid Qdrant generation state') END;
END;

CREATE TRIGGER IF NOT EXISTS ko_qdrant_generation_catalog_validate_update
BEFORE UPDATE ON ko_qdrant_generation_catalog
BEGIN
  SELECT CASE WHEN NEW.generation_id != OLD.generation_id
      OR NEW.owner != OLD.owner
      OR NEW.namespace != OLD.namespace
      OR NEW.alias_name != OLD.alias_name
      OR NEW.collection_name != OLD.collection_name
      OR NEW.created_at != OLD.created_at
    THEN RAISE(ABORT, 'Qdrant generation identity is immutable') END;
  SELECT CASE WHEN NEW.state NOT IN ('building', 'candidate', 'active', 'retired', 'protected', 'expired', 'failed', 'quarantined', 'deleted')
    THEN RAISE(ABORT, 'invalid Qdrant generation state') END;
  SELECT CASE WHEN NEW.state != OLD.state AND NOT (
       (OLD.state = 'building' AND NEW.state IN ('candidate', 'failed'))
    OR (OLD.state = 'candidate' AND NEW.state IN ('active', 'failed', 'retired'))
    OR (OLD.state = 'active' AND NEW.state IN ('retired', 'protected'))
    -- The Qdrant alias is authoritative during rollback and reconciliation.
    OR (OLD.state IN ('retired', 'protected', 'expired', 'failed', 'quarantined') AND NEW.state = 'active')
    OR (OLD.state = 'retired' AND NEW.state IN ('expired', 'protected', 'deleted'))
    OR (OLD.state = 'failed' AND NEW.state IN ('expired', 'deleted'))
    OR (OLD.state = 'expired' AND NEW.state = 'deleted')
    OR (OLD.state = 'protected' AND NEW.state IN ('retired', 'deleted'))
    OR (OLD.state = 'quarantined' AND NEW.state IN ('protected', 'retired'))
  ) THEN RAISE(ABORT, 'invalid Qdrant generation state transition') END;
END;

-- Kept separate from the lifecycle trigger so this guard can be added to
-- databases that already have the original validate_update trigger installed.
CREATE TRIGGER IF NOT EXISTS ko_qdrant_generation_catalog_validate_coverage_update
BEFORE UPDATE ON ko_qdrant_generation_catalog
BEGIN
  SELECT CASE WHEN
       json_extract(NEW.record_json, '$.metadata.sourceDigest') IS NOT json_extract(OLD.record_json, '$.metadata.sourceDigest')
    OR json_extract(NEW.record_json, '$.metadata.sourceCount') IS NOT json_extract(OLD.record_json, '$.metadata.sourceCount')
    OR json_extract(NEW.record_json, '$.metadata.sourceExclusionDigest') IS NOT json_extract(OLD.record_json, '$.metadata.sourceExclusionDigest')
    OR json_extract(NEW.record_json, '$.metadata.excludedSourceCount') IS NOT json_extract(OLD.record_json, '$.metadata.excludedSourceCount')
    THEN RAISE(ABORT, 'Qdrant generation source coverage is immutable') END;
END;

-- Body-free source manifest for safe source-level generation deltas. Rows are
-- keyed by immutable generation; callers only treat the active generation's
-- rows as authoritative.
CREATE TABLE IF NOT EXISTS ko_qdrant_generation_source_inventory (
  generation_id TEXT NOT NULL,
  source_id TEXT NOT NULL,
  content_hash TEXT NOT NULL,
  PRIMARY KEY (generation_id, source_id),
  FOREIGN KEY (generation_id) REFERENCES ko_qdrant_generation_catalog(generation_id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS ko_qdrant_generation_source_inventory_lookup
  ON ko_qdrant_generation_source_inventory(generation_id, source_id);

-- Owner-declared absences are generation-scoped source coverage evidence.
CREATE TABLE IF NOT EXISTS ko_qdrant_generation_source_exclusions (
  generation_id TEXT NOT NULL,
  scenario TEXT NOT NULL,
  source_path TEXT NOT NULL,
  maturity TEXT NOT NULL,
  reason TEXT NOT NULL,
  PRIMARY KEY (generation_id, scenario, source_path),
  FOREIGN KEY (generation_id) REFERENCES ko_qdrant_generation_catalog(generation_id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS ko_qdrant_generation_source_exclusions_lookup
  ON ko_qdrant_generation_source_exclusions(generation_id, scenario, source_path);
