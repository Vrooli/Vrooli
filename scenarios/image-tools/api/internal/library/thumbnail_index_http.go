package library

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
)

func (h *HTTPHandler) thumbnailIndexRoute(w http.ResponseWriter, r *http.Request, libraryID string, parts []string) {
	repo, ok := h.repository.(ThumbnailIndexRepository)
	if !ok {
		http.Error(w, "thumbnail indexing unavailable", http.StatusServiceUnavailable)
		return
	}
	if len(parts) == 0 {
		switch r.Method {
		case http.MethodGet:
			h.listThumbnailIndexRuns(w, r, repo, libraryID)
		case http.MethodPost:
			h.startThumbnailIndexRun(w, r, repo, libraryID)
		default:
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
		return
	}
	if len(parts) == 1 && r.Method == http.MethodGet {
		h.getThumbnailIndexRun(w, r, repo, libraryID, parts[0])
		return
	}
	if len(parts) != 2 || r.Method != http.MethodGet && r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	switch parts[1] {
	case "items":
		if r.Method == http.MethodGet {
			h.listThumbnailIndexItems(w, r, repo, libraryID, parts[0])
			return
		}
	case "retry":
		if r.Method == http.MethodPost {
			h.retryThumbnailIndexRun(w, r, repo, libraryID, parts[0])
			return
		}
	case "pause":
		if r.Method == http.MethodPost {
			h.pauseThumbnailIndexRun(w, r, repo, libraryID, parts[0])
			return
		}
	case "resume":
		if r.Method == http.MethodPost {
			h.resumeThumbnailIndexRun(w, r, repo, libraryID, parts[0])
			return
		}
	case "cancel":
		if r.Method == http.MethodPost {
			h.cancelThumbnailIndexRun(w, r, repo, libraryID, parts[0])
			return
		}
	}
	http.NotFound(w, r)
}

func (h *HTTPHandler) pauseThumbnailIndexRun(w http.ResponseWriter, r *http.Request, repo ThumbnailIndexRepository, libraryID, runID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	run, err := repo.PauseThumbnailIndexRun(r.Context(), owner, libraryID, runID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	jobID := run.JobID
	if jobID == "" {
		jobID, _, _ = repo.ThumbnailIndexJobID(r.Context(), runID)
	}
	if jobID != "" && h.jobCanceler != nil {
		_ = h.jobCanceler.Cancel(jobID)
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"run": run})
}

func (h *HTTPHandler) resumeThumbnailIndexRun(w http.ResponseWriter, r *http.Request, repo ThumbnailIndexRepository, libraryID, runID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	run, err := repo.ResumeThumbnailIndexRun(r.Context(), owner, libraryID, runID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	run, err = h.ensureThumbnailIndexSubmitted(r.Context(), repo, run)
	if err != nil {
		http.Error(w, "thumbnail run resumed but submission failed", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"run": run})
}

func (h *HTTPHandler) thumbnailRetentionStatus(w http.ResponseWriter, r *http.Request, libraryID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	if _, err := h.repository.GetLibrary(r.Context(), owner, libraryID); err != nil {
		writeLibraryError(w, err)
		return
	}
	if h.thumbnailStatus == nil {
		http.Error(w, "thumbnail cache status unavailable", http.StatusServiceUnavailable)
		return
	}
	status, err := h.thumbnailStatus.ThumbnailRetentionStatus(r.Context())
	if err != nil {
		http.Error(w, "thumbnail cache status unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": status})
}

func (h *HTTPHandler) startThumbnailIndexRun(w http.ResponseWriter, r *http.Request, repo ThumbnailIndexRepository, libraryID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	run, err := repo.CreateThumbnailIndexRun(r.Context(), owner, libraryID, "")
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	run, err = h.ensureThumbnailIndexSubmitted(r.Context(), repo, run)
	if err != nil {
		http.Error(w, "thumbnail run saved but submission failed", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]any{"run": run})
}

func (h *HTTPHandler) listThumbnailIndexRuns(w http.ResponseWriter, r *http.Request, repo ThumbnailIndexRepository, libraryID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			writeLibraryError(w, ErrInvalid)
			return
		}
		limit = parsed
	}
	runs, next, err := repo.ListThumbnailIndexRuns(r.Context(), owner, libraryID, limit, r.URL.Query().Get("cursor"))
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs, "next_cursor": next})
}

func (h *HTTPHandler) getThumbnailIndexRun(w http.ResponseWriter, r *http.Request, repo ThumbnailIndexRepository, libraryID, runID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	run, err := repo.GetThumbnailIndexRun(r.Context(), owner, libraryID, runID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"run": run})
}

func (h *HTTPHandler) listThumbnailIndexItems(w http.ResponseWriter, r *http.Request, repo ThumbnailIndexRepository, libraryID, runID string) {
	owner, ok := h.owner(w, r, ReadCapability)
	if !ok {
		return
	}
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			writeLibraryError(w, ErrInvalid)
			return
		}
		limit = parsed
	}
	items, next, err := repo.ListThumbnailIndexItems(r.Context(), owner, libraryID, runID, limit, r.URL.Query().Get("cursor"), r.URL.Query().Get("state"))
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "next_cursor": next})
}

func (h *HTTPHandler) retryThumbnailIndexRun(w http.ResponseWriter, r *http.Request, repo ThumbnailIndexRepository, libraryID, runID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	run, err := repo.RetryThumbnailIndexFailures(r.Context(), owner, libraryID, runID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	run, err = h.ensureThumbnailIndexSubmitted(r.Context(), repo, run)
	if err != nil {
		http.Error(w, "thumbnail retry saved but submission failed", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"run": run})
}

func (h *HTTPHandler) cancelThumbnailIndexRun(w http.ResponseWriter, r *http.Request, repo ThumbnailIndexRepository, libraryID, runID string) {
	owner, ok := h.owner(w, r, WriteCapability)
	if !ok {
		return
	}
	run, err := repo.CancelThumbnailIndexRun(r.Context(), owner, libraryID, runID)
	if err != nil {
		writeLibraryError(w, err)
		return
	}
	if run.JobID != "" && h.jobCanceler != nil {
		_ = h.jobCanceler.Cancel(run.JobID)
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"run": run})
}

func (h *HTTPHandler) ensureThumbnailIndexSubmitted(ctx context.Context, repo ThumbnailIndexRepository, run ThumbnailIndexRun) (ThumbnailIndexRun, error) {
	if run.Status != "pending" {
		return run, nil
	}
	jobID, attempt, err := repo.ThumbnailIndexJobID(ctx, run.ID)
	if err != nil {
		return run, err
	}
	if jobID == "" {
		if h.thumbnailSubmitter == nil {
			return run, ErrInvalid
		}
		jobID, err = h.thumbnailSubmitter.SubmitThumbnailIndexJob(ctx, run.ID, attempt)
		if err != nil {
			return run, err
		}
		if err = repo.SetThumbnailIndexJob(ctx, run.ID, attempt, jobID); err != nil {
			return run, err
		}
		run.JobID = jobID
	}
	return run, nil
}
