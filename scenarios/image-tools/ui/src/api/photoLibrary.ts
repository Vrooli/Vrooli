import { restApiUrl, uploadFile } from "./client";
import {
  isAuditEventsResponse,
  isAssetLifecycleResponse,
  isBatchAssetLifecycleResponse,
  isCountResponse,
  isDeletedDataExportResponse,
  isLibraryListResponse,
  isImportedAssetStateEvidenceResponse,
  isImportRunHeartbeatResponse,
  isMetadataReindexItemsResponse,
  isMetadataReindexPage,
  isMetadataReindexProcessResponse,
  isMetadataReindexRunResponse,
  isPhotoDataExportItemsResponse,
  isPhotoDataExportRecordsResponse,
  isPhotoDataExportRunResponse,
  isPhotoDataExportRunsResponse,
  isPhotoDataImportAssetResponse,
  isPhotoDataImportAssetsResponse,
  isPhotoDataImportPreviewResponse,
  isPhotoDataImportRecordResultsResponse,
  isPhotoDataImportRecordsResponse,
  isPhotoDataImportRunLease,
  isPhotoDataImportRunResponse,
  isPhotoDataImportRunsResponse,
  isPhotoFaceDetectionsResponse,
  isPhotoFacePolicyResponse,
  isPhotoPetDetectionsResponse,
  isPhotoPetJobResponse,
  isPhotoPetPolicyResponse,
  isPhotoCategoryJobResponse,
  isPhotoCategorySuggestionsResponse,
  isDetectedFacesResponse,
  isReviewedPhotoCategorySuggestionResponse,
  isSavedPetDetectionsResponse,
  isSavedPhotoCategorySuggestionsResponse,
  isPhotoAssetLocationsResponse,
  isPhotoAsset,
  isPhotoAssetListResponse,
  isPhotoAssetReviewResponse,
  isPhotoAssetTagsResponse,
  isPhotoAlbumAssetsResponse,
  isPhotoAlbumResponse,
  isPhotoAlbumsResponse,
  isPhotoCategoryOverrideResponse,
  isPhotoCollectionTagsResponse,
  isPhotoSavedSearchResponse,
  isPhotoSavedSearchesResponse,
  isPhotoSubjectResponse,
  isPhotoSubjectsResponse,
  isMergedPhotoSubjectResponse,
  isSplitPhotoSubjectResponse,
  isPhotoTagResponse,
  isPhotoFolderReconciliationItemsResponse,
  isPhotoFolderReconciliationRunResponse,
  isPhotoFolderReconciliationsResponse,
  isPhotoImportRepairQueueResponse,
  isPhotoImportRunItemsResponse,
  isPhotoImportRunLeaseResponse,
  isPhotoImportRunResponse,
  isPhotoImportRunsResponse,
  isPhotoImportRunWithLeaseResponse,
  isRestoredTagResponse,
  isPhotoSourceFolderLocationsResponse,
  isPhotoSourceFolderResponse,
  isPhotoSourceFoldersResponse,
  isPendingPathsResponse,
  isPhotoLibraryConfigurationImportResult,
  isPhotoLibrary,
  isThumbnailIndexRunResponse,
  isThumbnailIndexRunsResponse,
  isThumbnailRetentionResponse,
  isUnknownJSON,
  type ResponseDecoder,
} from "./photoLibraryDecoders";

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

export interface PhotoDataExportRun {
  id: string;
  library_id: string;
  format_version: number;
  catalog_snapshot_version: number;
  record_count: number;
  status: "snapshot_ready";
  library_name: string;
  timezone: string;
  total_count: number;
  created_at: string;
}

export interface PhotoDataExportRecord {
  asset_key: string;
  kind: string;
  payload: Record<string, unknown>;
}

export interface PhotoDataExportItem {
  asset_id: string;
  sha256: string;
  size_bytes: number;
  media_kind: string;
  media_type: string;
  format: string;
  width: number;
  height: number;
  orientation: number;
  metadata?: unknown;
  capture_time_utc?: string;
  imported_at: string;
  relative_path: string;
  lifecycle_state: "active" | "trashed";
}

/** Client-verified identity sent to the read-only package preview endpoint. */
export interface PhotoDataImportPreviewItem {
  asset_key: string;
  sha256: string;
  size_bytes: number;
  local_status: "verified" | "missing" | "unavailable" | "size_conflict" | "digest_conflict" | "duplicate";
}

export interface PhotoDataImportReference {
  record_sequence: number;
  asset_key: string;
  record_kind: string;
  reference_kind: "folder" | "tag" | "album" | "subject" | "category";
  label: string;
  subject_kind?: "person" | "pet";
  source_archived?: boolean;
  destination_folder_id?: string;
}

export interface PhotoDataImportAuthoredValue {
  record_sequence: number;
  asset_key: string;
  kind: "review" | "category_override";
  review?: { rating: number; favorite: boolean; review_state: string; note: string };
  category_override?: { override_set: boolean; categories: string[] };
}

export interface PhotoDataImportPreviewInput {
  items?: PhotoDataImportPreviewItem[];
  references?: PhotoDataImportReference[];
  authored_values?: PhotoDataImportAuthoredValue[];
  configuration?: unknown;
  apply_detection_policies?: boolean;
}

export interface PhotoDataImportPreviewResponse {
  destination_observation: "best_effort_during_preview";
  local_verification: "client_reported";
  apply_supported: false;
  items: Array<{
    asset_key: string;
    outcome: string;
    destination_asset_id?: string;
    sha256: string;
    size_bytes: number;
  }>;
  references: Array<PhotoDataImportReference & {
    outcome: string;
    destination_state?: string;
  }>;
  authored_values: Array<{
    record_sequence: number;
    asset_key: string;
    kind: string;
    outcome: string;
    available_choices?: string[];
  }>;
  configuration: Array<{ section: string; key: string; outcome: string }>;
}

export interface PhotoDataImportFolderMapping {
  source_folder_label: string;
  destination_folder_id: string;
}

export interface PhotoDataImportRun {
  id: string;
  library_id: string;
  format_version: number;
  package_fingerprint: string;
  destination_folder_id: string;
  expected_asset_count: number;
  expected_record_count: number;
  review_conflict_policy: "preserve" | "replace";
  override_conflict_policy: "preserve" | "replace";
  status: string;
  processed_record_count: number;
  processed_asset_count: number;
  folder_mappings?: PhotoDataImportFolderMapping[];
  created_at: string;
  updated_at: string;
}

export interface PhotoDataImportRunLease {
  run: PhotoDataImportRun;
  lease_token: string;
  lease_expires_at: string;
}

export interface PhotoDataImportRunCreateInput {
  run_id?: string;
  format_version: 2;
  package_fingerprint: string;
  destination_folder_id: string;
  expected_asset_count: number;
  expected_record_count: number;
  review_conflict_policy: "preserve" | "replace";
  override_conflict_policy: "preserve" | "replace";
  folder_mappings?: PhotoDataImportFolderMapping[];
}

export interface PhotoDataImportAssetManifestItem {
  asset_sequence: number;
  asset_key: string;
  sha256: string;
  size_bytes: number;
  format: string;
}

export interface PhotoDataImportAssetCheckpoint extends PhotoDataImportAssetManifestItem {
  state: string;
  outcome_code?: string;
  destination_asset_id?: string;
  updated_at: string;
}

export interface PhotoDataImportRecordInput {
  record_sequence: number;
  asset_key: string;
  kind: string;
  payload: unknown;
}

export interface PhotoDataImportRecordCheckpoint {
  record_sequence: number;
  asset_key: string;
  kind: string;
  destination_asset_id?: string;
  outcome: string;
  failure_code?: string;
  updated_at: string;
}

export interface PhotoDataImportRecordResult {
  record_sequence: number;
  asset_key: string;
  kind: string;
  outcome: string;
  failure_code?: string;
}

export interface PhotoAuditEvent {
  id: string;
  library_id: string;
  event_type: string;
  quantity?: number;
  outcome?: string;
  occurred_at: string;
}

export interface PhotoMetadataReindexRun {
  id: string;
  library_id: string;
  policy: "basic" | "descriptive";
  timezone: string;
  extractor_version: string;
  parser_version: string;
  status: "pending" | "running" | "completed" | "completed_with_failures" | "cancelled";
  total_count: number;
  pending_count: number;
  processing_count: number;
  complete_count: number;
  failed_count: number;
  created_at: string;
  updated_at: string;
  completed_at?: string;
}

export interface PhotoMetadataReindexItem {
  asset_id: string;
  state: "pending" | "processing" | "complete" | "failed";
  failure_code?: string;
  updated_at: string;
}

export interface PhotoThumbnailIndexRun {
  id: string;
  library_id: string;
  spec_version: string;
  status: "pending" | "running" | "paused" | "completed" | "completed_with_failures" | "canceling" | "cancelled" | "failed";
  total_count: number;
  pending_count: number;
  processing_count: number;
  ready_count: number;
  failed_count: number;
  cancelled_count: number;
  submission_attempt: number;
  job_id?: string;
  created_at: string;
  updated_at: string;
  completed_at?: string;
}

export interface PhotoThumbnailRetentionStatus {
  available: boolean;
  entry: string;
  budget_max_bytes: number;
  budget_max_age_seconds: number;
  measured_at?: string;
  used_bytes?: number;
  entry_count?: number;
  freed_bytes?: number;
  deleted?: number;
  over_budget: boolean;
  incomplete: boolean;
  refused: boolean;
  has_issue: boolean;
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

export interface PhotoUserTagSummary {
  id: string;
  library_id: string;
  label: string;
  created_at: string;
  active_user_assignments: number;
  removed_user_assignments: number;
  suggested_model_assignments: number;
  accepted_model_assignments: number;
  rejected_model_assignments: number;
}

export type PhotoCategory = "documents" | "people" | "animals" | "nature" | "food" | "architecture" | "travel" | "vehicles" | "objects" | "screenshots";

export interface PhotoCategorySuggestion {
  id: string;
  library_id: string;
  asset_id: string;
  category: PhotoCategory;
  evidence_labels: string[];
  confidence?: number;
  model_id: string;
  model_version?: string;
  artifact_identity_status: "verified" | "unavailable";
  artifact_id?: string;
  artifact_revision?: string;
  artifact_digest_kind?: string;
  artifact_digest?: string;
  source_job_id?: string;
  review_state: "suggested" | "accepted" | "rejected";
  created_at: string;
}

export interface PhotoImportedCategoryEvidence {
  evidence_status: "unverified_source";
  category: PhotoCategory;
  evidence_labels: string[];
  source_confidence: number;
  source_model_id: string;
  source_model_version?: string;
  source_artifact_identity_claim?: "verified" | "unavailable" | "";
  source_artifact_id?: string;
  source_artifact_revision?: string;
  source_artifact_digest_kind?: string;
  source_artifact_digest?: string;
  source_review_state: "suggested" | "accepted" | "rejected";
  source_created_at?: string;
  source_package_fingerprint: string;
  source_record_sequence: number;
  imported_at: string;
}

export interface PhotoCategoryOverride {
  library_id: string;
  asset_id: string;
  override_set: boolean;
  categories: PhotoCategory[];
  updated_at?: string;
}

export interface PhotoSubject {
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

export interface PhotoImportedAssetStateEvidence {
  evidence_status: "unverified_source";
  source_media_kind: string;
  source_media_type: string;
  source_format: string;
  source_width: number;
  source_height: number;
  source_orientation: number;
  source_metadata: Record<string, unknown>;
  source_capture_time_utc?: string;
  source_imported_at: string;
  source_lifecycle_state: "active" | "trash";
  source_package_fingerprint: string;
  source_record_sequence: number;
  imported_at: string;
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

function appendReviewFilters(query: URLSearchParams, filters: PhotoAssetReviewFilters) {
	if (filters.favorite !== undefined) query.set("favorite", String(filters.favorite));
	if (filters.review_state) query.set("review_state", filters.review_state);
	if (filters.min_rating) query.set("min_rating", String(filters.min_rating));
}

function appendStructuralFilters(query: URLSearchParams, filters: PhotoAssetStructuralFilters) {
  const keys: (keyof PhotoAssetStructuralFilters)[] = ["min_width", "max_width", "min_height", "max_height"];
  for (const key of keys) {
    const value = filters[key];
    if (value !== undefined) query.set(key, String(value));
  }
  if (filters.format) query.set("format", filters.format);
  if (filters.media_type) query.set("media_type", filters.media_type);
  if (filters.orientation_state) query.set("orientation_state", filters.orientation_state);
}

interface ImportResponse {
  asset: PhotoAsset;
  duplicate: boolean;
}

function parseImportResponse(value: unknown): ImportResponse {
  if (typeof value !== "object" || value === null || !("asset" in value) || !("duplicate" in value)) {
    throw new Error("Photo import returned an invalid response");
  }
  const asset = value.asset;
  if (typeof asset !== "object" || asset === null || !isPhotoAsset(asset) || typeof value.duplicate !== "boolean") {
    throw new Error("Photo import returned an invalid asset");
  }
  return { asset, duplicate: value.duplicate };
}

export interface PhotoImportCandidate {
  relative_path: string;
  size_bytes: number;
  source_modified_at: string;
  sha256: string;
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

export interface PhotoFolderReconciliationScanItem {
  relative_path: string;
  disposition: "importable" | "excluded" | "unsupported";
  size_bytes: number;
  source_modified_at: string;
  sha256?: string;
  outcome_code?: string;
}

export interface PhotoFolderReconciliationRun {
  id: string;
  library_id: string;
  source_folder_id: string;
  source_folder_label: string;
  status: "scanning" | "completed" | "interrupted" | "unavailable";
  failure_code?: "permission_denied" | "unavailable";
  expected_item_count: number;
  added_count: number;
  changed_count: number;
  unchanged_count: number;
  excluded_count: number;
  unsupported_count: number;
  missing_count: number;
  move_candidate_count: number;
  created_at: string;
  updated_at: string;
  completed_at?: string;
  lease_token?: string;
  lease_expires_at?: string;
}

export interface PhotoFolderReconciliationItem {
  run_id: string;
  relative_path: string;
  observed: boolean;
  disposition: "importable" | "excluded" | "unsupported";
  relinked: boolean;
  outcome_state: string;
  related_path?: string;
  size_bytes: number;
  source_modified_at?: string;
  sha256?: string;
  outcome_code?: string;
  asset_id?: string;
}

export interface PhotoAssetLocation {
  source_folder_id: string;
  source_folder_label: string;
  source_folder_removed: boolean;
  relative_path: string;
  source_modified_at?: string;
  imported_at: string;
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

export interface PhotoImportRunLease {
  run_id: string;
  lease_token: string;
  lease_expires_at: string;
}

export type PhotoImportRunWithLease = PhotoImportRun & PhotoImportRunLease;

export interface PhotoImportRunItem {
  relative_path: string;
  size_bytes: number;
  state: "pending" | "imported" | "skipped" | "failed";
  outcome_code?: "unsupported_media" | "unsupported_format" | "excluded_by_settings" | "too_large" | "invalid_image" | "upload_failed" | "duplicate_linked";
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

export class PhotoLibraryHTTPError extends Error {
  constructor(message: string, readonly status: number) {
    super(message);
    this.name = "PhotoLibraryHTTPError";
  }
}

async function requestResponse(path: string, init: RequestInit | undefined, failureLabel: string): Promise<Response> {
  const headers = new Headers(init?.headers);
  if (!headers.has("Content-Type")) headers.set("Content-Type", "application/json");
  const response = await fetch(restApiUrl(path), {
    ...init,
    cache: "no-store",
    headers,
  });
  if (!response.ok) {
    const body = await response.text();
    throw new PhotoLibraryHTTPError(body || `${failureLabel} (${response.status})`, response.status);
  }
  return response;
}

async function requestDecodedJSON<T>(path: string, decode: ResponseDecoder<T>, init?: RequestInit): Promise<T> {
  const response = await requestResponse(path, init, "Photo library request failed");
  let payload: unknown;
  try {
    payload = await response.json();
  } catch {
    throw new PhotoLibraryResponseError(path, "response body is not valid JSON");
  }
  if (!decode(payload)) throw new PhotoLibraryResponseError(path, "response body does not match the expected contract");
  return payload;
}

class PhotoLibraryResponseError extends Error {
  constructor(readonly path: string, detail: string) {
    super(`Invalid photo library response for ${path}: ${detail}`);
    this.name = "PhotoLibraryResponseError";
  }
}

async function requestNoContent(path: string, init: RequestInit): Promise<void> {
  await requestResponse(path, init, "Photo library request failed");
}

async function requestBlob(path: string, init: RequestInit): Promise<Blob> {
  const response = await requestResponse(path, init, "Photo export failed");
  return response.blob();
}

export const photoLibraryClient = {
  listLibraries: () => requestDecodedJSON("/library/libraries", isLibraryListResponse),
  listAuditEvents: (libraryId: string, cursor = "") =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/audit-events?limit=50${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ""}`,
      isAuditEventsResponse,
    ),
  listMetadataReindexes: (libraryId: string, cursor = "") => {
    const query = new URLSearchParams({ limit: "25" });
    if (cursor) query.set("cursor", cursor);
    return requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/metadata-reindex?${query}`,
      isMetadataReindexPage,
    );
  },
  listThumbnailIndexRuns: (libraryId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/thumbnail-index?limit=20`, isThumbnailIndexRunsResponse),
  getThumbnailRetentionStatus: (libraryId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/thumbnail-cache`, isThumbnailRetentionResponse),
  startThumbnailIndex: (libraryId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/thumbnail-index`, isThumbnailIndexRunResponse, { method: "POST", body: JSON.stringify({}) }),
  retryThumbnailIndex: (libraryId: string, runId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/thumbnail-index/${encodeURIComponent(runId)}/retry`, isThumbnailIndexRunResponse, { method: "POST", body: JSON.stringify({}) }),
  pauseThumbnailIndex: (libraryId: string, runId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/thumbnail-index/${encodeURIComponent(runId)}/pause`, isThumbnailIndexRunResponse, { method: "POST", body: JSON.stringify({}) }),
  resumeThumbnailIndex: (libraryId: string, runId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/thumbnail-index/${encodeURIComponent(runId)}/resume`, isThumbnailIndexRunResponse, { method: "POST", body: JSON.stringify({}) }),
  cancelThumbnailIndex: (libraryId: string, runId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/thumbnail-index/${encodeURIComponent(runId)}/cancel`, isThumbnailIndexRunResponse, { method: "POST", body: JSON.stringify({}) }),
  createMetadataReindex: (libraryId: string, policy: PhotoMetadataReindexRun["policy"]) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/metadata-reindex`, isMetadataReindexRunResponse, {
      method: "POST",
      body: JSON.stringify({ policy }),
    }),
  getMetadataReindex: (libraryId: string, runId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/metadata-reindex/${encodeURIComponent(runId)}`, isMetadataReindexRunResponse),
  listMetadataReindexItems: (libraryId: string, runId: string, cursor = "", state: "pending" | "processing" | "complete" | "failed" | "" = "") => {
    const query = new URLSearchParams({ limit: "50" });
    if (cursor) query.set("cursor", cursor);
    if (state) query.set("state", state);
    return requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/metadata-reindex/${encodeURIComponent(runId)}/items?${query}`,
      isMetadataReindexItemsResponse,
    );
  },
  processMetadataReindexPage: (libraryId: string, runId: string, cursor = "") =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/metadata-reindex/${encodeURIComponent(runId)}/process`,
      isMetadataReindexProcessResponse,
      { method: "POST", body: JSON.stringify({ limit: 25, cursor }) },
    ),
  retryMetadataReindexFailures: (libraryId: string, runId: string) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/metadata-reindex/${encodeURIComponent(runId)}/retry`,
      isMetadataReindexRunResponse,
      { method: "POST", body: JSON.stringify({}) },
    ),
  cancelMetadataReindex: (libraryId: string, runId: string) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/metadata-reindex/${encodeURIComponent(runId)}/cancel`,
      isMetadataReindexRunResponse,
      { method: "POST", body: JSON.stringify({}) },
    ),
  createLibrary: (name: string, timezone: string) =>
    requestDecodedJSON("/library/libraries", isPhotoLibrary, {
      method: "POST",
      body: JSON.stringify({ name, timezone }),
    }),
  updateLibrary: (libraryId: string, name: string, timezone: string, defaultMetadataPolicy: PhotoLibrary["default_metadata_policy"]) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}`, isPhotoLibrary, {
      method: "PUT",
      body: JSON.stringify({ name, timezone, default_metadata_policy: defaultMetadataPolicy }),
    }),
  exportConfiguration: (libraryId: string) =>
    requestBlob(`/library/libraries/${encodeURIComponent(libraryId)}/configuration/export`, { method: "GET" }),
  importConfiguration: (libraryId: string, configuration: unknown, applyDetectionPolicies: boolean) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/configuration/import`, isPhotoLibraryConfigurationImportResult, {
      method: "POST",
      body: JSON.stringify({ configuration, apply_detection_policies: applyDetectionPolicies }),
    }),
  createPhotoDataExport: (libraryId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/data-exports`, isPhotoDataExportRunResponse, {
      method: "POST",
      body: JSON.stringify({}),
    }),
  listPhotoDataExports: (libraryId: string, cursor = "") => {
    const query = new URLSearchParams({ limit: "20" });
    if (cursor) query.set("cursor", cursor);
    return requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/data-exports?${query}`,
      isPhotoDataExportRunsResponse,
    );
  },
  listPhotoDataExportItems: (libraryId: string, runId: string, cursor = "", signal?: AbortSignal) => {
    const query = new URLSearchParams({ limit: "200" });
    if (cursor) query.set("cursor", cursor);
    return requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/data-exports/${encodeURIComponent(runId)}/items?${query}`,
      isPhotoDataExportItemsResponse,
      { signal },
    );
  },
  getPhotoDataExportConfiguration: (libraryId: string, runId: string, signal?: AbortSignal) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/data-exports/${encodeURIComponent(runId)}/configuration`, isUnknownJSON, { signal }),
  listPhotoDataExportRecords: (libraryId: string, runId: string, cursor = "", signal?: AbortSignal) => {
    const query = new URLSearchParams({ limit: "200" });
    if (cursor) query.set("cursor", cursor);
    return requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/data-exports/${encodeURIComponent(runId)}/records?${query}`,
      isPhotoDataExportRecordsResponse,
      { signal },
    );
  },
  getPhotoDataExportOriginal: async (libraryId: string, runId: string, assetId: string, signal?: AbortSignal) => {
    const response = await fetch(restApiUrl(`/library/libraries/${encodeURIComponent(libraryId)}/data-exports/${encodeURIComponent(runId)}/items/${encodeURIComponent(assetId)}/original`), {
      method: "GET",
      cache: "no-store",
      signal,
    });
    if (!response.ok) {
      const body = await response.text();
      throw new PhotoLibraryHTTPError(body || `Photo original export failed (${response.status})`, response.status);
    }
    return response.blob();
  },
  deletePhotoDataExport: (libraryId: string, runId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/data-exports/${encodeURIComponent(runId)}`, isDeletedDataExportResponse, { method: "DELETE" }),
  previewPhotoDataImport: (libraryId: string, input: PhotoDataImportPreviewInput, signal?: AbortSignal) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/data-import-preview`, isPhotoDataImportPreviewResponse, {
      method: "POST",
      body: JSON.stringify(input),
      signal,
    }),
  listPhotoDataImportRuns: (libraryId: string, cursor = "", limit = 50) => {
    const query = new URLSearchParams({ limit: String(limit) });
    if (cursor) query.set("cursor", cursor);
    return requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/data-import-runs?${query}`,
      isPhotoDataImportRunsResponse,
    );
  },
  getPhotoDataImportRun: (libraryId: string, runId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/data-import-runs/${encodeURIComponent(runId)}`, isPhotoDataImportRunResponse),
  createPhotoDataImportRun: (libraryId: string, input: PhotoDataImportRunCreateInput) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/data-import-runs`, isPhotoDataImportRunLease, {
      method: "POST",
      body: JSON.stringify(input),
    }),
  resumePhotoDataImportRun: (libraryId: string, runId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/data-import-runs/${encodeURIComponent(runId)}/resume`, isPhotoDataImportRunLease, {
      method: "POST",
      body: JSON.stringify({}),
    }),
  cancelPhotoDataImportRun: (libraryId: string, runId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/data-import-runs/${encodeURIComponent(runId)}/cancel`, isPhotoDataImportRunResponse, {
      method: "POST",
      body: JSON.stringify({}),
    }),
  listPhotoDataImportAssets: (libraryId: string, runId: string, afterSequence = 0, limit = 200) => {
    const query = new URLSearchParams({ limit: String(limit), after_sequence: String(afterSequence) });
    return requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/data-import-runs/${encodeURIComponent(runId)}/assets?${query}`,
      isPhotoDataImportAssetsResponse,
    );
  },
  listPhotoDataImportRecords: (libraryId: string, runId: string, afterSequence = 0, limit = 200) => {
    const query = new URLSearchParams({ limit: String(limit), after_sequence: String(afterSequence) });
    return requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/data-import-runs/${encodeURIComponent(runId)}/records?${query}`,
      isPhotoDataImportRecordsResponse,
    );
  },
  registerPhotoDataImportAssets: (libraryId: string, runId: string, leaseToken: string, packageFingerprint: string, items: PhotoDataImportAssetManifestItem[]) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/data-import-runs/${encodeURIComponent(runId)}/assets`,
      isPhotoDataImportAssetsResponse,
      {
        method: "POST",
        body: JSON.stringify({ lease_token: leaseToken, package_fingerprint: packageFingerprint, items }),
      },
    ),
  linkPhotoDataImportAsset: (libraryId: string, runId: string, assetSequence: number, leaseToken: string, packageFingerprint: string) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/data-import-runs/${encodeURIComponent(runId)}/assets/${assetSequence}/link`,
      isPhotoDataImportAssetResponse,
      {
        method: "POST",
        body: JSON.stringify({ lease_token: leaseToken, package_fingerprint: packageFingerprint }),
      },
    ),
  uploadPhotoDataImportOriginal: async (
    libraryId: string,
    runId: string,
    assetSequence: number,
    assetKey: string,
    packageFingerprint: string,
    leaseToken: string,
    file: Blob,
    filename: string,
    signal?: AbortSignal,
  ) => {
    const form = new FormData();
    form.set("data_import_run_id", runId);
    form.set("asset_sequence", String(assetSequence));
    form.set("asset_key", assetKey);
    form.set("package_fingerprint", packageFingerprint);
    form.set("lease_token", leaseToken);
    form.set("file", file, filename);
    const response = await uploadFile(`/library/libraries/${encodeURIComponent(libraryId)}/import`, form, { signal });
    if (!response.ok) {
      const body = await response.text();
      throw new PhotoLibraryHTTPError(body || `Photo package asset upload failed (${response.status})`, response.status);
    }
    return parseImportResponse(await response.json());
  },
  applyPhotoDataImportRecords: (libraryId: string, runId: string, leaseToken: string, packageFingerprint: string, records: PhotoDataImportRecordInput[]) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/data-import-runs/${encodeURIComponent(runId)}/records`,
      isPhotoDataImportRecordResultsResponse,
      {
        method: "POST",
        body: JSON.stringify({ lease_token: leaseToken, package_fingerprint: packageFingerprint, records }),
      },
    ),
  finishPhotoDataImportRun: (libraryId: string, runId: string, leaseToken: string) =>
    requestNoContent(`/library/libraries/${encodeURIComponent(libraryId)}/data-import-runs/${encodeURIComponent(runId)}/finish`, {
      method: "POST",
      body: JSON.stringify({ lease_token: leaseToken }),
    }),
  listAssets: (libraryId: string, cursor = "", search = "", sort: "newest" | "oldest" | "largest" | "smallest" | "path_asc" | "path_desc" | "capture_asc" | "capture_desc" = "newest", reviewFilters: PhotoAssetReviewFilters = {}, state: PhotoAssetViewState = "active", structuralFilters: PhotoAssetStructuralFilters = {}) => {
    const query = new URLSearchParams({ limit: "100" });
    if (cursor) query.set("cursor", cursor);
    if (search.trim()) query.set("q", search.trim());
    query.set("sort", sort);
    query.set("state", state);
    appendReviewFilters(query, reviewFilters);
    appendStructuralFilters(query, structuralFilters);
    return requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/assets?${query}`, isPhotoAssetListResponse);
  },
  listFolders: (libraryId: string, state: "active" | "removed" = "active") =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/folders?state=${state}`, isPhotoSourceFoldersResponse),
  getFacePolicy: (libraryId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/face-policy`, isPhotoFacePolicyResponse),
  setFaceDetectionEnabled: (libraryId: string, enabled: boolean) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/face-policy`, isPhotoFacePolicyResponse, {
      method: "PUT",
      body: JSON.stringify({ face_detection_enabled: enabled }),
    }),
  getPetPolicy: (libraryId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/pet-policy`, isPhotoPetPolicyResponse),
  setPetDetectionEnabled: (libraryId: string, enabled: boolean) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/pet-policy`, isPhotoPetPolicyResponse, {
      method: "PUT",
      body: JSON.stringify({ pet_detection_enabled: enabled }),
    }),
  listFaceDetections: (libraryId: string, assetId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/faces`, isPhotoFaceDetectionsResponse),
  detectFaces: (libraryId: string, assetId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/faces`, isDetectedFacesResponse, { method: "POST" }),
  assignFaceSubject: async (libraryId: string, assetId: string, faceId: string, subjectId: string) => {
    const response = await fetch(restApiUrl(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/faces/${encodeURIComponent(faceId)}/subject`), {
      method: "PUT",
      cache: "no-store",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ subject_id: subjectId }),
    });
    if (!response.ok) {
      const body = await response.text();
      throw new Error(body || `Face assignment failed (${response.status})`);
    }
  },
  removeFaceSubject: async (libraryId: string, assetId: string, faceId: string) => {
    const response = await fetch(restApiUrl(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/faces/${encodeURIComponent(faceId)}/subject`), {
      method: "DELETE",
      cache: "no-store",
    });
    if (!response.ok) {
      const body = await response.text();
      throw new Error(body || `Face assignment removal failed (${response.status})`);
    }
  },
  listPetDetections: (libraryId: string, assetId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/pets`, isPhotoPetDetectionsResponse),
  startPetDetectionJob: (libraryId: string, assetId: string, operationId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/pets/jobs`, isPhotoPetJobResponse, {
      method: "POST",
      body: JSON.stringify({ operation_id: operationId }),
    }),
  savePetDetections: (libraryId: string, assetId: string, revision: number, modelId: string, sourceJobId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/pets`, isSavedPetDetectionsResponse, {
      method: "POST",
      body: JSON.stringify({ revision, model_id: modelId, source_job_id: sourceJobId }),
    }),
  assignPetSubject: async (libraryId: string, assetId: string, detectionId: string, subjectId: string) => {
    const response = await fetch(restApiUrl(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/pets/${encodeURIComponent(detectionId)}/subject`), {
      method: "PUT", cache: "no-store", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ subject_id: subjectId }),
    });
    if (!response.ok) { const body = await response.text(); throw new Error(body || `Pet assignment failed (${response.status})`); }
  },
  removePetSubject: async (libraryId: string, assetId: string, detectionId: string) => {
    const response = await fetch(restApiUrl(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/pets/${encodeURIComponent(detectionId)}/subject`), { method: "DELETE", cache: "no-store" });
    if (!response.ok) { const body = await response.text(); throw new Error(body || `Pet assignment removal failed (${response.status})`); }
  },
  saveSourceFolder: (libraryId: string, label: string, settings: PhotoFolderSettings) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/folders`, isPhotoSourceFolderResponse, {
      method: "POST",
      body: JSON.stringify({ label, settings }),
    }),
  updateSourceFolder: (libraryId: string, folderId: string, label: string, settings: PhotoFolderSettings) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/folders/${encodeURIComponent(folderId)}`, isPhotoSourceFolderResponse, {
      method: "PUT",
      body: JSON.stringify({ label, settings }),
    }),
  removeSourceFolder: async (libraryId: string, folderId: string) => {
    const response = await fetch(restApiUrl(`/library/libraries/${encodeURIComponent(libraryId)}/folders/${encodeURIComponent(folderId)}`), {
      method: "DELETE",
      cache: "no-store",
    });
    if (!response.ok) {
      const body = await response.text();
      throw new Error(body || `Photo source folder removal failed (${response.status})`);
    }
  },
  restoreSourceFolder: (libraryId: string, folderId: string) =>
    requestNoContent(`/library/libraries/${encodeURIComponent(libraryId)}/folders/${encodeURIComponent(folderId)}/restore`, { method: "POST" }),
  listSavedSearches: (libraryId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/saved-searches`, isPhotoSavedSearchesResponse),
  createSavedSearch: (libraryId: string, label: string, query: string, sort: PhotoSavedSearch["sort"], subjectId = "", reviewFilters: PhotoAssetReviewFilters = {}, structuralFilters: PhotoAssetStructuralFilters = {}) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/saved-searches`, isPhotoSavedSearchResponse, {
      method: "POST",
      body: JSON.stringify({ label, query, sort, subject_id: subjectId, review_filters: reviewFilters, structural_filters: structuralFilters }),
    }),
  deleteSavedSearch: (libraryId: string, savedSearchId: string) =>
    requestNoContent(`/library/libraries/${encodeURIComponent(libraryId)}/saved-searches/${encodeURIComponent(savedSearchId)}`, { method: "DELETE" }),
  listAlbums: (libraryId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/albums`, isPhotoAlbumsResponse),
  createAlbum: (libraryId: string, label: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/albums`, isPhotoAlbumResponse, { method: "POST", body: JSON.stringify({ label }) }),
  deleteAlbum: (libraryId: string, albumId: string) =>
    requestNoContent(`/library/libraries/${encodeURIComponent(libraryId)}/albums/${encodeURIComponent(albumId)}`, { method: "DELETE" }),
  listAlbumAssets: (libraryId: string, albumId: string, cursor = "", search = "", sort = "newest", reviewFilters: PhotoAssetReviewFilters = {}, state: PhotoAssetViewState = "active", structuralFilters: PhotoAssetStructuralFilters = {}) => {
    const params = new URLSearchParams({ limit: "100", sort });
    if (cursor) params.set("cursor", cursor);
    if (search) params.set("q", search);
    params.set("state", state);
    appendReviewFilters(params, reviewFilters);
    appendStructuralFilters(params, structuralFilters);
    return requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/albums/${encodeURIComponent(albumId)}/assets?${params.toString()}`,
      isPhotoAlbumAssetsResponse,
    );
  },
  addAlbumAssets: (libraryId: string, albumId: string, assetIds: string[]) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/albums/${encodeURIComponent(albumId)}/assets`, (value) => isCountResponse(value, "added_count"), {
      method: "POST", body: JSON.stringify({ asset_ids: assetIds }),
    }),
  removeAlbumAssets: (libraryId: string, albumId: string, assetIds: string[]) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/albums/${encodeURIComponent(albumId)}/assets`, (value) => isCountResponse(value, "removed_count"), {
      method: "DELETE", body: JSON.stringify({ asset_ids: assetIds }),
    }),
  findUnimportedPaths: async (libraryId: string, folderId: string, candidates: PhotoImportCandidate[]) => {
    const response = await requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/folders/${encodeURIComponent(folderId)}/resume-check`,
      isPendingPathsResponse,
      { method: "POST", body: JSON.stringify({ candidates }) },
    );
    return new Set(response.pending_paths);
  },
  listSourceFolderLocations: (libraryId: string, folderId: string, cursor = "") =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/folders/${encodeURIComponent(folderId)}/locations?limit=200${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ""}`,
      isPhotoSourceFolderLocationsResponse,
    ),
  relinkSourceFolderLocation: (libraryId: string, folderId: string, relink: PhotoSourcePathRelink) =>
    requestNoContent(`/library/libraries/${encodeURIComponent(libraryId)}/folders/${encodeURIComponent(folderId)}/relink`, {
      method: "POST",
      body: JSON.stringify(relink),
    }),
  startFolderReconciliation: (libraryId: string, folderId: string, expectedItemCount: number) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/folders/${encodeURIComponent(folderId)}/reconciliations`, isPhotoFolderReconciliationRunResponse, {
      method: "POST", body: JSON.stringify({ expected_item_count: expectedItemCount }),
    }),
  recordFolderReconciliationUnavailable: (libraryId: string, folderId: string, reasonCode: "permission_denied" | "unavailable") =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/folders/${encodeURIComponent(folderId)}/reconciliations/unavailable`, isPhotoFolderReconciliationRunResponse, {
      method: "POST", body: JSON.stringify({ reason_code: reasonCode }),
    }),
  appendFolderReconciliationItems: (libraryId: string, folderId: string, runId: string, leaseToken: string, items: PhotoFolderReconciliationScanItem[]) =>
    requestNoContent(`/library/libraries/${encodeURIComponent(libraryId)}/folders/${encodeURIComponent(folderId)}/reconciliations/${encodeURIComponent(runId)}/items`, {
      method: "POST", body: JSON.stringify({ lease_token: leaseToken, items }),
    }),
  completeFolderReconciliation: (libraryId: string, folderId: string, runId: string, leaseToken: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/folders/${encodeURIComponent(folderId)}/reconciliations/${encodeURIComponent(runId)}/complete`, isPhotoFolderReconciliationRunResponse, {
      method: "POST", body: JSON.stringify({ lease_token: leaseToken }),
    }),
  listFolderReconciliations: (libraryId: string, folderId: string, cursor = "") =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/folders/${encodeURIComponent(folderId)}/reconciliations?limit=100${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ""}`,
      isPhotoFolderReconciliationsResponse,
    ),
  listFolderReconciliationItems: (libraryId: string, folderId: string, runId: string, cursor = "") =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/folders/${encodeURIComponent(folderId)}/reconciliations/${encodeURIComponent(runId)}/items?limit=100${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ""}`,
      isPhotoFolderReconciliationItemsResponse,
    ),
  listAssetLocations: (libraryId: string, assetId: string, cursor = "") =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/locations?limit=100${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ""}`,
      isPhotoAssetLocationsResponse,
    ),
  listImportedAssetStateEvidence: (libraryId: string, assetId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/source-state-evidence`, isImportedAssetStateEvidenceResponse),
  listImportRuns: (libraryId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/runs`, isPhotoImportRunsResponse),
  getImportRun: (libraryId: string, runId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/runs/${encodeURIComponent(runId)}`, isPhotoImportRunResponse),
  listImportRunItems: (libraryId: string, runId: string, cursor = "") =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/runs/${encodeURIComponent(runId)}/items?limit=100${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ""}`, isPhotoImportRunItemsResponse),
  listImportRepairQueue: (libraryId: string, cursor = "") =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/repair-queue?limit=100${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ""}`, isPhotoImportRepairQueueResponse),
  updateImportCategoryTasks: (libraryId: string, runId: string, leaseToken: string, tasks: Array<{ relative_path: string; state: "pending" | "running" | "completed" | "failed"; error?: string }>) =>
    requestNoContent(`/library/libraries/${encodeURIComponent(libraryId)}/runs/${encodeURIComponent(runId)}/category-tasks`, {
      method: "PATCH",
      body: JSON.stringify({ lease_token: leaseToken, tasks }),
    }),
  createImportRun: (libraryId: string, folderId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/folders/${encodeURIComponent(folderId)}/runs`, isPhotoImportRunWithLeaseResponse, { method: "POST" }),
  appendImportRunCandidates: (libraryId: string, runId: string, leaseToken: string, candidates: PhotoImportCandidate[]) =>
    requestNoContent(`/library/libraries/${encodeURIComponent(libraryId)}/runs/${encodeURIComponent(runId)}/items`, {
      method: "POST",
      body: JSON.stringify({ lease_token: leaseToken, candidates }),
    }),
  startImportRun: (libraryId: string, runId: string, leaseToken: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/runs/${encodeURIComponent(runId)}/start`, isPhotoImportRunLeaseResponse, {
      method: "POST",
      body: JSON.stringify({ lease_token: leaseToken }),
    }),
  verifyImportRunManifest: (libraryId: string, runId: string, totalCount: number, candidates: PhotoImportCandidate[]) =>
    requestNoContent(`/library/libraries/${encodeURIComponent(libraryId)}/runs/${encodeURIComponent(runId)}/resume-check`, {
      method: "POST",
      body: JSON.stringify({ total_count: totalCount, candidates }),
    }),
  resumeImportRun: (libraryId: string, runId: string, relativePath?: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/runs/${encodeURIComponent(runId)}/resume`, isPhotoImportRunLeaseResponse, {
      method: "POST",
      ...(relativePath ? { body: JSON.stringify({ relative_path: relativePath }) } : {}),
    }),
  claimImportCategoryLease: (libraryId: string, runId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/runs/${encodeURIComponent(runId)}/category-lease`, isPhotoImportRunLeaseResponse, { method: "POST" }),
  heartbeatImportRun: (libraryId: string, runId: string, leaseToken: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/runs/${encodeURIComponent(runId)}/lease`, isImportRunHeartbeatResponse, {
      method: "PATCH",
      body: JSON.stringify({ lease_token: leaseToken }),
    }),
  updateImportRunItems: (libraryId: string, runId: string, leaseToken: string, items: Array<{ relative_path: string; state: "pending" | "imported" | "skipped" | "failed"; outcome_code?: PhotoImportRunItem["outcome_code"]; error?: string }>) =>
    requestNoContent(`/library/libraries/${encodeURIComponent(libraryId)}/runs/${encodeURIComponent(runId)}/items`, {
      method: "PATCH",
      body: JSON.stringify({ lease_token: leaseToken, items }),
    }),
  finishImportRun: (libraryId: string, runId: string, leaseToken: string, status: "completed" | "failed" | "cancelled") =>
    requestNoContent(`/library/libraries/${encodeURIComponent(libraryId)}/runs/${encodeURIComponent(runId)}`, {
      method: "PATCH",
      body: JSON.stringify({ lease_token: leaseToken, status }),
    }),
  importFile: async (libraryId: string, sourceFolderId: string, relativePath: string, file: File, sourceModifiedAt: string, importRunId: string, leaseToken: string) => {
    const form = new FormData();
    form.set("source_folder_id", sourceFolderId);
    form.set("relative_path", relativePath);
    form.set("source_modified_at", sourceModifiedAt);
    form.set("import_run_id", importRunId);
    form.set("lease_token", leaseToken);
    form.set("file", file, file.name);
    const response = await uploadFile(`/library/libraries/${encodeURIComponent(libraryId)}/import`, form);
    if (!response.ok) {
      const body = await response.text();
      throw new PhotoLibraryHTTPError(body || `Photo import failed (${response.status})`, response.status);
    }
    return parseImportResponse(await response.json());
  },
  listTags: (libraryId: string, assetId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/tags`, isPhotoAssetTagsResponse),
  listCollectionTags: (libraryId: string, cursor = "", query = "") => {
    const params = new URLSearchParams({ limit: "50" });
    if (cursor) params.set("cursor", cursor);
    if (query.trim()) params.set("q", query.trim());
    return requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/tags?${params}`, isPhotoCollectionTagsResponse);
  },
  addTag: (libraryId: string, assetId: string, label: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/tags`, isPhotoTagResponse, {
      method: "POST",
      body: JSON.stringify({ label }),
    }),
  removeTag: async (libraryId: string, assetId: string, tagId: string) => {
    const response = await fetch(restApiUrl(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/tags/${encodeURIComponent(tagId)}`), {
      method: "DELETE",
      cache: "no-store",
    });
    if (!response.ok) {
      const body = await response.text();
      throw new Error(body || `Photo tag removal failed (${response.status})`);
    }
  },
  restoreTag: (libraryId: string, assetId: string, tagId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/tags/${encodeURIComponent(tagId)}/restore`, isRestoredTagResponse, {
      method: "POST",
    }),
  addTagToAssets: (libraryId: string, assetIds: string[], label: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/tags/batch`, (value) => isCountResponse(value, "assigned_count"), {
      method: "POST",
      body: JSON.stringify({ asset_ids: assetIds, label }),
    }),
  removeTagFromAssets: (libraryId: string, assetIds: string[], label: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/tags/batch-remove`, (value) => isCountResponse(value, "removed_count"), {
      method: "POST",
      body: JSON.stringify({ asset_ids: assetIds, label }),
    }),
  restoreTagFromAssets: (libraryId: string, assetIds: string[], label: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/tags/batch-restore`, (value) => isCountResponse(value, "restored_count"), {
      method: "POST",
      body: JSON.stringify({ asset_ids: assetIds, label }),
    }),
  getAssetReview: (libraryId: string, assetId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/review`, isPhotoAssetReviewResponse).then((response) => response.review),
  saveAssetReview: (libraryId: string, assetId: string, review: Pick<PhotoAssetReview, "rating" | "favorite" | "review_state" | "note">) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/review`, isPhotoAssetReviewResponse, {
      method: "PUT",
      body: JSON.stringify(review),
    }).then((response) => response.review),
  batchSaveAssetReview: (libraryId: string, assetIds: string[], review: Pick<PhotoAssetReview, "rating" | "favorite" | "review_state" | "note">) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/assets/review/batch`, (value) => isCountResponse(value, "updated_count"), {
      method: "POST",
      body: JSON.stringify({ asset_ids: assetIds, ...review }),
    }),
  trashAsset: (libraryId: string, assetId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/trash`, (value) => isAssetLifecycleResponse(value, "trashed"), { method: "POST" }),
  restoreAsset: (libraryId: string, assetId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/restore`, (value) => isAssetLifecycleResponse(value, "active"), { method: "POST" }),
  trashAssets: (libraryId: string, assetIds: string[]) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/assets/trash/batch`, (value) => isBatchAssetLifecycleResponse(value, "trashed"), {
      method: "POST",
      body: JSON.stringify({ asset_ids: assetIds }),
    }),
  restoreAssets: (libraryId: string, assetIds: string[]) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/assets/restore/batch`, (value) => isBatchAssetLifecycleResponse(value, "active"), {
      method: "POST",
      body: JSON.stringify({ asset_ids: assetIds }),
    }),
  exportAssets: (libraryId: string, assetIds: string[]) =>
    requestBlob(`/library/libraries/${encodeURIComponent(libraryId)}/assets/export`, {
      method: "POST",
      body: JSON.stringify({ asset_ids: assetIds }),
    }),
  renameTag: (libraryId: string, oldLabel: string, newLabel: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/tags/rename`, (value) => isCountResponse(value, "moved_count"), {
      method: "POST",
      body: JSON.stringify({ old_label: oldLabel, new_label: newLabel }),
    }),
  removeTagAcrossCollection: (libraryId: string, label: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/tags/remove-all`, (value) => isCountResponse(value, "removed_count"), {
      method: "POST",
      body: JSON.stringify({ label }),
    }),
  restoreTagAcrossCollection: (libraryId: string, label: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/tags/restore-all`, (value) => isCountResponse(value, "restored_count"), {
      method: "POST",
      body: JSON.stringify({ label }),
    }),
  listCategorySuggestions: (libraryId: string, assetId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/categories/suggestions`, isPhotoCategorySuggestionsResponse),
  startCategorySuggestion: (libraryId: string, assetId: string, operationId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/categories/suggestions/jobs`, isPhotoCategoryJobResponse, {
      method: "POST",
      body: JSON.stringify({ operation_id: operationId }),
    }),
  saveCategorySuggestions: (libraryId: string, assetId: string, modelId: string, sourceJobId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/categories/suggestions`, isSavedPhotoCategorySuggestionsResponse, {
      method: "POST",
      body: JSON.stringify({ model_id: modelId, source_job_id: sourceJobId }),
    }),
  reviewCategorySuggestion: (libraryId: string, assetId: string, suggestionId: string, reviewState: "accepted" | "rejected") =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/categories/suggestions/${encodeURIComponent(suggestionId)}`, isReviewedPhotoCategorySuggestionResponse, {
      method: "PATCH",
      body: JSON.stringify({ review_state: reviewState }),
    }).then((response) => response.suggestion),
  getCategoryOverride: (libraryId: string, assetId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/categories/override`, isPhotoCategoryOverrideResponse),
  setCategoryOverride: (libraryId: string, assetId: string, categories: PhotoCategory[]) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/categories/override`, isPhotoCategoryOverrideResponse, {
      method: "PUT", body: JSON.stringify({ categories }),
    }),
  clearCategoryOverride: (libraryId: string, assetId: string) =>
    requestNoContent(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/categories/override`, { method: "DELETE" }),
  batchSetCategoryOverrides: (libraryId: string, assetIds: string[], categories: PhotoCategory[]) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/assets/categories/override/batch`, (value) => isCountResponse(value, "updated_count"), {
      method: "PUT", body: JSON.stringify({ asset_ids: assetIds, categories }),
    }),
  batchClearCategoryOverrides: (libraryId: string, assetIds: string[]) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/assets/categories/override/batch-clear`, (value) => isCountResponse(value, "cleared_count"), {
      method: "POST", body: JSON.stringify({ asset_ids: assetIds }),
    }),
  listSubjects: (libraryId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/subjects`, isPhotoSubjectsResponse),
  listSubjectAssets: (libraryId: string, subjectId: string, cursor = "", search = "", sort: "newest" | "oldest" | "largest" | "smallest" | "path_asc" | "path_desc" | "capture_asc" | "capture_desc" = "newest", reviewFilters: PhotoAssetReviewFilters = {}, state: PhotoAssetViewState = "active", structuralFilters: PhotoAssetStructuralFilters = {}) => {
    const query = new URLSearchParams({ limit: "100" });
    if (cursor) query.set("cursor", cursor);
    if (search) query.set("search", search);
    query.set("sort", sort);
    query.set("state", state);
    appendReviewFilters(query, reviewFilters);
    appendStructuralFilters(query, structuralFilters);
    return requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/subjects/${encodeURIComponent(subjectId)}/assets?${query}`, isPhotoAssetListResponse);
  },
  createSubject: (libraryId: string, kind: PhotoSubject["kind"], label: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/subjects`, isPhotoSubjectResponse, {
      method: "POST",
      body: JSON.stringify({ kind, label }),
    }),
  mergeSubjects: (libraryId: string, sourceSubjectId: string, targetSubjectId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/subjects/${encodeURIComponent(sourceSubjectId)}/merge`, isMergedPhotoSubjectResponse, {
      method: "POST",
      body: JSON.stringify({ target_subject_id: targetSubjectId }),
    }).then((response) => response.subject),
  splitSubject: (libraryId: string, sourceSubjectId: string, label: string, assetIds: string[]) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/subjects/${encodeURIComponent(sourceSubjectId)}/split`, isSplitPhotoSubjectResponse, {
      method: "POST",
      body: JSON.stringify({ label, asset_ids: assetIds }),
    }),
  assignAssetsToSubject: (libraryId: string, subjectId: string, assetIds: string[]) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/subjects/${encodeURIComponent(subjectId)}/assets/batch`, (value) => isCountResponse(value, "assigned_count"), {
      method: "POST",
      body: JSON.stringify({ asset_ids: assetIds }),
    }),
  removeAssetsFromSubject: (libraryId: string, subjectId: string, assetIds: string[]) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/subjects/${encodeURIComponent(subjectId)}/assets/batch-remove`, (value) => isCountResponse(value, "removed_count"), {
      method: "POST",
      body: JSON.stringify({ asset_ids: assetIds }),
    }),
  deleteSubject: async (libraryId: string, subjectId: string) => {
    const response = await fetch(restApiUrl(`/library/libraries/${encodeURIComponent(libraryId)}/subjects/${encodeURIComponent(subjectId)}`), {
      method: "DELETE",
      cache: "no-store",
    });
    if (!response.ok) {
      const body = await response.text();
      throw new Error(body || `Photo subject deletion failed (${response.status})`);
    }
  },
  listAssetSubjects: (libraryId: string, assetId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/subjects`, isPhotoSubjectsResponse),
  assignSubject: async (libraryId: string, assetId: string, subjectId: string) => {
    const response = await fetch(restApiUrl(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/subjects/${encodeURIComponent(subjectId)}`), {
      method: "PUT",
      cache: "no-store",
    });
    if (!response.ok) {
      const body = await response.text();
      throw new Error(body || `Photo subject assignment failed (${response.status})`);
    }
  },
  removeSubject: async (libraryId: string, assetId: string, subjectId: string) => {
    const response = await fetch(restApiUrl(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/subjects/${encodeURIComponent(subjectId)}`), {
      method: "DELETE",
      cache: "no-store",
    });
    if (!response.ok) {
      const body = await response.text();
      throw new Error(body || `Photo subject removal failed (${response.status})`);
    }
  },
  assetURL: (libraryId: string, assetId: string) =>
    restApiUrl(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}`),
  thumbnailURL: (libraryId: string, assetId: string) =>
    restApiUrl(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/thumbnail`),
};
