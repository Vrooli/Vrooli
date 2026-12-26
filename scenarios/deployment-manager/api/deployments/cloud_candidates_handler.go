package deployments

import (
	"encoding/json"
	"net/http"
	"strings"
)

// CloudCandidatesHandler provides a read-only S2C release picker bound to an
// exact clean source revision. It never accepts a destination or performs an
// S2C mutation.
type CloudCandidatesHandler struct {
	reader    CloudImmutableCandidateReader
	authorize func(*http.Request) error
}

func NewCloudCandidatesHandler(reader CloudImmutableCandidateReader, authorize func(*http.Request) error) *CloudCandidatesHandler {
	return &CloudCandidatesHandler{reader: reader, authorize: authorize}
}

func (h *CloudCandidatesHandler) List(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.reader == nil {
		http.Error(w, `{"error":"S2C candidate reader unavailable"}`, http.StatusServiceUnavailable)
		return
	}
	if h.authorize != nil {
		if err := h.authorize(r); err != nil {
			http.Error(w, `{"error":"read authorization required"}`, http.StatusForbidden)
			return
		}
	}
	commit := strings.TrimSpace(r.URL.Query().Get("source_commit"))
	if commit == "" || len(commit) > 128 {
		http.Error(w, `{"error":"source_commit is required"}`, http.StatusBadRequest)
		return
	}
	candidates, err := h.reader.ListCleanCandidates(r.Context(), commit)
	if err != nil {
		http.Error(w, `{"error":"S2C candidate lookup failed"}`, http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"source_commit": commit, "source_dirty": false, "candidates": candidates})
}
