package profile

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestWorkspaceLeanPathDropsUnusedDirectoriesAndToolchainStdlib(t *testing.T) {
	workspace := t.TempDir()
	lean := filepath.Join(t.TempDir(), "bin", "lean")
	workLib := filepath.Join(workspace, ".lake", "build", "lib", "lean")
	dependency := filepath.Join(workspace, ".lake", "packages", "batteries", ".lake", "build", "lib", "lean")
	unused := filepath.Join(workspace, ".lake", "packages", "Cli", ".lake", "build", "lib", "lean")
	for _, dir := range []string{workLib, dependency} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	standard := filepath.Join(filepath.Dir(filepath.Dir(lean)), "lib", "lean")
	env := "PATH=ignored\nLEAN_PATH=" + strings.Join([]string{unused, dependency, workLib, standard}, string(os.PathListSeparator)) + "\n"
	actual, err := workspaceLeanPath(workspace, lean, env)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{dependency, workLib}; !reflect.DeepEqual(actual, want) {
		t.Fatalf("search path = %v, want %v", actual, want)
	}
}

func TestWorkspaceLeanPathRejectsEscapingDependency(t *testing.T) {
	workspace := t.TempDir()
	outside := t.TempDir()
	lean := filepath.Join(t.TempDir(), "bin", "lean")
	inside := filepath.Join(workspace, "redirected")
	if err := os.Symlink(outside, inside); err != nil {
		t.Skipf("symlinks are unavailable: %v", err)
	}
	_, err := workspaceLeanPath(workspace, lean, "LEAN_PATH="+inside)
	if err == nil || !strings.Contains(err.Error(), "outside the Mathlib workspace") {
		t.Fatalf("expected rejection of %s -> %s, got %v", inside, outside, err)
	}
}

func TestInspectMissingWorkspaceKeepsStructuredFailure(t *testing.T) {
	cache := t.TempDir()
	t.Setenv(cacheVar, cache)
	svc, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	report := svc.Inspect(context.Background())
	if report.Ready || report.Reason == "" || report.Workspace != filepath.Join(cache, DefaultVersion) {
		t.Fatalf("missing workspace report = %+v", report)
	}
	if report.LeanPath == nil {
		t.Fatal("empty search path must serialize as an array")
	}
	if _, err := os.Stat(report.Workspace); !os.IsNotExist(err) {
		t.Fatalf("inspection changed missing workspace: %v", err)
	}
}

func TestInspectSelectsComparatorProfileAndRejectsUnknownVersions(t *testing.T) {
	cache := t.TempDir()
	t.Setenv(cacheVar, cache)
	svc, err := New(ComparatorVersion)
	if err != nil {
		t.Fatal(err)
	}
	report := svc.Inspect(context.Background())
	if report.Ready || report.Profile != ComparatorVersion || report.LeanToolchain != "leanprover/lean4:v4.36.0" ||
		report.MathlibCommit != "fc4f59e577feb1a4956671bc04ac18aaaf8cd842" || report.Workspace != filepath.Join(cache, ComparatorVersion) ||
		!strings.Contains(report.Reason, "resource-mathlib profile install --profile v4.36.0") {
		t.Fatalf("missing comparator workspace report = %+v", report)
	}
	if _, err := New("../arbitrary"); err == nil {
		t.Fatal("accepted an unpinned profile")
	}
}
