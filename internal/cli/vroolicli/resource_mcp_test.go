package vroolicli

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/mcpcatalog"
)

func TestResourceMCPUsesCanonicalMCPHelp(t *testing.T) {
	var stdout bytes.Buffer
	app := New(Config{})
	ctx := &AppContext{Stdout: &stdout, app: app}
	if err := ctx.HandleResourceMCP([]string{"--help"}); err != nil {
		t.Fatalf("resource MCP help: %v", err)
	}
	if !strings.Contains(stdout.String(), "vrooli [--json] mcp status") {
		t.Fatalf("resource MCP help did not use canonical MCP help: %s", stdout.String())
	}
	if !strings.Contains(stdout.String(), "vrooli [--json] mcp probe <id>") {
		t.Fatalf("resource MCP help omitted explicit probe operation: %s", stdout.String())
	}
}

func TestResourceMCPUsesCanonicalCommandValidation(t *testing.T) {
	ctx := &AppContext{Stdout: &bytes.Buffer{}, app: New(Config{})}
	err := ctx.HandleResourceMCP([]string{"unknown"})
	if err == nil || !strings.Contains(err.Error(), "unsupported MCP command") {
		t.Fatalf("error = %v, want canonical MCP command validation", err)
	}
}

func TestMCPProbeIsRegisteredOnBothManagementPaths(t *testing.T) {
	paths, err := RegisteredLeafPaths()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"mcp probe": false, "resource mcp probe": false, "mcp remove": false, "resource mcp remove": false, "release-authority sign-component": false, "release-authority sign-app-list": false}
	for _, path := range paths {
		if _, ok := want[path]; ok {
			want[path] = true
		}
	}
	for path, found := range want {
		if !found {
			t.Errorf("registered leaf paths omitted %q", path)
		}
	}
}

func TestResourceMCPUsesCanonicalCatalogMutations(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, ".config"))
	app := New(Config{})
	stdout := &bytes.Buffer{}
	ctx := &AppContext{Stdout: stdout, app: app}
	if err := ctx.HandleResourceMCP([]string{"disable", "gsc"}); err != nil {
		t.Fatalf("resource MCP disable: %v", err)
	}
	path, err := mcpcatalog.DefaultConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := mcpcatalog.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	gsc, ok := catalog.Lookup("gsc")
	if !ok || gsc.Enabled {
		t.Fatalf("resource MCP command did not update canonical catalog: %+v", gsc)
	}
	if !strings.Contains(stdout.String(), "for Vrooli per-run selection") {
		t.Fatalf("resource MCP mutation did not explain its scope: %s", stdout.String())
	}
}
