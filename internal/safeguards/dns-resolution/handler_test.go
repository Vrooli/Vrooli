package dnsresolution

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/hostreqkit/hostreqkittest"
	"github.com/vrooli/vrooli/internal/hostreqspec"
)

var stubLookups = hostreqkittest.StubLookups

var newTestHandler = dnsResolutionTestHandler

func dnsResolutionTestHandler() hostreqkit.Handler {
	return NewHandler(hostreqkit.SafeguardManifest{
		Name:    "dns_resolution",
		Handler: "dns_resolution",
	})
}

func linuxReq() hostreqspec.ResolvedRequirement {
	return hostreqspec.ResolvedRequirement{
		Name:     "dns_resolution",
		Kind:     hostreqspec.KindSafeguard,
		Required: true,
	}
}

var linuxHost = dnsResolutionLinuxHost

type fakeDNSPrivilegeSession struct {
	warning string
	err     error
	calls   int
}

func (s *fakeDNSPrivilegeSession) ApplyDNSResolution(context.Context) (string, error) {
	s.calls++
	return s.warning, s.err
}

func (*fakeDNSPrivilegeSession) InstallPackage(string, string) error { return nil }
func (*fakeDNSPrivilegeSession) InstallAptRepository(string, []byte, string) error {
	return nil
}
func (*fakeDNSPrivilegeSession) InstallOnboardingApplyGrant([]string, []string) error { return nil }
func (*fakeDNSPrivilegeSession) InstallAppArmorProfile(string) error                  { return nil }

func dnsResolutionLinuxHost() hostreqkit.Host {
	return hostreqkit.Host{
		OS:              "linux",
		PackageManager:  "apt-get",
		SupportsSystemd: true,
	}
}

func TestInspectNoSystemdNotApplicable(t *testing.T) {
	h := newTestHandler()
	host := linuxHost()
	host.SupportsSystemd = false
	status := h.Inspect(host, linuxReq())
	if status.SupportClass != hostreqkit.SupportNotApplicable {
		t.Fatalf("SupportClass = %q", status.SupportClass)
	}
}

func TestInspectConfigPresent(t *testing.T) {
	restore := stubLookups(t)
	defer restore()

	hostreqkit.ReadFileFn = func(path string) ([]byte, error) {
		if path == resolvedConfigPath {
			return []byte(resolvedContent), nil
		}
		return nil, os.ErrNotExist
	}

	h := newTestHandler()
	status := h.Inspect(linuxHost(), linuxReq())
	if !status.Applied {
		t.Fatalf("expected Applied = true, notes: %v", status.Notes)
	}
	if status.ExecutionState != hostreqkit.ExecutionAlreadyPresent {
		t.Fatalf("ExecutionState = %q", status.ExecutionState)
	}
}

func TestInspectConfigMissing(t *testing.T) {
	restore := stubLookups(t)
	defer restore()
	origResolve := ResolveFn
	t.Cleanup(func() { ResolveFn = origResolve })

	hostreqkit.ReadFileFn = func(string) ([]byte, error) {
		return nil, os.ErrNotExist
	}
	ResolveFn = func(string) error { return nil }

	h := newTestHandler()
	status := h.Inspect(linuxHost(), linuxReq())
	if status.Applied {
		t.Fatal("expected Applied = false")
	}
	found := false
	for _, note := range status.Notes {
		if strings.Contains(note, "not applied") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected 'not applied' note, got: %v", status.Notes)
	}
}

func TestInspectConfigMissingDNSFailing(t *testing.T) {
	restore := stubLookups(t)
	defer restore()
	origResolve := ResolveFn
	t.Cleanup(func() { ResolveFn = origResolve })

	hostreqkit.ReadFileFn = func(string) ([]byte, error) {
		return nil, os.ErrNotExist
	}
	ResolveFn = func(string) error { return fmt.Errorf("lookup failed") }

	h := newTestHandler()
	status := h.Inspect(linuxHost(), linuxReq())
	if status.Applied {
		t.Fatal("expected Applied = false")
	}
	foundDNS := false
	for _, note := range status.Notes {
		if strings.Contains(note, "failing") {
			foundDNS = true
			break
		}
	}
	if !foundDNS {
		t.Fatalf("expected DNS failing note, got: %v", status.Notes)
	}
}

func TestApplyRunsFullFlow(t *testing.T) {
	restore := stubLookups(t)
	defer restore()

	hostreqkit.LookPathFn = func(name string) (string, error) {
		return "/usr/bin/" + name, nil
	}

	var calls []string
	hostreqkit.RunCommandFn = func(name string, args []string, opts hostreqkit.EnsureOptions) error {
		calls = append(calls, name+" "+strings.Join(args, " "))
		return nil
	}

	h := newTestHandler()
	status, err := h.Apply(linuxHost(), hostreqkit.ItemStatus{
		SupportClass: hostreqkit.SupportSupported,
	}, hostreqkit.EnsureOptions{SudoMode: "ask"})
	if err != nil {
		t.Fatal(err)
	}
	if !status.Applied {
		t.Fatalf("expected Applied = true, notes: %v", status.Notes)
	}
	if status.ExecutionState != hostreqkit.ExecutionApplied {
		t.Fatalf("ExecutionState = %q", status.ExecutionState)
	}

	foundRestart := false
	foundFlush := false
	for _, call := range calls {
		if strings.Contains(call, "systemctl") && strings.Contains(call, "restart") {
			foundRestart = true
		}
		if strings.Contains(call, "resolvectl") && strings.Contains(call, "flush") {
			foundFlush = true
		}
	}
	if !foundRestart {
		t.Fatalf("expected systemctl restart call, got: %v", calls)
	}
	if !foundFlush {
		t.Fatalf("expected resolvectl flush call, got: %v", calls)
	}
}

func TestApplyUsesClosedSetupPrivilegeOperation(t *testing.T) {
	restore := stubLookups(t)
	defer restore()
	session := &fakeDNSPrivilegeSession{warning: "config installed but systemd-resolved restart failed: restart refused"}
	commandCalls := 0
	hostreqkit.RunCommandFn = func(string, []string, hostreqkit.EnsureOptions) error {
		commandCalls++
		return nil
	}
	status, err := newTestHandler().Apply(linuxHost(), hostreqkit.ItemStatus{SupportClass: hostreqkit.SupportSupported}, hostreqkit.EnsureOptions{
		Context: context.Background(), SetupPrivilegeSession: session, SudoMode: "ask",
	})
	if err != nil {
		t.Fatal(err)
	}
	if session.calls != 1 || commandCalls != 0 {
		t.Fatalf("session calls=%d generic commands=%d; want one closed operation and no caller commands", session.calls, commandCalls)
	}
	if !status.Applied || status.ExecutionState != hostreqkit.ExecutionApplied || !containsNote(status.Notes, session.warning) {
		t.Fatalf("status did not preserve applied-with-restart-warning semantics: %+v", status)
	}
}

func TestApplySessionErrorFailsWithoutStandaloneFallback(t *testing.T) {
	restore := stubLookups(t)
	defer restore()
	session := &fakeDNSPrivilegeSession{err: fmt.Errorf("worker interrupted")}
	commandCalls := 0
	hostreqkit.RunCommandFn = func(string, []string, hostreqkit.EnsureOptions) error {
		commandCalls++
		return nil
	}
	status, err := newTestHandler().Apply(linuxHost(), hostreqkit.ItemStatus{SupportClass: hostreqkit.SupportSupported}, hostreqkit.EnsureOptions{
		SetupPrivilegeSession: session, SudoMode: "ask",
	})
	if err != nil {
		t.Fatal(err)
	}
	if session.calls != 1 || commandCalls != 0 || status.ExecutionState != hostreqkit.ExecutionFailed {
		t.Fatalf("session calls=%d generic commands=%d status=%+v; want failed session operation without fallback", session.calls, commandCalls, status)
	}
}

func TestApplyAlreadyAppliedSkipsSetupPrivilegeOperation(t *testing.T) {
	session := &fakeDNSPrivilegeSession{}
	status, err := newTestHandler().Apply(linuxHost(), hostreqkit.ItemStatus{
		Applied: true, SupportClass: hostreqkit.SupportSupported,
	}, hostreqkit.EnsureOptions{SetupPrivilegeSession: session})
	if err != nil {
		t.Fatal(err)
	}
	if session.calls != 0 || status.ExecutionState != hostreqkit.ExecutionAlreadyPresent {
		t.Fatalf("session calls=%d status=%+v; want no operation and already-present state", session.calls, status)
	}
}

func containsNote(notes []string, want string) bool {
	for _, note := range notes {
		if note == want {
			return true
		}
	}
	return false
}

func TestApplyInstallContentFailure(t *testing.T) {
	restore := stubLookups(t)
	defer restore()

	hostreqkit.LookPathFn = func(name string) (string, error) {
		return "/usr/bin/" + name, nil
	}

	callCount := 0
	hostreqkit.RunCommandFn = func(name string, args []string, opts hostreqkit.EnsureOptions) error {
		callCount++
		// First call is mkdir (succeeds), second is install (fails).
		if callCount >= 2 {
			return fmt.Errorf("permission denied")
		}
		return nil
	}

	h := newTestHandler()
	status, err := h.Apply(linuxHost(), hostreqkit.ItemStatus{
		SupportClass: hostreqkit.SupportSupported,
	}, hostreqkit.EnsureOptions{SudoMode: "ask"})
	if err != nil {
		t.Fatal(err)
	}
	if status.ExecutionState != hostreqkit.ExecutionFailed {
		t.Fatalf("ExecutionState = %q, want failed", status.ExecutionState)
	}
}
