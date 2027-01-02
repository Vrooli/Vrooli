package library

import (
	"context"
	"net/http"
	"time"
)

type ThumbnailRetentionStatus struct {
	Available           bool       `json:"available"`
	Entry               string     `json:"entry"`
	BudgetMaxBytes      int64      `json:"budget_max_bytes"`
	BudgetMaxAgeSeconds int64      `json:"budget_max_age_seconds"`
	MeasuredAt          *time.Time `json:"measured_at,omitempty"`
	UsedBytes           int64      `json:"used_bytes,omitempty"`
	EntryCount          int64      `json:"entry_count,omitempty"`
	FreedBytes          int64      `json:"freed_bytes,omitempty"`
	Deleted             int64      `json:"deleted,omitempty"`
	OverBudget          bool       `json:"over_budget"`
	Incomplete          bool       `json:"incomplete"`
	Refused             bool       `json:"refused"`
	HasIssue            bool       `json:"has_issue"`
}

type ThumbnailRetentionStatusProvider interface {
	ThumbnailRetentionStatus(context.Context) (ThumbnailRetentionStatus, error)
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
