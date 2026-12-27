package library

import (
	"context"
	"net/http"
)

func (h *HTTPHandler) assetTags(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	tags, err := h.repository.ListAssetTags(r.Context(), owner, libraryID, assetID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	imported, truncated, err := h.repository.ListImportedTagEvidence(r.Context(), owner, libraryID, assetID, 100)
	catalogResult(w, http.StatusOK, map[string]any{"tags": tags, "imported_evidence": imported, "imported_evidence_truncated": truncated}, err)
}

func (h *HTTPHandler) listUserTagCatalog(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	limit, ok := catalogPageSize(r)
	if !ok {
		writeLibraryError(w, ErrInvalid)
		return
	}
	tags, nextCursor, err := h.repository.ListUserTagCatalog(r.Context(), owner, libraryID, r.URL.Query().Get("q"), limit, r.URL.Query().Get("cursor"))
	catalogResult(w, http.StatusOK, map[string]any{"tags": tags, "next_cursor": nextCursor}, err)
}

func (h *HTTPHandler) assetReview(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	item, err := h.repository.GetAssetReview(r.Context(), owner, libraryID, assetID)
	catalogResult(w, http.StatusOK, map[string]any{"review": item}, err)
}

func (h *HTTPHandler) saveAssetReview(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	var input AssetReview
	owner, ok := h.catalogWrite(w, r, &input, 32<<10, "invalid asset review request")
	if !ok {
		return
	}
	item, err := h.repository.SaveAssetReview(r.Context(), owner, libraryID, assetID, input)
	catalogResult(w, http.StatusOK, map[string]any{"review": item}, err)
}

func (h *HTTPHandler) setAssetTrash(w http.ResponseWriter, r *http.Request, libraryID, assetID string, trashed bool) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	err := h.repository.SetAssetTrash(r.Context(), owner, libraryID, assetID, trashed)
	catalogResult(w, http.StatusOK, map[string]string{"asset_id": assetID, "lifecycle_state": assetLifecycle(trashed)}, err)
}

func (h *HTTPHandler) setAssetsTrash(w http.ResponseWriter, r *http.Request, libraryID string, trashed bool) {
	var input struct {
		AssetIDs []string `json:"asset_ids"`
	}
	owner, ok := h.catalogWrite(w, r, &input, 64<<10, "invalid batch asset lifecycle request")
	if !ok {
		return
	}
	count, err := h.repository.SetAssetsTrash(r.Context(), owner, libraryID, input.AssetIDs, trashed)
	catalogResult(w, http.StatusOK, map[string]any{"updated_count": count, "lifecycle_state": assetLifecycle(trashed)}, err)
}

func (h *HTTPHandler) patchReviews(w http.ResponseWriter, r *http.Request, library string) {
	var input struct {
		AssetIDs []string `json:"asset_ids"`
		reviewFields
	}
	owner, ok := h.catalogWrite(w, r, &input, 64<<10, "invalid batch asset review request")
	if !ok {
		return
	}
	_, err := h.repository.writeReviews(r.Context(), owner, library, photoBatch(input.AssetIDs), input.reviewFields)
	catalogResult(w, http.StatusOK, map[string]int{"updated_count": len(input.AssetIDs)}, err)
}

func (h *HTTPHandler) batchSaveAssetReview(w http.ResponseWriter, r *http.Request, libraryID string) {
	var input struct {
		AssetIDs    []string `json:"asset_ids"`
		Rating      int      `json:"rating"`
		Favorite    bool     `json:"favorite"`
		ReviewState string   `json:"review_state"`
		Note        string   `json:"note"`
	}
	owner, ok := h.catalogWrite(w, r, &input, 64<<10, "invalid batch asset review request")
	if !ok {
		return
	}
	count, err := h.repository.BatchSaveAssetReview(r.Context(), owner, libraryID, input.AssetIDs, AssetReview{
		Rating: input.Rating, Favorite: input.Favorite, ReviewState: input.ReviewState, Note: input.Note,
	})
	catalogResult(w, http.StatusOK, map[string]any{"updated_count": count}, err)
}

func (h *HTTPHandler) assignTag(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	var input struct {
		Label string `json:"label"`
	}
	owner, ok := h.catalogWrite(w, r, &input, 8<<10, "invalid tag request")
	if !ok {
		return
	}
	tag, err := h.repository.AssignUserTag(r.Context(), owner, libraryID, assetID, input.Label)
	catalogResult(w, http.StatusCreated, tag, err)
}

type tagBatchChange func(context.Context, string, string, []string, string) (int, error)

func (h *HTTPHandler) changeSelectedTags(w http.ResponseWriter, r *http.Request, library, key, invalid string, change tagBatchChange) {
	var input struct {
		AssetIDs []string `json:"asset_ids"`
		Label    string   `json:"label"`
	}
	owner, ok := h.catalogWrite(w, r, &input, 32<<10, invalid)
	if !ok {
		return
	}
	count, err := change(r.Context(), owner, library, input.AssetIDs, input.Label)
	catalogResult(w, http.StatusOK, map[string]int{key: count}, err)
}

func (h *HTTPHandler) batchAssignTag(w http.ResponseWriter, r *http.Request, library string) {
	h.changeSelectedTags(w, r, library, "assigned_count", "invalid batch tag request", h.repository.BatchAssignUserTag)
}

func (h *HTTPHandler) batchRemoveTag(w http.ResponseWriter, r *http.Request, library string) {
	h.changeSelectedTags(w, r, library, "removed_count", "invalid batch tag removal request", h.repository.BatchRemoveUserTag)
}

func (h *HTTPHandler) batchRestoreTag(w http.ResponseWriter, r *http.Request, library string) {
	h.changeSelectedTags(w, r, library, "restored_count", "invalid batch tag restore request", h.repository.BatchRestoreUserTag)
}

func (h *HTTPHandler) changeCollectionTag(w http.ResponseWriter, r *http.Request, library string, removed bool) {
	key, invalid := "restored_count", "invalid collection tag restore request"
	if removed {
		key, invalid = "removed_count", "invalid collection tag removal request"
	}
	var input struct {
		Label string `json:"label"`
	}
	owner, ok := h.catalogWrite(w, r, &input, 8<<10, invalid)
	if !ok {
		return
	}
	count, err := h.repository.setUserTagRemovedAcrossLibrary(r.Context(), owner, library, input.Label, removed)
	catalogResult(w, http.StatusOK, map[string]int{key: count}, err)
}

func (h *HTTPHandler) removeTagAcrossLibrary(w http.ResponseWriter, r *http.Request, library string) {
	h.changeCollectionTag(w, r, library, true)
}

func (h *HTTPHandler) restoreTagAcrossLibrary(w http.ResponseWriter, r *http.Request, library string) {
	h.changeCollectionTag(w, r, library, false)
}

func (h *HTTPHandler) renameTag(w http.ResponseWriter, r *http.Request, libraryID string) {
	var input struct {
		OldLabel string `json:"old_label"`
		NewLabel string `json:"new_label"`
	}
	owner, ok := h.catalogWrite(w, r, &input, 8<<10, "invalid tag rename request")
	if !ok {
		return
	}
	count, err := h.repository.RenameUserTag(r.Context(), owner, libraryID, input.OldLabel, input.NewLabel)
	catalogResult(w, http.StatusOK, map[string]int{"moved_count": count}, err)
}

func (h *HTTPHandler) removeTag(w http.ResponseWriter, r *http.Request, libraryID, assetID, tagID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	catalogResult(w, http.StatusNoContent, nil, h.repository.RemoveUserTag(r.Context(), owner, libraryID, assetID, tagID))
}

func (h *HTTPHandler) restoreTag(w http.ResponseWriter, r *http.Request, libraryID, assetID, tagID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	err := h.repository.RestoreUserTag(r.Context(), owner, libraryID, assetID, tagID)
	catalogResult(w, http.StatusOK, map[string]bool{"restored": true}, err)
}
