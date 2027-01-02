package conformance

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/hostreqkit/hostreqkittest"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	controlruntime "github.com/vrooli/vrooli/internal/runtime"
)

func TestConformance(t *testing.T) {
	hostreqkittest.RunGenericToolSuite(t, "ast-grep", controlruntime.NewGenericToolHandler)
}

// Ubuntu provides sg as a link to newgrp. The component build invokes
// ast-grep by its full name, so an sg command cannot satisfy this requirement.
func TestGroupSwitchCommandDoesNotSatisfyScannerRequirement(t *testing.T) {
	raw, err := os.ReadFile("tool.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest hostreqkit.ToolManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", bin)
	if err := os.WriteFile(filepath.Join(bin, "sg"), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	status := controlruntime.NewGenericToolHandler(manifest).Inspect(
		hostreqkit.Host{OS: "linux"}, hostreqspec.ResolvedRequirement{Name: "ast-grep", Required: true})
	if status.Installed || status.Command != "ast-grep" {
		t.Fatalf("unexpected scanner detected with only sg on PATH: %+v", status)
	}
}
