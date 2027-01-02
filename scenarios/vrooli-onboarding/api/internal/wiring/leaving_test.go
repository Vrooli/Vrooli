package wiring

import (
	"context"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/managed"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/setup"
)

func withoutDesktopFull(t *testing.T) {
	t.Helper()
	original := desktopFullIdentityForLeaving
	desktopFullIdentityForLeaving = func(context.Context, string) (desktopFullInstall, error) {
		return desktopFullInstall{}, nil
	}
	t.Cleanup(func() { desktopFullIdentityForLeaving = original })
}

func TestDesktopLeavingUsesHonestFallback(t *testing.T) {
	withoutDesktopFull(t)
	t.Setenv("VROOLI_ROOT", "")
	t.Setenv("BUNDLE_ROOT", t.TempDir())

	state, err := (leaving{}).State(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !state.DesktopOnly || state.Blocked != desktopLeavingBlocked {
		t.Fatalf("state = %+v, want desktop-only with the shared fallback", state)
	}
	for _, unwanted := range []string{"removes itself", "Cepheus", "vrooli uninstall", "terminal"} {
		if strings.Contains(strings.ToLower(state.Blocked), unwanted) {
			t.Fatalf("fallback %q must not say %q", state.Blocked, unwanted)
		}
	}
	if !strings.Contains(state.Blocked, "not the Vrooli platform") {
		t.Fatalf("fallback %q must separate the app from the platform", state.Blocked)
	}
	if command := (leaving{}).Command(); command != "" {
		t.Fatalf("desktop command = %q, want empty", command)
	}
	if _, err := (leaving{}).Confirm(t.Context(), "plan-1", "version-1", "studio-pc", true); err == nil || !strings.Contains(err.Error(), desktopLeavingBlocked) {
		t.Fatalf("confirm error = %v, want the shared fallback", err)
	}
}

type fakeManagedRemoval struct {
	plan         managed.RemovalPlan
	outcome      managed.RemovalOutcome
	verification managed.RemovalVerification
	reviewErr    error
	confirmErr   error
	confirms     []managed.RemovalConfirm
}

func (f *fakeManagedRemoval) ReviewRemoval(context.Context) (managed.RemovalPlan, error) {
	return f.plan, f.reviewErr
}
func (f *fakeManagedRemoval) ConfirmRemoval(_ context.Context, request managed.RemovalConfirm) (managed.RemovalOutcome, error) {
	f.confirms = append(f.confirms, request)
	return f.outcome, f.confirmErr
}
func (f *fakeManagedRemoval) VerifyRemoval(context.Context, string) (managed.RemovalVerification, error) {
	return f.verification, nil
}

func TestDesktopLeavingRemovesOnlyVerifiedManagedRuntimeAndProtectsDesktopApp(t *testing.T) {
	withoutDesktopFull(t)
	t.Setenv("VROOLI_ROOT", "")
	t.Setenv("BUNDLE_ROOT", t.TempDir())
	review := strings.Repeat("a", 64)
	manifest := strings.Repeat("b", 64)
	fake := &fakeManagedRemoval{
		plan: managed.RemovalPlan{
			Version: "v1.2.3", ManifestSHA256: manifest, ReviewSHA256: review, InstallDir: "/home/person/.vrooli/bin/managed/" + manifest,
			RemovedBytes: 1200, RetainedBytes: 400,
			Goes:     []managed.RemovalItem{{Label: "Managed runtime v1.2.3", Detail: "/home/person/.vrooli/bin/managed/" + manifest, Bytes: 1200, HasBytes: true}},
			Retained: []managed.RemovalItem{{Label: "Your work and keys", Detail: "/home/person/.vrooli/apps", Bytes: 400, HasBytes: true}},
		},
		outcome: managed.RemovalOutcome{
			Plan: managed.RemovalPlan{ManifestSHA256: manifest, ReviewSHA256: review, RemovedBytes: 1200, RetainedBytes: 400,
				Retained: []managed.RemovalItem{{Label: "Your work and keys", Detail: "/home/person/.vrooli/apps", Bytes: 400, HasBytes: true}}},
			Complete: true, Removed: []managed.RemovalItem{{Label: "Managed runtime v1.2.3", Detail: "/home/person/.vrooli/bin/managed/" + manifest}},
			Retained: []managed.RemovalItem{{Label: "Your work and keys", Detail: "/home/person/.vrooli/apps", Bytes: 400, HasBytes: true}},
			Message:  "Removed the verified managed runtime and kept your apps' data.",
		},
		verification: managed.RemovalVerification{Complete: true, Message: "No managed runtime remains."},
	}
	original := managedRemovalForLeaving
	managedRemovalForLeaving = func() managedRemoval { return fake }
	t.Cleanup(func() { managedRemovalForLeaving = original })
	hostname := liveHostname()

	state, err := (leaving{}).State(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if state.DesktopOnly || state.Blocked != "" || len(state.Goes) != 1 || len(state.Retained) != 1 || len(state.Unsupported) != 1 || !strings.Contains(state.Unsupported[0].Label, "desktop app itself") {
		t.Fatalf("desktop managed state = %+v", state)
	}
	plan, err := (leaving{}).Plan(context.Background(), "all", true)
	if err != nil {
		t.Fatal(err)
	}
	if plan.DesktopOnly || plan.ID != review || plan.ReviewVersion != review || len(plan.Goes) != 1 || len(plan.Stays) != 1 || len(plan.Unsupported) != 1 || plan.ApplyCommand != "" || plan.RetainedBytes != 400 {
		t.Fatalf("desktop managed plan = %+v", plan)
	}
	if _, err := (leaving{}).Confirm(context.Background(), plan.ID, plan.ReviewVersion, "not-this-computer", true); err == nil {
		t.Fatal("wrong computer name confirmed")
	}
	confirmed, err := (leaving{}).Confirm(context.Background(), plan.ID, plan.ReviewVersion, hostname, true)
	if err != nil || confirmed.Recheck == "" || confirmed.ApplyCommand != "" {
		t.Fatalf("desktop managed confirm = %+v, %v", confirmed, err)
	}
	if _, err := (leaving{}).Confirm(context.Background(), plan.ID, strings.Repeat("c", 64), hostname, true); err == nil || !strings.Contains(err.Error(), "reviewed version") {
		t.Fatalf("stale desktop confirm = %v", err)
	}
	run := setup.LeavingRunRequest{PlanID: plan.ID, ReviewVersion: plan.ReviewVersion, ConfirmName: hostname, Scope: "all", KeepData: true}
	if _, err := (leaving{}).Execute(context.Background(), run); err == nil || !strings.Contains(err.Error(), "approval") {
		t.Fatalf("unapproved desktop execute = %v", err)
	}
	if len(fake.confirms) != 0 {
		t.Fatal("unapproved request reached the managed removal owner")
	}
	run.ApproveIrreversible = true
	executed, err := (leaving{}).Execute(context.Background(), run)
	if err != nil || !executed.Complete || len(executed.Removed) != 1 || len(executed.Retained) != 1 || len(executed.Unsupported) != 1 || len(executed.Reinstall) == 0 {
		t.Fatalf("desktop managed execute = %+v, %v", executed, err)
	}
	if len(fake.confirms) != 1 || fake.confirms[0].ReviewSHA256 != review || !fake.confirms[0].ApproveIrreversible {
		t.Fatalf("confirmed request = %+v", fake.confirms)
	}
	verified, err := (leaving{}).Verify(context.Background(), run)
	if err != nil || !verified.Complete || len(verified.Unsupported) != 1 {
		t.Fatalf("desktop managed verify = %+v, %v", verified, err)
	}
}

func TestDesktopLeavingShowsPartialManagedRemovalForResume(t *testing.T) {
	withoutDesktopFull(t)
	t.Setenv("VROOLI_ROOT", "")
	t.Setenv("BUNDLE_ROOT", t.TempDir())
	review := strings.Repeat("d", 64)
	manifest := strings.Repeat("e", 64)
	plan := managed.RemovalPlan{Version: "v1.2.3", ManifestSHA256: manifest, ReviewSHA256: review, InstallDir: "/home/person/.vrooli/bin/managed/" + manifest,
		InProgress: true, RemovedBytes: 1200,
		Goes:     []managed.RemovalItem{{Label: "Managed runtime v1.2.3", Detail: "/home/person/.vrooli/bin/managed/" + manifest}},
		Retained: []managed.RemovalItem{{Label: "Your work and keys", Detail: "/home/person/.vrooli/apps"}},
	}
	fake := &fakeManagedRemoval{plan: plan, verification: managed.RemovalVerification{
		Complete: false, Remaining: []managed.RemovalItem{{Label: "Managed runtime v1.2.3", Detail: plan.InstallDir}}, Retained: plan.Retained,
	}}
	original := managedRemovalForLeaving
	managedRemovalForLeaving = func() managedRemoval { return fake }
	t.Cleanup(func() { managedRemovalForLeaving = original })
	state, err := (leaving{}).State(context.Background())
	if err != nil || state.Resume == nil || !state.Resume.Partial || state.Resume.PlanID != review || len(state.Resume.Remaining) != 1 || len(state.Resume.Retained) != 1 || state.Resume.Hostname != liveHostname() {
		t.Fatalf("desktop managed resume = %+v, %v", state.Resume, err)
	}
}
