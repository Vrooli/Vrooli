import { afterEach, describe, expect, it, vi } from "vitest";
import { photoLibraryClient } from "./photoLibrary";
import {
  isAuditEventsResponse,
  isDeletedDataExportResponse,
  isImportedAssetStateEvidenceResponse,
  isImportRunHeartbeatResponse,
  isLibraryListResponse,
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
  isRestoredTagResponse,
  isCountResponse,
  isAssetLifecycleResponse,
  isBatchAssetLifecycleResponse,
  isPhotoFolderReconciliationItemsResponse,
  isPhotoFolderReconciliationRunResponse,
  isPhotoFolderReconciliationsResponse,
  isPhotoImportRepairQueueResponse,
  isPhotoImportRunItemsResponse,
  isPhotoImportRunLeaseResponse,
  isPhotoImportRunResponse,
  isPhotoImportRunsResponse,
  isPhotoImportRunWithLeaseResponse,
  isPhotoSourceFolderLocationsResponse,
  isPhotoSourceFolderResponse,
  isPhotoSourceFoldersResponse,
  isPendingPathsResponse,
  isPhotoLibrary,
  isPhotoLibraryConfigurationImportResult,
  isThumbnailIndexRunResponse,
  isThumbnailIndexRunsResponse,
  isThumbnailRetentionResponse,
  isUnknownJSON,
} from "./photoLibraryDecoders";
import type {
  PhotoDataExportItem,
  PhotoDataExportRecord,
  PhotoDataExportRun,
  PhotoDataImportAssetCheckpoint,
  PhotoDataImportPreviewResponse,
  PhotoDataImportRecordCheckpoint,
  PhotoDataImportRecordResult,
  PhotoDataImportRun,
  PhotoAssetLocation,
  PhotoAsset,
  PhotoAssetReview,
  PhotoAlbum,
  PhotoCategoryOverride,
  PhotoSavedSearch,
  PhotoSubject,
  PhotoTag,
  PhotoImportedTagEvidence,
  PhotoUserTagSummary,
  PhotoFolderReconciliationItem,
  PhotoFolderReconciliationRun,
  PhotoFolderSettings,
  PhotoImportedAssetStateEvidence,
  PhotoImportRepairItem,
  PhotoImportRun,
  PhotoImportRunItem,
  PhotoImportRunLease,
  PhotoImportRunWithLease,
  PhotoCategorySuggestion,
  PhotoFaceDetection,
  PhotoFacePolicy,
  PhotoImportedCategoryEvidence,
  PhotoImportedRegionEvidence,
  PhotoPetDetection,
  PhotoPetPolicy,
  PhotoLibrary,
  PhotoMetadataReindexItem,
  PhotoMetadataReindexRun,
  PhotoThumbnailIndexRun,
  PhotoThumbnailRetentionStatus,
  PhotoSourceFolder,
  PhotoSourceFolderLocation,
} from "./photoLibrary";
import type { ResponseDecoder } from "./photoLibraryDecoders";

const library = {
  id: "lib-1",
  name: "Photos",
  timezone: "UTC",
  default_metadata_policy: "basic",
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
} satisfies PhotoLibrary;

const metadataRun = {
  id: "meta-1",
  library_id: "lib-1",
  policy: "basic",
  timezone: "UTC",
  extractor_version: "1",
  parser_version: "1",
  status: "pending",
  total_count: 1,
  pending_count: 1,
  processing_count: 0,
  complete_count: 0,
  failed_count: 0,
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
} satisfies PhotoMetadataReindexRun;

const metadataItem = {
  asset_id: "asset-1",
  state: "complete",
  updated_at: "2026-01-01T00:00:00Z",
} satisfies PhotoMetadataReindexItem;

const thumbnailRun = {
  id: "thumb-1",
  library_id: "lib-1",
  spec_version: "1",
  status: "pending",
  total_count: 1,
  pending_count: 1,
  processing_count: 0,
  ready_count: 0,
  failed_count: 0,
  cancelled_count: 0,
  submission_attempt: 1,
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
} satisfies PhotoThumbnailIndexRun;

const retentionStatus = {
  available: true,
  entry: "cache",
  budget_max_bytes: 100,
  budget_max_age_seconds: 60,
  over_budget: false,
  incomplete: false,
  refused: false,
  has_issue: false,
} satisfies PhotoThumbnailRetentionStatus;

const exportRun = {
  id: "export-1",
  library_id: "lib-1",
  format_version: 2,
  catalog_snapshot_version: 1,
  record_count: 1,
  status: "snapshot_ready",
  library_name: "Photos",
  timezone: "UTC",
  total_count: 1,
  created_at: "2026-01-01T00:00:00Z",
} satisfies PhotoDataExportRun;

const exportItem = {
  asset_id: "asset-1",
  sha256: "abc",
  size_bytes: 4,
  media_kind: "image",
  media_type: "image/png",
  format: "png",
  width: 2,
  height: 2,
  orientation: 1,
  imported_at: "2026-01-01T00:00:00Z",
  relative_path: "image.png",
  lifecycle_state: "active",
} satisfies PhotoDataExportItem;

const exportRecord = {
  asset_key: "asset-key-1",
  kind: "review",
  payload: { rating: 4 },
} satisfies PhotoDataExportRecord;

const importRun = {
  id: "import-1",
  library_id: "lib-1",
  format_version: 2,
  package_fingerprint: "fingerprint",
  destination_folder_id: "folder-1",
  expected_asset_count: 1,
  expected_record_count: 1,
  review_conflict_policy: "preserve",
  override_conflict_policy: "replace",
  status: "pending",
  processed_record_count: 0,
  processed_asset_count: 0,
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
} satisfies PhotoDataImportRun;

const assetCheckpoint = {
  asset_sequence: 1,
  asset_key: "asset-key-1",
  sha256: "abc",
  size_bytes: 4,
  format: "png",
  state: "registered",
  updated_at: "2026-01-01T00:00:00Z",
} satisfies PhotoDataImportAssetCheckpoint;

const recordCheckpoint = {
  record_sequence: 1,
  asset_key: "asset-key-1",
  kind: "review",
  outcome: "applied",
  updated_at: "2026-01-01T00:00:00Z",
} satisfies PhotoDataImportRecordCheckpoint;

const recordResult = {
  record_sequence: 1,
  asset_key: "asset-key-1",
  kind: "review",
  outcome: "applied",
} satisfies PhotoDataImportRecordResult;

const importPreview = {
  destination_observation: "best_effort_during_preview",
  local_verification: "client_reported",
  apply_supported: false,
  items: [{ asset_key: "asset-key-1", outcome: "ready", sha256: "abc", size_bytes: 4 }],
  references: [{ record_sequence: 1, asset_key: "asset-key-1", record_kind: "tag", reference_kind: "tag", label: "travel", outcome: "ready" }],
  authored_values: [{ record_sequence: 1, asset_key: "asset-key-1", kind: "review", outcome: "ready", available_choices: ["keep"] }],
  configuration: [{ section: "settings", key: "timezone", outcome: "ready" }],
} satisfies PhotoDataImportPreviewResponse;

const folderSettings = {
  recursive: true,
  max_depth: 4,
  preserve_hierarchy: true,
  suggest_categories_on_import: false,
  include_patterns: ["*.jpg"],
  exclude_patterns: [],
  accepted_formats: ["jpg"],
  default_tags: ["family"],
  duplicate_handling: "merge",
  metadata_policy: "basic",
} satisfies PhotoFolderSettings;

const sourceFolder = {
  id: "folder-1",
  library_id: "lib-1",
  label: "Camera",
  settings: folderSettings,
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
} satisfies PhotoSourceFolder;

const sourceLocation = {
  relative_path: "2026/photo.jpg",
  size_bytes: 20,
  source_modified_at: "2026-01-01T00:00:00Z",
  sha256: "abc",
} satisfies PhotoSourceFolderLocation;

const reconciliationRun = {
  id: "reconcile-1",
  library_id: "lib-1",
  source_folder_id: "folder-1",
  source_folder_label: "Camera",
  status: "scanning",
  expected_item_count: 1,
  added_count: 0,
  changed_count: 0,
  unchanged_count: 0,
  excluded_count: 0,
  unsupported_count: 0,
  missing_count: 0,
  move_candidate_count: 0,
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
  lease_token: "lease",
  lease_expires_at: "later",
} satisfies PhotoFolderReconciliationRun;

const reconciliationItem = {
  run_id: "reconcile-1",
  relative_path: "2026/photo.jpg",
  observed: true,
  disposition: "importable",
  relinked: false,
  outcome_state: "added",
  size_bytes: 20,
} satisfies PhotoFolderReconciliationItem;

const assetLocation = {
  source_folder_id: "folder-1",
  source_folder_label: "Camera",
  source_folder_removed: false,
  relative_path: "2026/photo.jpg",
  imported_at: "2026-01-01T00:00:00Z",
} satisfies PhotoAssetLocation;

const importedAssetEvidence = {
  evidence_status: "unverified_source",
  source_media_kind: "image",
  source_media_type: "image/jpeg",
  source_format: "jpg",
  source_width: 20,
  source_height: 30,
  source_orientation: 1,
  source_metadata: { camera: "sample" },
  source_imported_at: "2026-01-01T00:00:00Z",
  source_lifecycle_state: "active",
  source_package_fingerprint: "fingerprint",
  source_record_sequence: 1,
  imported_at: "2026-01-01T00:00:00Z",
} satisfies PhotoImportedAssetStateEvidence;

const importRunRecord = {
  id: "run-1",
  library_id: "lib-1",
  source_folder_id: "folder-1",
  source_folder_label: "Camera",
  settings: folderSettings,
  status: "running",
  total_count: 1,
  imported_count: 0,
  skipped_count: 0,
  unsupported_count: 0,
  duplicate_count: 0,
  failed_count: 0,
  retryable_count: 0,
  pending_count: 1,
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
} satisfies PhotoImportRun;

const importLease = {
  run_id: "run-1",
  lease_token: "lease",
  lease_expires_at: "later",
} satisfies PhotoImportRunLease;

const importRunWithLease = {
  ...importRunRecord,
  ...importLease,
} satisfies PhotoImportRunWithLease;

const importRunItem = {
  relative_path: "2026/photo.jpg",
  size_bytes: 20,
  state: "imported",
  category_state: "not_requested",
  updated_at: "2026-01-01T00:00:00Z",
} satisfies PhotoImportRunItem;

const repairItem = {
  kind: "import",
  run_id: "run-1",
  run_status: "failed",
  source_folder_id: "folder-1",
  source_folder_label: "Camera",
  source_folder_removed: false,
  relative_path: "2026/photo.jpg",
  size_bytes: 20,
  can_retry: true,
  updated_at: "2026-01-01T00:00:00Z",
} satisfies PhotoImportRepairItem;

const facePolicy = {
  face_detection_enabled: true,
  revision: 3,
  updated_at: "2026-01-01T00:00:00Z",
} satisfies PhotoFacePolicy;

const petPolicy = {
  pet_detection_enabled: false,
  revision: 4,
  pending_job_count: 0,
  cancellation_failure_count: 0,
} satisfies PhotoPetPolicy;

const faceDetection = {
  id: "face-1",
  library_id: "lib-1",
  asset_id: "asset-1",
  index: 0,
  x: 0.1,
  y: 0.2,
  width: 0.3,
  height: 0.4,
  confidence: 0.9,
  detector_id: "detector",
  detector_revision: "1",
  subject_id: "subject-1",
  subject_label: "Person",
  created_at: "2026-01-01T00:00:00Z",
} satisfies PhotoFaceDetection;

const importedRegion = {
  region_kind: "face",
  evidence_status: "unverified_source",
  source_index: 0,
  x: 0.1,
  y: 0.2,
  width: 0.3,
  height: 0.4,
  source_confidence: null,
  source_detector_id: "old-detector",
  source_subject_kind: "person",
  source_created_at: "2026-01-01T00:00:00Z",
  source_package_fingerprint: "fingerprint",
  source_record_sequence: 2,
} satisfies PhotoImportedRegionEvidence;

const petDetection = {
  id: "pet-1",
  library_id: "lib-1",
  asset_id: "asset-1",
  index: 1,
  x: 0.2,
  y: 0.3,
  width: 0.4,
  height: 0.5,
  label: "dog",
  confidence: 0.8,
  model_id: "model",
  model_version: "1",
  source_job_id: "job-1",
  subject_id: "subject-2",
  created_at: "2026-01-01T00:00:00Z",
} satisfies PhotoPetDetection;

const categorySuggestion = {
  id: "suggestion-1",
  library_id: "lib-1",
  asset_id: "asset-1",
  category: "nature",
  evidence_labels: ["tree"],
  confidence: 0.85,
  model_id: "model",
  model_version: "1",
  artifact_identity_status: "verified",
  artifact_id: "artifact-1",
  source_job_id: "job-1",
  review_state: "suggested",
  created_at: "2026-01-01T00:00:00Z",
} satisfies PhotoCategorySuggestion;

const importedCategoryEvidence = {
  evidence_status: "unverified_source",
  category: "nature",
  evidence_labels: ["tree"],
  source_confidence: 0.85,
  source_model_id: "model",
  source_artifact_identity_claim: "verified",
  source_review_state: "accepted",
  source_package_fingerprint: "fingerprint",
  source_record_sequence: 3,
  imported_at: "2026-01-01T00:00:00Z",
} satisfies PhotoImportedCategoryEvidence;

const photoAsset = {
  id: "asset-1", library_id: "lib-1", sha256: "a".repeat(64), blob_ref: "blob-1", media_type: "image/jpeg",
  format: "jpeg", width: 1200, height: 800, orientation: 1, size_bytes: 4096, relative_path: "2026/photo.jpg",
  location_count: 1, imported_at: "2026-01-01T00:00:00Z",
} satisfies PhotoAsset;
const savedSearch = {
  id: "search-1", library_id: "lib-1", label: "Favorites", query: "lake", sort: "newest",
  review_filters: { favorite: true, review_state: "keep", min_rating: 3 },
  structural_filters: { min_width: 100, orientation_state: "known" },
  created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-01T00:00:00Z",
} satisfies PhotoSavedSearch;
const album = {
  id: "album-1", library_id: "lib-1", label: "Trip", asset_count: 1,
  created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-01T00:00:00Z",
} satisfies PhotoAlbum;
const tag = {
  id: "tag-1", library_id: "lib-1", label: "lake", assignment_source: "user", review_state: "accepted",
  confidence: 1, created_at: "2026-01-01T00:00:00Z",
} satisfies PhotoTag;
const importedTag: PhotoImportedTagEvidence = {
  label: "lake", normalized_label: "lake", source_assignment_source: "model", source_confidence: 0.8,
  source_model_id: "tagger-v1", source_review_state: "suggested", source_created_at: "2025-12-30T00:00:00Z",
  evidence_status: "unverified_source", source_package_fingerprint: "sha256:abc", source_record_sequence: 2,
  imported_at: "2026-01-01T00:00:00Z",
};
const userTagSummary: PhotoUserTagSummary = {
  id: "tag-1", library_id: "lib-1", label: "lake", created_at: "2026-01-01T00:00:00Z",
  active_user_assignments: 2, removed_user_assignments: 0, suggested_model_assignments: 1,
  accepted_model_assignments: 0, rejected_model_assignments: 0,
};
const review: PhotoAssetReview = {
  library_id: "lib-1", asset_id: "asset-1", rating: 4, favorite: true, review_state: "keep", note: "",
};
const categoryOverride: PhotoCategoryOverride = {
  library_id: "lib-1", asset_id: "asset-1", override_set: true, categories: ["nature"],
};
const subject: PhotoSubject = {
  id: "subject-1", library_id: "lib-1", kind: "person", label: "Alex", created_at: "2026-01-01T00:00:00Z",
};

const validCases: Array<[string, ResponseDecoder<unknown>, unknown]> = [
  ["library list", isLibraryListResponse, { libraries: [library] }],
  ["audit page", isAuditEventsResponse, { events: [{ id: "e1", library_id: "lib-1", event_type: "import", occurred_at: "now" }], next_cursor: "" }],
  ["metadata run page", isMetadataReindexPage, { runs: [metadataRun], next_cursor: "" }],
  ["metadata run response", isMetadataReindexRunResponse, { run: metadataRun }],
  ["metadata item page", isMetadataReindexItemsResponse, { items: [metadataItem], next_cursor: "" }],
  ["metadata process response", isMetadataReindexProcessResponse, { run: metadataRun, processed: 1, failed: 0, next_cursor: "" }],
  ["thumbnail run page", isThumbnailIndexRunsResponse, { runs: [thumbnailRun], next_cursor: "" }],
  ["thumbnail run response", isThumbnailIndexRunResponse, { run: thumbnailRun }],
  ["thumbnail retention", isThumbnailRetentionResponse, { status: retentionStatus }],
  ["library", isPhotoLibrary, library],
  ["configuration import", isPhotoLibraryConfigurationImportResult, { status: "merged", folders: 1, tags: 2, albums: 3, subjects: 4, saved_views: 5, detection_policies_applied: true, pet_job_cancellation_failures: 0 }],
  ["export run response", isPhotoDataExportRunResponse, { run: exportRun }],
  ["export runs page", isPhotoDataExportRunsResponse, { runs: [exportRun], next_cursor: "" }],
  ["export items page", isPhotoDataExportItemsResponse, { items: [exportItem], next_cursor: "" }],
  ["export records page", isPhotoDataExportRecordsResponse, { records: [exportRecord], next_cursor: "" }],
  ["deleted export", isDeletedDataExportResponse, { status: "deleted" }],
  ["unknown JSON configuration", isUnknownJSON, { arbitrary: [true, 1, null] }],
  ["import preview", isPhotoDataImportPreviewResponse, importPreview],
  ["import runs page", isPhotoDataImportRunsResponse, { runs: [importRun], next_cursor: "" }],
  ["import run response", isPhotoDataImportRunResponse, { run: importRun }],
  ["import run lease", isPhotoDataImportRunLease, { run: importRun, lease_token: "lease", lease_expires_at: "later" }],
  ["import asset page", isPhotoDataImportAssetsResponse, { items: [assetCheckpoint] }],
  ["import asset response", isPhotoDataImportAssetResponse, { item: assetCheckpoint }],
  ["import record page", isPhotoDataImportRecordsResponse, { items: [recordCheckpoint] }],
  ["import record results", isPhotoDataImportRecordResultsResponse, { results: [recordResult] }],
  ["source folders", isPhotoSourceFoldersResponse, { folders: [sourceFolder] }],
  ["source folder", isPhotoSourceFolderResponse, sourceFolder],
  ["pending paths", isPendingPathsResponse, { pending_paths: ["2026/photo.jpg"] }],
  ["source folder locations", isPhotoSourceFolderLocationsResponse, { locations: [sourceLocation], next_cursor: "" }],
  ["folder reconciliation run", isPhotoFolderReconciliationRunResponse, reconciliationRun],
  ["folder reconciliation page", isPhotoFolderReconciliationsResponse, { reconciliations: [reconciliationRun], next_cursor: "" }],
  ["folder reconciliation items", isPhotoFolderReconciliationItemsResponse, { items: [reconciliationItem], next_cursor: "" }],
  ["asset locations", isPhotoAssetLocationsResponse, { locations: [assetLocation], next_cursor: "" }],
  ["imported asset evidence", isImportedAssetStateEvidenceResponse, { evidence: [importedAssetEvidence], truncated: false }],
  ["import runs", isPhotoImportRunsResponse, { runs: [importRunRecord] }],
  ["import run", isPhotoImportRunResponse, importRunRecord],
  ["import run items", isPhotoImportRunItemsResponse, { items: [importRunItem], next_cursor: "" }],
  ["repair queue", isPhotoImportRepairQueueResponse, { items: [repairItem], next_cursor: "" }],
  ["import run lease", isPhotoImportRunLeaseResponse, importLease],
  ["import run with lease", isPhotoImportRunWithLeaseResponse, importRunWithLease],
  ["import heartbeat", isImportRunHeartbeatResponse, { lease_expires_at: "later" }],
  ["face policy", isPhotoFacePolicyResponse, facePolicy],
  ["pet policy", isPhotoPetPolicyResponse, petPolicy],
  ["face detections with imported evidence", isPhotoFaceDetectionsResponse, { faces: [faceDetection], imported_evidence: [importedRegion], imported_evidence_truncated: false }],
  ["detected faces", isDetectedFacesResponse, { faces: [faceDetection] }],
  ["pet detections with imported evidence", isPhotoPetDetectionsResponse, { detections: [petDetection], imported_evidence: [importedRegion], imported_evidence_truncated: false }],
  ["pet job", isPhotoPetJobResponse, { job_id: "job-1", model_id: "model", revision: 2 }],
  ["saved pet detections", isSavedPetDetectionsResponse, { detections: [petDetection] }],
  ["category suggestions with imported evidence", isPhotoCategorySuggestionsResponse, { suggestions: [categorySuggestion], imported_evidence: [importedCategoryEvidence], imported_evidence_truncated: false }],
  ["category job", isPhotoCategoryJobResponse, { job_id: "job-1", model_id: "model", tier: "fast", estimated_seconds: 2 }],
  ["saved category suggestions", isSavedPhotoCategorySuggestionsResponse, { suggestions: [categorySuggestion] }],
  ["reviewed category suggestion", isReviewedPhotoCategorySuggestionResponse, { suggestion: categorySuggestion }],
  ["saved search", isPhotoSavedSearchResponse, savedSearch],
  ["saved searches", isPhotoSavedSearchesResponse, { saved_searches: [savedSearch] }],
  ["album", isPhotoAlbumResponse, album],
  ["albums", isPhotoAlbumsResponse, { albums: [album] }],
  ["assets", isPhotoAssetListResponse, { assets: [photoAsset], next_cursor: "" }],
  ["album assets", isPhotoAlbumAssetsResponse, { assets: [photoAsset], next_cursor: "" }],
  ["asset tags", isPhotoAssetTagsResponse, { tags: [tag], imported_evidence: [importedTag], imported_evidence_truncated: false }],
  ["collection tags", isPhotoCollectionTagsResponse, { tags: [userTagSummary], next_cursor: "" }],
  ["tag", isPhotoTagResponse, tag],
  ["restored tag", isRestoredTagResponse, { restored: true }],
  ["tag count", (value) => isCountResponse(value, "assigned_count"), { assigned_count: 1 }],
  ["asset review", isPhotoAssetReviewResponse, { review }],
  ["trashed asset", (value) => isAssetLifecycleResponse(value, "trashed"), { asset_id: "asset-1", lifecycle_state: "trashed" }],
  ["restored asset", (value) => isAssetLifecycleResponse(value, "active"), { asset_id: "asset-1", lifecycle_state: "active" }],
  ["batch trashed assets", (value) => isBatchAssetLifecycleResponse(value, "trashed"), { updated_count: 2, lifecycle_state: "trashed" }],
  ["batch restored assets", (value) => isBatchAssetLifecycleResponse(value, "active"), { updated_count: 2, lifecycle_state: "active" }],
  ["category override", isPhotoCategoryOverrideResponse, { override: categoryOverride }],
  ["subjects", isPhotoSubjectsResponse, { subjects: [subject] }],
  ["subject", isPhotoSubjectResponse, subject],
  ["merged subject", isMergedPhotoSubjectResponse, { subject }],
  ["split subject", isSplitPhotoSubjectResponse, { subject, moved_photo_count: 1, moved_region_count: 2 }],
];

describe("Photo Library response decoders", () => {
  afterEach(() => vi.unstubAllGlobals());

  it.each(validCases)("accepts valid %s fixtures", (_name, decode, fixture) => {
    expect(decode(fixture)).toBe(true);
  });

  it("rejects wrong roots, missing fields, wrong scalars, nested objects, arrays and enums", () => {
    expect(isLibraryListResponse([])).toBe(false);
    expect(isLibraryListResponse({ libraries: [{ ...library, name: 2 }] })).toBe(false);
    expect(isLibraryListResponse({ libraries: [{ ...library, default_metadata_policy: "unknown" }] })).toBe(false);
    expect(isMetadataReindexRunResponse({ run: { ...metadataRun, failed_count: "0" } })).toBe(false);
    expect(isMetadataReindexPage({ runs: [{ ...metadataRun, status: "waiting" }], next_cursor: "" })).toBe(false);
    expect(isThumbnailIndexRunsResponse({ runs: [null], next_cursor: "" })).toBe(false);
    expect(isPhotoDataExportItemsResponse({ items: [{ ...exportItem, width: "2" }], next_cursor: "" })).toBe(false);
    expect(isPhotoDataExportItemsResponse({ items: [{ ...exportItem, lifecycle_state: "deleted" }], next_cursor: "" })).toBe(false);
    expect(isPhotoDataExportRecordsResponse({ records: [{ ...exportRecord, payload: [] }], next_cursor: "" })).toBe(false);
    expect(isPhotoDataImportPreviewResponse({ ...importPreview, references: [{ ...importPreview.references[0], reference_kind: "unknown" }] })).toBe(false);
    expect(isPhotoDataImportPreviewResponse({ ...importPreview, items: [null] })).toBe(false);
    expect(isPhotoDataImportRunLease({ run: { ...importRun, review_conflict_policy: "merge" }, lease_token: "t", lease_expires_at: "x" })).toBe(false);
    expect(isPhotoDataImportAssetsResponse({ items: [{ ...assetCheckpoint, asset_sequence: "1" }] })).toBe(false);
    expect(isPhotoDataImportRecordsResponse({ items: [{ ...recordCheckpoint, outcome: 1 }] })).toBe(false);
    expect(isPhotoDataImportRecordResultsResponse({ results: [null] })).toBe(false);
    expect(isThumbnailRetentionResponse({ status: { ...retentionStatus, has_issue: "false" } })).toBe(false);
    expect(isPhotoSourceFoldersResponse({ folders: [{ ...sourceFolder, settings: { ...folderSettings, include_patterns: "*.jpg" } }] })).toBe(false);
    expect(isPhotoSourceFolderResponse({ ...sourceFolder, settings: { ...folderSettings, metadata_policy: "unknown" } })).toBe(false);
    expect(isPhotoSourceFolderLocationsResponse({ locations: [{ ...sourceLocation, size_bytes: "20" }], next_cursor: "" })).toBe(false);
    expect(isPhotoFolderReconciliationRunResponse({ ...reconciliationRun, status: "queued" })).toBe(false);
    expect(isPhotoFolderReconciliationRunResponse({ ...reconciliationRun, failure_code: "network_error" })).toBe(false);
    expect(isPhotoFolderReconciliationItemsResponse({ items: [{ ...reconciliationItem, disposition: "unknown" }], next_cursor: "" })).toBe(false);
    expect(isPhotoAssetLocationsResponse({ locations: [{ ...assetLocation, source_folder_removed: "false" }], next_cursor: "" })).toBe(false);
    expect(isImportedAssetStateEvidenceResponse({ evidence: [{ ...importedAssetEvidence, source_metadata: [] }], truncated: false })).toBe(false);
    expect(isPhotoImportRunsResponse({ runs: [{ ...importRunRecord, settings: { recursive: true } }] })).toBe(false);
    expect(isPhotoImportRunItemsResponse({ items: [{ ...importRunItem, category_state: "queued" }], next_cursor: "" })).toBe(false);
    expect(isPhotoImportRepairQueueResponse({ items: [{ ...repairItem, run_status: "queued" }], next_cursor: "" })).toBe(false);
    expect(isPhotoImportRunLeaseResponse({ run_id: "run-1", lease_token: "lease" })).toBe(false);
    expect(isPhotoImportRunWithLeaseResponse({ ...importRunWithLease, lease_expires_at: 5 })).toBe(false);
    expect(isPendingPathsResponse({ pending_paths: ["valid", 2] })).toBe(false);
    expect(isImportRunHeartbeatResponse({})).toBe(false);
    expect(isPhotoFacePolicyResponse({ ...facePolicy, revision: "3" })).toBe(false);
    expect(isPhotoFacePolicyResponse({ face_detection_enabled: true })).toBe(false);
    expect(isPhotoPetPolicyResponse({ ...petPolicy, pet_detection_enabled: 1 })).toBe(false);
    expect(isPhotoFaceDetectionsResponse({ faces: [{ ...faceDetection, width: "0.3" }], imported_evidence: [], imported_evidence_truncated: false })).toBe(false);
    expect(isPhotoFaceDetectionsResponse({ faces: [faceDetection], imported_evidence: [{ ...importedRegion, region_kind: "body" }], imported_evidence_truncated: false })).toBe(false);
    expect(isPhotoFaceDetectionsResponse({ faces: [], imported_evidence: [], imported_evidence_truncated: "false" })).toBe(false);
    expect(isPhotoPetDetectionsResponse({ detections: [null], imported_evidence: [], imported_evidence_truncated: false })).toBe(false);
    expect(isPhotoPetDetectionsResponse({ detections: [petDetection], imported_evidence: [{ ...importedRegion, source_confidence: "0.8" }], imported_evidence_truncated: false })).toBe(false);
    expect(isPhotoPetJobResponse({ job_id: "job-1", model_id: "model", revision: "2" })).toBe(false);
    expect(isPhotoCategorySuggestionsResponse({ suggestions: [{ ...categorySuggestion, category: "unknown" }], imported_evidence: [], imported_evidence_truncated: false })).toBe(false);
    expect(isPhotoCategorySuggestionsResponse({ suggestions: [], imported_evidence: [] })).toBe(false);
    expect(isPhotoCategorySuggestionsResponse({ suggestions: [categorySuggestion], imported_evidence: [{ ...importedCategoryEvidence, source_review_state: "pending" }], imported_evidence_truncated: false })).toBe(false);
    expect(isPhotoCategorySuggestionsResponse({ suggestions: [{ ...categorySuggestion, evidence_labels: ["tree", 1] }], imported_evidence: [], imported_evidence_truncated: false })).toBe(false);
    expect(isSavedPhotoCategorySuggestionsResponse([])).toBe(false);
    expect(isReviewedPhotoCategorySuggestionResponse({ suggestion: { ...categorySuggestion, artifact_identity_status: "claimed" } })).toBe(false);
    expect(isPhotoAssetListResponse({ assets: [{ ...photoAsset, width: "1200" }], next_cursor: "" })).toBe(false);
    expect(isPhotoSavedSearchesResponse({ saved_searches: [{ ...savedSearch, review_filters: { review_state: "pending" } }] })).toBe(false);
    expect(isPhotoSavedSearchResponse({ ...savedSearch, sort: "random" })).toBe(false);
    expect(isPhotoAlbumsResponse({ albums: [{ ...album, asset_count: "1" }] })).toBe(false);
    expect(isPhotoAlbumAssetsResponse({ assets: [null], next_cursor: "" })).toBe(false);
    expect(isPhotoAssetTagsResponse({ tags: [tag], imported_evidence: [{ ...importedTag, evidence_status: "verified" }], imported_evidence_truncated: false })).toBe(false);
    expect(isPhotoAssetTagsResponse({ tags: [{ ...tag, review_state: "pending" }], imported_evidence: [], imported_evidence_truncated: false })).toBe(false);
    expect(isPhotoCollectionTagsResponse({ tags: [{ ...userTagSummary, active_user_assignments: "2" }], next_cursor: "" })).toBe(false);
    expect(isPhotoTagResponse({ ...tag, assignment_source: "import" })).toBe(false);
    expect(isRestoredTagResponse({ restored: "true" })).toBe(false);
    expect(isCountResponse({ added_count: "1" }, "added_count")).toBe(false);
    expect(isPhotoAssetReviewResponse({ review: { ...review, favorite: 1 } })).toBe(false);
    expect(isPhotoAssetReviewResponse({ review: { ...review, review_state: "pending" } })).toBe(false);
    expect(isAssetLifecycleResponse({ asset_id: "asset-1", lifecycle_state: "active" }, "trashed")).toBe(false);
    expect(isBatchAssetLifecycleResponse({ updated_count: "2", lifecycle_state: "active" }, "active")).toBe(false);
    expect(isPhotoCategoryOverrideResponse({ override: { ...categoryOverride, categories: ["invalid"] } })).toBe(false);
    expect(isPhotoSubjectsResponse({ subjects: [{ ...subject, kind: "organization" }] })).toBe(false);
    expect(isPhotoSubjectResponse({ ...subject, id: 3 })).toBe(false);
    expect(isMergedPhotoSubjectResponse({ subject: null })).toBe(false);
    expect(isSplitPhotoSubjectResponse({ subject, moved_photo_count: 1, moved_region_count: "2" })).toBe(false);
  });

  it("accepts valid endpoint JSON and rejects malformed JSON and malformed response roots", async () => {
    const fetchMock = vi.fn()
      .mockResolvedValueOnce(new Response(JSON.stringify({ libraries: [library] }), { status: 200 }))
      .mockResolvedValueOnce(new Response("{", { status: 200 }))
      .mockResolvedValueOnce(new Response(JSON.stringify({ libraries: [{ id: "missing-fields" }] }), { status: 200 }))
      .mockResolvedValueOnce(new Response(JSON.stringify({ folders: [sourceFolder] }), { status: 200 }))
      .mockResolvedValueOnce(new Response(JSON.stringify({ folders: [{ ...sourceFolder, settings: {} }] }), { status: 200 }))
      .mockResolvedValueOnce(new Response(JSON.stringify({ faces: [faceDetection], imported_evidence: [importedRegion], imported_evidence_truncated: false }), { status: 200 }))
      .mockResolvedValueOnce(new Response(JSON.stringify({ faces: [{ ...faceDetection, confidence: "high" }] }), { status: 200 }))
      .mockResolvedValueOnce(new Response(JSON.stringify({ saved_searches: [savedSearch] }), { status: 200 }))
      .mockResolvedValueOnce(new Response(JSON.stringify({ saved_searches: [{ ...savedSearch, review_filters: [] }] }), { status: 200 }))
      .mockResolvedValueOnce(new Response("not-json", { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);

    await expect(photoLibraryClient.listLibraries()).resolves.toEqual({ libraries: [library] });
    await expect(photoLibraryClient.listLibraries()).rejects.toThrow(/valid JSON/);
    await expect(photoLibraryClient.listLibraries()).rejects.toThrow(/expected contract/);
    await expect(photoLibraryClient.listFolders("lib-1")).resolves.toEqual({ folders: [sourceFolder] });
    await expect(photoLibraryClient.listFolders("lib-1")).rejects.toThrow(/expected contract/);
    await expect(photoLibraryClient.listFaceDetections("lib-1", "asset-1")).resolves.toEqual({ faces: [faceDetection], imported_evidence: [importedRegion], imported_evidence_truncated: false });
    await expect(photoLibraryClient.listFaceDetections("lib-1", "asset-1")).rejects.toThrow(/expected contract/);
    await expect(photoLibraryClient.listSavedSearches("lib-1")).resolves.toEqual({ saved_searches: [savedSearch] });
    await expect(photoLibraryClient.listSavedSearches("lib-1")).rejects.toThrow(/expected contract/);
    await expect(photoLibraryClient.listSavedSearches("lib-1")).rejects.toThrow(/valid JSON/);
    expect(fetchMock).toHaveBeenCalledTimes(10);
  });
});
