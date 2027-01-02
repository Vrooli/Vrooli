package deployments

import (
	"encoding/json"
	"io"
	"net/http"
)

// CloudCandidateBuildHandler exposes the S2C pinned-source release builder
// behind DM's write authorization. It creates immutable build artifacts only;
// it does not select a deployment or apply a release.
type CloudCandidateBuildHandler struct {
	builder   CloudImmutableCandidateBuilder
	authorize func(*http.Request) error
}

func NewCloudCandidateBuildHandler(builder CloudImmutableCandidateBuilder, authorize func(*http.Request) error) *CloudCandidateBuildHandler {
	return &CloudCandidateBuildHandler{builder: builder, authorize: authorize}
}

func (h *CloudCandidateBuildHandler) Build(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.builder == nil {
		http.Error(w, `{"error":"S2C pinned release builder unavailable"}`, http.StatusServiceUnavailable)
		return
	}
	if h.authorize != nil && h.authorize(r) != nil {
		http.Error(w, `{"error":"write authorization required"}`, http.StatusForbidden)
		return
	}
	var body CloudImmutableCandidateBuildRequest
	decoder := json.NewDecoder(io.LimitReader(r.Body, 64*1024))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil {
		http.Error(w, `{"error":"invalid pinned release build request"}`, http.StatusBadRequest)
		return
	}
	if !body.complete() || max(len(body.SourceCommit), len(body.ScenarioID)) > 128 {
		http.Error(w, `{"error":"source_commit, scenario_id, goos, and goarch are required"}`, http.StatusBadRequest)
		return
	}
	candidate, err := h.builder.BuildCandidateRelease(r.Context(), body)
	if err != nil {
		http.Error(w, `{"error":"S2C pinned release build failed"}`, http.StatusBadGateway)
		return
	}
	if !candidate.matchesBuild(body) {
		http.Error(w, `{"error":"S2C pinned release build returned mismatched identity"}`, http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"candidate": candidate})
}
