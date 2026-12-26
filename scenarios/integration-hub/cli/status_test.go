package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/cli-core/keycatalog"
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

func TestFailedProbeOffersRecoveryInsteadOfRepeatingTheSameProbe(t *testing.T) {
	catalog, err := mcpcatalog.Load("")
	if err != nil {
		t.Fatal(err)
	}
	server, ok := catalog.Lookup("github")
	if !ok {
		t.Fatal("missing GitHub MCP server")
	}
	failed := mcpcatalog.ProbeStatus{State: "probe_failed"}
	entry := mcpcatalog.EntryStatus{Availability: "configured_unchecked", AuthState: "host_managed_unverified"}
	got := mcpNextAction(server, mcpcatalog.EntryStatus{Availability: "configured_unchecked"}, failed, "")
	if strings.Contains(got, "vrooli mcp probe") || !strings.Contains(got, "Review server configuration and connectivity") {
		t.Fatalf("failed probe should point to recovery, got %q", got)
	}
	if mcpNextAction(server, entry, failed, "") != got {
		t.Fatal("transport failure should not prompt login")
	}
	hostAuth := mcpNextAction(server, entry, mcpcatalog.ProbeStatus{State: "access_denied"}, "")
	if !strings.Contains(hostAuth, server.Auth.NextStep) || !strings.Contains(hostAuth, "Authenticate GitHub in the selected MCP host") {
		t.Fatalf("host-managed OAuth failure should use its declared recovery step, got %q", hostAuth)
	}
	notProbed := mcpNextAction(server, entry, mcpcatalog.ProbeStatus{State: "not_probed"}, "")
	if notProbed != server.Auth.NextStep {
		t.Fatalf("unprobed host OAuth should point to sign-in, got %q", notProbed)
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
		if (err != nil) != fail || json.Unmarshal(buf.Bytes(), &report) != nil || report.Schema != 2 || strings.Contains(buf.String(), "fixture-") || strings.Contains(buf.String(), "https://") {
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
	checkedAt := "2026-12-14T15:04:05Z"
	for _, tc := range []struct {
		reason, freshness string
		attention         int
	}{
		{"provider_accepted", "fresh", 0}, {"provider_accepted", "stale", 1}, {"provider_rejected", "fresh", 1}, {"", "fresh", 1}, {"provider_stale", "fresh", 1},
	} {
		var r healthReport
		r.addConnections([]*commonv1.Connection{{Id: "research", ConnectorId: "firecrawl", ConnectorName: "Firecrawl", CredentialAuthorityRef: "private-store", AccountIdentity: "private-owner", Status: commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED, ReasonCode: tc.reason, Freshness: tc.freshness, ProviderCheckedAt: checkedAt}}, true)
		var buf bytes.Buffer
		if err := r.render(&buf, true); err != nil || r.Attention != tc.attention || r.Matched != 1 || len(r.Connections) != tc.attention || strings.Contains(buf.String(), "private-") || tc.attention == 1 && !strings.Contains(buf.String(), checkedAt) {
			t.Fatal(tc, buf.String())
		}
	}
	var report healthReport
	report.addConnections([]*commonv1.Connection{{Id: "research", ConnectorId: "firecrawl", ConnectorName: "Firecrawl", Status: commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED, ReasonCode: "provider_accepted", Freshness: "fresh", ProviderCheckedAt: checkedAt}}, false)
	var human bytes.Buffer
	if err := report.render(&human, false); err != nil || !strings.Contains(human.String(), "PROVIDER CHECKED (UTC)") || !strings.Contains(human.String(), checkedAt) {
		t.Fatalf("human status omitted provider check time: %v %s", err, human.String())
	}
}

func TestOAuthConnectionDoesNotUseAPIKeyStorageFreshness(t *testing.T) {
	var report healthReport
	report.addConnections([]*commonv1.Connection{{
		Id: "gmail-account", ConnectorId: "gmail", ConnectorName: "Gmail",
		Status: commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED, Freshness: "never",
	}}, true)
	if report.Attention != 0 || len(report.Connections) != 0 {
		t.Fatalf("Gmail connection incorrectly requires API-key freshness: %#v", report)
	}
}

func TestManagedConnectorInventoryIsHonestAndComplete(t *testing.T) {
	unknown := managedConnectorInventory("unavailable", nil, "firecrawl")
	if len(unknown) != 1 || unknown[0].ID != "firecrawl" || unknown[0].State != "unknown" || !unknown[0].ProviderCheck || unknown[0].Connections != nil {
		t.Fatalf("unexpected unavailable inventory: %#v", unknown)
	}
	all := managedConnectorInventory("available", nil, "")
	ids := map[string]bool{}
	for _, row := range all {
		ids[row.ID] = true
		if row.State != "unconfigured" || row.Next == "" || row.Connections == nil || *row.Connections != 0 {
			t.Fatalf("unconfigured connector has misleading state: %#v", row)
		}
	}
	expected := append(keycatalog.All(), keycatalog.Connector{ID: "gmail", Name: "Gmail"})
	if len(all) != len(expected) || !ids["gmail"] || !ids["firecrawl"] {
		t.Fatalf("inventory omitted managed connectors: count=%d want=%d gmail=%v firecrawl=%v", len(all), len(expected), ids["gmail"], ids["firecrawl"])
	}
	for _, row := range all {
		if row.ID == "gmail" && (row.ProviderCheck || !strings.Contains(row.ProviderCheckNote, "authorized bound operation")) {
			t.Fatalf("Gmail health limitation is missing or misleading: %#v", row)
		}
	}
	for _, connector := range expected {
		if !ids[connector.ID] {
			t.Errorf("inventory omitted catalog connector %s", connector.ID)
		}
		if connector.ID == "jina" {
			for _, row := range all {
				if row.ID == "jina" && row.ProviderCheckNote != connector.ProviderCheckNote {
					t.Errorf("Jina health limitation not propagated: %+v", row)
				}
			}
		}
	}
	configured := managedConnectorInventory("available", []*commonv1.Connection{{ConnectorId: "firecrawl", Status: commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED, Freshness: "fresh", ReasonCode: "provider_accepted"}}, "firecrawl")
	if len(configured) != 1 || configured[0].State != "configured" || configured[0].Connections == nil || *configured[0].Connections != 1 || configured[0].Next != "" {
		t.Fatalf("connected account not reflected: %#v", configured)
	}
	stale := managedConnectorInventory("available", []*commonv1.Connection{{ConnectorId: "firecrawl", Status: commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED, Freshness: "stale", ReasonCode: "provider_stale", NextAction: "Probe stored key"}}, "firecrawl")
	if len(stale) != 1 || stale[0].State != "needs_attention" || stale[0].Next != "Probe stored key" {
		t.Fatalf("stale account not surfaced: %#v", stale)
	}
	mixed := managedConnectorInventory("available", []*commonv1.Connection{
		{ConnectorId: "firecrawl", Status: commonv1.ConnectionStatus_CONNECTION_STATUS_CONNECTED, Freshness: "fresh", ReasonCode: "provider_accepted"},
		{ConnectorId: "firecrawl", Status: commonv1.ConnectionStatus_CONNECTION_STATUS_REVOKED, NextAction: "Rotate or remove"},
	}, "firecrawl")
	if len(mixed) != 1 || mixed[0].State != "needs_attention" || mixed[0].Connections == nil || *mixed[0].Connections != 2 {
		t.Fatalf("one healthy account hid another broken account: %#v", mixed)
	}
}

func TestStatusSurfacesUnreadableToolReceiptWhenToolFilterDoesNotMatch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "catalog.json")
	catalog, err := mcpcatalog.Load("")
	if err != nil {
		t.Fatal(err)
	}
	server, ok := catalog.PublicToolServer("firecrawl")
	if !ok {
		t.Fatal("missing Firecrawl public server")
	}
	at := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	session := &mcpcatalog.PublicSession{Observation: mcpcatalog.ProbeResult{ProtocolVersion: "2025-11-25"}, Tools: []mcpcatalog.PublicTool{{Name: server.ExpectedTools[0], InputSchema: json.RawMessage(`{"type":"object"}`)}}}
	if err := mcpcatalog.SavePublicDiscovery(path, server, session, at); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(filepath.Dir(path), "tool-health", "*.json"))
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	if err := os.WriteFile(files[0], []byte(`{"invalid":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var report healthReport
	err = report.inspectMCP(path, "firecrawl", "firecrawl_search", at, catalog, false)
	if err == nil || report.MCPSource != "partial" || report.Matched != 1 || len(report.Servers) != 1 || report.Servers[0].Next != "Review unreadable MCP health receipts" {
		t.Fatalf("unreadable receipt was hidden: err=%v report=%+v", err, report)
	}
}

func TestPublicRecoveryUsesInstalledHubCommands(t *testing.T) {
	catalog, err := mcpcatalog.Load("")
	if err != nil {
		t.Fatal(err)
	}
	server, ok := catalog.PublicToolServer("firecrawl")
	if !ok {
		t.Fatal("Firecrawl unavailable")
	}
	got := mcpNextAction(server, mcpcatalog.EntryStatus{}, mcpcatalog.ProbeStatus{State: "stale"}, "")
	if got != "Run integration-hub mcp tools firecrawl" {
		t.Fatal(got)
	}
}

func TestProviderRoutes(t *testing.T) {
	catalog, err := mcpcatalog.Load("")
	if err != nil {
		t.Fatal(err)
	}
	for provider, ids := range providerServers {
		if routesFor(provider) == nil {
			t.Fatal(provider)
		}
		for _, id := range ids {
			if _, ok := catalog.Lookup(id); !ok {
				t.Fatal(id)
			}
		}
	}
	for _, args := range [][]string{{"--provider", "other"}, {"--provider", "exa", "--connector", "exa"}, {"--provider", "exa", "--refresh-public"}, {"--provider", "firecrawl", "--tool", "firecrawl_search"}} {
		if _, err := parseStatusOptions(args); err == nil {
			t.Fatal(args)
		}
	}
	for _, tc := range []struct {
		filter, id string
		want       int
	}{{"--provider", "firecrawl", 3}, {"--connector", "firecrawl", 1}, {"--provider", "openrouter", 0}} {
		var buf bytes.Buffer
		err := statusCommand(context.Background(), []string{tc.filter, tc.id, "--mcp-only", "--json"}, &buf, "", time.Now)
		var report healthReport
		if err != nil || json.Unmarshal(buf.Bytes(), &report) != nil || len(report.Servers) != tc.want || report.ConnectionSource != "skipped" {
			t.Fatal(tc, err, buf.String())
		}
		if tc.filter == "--connector" {
			if report.Routes != nil {
				t.Fatal(tc)
			}
			continue
		}
		if report.Routes == nil || report.Routes.Reconcile != "treasury rail tempo-reconcile" || report.Routes.Quote != "treasury rail tempo-setup "+tc.id+" --preview" || report.Routes.Connect != "integration-hub connect "+tc.id {
			t.Fatal(report.Routes)
		}
		if tc.want == 3 && (report.Servers[1].AccountTools == 0 || report.Servers[1].Login != "integration-hub mcp login firecrawl-oauth" || report.Servers[0].Login != "") {
			t.Fatal(report.Servers)
		}
	}
}

func TestEveryBuiltinHasOneSetupRoute(t *testing.T) {
	catalog, err := mcpcatalog.Load("")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for provider := range providerServers {
		for _, route := range routesFor(provider).MCP {
			if old := seen[route.Server]; old != "" {
				t.Fatalf("duplicate assignment %s and %s", old, provider)
			}
			seen[route.Server] = provider
			if route.Action == "" {
				t.Fatal(route.Server)
			}
		}
	}
	for _, server := range catalog.Servers {
		if seen[server.ID] == "" {
			t.Errorf("missing route for %s", server.ID)
		}
	}
}

func TestRefreshHostScope(t *testing.T) {
	c, err := mcpcatalog.Load("")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "servers.json")
	calls := make(chan string, 32)
	probe := func(ctx context.Context, s mcpcatalog.Server) (mcpcatalog.ProbeResult, error) {
		calls <- s.ID
		return mcpcatalog.ProbeResult{}, errors.New("private provider details")
	}
	err = refreshHost(context.Background(), path, "github", c, time.Now, probe)
	if err == nil || strings.Contains(err.Error(), "private") || len(calls) != 1 || <-calls != "github" {
		t.Fatal(err)
	}
	for i := range c.Servers {
		if c.Servers[i].ID == "github" {
			c.Servers[i].Headers = map[string]string{"Authorization": "custom"}
		}
	}
	for _, id := range []string{"github", "firecrawl-oauth", "gsc", "deepwiki"} {
		if refreshHost(context.Background(), path, id, c, time.Now, probe) == nil || len(calls) != 0 {
			t.Fatalf("unexpected probe for %s", id)
		}
	}
	for _, arg := range []string{"--refresh-public", "--provider=firecrawl", "--tool=test"} {
		if _, err := parseStatusOptions([]string{"--refresh-host", arg}); err == nil {
			t.Fatal(arg)
		}
	}
}
