//nolint:goconst // test data deliberately reuses stable path fixtures.
package buildinfo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/internal/shell"
)

func TestRebuildAndReexecDetectsLoop(t *testing.T) {
	originalFingerprint := Fingerprint
	originalGitCommit := GitCommit
	originalBuildTime := BuildTime
	originalGoBuildFn := goBuildFn
	originalExecFn := execFn
	originalNowFunc := nowFunc
	t.Cleanup(func() {
		Fingerprint = originalFingerprint
		GitCommit = originalGitCommit
		BuildTime = originalBuildTime
		goBuildFn = originalGoBuildFn
		execFn = originalExecFn
		nowFunc = originalNowFunc
	})

	root := t.TempDir()
	writeTestFile(t, root, "go.mod", "module example.com/test\n\ngo 1.21\n")
	writeTestFile(t, root, "cmd/vrooli/main.go", "package main\n")
	writeTestFile(t, root, "internal/buildinfo/buildinfo.go", "package buildinfo\n")

	t.Setenv(SourceRootEnvVar, root)
	t.Setenv(FingerprintPathsEnvVar, "cmd/vrooli,internal")
	current, err := CurrentFingerprint()
	if err != nil {
		t.Fatalf("CurrentFingerprint: %v", err)
	}
	t.Setenv(RebuildLoopEnvVar, current)

	goBuildCalled := false
	goBuildFn = func(spec shell.Spec) error {
		goBuildCalled = true
		return nil
	}
	execCalled := false
	execFn = func(argv0 string, argv []string, envv []string) error {
		execCalled = true
		return nil
	}

	if err := RebuildAndReexec([]string{"scenario", "list"}); err == nil {
		t.Fatalf("expected rebuild loop error")
	}
	if goBuildCalled {
		t.Fatalf("goBuildFn should not be called when rebuild loop is detected")
	}
	if execCalled {
		t.Fatalf("execFn should not be called when rebuild loop is detected")
	}
}

type testRebuildObservation struct {
	events  []string
	flushed bool
	onFlush func()
}

func (*testRebuildObservation) Async() {}
func (a *testRebuildObservation) Event(stage, reason string) {
	a.events = append(a.events, stage+"/"+reason)
}

func (a *testRebuildObservation) Flush() {
	a.flushed = true
	if a.onFlush != nil {
		a.onFlush()
	}
}

func TestRebuildAndReexecBuildsCapturedBytesDuringRootSourceMutation(t *testing.T) {
	root, executable := rebuildTestEnv(t)
	mainPath := filepath.Join(root, "cmd", "vrooli", "main.go")
	capturedFingerprint, err := ComputeSourceFingerprintForPaths(root, "cmd/vrooli", "internal")
	if err != nil {
		t.Fatal(err)
	}
	originalExecFn := execFn
	t.Cleanup(func() { execFn = originalExecFn })
	execCalled := false
	execFn = func(string, []string, []string) error {
		execCalled = true
		return nil
	}
	goBuildFn = func(spec shell.Spec) error {
		dir, args := spec.Dir, spec.Args
		if dir == root {
			t.Fatal("root CLI compiler ran against the mutable checkout")
		}
		captured, readErr := os.ReadFile(filepath.Join(dir, "cmd", "vrooli", "main.go"))
		if readErr != nil || string(captured) != "package main\n" {
			t.Fatalf("compiler snapshot source = %q (%v), want captured source A", captured, readErr)
		}
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "-o" {
				if err := os.WriteFile(args[i+1], []byte("stub binary"), 0o755); err != nil {
					return err
				}
				return os.WriteFile(mainPath, []byte("package main\n// changed while compiling\n"), 0o644)
			}
		}
		return errors.New("go build did not receive -o")
	}
	if err := RebuildAndReexec([]string{"scenario", "list"}); err != nil {
		t.Fatalf("RebuildAndReexec: %v", err)
	}
	if !execCalled {
		t.Fatal("self-rebuild did not exec the binary built from its captured snapshot")
	}
	if got, readErr := os.ReadFile(executable); readErr != nil || string(got) != "stub binary" {
		t.Fatalf("published binary = %q (%v), want captured source A build", got, readErr)
	}
	if !SidecarMatches(executable, capturedFingerprint) {
		t.Fatalf("published sidecar does not match captured source A %q", capturedFingerprint)
	}
	currentFingerprint, err := ComputeSourceFingerprintForPaths(root, "cmd/vrooli", "internal")
	if err != nil {
		t.Fatal(err)
	}
	if currentFingerprint == capturedFingerprint {
		t.Fatal("fixture mutation did not change live source identity")
	}
}

func TestRebuildAndReexecPinsGOENVAcrossReceiptAndCompiler(t *testing.T) {
	_, executable := rebuildTestEnv(t)
	config := filepath.Join(t.TempDir(), "go-env")
	if err := os.WriteFile(config, []byte("GOEXPERIMENT=fieldtrack\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOENV", config)
	t.Setenv("GOEXPERIMENT", "")
	const receiptSetting = "fieldtrack"
	const changedSetting = "noloopvar"
	originalExec := execFn
	t.Cleanup(func() { execFn = originalExec })
	var capturedGoEnvDir, capturedSnapshotDir string
	execFn = func(string, []string, []string) error {
		for _, path := range []string{capturedGoEnvDir, capturedSnapshotDir} {
			if path == "" {
				t.Fatal("self-rebuild exec ran before the build inputs were observed")
			}
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("captured build input %s still exists before exec: %v", path, err)
			}
		}
		return nil
	}
	moduleSource := goEnvSetting(t, "go", t.TempDir(), os.Environ(), "GOPROXY")
	var observedSetting string
	var observedContext string
	goBuildFn = func(spec shell.Spec) error {
		pinnedPath := explicitEnvironmentValue(spec.Env, false, "GOENV")
		if pinnedPath == "" || pinnedPath == "off" || pinnedPath == config {
			t.Fatalf("self-rebuild GOENV = %q, want captured snapshot file", pinnedPath)
		}
		capturedGoEnvDir = filepath.Dir(filepath.Dir(pinnedPath))
		capturedSnapshotDir = spec.Dir
		if filepath.Clean(pinnedPath) != filepath.Join(spec.Dir, ".go-env", "go.env") {
			t.Fatalf("self-rebuild GOENV = %q, want snapshot-rebound file %s", pinnedPath, filepath.Join(spec.Dir, ".go-env", "go.env"))
		}
		// Mutate the selected source GOENV after snapshot capture. The compiler
		// must still read the original bytes copied into the immutable snapshot.
		if err := os.WriteFile(config, []byte("GOEXPERIMENT="+changedSetting+"\n"), 0o600); err != nil {
			return err
		}
		observedSetting = goEnvSetting(t, spec.Name, spec.Dir, spec.Env, "GOEXPERIMENT")
		// The compile may fetch nothing. That is the one difference: the receipt
		// names this computer's own module source, or no program would match it.
		if source := goEnvSetting(t, spec.Name, spec.Dir, spec.Env, "GOPROXY"); source != "off" {
			t.Fatalf("self-rebuild may fetch modules from %q", source)
		}
		recorded := replaceEnvironmentValue(spec.Env, "GOPROXY", moduleSource)
		context, err := ResolveGoBuildContext(GoBuildContextOptions{
			Context: context.Background(), Root: spec.Dir, GoCommand: spec.Name,
			Environment: recorded, Target: "./cmd/vrooli", BuildFlags: []string{"-trimpath"},
			IncludeRuntimeHomeAuthority: true,
		})
		if err != nil {
			return fmt.Errorf("resolve compiler-side build context: %w", err)
		}
		observedContext, err = context.Fingerprint()
		if err != nil {
			return err
		}
		for i, arg := range spec.Args {
			if arg == "-o" && i+1 < len(spec.Args) {
				return os.WriteFile(spec.Args[i+1], []byte("pinned-goenv-binary"), 0o755)
			}
		}
		return errors.New("go build did not receive -o")
	}
	if err := RebuildAndReexec([]string{"scenario", "list"}); err != nil {
		t.Fatalf("RebuildAndReexec: %v", err)
	}
	if observedSetting != receiptSetting {
		t.Fatalf("compiler effective GOEXPERIMENT = %q after pinned GOENV mutation, want captured value %q", observedSetting, receiptSetting)
	}
	receipt, err := ReadExecutableBuildReceipt(executable)
	if err != nil {
		t.Fatalf("read self-rebuild receipt: %v", err)
	}
	if observedContext != receipt.ContextFingerprint {
		t.Fatalf("compiler context %s differs from published receipt %s", observedContext, receipt.ContextFingerprint)
	}
	if got, err := os.ReadFile(executable); err != nil || string(got) != "pinned-goenv-binary" {
		t.Fatalf("published binary = %q (%v)", got, err)
	}
}

func TestRebuildAndReexecFailsClosedForEffectiveGOFLAGSOverlay(t *testing.T) {
	root, executable := rebuildTestEnv(t)
	writeTestFile(t, root, "replacement.go", "package main\nfunc main() {}\n")
	overlay := filepath.Join(root, "overlay.json")
	writeTestFile(t, root, "overlay.json", `{"Replace":{"`+filepath.Join(root, "cmd", "vrooli", "main.go")+`":"`+filepath.Join(root, "replacement.go")+`"}}`)
	t.Setenv("GOFLAGS", "-overlay="+overlay)
	if err := os.WriteFile(executable, []byte("previous-binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	var compilerCalls, execCalls int
	goBuildFn = func(shell.Spec) error { compilerCalls++; return nil }
	execFn = func(string, []string, []string) error { execCalls++; return nil }
	err := RebuildAndReexec([]string{"scenario", "list"})
	var unsupported UncapturableGoOverlayError
	if !errors.As(err, &unsupported) || unsupported.Descriptor != overlay {
		t.Fatalf("RebuildAndReexec overlay error = %v, want typed error for %s", err, overlay)
	}
	if compilerCalls != 0 || execCalls != 0 {
		t.Fatalf("compiler/exec calls = %d/%d despite uncaptured GOFLAGS overlay", compilerCalls, execCalls)
	}
	if got, err := os.ReadFile(executable); err != nil || string(got) != "previous-binary" {
		t.Fatalf("existing executable = %q (%v), want preserved executable", got, err)
	}
}

func TestRebuildAndReexecFailsClosedForMutableGoToolExecHelper(t *testing.T) {
	_, executable := rebuildTestEnv(t)
	helper := filepath.Join(t.TempDir(), "toolexec")
	t.Setenv("GOFLAGS", "-toolexec="+helper)
	if err := os.WriteFile(executable, []byte("previous executable"), 0o755); err != nil {
		t.Fatal(err)
	}
	originalFingerprint, originalContext := Fingerprint, BuildContextFingerprint
	Fingerprint, BuildContextFingerprint = "stale-source", "stale-context"
	t.Cleanup(func() { Fingerprint, BuildContextFingerprint = originalFingerprint, originalContext })
	buildCalled, execCalled := false, false
	goBuildFn = func(shell.Spec) error { buildCalled = true; return nil }
	execFn = func(string, []string, []string) error { execCalled = true; return nil }
	for _, body := range []string{"#!/bin/sh\nexit 0\n", "#!/bin/sh\nprintf changed\nexit 0\n"} {
		if err := os.WriteFile(helper, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		err := RebuildAndReexec([]string{"scenario", "list"})
		var unsupported UncapturableGoToolExecError
		if !errors.As(err, &unsupported) || unsupported.Command != helper {
			t.Fatalf("RebuildAndReexec error = %v, want typed fail-closed error for helper %s", err, helper)
		}
	}
	if buildCalled || execCalled {
		t.Fatalf("mutable -toolexec helper reached build or exec: build=%t exec=%t", buildCalled, execCalled)
	}
	if got, err := os.ReadFile(executable); err != nil || string(got) != "previous executable" {
		t.Fatalf("previous executable = %q (%v)", got, err)
	}
}
