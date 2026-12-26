package library

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
)

func (h *HTTPHandler) subjects(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	items, err := h.repository.ListSubjects(r.Context(), owner, libraryID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"subjects": items})
}

func (h *HTTPHandler) createSubject(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		Kind  string `json:"kind"`
		Label string `json:"label"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&input) != nil {
		http.Error(w, "invalid subject request", http.StatusBadRequest)
		return
	}
	item, err := h.repository.CreateSubject(r.Context(), owner, libraryID, input.Kind, input.Label)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (h *HTTPHandler) deleteSubject(w http.ResponseWriter, r *http.Request, libraryID, subjectID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	if err := h.repository.DeleteSubject(r.Context(), owner, libraryID, subjectID); err != nil {
		writeLibraryError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTPHandler) mergeSubject(w http.ResponseWriter, r *http.Request, libraryID, sourceSubjectID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		TargetSubjectID string `json:"target_subject_id"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&input) != nil {
		http.Error(w, "invalid subject merge request", http.StatusBadRequest)
		return
	}
	item, err := h.repository.MergeSubjects(r.Context(), owner, libraryID, sourceSubjectID, input.TargetSubjectID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"subject": item})
}

func (h *HTTPHandler) splitSubject(w http.ResponseWriter, r *http.Request, libraryID, sourceSubjectID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		Label    string   `json:"label"`
		AssetIDs []string `json:"asset_ids"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10)).Decode(&input) != nil {
		http.Error(w, "invalid subject split request", http.StatusBadRequest)
		return
	}
	result, err := h.repository.SplitSubject(r.Context(), owner, libraryID, sourceSubjectID, input.Label, input.AssetIDs)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (h *HTTPHandler) batchAssignSubject(w http.ResponseWriter, r *http.Request, libraryID, subjectID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		AssetIDs []string `json:"asset_ids"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&input) != nil {
		http.Error(w, "invalid batch subject assignment request", http.StatusBadRequest)
		return
	}
	count, err := h.repository.BatchAssignSubject(r.Context(), owner, libraryID, subjectID, input.AssetIDs)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"assigned_count": count})
}

func (h *HTTPHandler) batchRemoveSubject(w http.ResponseWriter, r *http.Request, libraryID, subjectID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		AssetIDs []string `json:"asset_ids"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&input) != nil {
		http.Error(w, "invalid batch subject removal request", http.StatusBadRequest)
		return
	}
	count, err := h.repository.BatchRemoveSubject(r.Context(), owner, libraryID, subjectID, input.AssetIDs)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"removed_count": count})
}

func (h *HTTPHandler) subjectAssets(w http.ResponseWriter, r *http.Request, libraryID, subjectID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	reviewFilter, ok := parseAssetReviewFilter(w, r)
	if !ok {
		return
	}
	viewState, ok := parseAssetViewState(w, r)
	if !ok {
		return
	}
	structural, ok := parseStructuralAssetFilter(w, r)
	if !ok {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, next, err := h.repository.ListSubjectAssetsSorted(r.Context(), owner, libraryID, subjectID, strings.TrimSpace(r.URL.Query().Get("search")), r.URL.Query().Get("sort"), reviewFilter, structural, viewState, limit, r.URL.Query().Get("cursor"))
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	h.attachPreviews(r, items)
	writeJSON(w, http.StatusOK, map[string]any{"assets": items, "next_cursor": next})
}

func (h *HTTPHandler) assetSubjects(w http.ResponseWriter, r *http.Request, libraryID, assetID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	items, err := h.repository.ListAssetSubjects(r.Context(), owner, libraryID, assetID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"subjects": items})
}

func (h *HTTPHandler) assignSubject(w http.ResponseWriter, r *http.Request, libraryID, assetID, subjectID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	if err := h.repository.AssignSubject(r.Context(), owner, libraryID, subjectID, assetID); err != nil {
		writeLibraryError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *HTTPHandler) removeSubjectAssignment(w http.ResponseWriter, r *http.Request, libraryID, assetID, subjectID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	if err := h.repository.RemoveSubjectAssignment(r.Context(), owner, libraryID, subjectID, assetID); err != nil {
		writeLibraryError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
