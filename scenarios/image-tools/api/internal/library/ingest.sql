-- Every folder operation has one immutable source snapshot and one manifest.
-- Upload and comparison requests present a lease. The local folder worker
-- owns only jobs with a declared source and replays pending rows on restart.
CREATE TABLE IF NOT EXISTS photo_ingest (
  id TEXT PRIMARY KEY,
  library_id TEXT NOT NULL,
  source_folder_id TEXT NOT NULL,
  source_folder_label TEXT NOT NULL,
  settings_snapshot_json TEXT NOT NULL,
  kind TEXT NOT NULL CHECK(kind IN ('upload','compare','folder','immich','takeout')),
  source TEXT NOT NULL DEFAULT '',
  keep_copy INTEGER NOT NULL DEFAULT 1 CHECK(keep_copy IN (0,1)),
  status TEXT NOT NULL CHECK(status IN ('queued','preparing','scanning','running','completed','failed','interrupted','cancelled')),
  failure_code TEXT NOT NULL DEFAULT '',
  expected_item_count INTEGER NOT NULL DEFAULT 0 CHECK(expected_item_count>=0),
  lease_token TEXT NOT NULL DEFAULT '',
  lease_expires_at TEXT NOT NULL DEFAULT '',
  added_count INTEGER NOT NULL DEFAULT 0,
  changed_count INTEGER NOT NULL DEFAULT 0,
  unchanged_count INTEGER NOT NULL DEFAULT 0,
  excluded_count INTEGER NOT NULL DEFAULT 0,
  unsupported_count INTEGER NOT NULL DEFAULT 0,
  missing_count INTEGER NOT NULL DEFAULT 0,
  move_candidate_count INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  completed_at TEXT NOT NULL DEFAULT '',
  UNIQUE(id, library_id),
  CHECK((kind IN ('compare','upload'))=(source='')),
  FOREIGN KEY(library_id) REFERENCES photo_library(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS photo_ingest_by_folder ON photo_ingest(library_id,kind,source_folder_id,created_at DESC,id DESC);
CREATE INDEX IF NOT EXISTS photo_ingest_by_date ON photo_ingest(library_id,kind,created_at DESC,id DESC);
CREATE UNIQUE INDEX IF NOT EXISTS photo_ingest_active ON photo_ingest(library_id,source)
  WHERE source<>'' AND status IN ('queued','running');

CREATE TABLE IF NOT EXISTS photo_ingest_item (
  run_id TEXT NOT NULL,
  library_id TEXT NOT NULL,
  relative_path TEXT NOT NULL,
  size_bytes INTEGER NOT NULL DEFAULT 0 CHECK(size_bytes>=0),
  source_modified_at TEXT NOT NULL DEFAULT '',
  sha256 TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL DEFAULT 'pending' CHECK(state IN ('pending','imported','skipped','failed')),
  outcome_code TEXT NOT NULL DEFAULT '',
  error_text TEXT NOT NULL DEFAULT '',
  observed INTEGER NOT NULL DEFAULT 1 CHECK(observed IN (0,1)),
  disposition TEXT NOT NULL DEFAULT 'importable' CHECK(disposition IN ('importable','excluded','unsupported','missing')),
  outcome_state TEXT NOT NULL DEFAULT '',
  related_path TEXT NOT NULL DEFAULT '',
  asset_id TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL DEFAULT '',
  PRIMARY KEY(run_id, relative_path),
  FOREIGN KEY(run_id, library_id) REFERENCES photo_ingest(id, library_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS photo_ingest_pending ON photo_ingest_item(run_id,state,source_modified_at DESC);
CREATE INDEX IF NOT EXISTS photo_ingest_repair ON photo_ingest_item(library_id,state,updated_at DESC,run_id,relative_path);
CREATE INDEX IF NOT EXISTS photo_ingest_outcome ON photo_ingest_item(run_id,outcome_state,relative_path);

-- Import-time category work is tracked separately from byte import state so a
-- model failure never turns a successfully imported photo into a failed import.
CREATE TABLE IF NOT EXISTS photo_import_category_task (
  run_id TEXT NOT NULL,
  library_id TEXT NOT NULL,
  relative_path TEXT NOT NULL,
  asset_id TEXT NOT NULL,
  state TEXT NOT NULL CHECK(state IN ('pending','running','completed','failed')),
  error_text TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  PRIMARY KEY(run_id, relative_path),
  FOREIGN KEY(run_id, relative_path)
    REFERENCES photo_ingest_item(run_id, relative_path) ON DELETE CASCADE,
  FOREIGN KEY(asset_id, library_id)
    REFERENCES photo_asset(id, library_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_import_category_task_state
  ON photo_import_category_task(run_id, state, relative_path);
CREATE INDEX IF NOT EXISTS idx_photo_import_category_task_repair
  ON photo_import_category_task(library_id, state, updated_at DESC, run_id, relative_path);

