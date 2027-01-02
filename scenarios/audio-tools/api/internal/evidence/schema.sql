CREATE TABLE IF NOT EXISTS evidence_cases (
  id TEXT PRIMARY KEY,
  job TEXT NOT NULL,
  case_key TEXT NOT NULL,
  source_ref TEXT NOT NULL DEFAULT '',
  frozen INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL,
  UNIQUE (job, case_key)
);

CREATE TABLE IF NOT EXISTS evidence_takes (
  id TEXT PRIMARY KEY,
  case_id TEXT NOT NULL REFERENCES evidence_cases(id) ON DELETE CASCADE,
  job TEXT NOT NULL,
  route_id TEXT NOT NULL,
  platform TEXT NOT NULL,
  condition TEXT NOT NULL,
  fingerprint TEXT NOT NULL DEFAULT '',
  producer_ref TEXT NOT NULL,
  latency_ms REAL NOT NULL DEFAULT 0,
  audio_path TEXT NOT NULL DEFAULT '',
  metadata_json TEXT NOT NULL DEFAULT '{}',
  created_at TEXT NOT NULL,
  UNIQUE (producer_ref)
);

CREATE INDEX IF NOT EXISTS idx_evidence_takes_selection
  ON evidence_takes(job, route_id, platform, condition);

CREATE TABLE IF NOT EXISTS evidence_readings (
  id TEXT PRIMARY KEY,
  take_id TEXT NOT NULL REFERENCES evidence_takes(id) ON DELETE CASCADE,
  sensor_id TEXT NOT NULL,
  metric TEXT NOT NULL,
  value REAL NOT NULL,
  passed INTEGER NOT NULL,
  kind TEXT NOT NULL DEFAULT 'quality',
  detail_json TEXT NOT NULL DEFAULT '{}',
  observed_at TEXT NOT NULL,
  UNIQUE (take_id, sensor_id, metric)
);

CREATE INDEX IF NOT EXISTS idx_evidence_readings_take ON evidence_readings(take_id);

CREATE TABLE IF NOT EXISTS evidence_operator_picks (
  id TEXT PRIMARY KEY,
  job TEXT NOT NULL,
  winner_take_id TEXT NOT NULL REFERENCES evidence_takes(id) ON DELETE CASCADE,
  loser_take_id TEXT NOT NULL REFERENCES evidence_takes(id) ON DELETE CASCADE,
  winner_route_id TEXT NOT NULL,
  loser_route_id TEXT NOT NULL,
  note TEXT NOT NULL DEFAULT '',
  operator TEXT NOT NULL,
  picked_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_evidence_picks_job ON evidence_operator_picks(job);

CREATE TABLE IF NOT EXISTS evidence_fallbacks (
  id TEXT PRIMARY KEY,
  job TEXT NOT NULL,
  platform TEXT NOT NULL,
  condition TEXT NOT NULL,
  requested_route_id TEXT NOT NULL DEFAULT '',
  fallback_route_id TEXT NOT NULL DEFAULT '',
  cause TEXT NOT NULL,
  source TEXT NOT NULL,
  source_ref TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  UNIQUE (source, source_ref, fallback_route_id, cause)
);

CREATE INDEX IF NOT EXISTS idx_evidence_fallbacks_job ON evidence_fallbacks(job, created_at);

CREATE TABLE IF NOT EXISTS evidence_canary_runs (
  id TEXT PRIMARY KEY,
  job TEXT NOT NULL,
  platform TEXT NOT NULL,
  condition TEXT NOT NULL,
  previous_condition TEXT NOT NULL DEFAULT '',
  device_class TEXT NOT NULL,
  trigger TEXT NOT NULL,
  status TEXT NOT NULL,
  changed INTEGER NOT NULL DEFAULT 0,
  table_json TEXT NOT NULL DEFAULT '{}',
  reason TEXT NOT NULL DEFAULT '',
  run_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_evidence_canary_latest
  ON evidence_canary_runs(job, platform, run_at);

CREATE TABLE IF NOT EXISTS evidence_route_profiles (
  route_id TEXT NOT NULL,
  platform TEXT NOT NULL,
  condition TEXT NOT NULL,
  phase TEXT NOT NULL CHECK (phase IN ('cold', 'warm', 'peak')),
  latency_ms REAL NOT NULL,
  memory_mb REAL NOT NULL DEFAULT 0,
  disk_mb REAL NOT NULL DEFAULT 0,
  cost_micros INTEGER NOT NULL DEFAULT 0,
  source TEXT NOT NULL,
  measured_at TEXT NOT NULL,
  PRIMARY KEY (route_id, platform, condition, phase)
);

CREATE TABLE IF NOT EXISTS evidence_route_rejections (
  job TEXT NOT NULL,
  route_id TEXT NOT NULL,
  version TEXT NOT NULL,
  result_sha256 TEXT NOT NULL,
  reason TEXT NOT NULL,
  PRIMARY KEY (job, route_id, version, result_sha256)
);

-- AU5/evidence/round3/summary.json. Versioned route IDs are immutable.
-- Downgrade by removing this seed and deleting only its two result hashes.
INSERT INTO evidence_route_rejections(job,route_id,version,result_sha256,reason) VALUES
 ('dictate','dictation-dictionary-v5','dictation-dictionary@v5','28575549b850d1e88303a3f164cd15908de2167b3a2501db15cdb37837dbdf55','AU5 round 3: 8 critical defects in 19 cases'),
 ('dictate','dictation-safe-dictionary-v6','dictation-safe-dictionary@v6','1551da576ee6f650964b2da34bb5836da676ceebe4dac6e8e28304aa0f6c84b3','AU5 round 3: 7 critical defects in 19 cases')
ON CONFLICT DO NOTHING;

-- A verified fixed-reference comparison admits one exact version in one
-- device cell. The immutable evidence and revoked entries remain queryable.
CREATE TABLE IF NOT EXISTS evidence_dictation_qualifications (
  result_sha256 TEXT PRIMARY KEY,
  route_id TEXT NOT NULL,
  platform TEXT NOT NULL,
  condition TEXT NOT NULL,
  receipt_json TEXT NOT NULL,
  revoked TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_dictation_qualifications_cell
  ON evidence_dictation_qualifications(platform, condition, route_id);
