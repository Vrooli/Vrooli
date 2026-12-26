CREATE TABLE IF NOT EXISTS photo_data_import_asset (
  run_id TEXT NOT NULL,
  library_id TEXT NOT NULL,
  asset_sequence INTEGER NOT NULL CHECK(asset_sequence > 0),
  asset_key TEXT NOT NULL CHECK(length(asset_key) = 71),
  sha256 TEXT NOT NULL CHECK(length(sha256) = 64),
  size_bytes INTEGER NOT NULL CHECK(size_bytes > 0 AND size_bytes <= 67108864),
  format TEXT NOT NULL CHECK(format IN ('jpeg','png','gif','webp','avif','heic','tiff','bmp', 'mp4', 'mov', 'webm')),
  state TEXT NOT NULL CHECK(state IN ('pending','already_present','imported','destination_conflict')),
  outcome_code TEXT NOT NULL DEFAULT '' CHECK(outcome_code IN ('','size_mismatch','destination_trashed')),
  destination_asset_id TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL,
  private INTEGER NOT NULL DEFAULT 0 CHECK(private IN (0,1)),
  PRIMARY KEY(run_id, asset_sequence),
  UNIQUE(run_id, asset_key),
  FOREIGN KEY(run_id, library_id)
    REFERENCES photo_data_import_run(id, library_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_data_import_asset_state
  ON photo_data_import_asset(run_id, state, asset_sequence);
