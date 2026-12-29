//nolint:goconst // test data deliberately reuses stable command fixtures.
package remotesessionprotection

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/hostreqspec"
)

const (
	remoteSessionListUnitFiles = "list-unit-files"
	remoteSessionMkdir         = "mkdir"
	remoteSessionFstab         = "/etc/fstab"
)

const procMeminfo = "/proc/meminfo"

func TestSetupProtectionRequiresVerifiedAppliedState(t *testing.T) {
	for _, state := range []hostreqkit.ExecutionState{hostreqkit.ExecutionApplied, hostreqkit.ExecutionAlreadyPresent} {
		if !setupProtectionApplied(hostreqkit.ItemStatus{Applied: true, ExecutionState: state}) {
			t.Errorf("state %q with Applied=true was rejected", state)
		}
	}
	for _, state := range []hostreqkit.ExecutionState{
		hostreqkit.ExecutionUnsupported,
		hostreqkit.ExecutionNotApplicable,
		hostreqkit.ExecutionManualActionRequired,
		hostreqkit.ExecutionWouldApply,
		hostreqkit.ExecutionFailed,
	} {
		status := hostreqkit.ItemStatus{ExecutionState: state, Notes: []string{"state detail"}}
		if setupProtectionApplied(status) {
			t.Errorf("state %q was incorrectly accepted as applied", state)
		}
		if err := setupProtectionNotApplied(status); err == nil || !strings.Contains(err.Error(), "state detail") {
			t.Errorf("state %q error = %v, want contextual failure", state, err)
		}
	}
}

// ── Helpers ──────────────────────────────────────────────────────────────────

var stubAll = remoteSessionStubAll

func remoteSessionStubAll(t *testing.T) func() {
	t.Helper()
	origLookPath := hostreqkit.LookPathFn
	origReadFile := hostreqkit.ReadFileFn
	origCombinedOutput := hostreqkit.CombinedOutputFn
	origRunCommand := hostreqkit.RunCommandFn
	origCompetingSwaps := CompetingSwapsFn
	origReservationLstat := reservationLstat
	origReservationReadDir := reservationReadDir
	// Default stubs: no commands found, no files exist, no desktop detected
	hostreqkit.LookPathFn = func(string) (string, error) { return "", os.ErrNotExist }
	hostreqkit.ReadFileFn = func(string) ([]byte, error) { return nil, os.ErrNotExist }
	hostreqkit.CombinedOutputFn = func(string, ...string) ([]byte, error) { return nil, fmt.Errorf("stubbed") }
	hostreqkit.RunCommandFn = func(string, []string, hostreqkit.EnsureOptions) error { return nil }
	reservationReadDir = func(string) ([]os.DirEntry, error) { return nil, os.ErrNotExist }
	reservationLstat = func(path string) (os.FileInfo, error) {
		for _, destination := range []string{ancestorSlicePath, desktopSlicePath} {
			for dir := filepath.Dir(destination); ; dir = filepath.Dir(dir) {
				if path == dir {
					return reservationTestFileInfo{mode: os.ModeDir | 0o755}, nil
				}
				if filepath.Dir(dir) == dir {
					break
				}
			}
		}

		data, err := hostreqkit.ReadFileFn(path)
		if err != nil {
			return nil, err
		}
		return reservationTestFileInfo{size: int64(len(data))}, nil
	}
	// Default: no competing swaps. Tests that exercise the dedup-warning path
	// override.
	CompetingSwapsFn = func() []string { return nil }
	return func() {
		hostreqkit.LookPathFn = origLookPath
		hostreqkit.ReadFileFn = origReadFile
		hostreqkit.CombinedOutputFn = origCombinedOutput
		hostreqkit.RunCommandFn = origRunCommand
		CompetingSwapsFn = origCompetingSwaps
		reservationLstat = origReservationLstat
		reservationReadDir = origReservationReadDir
	}
}

var newTestHandler = remoteSessionTestHandler

func remoteSessionTestHandler() hostreqkit.Handler {
	return NewHandler(hostreqkit.SafeguardManifest{
		Name:        "remote_session_protection",
		Description: "test safeguard",
		Handler:     "remote_session_protection",
		Platforms:   []string{"linux"},
	})
}

var linuxHost = remoteSessionLinuxHost

func remoteSessionLinuxHost() hostreqkit.Host {
	return hostreqkit.Host{
		OS:              "linux",
		PackageManager:  "apt-get",
		SupportsSysctl:  true,
		SupportsSystemd: true,
	}
}

func baseReq() hostreqspec.ResolvedRequirement {
	return hostreqspec.ResolvedRequirement{
		Name:     "remote_session_protection",
		Kind:     hostreqspec.KindSafeguard,
		Required: true,
	}
}

// fakeMeminfo returns /proc/meminfo content for the given RAM in GB.
func fakeMeminfo(ramGB int, swapGB int) string {
	memKB := ramGB * 1024 * 1024
	swapKB := swapGB * 1024 * 1024
	return fmt.Sprintf("MemTotal:       %d kB\nMemFree:        %d kB\nMemAvailable:   %d kB\nSwapTotal:      %d kB\nSwapFree:       %d kB\n",
		memKB, memKB/2, memKB/2, swapKB, swapKB)
}

// ── Name and Kind ────────────────────────────────────────────────────────────

// ── Inspect: early returns ───────────────────────────────────────────────────

func TestInspectNoSysctlNoSystemdNotApplicable(t *testing.T) {
	h := newTestHandler()
	host := linuxHost()
	host.SupportsSysctl = false
	host.SupportsSystemd = false
	status := h.Inspect(host, baseReq())
	if status.SupportClass != hostreqkit.SupportNotApplicable {
		t.Fatalf("SupportClass = %q", status.SupportClass)
	}
}

// ── Inspect: static files (no desktop) ───────────────────────────────────────

func TestInspectAllStaticFilesPresent(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	hostreqkit.ReadFileFn = func(path string) ([]byte, error) {
		switch path {
		case procMeminfo:
			return []byte(fakeMeminfo(16, 16)), nil
		case sysctlPath:
			return []byte(sysctlContent), nil
		case systemdPath:
			return []byte(unitContent), nil
		case logindPath:
			return []byte(logindContent), nil
		default:
			return nil, os.ErrNotExist
		}
	}

	status := newTestHandler().Inspect(linuxHost(), baseReq())
	if !status.Applied {
		t.Fatalf("expected Applied = true, notes: %v", status.Notes)
	}
	if status.ExecutionState != hostreqkit.ExecutionAlreadyPresent {
		t.Fatalf("ExecutionState = %q", status.ExecutionState)
	}
}

func TestInspectPartialStaticFilesMissing(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	hostreqkit.ReadFileFn = func(path string) ([]byte, error) {
		if path == sysctlPath {
			return []byte(sysctlContent), nil
		}
		return nil, os.ErrNotExist
	}

	status := newTestHandler().Inspect(linuxHost(), baseReq())
	if status.Applied {
		t.Fatal("expected Applied = false when systemd files missing")
	}
	foundPending := false
	for _, note := range status.Notes {
		if strings.Contains(note, "pending managed files") {
			foundPending = true
		}
	}
	if !foundPending {
		t.Fatalf("expected pending note, got %v", status.Notes)
	}
}

func TestInspectSysctlOnlyHost(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	hostreqkit.ReadFileFn = func(path string) ([]byte, error) {
		if path == sysctlPath {
			return []byte(sysctlContent), nil
		}
		return nil, os.ErrNotExist
	}

	host := linuxHost()
	host.SupportsSystemd = false
	status := newTestHandler().Inspect(host, baseReq())
	if !status.Applied {
		t.Fatal("sysctl-only host with matching file should be Applied")
	}
}

// ── Inspect: with desktop detected ──────────────────────────────────────────

func TestInspectDesktopDetectedAllPresent(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	alloc := memoryAllocation{
		systemMB:       32768,
		desktopMinMB:   4915,
		desktopLowMB:   6963,
		workloadHighMB: 27852,
		workloadMaxMB:  31129,
		targetSwapGB:   32,
	}

	hostreqkit.CombinedOutputFn = func(name string, args ...string) ([]byte, error) {
		if name == "systemctl" && len(args) > 0 && args[0] == remoteSessionListUnitFiles {
			return []byte("gdm3.service enabled enabled\n"), nil
		}
		return nil, fmt.Errorf("stubbed")
	}

	hostreqkit.ReadFileFn = func(path string) ([]byte, error) {
		switch path {
		case sysctlPath:
			return []byte(sysctlContent), nil
		case systemdPath:
			return []byte(unitContent), nil
		case logindPath:
			return []byte(logindContent), nil
		case procMeminfo:
			return []byte(fakeMeminfo(32, 32)), nil
		case ancestorSlicePath:
			return []byte(ancestorSliceContent(alloc.desktopMinMB, alloc.desktopLowMB)), nil
		case desktopSlicePath:
			return []byte(desktopSliceContent(alloc)), nil
		case workloadSlicePath:
			return []byte(workloadSliceContent()), nil
		case dockerDaemonJSON:
			return nil, os.ErrNotExist // Docker not configured, but not installed either
		default:
			return nil, os.ErrNotExist
		}
	}

	// Docker not on PATH, so docker config not checked
	hostreqkit.LookPathFn = func(name string) (string, error) {
		return "", os.ErrNotExist
	}

	modelReservationReadback(t)
	status := newTestHandler().Inspect(linuxHost(), baseReq())
	if !status.Applied {
		t.Fatalf("expected Applied = true, notes: %v", status.Notes)
	}
}

func TestInspectDesktopDetectedSliceMissing(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	hostreqkit.CombinedOutputFn = func(name string, args ...string) ([]byte, error) {
		if name == "systemctl" && len(args) > 0 && args[0] == remoteSessionListUnitFiles {
			return []byte("lightdm.service enabled\n"), nil
		}
		return nil, fmt.Errorf("stubbed")
	}

	hostreqkit.ReadFileFn = func(path string) ([]byte, error) {
		switch path {
		case sysctlPath:
			return []byte(sysctlContent), nil
		case systemdPath:
			return []byte(unitContent), nil
		case logindPath:
			return []byte(logindContent), nil
		case procMeminfo:
			return []byte(fakeMeminfo(16, 16)), nil
		default:
			return nil, os.ErrNotExist
		}
	}

	modelReservationReadback(t)
	status := newTestHandler().Inspect(linuxHost(), baseReq())
	if status.Applied {
		t.Fatal("expected Applied = false when desktop slice files missing")
	}
	foundDesktopSlice := false
	for _, note := range status.Notes {
		if strings.Contains(note, desktopSlicePath) {
			foundDesktopSlice = true
		}
	}
	if !foundDesktopSlice {
		t.Fatalf("expected desktop slice in pending, got %v", status.Notes)
	}
}

func TestInspectDesktopDetectedInsufficientSwap(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	alloc := memoryAllocation{
		systemMB:       32768,
		desktopMinMB:   4915,
		desktopLowMB:   6963,
		workloadHighMB: 27852,
		workloadMaxMB:  31129,
		targetSwapGB:   32,
	}

	hostreqkit.CombinedOutputFn = func(name string, args ...string) ([]byte, error) {
		if name == "systemctl" && len(args) > 0 && args[0] == remoteSessionListUnitFiles {
			return []byte("gdm.service enabled\n"), nil
		}
		return nil, fmt.Errorf("stubbed")
	}

	hostreqkit.ReadFileFn = func(path string) ([]byte, error) {
		switch path {
		case sysctlPath:
			return []byte(sysctlContent), nil
		case systemdPath:
			return []byte(unitContent), nil
		case logindPath:
			return []byte(logindContent), nil
		case procMeminfo:
			return []byte(fakeMeminfo(32, 4)), nil // only 4GB swap, need 32GB
		case desktopSlicePath:
			return []byte(desktopSliceContent(alloc)), nil
		case workloadSlicePath:
			return []byte(workloadSliceContent()), nil
		default:
			return nil, os.ErrNotExist
		}
	}

	status := newTestHandler().Inspect(linuxHost(), baseReq())
	if status.Applied {
		t.Fatal("expected Applied = false when swap insufficient")
	}
	foundSwap := false
	for _, note := range status.Notes {
		if strings.Contains(note, swapFile) {
			foundSwap = true
		}
	}
	if !foundSwap {
		t.Fatalf("expected swapfile in pending, got %v", status.Notes)
	}
}

func TestInspectDesktopDetectedDockerNotConfigured(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	alloc := memoryAllocation{
		systemMB:       32768,
		desktopMinMB:   4915,
		desktopLowMB:   6963,
		workloadHighMB: 27852,
		workloadMaxMB:  31129,
		targetSwapGB:   32,
	}

	hostreqkit.CombinedOutputFn = func(name string, args ...string) ([]byte, error) {
		if name == "systemctl" && len(args) > 0 && args[0] == remoteSessionListUnitFiles {
			return []byte("gdm3.service enabled\n"), nil
		}
		return nil, fmt.Errorf("stubbed")
	}

	hostreqkit.LookPathFn = func(name string) (string, error) {
		if name == "docker" {
			return "/usr/bin/docker", nil
		}
		return "", os.ErrNotExist
	}

	hostreqkit.ReadFileFn = func(path string) ([]byte, error) {
		switch path {
		case sysctlPath:
			return []byte(sysctlContent), nil
		case systemdPath:
			return []byte(unitContent), nil
		case logindPath:
			return []byte(logindContent), nil
		case procMeminfo:
			return []byte(fakeMeminfo(32, 32)), nil
		case desktopSlicePath:
			return []byte(desktopSliceContent(alloc)), nil
		case workloadSlicePath:
			return []byte(workloadSliceContent()), nil
		case dockerDaemonJSON:
			return []byte(`{}`), nil // Docker installed but not configured
		default:
			return nil, os.ErrNotExist
		}
	}

	status := newTestHandler().Inspect(linuxHost(), baseReq())
	if status.Applied {
		t.Fatal("expected Applied = false when Docker not configured")
	}
	foundDocker := false
	for _, note := range status.Notes {
		if strings.Contains(note, dockerDaemonJSON) {
			foundDocker = true
		}
	}
	if !foundDocker {
		t.Fatalf("expected docker daemon.json in pending, got %v", status.Notes)
	}
}

// ── Apply: early returns ─────────────────────────────────────────────────────

// ── Apply: static files (no desktop) ─────────────────────────────────────────

func TestApplyStaticCommandsNoDesktop(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	hostreqkit.LookPathFn = func(name string) (string, error) {
		if name == "sudo" || name == remoteSessionMkdir || name == "install" || name == "sysctl" || name == "systemctl" {
			return "/usr/bin/" + name, nil
		}
		return "", os.ErrNotExist
	}

	hostreqkit.ReadFileFn = func(path string) ([]byte, error) {
		if path == procMeminfo {
			return []byte(fakeMeminfo(16, 16)), nil
		}
		return nil, os.ErrNotExist
	}
	var calls []string
	hostreqkit.RunCommandFn = func(name string, args []string, opts hostreqkit.EnsureOptions) error {
		calls = append(calls, name+" "+strings.Join(args, " "))
		return nil
	}

	status, err := newTestHandler().Apply(linuxHost(), hostreqkit.ItemStatus{
		SupportClass: hostreqkit.SupportSupported,
	}, hostreqkit.EnsureOptions{SudoMode: "ask"})
	if err != nil {
		t.Fatal(err)
	}
	if !status.Applied {
		t.Fatal("expected Applied = true")
	}
	if status.ExecutionState != hostreqkit.ExecutionApplied {
		t.Fatalf("ExecutionState = %q", status.ExecutionState)
	}

	// Expect 8 commands: mkdir, install, sysctl --system, mkdir, mkdir, install, install, systemctl daemon-reload
	if len(calls) != 8 {
		t.Fatalf("call count = %d, want 8; calls: %v", len(calls), calls)
	}

	needles := []string{
		"mkdir -p",
		"sysctl --system",
		"install -m 644",
		"systemctl daemon-reload",
	}
	for _, needle := range needles {
		found := false
		for _, call := range calls {
			if strings.Contains(call, needle) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected command containing %q, got %v", needle, calls)
		}
	}
}

type remoteProtectionSessionStub struct {
	hostreqkit.SetupPrivilegeSession
	calls int
}

func (s *remoteProtectionSessionStub) ApplyRemoteSessionProtection(context.Context) error {
	s.calls++
	return nil
}

func TestApplyUsesSetupPrivilegeSession(t *testing.T) {
	cleanup := stubAll(t)
	defer cleanup()
	commands := 0
	hostreqkit.RunCommandFn = func(string, []string, hostreqkit.EnsureOptions) error {
		commands++
		return fmt.Errorf("direct privileged command should not run")
	}
	session := &remoteProtectionSessionStub{}
	status := hostreqkit.ItemStatus{SupportClass: hostreqkit.SupportSupported}
	got, err := newTestHandler().Apply(linuxHost(), status, hostreqkit.EnsureOptions{
		Context: context.Background(), SetupPrivilegeSession: session,
	})
	if err != nil {
		t.Fatal(err)
	}
	if session.calls != 1 || commands != 0 || !got.Applied || got.ExecutionState != hostreqkit.ExecutionApplied {
		t.Fatalf("status=%+v session calls=%d direct commands=%d", got, session.calls, commands)
	}
}

func TestApplySysctlOnlyHost(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	hostreqkit.LookPathFn = func(name string) (string, error) {
		if name == "sudo" || name == remoteSessionMkdir || name == "install" || name == "sysctl" {
			return "/usr/bin/" + name, nil
		}
		return "", os.ErrNotExist
	}

	var calls []string
	hostreqkit.RunCommandFn = func(name string, args []string, opts hostreqkit.EnsureOptions) error {
		calls = append(calls, name+" "+strings.Join(args, " "))
		return nil
	}

	host := linuxHost()
	host.SupportsSystemd = false
	status, err := newTestHandler().Apply(host, hostreqkit.ItemStatus{
		SupportClass: hostreqkit.SupportSupported,
	}, hostreqkit.EnsureOptions{SudoMode: "ask"})
	if err != nil {
		t.Fatal(err)
	}
	if !status.Applied {
		t.Fatal("expected Applied = true")
	}
	if len(calls) != 3 {
		t.Fatalf("call count = %d, want 3; calls: %v", len(calls), calls)
	}
}

func TestApplyMkdirFailure(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	hostreqkit.LookPathFn = func(name string) (string, error) {
		if name == "sudo" {
			return "/usr/bin/sudo", nil
		}
		return "", os.ErrNotExist
	}

	hostreqkit.RunCommandFn = func(name string, args []string, opts hostreqkit.EnsureOptions) error {
		for _, arg := range args {
			if arg == remoteSessionMkdir {
				return os.ErrPermission
			}
		}
		return nil
	}

	status, err := newTestHandler().Apply(linuxHost(), hostreqkit.ItemStatus{
		SupportClass: hostreqkit.SupportSupported,
	}, hostreqkit.EnsureOptions{SudoMode: "ask"})
	if err != nil {
		t.Fatal(err)
	}
	if status.ExecutionState != hostreqkit.ExecutionFailed {
		t.Fatalf("ExecutionState = %q, want failed", status.ExecutionState)
	}
}

// ── Apply: with desktop detected ─────────────────────────────────────────────

func TestApplyDesktopFullFlow(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	hostreqkit.LookPathFn = func(name string) (string, error) {
		switch name {
		case "sudo", remoteSessionMkdir, "install", "sysctl", "systemctl",
			"fallocate", "chmod", "mkswap", "swapon", "swapoff", "sh":
			return "/usr/bin/" + name, nil
		case "docker":
			return "/usr/bin/docker", nil
		}
		return "", os.ErrNotExist
	}

	hostreqkit.CombinedOutputFn = func(name string, args ...string) ([]byte, error) {
		if name == "systemctl" {
			if len(args) > 0 && args[0] == remoteSessionListUnitFiles {
				return []byte("gdm3.service enabled enabled\n"), nil
			}
			if len(args) > 0 && args[0] == "is-active" {
				return []byte("active"), nil
			}
		}
		return nil, fmt.Errorf("stubbed")
	}

	swapActivated := false
	hostreqkit.ReadFileFn = func(path string) ([]byte, error) {
		switch path {
		case "/proc/swaps":
			return []byte("Filename Type Size Used Priority\n"), nil
		case procMeminfo:
			if swapActivated {
				return []byte(fakeMeminfo(32, 32)), nil
			}
			return []byte(fakeMeminfo(32, 4)), nil // 32GB RAM, 4GB swap (needs more)
		case remoteSessionFstab:
			return []byte("# empty fstab\n"), nil
		case dockerDaemonJSON:
			return []byte(`{"log-driver":"json-file"}`), nil
		}
		return nil, os.ErrNotExist
	}

	var calls []string
	hostreqkit.RunCommandFn = func(name string, args []string, opts hostreqkit.EnsureOptions) error {
		if strings.Contains(name+" "+strings.Join(args, " "), "swapon") {
			swapActivated = true
		}
		calls = append(calls, name+" "+strings.Join(args, " "))
		return nil
	}

	modelReservationReadback(t)
	status, err := newTestHandler().Apply(linuxHost(), hostreqkit.ItemStatus{
		SupportClass: hostreqkit.SupportSupported,
	}, hostreqkit.EnsureOptions{SudoMode: "ask"})
	if err != nil {
		t.Fatal(err)
	}
	if !status.Applied {
		t.Fatalf("expected Applied = true, notes: %v", status.Notes)
	}

	// Verify key commands were issued
	needles := []string{
		"sysctl --system",          // static sysctl
		"systemctl daemon-reload",  // static daemon-reload
		"fallocate",                // swap creation
		"mkswap",                   // swap format
		"swapon",                   // swap activate
		"systemctl restart docker", // docker restart
	}
	for _, needle := range needles {
		found := false
		for _, call := range calls {
			if strings.Contains(call, needle) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected command containing %q, got %v", needle, calls)
		}
	}

	// Verify install commands for slice files
	foundDesktopSlice := false
	foundWorkloadSlice := false
	for _, call := range calls {
		if strings.Contains(call, "install") && strings.Contains(call, desktopSlicePath) {
			foundDesktopSlice = true
		}
		if strings.Contains(call, "install") && strings.Contains(call, workloadSlicePath) {
			foundWorkloadSlice = true
		}
	}
	if !foundDesktopSlice {
		t.Errorf("expected install for desktop slice, calls: %v", calls)
	}
	if !foundWorkloadSlice {
		t.Errorf("expected install for workload slice, calls: %v", calls)
	}
}

func TestApplyDesktopSwapSufficient(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	hostreqkit.LookPathFn = func(name string) (string, error) {
		switch name {
		case "sudo", remoteSessionMkdir, "install", "sysctl", "systemctl":
			return "/usr/bin/" + name, nil
		}
		return "", os.ErrNotExist
	}

	hostreqkit.CombinedOutputFn = func(name string, args ...string) ([]byte, error) {
		if name == "systemctl" && len(args) > 0 && args[0] == remoteSessionListUnitFiles {
			return []byte("gdm3.service enabled\n"), nil
		}
		return nil, fmt.Errorf("stubbed")
	}

	hostreqkit.ReadFileFn = func(path string) ([]byte, error) {
		if path == procMeminfo {
			return []byte(fakeMeminfo(16, 16)), nil // swap already sufficient
		}
		if path == remoteSessionFstab {
			return []byte(swapFile + " none swap sw 0 0\n"), nil
		}
		return nil, os.ErrNotExist
	}

	var calls []string
	hostreqkit.RunCommandFn = func(name string, args []string, opts hostreqkit.EnsureOptions) error {
		calls = append(calls, name+" "+strings.Join(args, " "))
		return nil
	}

	modelReservationReadback(t)
	status, err := newTestHandler().Apply(linuxHost(), hostreqkit.ItemStatus{
		SupportClass: hostreqkit.SupportSupported,
	}, hostreqkit.EnsureOptions{SudoMode: "ask"})
	if err != nil {
		t.Fatal(err)
	}
	if !status.Applied {
		t.Fatalf("expected Applied = true, notes: %v", status.Notes)
	}

	// Swap commands should NOT appear since swap is already sufficient
	for _, call := range calls {
		if strings.Contains(call, "fallocate") || strings.Contains(call, "mkswap") {
			t.Fatalf("unexpected swap command when swap is sufficient: %s", call)
		}
	}
}

func TestApplyDesktopProtectionRequiresMemoryInventory(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	hostreqkit.LookPathFn = func(name string) (string, error) {
		if name == "sudo" || name == remoteSessionMkdir || name == "install" || name == "sysctl" || name == "systemctl" {
			return "/usr/bin/" + name, nil
		}
		return "", os.ErrNotExist
	}

	hostreqkit.CombinedOutputFn = func(name string, args ...string) ([]byte, error) {
		if name == "systemctl" && len(args) > 0 && args[0] == remoteSessionListUnitFiles {
			return []byte("sddm.service enabled\n"), nil
		}
		return nil, fmt.Errorf("stubbed")
	}

	// /proc/meminfo unreadable → calculateMemory fails → desktop protection fails
	hostreqkit.ReadFileFn = func(path string) ([]byte, error) {
		return nil, os.ErrNotExist
	}

	hostreqkit.RunCommandFn = func(name string, args []string, opts hostreqkit.EnsureOptions) error {
		return nil
	}

	status, err := newTestHandler().Apply(linuxHost(), hostreqkit.ItemStatus{
		SupportClass: hostreqkit.SupportSupported,
	}, hostreqkit.EnsureOptions{SudoMode: "ask"})
	if err != nil {
		t.Fatal(err)
	}
	if status.Applied || status.ExecutionState != hostreqkit.ExecutionFailed {
		t.Fatalf("unreadable required memory inventory reported applied: %+v", status)
	}
	if !strings.Contains(strings.Join(status.Notes, " "), "memory") {
		t.Fatalf("missing inventory failure detail: %v", status.Notes)
	}
}

// ── Memory calculation ───────────────────────────────────────────────────────

func TestCalculateMemory32GB(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	hostreqkit.ReadFileFn = func(path string) ([]byte, error) {
		if path == procMeminfo {
			return []byte(fakeMeminfo(32, 0)), nil
		}
		return nil, os.ErrNotExist
	}

	alloc, err := calculateMemory()
	if err != nil {
		t.Fatal(err)
	}
	if alloc.systemMB != 32768 {
		t.Fatalf("systemMB = %d, want 32768", alloc.systemMB)
	}
	// 15% of 32768 = 4915, which is > 4096 minimum
	if alloc.desktopMinMB != 4915 {
		t.Fatalf("desktopMinMB = %d, want 4915", alloc.desktopMinMB)
	}
	if alloc.desktopLowMB != 4915+desktopBufferMB {
		t.Fatalf("desktopLowMB = %d, want %d", alloc.desktopLowMB, 4915+desktopBufferMB)
	}
	if alloc.targetSwapGB != 32 {
		t.Fatalf("targetSwapGB = %d, want 32", alloc.targetSwapGB)
	}
}

func TestCalculateMemory2GB(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	hostreqkit.ReadFileFn = func(path string) ([]byte, error) {
		if path == procMeminfo {
			return []byte(fakeMeminfo(2, 0)), nil
		}
		return nil, os.ErrNotExist
	}

	alloc, err := calculateMemory()
	if err != nil {
		t.Fatal(err)
	}
	// 15% of 2048 = 307, below 4096 minimum → clamped to 4096
	if alloc.desktopMinMB != desktopMinMB {
		t.Fatalf("desktopMinMB = %d, want %d (clamped to minimum)", alloc.desktopMinMB, desktopMinMB)
	}
	if alloc.targetSwapGB != 2 {
		t.Fatalf("targetSwapGB = %d, want 2", alloc.targetSwapGB)
	}
}

func TestCalculateMemory128GB(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	hostreqkit.ReadFileFn = func(path string) ([]byte, error) {
		if path == procMeminfo {
			return []byte(fakeMeminfo(128, 0)), nil
		}
		return nil, os.ErrNotExist
	}

	alloc, err := calculateMemory()
	if err != nil {
		t.Fatal(err)
	}
	// swap capped at 64GB
	if alloc.targetSwapGB != maxSwapGB {
		t.Fatalf("targetSwapGB = %d, want %d (capped)", alloc.targetSwapGB, maxSwapGB)
	}
}

func TestCalculateMemoryBadMeminfo(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	hostreqkit.ReadFileFn = func(path string) ([]byte, error) {
		if path == procMeminfo {
			return []byte("garbage content\n"), nil
		}
		return nil, os.ErrNotExist
	}

	_, err := calculateMemory()
	if err == nil {
		t.Fatal("expected error for unparseable meminfo")
	}
}

func TestParseMeminfoField(t *testing.T) {
	content := "MemTotal:       33554432 kB\nMemFree:        16777216 kB\nMemAvailable:   16777216 kB\nSwapTotal:      8388608 kB\nSwapFree:       8388608 kB\n"

	mem, swap, err := hostinventory.ParseLinuxMeminfo(content)
	if err != nil {
		t.Fatalf("ParseLinuxMeminfo: %v", err)
	}
	if v := mem.TotalBytes / 1024; v != 33554432 {
		t.Fatalf("MemTotal = %d, want 33554432", v)
	}
	if v := swap.TotalBytes / 1024; v != 8388608 {
		t.Fatalf("SwapTotal = %d, want 8388608", v)
	}
}

// ── Desktop detection ────────────────────────────────────────────────────────

func TestIsDesktopInstalledDisplayManager(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	hostreqkit.CombinedOutputFn = func(name string, args ...string) ([]byte, error) {
		if name == "systemctl" && len(args) > 0 && args[0] == remoteSessionListUnitFiles {
			return []byte("gdm3.service enabled enabled\nsshd.service enabled enabled\n"), nil
		}
		return nil, fmt.Errorf("stubbed")
	}

	if !isDesktopInstalled() {
		t.Fatal("expected desktop detected via gdm3")
	}
}

func TestIsDesktopInstalledDoesNotClassifyXrdpAsDisplayManager(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	hostreqkit.CombinedOutputFn = func(name string, args ...string) ([]byte, error) {
		if name == "systemctl" && len(args) > 0 && args[0] == remoteSessionListUnitFiles {
			return []byte("xrdp.service enabled\n"), nil
		}
		return nil, fmt.Errorf("stubbed")
	}

	if isDesktopInstalled() {
		t.Fatal("xrdp must not be classified as a display manager")
	}
}

func TestIsDesktopInstalledGuiProcess(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	hostreqkit.CombinedOutputFn = func(name string, args ...string) ([]byte, error) {
		if name == "pgrep" {
			for _, a := range args {
				if a == "Xorg" {
					return []byte("12345\n"), nil
				}
			}
		}
		return nil, fmt.Errorf("not found")
	}

	if !isDesktopInstalled() {
		t.Fatal("expected desktop detected via Xorg process")
	}
}

func TestIsDesktopInstalledHeadless(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	// Default stubs return errors → no desktop detected
	if isDesktopInstalled() {
		t.Fatal("expected no desktop on headless stub")
	}
}

// ── Content generators ───────────────────────────────────────────────────────

func TestDesktopSliceContent(t *testing.T) {
	alloc := memoryAllocation{desktopMinMB: 4096, desktopLowMB: 6144}
	content := desktopSliceContent(alloc)
	if !strings.Contains(content, "MemoryMin=4096M") {
		t.Fatalf("missing MemoryMin, got:\n%s", content)
	}
	if !strings.Contains(content, "MemoryLow=6144M") {
		t.Fatalf("missing MemoryLow, got:\n%s", content)
	}
	if !strings.Contains(content, "ManagedOOMPreference=omit") {
		t.Fatalf("missing ManagedOOMPreference, got:\n%s", content)
	}
}

func TestWorkloadSliceContent(t *testing.T) {
	content := workloadSliceContent()
	if !strings.Contains(content, "MemoryHigh=85%") {
		t.Fatalf("missing MemoryHigh, got:\n%s", content)
	}
	if !strings.Contains(content, "MemoryMax=95%") {
		t.Fatalf("missing MemoryMax, got:\n%s", content)
	}
	if !strings.Contains(content, "ManagedOOMMemoryPressure=kill") {
		t.Fatalf("missing ManagedOOMMemoryPressure, got:\n%s", content)
	}
}

// ── Docker config ────────────────────────────────────────────────────────────

func TestDockerConfigAppliedTrue(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	hostreqkit.ReadFileFn = func(path string) ([]byte, error) {
		if path == dockerDaemonJSON {
			return []byte(`{
				"exec-opts": ["native.cgroupdriver=systemd"],
				"cgroup-parent": "workload.slice",
				"log-driver": "json-file"
			}`), nil
		}
		return nil, os.ErrNotExist
	}

	if !dockerConfigApplied() {
		t.Fatal("expected docker config to be detected as applied")
	}
}

func TestDockerConfigAppliedMissingCgroupParent(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	hostreqkit.ReadFileFn = func(path string) ([]byte, error) {
		if path == dockerDaemonJSON {
			return []byte(`{"exec-opts": ["native.cgroupdriver=systemd"]}`), nil
		}
		return nil, os.ErrNotExist
	}

	if dockerConfigApplied() {
		t.Fatal("expected docker config NOT applied when cgroup parent missing")
	}
}

func TestDockerConfigAppliedNoFile(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	if dockerConfigApplied() {
		t.Fatal("expected docker config NOT applied when file missing")
	}
}

func TestDockerConfigMergesExisting(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	hostreqkit.LookPathFn = func(name string) (string, error) {
		if name == "sudo" || name == remoteSessionMkdir || name == "install" {
			return "/usr/bin/" + name, nil
		}
		return "", os.ErrNotExist
	}

	hostreqkit.ReadFileFn = func(path string) ([]byte, error) {
		if path == dockerDaemonJSON {
			return []byte(`{"log-driver":"json-file","storage-driver":"overlay2"}`), nil
		}
		return nil, os.ErrNotExist
	}

	var targetedDocker bool
	hostreqkit.RunCommandFn = func(name string, args []string, opts hostreqkit.EnsureOptions) error {
		for _, arg := range args {
			if arg == dockerDaemonJSON {
				targetedDocker = true
			}
		}
		return nil
	}

	hostreqkit.CombinedOutputFn = func(name string, args ...string) ([]byte, error) {
		return nil, fmt.Errorf("not running")
	}

	err := applyDockerConfig(hostreqkit.EnsureOptions{SudoMode: "ask"})
	if err != nil {
		t.Fatal(err)
	}
	if !targetedDocker {
		t.Fatal("expected docker daemon.json to be targeted by install command")
	}
}

// ── Swap management ──────────────────────────────────────────────────────────

func TestReadCurrentSwapGB(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	hostreqkit.ReadFileFn = func(path string) ([]byte, error) {
		if path == procMeminfo {
			return []byte(fakeMeminfo(32, 16)), nil
		}
		return nil, os.ErrNotExist
	}

	if got := readCurrentSwapGB(); got != 16 {
		t.Fatalf("readCurrentSwapGB = %d, want 16", got)
	}
}

func TestReadCurrentSwapGBNoMeminfo(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	if got := readCurrentSwapGB(); got != 0 {
		t.Fatalf("readCurrentSwapGB = %d, want 0 when meminfo unreadable", got)
	}
}

func TestEnsureSwapSkipsWhenSufficient(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	hostreqkit.ReadFileFn = func(path string) ([]byte, error) {
		if path == procMeminfo {
			return []byte(fakeMeminfo(16, 16)), nil
		}
		return nil, os.ErrNotExist
	}

	var calls []string
	hostreqkit.RunCommandFn = func(name string, args []string, opts hostreqkit.EnsureOptions) error {
		calls = append(calls, name)
		return nil
	}

	alloc := memoryAllocation{targetSwapGB: 16}
	if err := ensureSwap(alloc, hostreqkit.EnsureOptions{SudoMode: "ask"}); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 0 {
		t.Fatalf("expected no commands when swap sufficient, got %v", calls)
	}
}

func TestEnsureSwapFallocateFallbackToDd(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	hostreqkit.LookPathFn = func(name string) (string, error) {
		return "/usr/bin/" + name, nil
	}

	swapActivated := false
	hostreqkit.ReadFileFn = func(path string) ([]byte, error) {
		if path == "/proc/swaps" {
			return []byte("Filename Type Size Used Priority\n"), nil
		}
		if path == procMeminfo {
			if swapActivated {
				return []byte(fakeMeminfo(8, 8)), nil
			}
			return []byte(fakeMeminfo(8, 0)), nil
		}
		if path == remoteSessionFstab {
			return []byte(swapFile + " none swap sw 0 0\n"), nil // already in fstab
		}
		return nil, os.ErrNotExist
	}

	var calls []string
	hostreqkit.RunCommandFn = func(name string, args []string, opts hostreqkit.EnsureOptions) error {
		if strings.Contains(name+" "+strings.Join(args, " "), "swapon") {
			swapActivated = true
		}
		cmd := name + " " + strings.Join(args, " ")
		calls = append(calls, cmd)
		// Fail fallocate, succeed dd
		for _, a := range args {
			if a == "fallocate" {
				return fmt.Errorf("fallocate not supported")
			}
		}
		return nil
	}

	alloc := memoryAllocation{targetSwapGB: 8}
	if err := ensureSwap(alloc, hostreqkit.EnsureOptions{SudoMode: "ask"}); err != nil {
		t.Fatal(err)
	}

	foundDd := false
	for _, call := range calls {
		if strings.Contains(call, "dd") && strings.Contains(call, "if=/dev/zero") {
			foundDd = true
		}
	}
	if !foundDd {
		t.Fatalf("expected dd fallback, got %v", calls)
	}
}

// ── Competing-swap detection (Phase 4.5 — 2026-05-07 host-stability) ─────────

func TestInspectCompetingSwapNoteAppearsWhenExtraSwapActive(t *testing.T) {
	restore := stubAll(t)
	defer restore()
	CompetingSwapsFn = func() []string { return []string{"/swap.img"} }

	status := newTestHandler().Inspect(linuxHost(), hostreqspec.ResolvedRequirement{
		Name:     "remote_session_protection",
		Kind:     hostreqspec.KindSafeguard,
		Required: true,
	})

	joined := strings.Join(status.Notes, " | ")
	if !strings.Contains(joined, "/swap.img") {
		t.Errorf("expected note to name the competing swap path; got %v", status.Notes)
	}
	if !strings.Contains(joined, "competing swap area") {
		t.Errorf("expected `competing swap area` phrasing in note; got %v", status.Notes)
	}
	if !strings.Contains(joined, "swapoff") {
		t.Errorf("expected dedupe hint with swapoff in note; got %v", status.Notes)
	}
}

func TestInspectCompetingSwapNoteAbsentWhenNoExtras(t *testing.T) {
	restore := stubAll(t)
	defer restore()
	// stubAll defaults CompetingSwapsFn to return nil — leave it that way.

	status := newTestHandler().Inspect(linuxHost(), hostreqspec.ResolvedRequirement{
		Name:     "remote_session_protection",
		Kind:     hostreqspec.KindSafeguard,
		Required: true,
	})

	for _, n := range status.Notes {
		if strings.Contains(n, "competing swap area") {
			t.Errorf("did not expect competing-swap note when none active; got: %v", status.Notes)
		}
	}
}

func TestCompetingSwapsFnFiltersManagedFile(t *testing.T) {
	origCombinedOutput := hostreqkit.CombinedOutputFn
	defer func() { hostreqkit.CombinedOutputFn = origCombinedOutput }()

	// Mimic `swapon --show=NAME --noheadings` output with both files active.
	// The managed swapFile must be filtered out; everything else surfaces.
	hostreqkit.CombinedOutputFn = func(name string, args ...string) ([]byte, error) {
		if name == "swapon" {
			return []byte("/swap.img\n" + swapFile + "\n/mnt/encrypted-swap\n"), nil
		}
		return nil, fmt.Errorf("unexpected: %s %v", name, args)
	}

	got := CompetingSwapsFn()
	wantContains := []string{"/swap.img", "/mnt/encrypted-swap"}
	if len(got) != len(wantContains) {
		t.Fatalf("got %d competing swaps, want %d (%v)", len(got), len(wantContains), got)
	}
	for _, want := range wantContains {
		found := false
		for _, g := range got {
			if g == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected %q in competing swaps; got %v", want, got)
		}
	}
	for _, g := range got {
		if g == swapFile {
			t.Errorf("managed swap file %q must be filtered out; got %v", swapFile, got)
		}
	}
}

func TestCompetingSwapsFnReturnsNilOnSwaponError(t *testing.T) {
	origCombinedOutput := hostreqkit.CombinedOutputFn
	defer func() { hostreqkit.CombinedOutputFn = origCombinedOutput }()
	hostreqkit.CombinedOutputFn = func(string, ...string) ([]byte, error) {
		return nil, fmt.Errorf("swapon: command not found")
	}
	if got := CompetingSwapsFn(); got != nil {
		t.Errorf("expected nil on swapon error; got %v", got)
	}
}
