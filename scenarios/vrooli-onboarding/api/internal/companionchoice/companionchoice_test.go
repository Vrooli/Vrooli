package companionchoice

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeRuntime struct {
	obs       RuntimeObservation
	err       error
	calls     int
	inspectFn func(call int) (RuntimeObservation, error)
}

func (f *fakeRuntime) Inspect(context.Context, string) (RuntimeObservation, error) {
	f.calls++
	if f.inspectFn != nil {
		return f.inspectFn(f.calls)
	}
	return f.obs, f.err
}

type fakeAgent struct {
	state          AgentService
	inspectErr     error
	reconcileErr   error
	inspectCalls   int
	reconcileCalls []bool
}

func (f *fakeAgent) Inspect(context.Context, string, string) (AgentService, error) {
	f.inspectCalls++
	return f.state, f.inspectErr
}

func (f *fakeAgent) Reconcile(_ context.Context, _, _ string, enabled bool) (AgentService, error) {
	f.reconcileCalls = append(f.reconcileCalls, enabled)
	if f.reconcileErr != nil {
		return f.state, f.reconcileErr
	}
	f.state.OptedIn = enabled
	f.state.Running = true
	f.state.Configured = true
	return f.state, nil
}

func verifiedCompanion() RuntimeObservation {
	return RuntimeObservation{
		ReleaseVersion: "v1.2.3",
		Companion:      Companion{Verified: true, Version: "0.1.0", SHA256: strings.Repeat("a", 64), ReleaseVersion: "v1.2.3"},
	}
}

func readyAgent() AgentService {
	return AgentService{Name: "vrooli-bridge-agent", Installed: true, Configured: true, Running: true, UserScoped: true}
}

func fixture(t *testing.T) (*Service, *fakeRuntime, *fakeAgent, string, *bool) {
	t.Helper()
	home := t.TempDir()
	stateDir := filepath.Join(home, "AppData", "Local", "Vrooli", "Bridge", "agent")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	rt := &fakeRuntime{obs: verifiedCompanion()}
	agent := &fakeAgent{state: readyAgent()}
	authorized := new(bool)
	*authorized = true
	svc := New(Config{
		Platform: Platform{OS: "windows", Arch: "amd64"},
		Home:     func() (string, error) { return home, nil },
		StateDir: func() (string, error) { return stateDir, nil },
		Runtime:  rt,
		Agent:    agent,
		Authorize: func(context.Context) error {
			if !*authorized {
				return &RefusedError{Message: "the person at this computer has to confirm this choice"}
			}
			return nil
		},
		Now: func() time.Time { return time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC) },
	})
	return svc, rt, agent, home, authorized
}

func TestCompanionChoiceIsOffByDefaultAndStatusChangesNothing(t *testing.T) {
	svc, rt, agent, home, _ := fixture(t)
	status, err := svc.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if status.State != StateOff || status.Selected || !status.CanEnable || status.CanDisable ||
		!status.CompanionVerified || status.GrantsAccess || !status.RequiresLocalOwnerPrompt ||
		status.ManagedConnection || len(status.Blockers) != 0 {
		t.Fatalf("status = %+v", status)
	}
	if rt.calls != 1 || agent.inspectCalls != 1 || len(agent.reconcileCalls) != 0 {
		t.Fatalf("status effects rt=%d inspect=%d reconcile=%v", rt.calls, agent.inspectCalls, agent.reconcileCalls)
	}
	if _, err := os.Lstat(PolicyPath(home)); !os.IsNotExist(err) {
		t.Fatalf("status wrote policy: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(home, ".vrooli")); !os.IsNotExist(err) {
		t.Fatalf("status created state: %v", err)
	}
}

func TestCompanionChoiceReviewDoesNotWriteAndConfirmRequiresPerson(t *testing.T) {
	svc, _, agent, home, authorized := fixture(t)
	plan, err := svc.Review(t.Context(), true)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Action != ActionEnable || plan.ReviewSHA256 == "" || plan.GrantsAccess || !plan.RequiresLocalOwnerPrompt ||
		!plan.RestartsAgentService || plan.PolicyRevision != "" {
		t.Fatalf("plan = %+v", plan)
	}
	if _, err := os.Lstat(PolicyPath(home)); !os.IsNotExist(err) || len(agent.reconcileCalls) != 0 {
		t.Fatal("review changed state")
	}
	*authorized = false
	if _, _, _, err := svc.Confirm(t.Context(), true, plan.ReviewSHA256); err == nil {
		t.Fatal("unauthorized confirm succeeded")
	}
	if _, err := os.Lstat(PolicyPath(home)); !os.IsNotExist(err) || len(agent.reconcileCalls) != 0 {
		t.Fatal("unauthorized confirm changed state")
	}
}

func TestCompanionChoiceConfirmEnableAndRevokeUseExistingService(t *testing.T) {
	svc, _, agent, home, _ := fixture(t)
	plan, err := svc.Review(t.Context(), true)
	if err != nil || plan.Action != ActionEnable {
		t.Fatalf("review = %+v, %v", plan, err)
	}
	confirmed, status, changed, err := svc.Confirm(t.Context(), true, plan.ReviewSHA256)
	if err != nil || !changed || status.State != StateAvailable || !status.Selected || !status.AgentServiceOptedIn ||
		confirmed.Action != ActionEnable || status.GrantsAccess || !status.RequiresLocalOwnerPrompt {
		t.Fatalf("confirm = %+v status=%+v changed=%v err=%v", confirmed, status, changed, err)
	}
	if len(agent.reconcileCalls) != 1 || !agent.reconcileCalls[0] {
		t.Fatalf("reconcile = %v", agent.reconcileCalls)
	}
	raw, err := os.ReadFile(PolicyPath(home))
	if err != nil || !strings.Contains(string(raw), `"available": true`) || !strings.Contains(string(raw), strings.Repeat("a", 64)) {
		t.Fatalf("policy = %s, %v", raw, err)
	}
	// A changed companion blocks automatic use without another confirmation.
	svc.cfg.Runtime.(*fakeRuntime).obs.Companion.SHA256 = strings.Repeat("b", 64)
	changedStatus, err := svc.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if changedStatus.State != StateBlocked || !hasBlocker(changedStatus.Blockers, BlockerCompanionChanged) || !changedStatus.CanDisable {
		t.Fatalf("changed status = %+v", changedStatus)
	}
	// Disable works even while the companion changed, through the existing
	// user-scoped service only.
	revoke, err := svc.Review(t.Context(), false)
	if err != nil || revoke.Action != ActionDisable {
		t.Fatalf("revoke plan = %+v, %v", revoke, err)
	}
	_, off, changed, err := svc.Confirm(t.Context(), false, revoke.ReviewSHA256)
	if err != nil || !changed || off.State != StateOff || off.Selected || off.AgentServiceOptedIn {
		t.Fatalf("revoke = %+v changed=%v err=%v", off, changed, err)
	}
	if len(agent.reconcileCalls) != 2 || agent.reconcileCalls[1] {
		t.Fatalf("reconcile calls = %v", agent.reconcileCalls)
	}
}

func TestCompanionChoiceManagedLookOnlyIsBlockedWithSupportedSetupPath(t *testing.T) {
	svc, rt, agent, home, _ := fixture(t)
	rt.obs.Managed = true
	status, err := svc.Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if status.State != StateOff || status.Selected || status.CanEnable || status.GrantsAccess ||
		!status.ManagedConnection || !hasBlocker(status.Blockers, BlockerManagedLookOnly) {
		t.Fatalf("managed status = %+v", status)
	}
	for _, blocker := range status.Blockers {
		if blocker.Code == BlockerManagedLookOnly && !strings.Contains(blocker.SetupPath, "full local Windows") {
			t.Fatalf("managed setup path = %q", blocker.SetupPath)
		}
	}
	if agent.inspectCalls != 0 || len(agent.reconcileCalls) != 0 {
		t.Fatalf("managed path touched the service: inspect=%d reconcile=%v", agent.inspectCalls, agent.reconcileCalls)
	}
	plan, err := svc.Review(t.Context(), true)
	if err != nil || plan.Action != ActionBlocked || plan.State != StateBlocked {
		t.Fatalf("managed review = %+v, %v", plan, err)
	}
	if _, _, _, err := svc.Confirm(t.Context(), true, plan.ReviewSHA256); err == nil {
		t.Fatal("managed enable succeeded")
	}
	if _, err := os.Lstat(PolicyPath(home)); !os.IsNotExist(err) || len(agent.reconcileCalls) != 0 {
		t.Fatal("managed enable changed state")
	}
}

func TestCompanionChoiceRequiresCompanionAndExistingService(t *testing.T) {
	for name, edit := range map[string]struct {
		runtime func(*RuntimeObservation)
		agent   func(*AgentService)
		blocker string
	}{
		"no companion": {runtime: func(o *RuntimeObservation) {
			o.Companion = Companion{BlockerCode: BlockerCompanionNotInstalled, Detail: "missing", SetupPath: "install it"}
		}, blocker: BlockerCompanionNotInstalled},
		"no service":  {agent: func(a *AgentService) { a.Installed = false }, blocker: BlockerAgentServiceMissing},
		"foreign":     {agent: func(a *AgentService) { a.UserScoped = false }, blocker: BlockerAgentServiceNotUser},
		"not running": {agent: func(a *AgentService) { a.Running = false }, blocker: BlockerAgentServiceAttention},
	} {
		t.Run(name, func(t *testing.T) {
			svc, rt, agent, home, _ := fixture(t)
			if edit.runtime != nil {
				edit.runtime(&rt.obs)
			}
			if edit.agent != nil {
				edit.agent(&agent.state)
			}
			status, err := svc.Status(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if status.CanEnable || !hasBlocker(status.Blockers, edit.blocker) {
				t.Fatalf("status = %+v", status)
			}
			plan, err := svc.Review(t.Context(), true)
			if err != nil || plan.Action != ActionBlocked || !hasBlocker(plan.Blockers, edit.blocker) {
				t.Fatalf("plan = %+v, %v", plan, err)
			}
			if _, _, _, err := svc.Confirm(t.Context(), true, plan.ReviewSHA256); err == nil {
				t.Fatal("blocked enable succeeded")
			}
			if _, err := os.Lstat(PolicyPath(home)); !os.IsNotExist(err) || len(agent.reconcileCalls) != 0 {
				t.Fatal("blocked enable changed state")
			}
		})
	}
}

func TestCompanionChoiceStaleReviewAndServiceFailuresFailClosed(t *testing.T) {
	svc, rt, agent, home, _ := fixture(t)
	plan, err := svc.Review(t.Context(), true)
	if err != nil {
		t.Fatal(err)
	}
	rt.obs.Companion.SHA256 = strings.Repeat("c", 64)
	if _, _, _, err := svc.Confirm(t.Context(), true, plan.ReviewSHA256); err == nil {
		t.Fatal("stale review accepted")
	}
	if _, err := os.Lstat(PolicyPath(home)); !os.IsNotExist(err) || len(agent.reconcileCalls) != 0 {
		t.Fatal("stale review changed state")
	}
	rt.obs, rt.err = verifiedCompanion(), nil
	plan, err = svc.Review(t.Context(), true)
	if err != nil {
		t.Fatal(err)
	}
	agent.reconcileErr = errors.New("service refused")
	if _, _, _, err := svc.Confirm(t.Context(), true, plan.ReviewSHA256); err == nil {
		t.Fatal("service failure reported success")
	}
	if _, err := os.Lstat(PolicyPath(home)); !os.IsNotExist(err) {
		t.Fatal("failed enable left policy behind")
	}

	// Revoking is always safe for the user setting: the policy turns off even
	// when the existing service cannot be reconciled, and the answer must not
	// claim active access stopped.
	agent.reconcileErr = nil
	plan, _ = svc.Review(t.Context(), true)
	if _, _, _, err := svc.Confirm(t.Context(), true, plan.ReviewSHA256); err != nil {
		t.Fatal(err)
	}
	agent.reconcileErr = errors.New("service stuck")
	revoke, err := svc.Review(t.Context(), false)
	if err != nil || revoke.Action != ActionDisable {
		t.Fatalf("revoke plan = %+v, %v", revoke, err)
	}
	revoked, status, changed, err := svc.Confirm(t.Context(), false, revoke.ReviewSHA256)
	if err != nil || !changed || status.Selected || status.State != StateOff || !status.AgentServiceOptedIn ||
		!hasBlocker(status.Blockers, BlockerAgentServiceStillOn) || !strings.Contains(revoked.Summary, "may continue") {
		t.Fatalf("safe revoke = %+v status=%+v changed=%v err=%v", revoked, status, changed, err)
	}
	// Retrying from the off policy reconciles the residual service opt-in.
	agent.reconcileErr = nil
	retry, err := svc.Review(t.Context(), false)
	if err != nil || retry.Action != ActionDisable {
		t.Fatalf("retry plan = %+v, %v", retry, err)
	}
	_, clean, changed, err := svc.Confirm(t.Context(), false, retry.ReviewSHA256)
	if err != nil || !changed || clean.AgentServiceOptedIn || hasBlocker(clean.Blockers, BlockerAgentServiceStillOn) {
		t.Fatalf("retry disable = %+v changed=%v err=%v", clean, changed, err)
	}
}

func TestCompanionChoiceTamperFailsClosedBeforeAnyMutation(t *testing.T) {
	t.Run("after review before confirm", func(t *testing.T) {
		svc, rt, agent, home, _ := fixture(t)
		plan, err := svc.Review(t.Context(), true)
		if err != nil {
			t.Fatal(err)
		}
		// The owner now re-authenticates the signed proof and fails on a
		// companion tampered with while its copied freshness sidecar matched.
		rt.err = errors.New("companion does not match the signed release")
		if _, _, _, err := svc.Confirm(t.Context(), true, plan.ReviewSHA256); err == nil {
			t.Fatal("tampered companion accepted a stale review")
		}
		if _, err := os.Lstat(PolicyPath(home)); !os.IsNotExist(err) || len(agent.reconcileCalls) != 0 {
			t.Fatal("tampered companion mutated before failing closed")
		}
	})
	t.Run("revalidated on apply", func(t *testing.T) {
		svc, rt, agent, home, _ := fixture(t)
		rt.inspectFn = func(call int) (RuntimeObservation, error) {
			if call >= 3 {
				return RuntimeObservation{}, errors.New("companion or signed freshness changed")
			}
			return verifiedCompanion(), nil
		}
		plan, err := svc.Review(t.Context(), true)
		if err != nil || plan.Action != ActionEnable {
			t.Fatalf("review = %+v, %v", plan, err)
		}
		if _, _, _, err := svc.Confirm(t.Context(), true, plan.ReviewSHA256); err == nil {
			t.Fatal("apply did not revalidate the signed companion proof")
		}
		if _, err := os.Lstat(PolicyPath(home)); !os.IsNotExist(err) || len(agent.reconcileCalls) != 0 {
			t.Fatal("failed apply revalidation mutated state")
		}
	})
}

func TestCompanionChoiceUnsupportedAndCorruptPolicy(t *testing.T) {
	svc, _, _, home, _ := fixture(t)
	svc.cfg.Platform = Platform{OS: "linux", Arch: "amd64"}
	status, err := svc.Status(t.Context())
	if err != nil || status.State != StateUnsupported || status.Supported || status.CanEnable || status.CanDisable ||
		!hasBlocker(status.Blockers, BlockerUnsupportedPlatform) {
		t.Fatalf("unsupported = %+v, %v", status, err)
	}
	svc.cfg.Platform = Platform{OS: "windows", Arch: "amd64"}
	path := PolicyPath(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"schema_version":1,"available":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	corrupt, err := svc.Status(t.Context())
	if err != nil || corrupt.CanEnable || corrupt.CanDisable || !hasBlocker(corrupt.Blockers, BlockerPolicyUnreadable) {
		t.Fatalf("corrupt policy = %+v, %v", corrupt, err)
	}
}

func hasBlocker(blockers []Blocker, code string) bool {
	for _, blocker := range blockers {
		if blocker.Code == code {
			return true
		}
	}
	return false
}

func TestDesktopSetupGuidanceFollowsTheHost(t *testing.T) {
	for osName, route := range map[string]string{"linux": "Wayland", "darwin": "Bridge"} {
		svc, _, _, _, _ := fixture(t)
		svc.cfg.Platform = Platform{OS: osName, Arch: "amd64"}
		status, err := svc.Status(t.Context())
		if err != nil || status.CanEnable || len(status.Blockers) != 1 || !strings.Contains(status.Blockers[0].SetupPath, route) {
			t.Fatalf("%s route: %+v, %v", osName, status, err)
		}
	}
}
