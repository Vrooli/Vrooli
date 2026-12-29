package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/buildinfo"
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
			projectBundleFixture(t, source)
			bin, pointer, err := ownedRuntimePaths()
			if err != nil {
				t.Fatal(err)
			}
			var stderr bytes.Buffer
			calls := 0
			var preparedSnapshot string
			err = installProjectBundle(&stderr, modeInstallProjectBundle, source, bin, pointer, "/source", func(lock *os.File, root, bundle, gotBin, manifest, sourceRoot string) error {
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
	for _, name := range cliinstall.BundleNames() {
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
	err := installProjectBundle(&bytes.Buffer{}, modeInstallProjectBundle, t.TempDir(), filepath.Join(t.TempDir(), "wrong-bin"), "", "/source", func(*os.File, string, string, string, string, string) error {
		calls++
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "destination overrides") || calls != 0 {
		t.Fatalf("invalid destination override: err=%v install calls=%d", err, calls)
	}
}

func TestCheckProjectBundleQualifiesWithoutPublishingOrPruning(t *testing.T) {
	home, source := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SUDO_USER", "")
	bin, pointer, err := ownedRuntimePaths()
	if err != nil {
		t.Fatal(err)
	}
	root, err := ensureSnapshotRoot()
	if err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(root, "install-bundle.stale001")
	if err := os.Mkdir(stale, 0700); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}
	projectBundleFixture(t, source)
	check := func(want string) {
		t.Helper()
		var stderr bytes.Buffer
		code := run([]string{"installer", "--check-project-bundle", source, bin, pointer, source}, &stderr)
		if (code == 0) != (want == "") || !strings.Contains(stderr.String(), want) {
			t.Fatalf("code %d, error %q, want %q", code, stderr.String(), want)
		}
	}
	check("qualify candidate root")
	intent, retained, err := buildinfo.PreparedBundlePaths(home)
	if err != nil {
		t.Fatal(err)
	}
	serving := filepath.Join(bin, "vrooli")
	if _, err := os.Lstat(serving); !os.IsNotExist(err) {
		t.Fatalf("unexpected root: %v", err)
	}
	// An identical serving image needs only companion publication.
	if err := os.WriteFile(serving, []byte("prepared image: vrooli"), 0700); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(serving, 0600); err != nil {
			t.Fatal(err)
		}
		check("not executable")
		if err := os.Chmod(serving, 0700); err != nil {
			t.Fatal(err)
		}
	}
	abandoned := filepath.Join(filepath.Dir(intent), ".install-rehearsal")
	if err := os.MkdirAll(abandoned, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(abandoned, "partial"), []byte("interrupted"), 0600); err != nil {
		t.Fatal(err)
	}
	check("")
	var report bytes.Buffer
	if code := run([]string{"installer", "--check-project-bundle", source, bin, pointer, filepath.Join(source, strings.Repeat("&", 12000))}, &report); code == 0 || !strings.Contains(report.String(), "recovery intent exceeds") {
		t.Fatalf("dry run accepted an unrecordable recovery intent: %d %s", code, report.String())
	}
	if entries, err := os.ReadDir(filepath.Dir(intent)); err != nil || len(entries) != 0 {
		t.Fatalf("temporary recovery data after check: %v %v", entries, err)
	}
	paths := []string{pointer, intent, retained}
	for _, name := range cliinstall.BundleNames() {
		if name != "vrooli" {
			paths = append(paths, filepath.Join(bin, name))
		}
	}
	for _, path := range paths {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("unexpected output %s: %v", path, err)
		}
	}
	if err := os.MkdirAll(pointer, 0700); err != nil {
		t.Fatal(err)
	}
	check("source pointer")
	if err := os.WriteFile(serving, []byte("#!/bin/sh\n: > \"$0.executed\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	check("qualify serving root")
	if _, err := os.Lstat(serving + ".executed"); !os.IsNotExist(err) {
		t.Fatalf("invalid serving image executed during preview: %v", err)
	}
	matches, err := filepath.Glob(filepath.Join(root, "install-bundle.*"))
	if err != nil || len(matches) != 1 || matches[0] != stale {
		t.Fatalf("remaining snapshots %v: %v", matches, err)
	}
}

func projectBundleFixture(t *testing.T, source string) {
	t.Helper()
	for _, name := range cliinstall.BundleNames() {
		if err := os.WriteFile(filepath.Join(source, name), []byte("prepared image: "+name), 0700); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRetainReviewedBundle(t *testing.T) {
	t.Setenv("SUDO_USER", "")
	source := t.TempDir()
	projectBundleFixture(t, source)
	reviewed := filepath.Join(t.TempDir(), "reviewed builds")
	var outputs [2]bytes.Buffer
	var wg sync.WaitGroup
	for i := range outputs {
		wg.Go(func() {
			if err := retainReviewedBundle(source, reviewed, &outputs[i]); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	entries, err := os.ReadDir(reviewed)
	if err != nil || len(entries) != 1 {
		t.Fatalf("retained entries %v, error %v", entries, err)
	}
	pin := entries[0].Name()
	dest := filepath.Join(reviewed, pin)
	if err := cliinstall.VerifyPreparedBundle(dest, pin); err != nil {
		t.Fatal(err)
	}
	for i := range outputs {
		if !strings.HasSuffix(outputs[i].String(), "VROOLI_REVIEWED_BUNDLE="+pin+"\n") {
			t.Fatalf("missing final pin in %q", outputs[i].String())
		}
	}
	image := filepath.Join(dest, "vrooli")
	if err := os.WriteFile(image, []byte("damaged"), 0700); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := retainReviewedBundle(source, reviewed, &out); err == nil || strings.Contains(out.String(), "VROOLI_REVIEWED_BUNDLE=") {
		t.Fatalf("accepted damaged bundle: %v, %q", err, out.String())
	}
	if data, err := os.ReadFile(image); err != nil || string(data) != "damaged" {
		t.Fatalf("damaged image overwritten: %q, %v", data, err)
	}
	if entries, err := os.ReadDir(reviewed); err != nil || len(entries) != 1 {
		t.Fatalf("unexpected staging residue %v, error %v", entries, err)
	}
}

func TestReviewedPublicationNeverReplacesAnEmptyDirectory(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	dest := filepath.Join(root, "dest")
	for _, dir := range []string{source, dest} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := publishReviewedBundle(source, dest); err == nil {
		t.Fatal("published over an existing directory")
	}
	for _, dir := range []string{source, dest} {
		if _, err := os.Stat(dir); err != nil {
			t.Fatal(err)
		}
	}
}
