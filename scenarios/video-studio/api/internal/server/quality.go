package server

import (
	"errors"
	"net/http"
	"strings"

	"video-studio/internal/quality"
	"video-studio/internal/store"
)

func (s *Server) qualityUnavailable() error {
	if s.qualityErr != nil {
		return s.qualityErr
	}
	return errors.New("quality ledger is not available")
}

func writeQualityError(w http.ResponseWriter, err error) {
	var qerr *quality.QualityError
	if errors.As(err, &qerr) {
		code := "quality_error"
		switch qerr.Status {
		case http.StatusNotFound:
			code = "not_found"
		case http.StatusConflict:
			code = "conflict"
		case http.StatusBadRequest:
			code = "invalid_request"
		}
		writeError(w, qerr.Status, code, qerr.Message)
		return
	}
	writeError(w, http.StatusInternalServerError, "quality_failed", err.Error())
}

func actorFromRequest(r *http.Request, fallback string) string {
	for _, key := range []string{"X-Actor", "X-Operator", "X-Reviewer"} {
		if value := strings.TrimSpace(r.Header.Get(key)); value != "" {
			return value
		}
	}
	return fallback
}

func (s *Server) handleQualityConfig(w http.ResponseWriter, r *http.Request) {
	if s.quality == nil {
		writeQualityError(w, s.qualityUnavailable())
		return
	}
	writeJSON(w, http.StatusOK, s.quality.Config().Raw())
}

func (s *Server) handleQualityPrompt(w http.ResponseWriter, r *http.Request) {
	if s.quality == nil {
		writeQualityError(w, s.qualityUnavailable())
		return
	}
	q := r.URL.Query()
	var skills []string
	for _, raw := range strings.Split(q.Get("skills"), ",") {
		if item := strings.TrimSpace(raw); item != "" {
			skills = append(skills, item)
		}
	}
	var deviations []string
	for _, raw := range strings.Split(q.Get("deviations"), ",") {
		if item := strings.TrimSpace(raw); item != "" {
			deviations = append(deviations, item)
		}
	}
	result, err := s.quality.ResolvePrompt(r.Context(), q.Get("posture"), q.Get("format"),
		q.Get("production"), skills, deviations, q.Get("ambition"), q.Get("research"))
	if err != nil {
		writeQualityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleListSnapshots(w http.ResponseWriter, r *http.Request) {
	if s.quality == nil {
		writeQualityError(w, s.qualityUnavailable())
		return
	}
	scope := r.URL.Query().Get("scope")
	refresh := r.URL.Query().Get("refresh") == "1" || strings.EqualFold(r.URL.Query().Get("refresh"), "true")
	snapshots, err := s.quality.ListSnapshots(r.Context(), scope, refresh)
	if err != nil {
		writeQualityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"count": len(snapshots), "snapshots": snapshots})
}

func (s *Server) handleSyncSnapshots(w http.ResponseWriter, r *http.Request) {
	if s.quality == nil {
		writeQualityError(w, s.qualityUnavailable())
		return
	}
	var body struct {
		Scope     string `json:"scope"`
		VersionID string `json:"version_id"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &body); err != nil && !errors.Is(err, http.ErrBodyReadAfterClose) {
			// An empty body is valid for a full sync; reject only malformed non-empty JSON.
			if !strings.Contains(strings.ToLower(err.Error()), "EOF") {
				writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
				return
			}
		}
	}
	result, err := s.quality.SyncSnapshots(r.Context(), body.Scope, body.VersionID)
	if err != nil {
		writeQualityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleGetSnapshot(w http.ResponseWriter, r *http.Request) {
	if s.quality == nil {
		writeQualityError(w, s.qualityUnavailable())
		return
	}
	versionID := r.PathValue("version")
	snapshot, err := s.quality.GetSnapshot(r.Context(), versionID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "version not found")
		return
	}
	if err != nil {
		writeQualityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snapshot)
}

func (s *Server) handleListFindings(w http.ResponseWriter, r *http.Request) {
	if s.quality == nil {
		writeQualityError(w, s.qualityUnavailable())
		return
	}
	q := r.URL.Query()
	findings, err := s.quality.ListFindings(r.Context(), q.Get("version_id"), q.Get("facet"),
		q.Get("status"), q.Get("severity"), q.Get("kind"))
	if err != nil {
		writeQualityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"count": len(findings), "findings": findings})
}

func (s *Server) handleCreateFinding(w http.ResponseWriter, r *http.Request) {
	if s.quality == nil {
		writeQualityError(w, s.qualityUnavailable())
		return
	}
	var payload map[string]any
	if err := decodeJSON(r, &payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	actor := actorFromRequest(r, "operator")
	finding, flags, err := s.quality.CreateFinding(r.Context(), payload, actor)
	if err != nil {
		writeQualityError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"finding": finding, "finding_id": finding["id"],
		"flags": flags, "auto_flags": len(flags),
	})
}

func (s *Server) handleGetFinding(w http.ResponseWriter, r *http.Request) {
	if s.quality == nil {
		writeQualityError(w, s.qualityUnavailable())
		return
	}
	finding, err := s.quality.GetFinding(r.Context(), r.PathValue("id"))
	if err != nil {
		writeQualityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, finding)
}

func (s *Server) handleUpdateFinding(w http.ResponseWriter, r *http.Request) {
	if s.quality == nil {
		writeQualityError(w, s.qualityUnavailable())
		return
	}
	var patch map[string]any
	if err := decodeJSON(r, &patch); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	actor := actorFromRequest(r, "operator")
	finding, err := s.quality.UpdateFinding(r.Context(), r.PathValue("id"), patch, actor)
	if err != nil {
		writeQualityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, finding)
}

func (s *Server) handlePropagation(w http.ResponseWriter, r *http.Request) {
	if s.quality == nil {
		writeQualityError(w, s.qualityUnavailable())
		return
	}
	result, err := s.quality.Propagation(r.Context(), r.PathValue("id"))
	if err != nil {
		writeQualityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handlePropagate(w http.ResponseWriter, r *http.Request) {
	if s.quality == nil {
		writeQualityError(w, s.qualityUnavailable())
		return
	}
	var body struct {
		Targets           []map[string]any `json:"targets"`
		IncludeIneligible bool             `json:"include_ineligible"`
		Note              string           `json:"note"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSON(r, &body); err != nil && !strings.Contains(strings.ToLower(err.Error()), "EOF") {
			writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
			return
		}
	}
	actor := actorFromRequest(r, "operator")
	result, err := s.quality.Propagate(r.Context(), r.PathValue("id"), body.Targets, body.IncludeIneligible, body.Note, actor)
	if err != nil {
		writeQualityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleListFlags(w http.ResponseWriter, r *http.Request) {
	if s.quality == nil {
		writeQualityError(w, s.qualityUnavailable())
		return
	}
	q := r.URL.Query()
	flags, err := s.quality.ListFlags(r.Context(), q.Get("status"), q.Get("target_kind"), q.Get("target_id"), q.Get("finding_id"))
	if err != nil {
		writeQualityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"count": len(flags), "flags": flags})
}

func (s *Server) handleUpdateFlag(w http.ResponseWriter, r *http.Request) {
	if s.quality == nil {
		writeQualityError(w, s.qualityUnavailable())
		return
	}
	var patch map[string]any
	if err := decodeJSON(r, &patch); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	actor := actorFromRequest(r, "operator")
	flag, err := s.quality.UpdateFlag(r.Context(), r.PathValue("id"), patch, actor)
	if err != nil {
		writeQualityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, flag)
}

func (s *Server) handleQualityTrust(w http.ResponseWriter, r *http.Request) {
	if s.quality == nil {
		writeQualityError(w, s.qualityUnavailable())
		return
	}
	trust, err := s.quality.Trust(r.Context())
	if err != nil {
		writeQualityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, trust)
}

func (s *Server) handleQualityFixQueue(w http.ResponseWriter, r *http.Request) {
	if s.quality == nil {
		writeQualityError(w, s.qualityUnavailable())
		return
	}
	q := r.URL.Query()
	queue, err := s.quality.FixQueue(r.Context(), q.Get("severity"), q.Get("facet"))
	if err != nil {
		writeQualityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, queue)
}

func (s *Server) handleResolveFinding(w http.ResponseWriter, r *http.Request) {
	if s.quality == nil {
		writeQualityError(w, s.qualityUnavailable())
		return
	}
	var body struct {
		FixVersionID string `json:"fix_version_id"`
		Status       string `json:"status"`
		Note         string `json:"note"`
		Resolution   string `json:"resolution_note"`
		ResolveFlags *bool  `json:"resolve_flags"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	resolveFlags := true
	if body.ResolveFlags != nil {
		resolveFlags = *body.ResolveFlags
	}
	note := strings.TrimSpace(body.Note)
	if note == "" {
		note = body.Resolution
	}
	actor := actorFromRequest(r, "operator")
	finding, flags, err := s.quality.ResolveFinding(r.Context(), r.PathValue("id"), body.FixVersionID, body.Status, note, resolveFlags, actor)
	if err != nil {
		writeQualityError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"finding": finding, "finding_id": finding["id"],
		"resolved_flags": flags, "resolved_flag_count": len(flags),
	})
}
