package lifecycle

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/scenario"
)

func TestCompilerSnapshotRootFollowsRepoShapedServingSource(t *testing.T) {
	checkout := t.TempDir()
	serving := filepath.Join(t.TempDir(), "serving", "g-123")
	write := func(path, contents string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(checkout, "go.mod"), "module example.com/repo\n")
	write(filepath.Join(checkout, "scenarios", "notification-hub", "api", "main.go"), "package main\n")
	write(filepath.Join(serving, "go.mod"), "module example.com/repo\n")
	write(filepath.Join(serving, "scenarios", "notification-hub", "api", "main.go"), "package main\n")
	write(filepath.Join(serving, "packages", "api-core", "go.mod"), "module github.com/vrooli/api-core\n")
	item := scenario.Scenario{
		Slug:      "notification-hub",
		Path:      filepath.Join(checkout, "scenarios", "notification-hub"),
		SourceDir: filepath.Join(serving, "scenarios", "notification-hub"),
	}
	buildDir := filepath.Join(item.SourcePath(), "api")

	if got := compilerSnapshotRootForItem(checkout, item, buildDir); got != serving {
		t.Fatalf("compiler snapshot root = %q, want effective serving repo root %q", got, serving)
	}
}

func TestCompilerSnapshotRootRequiresBuildDirInsideEffectiveSourceLayout(t *testing.T) {
	checkout := t.TempDir()
	external := t.TempDir()
	for _, root := range []string{checkout, external} {
		if err := os.MkdirAll(filepath.Join(root, "scenarios", "notification-hub", "api"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/repo\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	item := scenario.Scenario{
		Slug:      "notification-hub",
		Path:      filepath.Join(checkout, "scenarios", "notification-hub"),
		SourceDir: filepath.Join(external, "scenarios", "notification-hub"),
	}
	// An unrelated external build CWD cannot select a different snapshot root,
	// even when the item's effective source path happens to look repo-shaped.
	if got := compilerSnapshotRootForItem(checkout, item, filepath.Join(t.TempDir(), "api")); got != checkout {
		t.Fatalf("compiler snapshot root for external build directory = %q, want checkout %q", got, checkout)
	}
}

func TestServingSnapshotRejectsUnapprovedCheckoutAliases(t *testing.T) {
	root := t.TempDir()
	checkout, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name      string
		allow     bool
		resolved  string
		wantError bool
	}{
		{"frozen package", false, filepath.Join(checkout, "packages", "shared"), true},
		{"unfrozen package", true, filepath.Join(checkout, "packages", "shared"), false},
		{"redirected sibling", true, filepath.Join(checkout, "packages", "other"), true},
		{"outside checkout", true, t.TempDir(), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, authorityOnly := range []bool{false, true} {
				module := filepath.Join(root, "packages", "shared", "go.mod")
				projection := goCompilerFreshnessProjection{Authorities: []buildinfo.GoCompilerInputAuthority{{Path: module, ResolvedPath: filepath.Join(tc.resolved, "go.mod")}}}
				if !authorityOnly {
					projection.CompilerFiles = []buildinfo.GoCompilerInputFile{{SourcePath: filepath.Join(root, "packages", "shared", "shared.go"), ResolvedPath: filepath.Join(tc.resolved, "shared.go")}}
				}
				if err := bindServingCompilerInputs(root, checkout, filepath.Dir(module), true, &projection); err == nil {
					t.Fatal("shared source opt-in must never redirect the scenario itself")
				}
				err := bindServingCompilerInputs(root, checkout, filepath.Join(root, "scenarios", "alpha"), tc.allow, &projection)
				if (err != nil) != tc.wantError {
					t.Fatalf("authorityOnly=%v error=%v wantError=%v", authorityOnly, err, tc.wantError)
				}
				if err == nil && projection.Authorities[0].ResolvedPath != module {
					t.Fatal("approved module must be captured at its serving-relative path")
				}
			}
		})
	}
}

func TestCompilerSnapshotRootConfinesExternalWorkspace(t *testing.T) {
	checkout := t.TempDir()
	source := filepath.Join(t.TempDir(), "scenarios", "alpha")
	item := scenario.Scenario{Slug: "alpha", Path: source}
	if got := compilerSnapshotRootForItem(checkout, item, filepath.Join(source, "api")); got != source {
		t.Fatalf("compiler root = %q, want only custom source %q", got, source)
	}
}
