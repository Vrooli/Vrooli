package cliinstall

import (
	"os"
	"path/filepath"
	"testing"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
)

type applying interface {
	Apply(UninstallRequest) (RemovalReceipt, error)
}

func TestUninstallPlannerHasNoRemovalAndPlansFromRecordedOwnership(t *testing.T) {
	fixture := testkitgo.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	t.Setenv("VROOLI_ROOT", fixture.Root)
	planner, err := NewUninstallPlanner(fixture.Root, fixture.Home)
	if err != nil {
		t.Fatalf("NewUninstallPlanner: %v", err)
	}
	if _, ok := any(planner).(applying); ok {
		t.Fatal("planner exposes Apply")
	}
	hostname, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	owned := filepath.Join(fixture.Home, "owned", "file.txt")
	if err := os.MkdirAll(filepath.Dir(owned), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(owned, []byte("from vrooli"), 0o600); err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(fixture.Home, ".vrooli", "apps", "made.txt")
	if err := os.MkdirAll(filepath.Dir(work), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(work, []byte("kept work"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RecordInstallEntries(fixture.Home,
		InstallEntry{Scope: ScopeRuntime, Kind: EntryFile, Path: owned, Prefix: filepath.Dir(owned)},
		InstallEntry{Scope: ScopeRuntime, Kind: EntryDirectory, Path: filepath.Dir(work), Prefix: filepath.Join(fixture.Home, ".vrooli")},
	); err != nil {
		t.Fatalf("RecordInstallEntries: %v", err)
	}
	preview, err := planner.Preview(UninstallRequest{Mode: UninstallPlanMode, Scope: ScopeRuntime, ConfirmTarget: hostname, KeepData: true})
	if err != nil {
		t.Fatalf("Preview: %v", err)
	}
	if preview.ID != "" || len(preview.Remove) != 1 || preview.Remove[0].Path != owned || len(preview.Retained) == 0 {
		t.Fatalf("preview = %#v", preview)
	}
	if preview.RetainedBytes == 0 || preview.ReclaimableBytes == 0 {
		t.Fatalf("preview bytes = reclaimable %d retained %d", preview.ReclaimableBytes, preview.RetainedBytes)
	}
	plan, err := planner.Plan(UninstallRequest{Mode: UninstallPlanMode, Scope: ScopeRuntime, ConfirmTarget: hostname, KeepData: true})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if plan.ID == "" || plan.KeepData != true || len(plan.Keep) != 1 || plan.Keep[0].Path != filepath.Dir(work) {
		t.Fatalf("plan = %#v", plan)
	}
	if _, err := planner.Recheck(UninstallRequest{Mode: UninstallRecheckMode, PlanID: plan.ID, ConfirmTarget: hostname, KeepData: true}); err != nil {
		t.Fatalf("Recheck: %v", err)
	}
	if err := os.WriteFile(owned, []byte("changed on disk"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := planner.Recheck(UninstallRequest{Mode: UninstallRecheckMode, PlanID: plan.ID, ConfirmTarget: hostname, KeepData: true}); safetyCode(t, err) != "plan_stale" {
		t.Fatalf("Recheck after change = %v", err)
	}
}
