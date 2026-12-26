-- Durable multi-stage preset recipes. Child execution remains in the native
-- jobs table; these rows preserve declaration snapshots and stage lineage.
CREATE TABLE IF NOT EXISTS photo_recipe (
  id TEXT PRIMARY KEY,
  operation_id TEXT NOT NULL UNIQUE,
  request_fingerprint TEXT NOT NULL,
  owner_key TEXT NOT NULL DEFAULT '',
  preset_id TEXT NOT NULL,
  snapshot_json TEXT NOT NULL,
  status TEXT NOT NULL CHECK(status IN ('running','completed','failed','cancelled')),
  current_stage INTEGER NOT NULL DEFAULT 0 CHECK(current_stage >= 0),
  final_result_ref TEXT NOT NULL DEFAULT '',
  error_text TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_photo_recipe_status_updated
  ON photo_recipe(status, updated_at, id);

CREATE TABLE IF NOT EXISTS photo_recipe_stage (
  recipe_id TEXT NOT NULL,
  stage_index INTEGER NOT NULL CHECK(stage_index >= 0),
  operation TEXT NOT NULL,
  params_json TEXT NOT NULL,
  input_ref TEXT NOT NULL DEFAULT '',
  attempt INTEGER NOT NULL DEFAULT 1 CHECK(attempt > 0),
  operation_id TEXT NOT NULL UNIQUE,
  job_id TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL CHECK(state IN ('pending','submitting','queued','running','succeeded','failed','cancelled')),
  progress INTEGER NOT NULL DEFAULT 0 CHECK(progress BETWEEN 0 AND 100),
  output_ref TEXT NOT NULL DEFAULT '',
  result_meta_json TEXT NOT NULL DEFAULT '{}',
  error_text TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  PRIMARY KEY(recipe_id, stage_index),
  FOREIGN KEY(recipe_id) REFERENCES photo_recipe(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_recipe_stage_state
  ON photo_recipe_stage(recipe_id, state, stage_index);

CREATE TABLE IF NOT EXISTS photo_recipe_stage_attempt (
  recipe_id TEXT NOT NULL,
  stage_index INTEGER NOT NULL,
  attempt INTEGER NOT NULL CHECK(attempt > 0),
  operation_id TEXT NOT NULL UNIQUE,
  job_id TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL CHECK(state IN ('submitting','queued','running','succeeded','failed','cancelled')),
  progress INTEGER NOT NULL DEFAULT 0 CHECK(progress BETWEEN 0 AND 100),
  input_ref TEXT NOT NULL DEFAULT '',
  output_ref TEXT NOT NULL DEFAULT '',
  result_meta_json TEXT NOT NULL DEFAULT '{}',
  error_text TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  PRIMARY KEY(recipe_id, stage_index, attempt),
  FOREIGN KEY(recipe_id, stage_index)
    REFERENCES photo_recipe_stage(recipe_id, stage_index) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_recipe_attempt_job
  ON photo_recipe_stage_attempt(job_id, state);
