package handlers

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	driverexec "workspace-sandbox/internal/driver/exec"
	"workspace-sandbox/internal/types"
)

func TestAddToolchainRootsUsesFixedDestinationsAndValidatedSources(t *testing.T) {
	root := t.TempDir()
	goRoot := filepath.Join(root, "go")
	if err := os.MkdirAll(goRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	sb := &types.Sandbox{ProjectRoot: t.TempDir(), AuxiliaryRoots: []string{root}}
	cfg := driverexec.DefaultBwrapConfig()
	cfg.Env["PATH"] = "/usr/bin:/bin"
	if err := addToolchainRoots(&cfg, sb, []ToolchainRoot{{Name: "go", Source: goRoot}}); err != nil {
		t.Fatalf("valid toolchain root rejected: %v", err)
	}
	if cfg.ToolchainRoots["go"] != goRoot {
		t.Fatalf("toolchain root missing: %+v", cfg.ToolchainRoots)
	}
	pathEntries := strings.Split(cfg.Env["PATH"], ":")
	if len(pathEntries) != 3 || pathEntries[0] != "/opt/deployment-manager-builder/go/bin" || pathEntries[1] != "/usr/bin" || pathEntries[2] != "/bin" {
		t.Fatalf("toolchain PATH did not take precedence: %q", cfg.Env["PATH"])
	}
	cfg = driverexec.DefaultBwrapConfig()
	if err := addToolchainRoots(&cfg, sb, []ToolchainRoot{{Name: "python", Source: goRoot}}); err == nil {
		t.Fatal("unsupported toolchain role accepted")
	}
	if err := addToolchainRoots(&cfg, sb, []ToolchainRoot{{Name: "go", Source: t.TempDir()}}); err == nil {
		t.Fatal("unregistered source accepted")
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(goRoot, link); err != nil {
		t.Fatal(err)
	}
	if err := addToolchainRoots(&cfg, sb, []ToolchainRoot{{Name: "go", Source: link}}); err == nil {
		t.Fatal("symlink source accepted")
	}
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := addToolchainRoots(&cfg, sb, []ToolchainRoot{{Name: "go", Source: file}}); err == nil {
		t.Fatal("file source accepted")
	}
}
