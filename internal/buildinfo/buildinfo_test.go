//nolint:goconst // test data deliberately reuses stable path fixtures.
package buildinfo

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/vrooli/repo-contract-go/repocontracttest"
)

// AI_CHECK: GO_MIGRATION_TEST_QUALITY=5 | LAST: 2026-04-11

func TestComputeSourceFingerprintDetectsChanges(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "cmd/vrooli-api/main.go", "package main\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")

	original, err := ComputeSourceFingerprintForPaths(root, "cmd/vrooli-api", "internal")
	if err != nil {
		t.Fatalf("compute fingerprint: %v", err)
	}

	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n// updated\n")

	updated, err := ComputeSourceFingerprintForPaths(root, "cmd/vrooli-api", "internal")
	if err != nil {
		t.Fatalf("compute updated fingerprint: %v", err)
	}

	if original == updated {
		t.Fatalf("expected fingerprint to change after source modification")
	}
}

func TestComputeSourceFingerprintUsesWholeRoot(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\n")
	writeTestFile(t, root, "internal/logx/logx.go", "package logx\n")

	got, err := ComputeSourceFingerprint(root)
	if err != nil {
		t.Fatalf("ComputeSourceFingerprint: %v", err)
	}

	want, err := ComputeSourceFingerprintForPaths(root)
	if err != nil {
		t.Fatalf("ComputeSourceFingerprintForPaths: %v", err)
	}

	if got != want {
		t.Fatalf("fingerprint = %s, want %s", got, want)
	}
}

func TestComputeSourceFingerprintReportIncludesMetadata(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\n")
	writeTestFile(t, root, "internal/logx/logx.go", "package logx\n")

	report, err := ComputeSourceFingerprintReport(root, FingerprintOptions{
		RequireExistingTargets: true,
		RequireGoFiles:         true,
	}, "cmd/vrooli", "internal")
	if err != nil {
		t.Fatalf("ComputeSourceFingerprintReport: %v", err)
	}
	if report.Root != root {
		t.Fatalf("report root = %q, want %q", report.Root, root)
	}
	if got, want := strings.Join(report.Targets, ","), "cmd/vrooli,internal"; got != want {
		t.Fatalf("targets = %q, want %q", got, want)
	}
	if report.MatchedFiles != 2 {
		t.Fatalf("matched files = %d, want 2", report.MatchedFiles)
	}
	if len(report.MissingTargets) != 0 {
		t.Fatalf("missing targets = %v, want none", report.MissingTargets)
	}
	if len(report.Fingerprint) != 64 {
		t.Fatalf("fingerprint length = %d, want 64", len(report.Fingerprint))
	}
}

func TestComputeSourceFingerprintForPathsSkipsMissingTargets(t *testing.T) {
	root := t.TempDir()

	got, err := ComputeSourceFingerprintForPaths(root, "missing")
	if err != nil {
		t.Fatalf("ComputeSourceFingerprintForPaths: %v", err)
	}

	want, err := ComputeSourceFingerprint(root)
	if err != nil {
		t.Fatalf("ComputeSourceFingerprint: %v", err)
	}

	if got != want {
		t.Fatalf("fingerprint = %s, want %s", got, want)
	}
}

func TestComputeSourceFingerprintReportRejectsMissingTargetsWhenStrict(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\n")

	_, err := ComputeSourceFingerprintReport(root, FingerprintOptions{
		RequireExistingTargets: true,
	}, "cmd/vrooli", "internal")
	if err == nil || !strings.Contains(err.Error(), "missing fingerprint targets: internal") {
		t.Fatalf("ComputeSourceFingerprintReport error = %v", err)
	}
	var typedErr MissingTargetsError
	if !errors.As(err, &typedErr) {
		t.Fatalf("expected MissingTargetsError, got %T", err)
	}
	if strings.Join(typedErr.Targets, ",") != "internal" {
		t.Fatalf("targets = %v", typedErr.Targets)
	}
}

func TestComputeSourceFingerprintForPathsIgnoresNonGoFiles(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "cmd/vrooli-api/main.go", "package main\n")
	writeTestFile(t, root, "cmd/vrooli-api/README.md", "ignored")

	original, err := ComputeSourceFingerprintForPaths(root, "cmd/vrooli-api")
	if err != nil {
		t.Fatalf("compute fingerprint: %v", err)
	}

	writeTestFile(t, root, "cmd/vrooli-api/README.md", "still ignored")

	updated, err := ComputeSourceFingerprintForPaths(root, "cmd/vrooli-api")
	if err != nil {
		t.Fatalf("compute updated fingerprint: %v", err)
	}

	if original != updated {
		t.Fatalf("expected fingerprint to ignore non-Go file changes")
	}
}

func TestComputeSourceFingerprintReportRejectsTargetsWithoutGoFilesWhenStrict(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "docs/README.md", "ignored\n")

	_, err := ComputeSourceFingerprintReport(root, FingerprintOptions{
		RequireExistingTargets: true,
		RequireGoFiles:         true,
	}, "docs")
	if err == nil || !strings.Contains(err.Error(), "no Go files matched") {
		t.Fatalf("ComputeSourceFingerprintReport error = %v", err)
	}
	var typedErr NoGoFilesMatchedError
	if !errors.As(err, &typedErr) {
		t.Fatalf("expected NoGoFilesMatchedError, got %T", err)
	}
	if typedErr.Root != root {
		t.Fatalf("root = %q, want %q", typedErr.Root, root)
	}
}

func TestComputeSourceFingerprintForPathsRequiresRootDir(t *testing.T) {
	if _, err := ComputeSourceFingerprintForPaths("   ", "internal"); err == nil {
		t.Fatalf("expected blank root directory to fail")
	}
}

func TestComputeSourceFingerprintForPathsRejectsAbsoluteTarget(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "cmd", "vrooli", "main.go")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\n")

	if _, err := ComputeSourceFingerprintForPaths(root, target); err == nil || !strings.Contains(err.Error(), "must be relative") {
		t.Fatalf("ComputeSourceFingerprintForPaths error = %v", err)
	}
}

func TestComputeSourceFingerprintForPathsRejectsEscapingTarget(t *testing.T) {
	root := t.TempDir()

	if _, err := ComputeSourceFingerprintForPaths(root, "../outside"); err == nil || !strings.Contains(err.Error(), "escapes repository root") {
		t.Fatalf("ComputeSourceFingerprintForPaths error = %v", err)
	}
}

func TestComputeSourceFingerprintForPathsSkipsKnownBuildArtifacts(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\n")
	writeTestFile(t, root, ".git/ignored.go", "package ignored\n")
	writeTestFile(t, root, ".vrooli/build/generated.go", "package generated\n")

	original, err := ComputeSourceFingerprint(root)
	if err != nil {
		t.Fatalf("ComputeSourceFingerprint: %v", err)
	}

	writeTestFile(t, root, ".git/ignored.go", "package ignored\n// changed\n")
	writeTestFile(t, root, ".vrooli/build/generated.go", "package generated\n// changed\n")

	updated, err := ComputeSourceFingerprint(root)
	if err != nil {
		t.Fatalf("ComputeSourceFingerprint: %v", err)
	}

	if original != updated {
		t.Fatalf("fingerprint should ignore skipped directories: %s != %s", original, updated)
	}
}

func TestComputeSourceFingerprintIncludesGoPackagesNamedCoverage(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "api/internal/checks/coverage/check.go", "package coverage\nconst Value = 1\n")
	first, err := ComputeSourceFingerprintForPaths(root, "api")
	if err != nil {
		t.Fatalf("fingerprint source: %v", err)
	}
	writeTestFile(t, root, "api/internal/checks/coverage/check.go", "package coverage\nconst Value = 2\n")
	second, err := ComputeSourceFingerprintForPaths(root, "api")
	if err != nil {
		t.Fatalf("fingerprint edited source: %v", err)
	}
	if first == second {
		t.Fatal("Go source under a coverage package was omitted from the fingerprint")
	}
}

func TestComputeSourceFingerprintErrorsOnUnreadableFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		repocontracttest.SkipPlatform(t, "permissions differ on Windows")
	}

	root := t.TempDir()
	path := filepath.Join(root, "cmd", "vrooli-api")
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	target := filepath.Join(path, "main.go")
	if err := os.WriteFile(target, []byte("package main\n"), 0o200); err != nil {
		t.Fatalf("write unreadable file: %v", err)
	}

	if _, err := ComputeSourceFingerprintForPaths(root, "cmd/vrooli-api"); err == nil {
		t.Fatalf("expected unreadable Go file to fail fingerprinting")
	}
}

func TestCurrentFingerprintUsesConfiguredPaths(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "cmd/vrooli-api/main.go", "package main\n")
	writeTestFile(t, root, "internal/logx/logx.go", "package logx\n")
	writeTestFile(t, root, "packages/ignored/main.go", "package ignored\n")

	t.Setenv(SourceRootEnvVar, root)
	t.Setenv(FingerprintPathsEnvVar, "cmd/vrooli-api,internal")

	current, err := CurrentFingerprint()
	if err != nil {
		t.Fatalf("current fingerprint: %v", err)
	}

	expected, err := ComputeSourceFingerprintForPaths(root, "cmd/vrooli-api", "internal")
	if err != nil {
		t.Fatalf("expected fingerprint: %v", err)
	}

	if current != expected {
		t.Fatalf("CurrentFingerprint mismatch: got %s want %s", current, expected)
	}
}

func TestCurrentFingerprintReportUsesStrictTargetValidation(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\n")

	t.Setenv(SourceRootEnvVar, root)
	t.Setenv(FingerprintPathsEnvVar, "cmd/vrooli,internal")

	if _, err := CurrentFingerprintReport(); err == nil || !strings.Contains(err.Error(), "missing fingerprint targets: internal") {
		t.Fatalf("CurrentFingerprintReport error = %v", err)
	}
}

func TestFingerprintTargetsUsesConfiguredPaths(t *testing.T) {
	t.Setenv(FingerprintPathsEnvVar, " internal , ./cmd/vrooli ")

	targets, err := fingerprintTargets()
	if err != nil {
		t.Fatalf("fingerprintTargets: %v", err)
	}

	if got, want := strings.Join(targets, ","), "cmd/vrooli,internal"; got != want {
		t.Fatalf("targets = %q, want %q", got, want)
	}
}

func TestFingerprintTargetsRejectsBlankConfiguredPaths(t *testing.T) {
	t.Setenv(FingerprintPathsEnvVar, " , ")

	if _, err := fingerprintTargets(); err == nil {
		t.Fatalf("expected blank fingerprint target configuration to fail")
	}
}

func TestComputeSourceFingerprintReport_DumpsDebugWhenEnabled(t *testing.T) {
	originalWriter := debugWriter
	t.Cleanup(func() { debugWriter = originalWriter })

	root := t.TempDir()
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")

	var buf strings.Builder
	debugWriter = &buf
	t.Setenv(FingerprintDebugEnvVar, "1")

	report, err := ComputeSourceFingerprintReport(root, FingerprintOptions{}, "cmd/vrooli", "internal")
	if err != nil {
		t.Fatalf("ComputeSourceFingerprintReport: %v", err)
	}
	output := buf.String()
	if !strings.Contains(output, "fingerprint="+report.Fingerprint) {
		t.Fatalf("debug dump missing fingerprint header: %q", output)
	}
	if !strings.Contains(output, "cmd/vrooli/main.go ") {
		t.Fatalf("debug dump missing cmd/vrooli/main.go: %q", output)
	}
	if !strings.Contains(output, "internal/buildinfo/buildinfo.go ") {
		t.Fatalf("debug dump missing internal/buildinfo/buildinfo.go: %q", output)
	}
	// Lines must be sorted by relative path.
	lines := strings.Split(strings.TrimSpace(output), "\n")
	var paths []string
	for _, line := range lines {
		if strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) > 0 {
			paths = append(paths, fields[0])
		}
	}
	for i := 1; i < len(paths); i++ {
		if paths[i] < paths[i-1] {
			t.Fatalf("debug dump not sorted: %v", paths)
		}
	}
}

func TestComputeSourceFingerprintReport_DumpsNothingWhenDisabled(t *testing.T) {
	originalWriter := debugWriter
	t.Cleanup(func() { debugWriter = originalWriter })

	root := t.TempDir()
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\n")

	var buf strings.Builder
	debugWriter = &buf
	t.Setenv(FingerprintDebugEnvVar, "")

	if _, err := ComputeSourceFingerprintReport(root, FingerprintOptions{}, "cmd/vrooli"); err != nil {
		t.Fatalf("ComputeSourceFingerprintReport: %v", err)
	}
	if buf.Len() != 0 {
		t.Fatalf("expected no debug output, got %q", buf.String())
	}

	t.Setenv(FingerprintDebugEnvVar, "0")
	if _, err := ComputeSourceFingerprintReport(root, FingerprintOptions{}, "cmd/vrooli"); err != nil {
		t.Fatalf("ComputeSourceFingerprintReport: %v", err)
	}
	if buf.Len() != 0 {
		t.Fatalf("env=0 should disable dump, got %q", buf.String())
	}
}

func writeTestFile(t *testing.T, root, rel, contents string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
