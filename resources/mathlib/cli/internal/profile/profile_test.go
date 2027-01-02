package profile

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestInspectionDoesNotRewriteGitRemote(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("Git is unavailable")
	}
	dir := t.TempDir()
	const upstream = "https://example.com/mathlib"
	for _, args := range [][]string{{"init", "--quiet"}, {"remote", "add", "origin", upstream}} {
		cmd := exec.Command(git, args...)
		cmd.Dir = dir
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("prepare checkout: %v: %s", err, output)
		}
	}
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url.ssh://git@example.com/.insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://example.com/")
	svc, err := New(ComparatorVersion)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	withRewrites, err := svc.output(ctx, dir, nil, git, "remote", "get-url", "origin")
	if err != nil || strings.TrimSpace(withRewrites) != "ssh://git@example.com/mathlib" {
		t.Fatalf("expected inherited Git URL rewrite, got %q: %v", withRewrites, err)
	}
	canonical, err := svc.output(ctx, dir, inspectionGitEnv(), git, "remote", "get-url", "origin")
	if err != nil || strings.TrimSpace(canonical) != upstream {
		t.Fatalf("expected pinned inspection URL %s, got %q: %v", upstream, canonical, err)
	}
}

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

func TestCacheDownloadLifetime(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("fake Lake requires /bin/sh")
	}
	for _, tc := range []struct {
		verb         string
		legacy, fail bool
	}{
		{"get", false, false}, {"get!", false, true}, {"get!", true, false},
	} {
		t.Run(tc.verb, func(t *testing.T) {
			root := t.TempDir()
			s := Service{cache: root, pin: pin{version: DefaultVersion}}
			lake := filepath.Join(root, "lake")
			t.Setenv("MATHLIB_CACHE_DIR", root)
			script := `#!/bin/sh
set -eu
test "$1 $2 $3" = "exe cache ` + tc.verb + `"
printf '%s' "$MATHLIB_CACHE_DIR" > used
touch "$MATHLIB_CACHE_DIR/new.ltar"
`
			if tc.fail {
				script += "exit 1\n"
			}
			if err := os.WriteFile(lake, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			legacy := filepath.Join(root, "downloads")
			if tc.legacy {
				if err := os.Mkdir(legacy, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(legacy, "old.ltar"), nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			err := s.fetchCache(context.Background(), root, nil, os.Getenv("PATH"), lake, tc.verb)
			if (err != nil) != tc.fail {
				t.Fatalf("cache result: %v", err)
			}
			used, err := os.ReadFile(filepath.Join(root, "used"))
			if err != nil {
				t.Fatal(err)
			}
			if tc.legacy {
				if string(used) != legacy {
					t.Fatalf("ignored legacy cache: %s", used)
				}
				if _, err := os.Stat(filepath.Join(legacy, "old.ltar")); err != nil {
					t.Fatal(err)
				}
			} else if _, err := os.Stat(string(used)); filepath.Dir(string(used)) != root || !os.IsNotExist(err) {
				t.Fatalf("expected scoped downloads removed: %s (%v)", used, err)
			}
		})
	}
}
