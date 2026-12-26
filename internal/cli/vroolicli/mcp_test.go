package vroolicli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/cli-core/mcpcatalog"
)

func TestMCPAddRejectsOversizedDefinitionBeforeDecoding(t *testing.T) {
	path := filepath.Join(t.TempDir(), "oversized.json")
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), maxMCPDefinitionBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := parseMCPAddRequest(&bytes.Buffer{}, []string{"--file", path})
	if err == nil || err.Error() != fmt.Sprintf("server definition exceeds %d-byte limit", maxMCPDefinitionBytes) {
		t.Fatalf("oversized MCP definition error = %v", err)
	}
}

func TestFailedMCPProbeJSONOmitsPartialEvidence(t *testing.T) {
	server := mcpcatalog.Server{ID: "fixture", ExpectedTools: []string{"expected"}}
	response := mcpProbeResponse(server, mcpcatalog.ProbeResult{
		ProtocolVersion: "partial-protocol", ToolCount: 1, ToolNames: []string{"partial-tool"},
	}, errors.New("probe failed"), time.Now().UTC())
	for _, key := range []string{"protocol", "tool_count", "tool_names", "tool_surface", "unexpected_tools", "missing_tools"} {
		if _, exists := response[key]; exists {
			t.Fatalf("failed probe response included partial %q evidence: %#v", key, response)
		}
	}
	if response["state"] != "probe_failed" || response["tools_called"] != false {
		t.Fatalf("failed probe response lost outcome: %#v", response)
	}
}

func TestMCPStatusReportsUnknownHealthAndRedactsNativeConfiguration(t *testing.T) {
	catalog := mcpcatalog.Catalog{SchemaVersion: mcpcatalog.SchemaVersion, Servers: []mcpcatalog.Server{{
		ID: "fixture", Description: "fixture MCP", Transport: "http", URL: "https://example.test/mcp/raw-secret?access_token=raw-secret", Enabled: true,
		Args: []string{"--api-key=raw-secret"}, Env: map[string]string{"API_TOKEN": "raw-secret"}, Headers: map[string]string{"Authorization": "Bearer raw-secret"},
	}}}
	native := []nativeMCPEntry{
		{Harness: "codex", ID: "private-server-name", Enabled: boolPointer(true), CatalogMatch: boolPointer(false)},
		{Harness: "claude", ID: "catalog-server", Enabled: nil, CatalogMatch: boolPointer(true), Drift: nil},
		{Harness: "codex", ID: "fixture", Enabled: boolPointer(true), CatalogMatch: boolPointer(true), CatalogEligible: boolPointer(false), Drift: boolPointer(false)},
	}

	var human bytes.Buffer
	if err := (&App{}).printMCPStatus(&human, catalog, nil, native, nil, nil, nil, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(human.String(), "configured_unchecked") || !strings.Contains(human.String(), "health=not_probed") || !strings.Contains(human.String(), "private-server-name") || !strings.Contains(human.String(), "catalog-server") {
		t.Fatalf("status omits availability/health/client inventory: %s", human.String())
	}
	if !strings.Contains(human.String(), "enabled in native client config independently of Vrooli per-run selection") || !strings.Contains(human.String(), "catalog selection is disabled; this does not disable the native client entry") {
		t.Fatalf("status failed to surface a native config outside selection policy: %s", human.String())
	}
	if !strings.Contains(human.String(), "note: this native server is unmanaged by the shared catalog") || strings.Contains(human.String(), "migrate this server into the shared catalog or disable it") {
		t.Fatalf("status gave an unsafe recommendation for native MCP entries: %s", human.String())
	}

	var encoded bytes.Buffer
	if err := (&App{}).printMCPStatus(&encoded, catalog, nil, native, nil, nil, nil, true); err != nil {
		t.Fatal(err)
	}
	var response map[string]any
	if err := json.Unmarshal(encoded.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response["schema_version"] != float64(mcpInventorySchemaVersion) {
		t.Fatalf("inventory JSON schema version = %#v, want %d", response["schema_version"], mcpInventorySchemaVersion)
	}
	if strings.Contains(encoded.String(), "raw-secret") {
		t.Fatalf("MCP status leaked a configured value: %s", encoded.String())
	}
	rows, ok := response["native_config"].([]any)
	if !ok || len(rows) != 3 {
		t.Fatalf("native inventory missing: %s", encoded.String())
	}
	row, ok := rows[0].(map[string]any)
	if !ok || row["id"] != "private-server-name" || row["enabled"] != true || row["catalog_match"] != false {
		t.Fatalf("native inventory should expose only name/status fields: %#v", rows)
	}
	if _, exists := row["managed"]; exists {
		t.Fatalf("native inventory must not claim that the native config is Vrooli-managed: %#v", row)
	}
	for _, forbidden := range []string{"transport", "command", "args", "env", "url", "headers"} {
		if _, exists := row[forbidden]; exists {
			t.Fatalf("native inventory exposed config field %q: %#v", forbidden, row)
		}
	}
}

func TestMCPUpdateCheckRemovesStaleAttentionWhenPinIsCurrent(t *testing.T) {
	catalog := mcpcatalog.Catalog{SchemaVersion: mcpcatalog.SchemaVersion, Servers: []mcpcatalog.Server{{
		ID: "fixture", Description: "fixture MCP", Transport: "http", URL: "https://example.test/mcp", Enabled: true,
		Package: "fixture-mcp", Version: "1.0.0", UpdateSource: "npm",
	}}}
	updates := map[string]mcpcatalog.UpdateResult{
		"fixture": {ID: "fixture", Pinned: "1.0.0", Latest: "1.0.0", State: "current"},
	}
	var human bytes.Buffer
	if err := (&App{}).printMCPStatus(&human, catalog, nil, nil, nil, updates, nil, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(human.String(), "latest: 1.0.0 (current)") || strings.Contains(human.String(), "Check whether a newer package version is available") {
		t.Fatalf("current update check should clear stale update attention: %s", human.String())
	}

	var encoded bytes.Buffer
	if err := (&App{}).printMCPStatus(&encoded, catalog, nil, nil, nil, updates, nil, true); err != nil {
		t.Fatal(err)
	}
	var response struct {
		Servers []mcpcatalog.EntryStatus `json:"servers"`
	}
	if err := json.Unmarshal(encoded.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Servers) != 1 || response.Servers[0].UpdateState != "current" || len(response.Servers[0].Attention) != 0 {
		t.Fatalf("JSON inventory retained stale update attention: %+v", response.Servers)
	}
}

func TestMCPStatusSurfacesSavedProtocolProbeWithoutCallingItHealth(t *testing.T) {
	catalog := mcpcatalog.Catalog{SchemaVersion: mcpcatalog.SchemaVersion, Servers: []mcpcatalog.Server{{
		ID: "fixture", Description: "fixture MCP", Transport: "stdio", Command: "fixture-mcp", Enabled: true,
		ExpectedTools: []string{"read_report", "list_sites"},
	}}}
	probes := map[string]mcpcatalog.ProbeStatus{
		"fixture": {State: "protocol_ok", Protocol: "2025-11-25", ToolCount: 3, ToolSurface: "differs_from_expected", UnexpectedTools: []string{"delete_site"}, MissingTools: []string{"list_sites"}},
	}
	var encoded bytes.Buffer
	if err := (&App{}).printMCPStatus(&encoded, catalog, nil, nil, nil, nil, probes, true); err != nil {
		t.Fatal(err)
	}
	var response struct {
		Servers []mcpcatalog.EntryStatus `json:"servers"`
	}
	if err := json.Unmarshal(encoded.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Servers) != 1 {
		t.Fatalf("expected one MCP status: %s", encoded.String())
	}
	status := response.Servers[0]
	if status.ProbeState != "protocol_ok" || status.ProbeProtocol != "2025-11-25" || status.ProbeToolCount == nil || *status.ProbeToolCount != 3 || status.Health != "not_probed" || status.ProbeToolSurface != "differs_from_expected" {
		t.Fatalf("protocol result was lost or mislabeled as provider health: %+v", status)
	}
	attentionHasToolDiff := false
	for _, item := range status.Attention {
		attentionHasToolDiff = attentionHasToolDiff || strings.Contains(item, "tool surface differs")
	}
	if !attentionHasToolDiff {
		t.Fatalf("tool surface drift was not raised as attention: %+v", status.Attention)
	}
	var human bytes.Buffer
	if err := (&App{}).printMCPStatus(&human, catalog, nil, nil, nil, nil, probes, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(human.String(), "unexpected tools: delete_site") || !strings.Contains(human.String(), "missing expected tools: list_sites") {
		t.Fatalf("human inventory did not identify tool surface drift: %s", human.String())
	}
}

func TestMCPStaleProbeAttentionNamesRefreshCommand(t *testing.T) {
	catalog := mcpcatalog.Catalog{SchemaVersion: mcpcatalog.SchemaVersion, Servers: []mcpcatalog.Server{{
		ID: "fixture", Description: "fixture MCP", Transport: "stdio", Command: "fixture-mcp", Enabled: true,
	}}}
	probes := map[string]mcpcatalog.ProbeStatus{"fixture": {State: "stale_config"}}
	var encoded bytes.Buffer
	if err := (&App{}).printMCPStatus(&encoded, catalog, nil, nil, nil, nil, probes, true); err != nil {
		t.Fatal(err)
	}
	var response struct {
		Servers []mcpcatalog.EntryStatus `json:"servers"`
	}
	if err := json.Unmarshal(encoded.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Servers) != 1 || len(response.Servers[0].Attention) == 0 || !strings.Contains(strings.Join(response.Servers[0].Attention, " "), "vrooli mcp probe fixture") {
		t.Fatalf("stale probe evidence lacks its next command: %s", encoded.String())
	}
}

func TestLocalCodingHarnessStatusUsesSharedHarnessCapabilities(t *testing.T) {
	available := map[string]bool{"claude": true, "codex": true, "opencode": true}
	statuses := localCodingHarnessStatus(func(name string) (string, error) {
		if available[name] {
			return "/fixture/" + name, nil
		}
		return "", os.ErrNotExist
	})
	byID := map[string]codingHarnessMCPStatus{}
	for _, status := range statuses {
		byID[status.ID] = status
	}
	if len(byID) < 5 {
		t.Fatalf("status omitted coding harnesses: %+v", statuses)
	}
	if status := byID["claude"]; !status.BinaryAvailable || !status.MCPSupported || status.RunSelection != "strict" {
		t.Fatalf("Claude capability = %+v", status)
	}
	if status := byID["codex"]; !status.BinaryAvailable || !status.MCPSupported || status.RunSelection != "managed" {
		t.Fatalf("Codex capability = %+v", status)
	}
	if status := byID["grok"]; status.BinaryAvailable || !status.MCPSupported || status.RunSelection != "unsupported" {
		t.Fatalf("unavailable MCP-capable harness status = %+v", status)
	}
}

func TestMCPEnableDisableAndAddUsePrivateSharedOverlay(t *testing.T) {
	configRoot := filepath.Join(t.TempDir(), "config")
	t.Setenv("XDG_CONFIG_HOME", configRoot)
	var stdout bytes.Buffer
	ctx := &AppContext{Stdout: &stdout, Stderr: &bytes.Buffer{}, app: New(Config{})}

	if err := ctx.app.runMCPCommand(ctx, []string{"disable", "gsc"}); err != nil {
		t.Fatalf("disable gsc: %v", err)
	}
	path, err := mcpcatalog.DefaultConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := mcpcatalog.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	gsc, _ := catalog.Lookup("gsc")
	if gsc.Enabled {
		t.Fatal("disabled GSC remained eligible for explicit run selection")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("catalog overlay permissions are not private: %o", info.Mode().Perm())
	}

	if err := ctx.app.runMCPCommand(ctx, []string{"enable", "gsc"}); err != nil {
		t.Fatalf("enable gsc: %v", err)
	}
	catalog, err = mcpcatalog.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	gsc, _ = catalog.Lookup("gsc")
	if !gsc.Enabled {
		t.Fatal("enabled GSC is not eligible for explicit run selection")
	}

	definition := mcpcatalog.Server{ID: "fixture", Description: "local fixture", Transport: "stdio", Command: "fixture-mcp", Enabled: true, ReadOnly: true}
	data, err := json.Marshal(definition)
	if err != nil {
		t.Fatal(err)
	}
	definitionFile := filepath.Join(t.TempDir(), "fixture.json")
	if err := os.WriteFile(definitionFile, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ctx.app.runMCPCommand(ctx, []string{"add", "--file", definitionFile}); err != nil {
		t.Fatalf("add fixture: %v", err)
	}
	catalog, err = mcpcatalog.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if server, ok := catalog.Lookup("fixture"); !ok || server.Command != "fixture-mcp" {
		t.Fatalf("added server not found in shared catalog: %+v, %v", server, ok)
	}
}

func TestMCPRemoveDeletesOnlyCustomCatalogEntries(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, ".config"))
	path, err := mcpcatalog.DefaultConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := mcpcatalog.Load("")
	if err != nil {
		t.Fatal(err)
	}
	catalog.Servers = append(catalog.Servers, mcpcatalog.Server{
		ID: "fixture", Description: "fixture MCP", Transport: "stdio", Command: "/bin/true", Enabled: true,
	})
	if err := mcpcatalog.SaveOverlay(path, catalog); err != nil {
		t.Fatal(err)
	}
	var stdout bytes.Buffer
	ctx := &AppContext{Stdout: &stdout, Stderr: &bytes.Buffer{}, app: New(Config{})}
	if err := ctx.app.runMCPCommand(ctx, []string{"remove", "fixture"}); err != nil {
		t.Fatalf("remove custom MCP: %v", err)
	}
	remaining, err := mcpcatalog.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := remaining.Lookup("fixture"); ok {
		t.Fatal("custom MCP remained in shared catalog")
	}
	if _, ok := remaining.Lookup("gsc"); !ok {
		t.Fatal("removing custom MCP removed the built-in GSC entry")
	}
	if !strings.Contains(stdout.String(), "native client configuration was not changed") {
		t.Fatalf("remove did not explain that native configurations are separate: %s", stdout.String())
	}
	if err := ctx.app.runMCPCommand(ctx, []string{"remove", "gsc"}); err == nil || !strings.Contains(err.Error(), "built-in MCP server") {
		t.Fatalf("built-in removal should be rejected with guidance, got %v", err)
	}
}

func TestMCPShowRedactsConfiguredValues(t *testing.T) {
	catalog := mcpcatalog.Catalog{SchemaVersion: mcpcatalog.SchemaVersion, Servers: []mcpcatalog.Server{{
		ID: "fixture", Description: "fixture MCP", Transport: "stdio", Command: "fixture-mcp", Args: []string{"--token", "raw-secret"}, Env: map[string]string{"MCP_TOKEN": "raw-secret"},
	}}}
	var output bytes.Buffer
	if err := (&App{}).showMCP(&output, catalog, []string{"fixture"}, true); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output.String(), "raw-secret") || !strings.Contains(output.String(), "redacted") {
		t.Fatalf("MCP show did not redact configured values: %s", output.String())
	}
}

func TestMCPProbeAccountsForExcludedTools(t *testing.T) {
	c, err := mcpcatalog.Load("")
	if err != nil {
		t.Fatal(err)
	}
	s, ok := c.PublicToolServer("huggingface-hub")
	if !ok {
		t.Fatal("missing public server")
	}
	result := mcpcatalog.ProbeResult{ProtocolVersion: "2025-03-26", ToolNames: []string{"hf_whoami", "hf_fs", "hub_repo_details"}}
	if probeToolSurface(s, result) != "matches_expected" {
		t.Fatal("excluded tools reported as drift")
	}
	result.ToolNames = append(result.ToolNames, "new_action")
	if probeToolSurface(s, result) != "differs_from_expected" {
		t.Fatal("new tool went undetected")
	}
}
