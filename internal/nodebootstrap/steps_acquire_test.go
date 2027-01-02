package nodebootstrap

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
)

func TestControlPlanePreflightFailsBeforeMutation(t *testing.T) {
	home := t.TempDir()
	fake := &fakeExec{}
	rt, stdout, _, _ := newTestRuntime(t, home, fake, "linux", "amd64", 0)
	rt.ProbeControlPlane = func(context.Context, string) error {
		return fmt.Errorf("dial tcp: connection refused")
	}
	err := RunOptions(context.Background(), []string{
		"--control-plane-url", "http://cp.invalid:18767",
		"--checkout-dir", filepath.Join(home, "Vrooli"),
		"--state-dir", filepath.Join(home, "state"),
	}, rt)
	var exitErr *ExitError
	if !errors.As(err, &exitErr) || exitErr.Code != 1 {
		t.Fatalf("RunOptions error = %v, want ExitError 1", err)
	}
	out := stdout.String()
	for _, want := range []string{
		"event=step-start step=control-plane",
		"event=step-fail step=control-plane detail=\"control plane at http://cp.invalid:18767 is unreachable",
		"event=run-fail",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("marker output missing %q:\n%s", want, out)
		}
	}
	if len(fake.snapshot()) != 0 {
		t.Fatalf("preflight failure ran commands: %+v", fake.snapshot())
	}
	stateDir := filepath.Join(home, "state")
	if _, err := os.Stat(JoinConfigPath(stateDir)); !os.IsNotExist(err) {
		t.Fatalf("preflight failure persisted join config: %v", err)
	}
	if _, err := os.Stat(stateDir); !os.IsNotExist(err) {
		t.Fatalf("preflight failure created local state directory: %v", err)
	}
}

func TestProbeControlPlaneHealthValidatesAndChecksHTTPStatus(t *testing.T) {
	if err := probeControlPlaneHealth(context.Background(), "not-a-url"); err == nil {
		t.Fatal("invalid URL accepted")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	if err := probeControlPlaneHealth(context.Background(), server.URL+"/"); err != nil {
		t.Fatalf("healthy control plane probe: %v", err)
	}
	reverseProxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bridge/health" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer reverseProxy.Close()
	if err := probeControlPlaneHealth(context.Background(), reverseProxy.URL+"/bridge/"); err != nil {
		t.Fatalf("reverse-proxied control plane probe: %v", err)
	}
	unhealthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer unhealthy.Close()
	if err := probeControlPlaneHealth(context.Background(), unhealthy.URL); err == nil || !strings.Contains(err.Error(), "HTTP 503") {
		t.Fatalf("unhealthy probe error = %v", err)
	}
}

func TestStepCloneSkipsGitBaseForContentAddressedReleaseSource(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	home := t.TempDir()
	sourceRoot := repocontract.SourceRootInCache(home, "deadbeef")
	writeText(t, repocontract.ContractPath(sourceRoot), "{}\n")
	rt, _, _, _ := newTestRuntime(t, home, OSExecer{}, "linux", "amd64", 0)
	rt.Environ = os.Environ()
	rt.LookPath = exec.LookPath
	engine := New(Options{SourceDir: sourceRoot, StateDir: filepath.Join(home, "state")}, rt)
	result, err := engine.stepClone(context.Background())
	if err != nil {
		t.Fatalf("stepClone: %v", err)
	}
	if !strings.Contains(result.detail, "release source tree (content-addressed)") {
		t.Fatalf("stepClone detail = %q", result.detail)
	}
	if _, err := os.Stat(filepath.Join(sourceRoot, ".git")); !os.IsNotExist(err) {
		t.Fatalf("release source tree gained git metadata: %v", err)
	}
	if got := readSourceRoot(home); got != sourceRoot {
		t.Fatalf("the installed vrooli looks for its folder in %q, want %q", got, sourceRoot)
	}
}

func TestEnsureGitBaseWithoutRefsDoesNotInitializeRepository(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	home := t.TempDir()
	tree := filepath.Join(home, "shipped")
	writeText(t, filepath.Join(tree, "a.txt"), "shipped\n")
	rt, _, _, _ := newTestRuntime(t, home, OSExecer{}, "linux", "amd64", 0)
	rt.Environ = os.Environ()
	rt.LookPath = exec.LookPath
	engine := New(Options{RepoURL: "https://example.invalid/Vrooli/Vrooli.git"}, rt)
	engine.ensureGitBase(context.Background(), tree)
	if !strings.HasPrefix(engine.gitBaseNote, "no git base: no revision or base branch supplied") {
		t.Fatalf("gitBaseNote = %q", engine.gitBaseNote)
	}
	if _, err := os.Stat(filepath.Join(tree, ".git")); !os.IsNotExist(err) {
		t.Fatalf("shipped tree gained git metadata without refs: %v", err)
	}
}

func TestInteractiveLinuxPrereqsUsesSudoPrompt(t *testing.T) {
	home := t.TempDir()
	pathDir := filepath.Join(home, "bin")
	writeExecutable(t, filepath.Join(pathDir, "curl"), "#!/bin/sh\n")
	writeExecutable(t, filepath.Join(pathDir, "dnf"), "#!/bin/sh\n")
	writeExecutable(t, filepath.Join(pathDir, "sudo"), "#!/bin/sh\n")

	fake := &fakeExec{fn: func(spec ExecSpec) (ExecResult, error) {
		joined := strings.Join(spec.Args, " ")
		switch {
		case spec.Name == "sudo" && joined == "-n true":
			return ExecResult{ExitCode: 1}, nil
		case spec.Name == "sudo" && joined == "dnf install -y git":
			writeExecutable(t, filepath.Join(pathDir, "git"), "#!/bin/sh\n")
			return ExecResult{ExitCode: 0}, nil
		default:
			return ExecResult{}, fmt.Errorf("unexpected command: %s %s", spec.Name, joined)
		}
	}}
	rt, _, _, _ := newTestRuntime(t, home, fake, "linux", "amd64", 1000)
	rt.Environ = []string{"HOME=" + home, "PATH=" + pathDir}
	rt.Interactive = true
	engine := New(Options{ControlPlaneURL: "http://cp:18767"}, rt)

	result, err := engine.stepPrereqs(context.Background())
	if err != nil {
		t.Fatalf("stepPrereqs: %v", err)
	}
	if result.skipped {
		t.Fatalf("stepPrereqs skipped unexpectedly: %+v", result)
	}
	if _, found := fake.find("sudo", "dnf", "install", "-y", "git"); !found {
		t.Fatalf("interactive dnf install via sudo was not invoked: %+v", fake.snapshot())
	}
	for _, call := range fake.snapshot() {
		if call.Name == "sudo" && len(call.Args) > 0 && call.Args[0] == "-n" && strings.Join(call.Args[1:], " ") != "true" {
			t.Fatalf("interactive prerequisite install used non-interactive sudo: %+v", call)
		}
	}
}

func TestWindowsPrereqsInstallsGitWithPackageManager(t *testing.T) {
	home := t.TempDir()
	pathDir := filepath.Join(home, "bin")
	writeExecutable(t, filepath.Join(pathDir, "winget"), "#!/bin/sh\n")
	fake := &fakeExec{fn: func(spec ExecSpec) (ExecResult, error) {
		if spec.Name == "winget" && strings.Join(spec.Args, " ") == "install --id Git.Git --accept-package-agreements --accept-source-agreements" {
			writeExecutable(t, filepath.Join(pathDir, "git"), "#!/bin/sh\n")
			return ExecResult{ExitCode: 0}, nil
		}
		return ExecResult{}, fmt.Errorf("unexpected command: %s %v", spec.Name, spec.Args)
	}}
	rt, _, _, _ := newTestRuntime(t, home, fake, "windows", "amd64", 0)
	rt.Environ = []string{"HOME=" + home, "PATH=" + pathDir}
	rt.RefreshProcessPath = func() string { return pathDir }
	engine := New(Options{ControlPlaneURL: "http://cp:18767"}, rt)
	result, err := engine.stepPrereqs(context.Background())
	if err != nil {
		t.Fatalf("stepPrereqs: %v", err)
	}
	if result.skipped || !strings.Contains(result.detail, "installed git via winget") {
		t.Fatalf("stepPrereqs result = %+v", result)
	}
	if _, found := fake.find("winget", "install", "--id", "Git.Git"); !found {
		t.Fatalf("winget git install was not invoked: %+v", fake.snapshot())
	}
}

func TestInteractiveLinuxAutostartUsesSudoPrompt(t *testing.T) {
	home := t.TempDir()
	pathDir := filepath.Join(home, "bin")
	writeExecutable(t, filepath.Join(pathDir, "sudo"), "#!/bin/sh\n")
	fake := &fakeExec{fn: func(spec ExecSpec) (ExecResult, error) {
		joined := strings.Join(spec.Args, " ")
		switch {
		case spec.Name == "loginctl" && len(spec.Args) > 0 && spec.Args[0] == "show-user":
			return ExecResult{Stdout: "no"}, nil
		case spec.Name == "loginctl" && len(spec.Args) > 0 && spec.Args[0] == "enable-linger":
			return ExecResult{ExitCode: 1}, nil
		case spec.Name == "sudo" && joined == "-n true":
			return ExecResult{ExitCode: 1}, nil
		case spec.Name == "sudo" && joined == "loginctl enable-linger owner":
			return ExecResult{ExitCode: 0}, nil
		default:
			return ExecResult{}, fmt.Errorf("unexpected command: %s %s", spec.Name, joined)
		}
	}}
	rt, _, _, _ := newTestRuntime(t, home, fake, "linux", "amd64", 1000)
	rt.Environ = []string{"HOME=" + home, "PATH=" + pathDir}
	rt.Interactive = true
	engine := New(Options{ServiceUser: "owner"}, rt)

	result, err := engine.stepAutostart(context.Background())
	if err != nil {
		t.Fatalf("stepAutostart: %v", err)
	}
	if result.skipped || !strings.Contains(result.detail, "enabled linger for owner") {
		t.Fatalf("stepAutostart = %+v", result)
	}
	if _, found := fake.find("sudo", "loginctl", "enable-linger", "owner"); !found {
		t.Fatalf("interactive loginctl via sudo was not invoked: %+v", fake.snapshot())
	}
}

func TestPrereqsUsesSupportedLinuxPackageManager(t *testing.T) {
	home := t.TempDir()
	pathDir := filepath.Join(home, "bin")
	writeExecutable(t, filepath.Join(pathDir, "curl"), "#!/bin/sh\n")
	writeExecutable(t, filepath.Join(pathDir, "dnf"), "#!/bin/sh\n")

	fake := &fakeExec{fn: func(spec ExecSpec) (ExecResult, error) {
		joined := strings.Join(spec.Args, " ")
		switch {
		case spec.Name == "sudo" && joined == "-n true":
			return ExecResult{ExitCode: 0}, nil
		case spec.Name == "sudo" && joined == "-n dnf install -y git":
			writeExecutable(t, filepath.Join(pathDir, "git"), "#!/bin/sh\n")
			return ExecResult{ExitCode: 0}, nil
		default:
			return ExecResult{}, fmt.Errorf("unexpected command: %s %s", spec.Name, joined)
		}
	}}
	rt, _, _, _ := newTestRuntime(t, home, fake, "linux", "amd64", 1000)
	rt.Environ = []string{"HOME=" + home, "PATH=" + pathDir}
	engine := New(Options{ControlPlaneURL: "http://cp:18767"}, rt)

	result, err := engine.stepPrereqs(context.Background())
	if err != nil {
		t.Fatalf("stepPrereqs: %v", err)
	}
	if result.skipped {
		t.Fatalf("stepPrereqs skipped unexpectedly: %+v", result)
	}
	if _, found := fake.find("sudo", "dnf", "install", "-y", "git"); !found {
		t.Fatalf("dnf install was not invoked: %+v", fake.snapshot())
	}
	if _, found := fake.find("apt-get"); found {
		t.Fatalf("apt-get was invoked on a dnf host: %+v", fake.snapshot())
	}
}
