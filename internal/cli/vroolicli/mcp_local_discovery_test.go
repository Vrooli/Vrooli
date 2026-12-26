package vroolicli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/mcpcatalog"
)

func TestDiscoverOpenCodeMCPReadsJSONCAndEmitsNoConfigValues(t *testing.T) {
	home := t.TempDir()
	cwd := filepath.Join(home, "work", "site")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	config := `{
      // comment and trailing comma are valid JSONC
      "mcp": { "servers": {
        "seo-search": {
          "type": "local",
          "command": ["uvx", "--from", "seo-server"],
          "environment": {"API_KEY": "never-emit-this"},
          "disabled": false,
        },
        "unmanaged": { "type": "remote", "url": "https://example.invalid/mcp", "headers": {"Authorization":"never-emit-this-either"} },
      } },
    }`
	if err := os.WriteFile(filepath.Join(cwd, "opencode.jsonc"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	catalog := mcpcatalog.Catalog{Servers: []mcpcatalog.Server{{
		ID: "seo-search", Transport: "stdio", Command: "uvx", Args: []string{"--from", "seo-server"}, Env: map[string]string{"API_KEY": "never-emit-this"},
	}}}
	report := discoverOpenCodeMCP(home, "", cwd, catalog)
	if len(report.Entries) != 2 {
		t.Fatalf("entry count = %d, want 2", len(report.Entries))
	}
	var managed harnessMCPDiscoveryEntry
	for _, entry := range report.Entries {
		if entry.ID == "seo-search" {
			managed = entry
		}
	}
	if managed.Enabled == nil || !*managed.Enabled || managed.CatalogMatch == nil || !*managed.CatalogMatch || managed.Drift == nil || *managed.Drift {
		t.Fatalf("managed entry = %+v", managed)
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "never-emit-this") || strings.Contains(string(encoded), "uvx") || strings.Contains(string(encoded), "Authorization") {
		t.Fatalf("discovery output leaked config values: %s", encoded)
	}
}

func TestDiscoverOpenCodeMCPHonorsLayerOverrideAndUnknownComparison(t *testing.T) {
	home := t.TempDir()
	cwd := filepath.Join(home, "repo", "pkg")
	if err := os.MkdirAll(filepath.Join(cwd, ".opencode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cwd, "opencode.json"), []byte(`{"mcp":{"servers":{"same":{"type":"local","command":["catalog-command"]}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cwd, ".opencode", "opencode.json"), []byte(`{"mcp":{"servers":{"same":{"type":"local","command":["other-command"],"cwd":"."}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	catalog := mcpcatalog.Catalog{Servers: []mcpcatalog.Server{{ID: "same", Transport: "stdio", Command: "catalog-command"}}}
	report := discoverOpenCodeMCP(home, "", cwd, catalog)
	if len(report.Entries) != 1 {
		t.Fatalf("entries = %+v", report.Entries)
	}
	entry := report.Entries[0]
	if entry.Enabled == nil || !*entry.Enabled || entry.CatalogMatch == nil || !*entry.CatalogMatch || entry.Drift != nil {
		t.Fatalf("unsupported extra field should leave comparison unknown: %+v", entry)
	}
}

func TestDiscoverClaudeMCPReportsOnlyIDsAndUnknownActiveState(t *testing.T) {
	home := t.TempDir()
	cwd := filepath.Join(home, "project")
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	claude := `{"projects":{"` + cwd + `":{"mcpServers":{"seo-search":{"type":"http","url":"https://example.invalid/mcp","headers":{"Authorization":"do-not-emit"}}},"disabledMcpServers":["seo-search"],"enabledMcpjsonServers":["project-server"]}}}`
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(claude), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cwd, ".mcp.json"), []byte(`{"mcpServers":{"project-server":{"command":"node","args":["secret-argument"],"env":{"TOKEN":"secret-env"}},"pending":{"command":"pending","args":[]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	catalog := mcpcatalog.Catalog{Servers: []mcpcatalog.Server{{
		ID: "project-server", Transport: "stdio", Command: "node", Args: []string{"secret-argument"}, Env: map[string]string{"TOKEN": "secret-env"},
	}}}
	report := discoverClaudeMCP(home, cwd, catalog)
	if len(report.Entries) != 3 {
		t.Fatalf("entries = %+v", report.Entries)
	}
	var local, project, pending harnessMCPDiscoveryEntry
	for _, entry := range report.Entries {
		switch entry.ID {
		case "seo-search":
			local = entry
		case "project-server":
			project = entry
		case "pending":
			pending = entry
		}
	}
	if local.Enabled == nil || *local.Enabled || local.CatalogMatch == nil || *local.CatalogMatch || local.Drift != nil {
		t.Fatalf("Claude local entry = %+v", local)
	}
	if project.Enabled == nil || !*project.Enabled || project.CatalogMatch == nil || !*project.CatalogMatch || project.Drift == nil || *project.Drift {
		t.Fatalf("Claude project entry = %+v", project)
	}
	if pending.Enabled != nil || pending.CatalogMatch == nil || *pending.CatalogMatch || pending.Drift != nil {
		t.Fatalf("Claude project entry without an explicit enabled list should remain unknown: %+v", pending)
	}
	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"do-not-emit", "secret-argument", "secret-env", "Authorization", "TOKEN", "node"} {
		if strings.Contains(string(encoded), secret) {
			t.Fatalf("discovery output leaked %q: %s", secret, encoded)
		}
	}
}

func TestNormalizeJSONCDoesNotStripCommentMarkersInsideStrings(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  map[string]any
	}{
		{
			name:  "comment markers and commas in strings",
			input: `{"url":"https://example.invalid/a//b", "text":"comma,}"}`,
			want:  map[string]any{"url": "https://example.invalid/a//b", "text": "comma,}"},
		},
		{
			name:  "comments and trailing commas",
			input: "{\"items\":[1, /* block */ 2, // line\n],}",
			want:  map[string]any{"items": []any{float64(1), float64(2)}},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := normalizeJSONC([]byte(test.input))
			if err != nil {
				t.Fatal(err)
			}
			var decoded map[string]any
			if err := json.Unmarshal(got, &decoded); err != nil {
				t.Fatalf("normalized JSONC %q did not parse: %v", got, err)
			}
			if !reflect.DeepEqual(decoded, test.want) {
				t.Fatalf("decoded = %#v, want %#v", decoded, test.want)
			}
		})
	}
}

func TestNormalizeJSONCRejectsUnterminatedStringAndComment(t *testing.T) {
	for _, input := range []string{`{"key":"value}`, `{"key": 1 /* comment`} {
		if _, err := normalizeJSONC([]byte(input)); err == nil {
			t.Errorf("normalizeJSONC(%q) succeeded, want error", input)
		}
	}
}
