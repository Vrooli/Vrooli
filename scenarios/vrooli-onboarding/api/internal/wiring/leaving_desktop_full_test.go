package wiring

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/releaseinstall"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/setup"
)

type desktopFixtureRemover struct {
	failOn string
	calls  []string
}

func (r *desktopFixtureRemover) Remove(entry cliinstall.InstallEntry) error {
	r.calls = append(r.calls, entry.Path)
	if entry.Path == r.failOn {
		return errors.New("fixture stop before this entry")
	}
	return os.RemoveAll(entry.Path)
}

type desktopLeavingFixture struct {
	root, home, bundle, owned, work string
}

func newDesktopLeavingFixture(t *testing.T) desktopLeavingFixture {
	t.Helper()
	fixture := testkitgo.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	home := fixture.Home
	t.Setenv("HOME", home)
	t.Setenv("VROOLI_ROOT", "")
	bundle := filepath.Join(t.TempDir(), "desktop-app")
	if err := os.MkdirAll(bundle, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundle, "Vrooli"), []byte("desktop shell"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BUNDLE_ROOT", bundle)
	owned := filepath.Join(home, ".vrooli", "bin", "vrooli")
	if err := os.MkdirAll(filepath.Dir(owned), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(owned, []byte("installed platform"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := cliinstall.RecordInstallEntries(home, cliinstall.InstallEntry{
		Scope: cliinstall.ScopeRuntime, Kind: cliinstall.EntryBinary, Path: owned, Prefix: filepath.Dir(owned),
	}); err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(home, ".vrooli", "apps", "notes", "keep.txt")
	if err := os.MkdirAll(filepath.Dir(work), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(work, []byte("made by the person"), 0o600); err != nil {
		t.Fatal(err)
	}
	return desktopLeavingFixture{root: fixture.Root, home: home, bundle: bundle, owned: owned, work: work}
}

func stubDesktopFull(t *testing.T, identity desktopFullInstall) {
	t.Helper()
	original := desktopFullIdentityForLeaving
	desktopFullIdentityForLeaving = func(context.Context, string) (desktopFullInstall, error) {
		return identity, nil
	}
	t.Cleanup(func() { desktopFullIdentityForLeaving = original })
}

func stubDesktopRemover(t *testing.T, remover cliinstall.Remover) {
	t.Helper()
	original := managedRemover
	managedRemover = func(string) cliinstall.Remover { return remover }
	t.Cleanup(func() { managedRemover = original })
}

func desktopFullIdentityForFixture(f desktopLeavingFixture) desktopFullInstall {
	return desktopFullInstall{
		Present: true, State: "ready", Version: "v1.2.3",
		Root: f.root, InstallDir: filepath.Dir(f.owned), SourceRoot: f.root, ReceiptPath: filepath.Join(f.home, ".vrooli", "receipt.json"),
	}
}

func TestDesktopFullLeavingRoundTripKeepsDesktopAndWork(t *testing.T) {
	fixture := newDesktopLeavingFixture(t)
	stubDesktopFull(t, desktopFullIdentityForFixture(fixture))
	remover := &desktopFixtureRemover{}
	stubDesktopRemover(t, remover)
	hostname := liveHostname()

	state, err := (leaving{}).State(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if state.DesktopOnly || state.Blocked != "" || len(state.Goes) == 0 || len(state.Retained) == 0 {
		t.Fatalf("desktop full state = %+v", state)
	}
	if !hasLeavingItem(state.Unsupported, "desktop app itself") {
		t.Fatalf("desktop app protection missing: %+v", state.Unsupported)
	}
	plan, err := (leaving{}).Plan(context.Background(), "all", true)
	if err != nil {
		t.Fatal(err)
	}
	if plan.DesktopOnly || plan.Blocked != "" || plan.ID == "" || plan.ApplyCommand != "" || plan.VerifyCommand != "" {
		t.Fatalf("desktop full plan = %+v", plan)
	}
	if _, err := (leaving{}).Confirm(context.Background(), plan.ID, plan.ReviewVersion, "wrong-computer", true); err == nil {
		t.Fatal("wrong computer name confirmed")
	}
	if _, err := (leaving{}).Confirm(context.Background(), plan.ID, strings.Repeat("0", 64), hostname, true); err == nil || !strings.Contains(err.Error(), "reviewed version") {
		t.Fatalf("stale confirm err = %v", err)
	}
	confirmed, err := (leaving{}).Confirm(context.Background(), plan.ID, plan.ReviewVersion, hostname, true)
	if err != nil || confirmed.Recheck == "" || confirmed.ApplyCommand != "" {
		t.Fatalf("desktop full confirm = %+v, %v", confirmed, err)
	}
	request := setup.LeavingRunRequest{PlanID: plan.ID, ReviewVersion: plan.ReviewVersion, ConfirmName: hostname, Scope: "all", KeepData: true}
	if _, err := (leaving{}).Execute(context.Background(), request); err == nil || !strings.Contains(err.Error(), "approval") {
		t.Fatalf("unapproved execute err = %v", err)
	}
	if len(remover.calls) != 0 {
		t.Fatalf("unapproved execute touched paths: %v", remover.calls)
	}
	request.ApproveIrreversible = true
	run, err := (leaving{}).Execute(context.Background(), request)
	if err != nil || !run.Complete || run.Outcome != "removed" || run.Blocked != "" {
		t.Fatalf("desktop full execute = %+v, %v", run, err)
	}
	if len(run.Removed) != 1 || !hasLeavingItem(run.Unsupported, "desktop app itself") || len(run.Reinstall) == 0 {
		t.Fatalf("desktop full run = %+v", run)
	}
	if _, err := os.Stat(fixture.owned); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("owned platform file still exists: %v", err)
	}
	if data, err := os.ReadFile(fixture.work); err != nil || string(data) != "made by the person" {
		t.Fatalf("protected work = %q, %v", data, err)
	}
	if data, err := os.ReadFile(filepath.Join(fixture.bundle, "Vrooli")); err != nil || string(data) != "desktop shell" {
		t.Fatalf("desktop shell = %q, %v", data, err)
	}
	if len(remover.calls) != 1 || remover.calls[0] != fixture.owned {
		t.Fatalf("remover calls = %v", remover.calls)
	}
	verified, err := (leaving{}).Verify(context.Background(), request)
	if err != nil || !verified.Complete || len(verified.Removed) != 1 {
		t.Fatalf("desktop full verify = %+v, %v", verified, err)
	}
}

func TestDesktopFullLeavingRefusesStaleAndModifiedPayload(t *testing.T) {
	fixture := newDesktopLeavingFixture(t)
	stubDesktopFull(t, desktopFullIdentityForFixture(fixture))
	remover := &desktopFixtureRemover{}
	stubDesktopRemover(t, remover)
	hostname := liveHostname()
	plan, err := (leaving{}).Plan(context.Background(), "all", true)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fixture.owned, []byte("modified payload"), 0o700); err != nil {
		t.Fatal(err)
	}
	run, err := (leaving{}).Execute(context.Background(), setup.LeavingRunRequest{
		PlanID: plan.ID, ReviewVersion: plan.ReviewVersion, ConfirmName: hostname,
		Scope: "all", KeepData: true, ApproveIrreversible: true,
	})
	if err == nil || !errors.Is(err, setup.ErrLeavingStale) {
		t.Fatalf("modified payload execute = %+v, %v", run, err)
	}
	if len(remover.calls) != 0 {
		t.Fatalf("stale plan touched paths: %v", remover.calls)
	}
	if _, err := os.Stat(fixture.owned); err != nil {
		t.Fatalf("modified payload was removed: %v", err)
	}
}

func TestDesktopFullLeavingPartialFailureAndResumeSamePlan(t *testing.T) {
	fixture := newDesktopLeavingFixture(t)
	second := filepath.Join(fixture.home, ".vrooli", "bin", "helper")
	if err := os.WriteFile(second, []byte("installed helper"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := cliinstall.RecordInstallEntries(fixture.home, cliinstall.InstallEntry{
		Scope: cliinstall.ScopeRuntime, Kind: cliinstall.EntryBinary, Path: second, Prefix: filepath.Dir(second),
	}); err != nil {
		t.Fatal(err)
	}
	stubDesktopFull(t, desktopFullIdentityForFixture(fixture))
	remover := &desktopFixtureRemover{failOn: fixture.owned}
	stubDesktopRemover(t, remover)
	hostname := liveHostname()
	plan, err := (leaving{}).Plan(context.Background(), "all", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (leaving{}).Confirm(context.Background(), plan.ID, plan.ReviewVersion, hostname, true); err != nil {
		t.Fatal(err)
	}
	request := setup.LeavingRunRequest{
		PlanID: plan.ID, ReviewVersion: plan.ReviewVersion, ConfirmName: hostname,
		Scope: "all", KeepData: true, ApproveIrreversible: true,
	}
	partial, err := (leaving{}).Execute(context.Background(), request)
	if err != nil || partial.Complete || partial.Outcome != "partial" || !partial.Retryable {
		t.Fatalf("partial execute = %+v, %v", partial, err)
	}
	if _, err := os.Stat(second); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("first frozen file still exists: %v", err)
	}
	if _, err := os.Stat(fixture.owned); err != nil {
		t.Fatalf("failing file was removed despite failure: %v", err)
	}
	state, err := (leaving{}).State(context.Background())
	if err != nil || state.Resume == nil || !state.Resume.Partial || state.Resume.PlanID != plan.ID {
		t.Fatalf("resume state = %+v, %v", state.Resume, err)
	}
	remover.failOn = ""
	retried, err := (leaving{}).Execute(context.Background(), request)
	if err != nil || !retried.Complete || retried.Outcome != "removed" {
		t.Fatalf("retry execute = %+v, %v", retried, err)
	}
	if _, err := os.Stat(fixture.owned); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("retried plan left owned file: %v", err)
	}
	if data, err := os.ReadFile(fixture.work); err != nil || string(data) != "made by the person" {
		t.Fatalf("protected work = %q, %v", data, err)
	}
}

func TestDesktopFullLeavingRefusesPlanThatTouchesDesktopShell(t *testing.T) {
	fixture := newDesktopLeavingFixture(t)
	shellFile := filepath.Join(fixture.bundle, "Vrooli")
	if err := cliinstall.RecordInstallEntries(fixture.home, cliinstall.InstallEntry{
		Scope: cliinstall.ScopeRuntime, Kind: cliinstall.EntryFile, Path: shellFile, Prefix: fixture.bundle,
	}); err != nil {
		t.Fatal(err)
	}
	stubDesktopFull(t, desktopFullIdentityForFixture(fixture))
	remover := &desktopFixtureRemover{}
	stubDesktopRemover(t, remover)
	state, err := (leaving{}).State(context.Background())
	if err != nil || state.Blocked == "" || !strings.Contains(state.Blocked, "desktop app") {
		t.Fatalf("shell overlap state = %+v, %v", state, err)
	}
	if _, err := (leaving{}).Plan(context.Background(), "all", true); err == nil || !errors.Is(err, setup.ErrLeavingBlocked) {
		t.Fatalf("shell overlap plan err = %v", err)
	}
	if len(remover.calls) != 0 {
		t.Fatalf("shell overlap touched paths: %v", remover.calls)
	}
	if _, err := os.Stat(shellFile); err != nil {
		t.Fatalf("desktop shell was removed: %v", err)
	}
}

func TestDesktopFullLeavingBlockedIdentityStaysBlocked(t *testing.T) {
	fixture := newDesktopLeavingFixture(t)
	identity := desktopFullIdentityForFixture(fixture)
	identity.Blocked = "This full Vrooli installation is partial, damaged or changed. Vrooli will not remove it automatically."
	stubDesktopFull(t, identity)
	remover := &desktopFixtureRemover{}
	stubDesktopRemover(t, remover)
	state, err := (leaving{}).State(context.Background())
	if err != nil || state.DesktopOnly || state.Blocked != identity.Blocked {
		t.Fatalf("blocked state = %+v, %v", state, err)
	}
	plan, err := (leaving{}).Plan(context.Background(), "all", true)
	if err != nil || plan.Blocked != identity.Blocked {
		t.Fatalf("blocked plan = %+v, %v", plan, err)
	}
	run, err := (leaving{}).Execute(context.Background(), setup.LeavingRunRequest{
		PlanID: "plan", ReviewVersion: "review", ConfirmName: liveHostname(), Scope: "all",
		KeepData: true, ApproveIrreversible: true,
	})
	if err != nil || run.Outcome != "blocked" || run.Blocked != identity.Blocked {
		t.Fatalf("blocked execute = %+v, %v", run, err)
	}
	if len(remover.calls) != 0 {
		t.Fatalf("blocked identity touched paths: %v", remover.calls)
	}
}

func TestClassifyDesktopFullIdentityKeepsSafeInstallations(t *testing.T) {
	home := t.TempDir()
	cacheSource := repocontract.SourceRootInCache(home, "abc123")
	if err := os.MkdirAll(filepath.Join(cacheSource, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cacheSource, ".vrooli", "repo-contract.json"), []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := classifyDesktopFullIdentity(releaseinstall.FullSetupInstallationIdentity{State: "absent"}, home); got.Present {
		t.Fatalf("absent classified present: %+v", got)
	}
	if got := classifyDesktopFullIdentity(releaseinstall.FullSetupInstallationIdentity{State: "managed-minimal"}, home); got.Present {
		t.Fatalf("managed minimal classified as full: %+v", got)
	}
	for _, state := range []string{"partial", "damaged", "conflict"} {
		got := classifyDesktopFullIdentity(releaseinstall.FullSetupInstallationIdentity{State: state, Present: true, Managed: true, RemovalCompatible: true}, home)
		if !got.Present || got.Blocked == "" {
			t.Fatalf("%s classified %+v, want present and blocked", state, got)
		}
	}
	incomplete := classifyDesktopFullIdentity(releaseinstall.FullSetupInstallationIdentity{State: "ready", Present: true, Verified: true, RemovalCompatible: false}, home)
	if !incomplete.Present || incomplete.Blocked == "" {
		t.Fatalf("missing ownership classified %+v", incomplete)
	}
	unverified := classifyDesktopFullIdentity(releaseinstall.FullSetupInstallationIdentity{State: "ready", Present: true, Verified: false, RemovalCompatible: true, Managed: false}, home)
	if !unverified.Present || !strings.Contains(unverified.Blocked, "interrupted setup") {
		t.Fatalf("pending setup classified %+v", unverified)
	}
	ready := classifyDesktopFullIdentity(releaseinstall.FullSetupInstallationIdentity{State: "ready", Present: true, Verified: true, Managed: true, RemovalCompatible: true, SourceDigest: "abc123"}, home)
	if !ready.Present || ready.Blocked != "" || ready.Root != cacheSource {
		t.Fatalf("ready full setup classified %+v", ready)
	}
	setupFailed := classifyDesktopFullIdentity(releaseinstall.FullSetupInstallationIdentity{State: "setup-failed", Present: true, Verified: true, Managed: true, RemovalCompatible: true, SourceDigest: "abc123"}, home)
	if !setupFailed.Present || setupFailed.Blocked != "" || setupFailed.Root != cacheSource {
		t.Fatalf("owned intact setup-failed installation classified %+v", setupFailed)
	}
	unmanagedSetupFailed := classifyDesktopFullIdentity(releaseinstall.FullSetupInstallationIdentity{State: "setup-failed", Present: true, Verified: true, Managed: false, RemovalCompatible: true, SourceDigest: "abc123"}, home)
	if !unmanagedSetupFailed.Present || unmanagedSetupFailed.Blocked == "" {
		t.Fatalf("unmanaged setup-failed installation classified %+v", unmanagedSetupFailed)
	}
	outsideHome := t.TempDir()
	checkout := classifyDesktopFullIdentity(releaseinstall.FullSetupInstallationIdentity{State: "ready", Present: true, Verified: true, Managed: true, RemovalCompatible: true, SourceDigest: "notincache"}, outsideHome)
	if !checkout.Present || !strings.Contains(checkout.Blocked, "source") {
		t.Fatalf("external source classified %+v", checkout)
	}
}
func desktopPlanPathForTest(t *testing.T, home, planID string) string {
	t.Helper()
	recordPath, err := cliinstall.InstallRecordPath(home)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(filepath.Dir(recordPath), "uninstall-plans", planID+".json")
}

func TestDesktopFullLeavingVerifyRecoversExactFrozenPlanAfterRemoval(t *testing.T) {
	fixture := newDesktopLeavingFixture(t)
	identity := desktopFullIdentityForFixture(fixture)
	removed := false
	originalIdentity := desktopFullIdentityForLeaving
	desktopFullIdentityForLeaving = func(context.Context, string) (desktopFullInstall, error) {
		if removed {
			return desktopFullInstall{Present: false, State: "absent"}, nil
		}
		return identity, nil
	}
	t.Cleanup(func() { desktopFullIdentityForLeaving = originalIdentity })
	remover := &desktopFixtureRemover{}
	stubDesktopRemover(t, remover)
	hostname := liveHostname()
	// Give the frozen plan the canonical full-setup removal footprint that a
	// real installed full setup records.
	fullEntries := []struct {
		path string
		kind cliinstall.InstallEntryKind
	}{
		{releaseinstall.ReceiptPath(fixture.home), cliinstall.EntryFile},
		{repocontract.SourceRootPointerPath(fixture.home), cliinstall.EntryFile},
		{filepath.Join(fixture.home, ".vrooli", "state", "full-setup", "installed"), cliinstall.EntryDirectory},
		{repocontract.SourceCacheDir(fixture.home, strings.Repeat("d", 64)), cliinstall.EntryDirectory},
	}
	for _, item := range fullEntries {
		if item.kind == cliinstall.EntryDirectory {
			if err := os.MkdirAll(item.path, 0o700); err != nil {
				t.Fatal(err)
			}
		} else {
			if err := os.MkdirAll(filepath.Dir(item.path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(item.path, []byte("full setup record\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := cliinstall.RecordInstallEntries(fixture.home, cliinstall.InstallEntry{
			Scope: cliinstall.ScopeRuntime, Kind: item.kind, Path: item.path, Prefix: filepath.Dir(item.path),
		}); err != nil {
			t.Fatal(err)
		}
	}

	plan, err := (leaving{}).Plan(context.Background(), "all", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (leaving{}).Confirm(context.Background(), plan.ID, plan.ReviewVersion, hostname, true); err != nil {
		t.Fatal(err)
	}
	request := setup.LeavingRunRequest{
		PlanID: plan.ID, ReviewVersion: plan.ReviewVersion, ConfirmName: hostname,
		Scope: "all", KeepData: true, ApproveIrreversible: true,
	}
	run, err := (leaving{}).Execute(context.Background(), request)
	if err != nil || !run.Complete || run.Outcome != "removed" {
		t.Fatalf("desktop full execute = %+v, %v", run, err)
	}
	removed = true
	// The installed source root (and its repository contract) is gone after
	// removal; observation must come from the existing cliinstall plan store.
	if err := os.RemoveAll(fixture.root); err != nil {
		t.Fatal(err)
	}

	verified, err := (leaving{}).Verify(context.Background(), request)
	if err != nil || !verified.Complete || len(verified.Removed) != len(fullEntries)+1 ||
		!hasLeavingItem(verified.Unsupported, "desktop app itself") {
		t.Fatalf("post-removal desktop full verify = %+v, %v", verified, err)
	}
	if data, err := os.ReadFile(fixture.work); err != nil || string(data) != "made by the person" {
		t.Fatalf("protected work = %q, %v", data, err)
	}

	stale := request
	stale.ReviewVersion = strings.Repeat("0", 64)
	if _, err := (leaving{}).Verify(context.Background(), stale); !errors.Is(err, setup.ErrLeavingStale) {
		t.Fatalf("stale verify error = %v, want %v", err, setup.ErrLeavingStale)
	}
	wrongScope := request
	wrongScope.Scope = "agent"
	if _, err := (leaving{}).Verify(context.Background(), wrongScope); !errors.Is(err, setup.ErrLeavingStale) {
		t.Fatalf("wrong-scope verify error = %v, want %v", err, setup.ErrLeavingStale)
	}
	noKeep := request
	noKeep.KeepData = false
	if _, err := (leaving{}).Verify(context.Background(), noKeep); !errors.Is(err, setup.ErrLeavingInvalid) {
		t.Fatalf("no-keep verify error = %v, want %v", err, setup.ErrLeavingInvalid)
	}

	planPath := desktopPlanPathForTest(t, fixture.home, plan.ID)
	rawPlan, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(planPath)
	if err != nil {
		t.Fatal(err)
	}
	tamperedPlan := bytes.Replace(rawPlan, []byte(fixture.owned), []byte(fixture.owned+"x"), 1)
	if bytes.Equal(tamperedPlan, rawPlan) {
		t.Fatal("fixture plan did not contain the owned path to tamper")
	}
	if err := os.WriteFile(planPath, tamperedPlan, info.Mode().Perm()); err != nil {
		t.Fatal(err)
	}
	if _, err := (leaving{}).Verify(context.Background(), request); !errors.Is(err, setup.ErrLeavingStale) {
		t.Fatalf("tampered-plan verify error = %v, want %v", err, setup.ErrLeavingStale)
	}
	if err := os.WriteFile(planPath, rawPlan, info.Mode().Perm()); err != nil {
		t.Fatal(err)
	}
	if restored, err := (leaving{}).Verify(context.Background(), request); err != nil || !restored.Complete {
		t.Fatalf("restored-plan verify = %+v, %v", restored, err)
	}

	// A real frozen plan from another account/home must not be accepted as
	// this account's full-setup plan even when its own fields are valid.
	foreignFixture := testkitgo.NewRepoFixture(t)
	foreignFixture.WriteRepoContract(t)
	foreignFile := filepath.Join(t.TempDir(), "owned", "foreign.bin")
	if err := os.MkdirAll(filepath.Dir(foreignFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(foreignFile, []byte("foreign platform"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := cliinstall.RecordInstallEntries(foreignFixture.Home, cliinstall.InstallEntry{
		Scope: cliinstall.ScopeRuntime, Kind: cliinstall.EntryBinary, Path: foreignFile, Prefix: filepath.Dir(foreignFile),
	}); err != nil {
		t.Fatal(err)
	}
	foreignPlanner, err := cliinstall.NewUninstallPlanner(foreignFixture.Root, foreignFixture.Home)
	if err != nil {
		t.Fatal(err)
	}
	foreignPlan, err := foreignPlanner.Plan(cliinstall.UninstallRequest{
		Mode: cliinstall.UninstallPlanMode, Scope: cliinstall.ScopeAll, ConfirmTarget: hostname, KeepData: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	foreignRaw, err := os.ReadFile(desktopPlanPathForTest(t, foreignFixture.Home, foreignPlan.ID))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(desktopPlanPathForTest(t, fixture.home, foreignPlan.ID), foreignRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	foreignRequest := request
	foreignRequest.PlanID = foreignPlan.ID
	foreignRequest.ReviewVersion = cliinstall.ReviewVersion(foreignPlan)
	if _, err := (leaving{}).Verify(context.Background(), foreignRequest); !errors.Is(err, setup.ErrLeavingRefused) {
		t.Fatalf("foreign-plan verify error = %v, want %v", err, setup.ErrLeavingRefused)
	}
	if _, err := os.Stat(foreignFile); err != nil {
		t.Fatalf("foreign plan verify touched its path: %v", err)
	}
}

func hasLeavingItem(items []setup.LeavingItem, needle string) bool {
	for _, item := range items {
		if strings.Contains(strings.ToLower(item.Label), strings.ToLower(needle)) {
			return true
		}
	}
	return false
}
