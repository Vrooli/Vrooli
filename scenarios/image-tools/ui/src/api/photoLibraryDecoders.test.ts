import { afterEach, describe, expect, it, vi } from "vitest";
import { photoLibraryClient } from "./photoLibrary";
import type {
  PhotoAlbum,
  PhotoAsset,
  PhotoAssetReview,
  PhotoCategoryOverride,
  PhotoFaceDetection,
  PhotoFacePolicy,
  PhotoFolderSettings,
  PhotoImportRepairItem,
  PhotoImportRun,
  PhotoImportedRegionEvidence,
  PhotoImportedTagEvidence,
  PhotoLibrary,
  PhotoPetDetection,
  PhotoPetPolicy,
  PhotoSavedSearch,
  PhotoSourceFolder,
  PhotoSourceFolderLocation,
  PhotoSubject,
  PhotoTag,
} from "./photoLibrary";
import {
  type ResponseDecoder,
  isAssetLifecycleResponse,
  isAuditEventsResponse,
  isBatchAssetLifecycleResponse,
  isCountResponse,
  isLibraryListResponse,
  isMergedPhotoSubjectResponse,
  isPhotoAlbumResponse,
  isPhotoAlbumsResponse,
  isPhotoAssetListResponse,
  isPhotoAssetReviewResponse,
  isPhotoAssetTagsResponse,
  isPhotoCategoryOverrideResponse,
  isPhotoFaceDetectionsResponse,
  isPhotoFacePolicyResponse,
  isPhotoImportRepairQueueResponse,
  isPhotoImportRunsResponse,
  isPhotoLibrary,
  isPhotoLibraryConfigurationImportResult,
  isPhotoPetDetectionsResponse,
  isPhotoPetPolicyResponse,
  isPhotoSavedSearchResponse,
  isPhotoSavedSearchesResponse,
  isPhotoSourceFolderLocationsResponse,
  isPhotoSourceFolderResponse,
  isPhotoSourceFoldersResponse,
  isPhotoSubjectResponse,
  isPhotoSubjectsResponse,
  isPhotoTagResponse,
  isRestoredTagResponse,
} from "./photoLibraryDecoders";

const library = {
  id: "lib-1",
  name: "Photos",
  timezone: "UTC",
  default_metadata_policy: "basic",
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
} satisfies PhotoLibrary;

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

const photoAsset = {
  id: "asset-1",
  library_id: "lib-1",
  sha256: "a".repeat(64),
  blob_ref: "blob-1",
  media_type: "image/jpeg",
  format: "jpeg",
  width: 1200,
  height: 800,
  orientation: 1,
  size_bytes: 4096,
  relative_path: "2026/photo.jpg",
  location_count: 1,
  imported_at: "2026-01-01T00:00:00Z",
} satisfies PhotoAsset;
const savedSearch = {
  id: "search-1",
  library_id: "lib-1",
  label: "Favorites",
  query: "lake",
  sort: "newest",
  review_filters: { favorite: true, review_state: "keep", min_rating: 3 },
  structural_filters: { min_width: 100, orientation_state: "known" },
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
} satisfies PhotoSavedSearch;
const album = {
  id: "album-1",
  library_id: "lib-1",
  label: "Trip",
  asset_count: 1,
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
} satisfies PhotoAlbum;
const tag = {
  id: "tag-1",
  library_id: "lib-1",
  label: "lake",
  assignment_source: "user",
  review_state: "accepted",
  confidence: 1,
  created_at: "2026-01-01T00:00:00Z",
} satisfies PhotoTag;
const importedTag: PhotoImportedTagEvidence = {
  label: "lake",
  normalized_label: "lake",
  source_assignment_source: "model",
  source_confidence: 0.8,
  source_model_id: "tagger-v1",
  source_review_state: "suggested",
  source_created_at: "2025-12-30T00:00:00Z",
  evidence_status: "unverified_source",
  source_package_fingerprint: "sha256:abc",
  source_record_sequence: 2,
  imported_at: "2026-01-01T00:00:00Z",
};
const review: PhotoAssetReview = {
  library_id: "lib-1",
  asset_id: "asset-1",
  rating: 4,
  favorite: true,
  review_state: "keep",
  note: "",
};
const categoryOverride: PhotoCategoryOverride = {
  library_id: "lib-1",
  asset_id: "asset-1",
  override_set: true,
  categories: ["nature"],
};
const subject: PhotoSubject = {
  id: "subject-1",
  library_id: "lib-1",
  kind: "person",
  label: "Alex",
  created_at: "2026-01-01T00:00:00Z",
};

const validCases: Array<[string, ResponseDecoder<unknown>, unknown]> = [
  ["library list", isLibraryListResponse, { libraries: [library] }],
  [
    "audit page",
    isAuditEventsResponse,
    { events: [{ id: "e1", library_id: "lib-1", event_type: "import", occurred_at: "now" }], next_cursor: "" },
  ],
  ["library", isPhotoLibrary, library],
  [
    "configuration import",
    isPhotoLibraryConfigurationImportResult,
    {
      status: "merged",
      folders: 1,
      tags: 2,
      albums: 3,
      subjects: 4,
      saved_views: 5,
      detection_policies_applied: true,
      pet_job_cancellation_failures: 0,
    },
  ],
  ["source folders", isPhotoSourceFoldersResponse, { folders: [sourceFolder] }],
  ["source folder", isPhotoSourceFolderResponse, sourceFolder],
  [
    "source folder locations",
    isPhotoSourceFolderLocationsResponse,
    { locations: [sourceLocation], next_cursor: "" },
  ],
  ["import runs", isPhotoImportRunsResponse, { runs: [importRunRecord] }],
  [
    "oversized image",
    isPhotoImportRepairQueueResponse,
    { items: [{ ...repairItem, can_retry: false, outcome_code: "image_dimensions_limit" }], next_cursor: "" },
  ],
  ["repair queue", isPhotoImportRepairQueueResponse, { items: [repairItem], next_cursor: "" }],
  ["face policy", isPhotoFacePolicyResponse, facePolicy],
  ["pet policy", isPhotoPetPolicyResponse, petPolicy],
  [
    "face detections with imported evidence",
    isPhotoFaceDetectionsResponse,
    { faces: [faceDetection], imported_evidence: [importedRegion], imported_evidence_truncated: false },
  ],
  [
    "pet detections with imported evidence",
    isPhotoPetDetectionsResponse,
    { detections: [petDetection], imported_evidence: [importedRegion], imported_evidence_truncated: false },
  ],
  ["saved search", isPhotoSavedSearchResponse, savedSearch],
  ["saved searches", isPhotoSavedSearchesResponse, { saved_searches: [savedSearch] }],
  ["album", isPhotoAlbumResponse, album],
  ["albums", isPhotoAlbumsResponse, { albums: [album] }],
  ["assets", isPhotoAssetListResponse, { assets: [photoAsset], next_cursor: "" }],
  [
    "asset tags",
    isPhotoAssetTagsResponse,
    { tags: [tag], imported_evidence: [importedTag], imported_evidence_truncated: false },
  ],
  ["tag", isPhotoTagResponse, tag],
  ["restored tag", isRestoredTagResponse, { restored: true }],
  ["tag count", (value) => isCountResponse(value, "assigned_count"), { assigned_count: 1 }],
  ["asset review", isPhotoAssetReviewResponse, { review }],
  [
    "trashed asset",
    (value) => isAssetLifecycleResponse(value, "trashed"),
    { asset_id: "asset-1", lifecycle_state: "trashed" },
  ],
  [
    "restored asset",
    (value) => isAssetLifecycleResponse(value, "active"),
    { asset_id: "asset-1", lifecycle_state: "active" },
  ],
  [
    "batch trashed assets",
    (value) => isBatchAssetLifecycleResponse(value, "trashed"),
    { updated_count: 2, lifecycle_state: "trashed" },
  ],
  [
    "batch restored assets",
    (value) => isBatchAssetLifecycleResponse(value, "active"),
    { updated_count: 2, lifecycle_state: "active" },
  ],
  ["category override", isPhotoCategoryOverrideResponse, { override: categoryOverride }],
  ["subjects", isPhotoSubjectsResponse, { subjects: [subject] }],
  ["subject", isPhotoSubjectResponse, subject],
  ["merged subject", isMergedPhotoSubjectResponse, { subject }],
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
    expect(
      isPhotoSourceFoldersResponse({
        folders: [{ ...sourceFolder, settings: { ...folderSettings, include_patterns: "*.jpg" } }],
      }),
    ).toBe(false);
    expect(
      isPhotoSourceFolderResponse({ ...sourceFolder, settings: { ...folderSettings, metadata_policy: "unknown" } }),
    ).toBe(false);
    expect(
      isPhotoSourceFolderLocationsResponse({
        locations: [{ ...sourceLocation, size_bytes: "20" }],
        next_cursor: "",
      }),
    ).toBe(false);
    expect(isPhotoImportRunsResponse({ runs: [{ ...importRunRecord, settings: { recursive: true } }] })).toBe(
      false,
    );
    expect(
      isPhotoImportRepairQueueResponse({ items: [{ ...repairItem, outcome_code: "unknown" }], next_cursor: "" }),
    ).toBe(false);
    expect(
      isPhotoImportRepairQueueResponse({ items: [{ ...repairItem, run_status: "queued" }], next_cursor: "" }),
    ).toBe(false);
    expect(isPhotoFacePolicyResponse({ ...facePolicy, revision: "3" })).toBe(false);
    expect(isPhotoFacePolicyResponse({ face_detection_enabled: true })).toBe(false);
    expect(isPhotoPetPolicyResponse({ ...petPolicy, pet_detection_enabled: 1 })).toBe(false);
    expect(
      isPhotoFaceDetectionsResponse({
        faces: [{ ...faceDetection, width: "0.3" }],
        imported_evidence: [],
        imported_evidence_truncated: false,
      }),
    ).toBe(false);
    expect(
      isPhotoFaceDetectionsResponse({
        faces: [faceDetection],
        imported_evidence: [{ ...importedRegion, region_kind: "body" }],
        imported_evidence_truncated: false,
      }),
    ).toBe(false);
    expect(
      isPhotoFaceDetectionsResponse({ faces: [], imported_evidence: [], imported_evidence_truncated: "false" }),
    ).toBe(false);
    expect(
      isPhotoPetDetectionsResponse({
        detections: [null],
        imported_evidence: [],
        imported_evidence_truncated: false,
      }),
    ).toBe(false);
    expect(
      isPhotoPetDetectionsResponse({
        detections: [petDetection],
        imported_evidence: [{ ...importedRegion, source_confidence: "0.8" }],
        imported_evidence_truncated: false,
      }),
    ).toBe(false);
    expect(isPhotoAssetListResponse({ assets: [{ ...photoAsset, width: "1200" }], next_cursor: "" })).toBe(false);
    expect(
      isPhotoSavedSearchesResponse({
        saved_searches: [{ ...savedSearch, review_filters: { review_state: "pending" } }],
      }),
    ).toBe(false);
    expect(isPhotoSavedSearchResponse({ ...savedSearch, sort: "random" })).toBe(false);
    expect(isPhotoAlbumsResponse({ albums: [{ ...album, asset_count: "1" }] })).toBe(false);
    expect(
      isPhotoAssetTagsResponse({
        tags: [tag],
        imported_evidence: [{ ...importedTag, evidence_status: "verified" }],
        imported_evidence_truncated: false,
      }),
    ).toBe(false);
    expect(
      isPhotoAssetTagsResponse({
        tags: [{ ...tag, review_state: "pending" }],
        imported_evidence: [],
        imported_evidence_truncated: false,
      }),
    ).toBe(false);
    expect(isPhotoTagResponse({ ...tag, assignment_source: "import" })).toBe(false);
    expect(isRestoredTagResponse({ restored: "true" })).toBe(false);
    expect(isCountResponse({ added_count: "1" }, "added_count")).toBe(false);
    expect(isPhotoAssetReviewResponse({ review: { ...review, favorite: 1 } })).toBe(false);
    expect(isPhotoAssetReviewResponse({ review: { ...review, review_state: "pending" } })).toBe(false);
    expect(isAssetLifecycleResponse({ asset_id: "asset-1", lifecycle_state: "active" }, "trashed")).toBe(false);
    expect(isBatchAssetLifecycleResponse({ updated_count: "2", lifecycle_state: "active" }, "active")).toBe(false);
    expect(isPhotoCategoryOverrideResponse({ override: { ...categoryOverride, categories: ["invalid"] } })).toBe(
      false,
    );
    expect(isPhotoSubjectsResponse({ subjects: [{ ...subject, kind: "organization" }] })).toBe(false);
    expect(isPhotoSubjectResponse({ ...subject, id: 3 })).toBe(false);
    expect(isMergedPhotoSubjectResponse({ subject: null })).toBe(false);
  });

  it.each([
    { cover: "false" },
    { favorite: 1 },
    { private: null },
    { things: [null] },
    { imported_at: "not a date" },
    { result_ref: "https://other.example/picture" },
    { preview: "https://other.example/picture" },
    { preview: "data:image/svg+xml;base64,PHN2Zy8+" },
    { preview: "data:image/jpeg;base64," + "x".repeat(4096) },
    { preview: "data:image/jpeg;base64,/9j/2Q==", cover: true },
  ])("rejects a malformed or covered preview and mistyped photo fields %j", (fields) => {
    expect(isPhotoAssetListResponse({ assets: [{ ...photoAsset, ...fields }], next_cursor: "" })).toBe(false);
  });

  it("accepts inline JPEGs, opaque cursors and local output references", () => {
    const assets = [
      { ...photoAsset, preview: "data:image/jpeg;base64,/9j/2Q==" },
      { ...photoAsset, result_ref: "out/file.png" },
    ];
    expect(isPhotoAssetListResponse({ assets, next_cursor: "abc" })).toBe(true);
    expect(isPhotoAssetListResponse({ assets, next_cursor: 5 })).toBe(false);
    expect(isPhotoAssetReviewResponse({ review: { ...review, rating: 6 } })).toBe(false);
  });

  it("accepts valid endpoint JSON and rejects malformed JSON and malformed response roots", async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(new Response(JSON.stringify({ libraries: [library] }), { status: 200 }))
      .mockResolvedValueOnce(new Response("{", { status: 200 }))
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ libraries: [{ id: "missing-fields" }] }), { status: 200 }),
      )
      .mockResolvedValueOnce(new Response(JSON.stringify({ folders: [sourceFolder] }), { status: 200 }))
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ folders: [{ ...sourceFolder, settings: {} }] }), { status: 200 }),
      )
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            faces: [faceDetection],
            imported_evidence: [importedRegion],
            imported_evidence_truncated: false,
          }),
          { status: 200 },
        ),
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ faces: [{ ...faceDetection, confidence: "high" }] }), { status: 200 }),
      )
      .mockResolvedValueOnce(new Response(JSON.stringify({ saved_searches: [savedSearch] }), { status: 200 }))
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ saved_searches: [{ ...savedSearch, review_filters: [] }] }), { status: 200 }),
      )
      .mockResolvedValueOnce(new Response("not-json", { status: 200 }));
    vi.stubGlobal("fetch", fetchMock);

    await expect(photoLibraryClient.listLibraries()).resolves.toEqual({ libraries: [library] });
    await expect(photoLibraryClient.listLibraries()).rejects.toThrow(/valid JSON/);
    await expect(photoLibraryClient.listLibraries()).rejects.toThrow(/expected contract/);
    await expect(photoLibraryClient.listFolders("lib-1")).resolves.toEqual({ folders: [sourceFolder] });
    await expect(photoLibraryClient.listFolders("lib-1")).rejects.toThrow(/expected contract/);
    await expect(photoLibraryClient.listFaceDetections("lib-1", "asset-1")).resolves.toEqual({
      faces: [faceDetection],
      imported_evidence: [importedRegion],
      imported_evidence_truncated: false,
    });
    await expect(photoLibraryClient.listFaceDetections("lib-1", "asset-1")).rejects.toThrow(/expected contract/);
    await expect(photoLibraryClient.listSavedSearches("lib-1")).resolves.toEqual({ saved_searches: [savedSearch] });
    await expect(photoLibraryClient.listSavedSearches("lib-1")).rejects.toThrow(/expected contract/);
    await expect(photoLibraryClient.listSavedSearches("lib-1")).rejects.toThrow(/valid JSON/);
    expect(fetchMock).toHaveBeenCalledTimes(10);
  });
});
