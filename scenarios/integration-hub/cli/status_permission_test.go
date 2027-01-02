package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/cli-core/mcpcatalog"
)

func TestStatusPermissionDeniedPreservesLocalMCPAndUnknownOwnerState(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if _, err := mcpcatalog.Load(""); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"code":"permission_denied","message":"owner grant required"}`))
	}))
	defer server.Close()
	t.Setenv("INTEGRATION_HUB_API_BASE", server.URL)

	var output bytes.Buffer
	err := statusCommand(context.Background(), []string{"--json", "--connector", "firecrawl"}, &output, "fixture-owner-assertion", func() time.Time { return time.Now().UTC() })
	if err == nil || !strings.Contains(err.Error(), "permission_denied") || !strings.Contains(err.Error(), "verified owner session") {
		t.Fatalf("expected explicit owner permission error, got %v", err)
	}
	var report healthReport
	if err := json.Unmarshal(output.Bytes(), &report); err != nil {
		t.Fatalf("decode partial report: %v", err)
	}
	if report.Schema != 2 || report.ConnectionSource != "unavailable" || report.ConnectionError != "permission_denied" || report.ConnectionNext != "use a verified owner session to inspect saved connections" || report.MCPSource != "available" || len(report.Servers) != 1 || report.Servers[0].ID != "firecrawl" {
		t.Fatalf("permission denial lost independent MCP status: %#v", report)
	}
	if len(report.Managed) != 1 || report.Managed[0].State != "unknown" || report.Managed[0].Connections != nil || report.Managed[0].Next != "Check owner connection access" {
		t.Fatalf("inaccessible owner connection was represented as known: %#v", report.Managed)
	}
	if !strings.Contains(output.String(), `"connections":null`) {
		t.Fatal("permission-denied response encoded an unknown connection count as a number")
	}
	if strings.Contains(output.String(), "fixture-owner-assertion") || strings.Contains(output.String(), "owner grant required") {
		t.Fatal("status report leaked identity assertion or upstream error detail")
	}
}

func TestManagedConnectionCountRendersUnknownSeparately(t *testing.T) {
	if got := managedConnectionCount(nil); got != "—" {
		t.Fatalf("unknown connection count rendered as %q", got)
	}
	zero := 0
	if got := managedConnectionCount(&zero); got != "0" {
		t.Fatalf("known empty connection count rendered as %q", got)
	}
}

func TestStatusLoginRequiresDesktopAndKeepsLocalReport(t *testing.T) {
	old := agentConnect
	t.Cleanup(func() { agentConnect = old })
	agentConnect = func() bool { return true }
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if _, err := mcpcatalog.Load(""); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err := statusCommand(context.Background(), []string{"--login", "--json", "--connector", "firecrawl"}, &out, "private.fixture.token", time.Now)
	var report healthReport
	if err == nil || err.Error() != statusLoginHint || json.Unmarshal(out.Bytes(), &report) != nil || report.ConnectionError != "login_failed" || report.MCPSource != "available" || len(report.Servers) != 1 || strings.Contains(out.String(), "private.fixture.token") {
		t.Fatalf("unexpected login refusal %v, report %s", err, out.String())
	}
	for _, args := range [][]string{{"--login", "--mcp-only"}, {"--login", "--refresh-public"}, {"--login", "--refresh-host"}, {"--login", "--connector", "firecrawl", "--tool", "firecrawl_search"}} {
		if _, err := parseStatusOptions(args); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
}
