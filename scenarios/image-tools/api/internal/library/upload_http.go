package library

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

func (h *HTTPHandler) createImportRun(w http.ResponseWriter, r *http.Request, libraryID, folderID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	run, err := h.repository.CreateImportRun(r.Context(), owner, libraryID, folderID)
	catalogResult(w, http.StatusCreated, run, err)
}

func (h *HTTPHandler) listImportRuns(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	runs, err := h.repository.ListImportRuns(r.Context(), owner, libraryID)
	catalogResult(w, http.StatusOK, map[string]any{"runs": runs}, err)
}

func (h *HTTPHandler) getImportRun(w http.ResponseWriter, r *http.Request, libraryID, runID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	run, err := h.repository.GetImportRun(r.Context(), owner, libraryID, runID)
	catalogResult(w, http.StatusOK, run, err)
}

func (h *HTTPHandler) listImportRunItems(w http.ResponseWriter, r *http.Request, libraryID, runID string) {
	owner, limit, ok := h.folderPageRequest(w, r, 50, "")
	if !ok {
		return
	}
	items, nextCursor, err := h.repository.ListImportRunItems(r.Context(), owner, libraryID, runID, limit, r.URL.Query().Get("cursor"))
	catalogResult(w, http.StatusOK, map[string]any{"items": items, "next_cursor": nextCursor}, err)
}

func (h *HTTPHandler) listImportRepairQueue(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, limit, ok := h.folderPageRequest(w, r, 50, "")
	if !ok {
		return
	}
	items, nextCursor, err := h.repository.ListImportRepairQueue(r.Context(), owner, libraryID, limit, r.URL.Query().Get("cursor"))
	catalogResult(w, http.StatusOK, map[string]any{"items": items, "next_cursor": nextCursor}, err)
}

func (h *HTTPHandler) listAuditEvents(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, limit, ok := h.folderPageRequest(w, r, 50, "")
	if !ok {
		return
	}
	items, nextCursor, err := h.repository.ListAuditEvents(r.Context(), owner, libraryID, limit, r.URL.Query().Get("cursor"))
	catalogResult(w, http.StatusOK, map[string]any{"events": items, "next_cursor": nextCursor}, err)
}

func (h *HTTPHandler) updateImportCategoryTasks(w http.ResponseWriter, r *http.Request, libraryID, runID string) {
	var input ImportCategoryTasksUpdateRequest
	owner, ok := h.catalogWrite(w, r, &input, 1<<20, "invalid category task update")
	if !ok {
		return
	}
	err := h.repository.UpdateImportCategoryTasks(r.Context(), owner, libraryID, runID, input.LeaseToken, input.Tasks)
	catalogResult(w, http.StatusNoContent, nil, err)
}

func (h *HTTPHandler) startImportRun(w http.ResponseWriter, r *http.Request, libraryID, runID string) {
	var input ImportRunLeaseRequest
	owner, ok := h.catalogWrite(w, r, &input, 4<<10, "invalid import run lease")
	if !ok {
		return
	}
	lease, err := h.repository.StartImportRun(r.Context(), owner, libraryID, runID, input.LeaseToken)
	catalogResult(w, http.StatusOK, lease, err)
}

func (h *HTTPHandler) resumeImportRun(w http.ResponseWriter, r *http.Request, libraryID, runID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	var input struct {
		RelativePath string `json:"relative_path"`
	}
	if r.ContentLength != 0 {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input); err != nil && !errors.Is(err, io.EOF) {
			http.Error(w, "invalid import resume request", http.StatusBadRequest)
			return
		}
	}
	var lease ImportRunLease
	var err error
	if input.RelativePath == "" {
		lease, err = h.repository.ResumeImportRun(r.Context(), owner, libraryID, runID)
	} else {
		lease, err = h.repository.ResumeImportRunItem(r.Context(), owner, libraryID, runID, input.RelativePath)
	}
	catalogResult(w, http.StatusOK, lease, err)
}

func (h *HTTPHandler) claimImportCategoryRun(w http.ResponseWriter, r *http.Request, libraryID, runID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	lease, err := h.repository.ClaimImportCategoryRun(r.Context(), owner, libraryID, runID)
	catalogResult(w, http.StatusOK, lease, err)
}

func (h *HTTPHandler) heartbeatImportRun(w http.ResponseWriter, r *http.Request, libraryID, runID string) {
	var input ImportRunLeaseRequest
	owner, ok := h.catalogWrite(w, r, &input, 4<<10, "invalid import run lease")
	if !ok {
		return
	}
	expires, err := h.repository.HeartbeatImportRun(r.Context(), owner, libraryID, runID, input.LeaseToken)
	catalogResult(w, http.StatusOK, map[string]time.Time{"lease_expires_at": expires}, err)
}

func (h *HTTPHandler) verifyImportRunManifest(w http.ResponseWriter, r *http.Request, libraryID, runID string) {
	var input ImportRunResumeRequest
	owner, ok := h.catalogWrite(w, r, &input, 2<<20, "invalid import resume manifest")
	if !ok {
		return
	}
	err := h.repository.VerifyImportRunCandidates(r.Context(), owner, libraryID, runID, input.TotalCount, input.Candidates)
	catalogResult(w, http.StatusNoContent, nil, err)
}

func (h *HTTPHandler) appendImportRunCandidates(w http.ResponseWriter, r *http.Request, libraryID, runID string) {
	var input struct {
		LeaseToken string            `json:"lease_token"`
		Candidates []ImportCandidate `json:"candidates"`
	}
	owner, ok := h.catalogWrite(w, r, &input, 1<<20, "invalid import run manifest")
	if !ok {
		return
	}
	err := h.repository.AppendImportRunCandidates(r.Context(), owner, libraryID, runID, input.LeaseToken, input.Candidates)
	catalogResult(w, http.StatusNoContent, nil, err)
}

func (h *HTTPHandler) updateImportRunItem(w http.ResponseWriter, r *http.Request, libraryID, runID string) {
	var input ImportRunItemsUpdateRequest
	owner, ok := h.catalogWrite(w, r, &input, 16<<10, "invalid import run item update")
	if !ok {
		return
	}
	err := h.repository.UpdateImportRunItems(r.Context(), owner, libraryID, runID, input.LeaseToken, input.Items)
	catalogResult(w, http.StatusNoContent, nil, err)
}

func (h *HTTPHandler) finishImportRun(w http.ResponseWriter, r *http.Request, libraryID, runID string) {
	var input struct {
		LeaseToken string `json:"lease_token"`
		State      string `json:"status"`
	}
	owner, ok := h.catalogWrite(w, r, &input, 4<<10, "invalid import run status")
	if !ok {
		return
	}
	err := h.repository.FinishImportRun(r.Context(), owner, libraryID, runID, input.LeaseToken, input.State)
	catalogResult(w, http.StatusNoContent, nil, err)
}
