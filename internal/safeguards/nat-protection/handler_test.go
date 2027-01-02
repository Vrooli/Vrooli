package natprotection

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

var newTestHandler = natProtectionTestHandler

func natProtectionTestHandler() hostreqkit.Handler {
	return NewHandler(hostreqkit.SafeguardManifest{
		Name:    "nat_protection",
		Handler: "nat_protection",
	})
}

var linuxReq = natProtectionLinuxReq

func natProtectionLinuxReq() hostreqspec.ResolvedRequirement {
	return hostreqspec.ResolvedRequirement{
		Name:     "nat_protection",
		Kind:     hostreqspec.KindSafeguard,
		Required: true,
	}
}

var linuxHost = natProtectionLinuxHost

func natProtectionLinuxHost() hostreqkit.Host {
	return hostreqkit.Host{
		OS:             "linux",
		PackageManager: "apt-get",
	}
}

func useCombinedOutputContextStub(t *testing.T) {
	t.Helper()
	original := hostreqkit.CombinedOutputContextFn
	t.Cleanup(func() { hostreqkit.CombinedOutputContextFn = original })
	hostreqkit.CombinedOutputContextFn = func(_ context.Context, name string, args ...string) ([]byte, error) {
		return hostreqkit.CombinedOutputFn(name, args...)
	}
}

// iptables output with two REDIRECT rules.
const iptablesWithRedirects = `-P OUTPUT ACCEPT
-A OUTPUT -p tcp -m tcp --dport 443 -j REDIRECT --to-ports 8085
-A OUTPUT -p tcp -m tcp --dport 80 -j REDIRECT --to-ports 8080
`

// ss output showing port 8080 listening but NOT 8085.
const ssPortListening = `State    Recv-Q   Send-Q     Local Address:Port     Peer Address:Port
LISTEN   0        128              0.0.0.0:8080          0.0.0.0:*
LISTEN   0        128              0.0.0.0:22            0.0.0.0:*
`

// ss output showing both ports listening (no dead redirects).
const ssBothListening = `State    Recv-Q   Send-Q     Local Address:Port     Peer Address:Port
LISTEN   0        128              0.0.0.0:8080          0.0.0.0:*
LISTEN   0        128              0.0.0.0:8085          0.0.0.0:*
`

// ss output showing nothing listening (both redirects dead).
const ssNoneListening = `State    Recv-Q   Send-Q     Local Address:Port     Peer Address:Port
LISTEN   0        128              0.0.0.0:22            0.0.0.0:*
`

func TestInspectNoIptablesNotApplicable(t *testing.T) {
	restore := stubLookups(t)
	defer restore()

	hostreqkit.LookPathFn = func(name string) (string, error) {
		return "", os.ErrNotExist
	}

	h := newTestHandler()
	status := h.Inspect(linuxHost(), linuxReq())
	if status.SupportClass != hostreqkit.SupportNotApplicable {
		t.Fatalf("SupportClass = %q", status.SupportClass)
	}
}

func TestInspectProbeErrorsRemainPending(t *testing.T) {
	for _, tc := range []struct {
		name string
		stub func()
	}{
		{
			name: "iptables",
			stub: func() {
				hostreqkit.CombinedOutputFn = func(string, ...string) ([]byte, error) {
					return nil, fmt.Errorf("permission denied")
				}
			},
		},
		{
			name: "ss",
			stub: func() {
				hostreqkit.CombinedOutputFn = func(name string, _ ...string) ([]byte, error) {
					if name == "iptables" {
						return []byte(iptablesWithRedirects), nil
					}
					return nil, fmt.Errorf("ss unavailable")
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			restore := stubLookups(t)
			defer restore()
			originalContextOutput := hostreqkit.CombinedOutputContextFn
			t.Cleanup(func() { hostreqkit.CombinedOutputContextFn = originalContextOutput })
			hostreqkit.LookPathFn = func(name string) (string, error) { return "/usr/sbin/" + name, nil }
			tc.stub()

			status := newTestHandler().Inspect(linuxHost(), linuxReq())
			if status.Applied || status.ExecutionState != hostreqkit.ExecutionPending {
				t.Fatalf("probe error reported as satisfied: %+v", status)
			}
			if !strings.Contains(strings.Join(status.Notes, " "), "could not inspect NAT redirect rules") {
				t.Fatalf("probe error not reported in notes: %v", status.Notes)
			}
		})
	}
}

func TestInspectUnsupportedTCPRedirectRemainsPending(t *testing.T) {
	restore := stubLookups(t)
	defer restore()
	hostreqkit.LookPathFn = func(name string) (string, error) { return "/usr/sbin/" + name, nil }
	hostreqkit.CombinedOutputFn = func(name string, _ ...string) ([]byte, error) {
		if name == "iptables" {
			return []byte("-A OUTPUT -p tcp -m tcp -s 192.0.2.0/24 --dport 443 -j REDIRECT --to-ports 8085\n"), nil
		}
		return []byte(ssNoneListening), nil
	}

	status := newTestHandler().Inspect(linuxHost(), linuxReq())
	if status.Applied || status.ExecutionState != hostreqkit.ExecutionPending {
		t.Fatalf("unsupported TCP rule reported as satisfied: %+v", status)
	}
	if !strings.Contains(strings.Join(status.Notes, " "), "unsupported TCP NAT REDIRECT rule") {
		t.Fatalf("unsupported TCP rule not reported: %v", status.Notes)
	}
}

func TestInspectNoDeadRedirects(t *testing.T) {
	restore := stubLookups(t)
	defer restore()

	hostreqkit.LookPathFn = func(name string) (string, error) {
		return "/usr/sbin/" + name, nil
	}
	hostreqkit.CombinedOutputFn = func(name string, args ...string) ([]byte, error) {
		if name == "iptables" { //nolint:goconst // command fixture
			return []byte(iptablesWithRedirects), nil
		}
		if name == "ss" {
			return []byte(ssBothListening), nil
		}
		return nil, fmt.Errorf("unexpected command: %s", name)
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

func TestInspectNoRedirectRules(t *testing.T) {
	restore := stubLookups(t)
	defer restore()

	hostreqkit.LookPathFn = func(name string) (string, error) {
		return "/usr/sbin/" + name, nil
	}
	hostreqkit.CombinedOutputFn = func(name string, args ...string) ([]byte, error) {
		if name == "iptables" {
			return []byte("-P OUTPUT ACCEPT\n"), nil
		}
		if name == "ss" {
			return []byte(""), nil
		}
		return nil, fmt.Errorf("unexpected command: %s", name)
	}

	h := newTestHandler()
	status := h.Inspect(linuxHost(), linuxReq())
	if !status.Applied {
		t.Fatalf("expected Applied = true, notes: %v", status.Notes)
	}
}

func TestInspectDeadRedirectsFound(t *testing.T) {
	restore := stubLookups(t)
	defer restore()

	hostreqkit.LookPathFn = func(name string) (string, error) {
		return "/usr/sbin/" + name, nil
	}
	hostreqkit.CombinedOutputFn = func(name string, args ...string) ([]byte, error) {
		if name == "iptables" {
			return []byte(iptablesWithRedirects), nil
		}
		if name == "ss" {
			return []byte(ssPortListening), nil // 8080 listening, 8085 not
		}
		return nil, fmt.Errorf("unexpected command: %s", name)
	}

	h := newTestHandler()
	status := h.Inspect(linuxHost(), linuxReq())
	if status.Applied {
		t.Fatal("expected Applied = false")
	}
	found := false
	for _, note := range status.Notes {
		if strings.Contains(note, "8085") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected note about port 8085, got: %v", status.Notes)
	}
}

func TestInspectAllRedirectsDead(t *testing.T) {
	restore := stubLookups(t)
	defer restore()

	hostreqkit.LookPathFn = func(name string) (string, error) {
		return "/usr/sbin/" + name, nil
	}
	hostreqkit.CombinedOutputFn = func(name string, args ...string) ([]byte, error) {
		if name == "iptables" {
			return []byte(iptablesWithRedirects), nil
		}
		if name == "ss" {
			return []byte(ssNoneListening), nil
		}
		return nil, fmt.Errorf("unexpected command: %s", name)
	}

	h := newTestHandler()
	status := h.Inspect(linuxHost(), linuxReq())
	if status.Applied {
		t.Fatal("expected Applied = false")
	}
	count := 0
	for _, note := range status.Notes {
		if strings.Contains(note, "dead redirect") {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("expected 2 dead redirect notes, got %d: %v", count, status.Notes)
	}
}

func TestApplyRemovesDeadRedirects(t *testing.T) {
	restore := stubLookups(t)
	defer restore()

	hostreqkit.LookPathFn = func(name string) (string, error) {
		return "/usr/sbin/" + name, nil
	}

	// Track iptables -D calls.
	var removals []string
	iptablesCallNum := 0
	hostreqkit.CombinedOutputFn = func(name string, args ...string) ([]byte, error) {
		if name == "iptables" {
			iptablesCallNum++
			// First call is from findDeadRedirects before removal.
			// Second call is from the verification findDeadRedirects.
			if iptablesCallNum <= 1 {
				return []byte(iptablesWithRedirects), nil
			}
			// After removal, return clean output.
			return []byte("-P OUTPUT ACCEPT\n"), nil
		}
		if name == "ss" {
			return []byte(ssNoneListening), nil // both dead
		}
		return nil, fmt.Errorf("unexpected: %s", name)
	}
	useCombinedOutputContextStub(t)

	hostreqkit.RunCommandFn = func(name string, args []string, opts hostreqkit.EnsureOptions) error {
		removals = append(removals, strings.Join(args, " "))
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
	if len(removals) != 2 {
		t.Fatalf("expected 2 removal calls, got %d: %v", len(removals), removals)
	}
}

func TestApplyUsesSetupPrivilegeSession(t *testing.T) {
	restore := stubLookups(t)
	defer restore()
	session := &natSetupPrivilegeSessionStub{}
	runCommands := 0
	hostreqkit.RunCommandFn = func(string, []string, hostreqkit.EnsureOptions) error {
		runCommands++
		return nil
	}

	status, err := newTestHandler().Apply(linuxHost(), hostreqkit.ItemStatus{
		SupportClass: hostreqkit.SupportSupported,
	}, hostreqkit.EnsureOptions{SudoMode: "ask", SetupPrivilegeSession: session})
	if err != nil {
		t.Fatal(err)
	}
	if !status.Applied || status.ExecutionState != hostreqkit.ExecutionApplied {
		t.Fatalf("setup-session status = %+v", status)
	}
	if session.calls != 1 || runCommands != 0 {
		t.Fatalf("setup session calls = %d, direct privileged commands = %d", session.calls, runCommands)
	}
}

func TestApplyForSetupPrivilegeWorkerUsesSafeguardOwner(t *testing.T) {
	restore := stubLookups(t)
	defer restore()
	originalContextOutput := hostreqkit.CombinedOutputContextFn
	t.Cleanup(func() { hostreqkit.CombinedOutputContextFn = originalContextOutput })
	originalElevationFacts := hostreqkit.ElevationFactsFn
	t.Cleanup(func() { hostreqkit.ElevationFactsFn = originalElevationFacts })
	hostreqkit.ElevationFactsFn = func() hostreqkit.ElevationFacts {
		return hostreqkit.ElevationFacts{Platform: "linux", Elevated: true}
	}
	hostreqkit.LookPathFn = func(name string) (string, error) { return "/usr/sbin/" + name, nil }
	ipTablesCalls, removals := 0, 0
	hostreqkit.CombinedOutputContextFn = func(_ context.Context, name string, _ ...string) ([]byte, error) {
		if name == "iptables" {
			ipTablesCalls++
			if ipTablesCalls == 1 {
				return []byte(iptablesWithRedirects), nil
			}
			return []byte("-P OUTPUT ACCEPT\n"), nil
		}
		return []byte(ssNoneListening), nil
	}
	hostreqkit.RunCommandFn = func(name string, args []string, _ hostreqkit.EnsureOptions) error {
		if name != "iptables" || len(args) == 0 || args[len(args)-1] == "-D" {
			return fmt.Errorf("unexpected privileged operation: %s %v", name, args)
		}
		removals++
		return nil
	}

	if err := ApplyForSetupPrivilegeWorker(context.Background(), linuxHost()); err != nil {
		t.Fatal(err)
	}
	if removals != 2 || ipTablesCalls != 2 {
		t.Fatalf("worker applied removals=%d, iptables probes=%d; want 2 and 2", removals, ipTablesCalls)
	}
}

func TestApplyProbeErrorsDoNotReportApplied(t *testing.T) {
	for _, tc := range []struct {
		name string
		stub func()
	}{
		{
			name: "iptables",
			stub: func() {
				hostreqkit.CombinedOutputContextFn = func(context.Context, string, ...string) ([]byte, error) {
					return nil, fmt.Errorf("iptables unavailable")
				}
			},
		},
		{
			name: "ss",
			stub: func() {
				hostreqkit.CombinedOutputContextFn = func(_ context.Context, name string, _ ...string) ([]byte, error) {
					if name == "iptables" {
						return []byte(iptablesWithRedirects), nil
					}
					return nil, fmt.Errorf("ss unavailable")
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			restore := stubLookups(t)
			defer restore()
			originalContextOutput := hostreqkit.CombinedOutputContextFn
			t.Cleanup(func() { hostreqkit.CombinedOutputContextFn = originalContextOutput })
			hostreqkit.LookPathFn = func(name string) (string, error) { return "/usr/sbin/" + name, nil }
			tc.stub()

			status, err := newTestHandler().Apply(linuxHost(), hostreqkit.ItemStatus{
				SupportClass: hostreqkit.SupportSupported,
			}, hostreqkit.EnsureOptions{Context: context.Background(), SudoMode: "ask"})
			if err != nil {
				t.Fatal(err)
			}
			if status.Applied || status.ExecutionState != hostreqkit.ExecutionFailed {
				t.Fatalf("probe error reported as applied: %+v", status)
			}
		})
	}
}

func TestApplyVerificationProbeErrorDoesNotReportApplied(t *testing.T) {
	restore := stubLookups(t)
	defer restore()
	originalContextOutput := hostreqkit.CombinedOutputContextFn
	t.Cleanup(func() { hostreqkit.CombinedOutputContextFn = originalContextOutput })
	hostreqkit.LookPathFn = func(name string) (string, error) { return "/usr/sbin/" + name, nil }
	ipTablesCalls := 0
	hostreqkit.CombinedOutputContextFn = func(_ context.Context, name string, _ ...string) ([]byte, error) {
		if name == "iptables" {
			ipTablesCalls++
			if ipTablesCalls > 1 {
				return nil, fmt.Errorf("verification unavailable")
			}
			return []byte(iptablesWithRedirects), nil
		}
		return []byte(ssNoneListening), nil
	}
	hostreqkit.RunCommandFn = func(string, []string, hostreqkit.EnsureOptions) error { return nil }

	status, err := newTestHandler().Apply(linuxHost(), hostreqkit.ItemStatus{
		SupportClass: hostreqkit.SupportSupported,
	}, hostreqkit.EnsureOptions{Context: context.Background(), SudoMode: "ask"})
	if err != nil {
		t.Fatal(err)
	}
	if status.Applied || status.ExecutionState != hostreqkit.ExecutionFailed {
		t.Fatalf("verification error reported as applied: %+v", status)
	}
}

func TestApplyDoesNotDeletePartialTCPRuleMatch(t *testing.T) {
	restore := stubLookups(t)
	defer restore()
	originalContextOutput := hostreqkit.CombinedOutputContextFn
	t.Cleanup(func() { hostreqkit.CombinedOutputContextFn = originalContextOutput })
	hostreqkit.LookPathFn = func(name string) (string, error) { return "/usr/sbin/" + name, nil }
	hostreqkit.CombinedOutputContextFn = func(_ context.Context, name string, _ ...string) ([]byte, error) {
		if name == "iptables" {
			return []byte("-A OUTPUT -p tcp -m tcp -s 192.0.2.0/24 --dport 443 -j REDIRECT --to-ports 8085\n"), nil
		}
		return []byte(ssNoneListening), nil
	}
	commands := 0
	hostreqkit.RunCommandFn = func(string, []string, hostreqkit.EnsureOptions) error {
		commands++
		return nil
	}

	status, err := newTestHandler().Apply(linuxHost(), hostreqkit.ItemStatus{
		SupportClass: hostreqkit.SupportSupported,
	}, hostreqkit.EnsureOptions{Context: context.Background(), SudoMode: "ask"})
	if err != nil {
		t.Fatal(err)
	}
	if status.Applied || status.ExecutionState != hostreqkit.ExecutionFailed || commands != 0 {
		t.Fatalf("partial TCP rule match was not refused: status=%+v commands=%d", status, commands)
	}
}

type natSetupPrivilegeSessionStub struct{ calls int }

func (*natSetupPrivilegeSessionStub) InstallPackage(string, string) error { return nil }
func (*natSetupPrivilegeSessionStub) InstallAptRepository(string, []byte, string) error {
	return nil
}
func (*natSetupPrivilegeSessionStub) InstallOnboardingApplyGrant([]string, []string) error {
	return nil
}
func (*natSetupPrivilegeSessionStub) InstallAppArmorProfile(string) error { return nil }

func (s *natSetupPrivilegeSessionStub) ApplyNATProtection(context.Context) error {
	s.calls++
	return nil
}

func TestApplyPartialRemovalFailure(t *testing.T) {
	restore := stubLookups(t)
	defer restore()

	hostreqkit.LookPathFn = func(name string) (string, error) {
		return "/usr/sbin/" + name, nil
	}

	hostreqkit.CombinedOutputFn = func(name string, args ...string) ([]byte, error) {
		if name == "iptables" {
			// Both calls return rules (removal didn't stick).
			return []byte(iptablesWithRedirects), nil
		}
		if name == "ss" {
			return []byte(ssNoneListening), nil
		}
		return nil, fmt.Errorf("unexpected: %s", name)
	}
	useCombinedOutputContextStub(t)

	hostreqkit.RunCommandFn = func(name string, args []string, opts hostreqkit.EnsureOptions) error {
		return fmt.Errorf("permission denied")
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

func TestApplyNoDeadRedirectsAtApplyTime(t *testing.T) {
	restore := stubLookups(t)
	defer restore()

	hostreqkit.LookPathFn = func(name string) (string, error) {
		return "/usr/sbin/" + name, nil
	}
	hostreqkit.CombinedOutputFn = func(name string, args ...string) ([]byte, error) {
		if name == "iptables" {
			return []byte("-P OUTPUT ACCEPT\n"), nil
		}
		if name == "ss" {
			return []byte(""), nil
		}
		return nil, fmt.Errorf("unexpected: %s", name)
	}
	useCombinedOutputContextStub(t)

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
	if status.ExecutionState != hostreqkit.ExecutionAlreadyPresent {
		t.Fatalf("ExecutionState = %q", status.ExecutionState)
	}
}

func TestPortListeningAvoidsFalsePositive(t *testing.T) {
	// Port 80 should not match :8080
	ssOutput := "LISTEN   0   128   0.0.0.0:8080   0.0.0.0:*\n"
	if portListening(ssOutput, "80") {
		t.Fatal("port 80 should not match :8080")
	}
	if !portListening(ssOutput, "8080") {
		t.Fatal("port 8080 should match :8080")
	}
}

func TestPortListeningEndOfLine(t *testing.T) {
	ssOutput := "LISTEN   0   128   0.0.0.0:443"
	if !portListening(ssOutput, "443") {
		t.Fatal("port 443 should match at end of line")
	}
}
