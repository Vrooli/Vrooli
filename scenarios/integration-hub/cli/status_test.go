package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/cli-core/mcpcatalog"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"github.com/vrooli/vrooli/scenarios/integration-hub/cli/internal/testutil"
)

func TestOfflineStatus(t *testing.T) {
	// [REQ:INTEGRATION-HUB-P0-004]
	var buf bytes.Buffer
	path := filepath.Join(t.TempDir(), "catalog.json")
	now := time.Unix(1700000000, 0)
	catalog, err := mcpcatalog.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	s, ok := catalog.Lookup("firecrawl")
	if !ok {
		t.Fatal("missing Firecrawl")
	}
	if err := mcpcatalog.SaveProbeReceipt(path, s, mcpcatalog.ProbeResult{ProtocolVersion: "2025-11-25", ToolNames: []string{"firecrawl_search"}, ToolCount: 1}, true, now); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		at   time.Time
		want string
	}{{now, "(changed)"}, {now.Add(25 * time.Hour), "stale"}} {
		buf.Reset()
		var report healthReport
		if err := report.inspectMCP(path, "firecrawl", "", test.at, catalog, false); err != nil {
			t.Fatal(err)
		}
		if err := report.render(&buf, false); err != nil || !strings.Contains(buf.String(), test.want) || strings.Contains(buf.String(), "deepwiki") {
			t.Fatalf("%s: %v", buf.String(), err)
		}
	}
	buf.Reset()
	var report healthReport
	report.addConnections([]*commonv1.Connection{{Id: "test", ConnectorName: "Firecrawl", CredentialAuthorityRef: "private", AccountIdentity: "private", Status: commonv1.ConnectionStatus_CONNECTION_STATUS_REVOKED}}, false)
	if err := report.render(&buf, false); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "private") || !strings.Contains(buf.String(), "revoked") {
		t.Fatal(buf.String())
	}
}

func TestRefreshPublic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "catalog.json")
	local, err := mcpcatalog.Load("")
	if err != nil {
		t.Fatal(err)
	}
	for i, s := range local.Servers {
		switch s.ID {
		case "firecrawl", "exa", "gsc":
		case "deepwiki":
			local.Servers[i].URL = "https://example.org"
		default:
			local.Servers[i].Enabled = false
		}
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	err = refreshPublic(t.Context(), path, "", local, func() time.Time { return now }, func(ctx context.Context, id string) (*mcpcatalog.PublicSession, error) {
		if _, ok := ctx.Deadline(); !ok {
			t.Error("no probe timeout")
		}
		switch id {
		case "firecrawl":
			return &mcpcatalog.PublicSession{Observation: mcpcatalog.ProbeResult{ProtocolVersion: "2025-11-25", ToolCount: 1, ToolNames: []string{"firecrawl_search"}}}, nil
		case "exa":
			return nil, errors.New("private detail")
		default:
			t.Errorf("unexpected target %q", id)
			return nil, nil
		}
	})
	if err == nil || !strings.Contains(err.Error(), "exa") || strings.Contains(err.Error(), "private detail") {
		t.Fatalf("unexpected batch result %v", err)
	}
	for id, want := range map[string]string{"firecrawl": "protocol_ok", "exa": "probe_failed"} {
		server, _ := local.Lookup(id)
		got, err := mcpcatalog.LoadProbeStatus(path, server, now)
		if err != nil || got.State != want || !got.ObservedAt.Equal(now) {
			t.Errorf("%s: %v %v", id, got, err)
		}
	}
	if err := refreshPublic(t.Context(), path, "deepwiki", local, time.Now, nil); err == nil {
		t.Fatal("accepted local override")
	}
}

func TestStatusCommand(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path, err := mcpcatalog.DefaultConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := mcpcatalog.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := catalog.Lookup("firecrawl")
	now := time.Unix(1700000000, 0)
	clock := func() time.Time { return now }
	check := func(fail bool, args ...string) healthReport {
		t.Helper()
		var buf bytes.Buffer
		err := statusCommand(t.Context(), append([]string{"--json", "--check"}, args...), &buf, "fixture-assertion", clock)
		var report healthReport
		if (err != nil) != fail || json.Unmarshal(buf.Bytes(), &report) != nil || report.Schema != 1 || strings.Contains(buf.String(), "fixture-") || strings.Contains(buf.String(), "https://") {
			t.Fatalf("invalid status result %v %s", err, buf.String())
		}
		return report
	}
	missing := check(true, "--mcp-only", "--connector", "unknown")
	if missing.Matched != 0 || missing.ConnectionSource != "skipped" {
		t.Fatal(missing)
	}
	initial := check(true, "--mcp-only", "--connector", "firecrawl", "--attention")
	if initial.Attention != 1 || initial.Servers[0].State != "not_probed" {
		t.Fatal(initial)
	}
	if err := mcpcatalog.SaveProbeReceipt(path, s, mcpcatalog.ProbeResult{ProtocolVersion: "2025-11-25", ToolCount: len(s.ExpectedTools), ToolNames: s.ExpectedTools}, true, now); err != nil {
		t.Fatal(err)
	}
	never := check(true, "--connector", "firecrawl", "--tool", "firecrawl_search")
	if never.ConnectionSource != "skipped" || never.Attention != 1 || len(never.Servers) != 1 || len(never.Servers[0].Calls) != 1 || never.Servers[0].Calls[0].State != "not_called" {
		t.Fatal(never)
	}
	unknown := check(true, "--connector", "firecrawl", "--tool", "no_such_tool")
	if unknown.Matched != 0 {
		t.Fatal(unknown)
	}
	clean := check(false, "--mcp-only", "--connector", "firecrawl", "--attention")
	if clean.Attention != 0 || clean.Matched != 1 || len(clean.Servers) != 0 {
		t.Fatal(clean)
	}
	server := testutil.Server(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "fixture-private", 503)
	}))
	t.Setenv("INTEGRATION_HUB_API_BASE", server.URL)
	partial := check(true, "--connector", "firecrawl")
	if partial.ConnectionSource != "unavailable" || partial.MCPSource != "available" || len(partial.Servers) != 1 || partial.Servers[0].ToolCount == nil {
		t.Fatal(partial)
	}
	now = now.Add(25 * time.Hour)
	stale := check(true, "--mcp-only", "--connector", "firecrawl")
	if stale.Attention != 1 || stale.Servers[0].State != "stale" {
		t.Fatal(stale)
	}
	if err := statusCommand(t.Context(), []string{"--mcp-only", "--connections-only"}, &bytes.Buffer{}, "", clock); err == nil {
		t.Fatal("conflicting filters accepted")
	}
}

func TestStatusSeparatesStorageFromProvider(t *testing.T) {
	for _, tc := range []struct {
		reason, freshness string
		attention         int
	}{
		{"provider_accepted", "fresh", 0}, {"provider_accepted", "stale", 1}, {"provider_rejected", "fresh", 1}, {"", "fresh", 1}, {"provider_stale", "fresh", 1},
	} {
		var r healthReport
		r.addConnections([]*commonv1.Connection{{Id: "research", ConnectorId: "firecrawl", ConnectorName: "Firecrawl", CredentialAuthorityRef: "private-store", AccountIdentity: "private-owner", Status: commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED, ReasonCode: tc.reason, Freshness: tc.freshness}}, true)
		var buf bytes.Buffer
		if err := r.render(&buf, true); err != nil || r.Attention != tc.attention || r.Matched != 1 || len(r.Connections) != tc.attention || strings.Contains(buf.String(), "private-") {
			t.Fatal(tc, buf.String())
		}
	}
}
