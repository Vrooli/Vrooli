export interface PhotoLibrary {
  id: string;
  name: string;
  timezone: string;
  default_metadata_policy: "none" | "basic" | "descriptive";
  created_at: string;
  updated_at: string;
}

export interface PhotoLibraryConfigurationImportResult {
  status: "merged";
  folders: number;
  tags: number;
  albums: number;
  subjects: number;
  saved_views: number;
  detection_policies_applied: boolean;
  pet_job_cancellation_failures: number;
}

export interface PhotoAuditEvent {
  id: string;
  library_id: string;
  event_type: string;
  quantity?: number;
  outcome?: string;
  occurred_at: string;
}

export interface PhotoAsset {
  id: string;
  library_id: string;
  sha256: string;
  blob_ref: string;
  media_type: string;
  format: string;
  width: number;
  height: number;
  orientation: number;
  size_bytes: number;
  relative_path: string;
  location_count: number;
  metadata_json?: string;
  imported_at: string;
  capture_time_utc?: string;
  media_kind?: string;
  favorite?: boolean;
  private?: boolean;
  cover?: boolean;
  lifecycle_state?: string;
  trashed_at?: string;
  things?: string[];
  words?: string;
  origin?: string;
  result_ref?: string;
  duration_ms?: number;
  preview?: string;
}

export interface PhotoAssetReview {
  library_id: string;
  asset_id: string;
  rating: number;
  favorite: boolean;
  review_state: "unreviewed" | "keep" | "reject";
  note: string;
  updated_at?: string;
}

export interface PhotoAssetReviewFilters {
  favorite?: boolean;
  review_state?: "unreviewed" | "keep" | "reject";
  min_rating?: number;
}

export interface PhotoAssetStructuralFilters {
  album_id?: string;
  subject_id?: string;
  media_kind?: "image" | "video";
  year?: number;
  month?: number;
  min_width?: number;
  max_width?: number;
  min_height?: number;
  max_height?: number;
  format?: string;
  media_type?: string;
  orientation_state?: "known" | "unknown";
}

export type PhotoAssetViewState = "active" | "trash";

export interface PhotoTag {
  id: string;
  library_id: string;
  label: string;
  assignment_source: "user" | "model";
  review_state: "suggested" | "accepted" | "rejected";
  confidence: number;
  created_at: string;
  removed_at?: string;
}

export interface PhotoImportedTagEvidence {
  label: string;
  normalized_label: string;
  source_assignment_source: "user" | "model";
  source_confidence: number;
  source_model_id: string;
  source_review_state: "suggested" | "accepted" | "rejected";
  source_created_at: string;
  source_removed_at?: string;
  evidence_status: "unverified_source";
  source_package_fingerprint: string;
  source_record_sequence: number;
  imported_at: string;
}

export type PhotoCategory =
  | "documents"
  | "people"
  | "animals"
  | "nature"
  | "food"
  | "architecture"
  | "travel"
  | "vehicles"
  | "objects"
  | "screenshots";

export interface PhotoCategoryOverride {
  library_id: string;
  asset_id: string;
  override_set: boolean;
  categories: PhotoCategory[];
  updated_at?: string;
}

export interface PhotoSubject {
  cover_region?: { x: number; y: number; width: number; height: number };
  cover_asset_id?: string;
  asset_count?: number;
  id: string;
  library_id: string;
  kind: "person" | "pet";
  label: string;
  created_at: string;
}

export interface PhotoFacePolicy {
  face_detection_enabled: boolean;
  revision: number;
  updated_at?: string;
}

export interface PhotoFaceDetection {
  id: string;
  library_id: string;
  asset_id: string;
  index: number;
  x: number;
  y: number;
  width: number;
  height: number;
  confidence: number;
  detector_id: string;
  detector_revision: string;
  subject_id?: string;
  subject_label?: string;
  created_at: string;
}

export interface PhotoImportedRegionEvidence {
  region_kind: "face" | "pet";
  evidence_status: "unverified_source";
  source_index: number;
  x: number;
  y: number;
  width: number;
  height: number;
  source_confidence: number | null;
  source_detector_id?: string;
  source_detector_revision?: string;
  source_label?: string;
  source_model_id?: string;
  source_model_version?: string;
  source_subject_kind?: "person" | "pet";
  source_subject_label?: string;
  source_subject_normalized_label?: string;
  source_created_at: string;
  source_package_fingerprint: string;
  source_record_sequence: number;
}

export interface PhotoPetPolicy {
  pet_detection_enabled: boolean;
  revision: number;
  pending_job_count: number;
  cancellation_failure_count?: number;
  updated_at?: string;
}

export interface PhotoPetDetection {
  id: string;
  library_id: string;
  asset_id: string;
  index: number;
  x: number;
  y: number;
  width: number;
  height: number;
  label: string;
  confidence?: number;
  model_id: string;
  model_version: string;
  source_job_id: string;
  subject_id?: string;
  subject_label?: string;
  created_at: string;
}

export interface PhotoSourceFolder {
  id: string;
  library_id: string;
  label: string;
  settings: PhotoFolderSettings;
  created_at: string;
  updated_at: string;
  removed_at?: string;
}

export interface PhotoSavedSearch {
  id: string;
  library_id: string;
  label: string;
  query: string;
  sort: "newest" | "oldest" | "largest" | "smallest" | "path_asc" | "path_desc" | "capture_asc" | "capture_desc";
  subject_id?: string;
  review_filters: PhotoAssetReviewFilters;
  structural_filters: PhotoAssetStructuralFilters;
  created_at: string;
  updated_at: string;
}

export interface PhotoAlbum {
  cover_asset_id?: string;
  id: string;
  library_id: string;
  label: string;
  asset_count: number;
  created_at: string;
  updated_at: string;
}

export interface PhotoFolderSettings {
  recursive: boolean;
  max_depth: number;
  preserve_hierarchy: boolean;
  suggest_categories_on_import: boolean;
  include_patterns?: string[];
  exclude_patterns?: string[];
  accepted_formats?: string[];
  default_tags?: string[];
  duplicate_handling?: "merge" | "link_only";
  metadata_policy?: "none" | "basic" | "descriptive" | "";
}

export interface PhotoSourceFolderLocation {
  relative_path: string;
  size_bytes: number;
  source_modified_at?: string;
  sha256: string;
}

export interface PhotoSourcePathRelink {
  from_relative_path: string;
  to_relative_path: string;
  sha256: string;
  size_bytes: number;
  source_modified_at: string;
}

export interface PhotoImportRun {
  id: string;
  library_id: string;
  source_folder_id: string;
  source_folder_label: string;
  settings: PhotoFolderSettings;
  status: "preparing" | "running" | "interrupted" | "completed" | "failed" | "cancelled";
  lease_token?: string;
  lease_expires_at?: string;
  total_count: number;
  imported_count: number;
  skipped_count: number;
  unsupported_count: number;
  duplicate_count: number;
  failed_count: number;
  retryable_count: number;
  pending_count: number;
  created_at: string;
  updated_at: string;
}

export const PHOTO_IMPORT_OUTCOMES = [
  "unsupported_media",
  "unsupported_format",
  "excluded_by_settings",
  "too_large",
  "image_dimensions_limit",
  "invalid_image",
  "upload_failed",
  "duplicate_linked",
] as const;

export interface PhotoImportRunItem {
  relative_path: string;
  size_bytes: number;
  state: "pending" | "imported" | "skipped" | "failed";
  outcome_code?: (typeof PHOTO_IMPORT_OUTCOMES)[number];
  error?: string;
  asset_id?: string;
  blob_ref?: string;
  category_state: "not_requested" | "pending" | "running" | "completed" | "failed";
  category_error?: string;
  updated_at: string;
}

export interface PhotoImportRepairItem {
  kind: "import" | "category";
  run_id: string;
  run_status: PhotoImportRun["status"];
  source_folder_id: string;
  source_folder_label: string;
  source_folder_removed: boolean;
  relative_path: string;
  size_bytes: number;
  outcome_code?: PhotoImportRunItem["outcome_code"];
  error?: string;
  can_retry: boolean;
  asset_id?: string;
  blob_ref?: string;
  category_state?: PhotoImportRunItem["category_state"];
  updated_at: string;
}
