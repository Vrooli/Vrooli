package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/cliinstall"
)

func TestInstallProjectBundleOwnsSnapshotLifecycle(t *testing.T) {
	for _, tc := range []struct {
		name       string
		installErr error
	}{
		{name: "success"},
		{name: "installer failure", installErr: errors.New("activation refused")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, source := t.TempDir(), t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("SUDO_USER", "")
			for _, name := range []string{"vrooli", "vrooli-atomic-install", "vrooli-api", "vrooli-agent-launcher", "vrooli-policy-runner", "vrooli-gocacheprog", "vrooli-watchdog"} {
				if err := os.WriteFile(filepath.Join(source, name), []byte("prepared image: "+name), 0700); err != nil {
					t.Fatal(err)
				}
			}
			bin, pointer, err := ownedRuntimePaths()
			if err != nil {
				t.Fatal(err)
			}
			var stderr bytes.Buffer
			calls := 0
			var preparedSnapshot string
			err = installProjectBundle(&stderr, source, bin, pointer, "/source", func(lock *os.File, root, bundle, gotBin, manifest, sourceRoot string) error {
				calls++
				preparedSnapshot = bundle
				if lock == nil || root == "" || gotBin != bin || sourceRoot != "/source" || len(manifest) != 64 {
					t.Fatalf("install arguments = lock %t root %q bin %q manifest %q source %q", lock != nil, root, gotBin, manifest, sourceRoot)
				}
				if err := cliinstall.VerifyPreparedBundle(bundle, manifest); err != nil {
					t.Fatalf("bundle was not verified before install: %v", err)
				}
				if _, err := os.Stat(filepath.Join(bundle, ".lease")); err != nil {
					t.Fatalf("snapshot lease was not present during install: %v", err)
				}
				return tc.installErr
			})
			if !errors.Is(err, tc.installErr) {
				t.Fatalf("install error = %v, want %v", err, tc.installErr)
			}
			if calls != 1 {
				t.Fatalf("installer calls = %d, want 1", calls)
			}
			if _, err := os.Stat(preparedSnapshot); !os.IsNotExist(err) {
				t.Fatalf("prepared snapshot remains after lease release: stat error = %v", err)
			}
			if strings.Contains(stderr.String(), "cleanup failed") {
				t.Fatalf("cleanup warning: %s", stderr.String())
			}
		})
	}
}

// Set VROOLI_PROJECT_BUNDLE_TEST_SOURCE to a current `make build` output
// directory to exercise real image preparation and publication in a private HOME.
func TestInstallProjectBundlePublishesIntoIsolatedRuntimeHome(t *testing.T) {
	source := strings.TrimSpace(os.Getenv("VROOLI_PROJECT_BUNDLE_TEST_SOURCE"))
	if source == "" {
		t.Skip("set VROOLI_PROJECT_BUNDLE_TEST_SOURCE to a current project build directory")
	}
	var err error
	source, err = filepath.Abs(source)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"vrooli", "vrooli-atomic-install", "vrooli-api", "vrooli-agent-launcher", "vrooli-policy-runner", "vrooli-gocacheprog", "vrooli-watchdog"} {
		if info, statErr := os.Stat(filepath.Join(source, name)); statErr != nil || !info.Mode().IsRegular() {
			t.Fatalf("build image %s: info=%v err=%v", name, info, statErr)
		}
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SUDO_USER", "")
	bin, pointer, err := ownedRuntimePaths()
	if err != nil {
		t.Fatal(err)
	}
	sourceRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	installer := filepath.Join(source, "vrooli-atomic-install")
	cmd := exec.Command(installer, "--install-project-bundle", source, bin, pointer, sourceRoot)
	cmd.Env = isolatedRuntimeHomeEnv(os.Environ(), home)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("install prepared project bundle through CLI: %v\n%s", err, output)
	}
	if len(output) != 0 {
		t.Fatalf("installer reported output: %q", output)
	}
	for _, name := range []string{"vrooli", "vrooli-api", "vrooli-agent-launcher", "vrooli-policy-runner", "vrooli-gocacheprog"} {
		want, readErr := os.ReadFile(filepath.Join(source, name))
		if readErr != nil {
			t.Fatal(readErr)
		}
		got, readErr := os.ReadFile(filepath.Join(bin, name))
		if readErr != nil || !bytes.Equal(got, want) {
			t.Fatalf("installed image %s differs from the prepared build: read err=%v", name, readErr)
		}
	}
	gotPointer, err := os.ReadFile(pointer)
	if err != nil || strings.TrimSpace(string(gotPointer)) != sourceRoot {
		t.Fatalf("source pointer = %q, err=%v; want %q", gotPointer, err, sourceRoot)
	}
	matches, err := filepath.Glob(filepath.Join(home, ".vrooli", "state", "root-rebaseline", "snapshots", "install-bundle.*"))
	if err != nil || len(matches) != 0 {
		t.Fatalf("completed installation left prepared snapshots %v: %v", matches, err)
	}
}

func isolatedRuntimeHomeEnv(parent []string, home string) []string {
	env := make([]string, 0, len(parent)+2)
	for _, entry := range parent {
		if strings.HasPrefix(entry, "HOME=") || strings.HasPrefix(entry, "SUDO_USER=") {
			continue
		}
		env = append(env, entry)
	}
	return append(env, "HOME="+home, "SUDO_USER=")
}

func TestInstallProjectBundleRejectsRuntimeDestinationOverridesBeforePreparation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("SUDO_USER", "")
	calls := 0
	err := installProjectBundle(&bytes.Buffer{}, t.TempDir(), filepath.Join(t.TempDir(), "wrong-bin"), "", "/source", func(*os.File, string, string, string, string, string) error {
		calls++
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "destination overrides") || calls != 0 {
		t.Fatalf("invalid destination override: err=%v install calls=%d", err, calls)
	}
}
