import type {
  PhotoAuditEvent,
  PhotoDataExportItem,
  PhotoDataExportRecord,
  PhotoDataExportRun,
  PhotoDataImportAssetCheckpoint,
  PhotoDataImportFolderMapping,
  PhotoDataImportPreviewResponse,
  PhotoDataImportRecordCheckpoint,
  PhotoDataImportRecordResult,
  PhotoDataImportRun,
  PhotoDataImportRunLease,
  PhotoAssetLocation,
  PhotoAsset,
  PhotoAssetReview,
  PhotoAssetReviewFilters,
  PhotoAssetStructuralFilters,
  PhotoAlbum,
  PhotoCategory,
  PhotoCategoryOverride,
  PhotoCategorySuggestion,
  PhotoFaceDetection,
  PhotoFacePolicy,
  PhotoFolderReconciliationItem,
  PhotoFolderReconciliationRun,
  PhotoFolderSettings,
  PhotoImportedAssetStateEvidence,
  PhotoImportedCategoryEvidence,
  PhotoImportedRegionEvidence,
  PhotoImportRepairItem,
  PhotoImportRun,
  PhotoImportRunItem,
  PhotoImportRunLease,
  PhotoImportRunWithLease,
  PhotoPetDetection,
  PhotoPetPolicy,
  PhotoSavedSearch,
  PhotoSubject,
  PhotoTag,
  PhotoImportedTagEvidence,
  PhotoUserTagSummary,
  PhotoLibrary,
  PhotoLibraryConfigurationImportResult,
  PhotoMetadataReindexItem,
  PhotoMetadataReindexRun,
  PhotoSourceFolder,
  PhotoSourceFolderLocation,
  PhotoThumbnailIndexRun,
  PhotoThumbnailRetentionStatus,
} from "./photoLibrary";

export type ResponseDecoder<T> = (value: unknown) => value is T;

type RecordValue = Record<string, unknown>;

function isRecord(value: unknown): value is RecordValue {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function hasStrings(record: RecordValue, ...keys: string[]): boolean {
  return keys.every((key) => typeof record[key] === "string");
}

function hasNumbers(record: RecordValue, ...keys: string[]): boolean {
  return keys.every((key) => typeof record[key] === "number" && Number.isFinite(record[key]));
}

function hasBooleans(record: RecordValue, ...keys: string[]): boolean {
  return keys.every((key) => typeof record[key] === "boolean");
}

function optionalString(record: RecordValue, key: string): boolean {
  return record[key] === undefined || typeof record[key] === "string";
}

function optionalNumber(record: RecordValue, key: string): boolean {
  return record[key] === undefined || (typeof record[key] === "number" && Number.isFinite(record[key]));
}

function optionalBoolean(record: RecordValue, key: string): boolean {
  return record[key] === undefined || typeof record[key] === "boolean";
}

function isArrayOf<T>(value: unknown, item: ResponseDecoder<T>): value is T[] {
  return Array.isArray(value) && value.every(item);
}

function isString(value: unknown): value is string {
  return typeof value === "string";
}

function isOneOf<const Values extends readonly string[]>(value: unknown, values: Values): value is Values[number] {
  return typeof value === "string" && values.includes(value);
}

export function isPhotoLibrary(value: unknown): value is PhotoLibrary {
  if (!isRecord(value)) return false;
  return hasStrings(value, "id", "name", "timezone", "created_at", "updated_at") &&
    isOneOf(value.default_metadata_policy, ["none", "basic", "descriptive"] as const);
}

export function isLibraryListResponse(value: unknown): value is { libraries: PhotoLibrary[] } {
  return isRecord(value) && isArrayOf(value.libraries, isPhotoLibrary);
}

function isPhotoAuditEvent(value: unknown): value is PhotoAuditEvent {
  if (!isRecord(value)) return false;
  return hasStrings(value, "id", "library_id", "event_type", "occurred_at") && optionalNumber(value, "quantity") && optionalString(value, "outcome");
}

export function isAuditEventsResponse(value: unknown): value is { events: PhotoAuditEvent[]; next_cursor: string } {
  return isRecord(value) && isArrayOf(value.events, isPhotoAuditEvent) && hasStrings(value, "next_cursor");
}

function isPhotoMetadataReindexRun(value: unknown): value is PhotoMetadataReindexRun {
  if (!isRecord(value)) return false;
  return hasStrings(value, "id", "library_id", "timezone", "extractor_version", "parser_version", "created_at", "updated_at") &&
    isOneOf(value.policy, ["basic", "descriptive"] as const) &&
    isOneOf(value.status, ["pending", "running", "completed", "completed_with_failures", "cancelled"] as const) &&
    hasNumbers(value, "total_count", "pending_count", "processing_count", "complete_count", "failed_count") &&
    optionalString(value, "completed_at");
}

function isPhotoMetadataReindexItem(value: unknown): value is PhotoMetadataReindexItem {
  if (!isRecord(value)) return false;
  return hasStrings(value, "asset_id", "updated_at") &&
    isOneOf(value.state, ["pending", "processing", "complete", "failed"] as const) &&
    optionalString(value, "failure_code");
}

export function isMetadataReindexPage(value: unknown): value is { runs: PhotoMetadataReindexRun[]; next_cursor: string } {
  return isRecord(value) && isArrayOf(value.runs, isPhotoMetadataReindexRun) && hasStrings(value, "next_cursor");
}

export function isMetadataReindexRunResponse(value: unknown): value is { run: PhotoMetadataReindexRun } {
  return isRecord(value) && isPhotoMetadataReindexRun(value.run);
}

export function isMetadataReindexItemsResponse(value: unknown): value is { items: PhotoMetadataReindexItem[]; next_cursor: string } {
  return isRecord(value) && isArrayOf(value.items, isPhotoMetadataReindexItem) && hasStrings(value, "next_cursor");
}

export function isMetadataReindexProcessResponse(value: unknown): value is { run: PhotoMetadataReindexRun; processed: number; failed: number; next_cursor: string } {
  return isRecord(value) && isPhotoMetadataReindexRun(value.run) && hasNumbers(value, "processed", "failed") && hasStrings(value, "next_cursor");
}

function isPhotoThumbnailIndexRun(value: unknown): value is PhotoThumbnailIndexRun {
  if (!isRecord(value)) return false;
  return hasStrings(value, "id", "library_id", "spec_version", "created_at", "updated_at") &&
    isOneOf(value.status, ["pending", "running", "paused", "completed", "completed_with_failures", "canceling", "cancelled", "failed"] as const) &&
    hasNumbers(value, "total_count", "pending_count", "processing_count", "ready_count", "failed_count", "cancelled_count", "submission_attempt") &&
    optionalString(value, "job_id") && optionalString(value, "completed_at");
}

function isPhotoThumbnailRetentionStatus(value: unknown): value is PhotoThumbnailRetentionStatus {
  if (!isRecord(value)) return false;
  return hasStrings(value, "entry") && hasNumbers(value, "budget_max_bytes", "budget_max_age_seconds") &&
    hasBooleans(value, "available", "over_budget", "incomplete", "refused", "has_issue") &&
    optionalString(value, "measured_at") &&
    ["used_bytes", "entry_count", "freed_bytes", "deleted"].every((key) => optionalNumber(value, key));
}

export function isThumbnailIndexRunsResponse(value: unknown): value is { runs: PhotoThumbnailIndexRun[]; next_cursor: string } {
  return isRecord(value) && isArrayOf(value.runs, isPhotoThumbnailIndexRun) && hasStrings(value, "next_cursor");
}

export function isThumbnailRetentionResponse(value: unknown): value is { status: PhotoThumbnailRetentionStatus } {
  return isRecord(value) && isPhotoThumbnailRetentionStatus(value.status);
}

export function isThumbnailIndexRunResponse(value: unknown): value is { run: PhotoThumbnailIndexRun } {
  return isRecord(value) && isPhotoThumbnailIndexRun(value.run);
}

export function isPhotoLibraryConfigurationImportResult(value: unknown): value is PhotoLibraryConfigurationImportResult {
  if (!isRecord(value)) return false;
  return value.status === "merged" && hasNumbers(value, "folders", "tags", "albums", "subjects", "saved_views", "pet_job_cancellation_failures") &&
    hasBooleans(value, "detection_policies_applied");
}

function isPhotoDataExportRun(value: unknown): value is PhotoDataExportRun {
  if (!isRecord(value)) return false;
  return hasStrings(value, "id", "library_id", "library_name", "timezone", "created_at") && value.status === "snapshot_ready" &&
    hasNumbers(value, "format_version", "catalog_snapshot_version", "record_count", "total_count");
}

function isPhotoDataExportItem(value: unknown): value is PhotoDataExportItem {
  if (!isRecord(value)) return false;
  return hasStrings(value, "asset_id", "sha256", "media_kind", "media_type", "format", "imported_at", "relative_path") &&
    hasNumbers(value, "size_bytes", "width", "height", "orientation") &&
    isOneOf(value.lifecycle_state, ["active", "trashed"] as const) &&
    optionalString(value, "capture_time_utc");
}

function isPhotoDataExportRecord(value: unknown): value is PhotoDataExportRecord {
  return isRecord(value) && hasStrings(value, "asset_key", "kind") && isRecord(value.payload);
}

export function isPhotoDataExportRunResponse(value: unknown): value is { run: PhotoDataExportRun } {
  return isRecord(value) && isPhotoDataExportRun(value.run);
}

export function isPhotoDataExportRunsResponse(value: unknown): value is { runs: PhotoDataExportRun[]; next_cursor: string } {
  return isRecord(value) && isArrayOf(value.runs, isPhotoDataExportRun) && hasStrings(value, "next_cursor");
}

export function isPhotoDataExportItemsResponse(value: unknown): value is { items: PhotoDataExportItem[]; next_cursor: string } {
  return isRecord(value) && isArrayOf(value.items, isPhotoDataExportItem) && hasStrings(value, "next_cursor");
}

export function isPhotoDataExportRecordsResponse(value: unknown): value is { records: PhotoDataExportRecord[]; next_cursor: string } {
  return isRecord(value) && isArrayOf(value.records, isPhotoDataExportRecord) && hasStrings(value, "next_cursor");
}

export function isDeletedDataExportResponse(value: unknown): value is { status: "deleted" } {
  return isRecord(value) && value.status === "deleted";
}

function isPreviewItem(value: unknown): value is PhotoDataImportPreviewResponse["items"][number] {
  return isRecord(value) && hasStrings(value, "asset_key", "outcome", "sha256") && hasNumbers(value, "size_bytes") && optionalString(value, "destination_asset_id");
}

function isPreviewReference(value: unknown): value is PhotoDataImportPreviewResponse["references"][number] {
  if (!isRecord(value) || !hasStrings(value, "asset_key", "record_kind", "label", "outcome") || !hasNumbers(value, "record_sequence")) return false;
  return isOneOf(value.reference_kind, ["folder", "tag", "album", "subject", "category"] as const) &&
    (value.subject_kind === undefined || isOneOf(value.subject_kind, ["person", "pet"] as const)) &&
    optionalBoolean(value, "source_archived") && optionalString(value, "destination_folder_id") && optionalString(value, "destination_state");
}

function isPreviewAuthoredValue(value: unknown): value is PhotoDataImportPreviewResponse["authored_values"][number] {
  return isRecord(value) && hasStrings(value, "asset_key", "kind", "outcome") && hasNumbers(value, "record_sequence") &&
    (value.available_choices === undefined || isArrayOf(value.available_choices, (choice): choice is string => typeof choice === "string"));
}

function isPreviewConfiguration(value: unknown): value is PhotoDataImportPreviewResponse["configuration"][number] {
  return isRecord(value) && hasStrings(value, "section", "key", "outcome");
}

export function isPhotoDataImportPreviewResponse(value: unknown): value is PhotoDataImportPreviewResponse {
  return isRecord(value) && value.destination_observation === "best_effort_during_preview" && value.local_verification === "client_reported" && value.apply_supported === false &&
    isArrayOf(value.items, isPreviewItem) && isArrayOf(value.references, isPreviewReference) &&
    isArrayOf(value.authored_values, isPreviewAuthoredValue) && isArrayOf(value.configuration, isPreviewConfiguration);
}

function isPhotoDataImportFolderMapping(value: unknown): value is PhotoDataImportFolderMapping {
  return isRecord(value) && hasStrings(value, "source_folder_label", "destination_folder_id");
}

function isPhotoDataImportRun(value: unknown): value is PhotoDataImportRun {
  if (!isRecord(value)) return false;
  return hasStrings(value, "id", "library_id", "package_fingerprint", "destination_folder_id", "status", "created_at", "updated_at") &&
    hasNumbers(value, "format_version", "expected_asset_count", "expected_record_count", "processed_record_count", "processed_asset_count") &&
    isOneOf(value.review_conflict_policy, ["preserve", "replace"] as const) &&
    isOneOf(value.override_conflict_policy, ["preserve", "replace"] as const) &&
    (value.folder_mappings === undefined || isArrayOf(value.folder_mappings, isPhotoDataImportFolderMapping));
}

export function isPhotoDataImportRunsResponse(value: unknown): value is { runs: PhotoDataImportRun[]; next_cursor: string } {
  return isRecord(value) && isArrayOf(value.runs, isPhotoDataImportRun) && hasStrings(value, "next_cursor");
}

export function isPhotoDataImportRunResponse(value: unknown): value is { run: PhotoDataImportRun } {
  return isRecord(value) && isPhotoDataImportRun(value.run);
}

export function isPhotoDataImportRunLease(value: unknown): value is PhotoDataImportRunLease {
  return isRecord(value) && isPhotoDataImportRun(value.run) && hasStrings(value, "lease_token", "lease_expires_at");
}

function isPhotoDataImportAssetCheckpoint(value: unknown): value is PhotoDataImportAssetCheckpoint {
  return isRecord(value) && hasStrings(value, "asset_key", "sha256", "format", "state", "updated_at") &&
    hasNumbers(value, "asset_sequence", "size_bytes") && optionalString(value, "outcome_code") && optionalString(value, "destination_asset_id");
}

export function isPhotoDataImportAssetsResponse(value: unknown): value is { items: PhotoDataImportAssetCheckpoint[] } {
  return isRecord(value) && isArrayOf(value.items, isPhotoDataImportAssetCheckpoint);
}

export function isPhotoDataImportAssetResponse(value: unknown): value is { item: PhotoDataImportAssetCheckpoint } {
  return isRecord(value) && isPhotoDataImportAssetCheckpoint(value.item);
}

function isPhotoDataImportRecordCheckpoint(value: unknown): value is PhotoDataImportRecordCheckpoint {
  return isRecord(value) && hasNumbers(value, "record_sequence") && hasStrings(value, "asset_key", "kind", "outcome", "updated_at") &&
    optionalString(value, "destination_asset_id") && optionalString(value, "failure_code");
}

function isPhotoDataImportRecordResult(value: unknown): value is PhotoDataImportRecordResult {
  return isRecord(value) && hasNumbers(value, "record_sequence") && hasStrings(value, "asset_key", "kind", "outcome") && optionalString(value, "failure_code");
}

export function isPhotoDataImportRecordsResponse(value: unknown): value is { items: PhotoDataImportRecordCheckpoint[] } {
  return isRecord(value) && isArrayOf(value.items, isPhotoDataImportRecordCheckpoint);
}

export function isPhotoDataImportRecordResultsResponse(value: unknown): value is { results: PhotoDataImportRecordResult[] } {
  return isRecord(value) && isArrayOf(value.results, isPhotoDataImportRecordResult);
}

function isStringArray(value: unknown): value is string[] {
  return isArrayOf(value, isString);
}

function isPhotoFolderSettings(value: unknown): value is PhotoFolderSettings {
  if (!isRecord(value)) return false;
  return hasBooleans(value, "recursive", "preserve_hierarchy", "suggest_categories_on_import") && hasNumbers(value, "max_depth") &&
    ["include_patterns", "exclude_patterns", "accepted_formats", "default_tags"].every((key) => value[key] === undefined || isStringArray(value[key])) &&
    (value.duplicate_handling === undefined || isOneOf(value.duplicate_handling, ["merge", "link_only"] as const)) &&
    (value.metadata_policy === undefined || isOneOf(value.metadata_policy, ["none", "basic", "descriptive", ""] as const));
}

function isPhotoSourceFolder(value: unknown): value is PhotoSourceFolder {
  return isRecord(value) && hasStrings(value, "id", "library_id", "label", "created_at", "updated_at") &&
    isPhotoFolderSettings(value.settings) && optionalString(value, "removed_at");
}

export function isPhotoSourceFoldersResponse(value: unknown): value is { folders: PhotoSourceFolder[] } {
  return isRecord(value) && isArrayOf(value.folders, isPhotoSourceFolder);
}

export function isPhotoSourceFolderResponse(value: unknown): value is PhotoSourceFolder {
  return isPhotoSourceFolder(value);
}

function isPhotoSourceFolderLocation(value: unknown): value is PhotoSourceFolderLocation {
  return isRecord(value) && hasStrings(value, "relative_path") && hasNumbers(value, "size_bytes") &&
    optionalString(value, "source_modified_at") && optionalString(value, "sha256");
}

export function isPhotoSourceFolderLocationsResponse(value: unknown): value is { locations: PhotoSourceFolderLocation[]; next_cursor: string } {
  return isRecord(value) && isArrayOf(value.locations, isPhotoSourceFolderLocation) && hasStrings(value, "next_cursor");
}

function isPhotoFolderReconciliationRun(value: unknown): value is PhotoFolderReconciliationRun {
  if (!isRecord(value)) return false;
  return hasStrings(value, "id", "library_id", "source_folder_id", "source_folder_label", "created_at", "updated_at") &&
    isOneOf(value.status, ["scanning", "completed", "interrupted", "unavailable"] as const) &&
    (value.failure_code === undefined || isOneOf(value.failure_code, ["permission_denied", "unavailable"] as const)) &&
    hasNumbers(value, "expected_item_count", "added_count", "changed_count", "unchanged_count", "excluded_count", "unsupported_count", "missing_count", "move_candidate_count") &&
    optionalString(value, "completed_at") && optionalString(value, "lease_token") && optionalString(value, "lease_expires_at");
}

function isPhotoFolderReconciliationItem(value: unknown): value is PhotoFolderReconciliationItem {
  if (!isRecord(value)) return false;
  return hasStrings(value, "run_id", "relative_path", "outcome_state") &&
    isOneOf(value.disposition, ["importable", "excluded", "unsupported"] as const) &&
    hasBooleans(value, "observed", "relinked") && hasNumbers(value, "size_bytes") &&
    optionalString(value, "related_path") && optionalString(value, "source_modified_at") && optionalString(value, "sha256") &&
    optionalString(value, "outcome_code") && optionalString(value, "asset_id");
}

export function isPhotoFolderReconciliationRunResponse(value: unknown): value is PhotoFolderReconciliationRun {
  return isPhotoFolderReconciliationRun(value);
}

export function isPhotoFolderReconciliationsResponse(value: unknown): value is { reconciliations: PhotoFolderReconciliationRun[]; next_cursor: string } {
  return isRecord(value) && isArrayOf(value.reconciliations, isPhotoFolderReconciliationRun) && hasStrings(value, "next_cursor");
}

export function isPhotoFolderReconciliationItemsResponse(value: unknown): value is { items: PhotoFolderReconciliationItem[]; next_cursor: string } {
  return isRecord(value) && isArrayOf(value.items, isPhotoFolderReconciliationItem) && hasStrings(value, "next_cursor");
}

function isPhotoAssetLocation(value: unknown): value is PhotoAssetLocation {
  return isRecord(value) && hasStrings(value, "source_folder_id", "source_folder_label", "relative_path", "imported_at") &&
    hasBooleans(value, "source_folder_removed") && optionalString(value, "source_modified_at");
}

export function isPhotoAssetLocationsResponse(value: unknown): value is { locations: PhotoAssetLocation[]; next_cursor: string } {
  return isRecord(value) && isArrayOf(value.locations, isPhotoAssetLocation) && hasStrings(value, "next_cursor");
}

function isPhotoImportedAssetStateEvidence(value: unknown): value is PhotoImportedAssetStateEvidence {
  return isRecord(value) && value.evidence_status === "unverified_source" &&
    hasStrings(value, "source_media_kind", "source_media_type", "source_format", "source_imported_at", "source_package_fingerprint", "imported_at") &&
    hasNumbers(value, "source_width", "source_height", "source_orientation", "source_record_sequence") &&
    isRecord(value.source_metadata) && optionalString(value, "source_capture_time_utc") &&
    isOneOf(value.source_lifecycle_state, ["active", "trash"] as const);
}

export function isImportedAssetStateEvidenceResponse(value: unknown): value is { evidence: PhotoImportedAssetStateEvidence[]; truncated: boolean } {
  return isRecord(value) && isArrayOf(value.evidence, isPhotoImportedAssetStateEvidence) && hasBooleans(value, "truncated");
}

function isPhotoImportRun(value: unknown): value is PhotoImportRun {
  if (!isRecord(value)) return false;
  return hasStrings(value, "id", "library_id", "source_folder_id", "source_folder_label", "created_at", "updated_at") &&
    isPhotoFolderSettings(value.settings) && isOneOf(value.status, ["preparing", "running", "interrupted", "completed", "failed", "cancelled"] as const) &&
    hasNumbers(value, "total_count", "imported_count", "skipped_count", "unsupported_count", "duplicate_count", "failed_count", "retryable_count", "pending_count") &&
    optionalString(value, "lease_token") && optionalString(value, "lease_expires_at");
}

function isPhotoImportRunLease(value: unknown): value is PhotoImportRunLease {
  return isRecord(value) && hasStrings(value, "run_id", "lease_token", "lease_expires_at");
}

function isPhotoImportRunWithLease(value: unknown): value is PhotoImportRunWithLease {
  return isPhotoImportRun(value) && isPhotoImportRunLease(value);
}

function isPhotoImportRunItem(value: unknown): value is PhotoImportRunItem {
  if (!isRecord(value)) return false;
  return hasStrings(value, "relative_path", "updated_at") && hasNumbers(value, "size_bytes") &&
    isOneOf(value.state, ["pending", "imported", "skipped", "failed"] as const) &&
    (value.outcome_code === undefined || isOneOf(value.outcome_code, ["unsupported_media", "unsupported_format", "excluded_by_settings", "too_large", "invalid_image", "upload_failed", "duplicate_linked"] as const)) &&
    isOneOf(value.category_state, ["not_requested", "pending", "running", "completed", "failed"] as const) &&
    optionalString(value, "error") && optionalString(value, "asset_id") && optionalString(value, "blob_ref") && optionalString(value, "category_error");
}

function isPhotoImportRepairItem(value: unknown): value is PhotoImportRepairItem {
  if (!isRecord(value)) return false;
  return hasStrings(value, "run_id", "source_folder_id", "source_folder_label", "relative_path", "updated_at") &&
    isOneOf(value.kind, ["import", "category"] as const) &&
    isOneOf(value.run_status, ["preparing", "running", "interrupted", "completed", "failed", "cancelled"] as const) &&
    hasBooleans(value, "source_folder_removed", "can_retry") && hasNumbers(value, "size_bytes") &&
    (value.outcome_code === undefined || isOneOf(value.outcome_code, ["unsupported_media", "unsupported_format", "excluded_by_settings", "too_large", "invalid_image", "upload_failed", "duplicate_linked"] as const)) &&
    (value.category_state === undefined || isOneOf(value.category_state, ["not_requested", "pending", "running", "completed", "failed"] as const)) &&
    optionalString(value, "error") && optionalString(value, "asset_id") && optionalString(value, "blob_ref");
}

export function isPhotoImportRunsResponse(value: unknown): value is { runs: PhotoImportRun[] } {
  return isRecord(value) && isArrayOf(value.runs, isPhotoImportRun);
}

export function isPhotoImportRunResponse(value: unknown): value is PhotoImportRun {
  return isPhotoImportRun(value);
}

export function isPhotoImportRunItemsResponse(value: unknown): value is { items: PhotoImportRunItem[]; next_cursor: string } {
  return isRecord(value) && isArrayOf(value.items, isPhotoImportRunItem) && hasStrings(value, "next_cursor");
}

export function isPhotoImportRepairQueueResponse(value: unknown): value is { items: PhotoImportRepairItem[]; next_cursor: string } {
  return isRecord(value) && isArrayOf(value.items, isPhotoImportRepairItem) && hasStrings(value, "next_cursor");
}

export function isPhotoImportRunLeaseResponse(value: unknown): value is PhotoImportRunLease {
  return isPhotoImportRunLease(value);
}

export function isPhotoImportRunWithLeaseResponse(value: unknown): value is PhotoImportRunWithLease {
  return isPhotoImportRunWithLease(value);
}

export function isImportRunHeartbeatResponse(value: unknown): value is { lease_expires_at: string } {
  return isRecord(value) && hasStrings(value, "lease_expires_at");
}

export function isPendingPathsResponse(value: unknown): value is { pending_paths: string[] } {
  return isRecord(value) && isStringArray(value.pending_paths);
}

function isPhotoFacePolicy(value: unknown): value is PhotoFacePolicy {
  return isRecord(value) && hasBooleans(value, "face_detection_enabled") && hasNumbers(value, "revision") && optionalString(value, "updated_at");
}

export function isPhotoFacePolicyResponse(value: unknown): value is PhotoFacePolicy {
  return isPhotoFacePolicy(value);
}

function isPhotoPetPolicy(value: unknown): value is PhotoPetPolicy {
  return isRecord(value) && hasBooleans(value, "pet_detection_enabled") && hasNumbers(value, "revision", "pending_job_count") &&
    optionalNumber(value, "cancellation_failure_count") && optionalString(value, "updated_at");
}

export function isPhotoPetPolicyResponse(value: unknown): value is PhotoPetPolicy {
  return isPhotoPetPolicy(value);
}

function isPhotoFaceDetection(value: unknown): value is PhotoFaceDetection {
  return isRecord(value) && hasStrings(value, "id", "library_id", "asset_id", "detector_id", "detector_revision", "created_at") &&
    hasNumbers(value, "index", "x", "y", "width", "height", "confidence") && optionalString(value, "subject_id") && optionalString(value, "subject_label");
}

function isPhotoImportedRegionEvidence(value: unknown): value is PhotoImportedRegionEvidence {
  if (!isRecord(value)) return false;
  const sourceConfidenceValid = value.source_confidence === null || (typeof value.source_confidence === "number" && Number.isFinite(value.source_confidence));
  return isOneOf(value.region_kind, ["face", "pet"] as const) && value.evidence_status === "unverified_source" &&
    hasNumbers(value, "source_index", "x", "y", "width", "height", "source_record_sequence") && sourceConfidenceValid &&
    hasStrings(value, "source_created_at", "source_package_fingerprint") &&
    (value.source_subject_kind === undefined || isOneOf(value.source_subject_kind, ["person", "pet"] as const)) &&
    ["source_detector_id", "source_detector_revision", "source_label", "source_model_id", "source_model_version", "source_subject_label", "source_subject_normalized_label"].every((key) => optionalString(value, key));
}

function isPhotoPetDetection(value: unknown): value is PhotoPetDetection {
  return isRecord(value) && hasStrings(value, "id", "library_id", "asset_id", "label", "model_id", "model_version", "source_job_id", "created_at") &&
    hasNumbers(value, "index", "x", "y", "width", "height") && optionalNumber(value, "confidence") && optionalString(value, "subject_id") && optionalString(value, "subject_label");
}

export function isPhotoFaceDetectionsResponse(value: unknown): value is { faces: PhotoFaceDetection[]; imported_evidence: PhotoImportedRegionEvidence[]; imported_evidence_truncated: boolean } {
  return isRecord(value) && isArrayOf(value.faces, isPhotoFaceDetection) && isArrayOf(value.imported_evidence, isPhotoImportedRegionEvidence) &&
    hasBooleans(value, "imported_evidence_truncated");
}

export function isDetectedFacesResponse(value: unknown): value is { faces: PhotoFaceDetection[] } {
  return isRecord(value) && isArrayOf(value.faces, isPhotoFaceDetection);
}

export function isPhotoPetDetectionsResponse(value: unknown): value is { detections: PhotoPetDetection[]; imported_evidence: PhotoImportedRegionEvidence[]; imported_evidence_truncated: boolean } {
  return isRecord(value) && isArrayOf(value.detections, isPhotoPetDetection) && isArrayOf(value.imported_evidence, isPhotoImportedRegionEvidence) &&
    hasBooleans(value, "imported_evidence_truncated");
}

export function isPhotoPetJobResponse(value: unknown): value is { job_id: string; model_id: string; revision: number } {
  return isRecord(value) && hasStrings(value, "job_id", "model_id") && hasNumbers(value, "revision");
}

export function isSavedPetDetectionsResponse(value: unknown): value is { detections: PhotoPetDetection[] } {
  return isRecord(value) && isArrayOf(value.detections, isPhotoPetDetection);
}

const PHOTO_CATEGORIES = ["documents", "people", "animals", "nature", "food", "architecture", "travel", "vehicles", "objects", "screenshots"] as const;

export function isPhotoCategory(value: unknown): value is PhotoCategory {
  return isOneOf(value, PHOTO_CATEGORIES);
}

function isPhotoCategorySuggestion(value: unknown): value is PhotoCategorySuggestion {
  if (!isRecord(value)) return false;
  return hasStrings(value, "id", "library_id", "asset_id", "model_id", "created_at") && isPhotoCategory(value.category) &&
    isStringArray(value.evidence_labels) && optionalNumber(value, "confidence") && optionalString(value, "model_version") &&
    isOneOf(value.artifact_identity_status, ["verified", "unavailable"] as const) &&
    ["artifact_id", "artifact_revision", "artifact_digest_kind", "artifact_digest", "source_job_id"].every((key) => optionalString(value, key)) &&
    isOneOf(value.review_state, ["suggested", "accepted", "rejected"] as const);
}

function isPhotoImportedCategoryEvidence(value: unknown): value is PhotoImportedCategoryEvidence {
  if (!isRecord(value)) return false;
  return value.evidence_status === "unverified_source" && isPhotoCategory(value.category) && isStringArray(value.evidence_labels) &&
    hasNumbers(value, "source_confidence", "source_record_sequence") && hasStrings(value, "source_model_id", "source_package_fingerprint", "imported_at") &&
    (value.source_artifact_identity_claim === undefined || isOneOf(value.source_artifact_identity_claim, ["verified", "unavailable", ""] as const)) &&
    isOneOf(value.source_review_state, ["suggested", "accepted", "rejected"] as const) &&
    ["source_model_version", "source_artifact_id", "source_artifact_revision", "source_artifact_digest_kind", "source_artifact_digest", "source_created_at"].every((key) => optionalString(value, key));
}

export function isPhotoCategorySuggestionsResponse(value: unknown): value is { suggestions: PhotoCategorySuggestion[]; imported_evidence: PhotoImportedCategoryEvidence[]; imported_evidence_truncated: boolean } {
  return isRecord(value) && isArrayOf(value.suggestions, isPhotoCategorySuggestion) && isArrayOf(value.imported_evidence, isPhotoImportedCategoryEvidence) &&
    hasBooleans(value, "imported_evidence_truncated");
}

export function isPhotoCategoryJobResponse(value: unknown): value is { job_id: string; model_id: string; tier: string; estimated_seconds: number } {
  return isRecord(value) && hasStrings(value, "job_id", "model_id", "tier") && hasNumbers(value, "estimated_seconds");
}

export function isSavedPhotoCategorySuggestionsResponse(value: unknown): value is { suggestions: PhotoCategorySuggestion[] } {
  return isRecord(value) && isArrayOf(value.suggestions, isPhotoCategorySuggestion);
}

export function isReviewedPhotoCategorySuggestionResponse(value: unknown): value is { suggestion: PhotoCategorySuggestion } {
  return isRecord(value) && isPhotoCategorySuggestion(value.suggestion);
}

export function isPhotoAsset(value: unknown): value is PhotoAsset {
  return isRecord(value) && hasStrings(value, "id", "library_id", "sha256", "blob_ref", "media_type", "format", "relative_path", "imported_at") &&
    hasNumbers(value, "width", "height", "orientation", "size_bytes", "location_count") && optionalString(value, "metadata_json");
}

function isPhotoAssetReviewFilters(value: unknown): value is PhotoAssetReviewFilters {
  return isRecord(value) && optionalBoolean(value, "favorite") &&
    (value.review_state === undefined || isOneOf(value.review_state, ["unreviewed", "keep", "reject"] as const)) && optionalNumber(value, "min_rating");
}

function isPhotoAssetStructuralFilters(value: unknown): value is PhotoAssetStructuralFilters {
  return isRecord(value) &&
    ["min_width", "max_width", "min_height", "max_height"].every((key) => optionalNumber(value, key)) &&
    optionalString(value, "format") && optionalString(value, "media_type") &&
    (value.orientation_state === undefined || isOneOf(value.orientation_state, ["known", "unknown"] as const));
}

function isPhotoSavedSearch(value: unknown): value is PhotoSavedSearch {
  if (!isRecord(value)) return false;
  return hasStrings(value, "id", "library_id", "label", "query", "created_at", "updated_at") &&
    isOneOf(value.sort, ["newest", "oldest", "largest", "smallest", "path_asc", "path_desc", "capture_asc", "capture_desc"] as const) &&
    optionalString(value, "subject_id") && isPhotoAssetReviewFilters(value.review_filters) && isPhotoAssetStructuralFilters(value.structural_filters);
}

export function isPhotoSavedSearchesResponse(value: unknown): value is { saved_searches: PhotoSavedSearch[] } {
  return isRecord(value) && isArrayOf(value.saved_searches, isPhotoSavedSearch);
}

export function isPhotoSavedSearchResponse(value: unknown): value is PhotoSavedSearch {
  return isPhotoSavedSearch(value);
}

function isPhotoAlbum(value: unknown): value is PhotoAlbum {
  return isRecord(value) && hasStrings(value, "id", "library_id", "label", "created_at", "updated_at") && hasNumbers(value, "asset_count");
}

export function isPhotoAlbumsResponse(value: unknown): value is { albums: PhotoAlbum[] } {
  return isRecord(value) && isArrayOf(value.albums, isPhotoAlbum);
}

export function isPhotoAlbumResponse(value: unknown): value is PhotoAlbum {
  return isPhotoAlbum(value);
}

export function isPhotoAssetListResponse(value: unknown): value is { assets: PhotoAsset[]; next_cursor: string } {
  return isRecord(value) && isArrayOf(value.assets, isPhotoAsset) && hasStrings(value, "next_cursor");
}

export function isPhotoAlbumAssetsResponse(value: unknown): value is { assets: PhotoAsset[]; next_cursor: string } {
  return isPhotoAssetListResponse(value);
}

function isPhotoTag(value: unknown): value is PhotoTag {
  return isRecord(value) && hasStrings(value, "id", "library_id", "label", "created_at") &&
    isOneOf(value.assignment_source, ["user", "model"] as const) && isOneOf(value.review_state, ["suggested", "accepted", "rejected"] as const) &&
    hasNumbers(value, "confidence") && optionalString(value, "removed_at");
}

function isPhotoImportedTagEvidence(value: unknown): value is PhotoImportedTagEvidence {
  if (!isRecord(value)) return false;
  return hasStrings(value, "label", "normalized_label", "source_model_id", "source_created_at", "source_package_fingerprint", "imported_at") &&
    isOneOf(value.source_assignment_source, ["user", "model"] as const) && hasNumbers(value, "source_confidence", "source_record_sequence") &&
    isOneOf(value.source_review_state, ["suggested", "accepted", "rejected"] as const) &&
    value.evidence_status === "unverified_source" && optionalString(value, "source_removed_at");
}

function isPhotoUserTagSummary(value: unknown): value is PhotoUserTagSummary {
  return isRecord(value) && hasStrings(value, "id", "library_id", "label", "created_at") &&
    hasNumbers(value, "active_user_assignments", "removed_user_assignments", "suggested_model_assignments", "accepted_model_assignments", "rejected_model_assignments");
}

export function isPhotoAssetTagsResponse(value: unknown): value is { tags: PhotoTag[]; imported_evidence: PhotoImportedTagEvidence[]; imported_evidence_truncated: boolean } {
  return isRecord(value) && isArrayOf(value.tags, isPhotoTag) && isArrayOf(value.imported_evidence, isPhotoImportedTagEvidence) &&
    hasBooleans(value, "imported_evidence_truncated");
}

export function isPhotoCollectionTagsResponse(value: unknown): value is { tags: PhotoUserTagSummary[]; next_cursor: string } {
  return isRecord(value) && isArrayOf(value.tags, isPhotoUserTagSummary) && hasStrings(value, "next_cursor");
}

export function isPhotoTagResponse(value: unknown): value is PhotoTag {
  return isPhotoTag(value);
}

export function isRestoredTagResponse(value: unknown): value is { restored: boolean } {
  return isRecord(value) && hasBooleans(value, "restored");
}

export function isCountResponse<const Key extends string>(value: unknown, key: Key): value is Record<Key, number> {
  return isRecord(value) && hasNumbers(value, key);
}

function isPhotoAssetReview(value: unknown): value is PhotoAssetReview {
  return isRecord(value) && hasStrings(value, "library_id", "asset_id", "note") && hasNumbers(value, "rating") &&
    hasBooleans(value, "favorite") && isOneOf(value.review_state, ["unreviewed", "keep", "reject"] as const) && optionalString(value, "updated_at");
}

export function isPhotoAssetReviewResponse(value: unknown): value is { review: PhotoAssetReview } {
  return isRecord(value) && isPhotoAssetReview(value.review);
}

export function isAssetLifecycleResponse<const State extends "active" | "trashed">(
  value: unknown,
  state: State,
): value is { asset_id: string; lifecycle_state: State } {
  return isRecord(value) && hasStrings(value, "asset_id") && value.lifecycle_state === state;
}

export function isBatchAssetLifecycleResponse<const State extends "active" | "trashed">(
  value: unknown,
  state: State,
): value is { updated_count: number; lifecycle_state: State } {
  return isRecord(value) && hasNumbers(value, "updated_count") && value.lifecycle_state === state;
}

function isPhotoCategoryOverride(value: unknown): value is PhotoCategoryOverride {
  return isRecord(value) && hasStrings(value, "library_id", "asset_id") && hasBooleans(value, "override_set") &&
    isArrayOf(value.categories, isPhotoCategory) && optionalString(value, "updated_at");
}

export function isPhotoCategoryOverrideResponse(value: unknown): value is { override: PhotoCategoryOverride } {
  return isRecord(value) && isPhotoCategoryOverride(value.override);
}

function isPhotoSubject(value: unknown): value is PhotoSubject {
  return isRecord(value) && hasStrings(value, "id", "library_id", "label", "created_at") && isOneOf(value.kind, ["person", "pet"] as const);
}

export function isPhotoSubjectsResponse(value: unknown): value is { subjects: PhotoSubject[] } {
  return isRecord(value) && isArrayOf(value.subjects, isPhotoSubject);
}

export function isPhotoSubjectResponse(value: unknown): value is PhotoSubject {
  return isPhotoSubject(value);
}

export function isMergedPhotoSubjectResponse(value: unknown): value is { subject: PhotoSubject } {
  return isRecord(value) && isPhotoSubject(value.subject);
}

export function isSplitPhotoSubjectResponse(value: unknown): value is { subject: PhotoSubject; moved_photo_count: number; moved_region_count: number } {
  return isRecord(value) && isPhotoSubject(value.subject) && hasNumbers(value, "moved_photo_count", "moved_region_count");
}

export function isUnknownJSON(value: unknown): value is unknown {
  if (value === null || typeof value === "string" || typeof value === "boolean") return true;
  if (typeof value === "number") return Number.isFinite(value);
  if (Array.isArray(value)) return value.every(isUnknownJSON);
  return isRecord(value) && Object.values(value).every(isUnknownJSON);
}
