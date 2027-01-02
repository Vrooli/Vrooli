package buildrepair

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func checksumModule(t *testing.T, mod string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(mod), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestParseChecksumTargetExplicitGoModDownload(t *testing.T) {
	dir := checksumModule(t, "module example.test/app\n\ngo 1.24.0\n\nrequire example.test/dep v1.2.3\n")
	diagnostic := "missing go.sum entry for go.mod file; to add it: go mod download example.test/dep"
	target, err := parseChecksumTarget(dir, diagnostic)
	if err != nil {
		t.Fatal(err)
	}
	if target != (checksumTarget{module: "example.test/dep", version: "v1.2.3"}) {
		t.Fatalf("target = %#v", target)
	}
}

func TestParseChecksumTargetGoGetHintUsesPinnedProvider(t *testing.T) {
	dir := checksumModule(t, "module example.test/app\n\ngo 1.24.0\n\nrequire example.test/dep v1.2.3\n")
	diagnostic := "missing go.sum entry for module providing package example.test/dep/sub (imported by example.test/app); to add: go get example.test/app"
	target, err := parseChecksumTarget(dir, diagnostic)
	if err != nil {
		t.Fatal(err)
	}
	if target != (checksumTarget{module: "example.test/dep", version: "v1.2.3"}) {
		t.Fatalf("target = %#v", target)
	}
}

func TestParseChecksumTargetRejectsUnpinnedAmbiguousAndReplacedModules(t *testing.T) {
	tests := []struct {
		name, mod, diagnostic string
	}{
		{
			name:       "unknown module",
			mod:        "module example.test/app\n\ngo 1.24.0\n",
			diagnostic: "missing go.sum entry for go.mod file; to add it: go mod download example.test/dep",
		},
		{
			name:       "go get would add a requirement",
			mod:        "module example.test/app\n\ngo 1.24.0\n",
			diagnostic: "missing go.sum entry for module providing package example.test/dep/sub (imported by example.test/app); to add: go get example.test/app",
		},
		{
			name:       "go get names a different importer",
			mod:        "module example.test/app\n\ngo 1.24.0\n\nrequire example.test/dep v1.2.3\n",
			diagnostic: "missing go.sum entry for module providing package example.test/dep/sub (imported by example.test/app); to add: go get example.test/other",
		},
		{
			name:       "local replacement",
			mod:        "module example.test/app\n\ngo 1.24.0\n\nrequire example.test/dep v1.2.3\n\nreplace example.test/dep => ../dep\n",
			diagnostic: "missing go.sum entry for go.mod file; to add it: go mod download example.test/dep",
		},
		{
			name:       "multiple suggestions",
			mod:        "module example.test/app\n\ngo 1.24.0\n\nrequire example.test/dep v1.2.3\n",
			diagnostic: "missing go.sum entry for go.mod file; to add it: go mod download example.test/dep; to add: go mod download example.test/other",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := checksumModule(t, test.mod)
			if _, err := parseChecksumTarget(dir, test.diagnostic); err == nil {
				t.Fatal("parseChecksumTarget accepted unsafe suggestion")
			}
		})
	}
}

func TestOnlyTargetAdditionsRequiresExactGoChecksums(t *testing.T) {
	before := []byte("example.test/old v1.0.0 h1:old\n")
	allowed := map[string]bool{
		"example.test/dep v1.2.3 h1:module":     true,
		"example.test/dep v1.2.3/go.mod h1:mod": true,
	}
	good := []byte("example.test/old v1.0.0 h1:old\nexample.test/dep v1.2.3 h1:module\n")
	additions, ok := onlyTargetAdditions(before, good, allowed)
	if !ok || len(additions) != 1 || additions[0] != "example.test/dep v1.2.3 h1:module" {
		t.Fatalf("safe additions = %#v, %t", additions, ok)
	}
	bad := []byte(strings.ReplaceAll(string(good), "example.test/old v1.0.0 h1:old\n", "") + "example.test/other v1.0.0 h1:other\n")
	if _, ok := onlyTargetAdditions(before, bad, allowed); ok {
		t.Fatal("unrelated/removal checksum mutation was accepted")
	}
}

func TestChecksumSumsEscapesModulePathAndVersion(t *testing.T) {
	got := checksumSums("example.test/Dep", "v1.2.3", downloadResult{Sum: "h1:sum", GoModSum: "h1:mod"})
	if !got["example.test/!dep v1.2.3 h1:sum"] || !got["example.test/!dep v1.2.3/go.mod h1:mod"] {
		t.Fatalf("escaped checksum rows = %#v", got)
	}
}

func TestMergeChecksumLinesPreservesExistingBytes(t *testing.T) {
	before := []byte("example.test/old v1.0.0 h1:old\r\n custom comment\n")
	got, err := mergeChecksumLines(before, []string{"example.test/dep v1.2.3 h1:module"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(got), string(before)) {
		t.Fatalf("merge changed existing go.sum bytes: %q", got)
	}
	if !strings.HasSuffix(string(got), "example.test/dep v1.2.3 h1:module\n") {
		t.Fatalf("merge omitted targeted checksum: %q", got)
	}
}

func TestAppendVerifiedChecksumLinesPreservesExistingBytes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "go.sum")
	before := []byte("example.test/old v1.0.0 h1:old\r\n")
	if err := os.WriteFile(path, before, 0o600); err != nil {
		t.Fatal(err)
	}
	changed, err := appendVerifiedChecksumLines(path, before, []string{"example.test/dep v1.2.3 h1:module"})
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("successful append was not reported as a source change")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(after), string(before)) {
		t.Fatalf("append changed existing go.sum bytes: %q", after)
	}
	if !strings.HasSuffix(string(after), "example.test/dep v1.2.3 h1:module\n") {
		t.Fatalf("append omitted targeted checksum: %q", after)
	}
}

func TestAppendVerifiedChecksumLinesReReadsConcurrentAddition(t *testing.T) {
	path := filepath.Join(t.TempDir(), "go.sum")
	stale := []byte("example.test/old v1.0.0 h1:old\n")
	if err := os.WriteFile(path, stale, 0o600); err != nil {
		t.Fatal(err)
	}
	concurrent := append(append([]byte(nil), stale...), []byte("example.test/other v1.0.0 h1:other")...)
	if err := os.WriteFile(path, concurrent, 0o600); err != nil {
		t.Fatal(err)
	}
	changed, err := appendVerifiedChecksumLines(path, stale, []string{"example.test/dep v1.2.3 h1:module"})
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("checksum append was not reported as a source change")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(after), string(concurrent)) {
		t.Fatalf("concurrent bytes were lost or altered: %q", after)
	}
	if !scratchSumHas(after, "example.test/dep v1.2.3 h1:module") {
		t.Fatalf("target checksum missing after append: %q", after)
	}
}

func TestAppendVerifiedChecksumLinesRollsBackItsExactPartialSuffix(t *testing.T) {
	path := filepath.Join(t.TempDir(), "go.sum")
	before := []byte("example.test/old v1.0.0 h1:old\n")
	if err := os.WriteFile(path, before, 0o600); err != nil {
		t.Fatal(err)
	}
	originalWriter := writeChecksumAppend
	writeChecksumAppend = func(file *os.File, data []byte) (int, error) {
		n, err := file.Write(data[:5])
		return n, errors.Join(err, io.ErrShortWrite)
	}
	t.Cleanup(func() { writeChecksumAppend = originalWriter })
	changed, err := appendVerifiedChecksumLines(path, before, []string{"example.test/dep v1.2.3 h1:module"})
	if err == nil {
		t.Fatal("short write was accepted")
	}
	if changed {
		t.Fatal("exact partial suffix should have been rolled back")
	}
	after, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(after) != string(before) {
		t.Fatalf("partial append rollback left mutation: %q", after)
	}
}

func TestDownloadChecksumReadsGoJSONAndStagedSum(t *testing.T) {
	goCommand, err := exec.LookPath("go")
	if err != nil {
		t.Skip("Go is unavailable")
	}
	moduleDir := t.TempDir()
	mod := []byte("module example.test/checksum-fixture\n\ngo 1.24.0\n\nrequire golang.org/x/mod v0.42.0\n")
	if err := os.WriteFile(filepath.Join(moduleDir, "go.mod"), mod, 0o600); err != nil {
		t.Fatal(err)
	}
	stage, err := stageModfile(moduleDir, mod, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(stage.modPath)
	defer os.Remove(stage.sumPath)
	env := setEnvironment(os.Environ(), "GOPROXY", "off")
	env = setEnvironment(env, "GOSUMDB", "off")
	env = setEnvironment(env, "GOTOOLCHAIN", "local")
	result, sum, err := downloadChecksum(context.Background(), goCommand, moduleDir, stage.modPath, checksumTarget{module: "golang.org/x/mod", version: "v0.42.0"}, env)
	if err != nil {
		// The module cache is required to keep this fixture offline.
		t.Skipf("pinned module is not available in the local cache: %v", err)
	}
	if result.Path != "golang.org/x/mod" || result.Version != "v0.42.0" || result.Sum == "" || result.GoModSum == "" {
		t.Fatalf("download JSON result = %#v", result)
	}
	allowed := checksumSums(result.Path, result.Version, result)
	if len(allowed) != 2 {
		t.Fatalf("allowed sums = %#v", allowed)
	}
	for line := range allowed {
		if !scratchSumHas(sum, line) {
			t.Errorf("staged go.sum omitted Go JSON checksum line %q", line)
		}
	}
}

func TestRecoverMissingChecksumPublishesOnlyTheVerifiedPinnedRows(t *testing.T) {
	goCommand, err := exec.LookPath("go")
	if err != nil {
		t.Skip("Go is unavailable")
	}
	moduleDir := t.TempDir()
	goMod := []byte("module example.test/checksum-fixture\n\ngo 1.24.0\n\nrequire golang.org/x/mod v0.42.0\n")
	goSum := []byte("example.test/unrelated v1.0.0 h1:preserve\n")
	if err := os.WriteFile(filepath.Join(moduleDir, "go.mod"), goMod, 0o600); err != nil {
		t.Fatal(err)
	}
	sumPath := filepath.Join(moduleDir, "go.sum")
	if err := os.WriteFile(sumPath, goSum, 0o600); err != nil {
		t.Fatal(err)
	}
	env := setEnvironment(os.Environ(), "GOWORK", "off")
	env = setEnvironment(env, "GOPROXY", "off")
	env = setEnvironment(env, "GOSUMDB", "off")
	env = setEnvironment(env, "GOTOOLCHAIN", "local")
	diagnostic := "missing go.sum entry for module providing package golang.org/x/mod/modfile (imported by example.test/checksum-fixture); to add: go get example.test/checksum-fixture"
	result, err := RecoverWithGo(context.Background(), moduleDir, moduleDir, diagnostic, goCommand, env)
	if err != nil {
		if strings.Contains(err.Error(), "module lookup disabled by GOPROXY=off") {
			t.Skipf("pinned module is not available in the local cache: %v", err)
		}
		t.Fatal(err)
	}
	if result.Action != "go-module-missing-checksum" || !result.Changed {
		t.Fatalf("repair result = %+v, want one applied checksum repair", result)
	}
	gotMod, err := os.ReadFile(filepath.Join(moduleDir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotMod, goMod) {
		t.Fatalf("repair changed go.mod: %q", gotMod)
	}
	gotSum, err := os.ReadFile(sumPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(gotSum, goSum) {
		t.Fatalf("repair did not preserve existing go.sum bytes: %q", gotSum)
	}
	added := strings.TrimPrefix(string(gotSum), string(goSum))
	addedLines := strings.Split(strings.TrimSpace(added), "\n")
	if len(addedLines) != 2 {
		t.Fatalf("repair added %d checksum rows, want module and go.mod sums: %q", len(addedLines), added)
	}
	for _, line := range addedLines {
		if !strings.HasPrefix(line, "golang.org/x/mod v0.42.0 h1:") && !strings.HasPrefix(line, "golang.org/x/mod v0.42.0/go.mod h1:") {
			t.Fatalf("repair added unrelated checksum row %q", line)
		}
	}
}
