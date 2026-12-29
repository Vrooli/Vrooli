package api

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"path/filepath"

	repocontract "github.com/vrooli/repo-contract-go"
)

// AppStatus discloses a live private UI port, never the API listener,
// executable, proof, data directory or a caller-selected URL.
type AppStatus struct {
	Running  bool   `json:"running"`
	Port     int    `json:"port"`
	Instance string `json:"instance,omitempty"`
}

type AppRequest struct {
	App      string `json:"app"`
	Path     string `json:"path,omitempty"`
	Instance string `json:"instance,omitempty"`
}

type applicationRuntime interface {
	InstalledApp(ctx context.Context, action string, req AppRequest) (AppStatus, error)
}

// Only the local application installer and Electron main process use these
// routes. Browser requests and arbitrary commands are outside this contract.
func (s *Server) handleInstalledApp(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	action := r.PathValue("action")
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if (action != "start" && action != "stop" && action != "status" && action != "window") ||
		err != nil || media != "application/json" || r.URL.RawQuery != "" || r.URL.IsAbs() ||
		len(r.Header.Values("Origin")) != 0 || len(r.Header.Values("Sec-Fetch-Site")) != 0 ||
		len(r.Header.Values("Authorization")) != 1 {
		http.Error(w, "invalid app request", http.StatusBadRequest)
		return
	}
	var req AppRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF || !repocontract.IsScenarioSlug(req.App) ||
		(req.Instance != "" && action != "stop") ||
		(req.Path != "" && (action != "start" || !filepath.IsAbs(req.Path) || filepath.Clean(req.Path) != req.Path)) {
		http.Error(w, "invalid app selection", http.StatusBadRequest)
		return
	}
	rt, ok := s.runtime.(applicationRuntime)
	if !ok {
		http.Error(w, "app runtime unavailable", http.StatusServiceUnavailable)
		return
	}
	state, err := rt.InstalledApp(r.Context(), action, req)
	if err != nil {
		http.Error(w, "app unavailable", http.StatusConflict)
		return
	}
	if action != "window" {
		state.Instance = ""
	}
	writeJSON(w, http.StatusOK, state)
}
