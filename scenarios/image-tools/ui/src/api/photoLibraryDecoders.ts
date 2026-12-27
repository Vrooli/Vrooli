import { PHOTO_IMPORT_OUTCOMES } from "./photoLibraryTypes";
import type {
  PhotoAuditEvent,
  PhotoAsset,
  PhotoAssetReview,
  PhotoAssetReviewFilters,
  PhotoAssetStructuralFilters,
  PhotoAlbum,
  PhotoCategory,
  PhotoCategoryOverride,
  PhotoFaceDetection,
  PhotoFacePolicy,
  PhotoFolderSettings,
  PhotoImportedRegionEvidence,
  PhotoImportRepairItem,
  PhotoImportRun,
  PhotoPetDetection,
  PhotoPetPolicy,
  PhotoSavedSearch,
  PhotoSubject,
  PhotoTag,
  PhotoImportedTagEvidence,
  PhotoLibrary,
  PhotoLibraryConfigurationImportResult,
  PhotoSourceFolder,
  PhotoSourceFolderLocation,
} from "./photoLibraryTypes";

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
  return (
    hasStrings(value, "id", "name", "timezone", "created_at", "updated_at") &&
    isOneOf(value.default_metadata_policy, ["none", "basic", "descriptive"] as const)
  );
}

export function isLibraryListResponse(value: unknown): value is { libraries: PhotoLibrary[] } {
  return isRecord(value) && isArrayOf(value.libraries, isPhotoLibrary);
}

function isPhotoAuditEvent(value: unknown): value is PhotoAuditEvent {
  if (!isRecord(value)) return false;
  return (
    hasStrings(value, "id", "library_id", "event_type", "occurred_at") &&
    optionalNumber(value, "quantity") &&
    optionalString(value, "outcome")
  );
}

export function isAuditEventsResponse(value: unknown): value is { events: PhotoAuditEvent[]; next_cursor: string } {
  return isRecord(value) && isArrayOf(value.events, isPhotoAuditEvent) && hasStrings(value, "next_cursor");
}

export function isPhotoLibraryConfigurationImportResult(
  value: unknown,
): value is PhotoLibraryConfigurationImportResult {
  if (!isRecord(value)) return false;
  return (
    value.status === "merged" &&
    hasNumbers(value, "folders", "tags", "albums", "subjects", "saved_views", "pet_job_cancellation_failures") &&
    hasBooleans(value, "detection_policies_applied")
  );
}

function isStringArray(value: unknown): value is string[] {
  return isArrayOf(value, isString);
}

function isPhotoFolderSettings(value: unknown): value is PhotoFolderSettings {
  if (!isRecord(value)) return false;
  return (
    hasBooleans(value, "recursive", "preserve_hierarchy", "suggest_categories_on_import") &&
    hasNumbers(value, "max_depth") &&
    ["include_patterns", "exclude_patterns", "accepted_formats", "default_tags"].every(
      (key) => value[key] === undefined || isStringArray(value[key]),
    ) &&
    (value.duplicate_handling === undefined ||
      isOneOf(value.duplicate_handling, ["merge", "link_only"] as const)) &&
    (value.metadata_policy === undefined ||
      isOneOf(value.metadata_policy, ["none", "basic", "descriptive", ""] as const))
  );
}

function isPhotoSourceFolder(value: unknown): value is PhotoSourceFolder {
  return (
    isRecord(value) &&
    hasStrings(value, "id", "library_id", "label", "created_at", "updated_at") &&
    isPhotoFolderSettings(value.settings) &&
    optionalString(value, "removed_at")
  );
}

export function isPhotoSourceFoldersResponse(value: unknown): value is { folders: PhotoSourceFolder[] } {
  return isRecord(value) && isArrayOf(value.folders, isPhotoSourceFolder);
}

export function isPhotoSourceFolderResponse(value: unknown): value is PhotoSourceFolder {
  return isPhotoSourceFolder(value);
}

function isPhotoSourceFolderLocation(value: unknown): value is PhotoSourceFolderLocation {
  return (
    isRecord(value) &&
    hasStrings(value, "relative_path") &&
    hasNumbers(value, "size_bytes") &&
    optionalString(value, "source_modified_at") &&
    optionalString(value, "sha256")
  );
}

export function isPhotoSourceFolderLocationsResponse(
  value: unknown,
): value is { locations: PhotoSourceFolderLocation[]; next_cursor: string } {
  return (
    isRecord(value) && isArrayOf(value.locations, isPhotoSourceFolderLocation) && hasStrings(value, "next_cursor")
  );
}

function isPhotoImportRun(value: unknown): value is PhotoImportRun {
  if (!isRecord(value)) return false;
  return (
    hasStrings(value, "id", "library_id", "source_folder_id", "source_folder_label", "created_at", "updated_at") &&
    isPhotoFolderSettings(value.settings) &&
    isOneOf(value.status, ["preparing", "running", "interrupted", "completed", "failed", "cancelled"] as const) &&
    hasNumbers(
      value,
      "total_count",
      "imported_count",
      "skipped_count",
      "unsupported_count",
      "duplicate_count",
      "failed_count",
      "retryable_count",
      "pending_count",
    ) &&
    optionalString(value, "lease_token") &&
    optionalString(value, "lease_expires_at")
  );
}

function isPhotoImportRepairItem(value: unknown): value is PhotoImportRepairItem {
  if (!isRecord(value)) return false;
  return (
    hasStrings(value, "run_id", "source_folder_id", "source_folder_label", "relative_path", "updated_at") &&
    isOneOf(value.kind, ["import", "category"] as const) &&
    isOneOf(value.run_status, [
      "preparing",
      "running",
      "interrupted",
      "completed",
      "failed",
      "cancelled",
    ] as const) &&
    hasBooleans(value, "source_folder_removed", "can_retry") &&
    hasNumbers(value, "size_bytes") &&
    (value.outcome_code === undefined || isOneOf(value.outcome_code, PHOTO_IMPORT_OUTCOMES)) &&
    (value.category_state === undefined ||
      isOneOf(value.category_state, ["not_requested", "pending", "running", "completed", "failed"] as const)) &&
    optionalString(value, "error") &&
    optionalString(value, "asset_id") &&
    optionalString(value, "blob_ref")
  );
}

export function isPhotoImportRunsResponse(value: unknown): value is { runs: PhotoImportRun[] } {
  return isRecord(value) && isArrayOf(value.runs, isPhotoImportRun);
}

export function isPhotoImportRepairQueueResponse(
  value: unknown,
): value is { items: PhotoImportRepairItem[]; next_cursor: string } {
  return isRecord(value) && isArrayOf(value.items, isPhotoImportRepairItem) && hasStrings(value, "next_cursor");
}

function isPhotoFacePolicy(value: unknown): value is PhotoFacePolicy {
  return (
    isRecord(value) &&
    hasBooleans(value, "face_detection_enabled") &&
    hasNumbers(value, "revision") &&
    optionalString(value, "updated_at")
  );
}

export function isPhotoFacePolicyResponse(value: unknown): value is PhotoFacePolicy {
  return isPhotoFacePolicy(value);
}

function isPhotoPetPolicy(value: unknown): value is PhotoPetPolicy {
  return (
    isRecord(value) &&
    hasBooleans(value, "pet_detection_enabled") &&
    hasNumbers(value, "revision", "pending_job_count") &&
    optionalNumber(value, "cancellation_failure_count") &&
    optionalString(value, "updated_at")
  );
}

export function isPhotoPetPolicyResponse(value: unknown): value is PhotoPetPolicy {
  return isPhotoPetPolicy(value);
}

function isPhotoFaceDetection(value: unknown): value is PhotoFaceDetection {
  return (
    isRecord(value) &&
    hasStrings(value, "id", "library_id", "asset_id", "detector_id", "detector_revision", "created_at") &&
    hasNumbers(value, "index", "x", "y", "width", "height", "confidence") &&
    optionalString(value, "subject_id") &&
    optionalString(value, "subject_label")
  );
}

function isPhotoImportedRegionEvidence(value: unknown): value is PhotoImportedRegionEvidence {
  if (!isRecord(value)) return false;
  const sourceConfidenceValid =
    value.source_confidence === null ||
    (typeof value.source_confidence === "number" && Number.isFinite(value.source_confidence));
  return (
    isOneOf(value.region_kind, ["face", "pet"] as const) &&
    value.evidence_status === "unverified_source" &&
    hasNumbers(value, "source_index", "x", "y", "width", "height", "source_record_sequence") &&
    sourceConfidenceValid &&
    hasStrings(value, "source_created_at", "source_package_fingerprint") &&
    (value.source_subject_kind === undefined || isOneOf(value.source_subject_kind, ["person", "pet"] as const)) &&
    [
      "source_detector_id",
      "source_detector_revision",
      "source_label",
      "source_model_id",
      "source_model_version",
      "source_subject_label",
      "source_subject_normalized_label",
    ].every((key) => optionalString(value, key))
  );
}

function isPhotoPetDetection(value: unknown): value is PhotoPetDetection {
  return (
    isRecord(value) &&
    hasStrings(
      value,
      "id",
      "library_id",
      "asset_id",
      "label",
      "model_id",
      "model_version",
      "source_job_id",
      "created_at",
    ) &&
    hasNumbers(value, "index", "x", "y", "width", "height") &&
    optionalNumber(value, "confidence") &&
    optionalString(value, "subject_id") &&
    optionalString(value, "subject_label")
  );
}

export function isPhotoFaceDetectionsResponse(value: unknown): value is {
  faces: PhotoFaceDetection[];
  imported_evidence: PhotoImportedRegionEvidence[];
  imported_evidence_truncated: boolean;
} {
  return (
    isRecord(value) &&
    isArrayOf(value.faces, isPhotoFaceDetection) &&
    isArrayOf(value.imported_evidence, isPhotoImportedRegionEvidence) &&
    hasBooleans(value, "imported_evidence_truncated")
  );
}

export function isPhotoPetDetectionsResponse(value: unknown): value is {
  detections: PhotoPetDetection[];
  imported_evidence: PhotoImportedRegionEvidence[];
  imported_evidence_truncated: boolean;
} {
  return (
    isRecord(value) &&
    isArrayOf(value.detections, isPhotoPetDetection) &&
    isArrayOf(value.imported_evidence, isPhotoImportedRegionEvidence) &&
    hasBooleans(value, "imported_evidence_truncated")
  );
}

export const PHOTO_CATEGORIES = [
  "documents",
  "people",
  "animals",
  "nature",
  "food",
  "architecture",
  "travel",
  "vehicles",
  "objects",
  "screenshots",
] as const;

export function isPhotoCategory(value: unknown): value is PhotoCategory {
  return isOneOf(value, PHOTO_CATEGORIES);
}

export function isPhotoAsset(value: unknown): value is PhotoAsset {
  return (
    isRecord(value) &&
    hasStrings(
      value,
      "id",
      "library_id",
      "sha256",
      "blob_ref",
      "media_type",
      "format",
      "relative_path",
      "imported_at",
    ) &&
    hasNumbers(value, "width", "height", "orientation", "size_bytes", "location_count") &&
    typeof value.imported_at === "string" &&
    Number.isFinite(Date.parse(value.imported_at)) &&
    ["metadata_json", "words", "media_kind", "origin", "lifecycle_state", "trashed_at"].every((k) =>
      optionalString(value, k),
    ) &&
    ["favorite", "private", "cover"].every((k) => optionalBoolean(value, k)) &&
    (value.capture_time_utc === undefined ||
      (typeof value.capture_time_utc === "string" && Number.isFinite(Date.parse(value.capture_time_utc)))) &&
    (value.things === undefined || isStringArray(value.things)) &&
    optionalNumber(value, "duration_ms") &&
    (value.result_ref === undefined ||
      (typeof value.result_ref === "string" &&
        /^out\/[a-z0-9_./-]+$/i.test(value.result_ref) &&
        !value.result_ref.includes(".."))) &&
    (value.preview === undefined ||
      (!value.cover &&
        !value.private &&
        !value.result_ref &&
        typeof value.preview === "string" &&
        value.preview.length <= 1392 &&
        /^data:image\/jpeg;base64,\/9j\/[A-Za-z0-9+/]*={0,2}$/.test(value.preview)))
  );
}

function isPhotoAssetReviewFilters(value: unknown): value is PhotoAssetReviewFilters {
  return (
    isRecord(value) &&
    optionalBoolean(value, "favorite") &&
    (value.review_state === undefined || isOneOf(value.review_state, ["unreviewed", "keep", "reject"] as const)) &&
    optionalNumber(value, "min_rating")
  );
}

function isPhotoAssetStructuralFilters(value: unknown): value is PhotoAssetStructuralFilters {
  return (
    isRecord(value) &&
    ["min_width", "max_width", "min_height", "max_height", "year", "month"].every((key) =>
      optionalNumber(value, key),
    ) &&
    optionalString(value, "album_id") &&
    optionalString(value, "subject_id") &&
    (value.media_kind === undefined || isOneOf(value.media_kind, ["image", "video"] as const)) &&
    optionalString(value, "format") &&
    optionalString(value, "media_type") &&
    (value.orientation_state === undefined || isOneOf(value.orientation_state, ["known", "unknown"] as const))
  );
}

function isPhotoSavedSearch(value: unknown): value is PhotoSavedSearch {
  if (!isRecord(value)) return false;
  return (
    hasStrings(value, "id", "library_id", "label", "query", "created_at", "updated_at") &&
    isOneOf(value.sort, [
      "newest",
      "oldest",
      "largest",
      "smallest",
      "path_asc",
      "path_desc",
      "capture_asc",
      "capture_desc",
    ] as const) &&
    optionalString(value, "subject_id") &&
    isPhotoAssetReviewFilters(value.review_filters) &&
    isPhotoAssetStructuralFilters(value.structural_filters)
  );
}

export function isPhotoSavedSearchesResponse(value: unknown): value is { saved_searches: PhotoSavedSearch[] } {
  return isRecord(value) && isArrayOf(value.saved_searches, isPhotoSavedSearch);
}

export function isPhotoSavedSearchResponse(value: unknown): value is PhotoSavedSearch {
  return isPhotoSavedSearch(value);
}

function isPhotoAlbum(value: unknown): value is PhotoAlbum {
  return (
    isRecord(value) &&
    hasStrings(value, "id", "library_id", "label", "created_at", "updated_at") &&
    hasNumbers(value, "asset_count")
  );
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

function isPhotoTag(value: unknown): value is PhotoTag {
  return (
    isRecord(value) &&
    hasStrings(value, "id", "library_id", "label", "created_at") &&
    isOneOf(value.assignment_source, ["user", "model"] as const) &&
    isOneOf(value.review_state, ["suggested", "accepted", "rejected"] as const) &&
    hasNumbers(value, "confidence") &&
    optionalString(value, "removed_at")
  );
}

function isPhotoImportedTagEvidence(value: unknown): value is PhotoImportedTagEvidence {
  if (!isRecord(value)) return false;
  return (
    hasStrings(
      value,
      "label",
      "normalized_label",
      "source_model_id",
      "source_created_at",
      "source_package_fingerprint",
      "imported_at",
    ) &&
    isOneOf(value.source_assignment_source, ["user", "model"] as const) &&
    hasNumbers(value, "source_confidence", "source_record_sequence") &&
    isOneOf(value.source_review_state, ["suggested", "accepted", "rejected"] as const) &&
    value.evidence_status === "unverified_source" &&
    optionalString(value, "source_removed_at")
  );
}

export function isPhotoAssetTagsResponse(value: unknown): value is {
  tags: PhotoTag[];
  imported_evidence: PhotoImportedTagEvidence[];
  imported_evidence_truncated: boolean;
} {
  return (
    isRecord(value) &&
    isArrayOf(value.tags, isPhotoTag) &&
    isArrayOf(value.imported_evidence, isPhotoImportedTagEvidence) &&
    hasBooleans(value, "imported_evidence_truncated")
  );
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
  return (
    isRecord(value) &&
    hasStrings(value, "library_id", "asset_id", "note") &&
    typeof value.rating === "number" &&
    Number.isInteger(value.rating) &&
    value.rating >= 0 &&
    value.rating <= 5 &&
    hasBooleans(value, "favorite") &&
    isOneOf(value.review_state, ["unreviewed", "keep", "reject"] as const) &&
    optionalString(value, "updated_at")
  );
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
  return (
    isRecord(value) &&
    hasStrings(value, "library_id", "asset_id") &&
    hasBooleans(value, "override_set") &&
    isArrayOf(value.categories, isPhotoCategory) &&
    optionalString(value, "updated_at")
  );
}

export function isPhotoCategoryOverrideResponse(value: unknown): value is { override: PhotoCategoryOverride } {
  return isRecord(value) && isPhotoCategoryOverride(value.override);
}

function validRegion(value: unknown) {
  if (value === undefined) return true;
  if (!isRecord(value)) return false;
  const { x, y, width, height } = value;
  return (
    typeof x === "number" &&
    typeof y === "number" &&
    typeof width === "number" &&
    typeof height === "number" &&
    width > 0 &&
    height > 0 &&
    x >= 0 &&
    y >= 0 &&
    x + width <= 1.000001 &&
    y + height <= 1.000001
  );
}

function isPhotoSubject(value: unknown): value is PhotoSubject {
  return (
    isRecord(value) &&
    hasStrings(value, "id", "library_id", "label", "created_at") &&
    isOneOf(value.kind, ["person", "pet"] as const) &&
    optionalString(value, "cover_asset_id") &&
    validRegion(value.cover_region)
  );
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
