package cliinstall

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
)

type managing interface {
	Plan(UninstallRequest) (UninstallPlan, error)
	Recheck(UninstallRequest) (UninstallPlan, error)
	ApplyApproved(UninstallRequest) (RemovalReceipt, error)
	Verify(UninstallRequest) (UninstallVerification, error)
	IncompletePlan() (UninstallPlan, bool, error)
	ReviewVersion(UninstallPlan) string
}

type removingRecorder struct {
	entries []InstallEntry
}

func (r *removingRecorder) Remove(entry InstallEntry) error {
	r.entries = append(r.entries, entry)
	return os.RemoveAll(entry.Path)
}

func managedFixture(t *testing.T, paths ...string) (managing, string, string, *removingRecorder) {
	t.Helper()
	fixture := testkitgo.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	t.Setenv("VROOLI_ROOT", fixture.Root)
	remover := &removingRecorder{}
	service, err := NewManagedUninstaller(fixture.Root, fixture.Home, remover)
	if err != nil {
		t.Fatalf("NewManagedUninstaller: %v", err)
	}
	for _, path := range paths {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("owned by vrooli"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := RecordInstallEntries(fixture.Home, InstallEntry{Scope: ScopeRuntime, Kind: EntryFile, Path: path, Prefix: filepath.Dir(path)}); err != nil {
			t.Fatalf("RecordInstallEntries(%s): %v", path, err)
		}
	}
	hostname, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	return service, fixture.Home, hostname, remover
}

func managedRequest(plan UninstallPlan, hostname string, runningHostPath ...string) UninstallRequest {
	request := UninstallRequest{
		Mode: UninstallApplyMode, PlanID: plan.ID, Scope: plan.Scope, ConfirmTarget: hostname,
		KeepData: plan.KeepData, ReviewVersion: ReviewVersion(plan), ExplicitlyApproved: true,
	}
	if len(runningHostPath) > 0 {
		request.RunningHostPath = runningHostPath[0]
	}
	return request
}

func TestManagedApplyApprovedRefusesMissingOrStaleApprovalThenRemovesSandbox(t *testing.T) {
	owned := filepath.Join(t.TempDir(), "owned", "tool.bin")
	service, home, hostname, remover := managedFixture(t, owned)
	work := filepath.Join(home, ".vrooli", "apps", "made.txt")
	if err := os.MkdirAll(filepath.Dir(work), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(work, []byte("made by the person"), 0o600); err != nil {
		t.Fatal(err)
	}
	plan, err := service.Plan(UninstallRequest{Mode: UninstallPlanMode, Scope: ScopeRuntime, ConfirmTarget: hostname, KeepData: true})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	approved := managedRequest(plan, hostname)
	// Missing separate approval is refused and removes nothing.
	noApproval := approved
	noApproval.ExplicitlyApproved = false
	if _, err := service.ApplyApproved(noApproval); safetyCode(t, err) != "approval_required" {
		t.Fatalf("no approval err = %v", err)
	}
	// Wrong review version is stale and removes nothing.
	wrongVersion := approved
	wrongVersion.ReviewVersion = "wrong"
	if _, err := service.ApplyApproved(wrongVersion); safetyCode(t, err) != "plan_stale" {
		t.Fatalf("wrong version err = %v", err)
	}
	// Recheck/confirm is read-only and does not remove.
	if _, err := service.Recheck(UninstallRequest{Mode: UninstallRecheckMode, PlanID: plan.ID, ConfirmTarget: hostname, KeepData: true}); err != nil {
		t.Fatalf("Recheck: %v", err)
	}
	if _, err := os.Stat(owned); err != nil {
		t.Fatalf("confirm removed file: %v", err)
	}
	// Same size and different bytes makes the approved review stale.
	if err := os.WriteFile(owned, []byte("owned by OTHER!"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ApplyApproved(approved); safetyCode(t, err) != "plan_stale" {
		t.Fatalf("same-size stale err = %v", err)
	}
	if _, err := os.Stat(owned); err != nil {
		t.Fatalf("stale approval removed file: %v", err)
	}
	// Restore exact bytes and make a fresh reviewed plan; only then remove.
	if err := os.WriteFile(owned, []byte("owned by vrooli"), 0o600); err != nil {
		t.Fatal(err)
	}
	fresh, err := service.Plan(UninstallRequest{Mode: UninstallPlanMode, Scope: ScopeRuntime, ConfirmTarget: hostname, KeepData: true})
	if err != nil {
		t.Fatalf("fresh Plan: %v", err)
	}
	receipt, err := service.ApplyApproved(managedRequest(fresh, hostname))
	if err != nil {
		t.Fatalf("ApplyApproved: %v", err)
	}
	if len(receipt.Removed) != 1 || receipt.Removed[0].Path != owned {
		t.Fatalf("receipt = %#v", receipt)
	}
	if _, err := os.Stat(owned); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("owned file still exists: %v", err)
	}
	if data, err := os.ReadFile(work); err != nil || string(data) != "made by the person" {
		t.Fatalf("customer work = %q, %v", data, err)
	}
	if len(receipt.Retained) == 0 {
		t.Fatalf("retained work missing from receipt: %#v", receipt)
	}
	if recorded := remover.entries; len(recorded) != 1 || recorded[0].Path != owned {
		t.Fatalf("remover calls = %#v", recorded)
	}
	verification, err := service.Verify(UninstallRequest{Mode: UninstallVerifyMode, PlanID: fresh.ID, ConfirmTarget: hostname, Scope: ScopeRuntime, ReviewVersion: ReviewVersion(fresh)})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if !verification.Complete || len(verification.Remaining) != 0 || len(verification.Removed) != 1 || len(verification.Retained) == 0 {
		t.Fatalf("verification = %#v", verification)
	}
	// Terminal apply still refuses managed approval without break-glass.
	if _, err := (&uninstallService{verify: nil}).Apply(approved); err == nil {
		t.Fatal("terminal apply accepted managed approval without break-glass")
	}
}

func TestManagedPartialFailureAndInterruptedApplyRetrySamePlan(t *testing.T) {
	first := filepath.Join(t.TempDir(), "owned", "one.txt")
	second := filepath.Join(t.TempDir(), "owned", "two.txt")
	service, _, hostname, _ := managedFixture(t, first, second)
	failing := &failingRemover{failPath: second, delegate: &removingRecorder{}}
	concrete := service.(*uninstallService)
	concrete.remover = failing
	plan, err := service.Plan(UninstallRequest{Mode: UninstallPlanMode, Scope: ScopeRuntime, ConfirmTarget: hostname, KeepData: true})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	request := managedRequest(plan, hostname)
	receipt, err := service.ApplyApproved(request)
	if err == nil || !strings.Contains(err.Error(), second) {
		t.Fatalf("partial apply err = %v", err)
	}
	if len(receipt.Removed) != 1 || receipt.Removed[0].Path != first {
		t.Fatalf("partial receipt = %#v", receipt)
	}
	if _, err := os.Stat(first); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("first file still exists: %v", err)
	}
	if _, err := os.Stat(second); err != nil {
		t.Fatalf("second file was removed despite failure: %v", err)
	}
	incomplete, found, err := service.IncompletePlan()
	if err != nil || !found || incomplete.ID != plan.ID {
		t.Fatalf("IncompletePlan = %v, %v, %v", incomplete.ID, found, err)
	}
	verify, err := service.Verify(UninstallRequest{Mode: UninstallVerifyMode, PlanID: plan.ID, ConfirmTarget: hostname, Scope: ScopeRuntime, ReviewVersion: ReviewVersion(plan)})
	if err != nil || verify.Complete || len(verify.Remaining) != 1 || verify.Remaining[0].Path != second {
		t.Fatalf("partial verify = %#v, %v", verify, err)
	}
	if ReviewVersion(plan) != request.ReviewVersion {
		t.Fatalf("review version changed across partial failure")
	}
	// Same approval and review version retries the same frozen plan.
	failing.failPath = ""
	retry, err := service.ApplyApproved(request)
	if err != nil {
		t.Fatalf("retry ApplyApproved: %v", err)
	}
	if len(retry.Removed) != 2 || len(retry.Attempts) < 2 {
		t.Fatalf("retry receipt = %#v", retry)
	}
	if _, err := os.Stat(second); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("second file still exists after retry: %v", err)
	}
	verify, err = service.Verify(UninstallRequest{Mode: UninstallVerifyMode, PlanID: plan.ID, ConfirmTarget: hostname, Scope: ScopeRuntime, ReviewVersion: ReviewVersion(plan)})
	if err != nil || !verify.Complete {
		t.Fatalf("final verify = %#v, %v", verify, err)
	}
	if _, found, err := service.IncompletePlan(); err != nil || found {
		t.Fatalf("finished plan still incomplete: found=%v err=%v", found, err)
	}
}

func TestManagedInterruptedApplyResumesMissingUnrecordedEffect(t *testing.T) {
	first := filepath.Join(t.TempDir(), "owned", "one.txt")
	second := filepath.Join(t.TempDir(), "owned", "two.txt")
	service, _, hostname, _ := managedFixture(t, first, second)
	plan, err := service.Plan(UninstallRequest{Mode: UninstallPlanMode, Scope: ScopeRuntime, ConfirmTarget: hostname, KeepData: true})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	// Simulate an interrupted process: the attempt started and first file is
	// gone, but its progress write never landed.
	plan.Attempts = []RemovalAttempt{{StartedAt: "2026-12-29T00:00:00Z", Applied: []RemovalReceiptEntry{}}}
	if err := os.Remove(first); err != nil {
		t.Fatal(err)
	}
	if err := service.(*uninstallService).writeUninstallPlan(plan); err != nil {
		t.Fatal(err)
	}
	incomplete, found, err := service.IncompletePlan()
	if err != nil || !found || incomplete.ID != plan.ID {
		t.Fatalf("IncompletePlan interrupted = %v, %v, %v", incomplete.ID, found, err)
	}
	request := managedRequest(plan, hostname)
	receipt, err := service.ApplyApproved(request)
	if err != nil {
		t.Fatalf("resume ApplyApproved: %v", err)
	}
	if len(receipt.Removed) != 2 {
		t.Fatalf("resumed receipt removed %d, want 2", len(receipt.Removed))
	}
	verify, err := service.Verify(UninstallRequest{Mode: UninstallVerifyMode, PlanID: plan.ID, ConfirmTarget: hostname, Scope: ScopeRuntime, ReviewVersion: ReviewVersion(plan)})
	if err != nil || !verify.Complete {
		t.Fatalf("resumed verify = %#v, %v", verify, err)
	}
}

func TestManagedProtectedSharedUnknownAndRunningHostStay(t *testing.T) {
	owned := filepath.Join(t.TempDir(), "owned", "tool.bin")
	service, home, hostname, remover := managedFixture(t, owned)
	work := filepath.Join(home, ".vrooli", "apps", "made.txt")
	shared := "shared-pkg"
	unknown := "unknown-pkg"
	if err := os.MkdirAll(filepath.Dir(work), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(work, []byte("made by the person"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RecordInstallEntries(home,
		InstallEntry{Scope: ScopeRuntime, Kind: EntryDirectory, Path: filepath.Dir(work), Prefix: filepath.Join(home, ".vrooli")},
		InstallEntry{Scope: ScopeRuntime, Kind: EntryPackage, Path: shared, Prefix: shared, Provenance: InstallProvenance{PackageName: shared, ObservedBefore: ObservedAbsent, Action: ActionInstalled, Shared: true, Attributable: true}},
		InstallEntry{Scope: ScopeRuntime, Kind: EntryPackage, Path: unknown, Prefix: unknown, Provenance: InstallProvenance{PackageName: unknown, ObservedBefore: ObservedUnknown, Action: ActionInstalled, Attributable: false}},
	); err != nil {
		t.Fatal(err)
	}
	plan, err := service.Plan(UninstallRequest{Mode: UninstallPlanMode, Scope: ScopeRuntime, ConfirmTarget: hostname, KeepData: true, RunningHostPath: owned})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if len(plan.Remove) != 0 {
		t.Fatalf("protected/running entries marked for removal: %#v", plan.Remove)
	}
	if len(plan.Retained) == 0 || len(plan.Keep) < 2 || len(plan.CannotAttribute) == 0 {
		t.Fatalf("plan retention = retained %d keep %d cannot %d", len(plan.Retained), len(plan.Keep), len(plan.CannotAttribute))
	}
	// The running host path is a request input and must not be serialized into
	// the frozen plan.
	planned, err := service.Recheck(UninstallRequest{
		Mode: UninstallRecheckMode, PlanID: plan.ID, ConfirmTarget: hostname,
		KeepData: true, RunningHostPath: owned,
	})
	if err != nil {
		t.Fatalf("Recheck with running host: %v", err)
	}
	if planned.ID != plan.ID || ReviewVersion(planned) != ReviewVersion(plan) {
		t.Fatalf("recheck changed plan: %#v", planned)
	}
	planPath, err := service.(*uninstallService).planPath(plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(stored), "running_host_path") {
		t.Fatalf("stored plan leaked transient running host path: %s", stored)
	}
	// A different live request no longer matches the frozen host decision.
	if _, err := service.Recheck(UninstallRequest{
		Mode: UninstallRecheckMode, PlanID: plan.ID, ConfirmTarget: hostname, KeepData: true,
	}); safetyCode(t, err) != "plan_stale" {
		t.Fatalf("recheck without running host err = %v", err)
	}
	receipt, err := service.ApplyApproved(managedRequest(plan, hostname, owned))
	if err != nil {
		t.Fatalf("ApplyApproved: %v", err)
	}
	if len(receipt.Removed) != 0 || len(remover.entries) != 0 {
		t.Fatalf("removed protected entries: %#v", receipt.Removed)
	}
	if _, err := os.Stat(owned); err != nil {
		t.Fatalf("running host entry removed: %v", err)
	}
}

type failingRemover struct {
	failPath string
	delegate *removingRecorder
}

func (r *failingRemover) Remove(entry InstallEntry) error {
	if entry.Path == r.failPath {
		return errors.New("simulated partial stop")
	}
	return r.delegate.Remove(entry)
}

func TestManagedPlanRejectsLegacyPlanVersion(t *testing.T) {
	owned := filepath.Join(t.TempDir(), "owned", "tool.bin")
	service, _, hostname, _ := managedFixture(t, owned)
	plan, err := service.Plan(UninstallRequest{Mode: UninstallPlanMode, Scope: ScopeRuntime, ConfirmTarget: hostname, KeepData: true})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	path, err := service.(*uninstallService).planPath(plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	plan.Version = 1
	data, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ApplyApproved(managedRequest(plan, hostname)); safetyCode(t, err) != "plan_stale" {
		t.Fatalf("legacy plan err = %v", err)
	}
}
