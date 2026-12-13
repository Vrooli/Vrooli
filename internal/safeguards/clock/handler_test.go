package clock

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/hostreqspec"
)

var stubAll = clockStubAll

func clockStubAll(t *testing.T) func() {
	t.Helper()
	origLookPath := hostreqkit.LookPathFn
	origReadFile := hostreqkit.ReadFileFn
	origCombinedOutput := hostreqkit.CombinedOutputFn
	origRunCommand := hostreqkit.RunCommandFn
	origHTTPHead := HTTPHeadFn
	origNow := NowFn
	return func() {
		hostreqkit.LookPathFn = origLookPath
		hostreqkit.ReadFileFn = origReadFile
		hostreqkit.CombinedOutputFn = origCombinedOutput
		hostreqkit.RunCommandFn = origRunCommand
		HTTPHeadFn = origHTTPHead
		NowFn = origNow
	}
}

func newTestHandler() hostreqkit.Handler {
	return NewHandler(hostreqkit.SafeguardManifest{
		Name:    "clock",
		Handler: "clock",
	})
}

type fakeClockPrivilegeSession struct {
	methods    []hostreqkit.ClockSyncMethod
	errors     map[hostreqkit.ClockSyncMethod]error
	accurate   *bool
	accurateOn hostreqkit.ClockSyncMethod
}

func (s *fakeClockPrivilegeSession) InstallPackage(string, string) error { return nil }
func (s *fakeClockPrivilegeSession) InstallAptRepository(string, []byte, string) error {
	return nil
}
func (s *fakeClockPrivilegeSession) InstallOnboardingApplyGrant([]string, []string) error {
	return nil
}
func (s *fakeClockPrivilegeSession) InstallAppArmorProfile(string) error { return nil }
func (s *fakeClockPrivilegeSession) SyncClock(ctx context.Context, method hostreqkit.ClockSyncMethod) error {
	if ctx == nil {
		return fmt.Errorf("setup context was not forwarded")
	}
	s.methods = append(s.methods, method)
	if s.errors[method] != nil {
		return s.errors[method]
	}
	if method == s.accurateOn && s.accurate != nil {
		*s.accurate = true
	}
	return nil
}

func mockAccurateClock() {
	now := time.Date(2026, 4, 16, 12, 0, 0, 0, time.UTC)
	NowFn = func() time.Time { return now }
	HTTPHeadFn = func(url string) (*http.Response, error) {
		return &http.Response{
			StatusCode: 200,
			Header:     http.Header{"Date": []string{now.Format(http.TimeFormat)}},
			Body:       io.NopCloser(strings.NewReader("")),
		}, nil
	}
}

func mockInaccurateClock() {
	now := time.Date(2026, 4, 16, 12, 0, 0, 0, time.UTC)
	remote := now.Add(-10 * time.Minute) // 10 min drift exceeds 5 min tolerance
	NowFn = func() time.Time { return now }
	HTTPHeadFn = func(url string) (*http.Response, error) {
		return &http.Response{
			StatusCode: 200,
			Header:     http.Header{"Date": []string{remote.Format(http.TimeFormat)}},
			Body:       io.NopCloser(strings.NewReader("")),
		}, nil
	}
}

func TestInspectClockAccurate(t *testing.T) {
	restore := stubAll(t)
	defer restore()
	mockAccurateClock()

	h := newTestHandler()
	status := h.Inspect(hostreqkit.Host{OS: "linux"}, hostreqspec.ResolvedRequirement{
		Name: "clock",
		Kind: hostreqspec.KindSafeguard,
	})
	if !status.Applied {
		t.Fatalf("expected Applied = true, notes: %v", status.Notes)
	}
	if status.ExecutionState != hostreqkit.ExecutionAlreadyPresent {
		t.Fatalf("ExecutionState = %q", status.ExecutionState)
	}
}

func TestInspectClockInaccurate(t *testing.T) {
	restore := stubAll(t)
	defer restore()
	mockInaccurateClock()

	h := newTestHandler()
	status := h.Inspect(hostreqkit.Host{OS: "linux"}, hostreqspec.ResolvedRequirement{
		Name: "clock",
		Kind: hostreqspec.KindSafeguard,
	})
	if status.Applied {
		t.Fatal("expected Applied = false")
	}
	if status.SupportClass != hostreqkit.SupportSupported {
		t.Fatalf("SupportClass = %q (Linux should be supported)", status.SupportClass)
	}
}

func TestInspectNoSourcesReachable(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	HTTPHeadFn = func(url string) (*http.Response, error) {
		return nil, os.ErrDeadlineExceeded
	}

	h := newTestHandler()
	status := h.Inspect(hostreqkit.Host{OS: "linux"}, hostreqspec.ResolvedRequirement{
		Name: "clock",
		Kind: hostreqspec.KindSafeguard,
	})
	if !status.Applied {
		t.Fatalf("expected Applied = true when no sources reachable, notes: %v", status.Notes)
	}
	found := false
	for _, note := range status.Notes {
		if strings.Contains(note, "could not verify") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected 'could not verify' note, got: %v", status.Notes)
	}
}

func TestInspectNonLinuxInaccurateUnsupported(t *testing.T) {
	restore := stubAll(t)
	defer restore()
	mockInaccurateClock()

	h := newTestHandler()
	status := h.Inspect(hostreqkit.Host{OS: "darwin"}, hostreqspec.ResolvedRequirement{
		Name: "clock",
		Kind: hostreqspec.KindSafeguard,
	})
	if status.SupportClass != hostreqkit.SupportUnsupported {
		t.Fatalf("SupportClass = %q", status.SupportClass)
	}
}

func TestApplyHwclockSuccess(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	hostreqkit.LookPathFn = func(name string) (string, error) {
		if name == "hwclock" || name == "sudo" {
			return "/usr/sbin/" + name, nil
		}
		return "", os.ErrNotExist
	}

	hostreqkit.RunCommandFn = func(name string, args []string, opts hostreqkit.EnsureOptions) error {
		return nil
	}

	now := time.Date(2026, 4, 16, 12, 0, 0, 0, time.UTC)
	NowFn = func() time.Time { return now }
	HTTPHeadFn = func(url string) (*http.Response, error) {
		return &http.Response{
			StatusCode: 200,
			Header:     http.Header{"Date": []string{now.Format(http.TimeFormat)}},
			Body:       io.NopCloser(strings.NewReader("")),
		}, nil
	}

	h := newTestHandler()
	status, err := h.Apply(hostreqkit.Host{OS: "linux"}, hostreqkit.ItemStatus{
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
	found := false
	for _, note := range status.Notes {
		if strings.Contains(note, "hwclock") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected hwclock in notes, got: %v", status.Notes)
	}
}

func TestApplyFallbackToNtpdate(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	// hwclock not available, ntpdate is
	hostreqkit.LookPathFn = func(name string) (string, error) {
		if name == "ntpdate" || name == "sudo" {
			return "/usr/sbin/" + name, nil
		}
		return "", os.ErrNotExist
	}

	hostreqkit.RunCommandFn = func(name string, args []string, opts hostreqkit.EnsureOptions) error {
		return nil
	}

	now := time.Date(2026, 4, 16, 12, 0, 0, 0, time.UTC)
	NowFn = func() time.Time { return now }
	HTTPHeadFn = func(url string) (*http.Response, error) {
		return &http.Response{
			StatusCode: 200,
			Header:     http.Header{"Date": []string{now.Format(http.TimeFormat)}},
			Body:       io.NopCloser(strings.NewReader("")),
		}, nil
	}

	h := newTestHandler()
	status, err := h.Apply(hostreqkit.Host{OS: "linux"}, hostreqkit.ItemStatus{
		SupportClass: hostreqkit.SupportSupported,
	}, hostreqkit.EnsureOptions{SudoMode: "ask"})
	if err != nil {
		t.Fatal(err)
	}
	if !status.Applied {
		t.Fatalf("expected Applied = true, notes: %v", status.Notes)
	}
	found := false
	for _, note := range status.Notes {
		if strings.Contains(note, "ntpdate") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected ntpdate in notes, got: %v", status.Notes)
	}
}

func TestApplyAllMethodsFail(t *testing.T) {
	restore := stubAll(t)
	defer restore()

	hostreqkit.LookPathFn = func(name string) (string, error) {
		return "/usr/bin/" + name, nil
	}

	hostreqkit.RunCommandFn = func(name string, args []string, opts hostreqkit.EnsureOptions) error {
		return fmt.Errorf("command failed")
	}

	// Clock stays inaccurate after all sync attempts
	now := time.Date(2026, 4, 16, 12, 0, 0, 0, time.UTC)
	remote := now.Add(-10 * time.Minute)
	NowFn = func() time.Time { return now }
	HTTPHeadFn = func(url string) (*http.Response, error) {
		return &http.Response{
			StatusCode: 200,
			Header:     http.Header{"Date": []string{remote.Format(http.TimeFormat)}},
			Body:       io.NopCloser(strings.NewReader("")),
		}, nil
	}

	h := newTestHandler()
	status, err := h.Apply(hostreqkit.Host{OS: "linux"}, hostreqkit.ItemStatus{
		SupportClass: hostreqkit.SupportSupported,
	}, hostreqkit.EnsureOptions{SudoMode: "ask"})
	if err != nil {
		t.Fatal(err)
	}
	if status.ExecutionState != hostreqkit.ExecutionFailed {
		t.Fatalf("ExecutionState = %q, want failed", status.ExecutionState)
	}
}

func TestApplyUsesSetupSessionAndPreservesMethodFallback(t *testing.T) {
	restore := stubAll(t)
	defer restore()
	accurate := false
	session := &fakeClockPrivilegeSession{
		errors:     map[hostreqkit.ClockSyncMethod]error{hostreqkit.ClockSyncHwclock: fmt.Errorf("device unavailable")},
		accurate:   &accurate,
		accurateOn: hostreqkit.ClockSyncTimedatectl,
	}
	hostreqkit.LookPathFn = func(name string) (string, error) {
		return "/usr/bin/" + name, nil
	}
	commandCalls := 0
	hostreqkit.RunCommandFn = func(string, []string, hostreqkit.EnsureOptions) error {
		commandCalls++
		return nil
	}
	now := time.Date(2026, 4, 16, 12, 0, 0, 0, time.UTC)
	remote := now.Add(-10 * time.Minute)
	NowFn = func() time.Time { return now }
	HTTPHeadFn = func(url string) (*http.Response, error) {
		date := remote
		if accurate {
			date = now
		}
		return &http.Response{
			StatusCode: 200,
			Header:     http.Header{"Date": []string{date.Format(http.TimeFormat)}},
			Body:       io.NopCloser(strings.NewReader("")),
		}, nil
	}
	ctx := context.WithValue(context.Background(), struct{}{}, "setup")
	status, err := newTestHandler().Apply(hostreqkit.Host{OS: "linux"}, hostreqkit.ItemStatus{
		SupportClass: hostreqkit.SupportSupported,
	}, hostreqkit.EnsureOptions{Context: ctx, SudoMode: "ask", SetupPrivilegeSession: session})
	if err != nil {
		t.Fatal(err)
	}
	wantMethods := []hostreqkit.ClockSyncMethod{hostreqkit.ClockSyncHwclock, hostreqkit.ClockSyncNtpdate, hostreqkit.ClockSyncTimedatectl}
	if !reflect.DeepEqual(session.methods, wantMethods) || commandCalls != 0 {
		t.Fatalf("session methods=%v generic command calls=%d, want %v and no caller-side commands", session.methods, commandCalls, wantMethods)
	}
	if !status.Applied || status.ExecutionState != hostreqkit.ExecutionApplied || !containsClockNote(status.Notes, "hwclock failed: device unavailable") || !containsClockNote(status.Notes, "ntpdate ran but clock is still inaccurate") || !containsClockNote(status.Notes, "clock synchronized via timedatectl") {
		t.Fatalf("status did not preserve fallback and accuracy semantics: %+v", status)
	}
}

func containsClockNote(notes []string, want string) bool {
	for _, note := range notes {
		if note == want {
			return true
		}
	}
	return false
}
