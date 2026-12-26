//nolint:goconst // test data deliberately reuses stable path fixtures.
package buildinfo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/shell"
)

func TestIsStaleChecksCurrentFingerprint(t *testing.T) {
	originalFingerprint := Fingerprint
	t.Cleanup(func() {
		Fingerprint = originalFingerprint
	})

	root := t.TempDir()
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\n")
	writeTestFile(t, root, "internal/logx/logx.go", "package logx\n")

	t.Setenv(SourceRootEnvVar, root)
	t.Setenv(FingerprintPathsEnvVar, "cmd/vrooli,internal")

	current, err := CurrentFingerprint()
	if err != nil {
		t.Fatalf("CurrentFingerprint: %v", err)
	}
	Fingerprint = current
	if IsStale() {
		t.Fatalf("expected matching fingerprint to be fresh")
	}

	Fingerprint = "stale-fingerprint"
	if !IsStale() {
		t.Fatalf("expected mismatched fingerprint to be stale")
	}

	Fingerprint = "unknown"
	if !IsStale() {
		t.Fatalf("expected unknown fingerprint to be stale")
	}
}

func TestCheckStalenessReportsMetadata(t *testing.T) {
	originalFingerprint := Fingerprint
	t.Cleanup(func() {
		Fingerprint = originalFingerprint
	})

	root := t.TempDir()
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\n")
	writeTestFile(t, root, "internal/logx/logx.go", "package logx\n")

	t.Setenv(SourceRootEnvVar, root)
	t.Setenv(FingerprintPathsEnvVar, "cmd/vrooli,internal")
	current, err := CurrentFingerprint()
	if err != nil {
		t.Fatalf("CurrentFingerprint: %v", err)
	}

	Fingerprint = current
	status, err := CheckStaleness()
	if err != nil {
		t.Fatalf("CheckStaleness: %v", err)
	}
	if status.Stale {
		t.Fatalf("expected fresh status")
	}
	if status.Root != root {
		t.Fatalf("root = %q, want %q", status.Root, root)
	}
	if got, want := strings.Join(status.Targets, ","), "cmd/vrooli,internal"; got != want {
		t.Fatalf("targets = %q, want %q", got, want)
	}
	if status.CurrentFingerprint != current || status.EmbeddedFingerprint != current {
		t.Fatalf("status fingerprints = %+v, want %q", status, current)
	}
}

func TestCheckStalenessTreatsUnknownFingerprintAsStale(t *testing.T) {
	originalFingerprint := Fingerprint
	t.Cleanup(func() {
		Fingerprint = originalFingerprint
	})

	root := t.TempDir()
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\n")
	writeTestFile(t, root, "internal/logx/logx.go", "package logx\n")

	t.Setenv(SourceRootEnvVar, root)
	t.Setenv(FingerprintPathsEnvVar, "cmd/vrooli,internal")
	current, err := CurrentFingerprint()
	if err != nil {
		t.Fatalf("CurrentFingerprint: %v", err)
	}

	Fingerprint = "unknown"
	status, err := CheckStaleness()
	if err != nil {
		t.Fatalf("CheckStaleness: %v", err)
	}
	if !status.Stale {
		t.Fatalf("expected unknown fingerprint to be stale")
	}
	if status.Root != root {
		t.Fatalf("root = %q, want %q", status.Root, root)
	}
	if got, want := strings.Join(status.Targets, ","), "cmd/vrooli,internal"; got != want {
		t.Fatalf("targets = %q, want %q", got, want)
	}
	if status.CurrentFingerprint != current {
		t.Fatalf("current fingerprint = %q, want %q", status.CurrentFingerprint, current)
	}
	if status.EmbeddedFingerprint != "unknown" {
		t.Fatalf("embedded fingerprint = %q, want unknown", status.EmbeddedFingerprint)
	}
}

func TestCheckStalenessPropagatesFingerprintErrors(t *testing.T) {
	originalFingerprint := Fingerprint
	t.Cleanup(func() {
		Fingerprint = originalFingerprint
	})

	root := t.TempDir()
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\n")

	t.Setenv(SourceRootEnvVar, root)
	t.Setenv(FingerprintPathsEnvVar, "cmd/vrooli,internal")
	Fingerprint = "embedded"

	if _, err := CheckStaleness(); err == nil || !strings.Contains(err.Error(), "missing fingerprint targets: internal") {
		t.Fatalf("CheckStaleness error = %v", err)
	}
}

// stalenessTestEnv prepares a fake source tree + fake executable on disk and
// restores Fingerprint/executablePathFn on cleanup. Returns root, executable
// path (file written), and the computed currentFingerprint.
func stalenessTestEnv(t *testing.T) (root, executable, currentFingerprint string) {
	t.Helper()
	originalFingerprint := Fingerprint
	originalExecutablePathFn := executablePathFn
	t.Cleanup(func() {
		Fingerprint = originalFingerprint
		executablePathFn = originalExecutablePathFn
	})

	root = t.TempDir()
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")

	binDir := t.TempDir()
	executable = filepath.Join(binDir, "vrooli")
	if err := os.WriteFile(executable, []byte("stub"), 0o755); err != nil {
		t.Fatalf("write fake executable: %v", err)
	}
	executablePathFn = func() (string, error) { return executable, nil }

	t.Setenv(SourceRootEnvVar, root)
	t.Setenv(FingerprintPathsEnvVar, "cmd/vrooli,internal")

	cur, err := CurrentFingerprint()
	if err != nil {
		t.Fatalf("CurrentFingerprint: %v", err)
	}
	currentFingerprint = cur
	return root, executable, currentFingerprint
}

func TestCheckStaleness_HonorsSidecarWhenPresent(t *testing.T) {
	_, executable, current := stalenessTestEnv(t)

	// Embedded says "unknown" (would be Stale=true under the embedded path
	// alone), but the sidecar matches current source.
	Fingerprint = "unknown"
	if err := os.WriteFile(executable+".fp", []byte(current+"\n"), 0o644); err != nil {
		t.Fatalf("write sidecar: %v", err)
	}
	// Bump sidecar mtime so it is >= binary mtime.
	now := time.Now().Add(1 * time.Second)
	if err := os.Chtimes(executable+".fp", now, now); err != nil {
		t.Fatalf("chtimes sidecar: %v", err)
	}

	status, err := CheckStaleness()
	if err != nil {
		t.Fatalf("CheckStaleness: %v", err)
	}
	if status.Stale {
		t.Fatalf("expected Stale=false when sidecar matches; status=%+v", status)
	}
}

func TestCheckStaleness_IgnoresStaleSidecar(t *testing.T) {
	_, executable, current := stalenessTestEnv(t)

	// Embedded matches current — embedded path alone returns Stale=false.
	// Sidecar is wrong/stale; result should still be Stale=false (embedded
	// wins when sidecar doesn't match).
	Fingerprint = current
	if err := os.WriteFile(executable+".fp", []byte("0123456789abcdef\n"), 0o644); err != nil {
		t.Fatalf("write sidecar: %v", err)
	}
	now := time.Now().Add(1 * time.Second)
	_ = os.Chtimes(executable+".fp", now, now)

	status, err := CheckStaleness()
	if err != nil {
		t.Fatalf("CheckStaleness: %v", err)
	}
	if status.Stale {
		t.Fatalf("Stale=true with mismatched sidecar but matching embedded; status=%+v", status)
	}
}

func TestCheckStaleness_IgnoresSidecarOlderThanBinary(t *testing.T) {
	_, executable, current := stalenessTestEnv(t)

	// Embedded says "unknown"; sidecar matches but is older than the binary
	// (e.g. developer ran `make build` after the sidecar was written). We
	// must fall through to embedded compare → Stale=true.
	Fingerprint = "unknown"
	if err := os.WriteFile(executable+".fp", []byte(current+"\n"), 0o644); err != nil {
		t.Fatalf("write sidecar: %v", err)
	}
	old := time.Now().Add(-10 * time.Minute)
	if err := os.Chtimes(executable+".fp", old, old); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	newer := time.Now()
	if err := os.Chtimes(executable, newer, newer); err != nil {
		t.Fatalf("chtimes binary: %v", err)
	}

	status, err := CheckStaleness()
	if err != nil {
		t.Fatalf("CheckStaleness: %v", err)
	}
	if !status.Stale {
		t.Fatalf("expected Stale=true (sidecar older than binary, embedded=unknown); status=%+v", status)
	}
}

func TestRebuildAndReexec_WritesSidecarOnSuccess(t *testing.T) {
	_, executable := rebuildTestEnv(t)
	current, err := CurrentFingerprint()
	if err != nil {
		t.Fatalf("CurrentFingerprint: %v", err)
	}
	// V1 remains readable by source-only consumers, but the context-aware
	// self-rebuild path must replace it with a current versioned receipt.
	if err := WriteSidecarFingerprint(executable, current); err != nil {
		t.Fatalf("write legacy sidecar: %v", err)
	}

	goBuildFn = func(spec shell.Spec) error {
		args := spec.Args
		writeStubBinaryAt(args)
		return nil
	}
	execFn = func(argv0 string, argv []string, envv []string) error { return nil }

	if err := RebuildAndReexec([]string{"scenario", "list"}); err != nil {
		t.Fatalf("RebuildAndReexec: %v", err)
	}

	contents, err := os.ReadFile(executable + ".fp")
	if err != nil {
		t.Fatalf("read sidecar: %v", err)
	}
	if got := strings.TrimSpace(string(contents)); got != current {
		t.Fatalf("sidecar = %q, want %q", got, current)
	}
	receipt, err := ReadExecutableBuildReceipt(executable)
	if err != nil {
		t.Fatalf("read current build receipt: %v", err)
	}
	if receipt.Version != BuildReceiptVersion || receipt.SourceFingerprint != current || receipt.Context.Target != "./cmd/vrooli" || !isSHA256(receipt.Context.RuntimeHomeSnapshotDigest) || !SidecarMatchesExecutableBuildReceipt(executable, receipt) {
		t.Fatalf("legacy self-rebuild did not publish matching v%d runtime-home context receipt: %+v", BuildReceiptVersion, receipt)
	}
}
