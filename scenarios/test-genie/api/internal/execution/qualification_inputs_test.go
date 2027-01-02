package execution

import (
	"archive/tar"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	verificationassets "github.com/vrooli/vrooli/scenarios/device-control/verification/assets"
	"test-genie/internal/orchestrator/providerdescriptor"
)

func qualificationTestArchive(t *testing.T, commit string, files map[string]string) *bytes.Buffer {
	t.Helper()
	var data bytes.Buffer
	w := tar.NewWriter(&data)
	if err := w.WriteHeader(&tar.Header{Name: "pax_global_header", Typeflag: tar.TypeXGlobalHeader, PAXRecords: map[string]string{"comment": commit}}); err != nil {
		t.Fatal(err)
	}
	for name, value := range files {
		if err := w.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Size: int64(len(value)), Mode: 0600}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(value)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return &data
}

func TestQualificationInputsAreCommitBoundAndNeverReplaceProductionSources(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := root.MkdirAll("scenarios/peer/api", 0700); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile("scenarios/peer/api/current.go", []byte("s2c"), 0600); err != nil {
		t.Fatal(err)
	}
	const scenario = "demo"
	commit := strings.Repeat("f", 40)
	inputs := providerdescriptor.QualificationInputs{GoPeers: []string{"peer"}, ScanScenarioCode: true, SupplierPolicies: true, MinIO: true}
	allowed := []string{"scenarios/audio-tools/.vrooli/monetization.json", "scenarios/peer/testledger/client.go", "scenarios/peer/api/go.mod", "scenarios/peer/api/testdata/fixture.sql", "scenarios/other/cli/input.ts", "resources/supplier/model-policy.json", "resources/minio/resource.json"}
	excluded := []string{"scenarios/audio-tools/.vrooli/secrets.json", "scenarios/other/api/.env", "scenarios/demo/api/changed.go", "scenarios/peer/api/secrets.key", "scenarios/peer/api/node_modules/code.js", "scenarios/other/private.go", "resources/other/resource.json"}
	files := map[string]string{"scenarios/peer/api/current.go": "replacement"}
	for _, name := range append(allowed, excluded...) {
		files[name] = "peer"
	}
	if err := extractQualificationInputs(root, qualificationTestArchive(t, commit, files), inputs, scenario, strings.Repeat("a", 40)); err == nil {
		t.Fatal("wrong commit accepted")
	}
	if err := extractQualificationInputs(root, qualificationTestArchive(t, commit, map[string]string{"../bad": "x"}), inputs, scenario, commit); err == nil {
		t.Fatal("escape accepted")
	}
	if err := extractQualificationInputs(root, qualificationTestArchive(t, commit, files), inputs, scenario, commit); err != nil {
		t.Fatal(err)
	}
	for _, name := range allowed {
		if body, err := root.ReadFile(name); err != nil || string(body) != "peer" {
			t.Errorf("missing declared input %s: %v", name, err)
		}
	}
	for _, name := range excluded {
		if _, err := root.Stat(name); !os.IsNotExist(err) {
			t.Errorf("unexpected input %s: %v", name, err)
		}
	}
	if body, err := root.ReadFile("scenarios/peer/api/current.go"); err != nil || string(body) != "s2c" {
		t.Fatal("production bytes changed")
	}
	for _, name := range []string{"../neighbor", "--help", "peer/api", "demo", "*"} {
		if _, err := qualificationPaths(providerdescriptor.QualificationInputs{GoPeers: []string{name}}, scenario); err == nil {
			t.Errorf("accepted peer %s", name)
		}
	}
}

func TestQualificationFixturesExposeOnePinnedMinIOExecutable(t *testing.T) {
	home := t.TempDir()
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := root.MkdirAll("resources/minio", 0700); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile("resources/minio/resource.json", []byte(`{"managed_service":{"artifact":{"version":"RELEASE.fixture"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := qualificationMinIO(root, home); err == nil {
		t.Fatal("missing binary accepted")
	}
	path := filepath.Join(home, ".vrooli", "artifacts", "minio", "RELEASE.fixture", "minio_linux_amd64")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("fixture"), 0700); err != nil {
		t.Fatal(err)
	}
	binary, err := qualificationMinIO(root, home)
	if err != nil || binary != path {
		t.Fatalf("binary: %s %v", binary, err)
	}
	fixtures := qualificationFixtures{goBuild: true, playwrightHome: home, minioBinary: binary}
	joined := strings.Join(fixtures.sandbox("/scratch"), " ")
	for _, required := range []string{"--ro-bind " + path + " /scratch/.vrooli/artifacts/minio/RELEASE.fixture/minio_linux_amd64", "--setenv GOWORK off", "--setenv PYTHONUSERBASE " + home + "/.local", "--setenv PLAYWRIGHT_BROWSERS_PATH " + home + "/.cache/ms-playwright"} {
		if !strings.Contains(joined, required) {
			t.Fatalf("missing %s", required)
		}
	}
	if len((qualificationFixtures{}).sandbox("/scratch")) != 0 {
		t.Fatal("undeclared fixtures received")
	}
}

func TestQualificationFixturesAreMountedReadOnlyInPrivateHome(t *testing.T) {
	if err := preflightBubblewrap(t.Context()); err != nil {
		t.Skipf("containment unavailable: %v", err)
	}
	dir := filepath.Join(t.TempDir(), "RELEASE.fixture")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(dir, "minio_linux_amd64")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nprintf 'fixture-ready'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	var output, stderr bytes.Buffer
	runtime := filepath.Join(filepath.Dir(dir), verificationassets.Pin)
	if err := os.Mkdir(runtime, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runtime, "node"), []byte("pinned"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(dir), "sibling-private"), []byte("do not bind"), 0600); err != nil {
		t.Fatal(err)
	}
	f := qualificationFixtures{goBuild: true, minioBinary: binary, verificationRuntime: runtime}
	script := `set -eu
test "$GOWORK" = off
test "$GOMAXPROCS" = 2
test "$HOME" = /dev/shm/tg-scratch
cache="$HOME/.cache/vrooli/device-control/verification"
test ! -e "$cache/sibling-private"
test "$(cat "$cache/` + verificationassets.Pin + `/node")" = pinned
! echo change >> "$cache/` + verificationassets.Pin + `/node"
tool="$HOME/.vrooli/artifacts/minio/RELEASE.fixture/minio_linux_amd64"
test -x "$tool"
! echo change >> "$tool"
"$tool"`
	cmd, ready, release, finish, closePipes, done, err := containedProducerCommandWithEnv(ctx, "/tmp", 1024, []string{"/bin/sh", "-c", script}, &output, nil, f)
	if err != nil {
		t.Fatal(err)
	}
	defer closePipes()
	defer finish()
	cmd.Stderr = &stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if gate := <-ready; gate.err != nil {
		finish()
		_ = cmd.Wait()
		t.Fatalf("gate: %v, %s", gate.err, stderr.String())
	}
	if err = release(); err != nil {
		cancel()
		_ = cmd.Wait()
		t.Fatal(err)
	}
	copyErr := <-done
	if err = cmd.Wait(); err != nil || copyErr != nil || output.String() != "fixture-ready" || !strings.Contains(stderr.String(), "Read-only file system") {
		t.Fatalf("private fixture error: %v / %v, stdout=%q stderr=%q", err, copyErr, output.String(), stderr.String())
	}
}

func TestQualificationVerificationRejectsSymlinksAndUnpinnedBytes(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	dir, err := verificationassets.CacheRoot()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		t.Fatal(err)
	}
	sibling := t.TempDir()
	if err = os.Symlink(sibling, dir); err != nil {
		t.Fatal(err)
	}
	if _, err = qualificationVerificationRuntime(); err == nil || !strings.Contains(err.Error(), "symbolic links") {
		t.Fatalf("cache symlink accepted: %v", err)
	}
	if err = os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	paths := verificationassets.Packaged(dir)
	if err = os.MkdirAll(paths.Shell, 0700); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{paths.Node, filepath.Join(paths.Shell, verificationassets.Executable)} {
		if err = os.WriteFile(file, []byte("wrong version"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = qualificationVerificationRuntime(); err == nil {
		t.Fatal("unexpected runtime digest accepted")
	}
	if err = os.Symlink(sibling, paths.Core); err != nil {
		t.Fatal(err)
	}
	if _, err = qualificationVerificationRuntime(); err == nil {
		t.Fatal("embedded symlink accepted")
	}
}

func TestQualificationVerificationUsesInstalledDigest(t *testing.T) {
	dir, err := verificationassets.CacheRoot()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = os.Lstat(dir); os.IsNotExist(err) {
		t.Skip("optional pinned runtime is not installed")
	}
	verified, err := qualificationVerificationRuntime()
	if err != nil || verified != dir {
		t.Fatalf("pinned runtime unavailable: %v", err)
	}
}
