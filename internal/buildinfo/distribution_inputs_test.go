package buildinfo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/repo-contract-go/repocontracttest"

	"github.com/vrooli/vrooli/internal/shell"
)

func TestBuildDistributionFailsClosedForEffectiveGOFLAGSOverlay(t *testing.T) {
	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nfunc main() {}\n")
	writeTestFile(t, root, "cli/manifest_embed.go", "package manifest\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")
	replacement := filepath.Join(root, "replacement.go")
	writeTestFile(t, root, "replacement.go", "package main\nfunc main() {}\n")
	overlay := filepath.Join(root, "overlay.json")
	writeTestFile(t, root, "overlay.json", `{"Replace":{"`+filepath.Join(root, "cmd", "vrooli", "main.go")+`":"`+replacement+`"}}`)
	t.Setenv("GOFLAGS", "-overlay="+overlay)
	output := filepath.Join(t.TempDir(), "vrooli-linux")
	if err := os.WriteFile(output, []byte("previous-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	var compilerCalls int
	originalRun := distributionRun
	t.Cleanup(func() { distributionRun = originalRun })
	distributionRun = func(shell.Spec) error { compilerCalls++; return nil }
	_, err := BuildDistribution(context.Background(), DistributionBuildOptions{
		Root: root, Output: output, Target: DistributionTarget{OS: "linux", Arch: "amd64"},
	})
	var unsupported UncapturableGoOverlayError
	if !errors.As(err, &unsupported) || unsupported.Descriptor != overlay {
		t.Fatalf("BuildDistribution overlay error = %v, want typed error for %s", err, overlay)
	}
	if compilerCalls != 0 {
		t.Fatalf("distribution compiler ran %d times despite an uncaptured GOFLAGS overlay", compilerCalls)
	}
	if got, err := os.ReadFile(output); err != nil || string(got) != "previous-binary" {
		t.Fatalf("existing distribution artifact = %q (%v), want preserved artifact", got, err)
	}
}

func TestBuildDistributionFailsClosedForMutableGoToolExecHelper(t *testing.T) {
	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nfunc main() {}\n")
	writeTestFile(t, root, "cli/manifest_embed.go", "package manifest\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")
	helper := filepath.Join(t.TempDir(), "toolexec")
	if err := os.WriteFile(helper, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOFLAGS", "-toolexec="+helper)
	output := filepath.Join(t.TempDir(), "vrooli-linux")
	if err := os.WriteFile(output, []byte("previous-artifact"), 0o755); err != nil {
		t.Fatal(err)
	}
	originalRun := distributionRun
	t.Cleanup(func() { distributionRun = originalRun })
	buildCalled := false
	distributionRun = func(shell.Spec) error { buildCalled = true; return nil }
	for _, body := range []string{"#!/bin/sh\nexit 0\n", "#!/bin/sh\nprintf changed\nexit 0\n"} {
		if err := os.WriteFile(helper, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		_, err := BuildDistribution(context.Background(), DistributionBuildOptions{
			Root: root, Output: output, Target: DistributionTarget{OS: "linux", Arch: "amd64"},
		})
		var unsupported UncapturableGoToolExecError
		if !errors.As(err, &unsupported) || unsupported.Command != helper {
			t.Fatalf("distribution error = %v, want typed fail-closed error for helper %s", err, helper)
		}
	}
	if buildCalled {
		t.Fatal("distribution invoked compiler while -toolexec helper was mutable and uncaptured")
	}
	if got, err := os.ReadFile(output); err != nil || string(got) != "previous-artifact" {
		t.Fatalf("previous artifact = %q (%v)", got, err)
	}
}

func TestBuildDistributionReceiptBindsWindowsOverlay(t *testing.T) {
	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "go.sum", "")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\nimport _ \"example.com/test/internal/safeguards/pstore-observability\"\nfunc main() {}\n")
	writeTestFile(t, root, "cli/manifest_embed.go", "package manifest\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")
	writeTestFile(t, root, "internal/safeguards/pstore-observability/handler.go", "package pstore\n")
	writeTestFile(t, root, "internal/buildinfo/testdata/pstore_observability_windows.go", "package pstore\n")
	buildFixtureWithInvocation(t, GoBuildContextOptions{
		Root: root, GoCommand: "go", Environment: []string{"GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0", "GOWORK=off", "GOTOOLCHAIN=local", "GOFLAGS="},
		Target: "./cmd/vrooli", BuildFlags: []string{"-trimpath", "-buildvcs=false"},
		Overlays: []GoOverlayEntry{{
			ReplacedPath:    filepath.Join(root, "internal", "safeguards", "pstore-observability", "handler.go"),
			ReplacementPath: filepath.Join(root, "internal", "buildinfo", "testdata", "pstore_observability_windows.go"),
		}},
	})
	output := filepath.Join(t.TempDir(), "vrooli_windows_amd64.exe")
	originalRun := distributionRun
	t.Cleanup(func() { distributionRun = originalRun })
	var observed shell.Spec
	distributionRun = func(spec shell.Spec) error {
		observed = spec
		for i, arg := range spec.Args {
			if arg == "-o" && i+1 < len(spec.Args) {
				return os.WriteFile(spec.Args[i+1], []byte("fixture binary"), 0o755)
			}
		}
		t.Fatal("go build did not receive -o")
		return nil
	}
	artifact, err := BuildDistribution(context.Background(), DistributionBuildOptions{
		Root: root, Output: output, Target: DistributionTarget{OS: "windows", Arch: "amd64"},
	})
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := ReadExecutableBuildReceipt(output)
	if err != nil {
		t.Fatal(err)
	}
	if receipt.Context.GOOS != "windows" || receipt.Context.GOARCH != "amd64" || receipt.Context.CGOEnabled != "0" {
		t.Fatalf("Windows receipt target = %s/%s CGO=%s", receipt.Context.GOOS, receipt.Context.GOARCH, receipt.Context.CGOEnabled)
	}
	if receipt.Context.OverlayDigest == "" || !strings.Contains(strings.Join(observed.Args, " "), "-overlay") {
		t.Fatalf("Windows overlay was not bound to build context: digest=%q args=%q", receipt.Context.OverlayDigest, observed.Args)
	}
	if artifact.ContextFingerprint != receipt.ContextFingerprint || !SidecarMatchesExecutableBuildReceipt(output, receipt) {
		t.Fatal("Windows artifact and its sidecar did not preserve overlay context")
	}
}

func TestBuildDistributionBuildsAndReceiptsCapturedBytesDuringCompilationMutation(t *testing.T) {
	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "go.sum", "")
	mainPath := filepath.Join(root, "cmd", "vrooli", "main.go")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\n")
	writeTestFile(t, root, "cli/manifest_embed.go", "package manifest\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")
	output := filepath.Join(t.TempDir(), "vrooli-linux")
	if err := os.WriteFile(output, []byte("previous artifact"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(output+".fp", []byte("previous fingerprint\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	capturedFingerprint, err := ComputeSourceFingerprintForPaths(root, FingerprintTargetsForExecutable("vrooli")...)
	if err != nil {
		t.Fatal(err)
	}
	originalRun := distributionRun
	t.Cleanup(func() { distributionRun = originalRun })
	distributionRun = func(spec shell.Spec) error {
		if spec.Dir == root {
			t.Fatal("distribution compiler ran against the mutable checkout")
		}
		captured, readErr := os.ReadFile(filepath.Join(spec.Dir, "cmd", "vrooli", "main.go"))
		if readErr != nil || string(captured) != "package main\n" {
			t.Fatalf("compiler snapshot source = %q (%v), want captured source A", captured, readErr)
		}
		for i, arg := range spec.Args {
			if arg == "-o" && i+1 < len(spec.Args) {
				if err := os.WriteFile(spec.Args[i+1], []byte("compiled captured source A"), 0o755); err != nil {
					return err
				}
				return os.WriteFile(mainPath, []byte("package main\n// changed while compiling\n"), 0o644)
			}
		}
		t.Fatal("go build did not receive -o")
		return nil
	}
	artifact, err := BuildDistribution(context.Background(), DistributionBuildOptions{
		Root: root, Output: output, Target: DistributionTarget{OS: "linux", Arch: "amd64"},
	})
	if err != nil {
		t.Fatalf("BuildDistribution: %v", err)
	}
	if got, readErr := os.ReadFile(output); readErr != nil || string(got) != "compiled captured source A" {
		t.Fatalf("published artifact = %q (err %v), want captured source A", got, readErr)
	}
	if artifact.Fingerprint != capturedFingerprint || !SidecarMatches(output, capturedFingerprint) {
		t.Fatalf("published source receipt = %q, want captured source A %q", artifact.Fingerprint, capturedFingerprint)
	}
	currentFingerprint, err := ComputeSourceFingerprintForPaths(root, FingerprintTargetsForExecutable("vrooli")...)
	if err != nil {
		t.Fatal(err)
	}
	if currentFingerprint == artifact.Fingerprint {
		t.Fatal("fixture mutation did not change live source identity")
	}
	receipt, err := ReadExecutableBuildReceipt(output)
	if err != nil || receipt.SourceFingerprint != artifact.Fingerprint || !SidecarMatchesExecutableBuildReceipt(output, receipt) {
		t.Fatalf("captured receipt = %+v (%v), artifact source=%q", receipt, err, artifact.Fingerprint)
	}
}

func TestBuildDistributionCapturesMutationMadeBeforeBuild(t *testing.T) {
	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	mainPath := filepath.Join(root, "cmd", "vrooli", "main.go")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\n// initial\n")
	writeTestFile(t, root, "cli/manifest_embed.go", "package manifest\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")
	if err := os.WriteFile(mainPath, []byte("package main\n// changed before capture\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wantFingerprint, err := ComputeSourceFingerprintForPaths(root, FingerprintTargetsForExecutable("vrooli")...)
	if err != nil {
		t.Fatal(err)
	}
	originalRun := distributionRun
	t.Cleanup(func() { distributionRun = originalRun })
	distributionRun = func(spec shell.Spec) error {
		got, readErr := os.ReadFile(filepath.Join(spec.Dir, "cmd", "vrooli", "main.go"))
		if readErr != nil || string(got) != "package main\n// changed before capture\n" {
			t.Fatalf("captured source = %q (%v), want pre-build mutation", got, readErr)
		}
		for i, arg := range spec.Args {
			if arg == "-o" && i+1 < len(spec.Args) {
				return os.WriteFile(spec.Args[i+1], []byte("compiled pre-capture mutation"), 0o755)
			}
		}
		return errors.New("go build did not receive -o")
	}
	output := filepath.Join(t.TempDir(), "vrooli-linux")
	artifact, err := BuildDistribution(context.Background(), DistributionBuildOptions{
		Root: root, Output: output, Target: DistributionTarget{OS: "linux", Arch: "amd64"},
	})
	if err != nil {
		t.Fatalf("BuildDistribution: %v", err)
	}
	if artifact.Fingerprint != wantFingerprint || !SidecarMatches(output, wantFingerprint) {
		t.Fatalf("receipt fingerprint = %q, want pre-capture source %q", artifact.Fingerprint, wantFingerprint)
	}
	if got, readErr := os.ReadFile(output); readErr != nil || string(got) != "compiled pre-capture mutation" {
		t.Fatalf("artifact = %q (%v), want compilation of pre-capture mutation", got, readErr)
	}
}
