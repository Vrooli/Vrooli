package cliinstall

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
)

func TestManagedUninstallPlanVerifiesWithoutInstalledRootAndRejectsTampering(t *testing.T) {
	fixture := testkitgo.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	t.Setenv("VROOLI_ROOT", fixture.Root)
	home := fixture.Home
	hostname, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	owned := filepath.Join(t.TempDir(), "owned", "tool.bin")
	if err := os.MkdirAll(filepath.Dir(owned), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(owned, []byte("installed tool"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := RecordInstallEntries(home, InstallEntry{
		Scope: ScopeRuntime, Kind: EntryBinary, Path: owned, Prefix: filepath.Dir(owned),
	}); err != nil {
		t.Fatal(err)
	}
	service, err := NewManagedUninstaller(fixture.Root, home, NewFileRemover(home))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := service.Plan(UninstallRequest{Mode: UninstallPlanMode, Scope: ScopeRuntime, ConfirmTarget: hostname, KeepData: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.ApplyApproved(UninstallRequest{
		Mode: UninstallApplyMode, PlanID: plan.ID, Scope: ScopeRuntime, ConfirmTarget: hostname,
		KeepData: true, ReviewVersion: ReviewVersion(plan), ExplicitlyApproved: true,
	}); err != nil {
		t.Fatal(err)
	}
	// Remove the installed source root and its contract without touching the
	// account state; frozen-plan observation must still work from home state.
	if err := os.RemoveAll(fixture.Root); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VROOLI_ROOT", "")

	request := UninstallRequest{
		Mode: UninstallVerifyMode, PlanID: plan.ID, Scope: ScopeRuntime,
		ConfirmTarget: hostname, ReviewVersion: ReviewVersion(plan), KeepData: true,
	}
	loaded, err := LoadManagedUninstallPlan(home, request)
	if err != nil || loaded.ID != plan.ID || loaded.PlanHash != plan.PlanHash {
		t.Fatalf("LoadManagedUninstallPlan = %+v, %v", loaded, err)
	}
	verified, err := VerifyManagedUninstallPlan(home, request)
	if err != nil || !verified.Complete || len(verified.Removed) != 1 || len(verified.Remaining) != 0 {
		t.Fatalf("VerifyManagedUninstallPlan = %+v, %v", verified, err)
	}

	stale := request
	stale.ReviewVersion = strings.Repeat("0", 64)
	if _, err := LoadManagedUninstallPlan(home, stale); safetyCode(t, err) != "plan_stale" {
		t.Fatalf("stale review error = %v", err)
	}
	wrongScope := request
	wrongScope.Scope = ScopeAgent
	if _, err := LoadManagedUninstallPlan(home, wrongScope); safetyCode(t, err) != "plan_stale" {
		t.Fatalf("wrong scope error = %v", err)
	}

	recordPath, err := InstallRecordPath(home)
	if err != nil {
		t.Fatal(err)
	}
	planPath := filepath.Join(filepath.Dir(recordPath), "uninstall-plans", plan.ID+".json")
	raw, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatal(err)
	}
	tampered := bytes.Replace(raw, []byte("tool.bin"), []byte("tool.bix"), 1)
	if bytes.Equal(tampered, raw) {
		t.Fatal("fixture plan did not contain the path to tamper")
	}
	if err := os.WriteFile(planPath, tampered, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyManagedUninstallPlan(home, request); safetyCode(t, err) != "plan_stale" {
		t.Fatalf("tampered plan error = %v", err)
	}
}
