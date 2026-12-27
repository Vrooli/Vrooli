import type {
  PhotoAssetReview,
  PhotoAssetReviewFilters,
  PhotoAssetStructuralFilters,
  PhotoCategory,
  PhotoSubject,
  PhotoSavedSearch,
  PhotoFolderSettings,
  PhotoSourcePathRelink,
} from "./photoLibraryTypes";
export type * from "./photoLibraryTypes";
import { decodeApiError, restApiUrl } from "./client";
import {
  isAuditEventsResponse,
  isAssetLifecycleResponse,
  isBatchAssetLifecycleResponse,
  isCountResponse,
  isLibraryListResponse,
  isPhotoFaceDetectionsResponse,
  isPhotoFacePolicyResponse,
  isPhotoPetDetectionsResponse,
  isPhotoPetPolicyResponse,
  isPhotoAssetReviewResponse,
  isPhotoAssetTagsResponse,
  isPhotoAlbumResponse,
  isPhotoAlbumsResponse,
  isPhotoCategoryOverrideResponse,
  isPhotoSavedSearchResponse,
  isPhotoSavedSearchesResponse,
  isPhotoSubjectResponse,
  isPhotoSubjectsResponse,
  isMergedPhotoSubjectResponse,
  isPhotoTagResponse,
  isPhotoImportRepairQueueResponse,
  isPhotoImportRunsResponse,
  isRestoredTagResponse,
  isPhotoSourceFolderLocationsResponse,
  isPhotoSourceFolderResponse,
  isPhotoSourceFoldersResponse,
  isPhotoLibraryConfigurationImportResult,
  isPhotoLibrary,
  type ResponseDecoder,
} from "./photoLibraryDecoders";

async function requestResponse(path: string, init?: RequestInit): Promise<Response> {
  const headers = new Headers(init?.headers);
  if (!headers.has("Content-Type")) headers.set("Content-Type", "application/json");
  const response = await fetch(restApiUrl(path), {
    ...init,
    cache: "no-store",
    headers,
  });
  if (!response.ok) throw await decodeApiError(response);
  return response;
}

async function requestDecodedJSON<T>(path: string, decode: ResponseDecoder<T>, init?: RequestInit): Promise<T> {
  const response = await requestResponse(path, init);
  let payload: unknown;
  try {
    payload = await response.json();
  } catch {
    throw new PhotoLibraryResponseError(path, "response body is not valid JSON");
  }
  if (!decode(payload))
    throw new PhotoLibraryResponseError(path, "response body does not match the expected contract");
  return payload;
}

class PhotoLibraryResponseError extends Error {
  constructor(
    readonly path: string,
    detail: string,
  ) {
    super(`Invalid photo library response for ${path}: ${detail}`);
    this.name = "PhotoLibraryResponseError";
  }
}

async function requestNoContent(path: string, init: RequestInit): Promise<void> {
  await requestResponse(path, init);
}

async function requestBlob(path: string, init: RequestInit): Promise<Blob> {
  const response = await requestResponse(path, init);
  return response.blob();
}
export const photoLibraryClient = {
  listLibraries: () => requestDecodedJSON("/library/libraries", isLibraryListResponse),
  listAuditEvents: (libraryId: string, cursor = "") =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/audit-events?limit=50${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ""}`,
      isAuditEventsResponse,
    ),
  createLibrary: (name: string, timezone: string, signal?: AbortSignal) =>
    requestDecodedJSON("/library/libraries", isPhotoLibrary, {
      method: "POST",
      signal,
      body: JSON.stringify({ name, timezone }),
    }),
  exportConfiguration: (libraryId: string) =>
    requestBlob(`/library/libraries/${encodeURIComponent(libraryId)}/configuration/export`, { method: "GET" }),
  importConfiguration: (
    libraryId: string,
    configuration: unknown,
    applyDetectionPolicies: boolean,
    signal?: AbortSignal,
  ) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/configuration/import`,
      isPhotoLibraryConfigurationImportResult,
      {
        method: "POST",
        signal,
        body: JSON.stringify({ configuration, apply_detection_policies: applyDetectionPolicies }),
      },
    ),
  listFolders: (libraryId: string, state: "active" | "removed" = "active", signal?: AbortSignal) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/folders?state=${state}`,
      isPhotoSourceFoldersResponse,
      { signal },
    ),
  getFacePolicy: (libraryId: string) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/face-policy`,
      isPhotoFacePolicyResponse,
    ),
  setFaceDetectionEnabled: (libraryId: string, enabled: boolean) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/face-policy`,
      isPhotoFacePolicyResponse,
      {
        method: "PUT",
        body: JSON.stringify({ face_detection_enabled: enabled }),
      },
    ),
  getPetPolicy: (libraryId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/pet-policy`, isPhotoPetPolicyResponse),
  setPetDetectionEnabled: (libraryId: string, enabled: boolean) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/pet-policy`, isPhotoPetPolicyResponse, {
      method: "PUT",
      body: JSON.stringify({ pet_detection_enabled: enabled }),
    }),
  listFaceDetections: (libraryId: string, assetId: string) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/faces`,
      isPhotoFaceDetectionsResponse,
    ),
  listPetDetections: (libraryId: string, assetId: string) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/pets`,
      isPhotoPetDetectionsResponse,
    ),
  saveSourceFolder: (libraryId: string, label: string, settings: PhotoFolderSettings, signal?: AbortSignal) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/folders`, isPhotoSourceFolderResponse, {
      method: "POST",
      body: JSON.stringify({ label, settings }),
      signal,
    }),
  updateSourceFolder: (libraryId: string, folderId: string, label: string, settings: PhotoFolderSettings) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/folders/${encodeURIComponent(folderId)}`,
      isPhotoSourceFolderResponse,
      {
        method: "PUT",
        body: JSON.stringify({ label, settings }),
      },
    ),
  removeSourceFolder: async (libraryId: string, folderId: string) => {
    const response = await fetch(
      restApiUrl(`/library/libraries/${encodeURIComponent(libraryId)}/folders/${encodeURIComponent(folderId)}`),
      {
        method: "DELETE",
        cache: "no-store",
      },
    );
    if (!response.ok) {
      const body = await response.text();
      throw new Error(body || `Photo source folder removal failed (${response.status})`);
    }
  },
  restoreSourceFolder: (libraryId: string, folderId: string) =>
    requestNoContent(
      `/library/libraries/${encodeURIComponent(libraryId)}/folders/${encodeURIComponent(folderId)}/restore`,
      { method: "POST" },
    ),
  listSavedSearches: (libraryId: string) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/saved-searches`,
      isPhotoSavedSearchesResponse,
    ),
  createSavedSearch: (
    libraryId: string,
    label: string,
    query: string,
    sort: PhotoSavedSearch["sort"],
    subjectId = "",
    reviewFilters: PhotoAssetReviewFilters = {},
    structuralFilters: PhotoAssetStructuralFilters = {},
  ) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/saved-searches`,
      isPhotoSavedSearchResponse,
      {
        method: "POST",
        body: JSON.stringify({
          label,
          query,
          sort,
          subject_id: subjectId,
          review_filters: reviewFilters,
          structural_filters: structuralFilters,
        }),
      },
    ),
  deleteSavedSearch: (libraryId: string, savedSearchId: string) =>
    requestNoContent(
      `/library/libraries/${encodeURIComponent(libraryId)}/saved-searches/${encodeURIComponent(savedSearchId)}`,
      { method: "DELETE" },
    ),
  listAlbums: (libraryId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/albums`, isPhotoAlbumsResponse),
  createAlbum: (libraryId: string, label: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/albums`, isPhotoAlbumResponse, {
      method: "POST",
      body: JSON.stringify({ label }),
    }),
  deleteAlbum: (libraryId: string, albumId: string) =>
    requestNoContent(`/library/libraries/${encodeURIComponent(libraryId)}/albums/${encodeURIComponent(albumId)}`, {
      method: "DELETE",
    }),
  addAlbumAssets: (libraryId: string, albumId: string, assetIds: string[]) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/albums/${encodeURIComponent(albumId)}/assets`,
      (value) => isCountResponse(value, "added_count"),
      {
        method: "POST",
        body: JSON.stringify({ asset_ids: assetIds }),
      },
    ),
  removeAlbumAssets: (libraryId: string, albumId: string, assetIds: string[]) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/albums/${encodeURIComponent(albumId)}/assets`,
      (value) => isCountResponse(value, "removed_count"),
      {
        method: "DELETE",
        body: JSON.stringify({ asset_ids: assetIds }),
      },
    ),
  listSourceFolderLocations: (libraryId: string, folderId: string, cursor = "") =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/folders/${encodeURIComponent(folderId)}/locations?limit=200${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ""}`,
      isPhotoSourceFolderLocationsResponse,
    ),
  relinkSourceFolderLocation: (libraryId: string, folderId: string, relink: PhotoSourcePathRelink) =>
    requestNoContent(
      `/library/libraries/${encodeURIComponent(libraryId)}/folders/${encodeURIComponent(folderId)}/relink`,
      {
        method: "POST",
        body: JSON.stringify(relink),
      },
    ),
  listImportRuns: (libraryId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/runs`, isPhotoImportRunsResponse),
  listImportRepairQueue: (libraryId: string, cursor = "") =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/repair-queue?limit=100${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ""}`,
      isPhotoImportRepairQueueResponse,
    ),
  listTags: (libraryId: string, assetId: string) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/tags`,
      isPhotoAssetTagsResponse,
    ),
  addTag: (libraryId: string, assetId: string, label: string) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/tags`,
      isPhotoTagResponse,
      {
        method: "POST",
        body: JSON.stringify({ label }),
      },
    ),
  removeTag: async (libraryId: string, assetId: string, tagId: string) => {
    const response = await fetch(
      restApiUrl(
        `/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/tags/${encodeURIComponent(tagId)}`,
      ),
      {
        method: "DELETE",
        cache: "no-store",
      },
    );
    if (!response.ok) {
      const body = await response.text();
      throw new Error(body || `Photo tag removal failed (${response.status})`);
    }
  },
  restoreTag: (libraryId: string, assetId: string, tagId: string) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/tags/${encodeURIComponent(tagId)}/restore`,
      isRestoredTagResponse,
      {
        method: "POST",
      },
    ),
  getAssetReview: (libraryId: string, assetId: string) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/review`,
      isPhotoAssetReviewResponse,
    ).then((response) => response.review),
  updateReviews: async (
    libraryId: string,
    assetIds: string[],
    fields: Partial<Pick<PhotoAssetReview, "rating" | "favorite" | "review_state" | "note">>,
  ) => {
    const path = `/library/libraries/${encodeURIComponent(libraryId)}/assets/review/batch`;
    for (let start = 0; start < assetIds.length; start += 200) {
      const batch = assetIds.slice(start, start + 200);
      const result = await requestDecodedJSON(path, (value) => isCountResponse(value, "updated_count"), {
        method: "PATCH",
        body: JSON.stringify({ ...fields, asset_ids: batch }),
      });
      if (result.updated_count !== batch.length)
        throw new PhotoLibraryResponseError(path, "incomplete batch update");
    }
  },
  saveAssetReview: (
    libraryId: string,
    assetId: string,
    review: Pick<PhotoAssetReview, "rating" | "favorite" | "review_state" | "note">,
  ) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/review`,
      isPhotoAssetReviewResponse,
      {
        method: "PUT",
        body: JSON.stringify(review),
      },
    ).then((response) => response.review),
  trashAsset: (libraryId: string, assetId: string) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/trash`,
      (value) => isAssetLifecycleResponse(value, "trashed"),
      { method: "POST" },
    ),
  restoreAsset: (libraryId: string, assetId: string) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/restore`,
      (value) => isAssetLifecycleResponse(value, "active"),
      { method: "POST" },
    ),
  trashAssets: (libraryId: string, assetIds: string[]) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/assets/trash/batch`,
      (value) => isBatchAssetLifecycleResponse(value, "trashed"),
      {
        method: "POST",
        body: JSON.stringify({ asset_ids: assetIds }),
      },
    ),
  restoreAssets: (libraryId: string, assetIds: string[]) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/assets/restore/batch`,
      (value) => isBatchAssetLifecycleResponse(value, "active"),
      {
        method: "POST",
        body: JSON.stringify({ asset_ids: assetIds }),
      },
    ),
  getCategoryOverride: (libraryId: string, assetId: string) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/categories/override`,
      isPhotoCategoryOverrideResponse,
    ),
  setCategoryOverride: (libraryId: string, assetId: string, categories: PhotoCategory[]) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/categories/override`,
      isPhotoCategoryOverrideResponse,
      {
        method: "PUT",
        body: JSON.stringify({ categories }),
      },
    ),
  clearCategoryOverride: (libraryId: string, assetId: string) =>
    requestNoContent(
      `/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/categories/override`,
      { method: "DELETE" },
    ),
  listSubjects: (libraryId: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/subjects`, isPhotoSubjectsResponse),
  createSubject: (libraryId: string, kind: PhotoSubject["kind"], label: string) =>
    requestDecodedJSON(`/library/libraries/${encodeURIComponent(libraryId)}/subjects`, isPhotoSubjectResponse, {
      method: "POST",
      body: JSON.stringify({ kind, label }),
    }),
  mergeSubjects: (libraryId: string, sourceSubjectId: string, targetSubjectId: string) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/subjects/${encodeURIComponent(sourceSubjectId)}/merge`,
      isMergedPhotoSubjectResponse,
      {
        method: "POST",
        body: JSON.stringify({ target_subject_id: targetSubjectId }),
      },
    ).then((response) => response.subject),
  assignAssetsToSubject: (libraryId: string, subjectId: string, assetIds: string[]) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/subjects/${encodeURIComponent(subjectId)}/assets/batch`,
      (value) => isCountResponse(value, "assigned_count"),
      {
        method: "POST",
        body: JSON.stringify({ asset_ids: assetIds }),
      },
    ),
  removeAssetsFromSubject: (libraryId: string, subjectId: string, assetIds: string[]) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/subjects/${encodeURIComponent(subjectId)}/assets/batch-remove`,
      (value) => isCountResponse(value, "removed_count"),
      {
        method: "POST",
        body: JSON.stringify({ asset_ids: assetIds }),
      },
    ),
  deleteSubject: async (libraryId: string, subjectId: string) => {
    const response = await fetch(
      restApiUrl(`/library/libraries/${encodeURIComponent(libraryId)}/subjects/${encodeURIComponent(subjectId)}`),
      {
        method: "DELETE",
        cache: "no-store",
      },
    );
    if (!response.ok) {
      const body = await response.text();
      throw new Error(body || `Photo subject deletion failed (${response.status})`);
    }
  },
  listAssetSubjects: (libraryId: string, assetId: string) =>
    requestDecodedJSON(
      `/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/subjects`,
      isPhotoSubjectsResponse,
    ),
  assignSubject: async (libraryId: string, assetId: string, subjectId: string) => {
    const response = await fetch(
      restApiUrl(
        `/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/subjects/${encodeURIComponent(subjectId)}`,
      ),
      {
        method: "PUT",
        cache: "no-store",
      },
    );
    if (!response.ok) {
      const body = await response.text();
      throw new Error(body || `Photo subject assignment failed (${response.status})`);
    }
  },
  assetURL: (libraryId: string, assetId: string) =>
    restApiUrl(`/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}`),
  thumbnailURL: (libraryId: string, assetId: string) =>
    restApiUrl(
      `/library/libraries/${encodeURIComponent(libraryId)}/assets/${encodeURIComponent(assetId)}/thumbnail`,
    ),
};
