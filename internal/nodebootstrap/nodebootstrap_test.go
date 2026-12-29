package nodebootstrap

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	nodestate "github.com/vrooli/platform-go/nodestate"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/cliinstall"
)

type fakeCall struct {
	Name string
	Args []string
	Dir  string
	Env  []string
}

type fakeExec struct {
	mu    sync.Mutex
	calls []fakeCall
	fn    func(ExecSpec) (ExecResult, error)
}

func (f *fakeExec) Run(_ context.Context, spec ExecSpec) (ExecResult, error) {
	f.mu.Lock()
	f.calls = append(f.calls, fakeCall{Name: spec.Name, Args: append([]string(nil), spec.Args...), Dir: spec.Dir, Env: append([]string(nil), spec.Env...)})
	f.mu.Unlock()
	if f.fn != nil {
		return f.fn(spec)
	}
	return ExecResult{}, fmt.Errorf("unexpected command: %s %s", spec.Name, strings.Join(spec.Args, " "))
}

func (f *fakeExec) snapshot() []fakeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeCall(nil), f.calls...)
}

func (f *fakeExec) find(name string, contains ...string) (fakeCall, bool) {
	for _, call := range f.snapshot() {
		if call.Name != name {
			continue
		}
		joined := strings.Join(call.Args, " ")
		matches := true
		for _, token := range contains {
			if !strings.Contains(joined, token) {
				matches = false
				break
			}
		}
		if matches {
			return call, true
		}
	}
	return fakeCall{}, false
}

type testClock struct {
	now time.Time
}

func newTestRuntime(t *testing.T, home string, execer Execer, goos, goarch string, uid int) (Runtime, *strings.Builder, *strings.Builder, *testClock) {
	t.Helper()
	clock := &testClock{now: time.Unix(1_700_000_000, 0)}
	stdout := &strings.Builder{}
	stderr := &strings.Builder{}
	rt := Runtime{
		Stdout:   stdout,
		Stderr:   stderr,
		Stdin:    strings.NewReader(""),
		Exec:     execer,
		Environ:  []string{"HOME=" + home, "PATH=/nonexistent"},
		GOOS:     goos,
		GOARCH:   goarch,
		Home:     home,
		Hostname: "test-node",
		Uid:      uid,
		Now:      func() time.Time { return clock.now },
		Sleep:    func(d time.Duration) { clock.now = clock.now.Add(d) },
		ExePath:  filepath.Join(nodestate.RuntimeBinDir(home), executableName("vrooli", goos)),
		ProbeControlPlane: func(context.Context, string) error {
			return nil
		},
		ProcessElevated: func() (bool, error) {
			return true, nil
		},
	}
	return rt, stdout, stderr, clock
}

func writeExecutable(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

func writeText(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writePrebuiltBundle(t *testing.T, dir, goos, fingerprint string) (vrooli, agent, bridge string) {
	t.Helper()
	vrooli = filepath.Join(dir, executableName("vrooli", goos))
	agent = filepath.Join(dir, executableName("vrooli-bridge-agent", goos))
	bridge = filepath.Join(dir, executableName("vrooli-bridge", goos))
	for _, path := range []string{vrooli, agent, bridge} {
		writeExecutable(t, path, "#!/bin/sh\n")
		writeText(t, path+".fp", fingerprint+"\n")
	}
	return vrooli, agent, bridge
}

func TestParseOptionsDefaultsFlagsAndValidation(t *testing.T) {
	env := ParseEnv{
		Getenv: func(key string) string {
			switch key {
			case "BRIDGE_CONTROL_PLANE_URL":
				return "http://env-cp:18767"
			case "BRIDGE_SETUP_PROFILE":
				return "presence"
			case "BRIDGE_PRESENCE_ONLY":
				return "false"
			case "XDG_STATE_HOME":
				return "/x/state"
			}
			return ""
		},
		Home:     "/home/tester",
		Hostname: "box",
		GOOS:     "linux",
	}
	opts, err := ParseOptions([]string{
		"--node-name", "fleet-box",
		"--control-plane-url", "http://flag-cp:18767",
		"--checkout-dir=~/Work/Vrooli",
		"--capabilities", "scenario,filesystem",
		"--skip-prereqs",
		"--include-optional",
	}, env)
	if err != nil {
		t.Fatalf("ParseOptions: %v", err)
	}
	if opts.ControlPlaneURL != "http://flag-cp:18767" || opts.NodeName != "fleet-box" {
		t.Fatalf("unexpected identity options: %+v", opts)
	}
	if opts.CheckoutDir != "/home/tester/Work/Vrooli" || !opts.CheckoutExplicit {
		t.Fatalf("checkout = %q explicit=%v", opts.CheckoutDir, opts.CheckoutExplicit)
	}
	if opts.StateDir != "/x/state/vrooli-bridge-agent" {
		t.Fatalf("state dir = %q", opts.StateDir)
	}
	if opts.SetupProfile != "minimal" || !opts.SkipPrereqs || !opts.IncludeOptional {
		t.Fatalf("unexpected posture: %+v", opts)
	}
	aliasOpts, err := ParseOptions([]string{"--control-plane-url", "http://cp:18767", "--profile", "presence"}, ParseEnv{Getenv: func(string) string { return "" }, Home: "/h", Hostname: "box", GOOS: "linux"})
	if err != nil {
		t.Fatalf("ParseOptions(--profile): %v", err)
	}
	if aliasOpts.SetupProfile != "minimal" {
		t.Fatalf("--profile alias did not resolve canonical minimal: %+v", aliasOpts)
	}
	if _, err := ParseOptions([]string{"--help"}, env); !errors.Is(err, ErrHelp) {
		t.Fatalf("--help error = %v, want ErrHelp", err)
	}
	if _, err := ParseOptions(nil, ParseEnv{Getenv: func(string) string { return "" }, Home: "/h", GOOS: "linux"}); err == nil || !strings.Contains(err.Error(), "control-plane-url") {
		t.Fatalf("missing control plane error = %v", err)
	}
	for _, bad := range [][]string{
		{"--control-plane-url", "http://cp", "--setup-profile", "staging"},
		{"--control-plane-url", "http://cp", "--verify-timeout", "soon"},
		{"--control-plane-url", "http://cp", "--bogus"},
	} {
		if _, err := ParseOptions(bad, ParseEnv{Getenv: func(string) string { return "" }, Home: "/h", GOOS: "linux"}); err == nil {
			t.Fatalf("ParseOptions(%v) accepted invalid input", bad)
		}
	}
}

func TestParseOptionsValidatesAndNormalizesControlPlaneURL(t *testing.T) {
	env := ParseEnv{Getenv: func(string) string { return "" }, Home: "/h", Hostname: "host", GOOS: "linux"}
	opts, err := ParseOptions([]string{"--control-plane-url", "  https://cp.example.com/bridge/  "}, env)
	if err != nil {
		t.Fatalf("ParseOptions: %v", err)
	}
	if opts.ControlPlaneURL != "https://cp.example.com/bridge" {
		t.Fatalf("ControlPlaneURL = %q, want normalized base URL", opts.ControlPlaneURL)
	}
	for _, raw := range []string{
		"not-a-url",
		"ftp://cp.example.com",
		"http://",
		"http://user:secret@cp.example.com",
		"http://cp.example.com?token=1",
		"http://cp.example.com#fragment",
	} {
		if _, err := ParseOptions([]string{"--control-plane-url", raw}, env); err == nil {
			t.Fatalf("ParseOptions accepted invalid control-plane URL %q", raw)
		}
	}
}

func TestWindowsNodeJoinRequiresElevatedTokenBeforeMutation(t *testing.T) {
	home := t.TempDir()
	fake := &fakeExec{}
	rt, stdout, _, _ := newTestRuntime(t, home, fake, "windows", "amd64", 0)
	rt.ProcessElevated = func() (bool, error) { return false, nil }
	engine := New(Options{ControlPlaneURL: "http://cp:18767"}, rt)
	engine.prepare()
	err := engine.Run(context.Background())
	var exitErr *ExitError
	if !errors.As(err, &exitErr) || exitErr.Code != 1 {
		t.Fatalf("Run error = %v, want ExitError code 1", err)
	}
	if len(fake.snapshot()) != 0 {
		t.Fatalf("non-elevated Windows bootstrap ran commands: %+v", fake.snapshot())
	}
	if !strings.Contains(stdout.String(), "requires an elevated Administrator PowerShell") {
		t.Fatalf("failure detail did not name elevation remediation: %s", stdout.String())
	}
}

func TestWindowsDefaultServiceUserComesFromAccount(t *testing.T) {
	opts, err := ParseOptions([]string{"--control-plane-url", "http://cp"}, ParseEnv{
		Getenv:   func(string) string { return "" },
		Home:     `C:\Users\owner`,
		Hostname: "WIN-BOX",
		UserName: `WIN-BOX\owner`,
		GOOS:     "windows",
	})
	if err != nil {
		t.Fatalf("ParseOptions: %v", err)
	}
	if opts.ServiceUser != `WIN-BOX\owner` {
		t.Fatalf("ServiceUser = %q", opts.ServiceUser)
	}
	if !strings.HasSuffix(opts.StateDir, filepath.Join("Vrooli", "Bridge", "agent")) {
		t.Fatalf("StateDir = %q", opts.StateDir)
	}
}

func TestPrebuiltFingerprintMismatchFailsBeforeSetup(t *testing.T) {
	home := t.TempDir()
	binDir := nodestate.RuntimeBinDir(home)
	_, agent, _ := writePrebuiltBundle(t, binDir, "linux", "fp-one")
	writeText(t, agent+".fp", "fp-two\n")
	fake := &fakeExec{}
	rt, stdout, _, _ := newTestRuntime(t, home, fake, "linux", "amd64", 0)
	err := RunOptions(context.Background(), []string{"--control-plane-url", "http://cp:18767"}, rt)
	var exitErr *ExitError
	if !errors.As(err, &exitErr) || exitErr.Code != 1 {
		t.Fatalf("RunOptions error = %v, want ExitError 1", err)
	}
	output := stdout.String()
	for _, want := range []string{"event=run-start", "event=step-start step=prebuilt-artifacts", "event=step-fail step=prebuilt-artifacts detail=\"received prebuilt binaries do not share one source fingerprint\"", "event=run-fail"} {
		if !strings.Contains(output, want) {
			t.Fatalf("marker output missing %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, "event=run-ok") {
		t.Fatalf("failed run emitted run-ok:\n%s", output)
	}
}

func TestNoCodePrebuiltRunConvergesAndSecondRunIsIdempotent(t *testing.T) {
	home := t.TempDir()
	sourceRoot := repocontract.SourceRootInCache(home, "abc")
	writeText(t, repocontract.ContractPath(sourceRoot), "{}")
	writeText(t, repocontract.SourceRootPointerPath(home), sourceRoot+"\n")
	releaseBin := nodestate.RuntimeBinDir(home)
	vrooliPath, agentPath, bridgePath := writePrebuiltBundle(t, releaseBin, "linux", "fingerprint-abcdef123456")
	writeExecutable(t, filepath.Join(releaseBin, "vrooli-watchdog"), "#!/bin/sh\n")
	loopPath := filepath.Join(releaseBin, "vrooli-autoheal-loop")
	writeExecutable(t, loopPath, "#!/bin/sh\n")
	writeText(t, loopPath+".freshness.json", `{"version":1}`+"\n")
	stateDir := filepath.Join(home, ".local", "state", "vrooli-bridge-agent")
	stableAgent := filepath.Join(home, ".local", "bin", "vrooli-bridge-agent")
	unitPath := filepath.Join(home, "units", "vrooli-bridge-agent.service")
	desiredUnit := "[Unit]\nDescription=bridge-agent\n"
	fake := &fakeExec{}
	var serviceInstalled, linger bool
	setupCalls, serviceInstallCalls := 0, 0
	serviceInstalled = false
	fake.fn = func(spec ExecSpec) (ExecResult, error) {
		joined := strings.Join(spec.Args, " ")
		switch {
		case spec.Name == "git":
			return ExecResult{ExitCode: 1}, nil
		case spec.Name == vrooliPath && strings.HasPrefix(joined, "setup "):
			setupCalls++
			return ExecResult{ExitCode: 0, Stdout: "[INFO] setup complete\n"}, nil
		case (spec.Name == agentPath || spec.Name == stableAgent) && len(spec.Args) > 0:
			switch spec.Args[0] {
			case "--print-public-key":
				return ExecResult{Stdout: "PUBLICKEY"}, nil
			case "--pair-request":
				dir := stateDir
				for i := 0; i+1 < len(spec.Args); i++ {
					if spec.Args[i] == "--state-dir" {
						dir = spec.Args[i+1]
					}
				}
				writeText(t, filepath.Join(dir, "node_id"), "node-requested\n")
				writeText(t, filepath.Join(dir, "control_plane.pub"), "cp-pub\n")
				return ExecResult{ExitCode: 0}, nil
			case "--print-service-unit":
				return ExecResult{Stdout: desiredUnit}, nil
			case "service":
				if len(spec.Args) < 2 {
					return ExecResult{ExitCode: 2}, nil
				}
				verb := spec.Args[1]
				if verb == "status" {
					if !serviceInstalled {
						return ExecResult{ExitCode: 1, Stdout: `{"installed":false,"running":false,"configured":false}`}, nil
					}
					return ExecResult{ExitCode: 0, Stdout: fmt.Sprintf(`{"kind":"systemd","installed":true,"running":true,"configured":true,"unit_name":"vrooli-bridge-agent.service","unit_path":%q}`, unitPath)}, nil
				}
				if verb == "install" {
					serviceInstallCalls++
					serviceInstalled = true
					writeText(t, unitPath, desiredUnit)
					status := fmt.Sprintf(`{"version":"v1","state":"connected","node_id":"node-requested","control_plane_url":"http://cp:18767","updated_unix":%d}`, 1_700_000_000)
					writeText(t, filepath.Join(stateDir, "node-status.json"), status)
					return ExecResult{ExitCode: 0, Stdout: fmt.Sprintf(`{"kind":"systemd","installed":true,"running":true,"configured":true,"unit_name":"vrooli-bridge-agent.service","unit_path":%q}`, unitPath)}, nil
				}
			}
		case spec.Name == "loginctl":
			if len(spec.Args) > 0 && spec.Args[0] == "show-user" {
				if linger {
					return ExecResult{Stdout: "yes"}, nil
				}
				return ExecResult{Stdout: "no"}, nil
			}
			if len(spec.Args) > 0 && spec.Args[0] == "enable-linger" {
				linger = true
				return ExecResult{ExitCode: 0}, nil
			}
		}
		return ExecResult{}, fmt.Errorf("unexpected command: %s %s", spec.Name, joined)
	}
	rt, stdout, stderr, _ := newTestRuntime(t, home, fake, "linux", "amd64", 0)
	rt.LookPath = func(name string) (string, error) {
		if name == "git" {
			return "/usr/bin/git", nil
		}
		return "", exec.ErrNotFound
	}
	args := []string{
		"--control-plane-url", "http://cp:18767",
		"--node-name", "fleet-box",
		"--setup-profile", "minimal",
		"--capabilities", "scenario",
		"--no-provision-helper",
		"--verify-timeout", "5",
	}
	if err := RunOptions(context.Background(), args, rt); err != nil {
		t.Fatalf("first run: %v\nstdout:\n%s\nstderr:\n%s", err, stdout.String(), stderr.String())
	}
	firstOut := stdout.String()
	for _, want := range []string{
		"event=run-start",
		"event=step-ok step=prebuilt-artifacts",
		"event=step-skip step=prereqs",
		"event=step-ok step=clone detail=\"using pre-synced working tree",
		"event=step-ok step=setup",
		"event=step-skip step=toolchain",
		"event=step-skip step=provisioner-install",
		"event=step-ok step=pair-redeem detail=\"paired as node-requested (owner-approved request)\"",
		"event=node-id node-id=node-requested",
		"event=step-ok step=pin-verify detail=\"pinned key present, node node-requested\"",
		"event=step-ok step=service-install",
		"event=step-ok step=autostart",
		"event=step-ok step=install-record",
		"event=step-ok step=verify-online detail=\"agent connected (node status)\"",
		"event=run-ok detail=\"node node-requested paired and online\"",
	} {
		if !strings.Contains(firstOut, want) {
			t.Fatalf("first-run markers missing %q:\n%s", want, firstOut)
		}
	}
	setupCall, found := fake.find(vrooliPath, "setup", "--profile minimal")
	if !found {
		t.Fatalf("setup was not invoked with the minimal profile")
	}
	if !strings.Contains(strings.Join(setupCall.Env, " "), "VROOLI_SOURCE_ROOT="+sourceRoot) {
		t.Fatalf("setup env missing VROOLI_SOURCE_ROOT: %v", setupCall.Env)
	}
	installCall, found := fake.find(stableAgent, "service install")
	if !found {
		t.Fatalf("agent service install was not invoked")
	}
	installJoined := strings.Join(installCall.Args, " ")
	for _, want := range []string{"--control-plane-url http://cp:18767", "--node-id node-requested", "--capabilities scenario", "--vrooli-bin " + vrooliPath} {
		if !strings.Contains(installJoined, want) {
			t.Fatalf("service install args missing %q: %s", want, installJoined)
		}
	}
	for _, marker := range []string{"node_id", "control_plane.pub", "node-status.json", "bootstrap-report.json"} {
		if _, err := os.Stat(filepath.Join(stateDir, marker)); err != nil {
			t.Fatalf("state file %s missing: %v", marker, err)
		}
	}
	report, reportOK, reportErr := ReadBootstrapReport(stateDir)
	if reportErr != nil || !reportOK {
		t.Fatalf("bootstrap report: ok=%v err=%v", reportOK, reportErr)
	}
	if report.Outcome != BootstrapOutcomeSuccess || report.FailureStep != "" || report.NodeID != "node-requested" || len(report.Steps) == 0 {
		t.Fatalf("bootstrap report = %+v", report)
	}
	reportSteps := map[string]string{}
	for _, step := range report.Steps {
		reportSteps[step.ID] = step.Status
	}
	if reportSteps["pair-redeem"] != BootstrapStepOK || reportSteps["setup"] != BootstrapStepOK || reportSteps["verify-online"] != BootstrapStepOK {
		t.Fatalf("bootstrap report steps = %+v", report.Steps)
	}
	record, err := os.ReadFile(filepath.Join(home, ".vrooli", "state", "install-record.json"))
	if err != nil {
		t.Fatalf("install record: %v", err)
	}
	if !strings.Contains(string(record), "vrooli-bridge-agent") || !strings.Contains(string(record), "vrooli-bridge") {
		t.Fatalf("install record missing owned paths:\n%s", record)
	}

	// Second invocation converges to skipped steps and a live status proof.
	secondStdout := &strings.Builder{}
	rt.Stdout = secondStdout
	rt.Stderr = &strings.Builder{}
	if err := RunOptions(context.Background(), args, rt); err != nil {
		t.Fatalf("second run: %v\nstdout:\n%s", err, secondStdout.String())
	}
	secondOut := secondStdout.String()
	for _, want := range []string{
		"event=step-skip step=pair-redeem detail=\"already paired as node-requested\"",
		"event=step-skip step=setup detail=\"already set up at release source abc for this profile\"",
		"event=step-skip step=service-install detail=\"service already installed, running, and up to date\"",
		"event=step-skip step=autostart detail=\"linger already enabled for",
		"event=step-ok step=verify-online detail=\"agent connected (node status)\"",
		"event=run-ok",
	} {
		if !strings.Contains(secondOut, want) {
			t.Fatalf("second-run markers missing %q:\n%s", want, secondOut)
		}
	}
	if setupCalls != 1 || serviceInstallCalls != 1 {
		t.Fatalf("identical re-run executed setup=%d service-install=%d, want skips", setupCalls, serviceInstallCalls)
	}

	// A new release ships a new digest source root and replaced binaries. The
	// service unit text stays identical, so only the source identity and binary
	// fingerprints can distinguish this from an idempotent re-run.
	upgradedSourceRoot := repocontract.SourceRootInCache(home, "def456")
	writeText(t, repocontract.ContractPath(upgradedSourceRoot), "{}")
	writeText(t, repocontract.SourceRootPointerPath(home), upgradedSourceRoot+"\n")
	writeExecutable(t, vrooliPath, "#!/bin/sh\n# upgraded release\n")
	writeExecutable(t, agentPath, "#!/bin/sh\n# upgraded release\n")
	writeExecutable(t, bridgePath, "#!/bin/sh\n# upgraded release\n")
	for _, path := range []string{vrooliPath, agentPath, bridgePath} {
		writeText(t, path+".fp", "fingerprint-upgraded-999\n")
	}
	upgradeStdout := &strings.Builder{}
	rt.Stdout = upgradeStdout
	rt.Stderr = &strings.Builder{}
	if err := RunOptions(context.Background(), args, rt); err != nil {
		t.Fatalf("upgrade run: %v\nstdout:\n%s\nstderr:\n%s", err, upgradeStdout.String(), rt.Stderr.(*strings.Builder).String())
	}
	upgradeOut := upgradeStdout.String()
	for _, want := range []string{
		"event=step-ok step=setup detail=\"setup complete at release source def456",
		"event=step-skip step=pair-redeem detail=\"already paired as node-requested\"",
		"event=step-ok step=service-install",
		"event=step-ok step=verify-online detail=\"agent connected (node status)\"",
		"event=run-ok",
	} {
		if !strings.Contains(upgradeOut, want) {
			t.Fatalf("upgrade-run markers missing %q:\n%s", want, upgradeOut)
		}
	}
	if setupCalls != 2 || serviceInstallCalls != 2 {
		t.Fatalf("upgrade executed setup=%d service-install=%d, want 2 each", setupCalls, serviceInstallCalls)
	}
	lastSetup := fakeCall{}
	for _, call := range fake.snapshot() {
		if call.Name == vrooliPath && len(call.Args) > 0 && call.Args[0] == "setup" {
			lastSetup = call
		}
	}
	if !strings.Contains(strings.Join(lastSetup.Env, " "), "VROOLI_SOURCE_ROOT="+upgradedSourceRoot) {
		t.Fatalf("upgrade setup env missing new source root: %v", lastSetup.Env)
	}
}

func TestWindowsMinimalJoinKeepsLocalLimitThroughInterruptedPairing(t *testing.T) {
	home := t.TempDir()
	source := repocontract.SourceRootInCache(home, strings.Repeat("a", 64))
	writeText(t, repocontract.ContractPath(source), "{}")
	writeText(t, repocontract.SourceRootPointerPath(home), source+"\n")
	bin := nodestate.RuntimeBinDir(home)
	cli, agent, _ := writePrebuiltBundle(t, bin, platformWindows, "test-fingerprint")
	watchdog, loop, manifest := prebuiltSupportPathsFor(platformWindows, bin)
	for _, path := range []string{watchdog, loop, manifest} {
		writeText(t, path, "fixture")
	}
	fake := &fakeExec{}
	rt, stdout, _, _ := newTestRuntime(t, home, fake, platformWindows, "amd64", 0)
	args := []string{"--control-plane-url", "https://bridge.invalid", "--setup-profile", "minimal", "--limit", "look-only"}
	plan, err := PlanOptions(args, rt)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Source.Mode != "release-source" || !plan.Source.Prebuilt || plan.Pairing.Mode != pairingModeRequestApproval ||
		plan.Posture.Allows != nodestate.LevelLook || plan.Posture.Resources != "none" || plan.Posture.Scenarios != "none" {
		t.Fatalf("unexpected minimal release plan: %+v", plan)
	}
	fake.fn = func(spec ExecSpec) (ExecResult, error) {
		switch {
		case spec.Name == cli && spec.Args[0] == "setup":
			return ExecResult{}, nil
		case spec.Name == agent && spec.Args[0] == "--print-public-key":
			return ExecResult{Stdout: "fixture-public"}, nil
		case spec.Name == agent && spec.Args[0] == "--pair-request":
			return ExecResult{ExitCode: 1}, nil
		default:
			return ExecResult{}, fmt.Errorf("unexpected command: %s %v", spec.Name, spec.Args)
		}
	}
	if err := RunOptions(t.Context(), args, rt); err == nil || !strings.Contains(stdout.String(), "step-fail step=pair-redeem") {
		t.Fatalf("expected interruption at pairing: %v\n%s", err, stdout)
	}
	retry, err := PlanOptions(nil, rt)
	if err != nil || retry.Posture.Allows != nodestate.LevelLook {
		t.Fatalf("bare retry after interrupted pairing allows %q: %v", retry.Posture.Allows, err)
	}
	args[len(args)-1] = nodestate.LevelOperate
	if err := RunOptions(t.Context(), args, rt); err == nil {
		t.Fatal("unexpected successful second pairing")
	}
	if level, err := nodestate.AllowedLevel(plan.StateDir); err != nil || level != nodestate.LevelLook {
		t.Fatalf("failed pairing raised access to %q: %v", level, err)
	}
	// The local limit is independent of saved intent. A later repair must
	// respect changes made by the person at this computer.
	if err := nodestate.LimitAccess(plan.StateDir, nodestate.LevelFull, "local", rt.Now()); err != nil {
		t.Fatal(err)
	}
	if retry, err := PlanOptions(nil, rt); err != nil || retry.Posture.Allows != nodestate.LevelFull {
		t.Fatalf("saved intent overrode a later decision: %+v %v", retry.Posture, err)
	}
}

func TestWindowsServiceUpgradeStopsTaskAndClearsStatusBeforeRestart(t *testing.T) {
	home := t.TempDir()
	stateDir := filepath.Join(home, "state")
	agentPath := filepath.Join(home, "tools", "vrooli-bridge-agent.exe")
	vrooliPath := filepath.Join(home, "tools", "vrooli.exe")
	writeExecutable(t, agentPath, "#!/bin/sh\n# agent v1\n")
	writeExecutable(t, vrooliPath, "#!/bin/sh\n# cli v1\n")
	unitPath := filepath.Join(home, "tasks", "vrooli-bridge-agent.xml")
	statusPath := filepath.Join(stateDir, "node-status.json")
	writeText(t, statusPath, `{"state":"connected","updated_unix":1700000000}`)
	writeText(t, filepath.Join(stateDir, ".bootstrap", "service-artifacts.identity"), "stale\n")

	fake := &fakeExec{}
	var lifecycle []string
	statusClearedBeforeInstall := false
	fake.fn = func(spec ExecSpec) (ExecResult, error) {
		if spec.Name != agentPath || len(spec.Args) < 2 || spec.Args[0] != "service" {
			return ExecResult{}, fmt.Errorf("unexpected command: %s %v", spec.Name, spec.Args)
		}
		switch spec.Args[1] {
		case "status":
			return ExecResult{Stdout: fmt.Sprintf(`{"kind":"windows-task","installed":true,"configured":true,"running":true,"unit_name":"vrooli-bridge-agent","unit_path":%q}`, unitPath)}, nil
		case "uninstall":
			lifecycle = append(lifecycle, "uninstall")
			return ExecResult{Stdout: `{"kind":"windows-task","unit_name":"vrooli-bridge-agent","unit_path":"` + unitPath + `","removed":true}`}, nil
		case "install":
			lifecycle = append(lifecycle, "install")
			if _, err := os.Stat(statusPath); os.IsNotExist(err) {
				statusClearedBeforeInstall = true
			}
			return ExecResult{Stdout: fmt.Sprintf(`{"kind":"windows-task","installed":true,"configured":true,"running":true,"unit_name":"vrooli-bridge-agent","unit_path":%q}`, unitPath)}, nil
		}
		return ExecResult{ExitCode: 2}, nil
	}
	rt, _, _, _ := newTestRuntime(t, home, fake, "windows", "amd64", 0)
	engine := New(Options{
		ControlPlaneURL: "http://cp:18767",
		StateDir:        stateDir,
		ServiceUser:     "owner",
	}, rt)
	engine.agentBin = agentPath
	engine.vrooliBin = vrooliPath
	engine.nodeID = "node-1"
	result, err := engine.stepServiceInstall(context.Background())
	if err != nil {
		t.Fatalf("first install: %v", err)
	}
	if result.skipped || !strings.Contains(result.detail, "service installed and running as owner") {
		t.Fatalf("first install result = %+v", result)
	}
	if strings.Join(lifecycle, ",") != "uninstall,install" {
		t.Fatalf("upgrade lifecycle = %v, want uninstall then install", lifecycle)
	}
	if !statusClearedBeforeInstall {
		t.Fatal("stale node-status was not removed before restarting the service")
	}
	if got, want := readTrim(filepath.Join(stateDir, ".bootstrap", "service-artifacts.identity")), engine.serviceArtifactIdentity(); got != want {
		t.Fatalf("service artifact marker = %q, want %q", got, want)
	}

	lifecycle = nil
	result, err = engine.stepServiceInstall(context.Background())
	if err != nil || !result.skipped {
		t.Fatalf("converged re-run = %+v, %v", result, err)
	}
	if len(lifecycle) != 0 {
		t.Fatalf("converged re-run changed the Windows task: %v", lifecycle)
	}
}

func TestMinimalPrebuiltRequiresWatchdogSupportArtifactsBeforeSetup(t *testing.T) {
	home := t.TempDir()
	releaseBin := nodestate.RuntimeBinDir(home)
	writePrebuiltBundle(t, releaseBin, "linux", "fingerprint-abcdef123456")
	fake := &fakeExec{}
	rt, _, _, _ := newTestRuntime(t, home, fake, "linux", "amd64", 0)
	engine := New(Options{
		ControlPlaneURL: "http://cp:18767",
		SetupProfile:    "minimal",
		StateDir:        filepath.Join(home, ".local", "state", "vrooli-bridge-agent"),
	}, rt)
	engine.prepare()
	_, err := engine.stepPrebuiltArtifacts(context.Background())
	var failure *stepFailure
	if !errors.As(err, &failure) || failure.code != 1 || !strings.Contains(failure.detail, "low-resource prebuilt node bundle is missing") || !strings.Contains(failure.detail, "vrooli-watchdog") {
		t.Fatalf("stepPrebuiltArtifacts error = %v", err)
	}
}

func TestProvisionerInstallUsesRootOwnedHelperAndRecordsService(t *testing.T) {
	home := t.TempDir()
	stateDir := filepath.Join(home, ".local", "state", "vrooli-bridge-agent")
	agentPath := filepath.Join(home, ".tools", "vrooli-bridge-agent")
	writeExecutable(t, agentPath, "#!/bin/sh\n")
	helperPath := "/usr/local/libexec/vrooli-bridge/vrooli-bridge-agent"
	unitPath := "/etc/systemd/system/vrooli-bridge-provisioner.service"
	fake := &fakeExec{}
	fake.fn = func(spec ExecSpec) (ExecResult, error) {
		joined := strings.Join(spec.Args, " ")
		switch {
		case spec.Name == "install":
			return ExecResult{ExitCode: 0}, nil
		case spec.Name == helperPath && strings.HasPrefix(joined, "service install"):
			return ExecResult{ExitCode: 0, Stdout: fmt.Sprintf(`{"kind":"systemd","installed":true,"running":true,"configured":true,"unit_name":"vrooli-bridge-provisioner.service","unit_path":%q}`, unitPath), Stderr: "diagnostic log line\n"}, nil
		case spec.Name == "id" && len(spec.Args) == 2 && spec.Args[0] == "-u":
			if spec.Args[1] == "root" {
				return ExecResult{Stdout: "0\n"}, nil
			}
			return ExecResult{Stdout: "1000\n"}, nil
		}
		return ExecResult{}, fmt.Errorf("unexpected command: %s %s", spec.Name, joined)
	}
	rt, _, _, _ := newTestRuntime(t, home, fake, "linux", "amd64", 0)
	rt.LookPath = func(name string) (string, error) { return "", exec.ErrNotFound }
	opts := Options{
		ControlPlaneURL:      "http://cp:18767",
		NodeName:             "node",
		StateDir:             stateDir,
		WorkDir:              "/checkout",
		ServiceUser:          "runner",
		ProvisionServiceUser: "root",
		ProvisionSocket:      "/run/vrooli-bridge/provision.sock",
		ProvisionHelper:      "auto",
		VrooliBin:            "/opt/vrooli/bin/vrooli",
	}
	engine := New(opts, rt)
	engine.agentBin = agentPath
	engine.nodeID = "node-123"
	result, err := engine.stepProvisionerInstall(context.Background())
	if err != nil {
		t.Fatalf("stepProvisionerInstall: %v", err)
	}
	if result.skipped || !strings.Contains(result.detail, "helper running as root") {
		t.Fatalf("result = %+v", result)
	}
	helperCall, found := fake.find(helperPath, "service install", "--provision-helper", "--provision-client-uid 1000", "--service-user root", "--vrooli-bin /opt/vrooli/bin/vrooli")
	if !found {
		t.Fatalf("helper service install commands:\n%+v", fake.snapshot())
	}
	if !strings.Contains(strings.Join(helperCall.Args, " "), "--provision-socket /run/vrooli-bridge/provision.sock") {
		t.Fatalf("helper args missing socket: %v", helperCall.Args)
	}
	if _, found := fake.find("install", "-d", "-o", "root", "-g", "root", "-m", "0755", "/usr/local/libexec/vrooli-bridge"); !found {
		t.Fatalf("helper install directory was not created as root")
	}
	record, err := os.ReadFile(filepath.Join(home, ".vrooli", "state", "install-record.json"))
	if err != nil {
		t.Fatalf("install record: %v", err)
	}
	if !strings.Contains(string(record), "vrooli-bridge-provisioner.service") || !strings.Contains(string(record), "/usr/local/libexec/vrooli-bridge/vrooli-bridge-agent") {
		t.Fatalf("install record missing helper/service entries:\n%s", record)
	}
}

func TestPairingCodeRedeemNeverLeaksCodeAndMapsRejectionToExitFour(t *testing.T) {
	home := t.TempDir()
	stateDir := filepath.Join(home, "state")
	bridgeCLI := filepath.Join(home, "vrooli-bridge")
	writeExecutable(t, bridgeCLI, "#!/bin/sh\n")
	fake := &fakeExec{}
	rt, _, _, _ := newTestRuntime(t, home, fake, "linux", "amd64", 0)
	rt.Environ = append(rt.Environ, "BRIDGE_PAIRING_CODE=SECRETCODE123456")
	code := "SECRETCODE123456"
	engine := New(Options{ControlPlaneURL: "http://cp:18767", NodeName: "node", StateDir: stateDir}, rt)
	engine.bridgeCLI = bridgeCLI
	engine.nodePublicKey = "PUBKEY"
	engine.opts.NodeName = "node"
	engine.opts.ControlPlaneURL = "http://cp:18767"
	fake.fn = func(spec ExecSpec) (ExecResult, error) {
		return ExecResult{ExitCode: ExitPairing, Stderr: "unauthenticated"}, nil
	}
	_, err := engine.stepPairRedeem(context.Background())
	var failure *stepFailure
	if !errors.As(err, &failure) || failure.code != ExitPairing {
		t.Fatalf("stepPairRedeem error = %v, want stepFailure code 4", err)
	}
	if strings.Contains(failure.detail, code) {
		t.Fatalf("failure detail leaked pairing code: %q", failure.detail)
	}
	if !strings.Contains(failure.detail, "code hash prefix") || !strings.Contains(failure.detail, fmt.Sprintf("length %d", len(code))) {
		t.Fatalf("failure detail = %q", failure.detail)
	}
	call, found := fake.find(bridgeCLI, "pair redeem")
	if !found {
		t.Fatalf("bridge CLI redeem was not invoked")
	}
	if strings.Contains(strings.Join(call.Args, " "), code) {
		t.Fatalf("pairing code leaked into argv: %v", call.Args)
	}
	if !strings.Contains(strings.Join(call.Env, " "), "BRIDGE_PAIRING_CODE="+code) {
		t.Fatalf("pairing code was not passed by environment: %v", call.Env)
	}

	// Successful redeem parses node_id and records it without the code.
	fake.fn = func(spec ExecSpec) (ExecResult, error) {
		return ExecResult{ExitCode: 0, Stdout: `{"node_id":"node-from-code"}`, Stderr: "diagnostic log line\n"}, nil
	}
	_, err = engine.stepPairRedeem(context.Background())
	if err != nil {
		t.Fatalf("successful redeem: %v", err)
	}
	if got := readTrim(filepath.Join(stateDir, "node_id")); got != "node-from-code" {
		t.Fatalf("node_id = %q", got)
	}
}

func TestVerifyOnlineRequiresFreshConnectedStatus(t *testing.T) {
	home := t.TempDir()
	stateDir := filepath.Join(home, "state")
	writeText(t, filepath.Join(stateDir, "node-status.json"), fmt.Sprintf(`{"state":"connected","updated_unix":%d}`, 1_700_000_000-500))
	fake := &fakeExec{}
	fake.fn = func(spec ExecSpec) (ExecResult, error) {
		return ExecResult{}, fmt.Errorf("unexpected command: %s", spec.Name)
	}
	rt, _, _, _ := newTestRuntime(t, home, fake, "linux", "amd64", 0)
	engine := New(Options{StateDir: stateDir, VerifyTimeout: 2}, rt)
	_, err := engine.stepVerifyOnline(context.Background())
	var failure *stepFailure
	if !errors.As(err, &failure) || failure.code != 1 || !strings.Contains(failure.detail, "did not report a live dial-out channel within 2s") {
		t.Fatalf("stepVerifyOnline error = %v", err)
	}

	writeText(t, filepath.Join(stateDir, "node-status.json"), fmt.Sprintf(`{"state":"connected","updated_unix":%d}`, 1_700_000_000))
	result, err := engine.stepVerifyOnline(context.Background())
	if err != nil || result.detail != "agent connected (node status)" {
		t.Fatalf("fresh status verify = %+v, %v", result, err)
	}
}

func TestPruneArtifactsForgetsRemovedInstallRecordPrefix(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, ".local", "lib", "vrooli-bridge", "bootstrap")
	oldDir := filepath.Join(root, "artifacts-old")
	currentDir := filepath.Join(root, "artifacts-current")
	runtimeDir := filepath.Join(home, "vrooli")
	for _, dir := range []string{oldDir, currentDir, runtimeDir} {
		writeText(t, filepath.Join(dir, "marker"), "x")
	}
	if err := cliinstall.RecordInstallEntries(home,
		cliinstall.InstallEntry{Scope: cliinstall.ScopeAgent, Kind: cliinstall.EntryBinary, Path: filepath.Join(oldDir, "vrooli-bridge"), Prefix: oldDir},
		cliinstall.InstallEntry{Scope: cliinstall.ScopeAgent, Kind: cliinstall.EntryBinary, Path: filepath.Join(currentDir, "vrooli-bridge"), Prefix: currentDir},
		cliinstall.InstallEntry{Scope: cliinstall.ScopeRuntime, Kind: cliinstall.EntryDirectory, Path: runtimeDir, Prefix: runtimeDir},
	); err != nil {
		t.Fatal(err)
	}
	fake := &fakeExec{}
	rt, _, _, _ := newTestRuntime(t, home, fake, "linux", "amd64", 0)
	engine := New(Options{StateDir: filepath.Join(home, "state"), VrooliBin: filepath.Join(currentDir, "vrooli")}, rt)
	engine.prebuilt = true
	result, err := engine.stepPruneArtifacts(context.Background())
	if err != nil {
		t.Fatalf("stepPruneArtifacts: %v", err)
	}
	if !strings.Contains(result.detail, "removed 1 earlier artifact directories; kept") {
		t.Fatalf("detail = %q", result.detail)
	}
	if _, err := os.Stat(oldDir); !os.IsNotExist(err) {
		t.Fatalf("old artifact directory survived: %v", err)
	}
	if _, err := os.Stat(currentDir); err != nil {
		t.Fatalf("current artifact directory removed: %v", err)
	}
	record, err := os.ReadFile(filepath.Join(home, ".vrooli", "state", "install-record.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(record), "artifacts-old") || !strings.Contains(string(record), "artifacts-current") || !strings.Contains(string(record), "runtime") {
		t.Fatalf("install record = %s", record)
	}
}

func TestEnsureGitBaseRestoresShippedTreeWithoutChangingFiles(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	origin := t.TempDir()
	runGit := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	runGit(origin, "init", "-q", "-b", "main")
	writeText(t, filepath.Join(origin, "a.txt"), "committed\n")
	runGit(origin, "add", ".")
	runGit(origin, "commit", "-q", "-m", "base")
	sha := runGit(origin, "rev-parse", "HEAD")

	home := t.TempDir()
	tree := filepath.Join(home, "vrooli")
	writeText(t, filepath.Join(tree, "a.txt"), "shipped edit\n")
	rt, _, _, _ := newTestRuntime(t, home, OSExecer{}, "linux", "amd64", 0)
	rt.Environ = os.Environ()
	rt.LookPath = exec.LookPath
	engine := New(Options{
		RepoURL:       "file://" + origin,
		Revision:      sha,
		GitBaseBranch: "main",
	}, rt)
	engine.ensureGitBase(context.Background(), tree)
	if !strings.HasPrefix(engine.gitBaseNote, "git base ") {
		t.Fatalf("gitBaseNote = %q", engine.gitBaseNote)
	}
	if got := runGit(tree, "rev-parse", "HEAD"); got != sha {
		t.Fatalf("HEAD = %s, want %s", got, sha)
	}
	if got := strings.TrimSpace(readFileString(filepath.Join(tree, "a.txt"))); got != "shipped edit" {
		t.Fatalf("shipped file changed: %q", got)
	}
}

func TestProductionJoinResourceSelection(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts Options
		want string
	}{
		{"connection only", Options{SetupProfile: "production"}, "none"},
		{"no apps", Options{SetupProfile: "production", SetupScenarios: "none"}, "none"},
		{"chosen resources", Options{SetupProfile: "production", SetupResources: "postgres,redis"}, "postgres,redis"},
		{"project defaults requested", Options{SetupProfile: "production", SetupResources: "enabled"}, "enabled"},
		{"development", Options{SetupProfile: "development"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, _, _, _ := newTestRuntime(t, t.TempDir(), &fakeExec{}, "linux", "amd64", 0)
			engine := New(tc.opts, rt)
			flags := engine.setupFlags(t.Context(), false)
			var selected string
			for i, flag := range flags {
				if flag == "--resources" {
					if selected != "" || i+1 == len(flags) {
						t.Fatalf("ambiguous resource selection: %v", flags)
					}
					selected = flags[i+1]
				}
			}
			if planned := engine.planPosture().Resources; planned != tc.want || selected != tc.want {
				t.Fatalf("resources: planned %q, applied %q, want %q", planned, selected, tc.want)
			}
		})
	}
}

func TestSetupFlagsMatchFixtureOrder(t *testing.T) {
	home := t.TempDir()
	rt, _, _, _ := newTestRuntime(t, home, &fakeExec{}, "linux", "amd64", 0)
	engine := New(Options{}, rt)
	if flags := strings.Join(engine.setupFlags(context.Background(), false), " "); flags != "--onboarding none" {
		t.Fatalf("Linux no-selection flags = %q, want --onboarding none", flags)
	}
	rtDarwin, _, _, _ := newTestRuntime(t, home, &fakeExec{}, "darwin", "amd64", 0)
	engine = New(Options{
		SetupEnvironment: "development",
		SetupResources:   "none",
		SetupScenarios:   "none",
		IncludeOptional:  true,
	}, rtDarwin)
	got := strings.Join(engine.setupFlags(context.Background(), true), " ")
	want := "--bootstrap-only --environment development --resources none --scenarios none --include-optional --onboarding none --sudo-mode ask"
	if got != want {
		t.Fatalf("Darwin prebuilt setup flags = %q, want %q", got, want)
	}
}

func TestSourceBuildStepsUseGoModulesAndInstallStableLauncher(t *testing.T) {
	home := t.TempDir()
	checkout := filepath.Join(home, "Vrooli")
	stateDir := filepath.Join(home, "state")
	for _, dir := range []string{
		filepath.Join(checkout, "scenarios", "vrooli-bridge", "agent"),
		filepath.Join(checkout, "scenarios", "vrooli-bridge", "cli"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	fake := &fakeExec{}
	fake.fn = func(spec ExecSpec) (ExecResult, error) {
		if spec.Name != "go" || len(spec.Args) < 5 {
			return ExecResult{}, fmt.Errorf("unexpected command: %s %s", spec.Name, strings.Join(spec.Args, " "))
		}
		out := ""
		for i, arg := range spec.Args {
			if arg == "-o" && i+1 < len(spec.Args) {
				out = spec.Args[i+1]
			}
		}
		if out == "" {
			return ExecResult{}, fmt.Errorf("go build missing -o: %v", spec.Args)
		}
		writeExecutable(t, out, "#!/bin/sh\n")
		if !strings.Contains(strings.Join(spec.Env, " "), "GOWORK=off") {
			return ExecResult{}, fmt.Errorf("go build missing GOWORK=off: %v", spec.Env)
		}
		return ExecResult{ExitCode: 0}, nil
	}
	rt, _, _, _ := newTestRuntime(t, home, fake, "linux", "amd64", 0)
	rt.LookPath = func(name string) (string, error) {
		if name == "go" {
			return "/usr/bin/go", nil
		}
		return "", exec.ErrNotFound
	}
	engine := New(Options{
		CheckoutDir: checkout,
		StateDir:    stateDir,
		WorkDir:     checkout,
	}, rt)
	result, err := engine.stepBuildAgent(context.Background())
	if err != nil || result.skipped || !strings.HasPrefix(result.detail, "built ") {
		t.Fatalf("stepBuildAgent = %+v, %v", result, err)
	}
	result, err = engine.stepInstallStableAgent(context.Background())
	if err != nil || result.skipped {
		t.Fatalf("stepInstallStableAgent = %+v, %v", result, err)
	}
	stable := filepath.Join(home, ".local", "bin", "vrooli-bridge-agent")
	if engine.agentBin != stable || !isExecutable(stable, "linux") {
		t.Fatalf("stable agent = %q exists=%v", engine.agentBin, isExecutable(stable, "linux"))
	}
	result, err = engine.stepBuildCLI(context.Background())
	if err != nil || result.skipped || !strings.HasPrefix(result.detail, "built ") {
		t.Fatalf("stepBuildCLI = %+v, %v", result, err)
	}
	if !strings.HasSuffix(engine.bridgeCLI, filepath.Join("bin", "vrooli-bridge")) || !isExecutable(engine.bridgeCLI, "linux") {
		t.Fatalf("bridge CLI = %q", engine.bridgeCLI)
	}
	agentCall, found := fake.find("go", "-o", "vrooli-bridge-agent")
	if !found || agentCall.Dir != filepath.Join(checkout, "scenarios", "vrooli-bridge", "agent") {
		t.Fatalf("agent build call = %+v found=%v", agentCall, found)
	}
}

func TestPrepareDiscoversNodeBundleBesideRunningCLI(t *testing.T) {
	home := t.TempDir()
	custom := filepath.Join(home, "custom-install")
	for _, name := range []string{"vrooli", "vrooli-bridge-agent", "vrooli-bridge"} {
		writeExecutable(t, filepath.Join(custom, name), "#!/bin/sh\n")
	}
	rt, _, _, _ := newTestRuntime(t, home, &fakeExec{}, "linux", "amd64", 0)
	rt.ExePath = filepath.Join(custom, "vrooli")
	engine := New(Options{ControlPlaneURL: "http://cp:18767", StateDir: filepath.Join(home, "state")}, rt)
	engine.prepare()
	if !engine.prebuilt {
		t.Fatalf("prebuilt = false; opts = %+v", engine.opts)
	}
	for got, want := range map[string]string{
		engine.vrooliBin: filepath.Join(custom, "vrooli"),
		engine.agentBin:  filepath.Join(custom, "vrooli-bridge-agent"),
		engine.bridgeCLI: filepath.Join(custom, "vrooli-bridge"),
	} {
		if got != want {
			t.Fatalf("discovered path = %q, want %q", got, want)
		}
	}
}

func TestPrepareDoesNotUseReleaseSourceWhenRevisionRequested(t *testing.T) {
	home := t.TempDir()
	releaseSource := repocontract.SourceRootInCache(home, "release")
	writeText(t, repocontract.ContractPath(releaseSource), "{}\n")
	writeText(t, repocontract.SourceRootPointerPath(home), releaseSource+"\n")
	rt, _, _, _ := newTestRuntime(t, home, &fakeExec{}, "linux", "amd64", 0)
	engine := New(Options{
		ControlPlaneURL: "http://cp:18767",
		Revision:        "deadbeef",
		StateDir:        filepath.Join(home, "state"),
	}, rt)
	engine.prepare()
	if engine.opts.SourceDir != "" {
		t.Fatalf("prepare used release source %q for explicit revision", engine.opts.SourceDir)
	}
	if engine.opts.CheckoutDir != "" {
		t.Fatalf("prepare pinned release checkout to %q", engine.opts.CheckoutDir)
	}

	unpinned := New(Options{ControlPlaneURL: "http://cp:18767", StateDir: filepath.Join(home, "state")}, rt)
	unpinned.prepare()
	if unpinned.opts.SourceDir != releaseSource {
		t.Fatalf("unpinned source dir = %q, want release source %q", unpinned.opts.SourceDir, releaseSource)
	}
}

func TestPreparePinnedRevisionDoesNotUseReleaseNodeBundle(t *testing.T) {
	home := t.TempDir()
	bin := nodestate.RuntimeBinDir(home)
	for _, name := range []string{"vrooli", "vrooli-bridge-agent", "vrooli-bridge"} {
		writeExecutable(t, filepath.Join(bin, name), "#!/bin/sh\n")
	}
	rt, _, _, _ := newTestRuntime(t, home, &fakeExec{}, "linux", "amd64", 0)
	engine := New(Options{
		ControlPlaneURL: "http://cp:18767",
		Revision:        "deadbeef",
		StateDir:        filepath.Join(home, "state"),
	}, rt)
	engine.prepare()
	if engine.agentBin != "" || engine.bridgeCLI != "" {
		t.Fatalf("pinned revision reused release node bundle: agent=%q cli=%q", engine.agentBin, engine.bridgeCLI)
	}
	if engine.prebuilt {
		t.Fatal("pinned revision reported prebuilt bundle from release install")
	}
	if engine.vrooliBin == "" {
		t.Fatal("pinned revision lost the release CLI needed to run setup")
	}
}

func TestInstallPrebuiltFileRepairsPermissionsAndReplacesLinks(t *testing.T) {
	if runtime.GOOS == platformWindows {
		t.Skip("POSIX modes and symlinks")
	}
	dir := t.TempDir()
	src, dest := filepath.Join(dir, "source"), filepath.Join(dir, "installed")
	writeExecutable(t, src, "binary")
	if err := os.Symlink(src, dest); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []os.FileMode{0o755, 0o700} {
		if err := installPrebuiltFile(src, dest, mode); err != nil {
			t.Fatal(err)
		}
		if info, err := os.Lstat(dest); err != nil || info.Mode() != mode {
			t.Fatalf("expected regular file with mode %o, got %v, %v", mode, info, err)
		}
	}
}

func TestBridgePrebuiltArtifactsMaterializeCanonicalCLIAndSupportBinaries(t *testing.T) {
	for _, goos := range []string{"linux", "windows"} {
		t.Run(goos, func(t *testing.T) {
			home := t.TempDir()
			artifacts := filepath.Join(home, "bootstrap", "artifacts-abc")
			vrooliName := executableName("vrooli", goos)
			agentName := executableName("vrooli-bridge-agent", goos)
			bridgeName := executableName("vrooli-bridge", goos)
			vrooli := filepath.Join(artifacts, vrooliName)
			agent := filepath.Join(artifacts, agentName)
			bridge := filepath.Join(artifacts, bridgeName)
			for _, path := range []string{vrooli, agent, bridge} {
				writeExecutable(t, path, "binary:"+filepath.Base(path))
				writeText(t, path+".fp", "fingerprint-abc123456789\n")
			}
			writeExecutable(t, filepath.Join(artifacts, executableName("vrooli-watchdog", goos)), "watchdog")
			loop := filepath.Join(artifacts, executableName("vrooli-autoheal-loop", goos))
			writeExecutable(t, loop, "loop")
			writeText(t, loop+".freshness.json", `{"version":1}`+"\n")
			rt, _, _, _ := newTestRuntime(t, home, &fakeExec{}, goos, "amd64", 0)
			engine := New(Options{
				ControlPlaneURL: "http://cp:18767", VrooliBin: vrooli, AgentBin: agent, BridgeCLI: bridge,
				StateDir: filepath.Join(home, "state"),
			}, rt)
			engine.prepare()
			if err := engine.installPrebuiltRuntimeCLI(); err != nil {
				t.Fatalf("installPrebuiltRuntimeCLI: %v", err)
			}
			canonical := filepath.Join(home, ".vrooli", "bin", vrooliName)
			if engine.installedCLI != canonical || engine.effectiveVrooliBin() != canonical {
				t.Fatalf("installedCLI=%q effective=%q, want %q", engine.installedCLI, engine.effectiveVrooliBin(), canonical)
			}
			for _, path := range []string{
				canonical, canonical + ".fp",
				filepath.Join(home, ".vrooli", "bin", executableName("vrooli-watchdog", goos)),
				filepath.Join(home, ".vrooli", "bin", executableName("vrooli-autoheal-loop", goos)),
				filepath.Join(home, ".vrooli", "bin", executableName("vrooli-autoheal-loop", goos)+".freshness.json"),
			} {
				if _, err := os.Stat(path); err != nil {
					t.Fatalf("canonical artifact %s missing: %v", path, err)
				}
			}
			if content := readFileString(canonical); content != "binary:"+vrooliName {
				t.Fatalf("canonical CLI content = %q", content)
			}
			before, err := os.Stat(canonical)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(canonical + ".fp"); err != nil {
				t.Fatal(err)
			}
			if err := engine.installPrebuiltRuntimeCLI(); err != nil {
				t.Fatal(err)
			}
			after, err := os.Stat(canonical)
			if err != nil || !os.SameFile(before, after) {
				t.Fatalf("same build displaced the supervisor's live executable: %v", err)
			}
			if got := readFileString(canonical + ".fp"); got != "fingerprint-abc123456789\n" {
				t.Fatalf("missing sidecar was not repaired: %q", got)
			}
			writeExecutable(t, vrooli, "update:"+vrooliName)
			if err := engine.installPrebuiltRuntimeCLI(); err != nil {
				t.Fatal(err)
			}
			if got := readFileString(canonical); got != "update:"+vrooliName {
				t.Fatalf("same-size update did not replace CLI: %q", got)
			}
		})
	}
}
