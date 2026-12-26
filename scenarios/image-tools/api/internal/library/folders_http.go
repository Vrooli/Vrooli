package library

import "net/http"

func (h *HTTPHandler) resumeCheck(w http.ResponseWriter, r *http.Request, libraryID, folderID string) {
	var input struct {
		Candidates []ImportCandidate `json:"candidates"`
	}
	owner, ok := h.catalogWrite(w, r, &input, 1<<20, "invalid import checkpoint request")
	if !ok {
		return
	}
	pending, err := h.repository.FindUnimportedPaths(r.Context(), owner, libraryID, folderID, input.Candidates)
	catalogResult(w, http.StatusOK, map[string]any{"pending_paths": pending}, err)
}

func (h *HTTPHandler) listSourceFolderLocations(w http.ResponseWriter, r *http.Request, libraryID, folderID string) {
	owner, limit, ok := h.folderPageRequest(w, r, 100, "invalid source location page size")
	if !ok {
		return
	}
	locations, nextCursor, err := h.repository.ListSourceFolderLocations(r.Context(), owner, libraryID, folderID, limit, r.URL.Query().Get("cursor"))
	catalogResult(w, http.StatusOK, map[string]any{"locations": locations, "next_cursor": nextCursor}, err)
}

func (h *HTTPHandler) startFolderReconciliation(w http.ResponseWriter, r *http.Request, libraryID, folderID string) {
	var input struct {
		ExpectedItemCount int `json:"expected_item_count"`
	}
	owner, ok := h.catalogWrite(w, r, &input, 8<<10, "invalid folder reconciliation request")
	if !ok {
		return
	}
	item, err := h.repository.StartFolderReconciliation(r.Context(), owner, libraryID, folderID, input.ExpectedItemCount)
	catalogResult(w, http.StatusCreated, item, err)
}

func (h *HTTPHandler) recordFolderReconciliationUnavailable(w http.ResponseWriter, r *http.Request, libraryID, folderID string) {
	var input struct {
		ReasonCode string `json:"reason_code"`
	}
	owner, ok := h.catalogWrite(w, r, &input, 8<<10, "invalid unavailable reconciliation request")
	if !ok {
		return
	}
	item, err := h.repository.RecordFolderReconciliationUnavailable(r.Context(), owner, libraryID, folderID, input.ReasonCode)
	catalogResult(w, http.StatusCreated, item, err)
}

func (h *HTTPHandler) appendFolderReconciliationItems(w http.ResponseWriter, r *http.Request, libraryID, folderID, runID string) {
	var input struct {
		LeaseToken string                         `json:"lease_token"`
		Items      []FolderReconciliationScanItem `json:"items"`
	}
	owner, ok := h.catalogWrite(w, r, &input, 8<<20, "invalid folder reconciliation items request")
	if !ok {
		return
	}
	err := h.repository.AppendFolderReconciliationItems(r.Context(), owner, libraryID, folderID, runID, input.LeaseToken, input.Items)
	catalogResult(w, http.StatusNoContent, nil, err)
}

func (h *HTTPHandler) completeFolderReconciliation(w http.ResponseWriter, r *http.Request, libraryID, folderID, runID string) {
	var input struct {
		LeaseToken string `json:"lease_token"`
	}
	owner, ok := h.catalogWrite(w, r, &input, 8<<10, "invalid folder reconciliation completion request")
	if !ok {
		return
	}
	item, err := h.repository.CompleteFolderReconciliation(r.Context(), owner, libraryID, folderID, runID, input.LeaseToken)
	catalogResult(w, http.StatusOK, item, err)
}

func (h *HTTPHandler) listFolderReconciliations(w http.ResponseWriter, r *http.Request, libraryID, folderID string) {
	owner, limit, ok := h.folderPageRequest(w, r, 100, "invalid folder reconciliation page size")
	if !ok {
		return
	}
	items, nextCursor, err := h.repository.ListFolderReconciliations(r.Context(), owner, libraryID, folderID, limit, r.URL.Query().Get("cursor"))
	catalogResult(w, http.StatusOK, map[string]any{"reconciliations": items, "next_cursor": nextCursor}, err)
}

func (h *HTTPHandler) listFolderReconciliationItems(w http.ResponseWriter, r *http.Request, libraryID, folderID, runID string) {
	owner, limit, ok := h.folderPageRequest(w, r, 100, "invalid folder reconciliation item page size")
	if !ok {
		return
	}
	items, nextCursor, err := h.repository.ListFolderReconciliationItems(r.Context(), owner, libraryID, folderID, runID, limit, r.URL.Query().Get("cursor"))
	catalogResult(w, http.StatusOK, map[string]any{"items": items, "next_cursor": nextCursor}, err)
}

func (h *HTTPHandler) relinkSourceFolderLocation(w http.ResponseWriter, r *http.Request, libraryID, folderID string) {
	var input RelinkSourceFolderLocationRequest
	owner, ok := h.catalogWrite(w, r, &input, 8<<10, "invalid source path relink request")
	if !ok {
		return
	}
	err := h.repository.RelinkSourceFolderLocation(r.Context(), owner, libraryID, folderID, input)
	catalogResult(w, http.StatusNoContent, nil, err)
}

func (h *HTTPHandler) folderPageRequest(w http.ResponseWriter, r *http.Request, fallback int, invalid string) (string, int, bool) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return "", 0, false
	}
	if r.URL.Query().Get("limit") == "" {
		return owner, fallback, true
	}
	limit, ok := catalogPageSize(r)
	if !ok {
		if invalid == "" {
			writeLibraryError(w, ErrInvalid)
		} else {
			http.Error(w, invalid, http.StatusBadRequest)
		}
	}
	return owner, limit, ok
}
