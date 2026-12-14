package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/keycatalog"
	"github.com/vrooli/cli-core/mcpcatalog"
)

func TestUnifiedFind(t *testing.T) {
	// [REQ:INTEGRATION-HUB-P0-003]
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	search := func(query string, wantProblem bool) findReport {
		t.Helper()
		var out bytes.Buffer
		err := run(t.Context(), []string{"find", query, "--json"}, "private-assertion", strings.NewReader("private-input"), &out)
		var report findReport
		if (err != nil) != wantProblem || json.Unmarshal(out.Bytes(), &report) != nil || strings.Contains(out.String(), "private-") || report.ConnectionSource != "skipped" {
			t.Fatal("unexpected search response", err)
		}
		return report
	}
	full := search("", false)
	if len(full.Managed) != len(keycatalog.All())+1 || len(full.Tools) != 45 || full.MCPSource != "available" {
		t.Fatal("missing built-ins")
	}
	for _, id := range []string{"stripe", "huggingface"} {
		if got := search(id, false); len(got.Managed) != 1 || got.Managed[0].ID != id || !got.Managed[0].ProviderCheck {
			t.Fatalf("missing managed connector %s: %#v", id, got.Managed)
		}
	}
	github := search("github", false)
	if len(github.Managed) != 1 || github.Managed[0].ID != "github" || !github.Managed[0].ProviderCheck || github.Managed[0].ProviderCheckDocs == "" {
		t.Fatal(github)
	}
	jina := search("jina", false)
	if len(jina.Managed) != 1 || jina.Managed[0].ProviderCheck || jina.Managed[0].ProviderCheckNote == "" {
		t.Fatalf("Jina limitation note missing: %+v", jina.Managed)
	}
	f := search("FIRECRAWL", false)
	if len(f.Managed) != 1 || f.Managed[0].ID != "firecrawl" || len(f.Tools) == 0 || f.Tools[0].Protocol != "not_probed" {
		t.Fatal(f)
	}
	if got := search("markdown", false); len(got.Tools) != 1 || got.Tools[0].Name != "firecrawl_scrape" {
		t.Fatal(got)
	}
	if got := search("Google mailbox", false); len(got.Managed) != 1 || got.Managed[0].Kind != "oauth" {
		t.Fatal(got)
	}
	if got := search("scrape pdf", false); len(got.Tools)+len(got.Managed) != 0 {
		t.Fatal(got)
	}
	path, err := mcpcatalog.DefaultConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("private-invalid"), 0o600); err != nil {
		t.Fatal(err)
	}
	partial := search("firecrawl", true)
	if len(partial.Managed) != 1 || partial.MCPSource != "unavailable" || partial.Tools == nil || len(partial.Tools) != 0 {
		t.Fatal(partial)
	}
}

func TestFindShowsSupportedNextSteps(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var out bytes.Buffer
	if err := run(t.Context(), []string{"find"}, "", strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	for _, hint := range []string{"account status unchecked", "integration-hub status --connections-only --connector firecrawl", "integration-hub verify --connector firecrawl --id ID", "Provider check unavailable · The public model-list endpoint does not verify credentials.", "integration-hub status --mcp-only --connector gsc", "integration-hub mcp tools firecrawl", "api-library catalog integrations"} {
		if strings.Count(out.String(), hint) != 1 {
			t.Fatal("missing or repeated hint", hint)
		}
	}
	if strings.Contains(out.String(), "integration-hub mcp tools gsc") {
		t.Fatal("private server suggested for public CLI")
	}
}
