package nodebootstrap

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	projectsetup "github.com/vrooli/vrooli/internal/setup"
)

func TestMinimalProfileSkipsControlPlaneProjectBuild(t *testing.T) {
	fake := &fakeExec{}
	rt, _, _, _ := newTestRuntime(t, t.TempDir(), fake, "linux", "amd64", 0)
	engine := New(Options{SetupProfile: projectsetup.ProfileMinimal}, rt)
	engine.runtimeCLI = "/tmp/vrooli"
	result, err := engine.stepBuildProjectBinaries(context.Background())
	if err != nil {
		t.Fatalf("stepBuildProjectBinaries: %v", err)
	}
	if !result.skipped {
		t.Fatalf("minimal profile project build was not skipped: %+v", result)
	}
	if calls := fake.snapshot(); len(calls) != 0 {
		t.Fatalf("minimal profile ran commands: %+v", calls)
	}
}

func TestMinimalProfileSkipsNativeDesktopCompanionBuild(t *testing.T) {
	fake := &fakeExec{}
	rt, _, _, _ := newTestRuntime(t, t.TempDir(), fake, "darwin", "arm64", 0)
	engine := New(Options{SetupProfile: projectsetup.ProfileMinimal}, rt)
	engine.goos = "darwin"
	result, err := engine.stepBuildNativeCompanion(context.Background())
	if err != nil {
		t.Fatalf("stepBuildNativeCompanion: %v", err)
	}
	if !result.skipped {
		t.Fatalf("minimal profile companion build was not skipped: %+v", result)
	}
	if calls := fake.snapshot(); len(calls) != 0 {
		t.Fatalf("minimal profile ran commands: %+v", calls)
	}
}

func TestPostOnlineBuildUsesEffectiveRuntimeCLI(t *testing.T) {
	home := t.TempDir()
	cli := filepath.Join(home, "bin", "vrooli")
	writeExecutable(t, cli, "#!/bin/sh\n")
	fake := &fakeExec{fn: func(ExecSpec) (ExecResult, error) { return ExecResult{ExitCode: 0}, nil }}
	rt, _, _, _ := newTestRuntime(t, home, fake, "linux", "amd64", 0)
	engine := New(Options{CheckoutDir: home}, rt)
	engine.installedCLI = cli
	result, err := engine.stepBuildProjectBinaries(context.Background())
	if err != nil {
		t.Fatalf("stepBuildProjectBinaries: %v", err)
	}
	if result.skipped || result.detail != "project binaries built into "+filepath.Join(home, ".vrooli", "build") {
		t.Fatalf("result = %+v", result)
	}
	if _, found := fake.find(cli, "build"); !found {
		t.Fatalf("build did not use effective runtime CLI %s: %+v", cli, fake.snapshot())
	}
}

func TestNativeSetupFinalizeIsIdempotent(t *testing.T) {
	home := t.TempDir()
	cli := filepath.Join(home, "bin", "vrooli")
	writeExecutable(t, cli, "#!/bin/sh\n")
	fake := &fakeExec{fn: func(ExecSpec) (ExecResult, error) { return ExecResult{ExitCode: 0}, nil }}
	rt, _, _, _ := newTestRuntime(t, home, fake, "darwin", "arm64", 0)
	engine := New(Options{
		CheckoutDir: home,
		StateDir:    filepath.Join(home, "state"),
	}, rt)
	engine.prebuilt = true
	engine.runtimeCLI = cli
	engine.setupSentinel = filepath.Join(engine.bootstrapDir(), "setup-abc.done")
	first, err := engine.stepFinalizeSetup(context.Background())
	if err != nil || first.skipped {
		t.Fatalf("first stepFinalizeSetup = %+v, %v", first, err)
	}
	second, err := engine.stepFinalizeSetup(context.Background())
	if err != nil || !second.skipped {
		t.Fatalf("second stepFinalizeSetup = %+v, %v", second, err)
	}
	if calls := fake.snapshot(); len(calls) != 1 {
		t.Fatalf("finalize ran %d commands, want 1: %+v", len(calls), calls)
	}
}

func TestNativeSetupFinalizeInteractiveUsesSudoPrompt(t *testing.T) {
	home := t.TempDir()
	cli := filepath.Join(home, "bin", "vrooli")
	writeExecutable(t, cli, "#!/bin/sh\n")
	fake := &fakeExec{fn: func(spec ExecSpec) (ExecResult, error) {
		switch spec.Name {
		case "sudo":
			return ExecResult{ExitCode: 1}, nil
		case cli:
			return ExecResult{ExitCode: 0}, nil
		default:
			return ExecResult{}, fmt.Errorf("unexpected command: %s %v", spec.Name, spec.Args)
		}
	}}
	rt, _, _, _ := newTestRuntime(t, home, fake, "darwin", "arm64", 1000)
	rt.Interactive = true
	engine := New(Options{
		CheckoutDir: home,
		StateDir:    filepath.Join(home, "state"),
	}, rt)
	engine.prebuilt = true
	engine.runtimeCLI = cli
	engine.setupSentinel = filepath.Join(engine.bootstrapDir(), "setup-abc.done")
	if _, err := engine.stepFinalizeSetup(context.Background()); err != nil {
		t.Fatalf("stepFinalizeSetup: %v", err)
	}
	if _, found := fake.find(cli, "setup", "--sudo-mode ask", "--onboarding none"); !found {
		t.Fatalf("interactive Darwin finalize did not opt into a sudo prompt: %+v", fake.snapshot())
	}
}

func TestRestartStaleUsesEffectiveRuntimeCLI(t *testing.T) {
	home := t.TempDir()
	cli := filepath.Join(home, "bin", "vrooli")
	writeExecutable(t, cli, "#!/bin/sh\n")
	fake := &fakeExec{fn: func(spec ExecSpec) (ExecResult, error) {
		if spec.Name != cli {
			return ExecResult{}, fmt.Errorf("unexpected command %s", spec.Name)
		}
		joined := strings.Join(spec.Args, " ")
		switch {
		case strings.Contains(joined, "scenario list"):
			return ExecResult{Stdout: `{"scenarios":[{"name":"alpha","status":"running"}]}`}, nil
		case strings.Contains(joined, "scenario freshness alpha"):
			return ExecResult{Stdout: `{"stale":true}`}, nil
		case strings.Contains(joined, "scenario restart alpha"):
			return ExecResult{ExitCode: 0}, nil
		default:
			return ExecResult{}, fmt.Errorf("unexpected args %v", spec.Args)
		}
	}}
	rt, _, _, _ := newTestRuntime(t, home, fake, "linux", "amd64", 0)
	rt.Environ = append(rt.Environ, "BRIDGE_RESTART_STALE_BUDGET=10")
	engine := New(Options{CheckoutDir: home}, rt)
	engine.installedCLI = cli
	result, err := engine.stepRestartStale(context.Background())
	if err != nil || result.skipped || result.detail != "restarted 1 stale scenario(s)" {
		t.Fatalf("stepRestartStale = %+v, %v", result, err)
	}
}
