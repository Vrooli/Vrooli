package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/api-core/storage"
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
		http.Error(w, "verified owner required", http.StatusUnauthorized)
		return
	}
	catalog, err := mcpcatalog.Load("")
	if err != nil {
		http.Error(w, "catalog unavailable", http.StatusServiceUnavailable)
		return
	}
	rootDir := filepath.Dir(m.hub.store.path)
	if m.hub.store.fileRoots != nil {
		rootDir, err = m.hub.store.fileRoots.PickRequired(r.Context(), storage.ClassData)
		if err != nil {
			http.Error(w, "check storage unavailable", http.StatusServiceUnavailable)
			return
		}
	}
	path := filepath.Join(rootDir, "mcp", fmt.Sprintf("%x", sha256.Sum256([]byte(owner))), "servers.json")
	if r.Method == http.MethodGet {
		writeMCPHealth(w, catalog, path, m.hub.now())
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if !m.probePublicServer(w, r, owner, catalog, path) {
		return
	}
	writeMCPHealthRows(w, catalog, path, m.hub.now())
}

func decodeMCPCheckRequest(w http.ResponseWriter, r *http.Request) (string, bool) {
	var body struct {
		ID string `json:"id"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	dec.DisallowUnknownFields()
	contentType, _, contentTypeErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if contentTypeErr != nil || !strings.EqualFold(contentType, "application/json") || dec.Decode(&body) != nil || dec.Decode(new(any)) != io.EOF {
		return "", false
	}
	return body.ID, true
}

func (m *mcpChecks) probePublicServer(w http.ResponseWriter, r *http.Request, owner string, catalog mcpcatalog.Catalog, path string) bool {
	id, ok := decodeMCPCheckRequest(w, r)
	if !ok {
		http.Error(w, "expected public server id", http.StatusBadRequest)
		return false
	}
	server, ok := catalog.PublicToolServer(id)
	if !ok {
		http.Error(w, "unsupported public server", http.StatusBadRequest)
		return false
	}
	release, ok := m.slots.reserve(w, owner, server.ID)
	if !ok {
		return false
	}
	defer release()
	return m.probeAndSave(w, r, path, server)
}

func (m *mcpChecks) probeAndSave(w http.ResponseWriter, r *http.Request, path string, server mcpcatalog.Server) bool {
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	result, probeErr := m.probe(ctx, server)
	if r.Context().Err() != nil {
		return false
	}
	if probeErr != nil {
		result = mcpcatalog.ProbeResult{}
	}
	if err := mcpcatalog.SaveProbeReceipt(path, server, result, probeErr == nil, m.hub.now()); err != nil {
		http.Error(w, "check storage unavailable", http.StatusServiceUnavailable)
		return false
	}
	if m.hub.store.fileRoots != nil {
		m.hub.store.fileRoots.RecordWrite(r.Context())
	}
	return true
}

func writeMCPHealth(w http.ResponseWriter, catalog mcpcatalog.Catalog, path string, now time.Time) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(catalog.PublicHealthSnapshot(path, now))
}

func writeMCPHealthRows(w http.ResponseWriter, catalog mcpcatalog.Catalog, path string, now time.Time) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(catalog.PublicHealthRows(path, now))
}
