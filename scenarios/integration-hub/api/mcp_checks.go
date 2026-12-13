package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"time"

	"github.com/vrooli/cli-core/mcpcatalog"
)

// Hub probes are owner-scoped and independent of any operator's CLI overlay.
// No connection credential or request header goes to the public server.
type mcpChecks struct {
	hub   *Hub
	probe func(context.Context, mcpcatalog.Server) (mcpcatalog.ProbeResult, error)
	slots checkSlots
}

func newMCPChecks(h *Hub) *mcpChecks {
	return &mcpChecks{hub: h, probe: mcpcatalog.ProbeHTTP}
}

func (m *mcpChecks) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	owner, err := m.hub.identity(r.Context())
	if err != nil {
		http.Error(w, "verified owner required", 401)
		return
	}
	catalog, err := mcpcatalog.Load("")
	if err != nil {
		http.Error(w, "catalog unavailable", 503)
		return
	}
	path := filepath.Join(filepath.Dir(m.hub.store.path), "mcp", fmt.Sprintf("%x", sha256.Sum256([]byte(owner))), "servers.json")
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		var body struct {
			ID string `json:"id"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		dec.DisallowUnknownFields()
		if r.Header.Get("Content-Type") != "application/json" || dec.Decode(&body) != nil || dec.Decode(new(any)) != io.EOF {
			http.Error(w, "expected public server id", 400)
			return
		}
		server, ok := catalog.PublicToolServer(body.ID)
		if !ok {
			http.Error(w, "unsupported public server", 400)
			return
		}
		release, ok := m.slots.reserve(w, owner, server.ID)
		if !ok {
			return
		}
		defer release()
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		result, probeErr := m.probe(ctx, server)
		if r.Context().Err() != nil {
			return
		}
		if probeErr != nil {
			result = mcpcatalog.ProbeResult{}
		}
		if err := mcpcatalog.SaveProbeReceipt(path, server, result, probeErr == nil, m.hub.now()); err != nil {
			http.Error(w, "check storage unavailable", 503)
			return
		}
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "method not allowed", 405)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(catalog.PublicHealthRows(path, m.hub.now())); err != nil {
		return
	}
}
