package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/cli-core/mcpcatalog"
)

// The Hub authenticates the owner and probes its own built-ins. The console
// never opens the host's private catalog or forwards an arbitrary endpoint.
func (s *Server) mcpChecksHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !webConsoleSameOrigin(w, r) {
		return
	}
	const operation = "credentials.test"
	deny := func() { writeRequestCatalogError(w, r, operation, "permission_denied", "Sign in to check MCP servers") }
	unavailable := func() {
		writeRequestCatalogError(w, r, operation, "credential_operation_failed", "MCP checks unavailable")
	}
	if !hubIdentityPresent(r) {
		deny()
		return
	}
	catalog, err := mcpcatalog.Load("")
	if err != nil || !s.hubAvailable() {
		unavailable()
		return
	}
	var body []byte
	if r.Method == http.MethodPost {
		var in struct {
			ID string `json:"id"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		dec.DisallowUnknownFields()
		invalid := func() {
			writeRequestCatalogError(w, r, operation, "invalid_argument", "Expected a supported public MCP server")
		}
		if dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF {
			invalid()
			return
		}
		if _, ok := catalog.PublicToolServer(in.ID); !ok {
			invalid()
			return
		}
		body, _ = json.Marshal(in)
	}
	req, err := http.NewRequestWithContext(r.Context(), r.Method, strings.TrimRight(s.integrationHubURL, "/")+"/api/v1/integrations/mcp-checks", bytes.NewReader(body))
	if err != nil {
		unavailable()
		return
	}
	req.Header.Set("Content-Type", "application/json")
	hubHeaders(req.Header, r)
	resp, err := hubHTTPClient(http.DefaultClient).Do(req)
	if err != nil {
		unavailable()
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		deny()
		return
	}
	if resp.StatusCode != 200 {
		unavailable()
		return
	}
	const maxBody = 64 << 10
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	var rows []mcpcatalog.PublicHealth
	if err != nil || len(raw) > maxBody || json.Unmarshal(raw, &rows) != nil || len(rows) == 0 {
		unavailable()
		return
	}
	projected, ok := projectMCPChecks(catalog, rows, time.Now())
	if !ok {
		unavailable()
		return
	}
	writeJSON(w, http.StatusOK, projected)
}

// The local catalog defines the denominator. A partial response or an older
// Hub build cannot confer a successful check on a different server definition.
func projectMCPChecks(catalog mcpcatalog.Catalog, rows []mcpcatalog.PublicHealth, now time.Time) ([]mcpcatalog.PublicHealth, bool) {
	byID := make(map[string]mcpcatalog.PublicHealth, len(rows))
	for _, row := range rows {
		if _, seen := byID[row.ID]; seen {
			return nil, false
		}
		byID[row.ID] = row
	}
	var result []mcpcatalog.PublicHealth
	for _, entry := range catalog.Servers {
		server, ok := catalog.PublicToolServer(entry.ID)
		if !ok {
			continue
		}
		item, ok := projectMCPServer(server, byID[server.ID], now)
		if !ok {
			return nil, false
		}
		delete(byID, server.ID)
		result = append(result, item)
	}
	if len(byID) > 0 {
		return nil, false
	}
	return result, true
}

func projectMCPServer(server mcpcatalog.Server, row mcpcatalog.PublicHealth, now time.Time) (mcpcatalog.PublicHealth, bool) {
	item := mcpcatalog.PublicHealth{ID: server.ID, Endpoint: server.URL, Tools: server.ExpectedTools, State: "unavailable"}
	if row.Endpoint != server.URL || len(row.Tools) != len(server.ExpectedTools) {
		return item, true
	}
	extra, missing := mcpcatalog.CompareToolNames(server.ExpectedTools, row.Tools)
	if len(extra) != 0 || len(missing) != 0 {
		return item, true
	}
	switch row.State {
	case "not_probed", "unavailable":
		item.State = row.State
	case "protocol_ok", "changed", "probe_failed", "stale":
		at, err := time.Parse(time.RFC3339, row.CheckedAt)
		if err != nil {
			return item, false
		}
		item.State = row.State
		item.CheckedAt = at.UTC().Format(time.RFC3339)
		if !mcpcatalog.ProbeIsCurrent(at, now) {
			item.State = "stale"
		}
	default:
		return item, false
	}
	return item, true
}
