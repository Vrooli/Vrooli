package api

import "net/http"

type connectorRuntime interface{ ConnectorPort(bool) (int, error) }

// This route is behind the same runtime bearer check as scenario discovery.
// A read only reports readiness. No URL, command or credential is accepted.
func (s *Server) handleConnector(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	if r.URL.RawQuery != "" || r.ContentLength != 0 || r.Header.Get("Origin") != "" {
		http.Error(w, "invalid runtime request", 400)
		return
	}
	source, ok := s.runtime.(connectorRuntime)
	if !ok {
		http.Error(w, "connector unavailable", 503)
		return
	}
	port, err := source.ConnectorPort(r.Method == http.MethodPost)
	if err != nil {
		http.Error(w, "connector unavailable", 503)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"port": port})
}
