-- Photo-library metadata. Pixels remain in api-core's blob store.
CREATE TABLE IF NOT EXISTS photo_library (
  id TEXT PRIMARY KEY,
  owner_key TEXT NOT NULL,
  name TEXT NOT NULL,
  timezone TEXT NOT NULL DEFAULT 'UTC',
  default_metadata_policy TEXT NOT NULL DEFAULT 'none' CHECK(default_metadata_policy IN ('none','basic','descriptive')),
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(owner_key, name),
  UNIQUE(id, owner_key)
);

CREATE TABLE IF NOT EXISTS photo_source_folder (
  id TEXT PRIMARY KEY,
  library_id TEXT NOT NULL,
  label TEXT NOT NULL,
  settings_json TEXT NOT NULL DEFAULT '{}',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  removed_at TEXT,
  UNIQUE(library_id, label),
  UNIQUE(id, library_id),
  FOREIGN KEY(library_id) REFERENCES photo_library(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_source_folder_library
  ON photo_source_folder(library_id, created_at DESC, id DESC);

-- Saved searches are collection-scoped views over the asset catalog. They do
-- not copy or duplicate photo bytes.
CREATE TABLE IF NOT EXISTS photo_saved_search (
  id TEXT PRIMARY KEY,
  library_id TEXT NOT NULL,
  label TEXT NOT NULL,
  label_key TEXT NOT NULL,
  query_text TEXT NOT NULL DEFAULT '',
  sort_order TEXT NOT NULL DEFAULT 'newest',
  subject_id TEXT,
  review_filters_json TEXT NOT NULL DEFAULT '{}',
  structural_filters_json TEXT NOT NULL DEFAULT '{}',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(library_id, label_key),
  UNIQUE(id, library_id),
  FOREIGN KEY(library_id) REFERENCES photo_library(id) ON DELETE CASCADE,
  FOREIGN KEY(subject_id, library_id) REFERENCES photo_subject(id, library_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_saved_search_library
  ON photo_saved_search(library_id, label, id);

-- Static albums are virtual groups. They keep membership rows, never photo bytes.
CREATE TABLE IF NOT EXISTS photo_album (
  id TEXT PRIMARY KEY,
  library_id TEXT NOT NULL,
  label TEXT NOT NULL,
  label_key TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(library_id, label_key),
  UNIQUE(id, library_id),
  FOREIGN KEY(library_id) REFERENCES photo_library(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_album_library
  ON photo_album(library_id, label_key, id);

-- Browser-selected imports have durable run and per-path state. Paths are
-- relative to the selected source folder; no host path or browser handle is stored.
CREATE TABLE IF NOT EXISTS photo_import_run (
  id TEXT PRIMARY KEY,
  library_id TEXT NOT NULL,
  source_folder_id TEXT NOT NULL,
  source_folder_label TEXT NOT NULL,
  status TEXT NOT NULL CHECK(status IN ('preparing','running','completed','failed','cancelled')),
  settings_snapshot_json TEXT NOT NULL,
  lease_token TEXT NOT NULL DEFAULT '',
  lease_expires_at TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(id, library_id),
  FOREIGN KEY(library_id) REFERENCES photo_library(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_import_run_library
  ON photo_import_run(library_id, created_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS photo_import_run_item (
  run_id TEXT NOT NULL,
  library_id TEXT NOT NULL,
  relative_path TEXT NOT NULL,
  size_bytes INTEGER NOT NULL CHECK(size_bytes > 0),
  source_modified_at TEXT NOT NULL DEFAULT '',
  sha256 TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL CHECK(state IN ('pending','imported','skipped','failed')),
  outcome_code TEXT NOT NULL DEFAULT '',
  error_text TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  PRIMARY KEY(run_id, relative_path),
  FOREIGN KEY(run_id, library_id)
    REFERENCES photo_import_run(id, library_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_import_run_item_state
  ON photo_import_run_item(run_id, state, relative_path);
CREATE INDEX IF NOT EXISTS idx_photo_import_run_item_repair
  ON photo_import_run_item(library_id, state, updated_at DESC, run_id, relative_path);

-- Package apply has a separate durable run because it is digest/record based,
-- not a live-folder path scan. Only bounded outcomes and source payload hashes
-- are retained; package notes, paths, and absolute local roots are not stored.
CREATE TABLE IF NOT EXISTS photo_data_import_run (
  id TEXT PRIMARY KEY,
  library_id TEXT NOT NULL,
  format_version INTEGER NOT NULL CHECK(format_version = 2),
  package_fingerprint TEXT NOT NULL CHECK(length(package_fingerprint) = 64),
  destination_folder_id TEXT NOT NULL DEFAULT '',
  expected_asset_count INTEGER NOT NULL CHECK(expected_asset_count >= 0),
  expected_record_count INTEGER NOT NULL CHECK(expected_record_count >= 0),
  review_conflict_policy TEXT NOT NULL CHECK(review_conflict_policy IN ('preserve','replace')),
  override_conflict_policy TEXT NOT NULL CHECK(override_conflict_policy IN ('preserve','replace')),
  status TEXT NOT NULL CHECK(status IN ('running','completed','cancelled')),
  lease_token TEXT NOT NULL,
  lease_expires_at TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(id, library_id),
  FOREIGN KEY(library_id) REFERENCES photo_library(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_data_import_run_library
  ON photo_data_import_run(library_id, created_at DESC, id DESC);

-- A package may preserve several source folders. The owner supplies explicit
-- label-to-folder mappings; the package never chooses a destination folder.
CREATE TABLE IF NOT EXISTS photo_data_import_folder_map (
  run_id TEXT NOT NULL,
  library_id TEXT NOT NULL,
  source_folder_label TEXT NOT NULL,
  destination_folder_id TEXT NOT NULL,
  PRIMARY KEY(run_id, source_folder_label),
  FOREIGN KEY(run_id, library_id)
    REFERENCES photo_data_import_run(id, library_id) ON DELETE CASCADE,
  FOREIGN KEY(destination_folder_id, library_id)
    REFERENCES photo_source_folder(id, library_id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS photo_data_import_record (
  run_id TEXT NOT NULL,
  library_id TEXT NOT NULL,
  record_sequence INTEGER NOT NULL CHECK(record_sequence > 0),
  asset_key TEXT NOT NULL CHECK(length(asset_key) = 71),
  record_kind TEXT NOT NULL,
  payload_sha256 TEXT NOT NULL CHECK(length(payload_sha256) = 64),
  destination_asset_id TEXT NOT NULL DEFAULT '',
  outcome TEXT NOT NULL CHECK(outcome IN ('applied','already_applied','destination_conflict','missing_asset','unsupported_kind','invalid_record','source_empty')),
  failure_code TEXT NOT NULL DEFAULT '' CHECK(failure_code IN ('','payload_invalid','unsupported_category')),
  updated_at TEXT NOT NULL,
  PRIMARY KEY(run_id, record_sequence),
  FOREIGN KEY(run_id, library_id)
    REFERENCES photo_data_import_run(id, library_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_data_import_record_asset
  ON photo_data_import_record(run_id, asset_key, record_sequence);

CREATE TABLE IF NOT EXISTS photo_data_import_asset (
  run_id TEXT NOT NULL,
  library_id TEXT NOT NULL,
  asset_sequence INTEGER NOT NULL CHECK(asset_sequence > 0),
  asset_key TEXT NOT NULL CHECK(length(asset_key) = 71),
  sha256 TEXT NOT NULL CHECK(length(sha256) = 64),
  size_bytes INTEGER NOT NULL CHECK(size_bytes > 0 AND size_bytes <= 67108864),
  format TEXT NOT NULL CHECK(format IN ('jpeg','png','gif','webp','avif','heic','tiff','bmp')),
  state TEXT NOT NULL CHECK(state IN ('pending','already_present','imported','destination_conflict')),
  outcome_code TEXT NOT NULL DEFAULT '' CHECK(outcome_code IN ('','size_mismatch','destination_trashed')),
  destination_asset_id TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL,
  PRIMARY KEY(run_id, asset_sequence),
  UNIQUE(run_id, asset_key),
  FOREIGN KEY(run_id, library_id)
    REFERENCES photo_data_import_run(id, library_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_data_import_asset_state
  ON photo_data_import_asset(run_id, state, asset_sequence);

CREATE TABLE IF NOT EXISTS photo_asset (
  id TEXT PRIMARY KEY,
  library_id TEXT NOT NULL,
  sha256 TEXT NOT NULL,
  media_kind TEXT NOT NULL CHECK(media_kind = 'image'),
  media_type TEXT NOT NULL,
  format TEXT NOT NULL,
  width INTEGER NOT NULL CHECK(width > 0),
  height INTEGER NOT NULL CHECK(height > 0),
  exif_orientation INTEGER NOT NULL DEFAULT 0 CHECK(exif_orientation BETWEEN 0 AND 8),
  size_bytes INTEGER NOT NULL CHECK(size_bytes > 0),
  blob_ref TEXT NOT NULL,
  metadata_json TEXT NOT NULL DEFAULT '{}',
  lifecycle_state TEXT NOT NULL DEFAULT 'active' CHECK(lifecycle_state IN ('active','trashed')),
  trashed_at TEXT NOT NULL DEFAULT '',
  imported_at TEXT NOT NULL,
  UNIQUE(library_id, sha256),
  UNIQUE(id, library_id),
  FOREIGN KEY(library_id) REFERENCES photo_library(id) ON DELETE CASCADE
);

-- A data export run freezes collection configuration, asset inventory, and
-- portable catalog relationships in one SQLite transaction without copying
-- image bytes. Blob references stay in photo_asset and are resolved only by
-- owner-checked transfer handlers.
CREATE TABLE IF NOT EXISTS photo_data_export_run (
  id TEXT PRIMARY KEY,
  library_id TEXT NOT NULL,
  format_version INTEGER NOT NULL CHECK(format_version = 1),
  status TEXT NOT NULL CHECK(status IN ('snapshot_ready')),
  library_name TEXT NOT NULL,
  timezone TEXT NOT NULL,
  total_count INTEGER NOT NULL DEFAULT 0 CHECK(total_count >= 0),
  catalog_snapshot_version INTEGER NOT NULL DEFAULT 0 CHECK(catalog_snapshot_version IN (0,1)),
  record_count INTEGER NOT NULL DEFAULT 0 CHECK(record_count >= 0),
  configuration_json TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  UNIQUE(id,library_id),
  FOREIGN KEY(library_id) REFERENCES photo_library(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_data_export_run_page
  ON photo_data_export_run(library_id,created_at DESC,id DESC);

CREATE TABLE IF NOT EXISTS photo_data_export_item (
  run_id TEXT NOT NULL,
  library_id TEXT NOT NULL,
  asset_id TEXT NOT NULL,
  expected_sha256 TEXT NOT NULL,
  size_bytes INTEGER NOT NULL CHECK(size_bytes > 0),
  media_kind TEXT NOT NULL,
  media_type TEXT NOT NULL,
  format TEXT NOT NULL,
  width INTEGER NOT NULL,
  height INTEGER NOT NULL,
  orientation INTEGER NOT NULL,
  metadata_json TEXT NOT NULL,
  capture_time_utc TEXT NOT NULL DEFAULT '',
  imported_at TEXT NOT NULL,
  relative_path TEXT NOT NULL DEFAULT '',
  lifecycle_state TEXT NOT NULL CHECK(lifecycle_state IN ('active','trashed')),
  PRIMARY KEY(run_id,asset_id),
  FOREIGN KEY(run_id,library_id)
    REFERENCES photo_data_export_run(id,library_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_data_export_item_page
  ON photo_data_export_item(run_id,asset_id);

-- Portable relation DTOs use labels/kinds instead of source database IDs.
-- Sequence ordering makes an immutable snapshot streamable without imposing
-- per-photo fan-out or a response-sized manifest bound.
CREATE TABLE IF NOT EXISTS photo_data_export_record (
  sequence INTEGER PRIMARY KEY AUTOINCREMENT,
  run_id TEXT NOT NULL,
  library_id TEXT NOT NULL,
  asset_key TEXT NOT NULL,
  record_kind TEXT NOT NULL,
  payload_json TEXT NOT NULL,
  FOREIGN KEY(run_id,library_id)
    REFERENCES photo_data_export_run(id,library_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_data_export_record_page
  ON photo_data_export_record(run_id,sequence);

-- Owner-started, library-wide metadata backfills snapshot catalog IDs and
-- digests. Blob references remain private to server-side work items.
CREATE TABLE IF NOT EXISTS photo_metadata_reindex_run (
  id TEXT PRIMARY KEY,
  library_id TEXT NOT NULL,
  policy TEXT NOT NULL CHECK(policy IN ('basic','descriptive')),
  timezone TEXT NOT NULL DEFAULT 'UTC',
  extractor_version TEXT NOT NULL,
  parser_version TEXT NOT NULL,
  status TEXT NOT NULL CHECK(status IN ('pending','running','completed','completed_with_failures','cancelled')),
  total_count INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  completed_at TEXT,
  UNIQUE(id,library_id),
  FOREIGN KEY(library_id) REFERENCES photo_library(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_metadata_reindex_library
  ON photo_metadata_reindex_run(library_id,created_at DESC,id DESC);

CREATE TABLE IF NOT EXISTS photo_metadata_reindex_item (
  run_id TEXT NOT NULL,
  library_id TEXT NOT NULL,
  asset_id TEXT NOT NULL,
  expected_sha256 TEXT NOT NULL,
  state TEXT NOT NULL CHECK(state IN ('pending','processing','complete','failed')),
  failure_code TEXT NOT NULL DEFAULT '' CHECK(length(failure_code)<=64),
  lease_token TEXT NOT NULL DEFAULT '',
  lease_expires_at TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  PRIMARY KEY(run_id,asset_id),
  FOREIGN KEY(run_id,library_id) REFERENCES photo_metadata_reindex_run(id,library_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_metadata_reindex_item_page
  ON photo_metadata_reindex_item(run_id,state,asset_id);

-- Thumbnail derivatives are disposable cache artifacts. Runs and item
-- checkpoints live with the photo catalog; blob bytes remain in api-core's
-- cache class and are verified again whenever a ready item is served.
CREATE TABLE IF NOT EXISTS photo_thumbnail_index_run (
  id TEXT PRIMARY KEY,
  library_id TEXT NOT NULL,
  spec_version TEXT NOT NULL,
  status TEXT NOT NULL CHECK(status IN ('pending','running','paused','completed','completed_with_failures','canceling','cancelled','failed')),
  total_count INTEGER NOT NULL DEFAULT 0 CHECK(total_count >= 0),
  submission_attempt INTEGER NOT NULL DEFAULT 1 CHECK(submission_attempt > 0),
  job_id TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  completed_at TEXT,
  UNIQUE(id,library_id),
  FOREIGN KEY(library_id) REFERENCES photo_library(id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_photo_thumbnail_active_library
  ON photo_thumbnail_index_run(library_id,spec_version)
  WHERE status IN ('pending','running','paused','canceling');
CREATE INDEX IF NOT EXISTS idx_photo_thumbnail_run_page
  ON photo_thumbnail_index_run(library_id,created_at DESC,id DESC);

CREATE TABLE IF NOT EXISTS photo_thumbnail_index_item (
  run_id TEXT NOT NULL,
  library_id TEXT NOT NULL,
  asset_id TEXT NOT NULL,
  expected_sha256 TEXT NOT NULL,
  spec_version TEXT NOT NULL,
  state TEXT NOT NULL CHECK(state IN ('pending','processing','ready','failed','cancelled')),
  failure_code TEXT NOT NULL DEFAULT '' CHECK(length(failure_code)<=64),
  attempts INTEGER NOT NULL DEFAULT 0 CHECK(attempts >= 0),
  lease_token TEXT NOT NULL DEFAULT '',
  lease_expires_at TEXT NOT NULL DEFAULT '',
  artifact_bytes INTEGER NOT NULL DEFAULT 0 CHECK(artifact_bytes >= 0),
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  PRIMARY KEY(run_id,asset_id),
  FOREIGN KEY(run_id,library_id)
    REFERENCES photo_thumbnail_index_run(id,library_id) ON DELETE CASCADE,
  FOREIGN KEY(asset_id,library_id)
    REFERENCES photo_asset(id,library_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_thumbnail_item_claim
  ON photo_thumbnail_index_item(run_id,state,lease_expires_at,asset_id);
CREATE INDEX IF NOT EXISTS idx_photo_thumbnail_item_status
  ON photo_thumbnail_index_item(library_id,asset_id,spec_version,updated_at DESC);

CREATE TABLE IF NOT EXISTS photo_asset_review (
  library_id TEXT NOT NULL,
  asset_id TEXT NOT NULL,
  rating INTEGER NOT NULL DEFAULT 0 CHECK(rating BETWEEN 0 AND 5),
  favorite INTEGER NOT NULL DEFAULT 0 CHECK(favorite IN (0,1)),
  review_state TEXT NOT NULL DEFAULT 'unreviewed'
    CHECK(review_state IN ('unreviewed','keep','reject')),
  note TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL,
  PRIMARY KEY(library_id, asset_id),
  FOREIGN KEY(asset_id, library_id)
    REFERENCES photo_asset(id, library_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_asset_library_imported
  ON photo_asset(library_id, imported_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_photo_asset_library_dimensions
  ON photo_asset(library_id, width, height, id);
CREATE INDEX IF NOT EXISTS idx_photo_asset_unknown_orientation
  ON photo_asset(library_id, id) WHERE exif_orientation=0;

CREATE TABLE IF NOT EXISTS photo_album_asset (
  album_id TEXT NOT NULL,
  library_id TEXT NOT NULL,
  asset_id TEXT NOT NULL,
  added_at TEXT NOT NULL,
  PRIMARY KEY(album_id, asset_id),
  FOREIGN KEY(album_id, library_id) REFERENCES photo_album(id, library_id) ON DELETE CASCADE,
  FOREIGN KEY(asset_id, library_id) REFERENCES photo_asset(id, library_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_album_asset_asset
  ON photo_album_asset(library_id, asset_id, album_id);

CREATE TABLE IF NOT EXISTS photo_asset_location (
  id TEXT PRIMARY KEY,
  library_id TEXT NOT NULL,
  source_folder_id TEXT NOT NULL,
  asset_id TEXT NOT NULL,
  relative_path TEXT NOT NULL,
  source_modified_at TEXT NOT NULL DEFAULT '',
  imported_at TEXT NOT NULL,
  UNIQUE(source_folder_id, relative_path),
  FOREIGN KEY(source_folder_id, library_id)
    REFERENCES photo_source_folder(id, library_id) ON DELETE CASCADE,
  FOREIGN KEY(asset_id, library_id)
    REFERENCES photo_asset(id, library_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_asset_location_asset
  ON photo_asset_location(library_id, asset_id, relative_path);

-- Folder reconciliation records metadata observed through an explicit
-- browser/CLI scan, or a path-free pre-enumeration access failure. A path can
-- be called missing only after the manifest is complete; access failures and
-- incomplete reports never produce missing outcomes. Unavailable rows use the
-- existing interrupted DB status plus failure_code; the API projects them as
-- the distinct unavailable status.
CREATE TABLE IF NOT EXISTS photo_folder_reconciliation (
  id TEXT PRIMARY KEY,
  library_id TEXT NOT NULL,
  source_folder_id TEXT NOT NULL,
  source_folder_label TEXT NOT NULL,
  settings_snapshot_json TEXT NOT NULL,
  status TEXT NOT NULL CHECK(status IN ('scanning','completed','interrupted')),
  failure_code TEXT NOT NULL DEFAULT '' CHECK(failure_code IN ('','permission_denied','unavailable')),
  expected_item_count INTEGER NOT NULL CHECK(expected_item_count>=0),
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
  FOREIGN KEY(source_folder_id, library_id) REFERENCES photo_source_folder(id, library_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_folder_reconciliation_folder
  ON photo_folder_reconciliation(library_id, source_folder_id, created_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS photo_folder_reconciliation_item (
  run_id TEXT NOT NULL,
  library_id TEXT NOT NULL,
  relative_path TEXT NOT NULL,
  observed INTEGER NOT NULL CHECK(observed IN (0,1)),
  disposition TEXT NOT NULL CHECK(disposition IN ('importable','excluded','unsupported','missing')),
  outcome_state TEXT NOT NULL DEFAULT '',
  related_path TEXT NOT NULL DEFAULT '',
  size_bytes INTEGER NOT NULL DEFAULT 0 CHECK(size_bytes>=0),
  source_modified_at TEXT NOT NULL DEFAULT '',
  sha256 TEXT NOT NULL DEFAULT '',
  outcome_code TEXT NOT NULL DEFAULT '',
  asset_id TEXT NOT NULL DEFAULT '',
  PRIMARY KEY(run_id, relative_path),
  FOREIGN KEY(run_id, library_id) REFERENCES photo_folder_reconciliation(id, library_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_folder_reconciliation_item_state
  ON photo_folder_reconciliation_item(run_id, outcome_state, relative_path);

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
    REFERENCES photo_import_run_item(run_id, relative_path) ON DELETE CASCADE,
  FOREIGN KEY(asset_id, library_id)
    REFERENCES photo_asset(id, library_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_import_category_task_state
  ON photo_import_category_task(run_id, state, relative_path);
CREATE INDEX IF NOT EXISTS idx_photo_import_category_task_repair
  ON photo_import_category_task(library_id, state, updated_at DESC, run_id, relative_path);

CREATE TABLE IF NOT EXISTS photo_category_suggestion (
  id TEXT PRIMARY KEY,
  library_id TEXT NOT NULL,
  asset_id TEXT NOT NULL,
  category TEXT NOT NULL,
  evidence_labels_json TEXT NOT NULL DEFAULT '[]',
  confidence REAL NOT NULL CHECK(confidence >= 0.0 AND confidence <= 1.0),
  model_id TEXT NOT NULL,
  model_version TEXT NOT NULL DEFAULT '',
  artifact_identity_status TEXT NOT NULL DEFAULT 'unavailable',
  artifact_id TEXT NOT NULL DEFAULT '',
  artifact_revision TEXT NOT NULL DEFAULT '',
  artifact_digest_kind TEXT NOT NULL DEFAULT '',
  artifact_digest TEXT NOT NULL DEFAULT '',
  source_job_id TEXT NOT NULL DEFAULT '',
  review_state TEXT NOT NULL DEFAULT 'suggested'
    CHECK(review_state IN ('suggested', 'accepted', 'rejected')),
  created_at TEXT NOT NULL,
  UNIQUE(asset_id, category, model_id, model_version),
  FOREIGN KEY(asset_id, library_id)
    REFERENCES photo_asset(id, library_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_category_suggestion_asset
  ON photo_category_suggestion(library_id, asset_id, review_state);

-- Imported category output remains portable source evidence. It is never
-- treated as a locally verified suggestion or included in review aggregates.
CREATE TABLE IF NOT EXISTS photo_imported_category_evidence (
  library_id TEXT NOT NULL,
  asset_id TEXT NOT NULL,
  source_package_fingerprint TEXT NOT NULL CHECK(length(source_package_fingerprint) = 64),
  source_record_sequence INTEGER NOT NULL CHECK(source_record_sequence > 0),
  source_asset_key TEXT NOT NULL CHECK(length(source_asset_key) = 71),
  source_payload_sha256 TEXT NOT NULL CHECK(length(source_payload_sha256) = 64),
  evidence_status TEXT NOT NULL DEFAULT 'unverified_source' CHECK(evidence_status = 'unverified_source'),
  category TEXT NOT NULL,
  evidence_labels_json TEXT NOT NULL DEFAULT '[]',
  source_confidence REAL NOT NULL CHECK(source_confidence >= 0.0 AND source_confidence <= 1.0),
  source_model_id TEXT NOT NULL,
  source_model_version TEXT NOT NULL DEFAULT '',
  source_artifact_identity_claim TEXT NOT NULL DEFAULT '' CHECK(source_artifact_identity_claim IN ('', 'verified', 'unavailable')),
  source_artifact_id TEXT NOT NULL DEFAULT '',
  source_artifact_revision TEXT NOT NULL DEFAULT '',
  source_artifact_digest_kind TEXT NOT NULL DEFAULT '',
  source_artifact_digest TEXT NOT NULL DEFAULT '',
  source_review_state TEXT NOT NULL CHECK(source_review_state IN ('suggested', 'accepted', 'rejected')),
  source_created_at TEXT NOT NULL DEFAULT '',
  imported_at TEXT NOT NULL,
  PRIMARY KEY(library_id, source_package_fingerprint, source_record_sequence),
  FOREIGN KEY(asset_id, library_id)
    REFERENCES photo_asset(id, library_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_imported_category_evidence_asset
  ON photo_imported_category_evidence(library_id, asset_id, category, imported_at, source_package_fingerprint, source_record_sequence);

-- Imported model/rejected/tombstoned tag claims remain source evidence. They
-- never create or remove a destination photo_asset_tag assignment.
CREATE TABLE IF NOT EXISTS photo_imported_tag_evidence (
  library_id TEXT NOT NULL,
  asset_id TEXT NOT NULL,
  source_package_fingerprint TEXT NOT NULL CHECK(length(source_package_fingerprint) = 64),
  source_record_sequence INTEGER NOT NULL CHECK(source_record_sequence > 0),
  source_asset_key TEXT NOT NULL CHECK(length(source_asset_key) = 71),
  source_payload_sha256 TEXT NOT NULL CHECK(length(source_payload_sha256) = 64),
  evidence_status TEXT NOT NULL DEFAULT 'unverified_source' CHECK(evidence_status = 'unverified_source'),
  label TEXT NOT NULL,
  normalized_label TEXT NOT NULL,
  source_assignment_source TEXT NOT NULL CHECK(source_assignment_source IN ('user', 'model')),
  source_confidence REAL NOT NULL CHECK(source_confidence >= 0.0 AND source_confidence <= 1.0),
  source_model_id TEXT NOT NULL DEFAULT '',
  source_review_state TEXT NOT NULL CHECK(source_review_state IN ('suggested', 'accepted', 'rejected')),
  source_created_at TEXT NOT NULL,
  source_removed_at TEXT NOT NULL DEFAULT '',
  imported_at TEXT NOT NULL,
  PRIMARY KEY(library_id, source_package_fingerprint, source_record_sequence),
  FOREIGN KEY(asset_id, library_id)
    REFERENCES photo_asset(id, library_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_imported_tag_evidence_asset
  ON photo_imported_tag_evidence(library_id, asset_id, normalized_label, imported_at, source_package_fingerprint, source_record_sequence);

-- Imported detection regions are portable source claims, not destination model
-- outputs. Optional subject labels remain descriptive and never create links.
CREATE TABLE IF NOT EXISTS photo_imported_region_evidence (
  library_id TEXT NOT NULL,
  asset_id TEXT NOT NULL,
  source_package_fingerprint TEXT NOT NULL CHECK(length(source_package_fingerprint) = 64),
  source_record_sequence INTEGER NOT NULL CHECK(source_record_sequence > 0),
  source_asset_key TEXT NOT NULL CHECK(length(source_asset_key) = 71),
  source_payload_sha256 TEXT NOT NULL CHECK(length(source_payload_sha256) = 64),
  evidence_status TEXT NOT NULL DEFAULT 'unverified_source' CHECK(evidence_status = 'unverified_source'),
  region_kind TEXT NOT NULL CHECK(region_kind IN ('face', 'pet')),
  source_index INTEGER NOT NULL CHECK(source_index >= 0),
  x REAL NOT NULL CHECK(x >= 0.0 AND x <= 1.0),
  y REAL NOT NULL CHECK(y >= 0.0 AND y <= 1.0),
  width REAL NOT NULL CHECK(width > 0.0 AND x + width <= 1.000001),
  height REAL NOT NULL CHECK(height > 0.0 AND y + height <= 1.000001),
  source_confidence REAL CHECK(source_confidence IS NULL OR (source_confidence >= 0.0 AND source_confidence <= 1.0)),
  source_detector_id TEXT NOT NULL DEFAULT '',
  source_detector_revision TEXT NOT NULL DEFAULT '',
  source_label TEXT NOT NULL DEFAULT '',
  source_model_id TEXT NOT NULL DEFAULT '',
  source_model_version TEXT NOT NULL DEFAULT '',
  source_subject_kind TEXT NOT NULL DEFAULT '' CHECK(source_subject_kind IN ('', 'person', 'pet')),
  source_subject_label TEXT NOT NULL DEFAULT '',
  source_subject_normalized_label TEXT NOT NULL DEFAULT '',
  source_created_at TEXT NOT NULL,
  imported_at TEXT NOT NULL,
  PRIMARY KEY(library_id, source_package_fingerprint, source_record_sequence),
  FOREIGN KEY(asset_id, library_id)
    REFERENCES photo_asset(id, library_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_imported_region_evidence_asset
  ON photo_imported_region_evidence(library_id, asset_id, region_kind, source_index, imported_at, source_package_fingerprint, source_record_sequence);

-- Source metadata and lifecycle state stay reviewable without changing the
-- destination asset metadata, import time, or active/trash lifecycle.
CREATE TABLE IF NOT EXISTS photo_imported_asset_state_evidence (
  library_id TEXT NOT NULL,
  asset_id TEXT NOT NULL,
  source_package_fingerprint TEXT NOT NULL CHECK(length(source_package_fingerprint) = 64),
  source_record_sequence INTEGER NOT NULL CHECK(source_record_sequence > 0),
  source_asset_key TEXT NOT NULL CHECK(length(source_asset_key) = 71),
  source_payload_sha256 TEXT NOT NULL CHECK(length(source_payload_sha256) = 64),
  evidence_status TEXT NOT NULL DEFAULT 'unverified_source' CHECK(evidence_status = 'unverified_source'),
  source_media_kind TEXT NOT NULL,
  source_media_type TEXT NOT NULL,
  source_format TEXT NOT NULL,
  source_width INTEGER NOT NULL CHECK(source_width >= 0),
  source_height INTEGER NOT NULL CHECK(source_height >= 0),
  source_orientation INTEGER NOT NULL CHECK(source_orientation >= 0),
  source_metadata_json TEXT NOT NULL CHECK(json_valid(source_metadata_json) AND json_type(source_metadata_json) = 'object'),
  source_capture_time_utc TEXT NOT NULL DEFAULT '',
  source_imported_at TEXT NOT NULL,
  source_lifecycle_state TEXT NOT NULL CHECK(source_lifecycle_state IN ('active', 'trash')),
  imported_at TEXT NOT NULL,
  PRIMARY KEY(library_id, source_package_fingerprint, source_record_sequence),
  FOREIGN KEY(asset_id, library_id)
    REFERENCES photo_asset(id, library_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_imported_asset_state_evidence_asset
  ON photo_imported_asset_state_evidence(library_id, asset_id, imported_at, source_package_fingerprint, source_record_sequence);

-- A user-authored category list takes precedence over all model suggestions.
-- An empty list is an intentional override; deleting the row restores suggestions.
CREATE TABLE IF NOT EXISTS photo_asset_category_override (
  library_id TEXT NOT NULL,
  asset_id TEXT NOT NULL,
  categories_json TEXT NOT NULL DEFAULT '[]',
  updated_at TEXT NOT NULL,
  PRIMARY KEY(library_id, asset_id),
  FOREIGN KEY(asset_id, library_id)
    REFERENCES photo_asset(id, library_id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS photo_tag (
  id TEXT PRIMARY KEY,
  library_id TEXT NOT NULL,
  label TEXT NOT NULL,
  normalized_label TEXT NOT NULL,
  created_at TEXT NOT NULL,
  UNIQUE(library_id, normalized_label),
  UNIQUE(id, library_id),
  FOREIGN KEY(library_id) REFERENCES photo_library(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS photo_asset_tag (
  library_id TEXT NOT NULL,
  asset_id TEXT NOT NULL,
  tag_id TEXT NOT NULL,
  assignment_source TEXT NOT NULL CHECK(assignment_source IN ('user', 'model')),
  confidence REAL NOT NULL DEFAULT 1.0 CHECK(confidence >= 0.0 AND confidence <= 1.0),
  model_id TEXT NOT NULL DEFAULT '',
  review_state TEXT NOT NULL DEFAULT 'accepted'
    CHECK(review_state IN ('suggested', 'accepted', 'rejected')),
  created_at TEXT NOT NULL,
  removed_at TEXT,
  PRIMARY KEY(asset_id, tag_id, assignment_source),
  FOREIGN KEY(asset_id, library_id)
    REFERENCES photo_asset(id, library_id) ON DELETE CASCADE,
  FOREIGN KEY(tag_id, library_id)
    REFERENCES photo_tag(id, library_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_asset_tag_library_tag_state
  ON photo_asset_tag(library_id, tag_id, assignment_source, removed_at, review_state);

-- Named people and pets are owner-authored collection groups. Model-generated
-- identity embeddings and matching suggestions are intentionally separate.
CREATE TABLE IF NOT EXISTS photo_subject (
  id TEXT PRIMARY KEY,
  library_id TEXT NOT NULL,
  kind TEXT NOT NULL CHECK(kind IN ('person', 'pet')),
  label TEXT NOT NULL,
  normalized_label TEXT NOT NULL,
  created_at TEXT NOT NULL,
  UNIQUE(library_id, kind, normalized_label),
  UNIQUE(id, library_id),
  FOREIGN KEY(library_id) REFERENCES photo_library(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_subject_library
  ON photo_subject(library_id, kind, normalized_label);

CREATE TABLE IF NOT EXISTS photo_asset_subject (
  library_id TEXT NOT NULL,
  asset_id TEXT NOT NULL,
  subject_id TEXT NOT NULL,
  assignment_source TEXT NOT NULL DEFAULT 'user' CHECK(assignment_source = 'user'),
  created_at TEXT NOT NULL,
  PRIMARY KEY(asset_id, subject_id),
  FOREIGN KEY(asset_id, library_id)
    REFERENCES photo_asset(id, library_id) ON DELETE CASCADE,
  FOREIGN KEY(subject_id, library_id)
    REFERENCES photo_subject(id, library_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_asset_subject_subject
  ON photo_asset_subject(library_id, subject_id, created_at DESC, asset_id);

-- Face regions are anonymous local detections. Persist them only after the
-- collection owner explicitly enables face indexing; subject links are manual.
CREATE TABLE IF NOT EXISTS photo_library_face_policy (
  library_id TEXT PRIMARY KEY,
  enabled INTEGER NOT NULL DEFAULT 0 CHECK(enabled IN (0,1)),
  revision INTEGER NOT NULL DEFAULT 1 CHECK(revision > 0),
  updated_at TEXT NOT NULL,
  FOREIGN KEY(library_id) REFERENCES photo_library(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS photo_face_detection (
  id TEXT PRIMARY KEY,
  library_id TEXT NOT NULL,
  asset_id TEXT NOT NULL,
  face_index INTEGER NOT NULL CHECK(face_index >= 0),
  x REAL NOT NULL CHECK(x >= 0.0 AND x <= 1.0),
  y REAL NOT NULL CHECK(y >= 0.0 AND y <= 1.0),
  width REAL NOT NULL CHECK(width > 0.0 AND width <= 1.0),
  height REAL NOT NULL CHECK(height > 0.0 AND height <= 1.0),
  confidence REAL NOT NULL CHECK(confidence >= 0.0 AND confidence <= 1.0),
  detector_id TEXT NOT NULL,
  detector_revision TEXT NOT NULL,
  created_at TEXT NOT NULL,
  UNIQUE(asset_id, face_index),
  UNIQUE(id, library_id, asset_id),
  FOREIGN KEY(asset_id, library_id)
    REFERENCES photo_asset(id, library_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_face_detection_asset
  ON photo_face_detection(library_id, asset_id, face_index);

CREATE TABLE IF NOT EXISTS photo_face_subject (
  library_id TEXT NOT NULL,
  asset_id TEXT NOT NULL,
  face_id TEXT NOT NULL,
  subject_id TEXT NOT NULL,
  created_at TEXT NOT NULL,
  PRIMARY KEY(face_id),
  FOREIGN KEY(face_id, library_id, asset_id)
    REFERENCES photo_face_detection(id, library_id, asset_id) ON DELETE CASCADE,
  FOREIGN KEY(subject_id, library_id)
    REFERENCES photo_subject(id, library_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_face_subject_subject
  ON photo_face_subject(library_id, subject_id, created_at DESC);

-- Animal-region suggestions are separate from identity matching. They are
-- stored only after collection opt-in and remain unassigned until owner review.
CREATE TABLE IF NOT EXISTS photo_library_pet_policy (
  library_id TEXT PRIMARY KEY,
  enabled INTEGER NOT NULL DEFAULT 0 CHECK(enabled IN (0,1)),
  revision INTEGER NOT NULL DEFAULT 1 CHECK(revision > 0),
  updated_at TEXT NOT NULL,
  FOREIGN KEY(library_id) REFERENCES photo_library(id) ON DELETE CASCADE
);

-- Identity policy and manual curation history. Only opaque IDs and bounded
-- action metadata are retained; labels, paths, geometry, pixels, and vectors
-- are deliberately excluded. Events are inserted in the mutation transaction.
CREATE TABLE IF NOT EXISTS photo_library_audit_event (
  id TEXT PRIMARY KEY,
  library_id TEXT NOT NULL,
  event_type TEXT NOT NULL,
  target_id TEXT NOT NULL DEFAULT '',
  related_id TEXT NOT NULL DEFAULT '',
  quantity INTEGER NOT NULL DEFAULT 0 CHECK(quantity >= 0),
  outcome TEXT NOT NULL DEFAULT '',
  occurred_at TEXT NOT NULL,
  FOREIGN KEY(library_id) REFERENCES photo_library(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_library_audit_event_page
  ON photo_library_audit_event(library_id, occurred_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS photo_pet_detection (
  id TEXT PRIMARY KEY,
  library_id TEXT NOT NULL,
  asset_id TEXT NOT NULL,
  detection_index INTEGER NOT NULL CHECK(detection_index >= 0),
  x REAL NOT NULL CHECK(x >= 0.0 AND x <= 1.0),
  y REAL NOT NULL CHECK(y >= 0.0 AND y <= 1.0),
  width REAL NOT NULL CHECK(width > 0.0 AND width <= 1.0),
  height REAL NOT NULL CHECK(height > 0.0 AND height <= 1.0),
  label TEXT NOT NULL,
  confidence REAL CHECK(confidence IS NULL OR (confidence >= 0.0 AND confidence <= 1.0)),
  model_id TEXT NOT NULL,
  model_version TEXT NOT NULL DEFAULT '',
  source_job_id TEXT NOT NULL,
  created_at TEXT NOT NULL,
  UNIQUE(asset_id, detection_index),
  UNIQUE(id, library_id, asset_id),
  FOREIGN KEY(asset_id, library_id)
    REFERENCES photo_asset(id, library_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_pet_detection_asset
  ON photo_pet_detection(library_id, asset_id, detection_index);

CREATE TABLE IF NOT EXISTS photo_pet_detection_subject (
  library_id TEXT NOT NULL,
  asset_id TEXT NOT NULL,
  detection_id TEXT NOT NULL,
  subject_id TEXT NOT NULL,
  created_at TEXT NOT NULL,
  PRIMARY KEY(detection_id),
  FOREIGN KEY(detection_id, library_id, asset_id)
    REFERENCES photo_pet_detection(id, library_id, asset_id) ON DELETE CASCADE,
  FOREIGN KEY(subject_id, library_id)
    REFERENCES photo_subject(id, library_id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_pet_detection_subject_subject
  ON photo_pet_detection_subject(library_id, subject_id, created_at DESC);

-- Durable references let disabling pet-region organization cancel jobs that
-- were admitted under the previous policy revision.
CREATE TABLE IF NOT EXISTS photo_pet_detection_job (
  job_id TEXT PRIMARY KEY,
  library_id TEXT NOT NULL,
  asset_id TEXT NOT NULL,
  policy_revision INTEGER NOT NULL CHECK(policy_revision > 0),
  created_at TEXT NOT NULL,
  FOREIGN KEY(asset_id, library_id)
    REFERENCES photo_asset(id, library_id) ON DELETE CASCADE,
  FOREIGN KEY(library_id) REFERENCES photo_library(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_pet_detection_job_library
  ON photo_pet_detection_job(library_id, created_at, job_id);

-- A reservation exists before the shared AI queue accepts the job. The
-- dispatcher claims it immediately before model admission, closing the
-- submit-to-registration policy race without changing generic AI payloads.
CREATE TABLE IF NOT EXISTS photo_pet_detection_reservation (
  operation_id TEXT PRIMARY KEY,
  library_id TEXT NOT NULL,
  asset_id TEXT NOT NULL,
  policy_revision INTEGER NOT NULL CHECK(policy_revision > 0),
  job_id TEXT UNIQUE,
  state TEXT NOT NULL CHECK(state IN ('reserved','claimed','revoked')),
  created_at TEXT NOT NULL,
  FOREIGN KEY(asset_id, library_id)
    REFERENCES photo_asset(id, library_id) ON DELETE CASCADE,
  FOREIGN KEY(library_id) REFERENCES photo_library(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_photo_pet_detection_reservation_library
  ON photo_pet_detection_reservation(library_id, state, created_at, operation_id);
