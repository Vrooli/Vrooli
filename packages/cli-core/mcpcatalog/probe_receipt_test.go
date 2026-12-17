package mcpcatalog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProbeReceiptIsPrivateAndBoundToDefinitionDigest(t *testing.T) {
	root := t.TempDir()
	catalogPath := filepath.Join(root, "servers.json")
	server := Server{
		ID: "fixture", Description: "fixture MCP", Transport: "stdio", Command: "/private/fixture-mcp",
		Args: []string{"--token", "${MCP_TOKEN}"}, Env: map[string]string{"MCP_TOKEN": "${MCP_TOKEN}"}, Enabled: true,
	}
	now := time.Date(2026, 12, 11, 15, 30, 0, 0, time.UTC)
	if err := SaveProbeReceipt(catalogPath, server, ProbeResult{ProtocolVersion: "2025-11-25", ToolCount: 3, ToolNames: []string{"one", "two", "three"}}, true, now); err != nil {
		t.Fatal(err)
	}
	path, err := probeReceiptPath(catalogPath, server.ID)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("probe directory is not private: %o", info.Mode().Perm())
	}
	info, err = os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("probe receipt is not private: %o", info.Mode().Perm())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"/private/fixture-mcp", "--token", "MCP_TOKEN", "${MCP_TOKEN}"} {
		if strings.Contains(string(data), forbidden) {
			t.Fatalf("probe receipt leaked configuration %q: %s", forbidden, data)
		}
	}
	status, err := LoadProbeStatus(catalogPath, server, now)
	if err != nil || status.State != "protocol_ok" || status.Protocol != "2025-11-25" || status.ToolCount != 3 {
		t.Fatalf("fresh receipt did not load: status=%+v err=%v", status, err)
	}

	changed := server
	changed.Version = "1.2.3"
	status, err = LoadProbeStatus(catalogPath, changed, now)
	if err != nil || status.State != "stale_config" {
		t.Fatalf("changed definition should invalidate receipt: status=%+v err=%v", status, err)
	}
	status, err = LoadProbeStatus(catalogPath, server, now.Add(ProbeFreshness+time.Second))
	if err != nil || status.State != "stale" {
		t.Fatalf("old receipt should be stale: status=%+v err=%v", status, err)
	}
}

func TestFailedProbeReceiptIsDurable(t *testing.T) {
	catalogPath := filepath.Join(t.TempDir(), "servers.json")
	server := Server{ID: "fixture", Description: "fixture MCP", Transport: "stdio", Command: "fixture", Enabled: true}
	now := time.Now().UTC()
	if err := SaveProbeReceipt(catalogPath, server, ProbeResult{ProtocolVersion: "partial-private", ToolCount: 1, ToolNames: []string{"partial-tool"}}, false, now); err != nil {
		t.Fatal(err)
	}
	status, err := LoadProbeStatus(catalogPath, server, now)
	if err != nil || status.State != "probe_failed" || status.Protocol != "" || status.ToolCount != 0 || status.ToolSurface != "" || len(status.UnexpectedTools)+len(status.MissingTools) != 0 {
		t.Fatalf("failed probe outcome was not retained: status=%+v err=%v", status, err)
	}
}

func TestProbeReceiptReportsToolSurfaceDriftAgainstCatalogExpectation(t *testing.T) {
	catalogPath := filepath.Join(t.TempDir(), "servers.json")
	server := Server{
		ID: "fixture", Description: "fixture MCP", Transport: "stdio", Command: "fixture", Enabled: true,
		ExpectedTools: []string{"read_report", "list_sites"},
	}
	now := time.Now().UTC()
	result := ProbeResult{ProtocolVersion: "2025-11-25", ToolCount: 2, ToolNames: []string{"read_report", "delete_site"}}
	if err := SaveProbeReceipt(catalogPath, server, result, true, now); err != nil {
		t.Fatal(err)
	}
	status, err := LoadProbeStatus(catalogPath, server, now)
	if err != nil || status.ToolSurface != "differs_from_expected" {
		t.Fatalf("tool surface drift was not retained: status=%+v err=%v", status, err)
	}
	if strings.Join(status.UnexpectedTools, ",") != "delete_site" || strings.Join(status.MissingTools, ",") != "list_sites" {
		t.Fatalf("unexpected tool diff: %+v", status)
	}
}

func TestPreviousProbeReceiptVersionLoadsWithoutToolSurfaceEvidence(t *testing.T) {
	catalogPath := filepath.Join(t.TempDir(), "servers.json")
	server := Server{ID: "fixture", Description: "fixture MCP", Transport: "stdio", Command: "fixture"}
	hash, err := Digest([]Server{server})
	if err != nil {
		t.Fatal(err)
	}
	receipt := ProbeReceipt{
		SchemaVersion: ProbeReceiptPreviousVersion, ServerID: server.ID, DefinitionHash: hash,
		ObservedAt: time.Now().UTC(), State: "protocol_ok", Protocol: "2025-11-25", ToolCount: 1,
	}
	path, err := probeReceiptPath(catalogPath, server.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := savePrivateJSON(path, receipt); err != nil {
		t.Fatal(err)
	}
	status, err := LoadProbeStatus(catalogPath, server, time.Now().UTC())
	if err != nil || status.State != "protocol_ok" || status.ToolSurface != "" {
		t.Fatalf("previous receipt did not load as protocol-only evidence: status=%+v err=%v", status, err)
	}
}

func TestProbeReceiptRejectsStateAndEvidenceMismatches(t *testing.T) {
	base := ProbeReceipt{
		SchemaVersion: ProbeReceiptSchemaVersion, ServerID: "fixture", DefinitionHash: strings.Repeat("a", 64),
		ObservedAt: time.Now().UTC(), State: "protocol_ok", Protocol: "2025-11-25", ToolCount: 1,
		ToolSurface: "matches_expected",
	}
	for _, tc := range []struct {
		name   string
		mutate func(*ProbeReceipt)
	}{
		{"success missing protocol", func(r *ProbeReceipt) { r.Protocol = "" }},
		{"failed with protocol evidence", func(r *ProbeReceipt) { r.State = "probe_failed" }},
		{"matching surface with differences", func(r *ProbeReceipt) { r.UnexpectedTools = []string{"extra"} }},
		{"changed surface without differences", func(r *ProbeReceipt) { r.ToolSurface = "differs_from_expected" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			receipt := base
			tc.mutate(&receipt)
			if err := validateProbeReceipt(receipt); err == nil {
				t.Fatalf("accepted inconsistent receipt: %+v", receipt)
			}
		})
	}
}

func TestLoadProbeStatusRejectsFailedReceiptWithSuccessEvidence(t *testing.T) {
	catalogPath := filepath.Join(t.TempDir(), "servers.json")
	server := Server{ID: "fixture", Description: "fixture MCP", Transport: "stdio", Command: "fixture", Enabled: true}
	now := time.Now().UTC()
	if err := SaveProbeReceipt(catalogPath, server, ProbeResult{ProtocolVersion: "2025-11-25", ToolCount: 1, ToolNames: []string{"partial-tool"}}, false, now); err != nil {
		t.Fatal(err)
	}
	path, err := probeReceiptPath(catalogPath, server.ID)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var receipt ProbeReceipt
	if err := decodeStrict(data, &receipt); err != nil {
		t.Fatal(err)
	}
	receipt.Protocol = "2025-11-25"
	if err := savePrivateJSON(path, receipt); err != nil {
		t.Fatal(err)
	}
	status, err := LoadProbeStatus(catalogPath, server, now)
	if err == nil || status.State != "invalid_receipt" {
		t.Fatalf("inconsistent failed receipt was trusted: status=%+v err=%v", status, err)
	}
}

func TestAccessDeniedReceipt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "catalog.json")
	now := time.Now()
	server := Server{ID: "test", Transport: "http", URL: "https://example.org/mcp"}
	partial := ProbeResult{ProtocolVersion: "untrusted", ToolNames: []string{"partial"}, ToolCount: 1}
	if err := SaveProbeOutcome(path, server, partial, errProbeHTTPAuth, now); err != nil {
		t.Fatal(err)
	}
	status, err := LoadProbeStatus(path, server, now)
	if err != nil || status.State != "access_denied" || status.Protocol != "" || status.ToolCount != 0 {
		t.Fatal(status, err)
	}
	status, err = LoadProbeStatus(path, server, now.Add(25*time.Hour))
	if err != nil || status.State != "stale" {
		t.Fatal(status, err)
	}
}
