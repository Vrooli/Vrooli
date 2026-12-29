package cliinstall

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/cli-core/cliutil"
	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/artifactledger"
	"github.com/vrooli/vrooli/internal/buildinfo"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

// Installed binary sidecars share the binary's install lock subject so removal
// excludes the installer. Directory and ordinary file locks stay in the state
// lock namespace, never beside the target.
func TestRemovalLockSubjectUsesInstalledBinaryOwnerForSidecars(t *testing.T) {
	home := t.TempDir()
	installDir := filepath.Join(home, ".vrooli", "bin")
	binary := filepath.Join(installDir, "demo")
	remover := fileRemover{home: home}

	sidecars := []string{
		installedBuildMetadataPath(binary),
		installedManifestPath(binary),
		cliutil.FreshnessManifestPath(binary),
		binary + publicbundle.SidecarSuffix,
	}
	for _, sidecar := range sidecars {
		subject, err := remover.removalLockSubject(InstallEntry{
			Scope: ScopeRuntime, Kind: EntryFile, Path: sidecar, Prefix: installDir,
		})
		if err != nil {
			t.Fatalf("removalLockSubject(%s): %v", sidecar, err)
		}
		if subject != binary {
			t.Fatalf("sidecar %s lock subject = %q, want owning binary %q", sidecar, subject, binary)
		}
	}

	recordPath, err := InstallRecordPath(home)
	if err != nil {
		t.Fatal(err)
	}
	stateLocks := filepath.Join(filepath.Dir(recordPath), "locks", "uninstall")
	cases := []InstallEntry{
		{Scope: ScopeRuntime, Kind: EntryDirectory, Path: filepath.Join(home, ".vrooli", "src", "digest"), Prefix: filepath.Join(home, ".vrooli", "src")},
		{Scope: ScopeRuntime, Kind: EntryFile, Path: filepath.Join(home, ".vrooli", "evidence", "receipt.json"), Prefix: filepath.Join(home, ".vrooli", "evidence")},
	}
	for _, entry := range cases {
		subject, err := remover.removalLockSubject(entry)
		if err != nil {
			t.Fatalf("removalLockSubject(%s): %v", entry.Path, err)
		}
		if filepath.Dir(subject) != stateLocks {
			t.Fatalf("entry %s lock subject = %q, want under %q", entry.Path, subject, stateLocks)
		}
		if strings.HasPrefix(subject, entry.Prefix) {
			t.Fatalf("entry %s lock subject %q left lock state inside target prefix %q", entry.Path, subject, entry.Prefix)
		}
	}
}

// While an installer holds the binary's install lock, direct sidecar removal
// must wait rather than unlink a sidecar that the installer is refreshing.
// This observes lock exclusion only; approved-apply fingerprint refusal is
// covered separately below so a direct remover call is not conflated with an
// authorized plan.
func TestSidecarRemovalWaitsForInstallerLock(t *testing.T) {
	home := t.TempDir()
	installDir := filepath.Join(home, ".vrooli", "bin")
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(installDir, "demo")
	sidecar := installedBuildMetadataPath(binary)
	if err := os.WriteFile(binary, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sidecar, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}

	release, err := buildinfo.AcquireBinaryInstallLock(binary)
	if err != nil {
		t.Fatalf("acquire installer lock: %v", err)
	}
	started := make(chan struct{})
	removed := make(chan error, 1)
	go func() {
		close(started)
		removed <- NewFileRemover(home).Remove(InstallEntry{
			Scope: ScopeRuntime, Kind: EntryFile, Path: sidecar, Prefix: installDir,
		})
	}()
	<-started

	select {
	case err := <-removed:
		release()
		t.Fatalf("sidecar removal completed while installer held %s.lock: %v", binary, err)
	case <-time.After(150 * time.Millisecond):
	}

	// The installer publishes the refreshed sidecar while it still owns the lock.
	if err := os.WriteFile(sidecar, []byte("refreshed"), 0o600); err != nil {
		release()
		t.Fatal(err)
	}
	if got, err := os.ReadFile(sidecar); err != nil || string(got) != "refreshed" {
		release()
		t.Fatalf("refreshed sidecar = %q, %v", got, err)
	}
	release()

	select {
	case err := <-removed:
		if err != nil {
			t.Fatalf("sidecar removal after installer release: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("sidecar removal did not proceed after installer released the lock")
	}
}

// A reviewed plan must re-check its exact frozen fingerprint under the subject
// lock. A refreshed sidecar that lands while apply waits for the installer lock
// is refused, leaves the refreshed file intact and records an abandoned receipt.
func TestApprovedApplyRefusesSidecarRefreshedWhileInstallerHoldsLock(t *testing.T) {
	fixture := testkitgo.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	t.Setenv("VROOLI_ROOT", fixture.Root)
	home := fixture.Home
	installDir := filepath.Join(home, ".vrooli", "bin")
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(installDir, "demo")
	sidecar := installedBuildMetadataPath(binary)
	if err := os.WriteFile(binary, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sidecar, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RecordInstallEntries(home,
		InstallEntry{Scope: ScopeRuntime, Kind: EntryBinary, Path: binary, Prefix: installDir},
		InstallEntry{Scope: ScopeRuntime, Kind: EntryFile, Path: sidecar, Prefix: installDir},
	); err != nil {
		t.Fatalf("RecordInstallEntries: %v", err)
	}
	service, err := NewManagedUninstaller(fixture.Root, home, NewFileRemover(home))
	if err != nil {
		t.Fatalf("NewManagedUninstaller: %v", err)
	}
	hostname, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	plan, err := service.Plan(UninstallRequest{Mode: UninstallPlanMode, Scope: ScopeRuntime, ConfirmTarget: hostname, KeepData: true})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	request := UninstallRequest{
		Mode: UninstallApplyMode, PlanID: plan.ID, Scope: plan.Scope, ConfirmTarget: hostname,
		KeepData: plan.KeepData, ReviewVersion: ReviewVersion(plan), ExplicitlyApproved: true,
	}

	release, err := buildinfo.AcquireBinaryInstallLock(binary)
	if err != nil {
		t.Fatalf("acquire installer lock: %v", err)
	}
	type applyResult struct {
		receipt RemovalReceipt
		err     error
	}
	done := make(chan applyResult, 1)
	go func() {
		receipt, err := service.ApplyApproved(request)
		done <- applyResult{receipt: receipt, err: err}
	}()

	// Wait until apply passed pre-verification and persisted its attempt; it is
	// now waiting for the installer's binary lock.
	deadline := time.Now().Add(5 * time.Second)
	for {
		if incomplete, found, err := service.IncompletePlan(); err == nil && found && incomplete.ID == plan.ID {
			break
		}
		if time.Now().After(deadline) {
			release()
			t.Fatal("approved apply did not reach the installer lock")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := os.WriteFile(sidecar, []byte("refreshed"), 0o600); err != nil {
		release()
		t.Fatal(err)
	}
	release()

	var result applyResult
	select {
	case result = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("approved apply did not return after installer released the lock")
	}
	if result.err == nil {
		t.Fatal("approved apply deleted a sidecar refreshed while waiting for the lock")
	}
	if got := safetyCode(t, result.err); got != "plan_stale" {
		t.Fatalf("safety code = %q, want plan_stale: %v", got, result.err)
	}
	if data, err := os.ReadFile(sidecar); err != nil || string(data) != "refreshed" {
		t.Fatalf("refreshed sidecar = %q, %v; want it preserved", data, err)
	}
	if len(result.receipt.Removed) != 1 || result.receipt.Removed[0].Path != binary {
		t.Fatalf("receipt removed = %#v, want only %s", result.receipt.Removed, binary)
	}

	ledger, err := artifactledger.New(home)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(ledger.Dir())
	if err != nil {
		t.Fatal(err)
	}
	sawAbandoned := false
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".jsonl") {
			continue
		}
		raw, readErr := os.ReadFile(filepath.Join(ledger.Dir(), entry.Name()))
		if readErr == nil && strings.Contains(string(raw), `"outcome":"abandoned"`) && strings.Contains(string(raw), sidecar) {
			sawAbandoned = true
		}
	}
	if !sawAbandoned {
		t.Fatal("refused removal did not leave an abandoned receipt for the sidecar")
	}
}

func overlappingInstallRootFixture(t *testing.T) (managing, string, string, string, string) {
	t.Helper()
	fixture := testkitgo.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	t.Setenv("VROOLI_ROOT", fixture.Root)
	root := filepath.Join(fixture.Home, ".vrooli", "bin")
	child := filepath.Join(root, "demo")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(child, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := RecordInstallEntries(fixture.Home,
		InstallEntry{Scope: ScopeRuntime, Kind: EntryDirectory, Path: root, Prefix: filepath.Join(fixture.Home, ".vrooli")},
		InstallEntry{Scope: ScopeRuntime, Kind: EntryFile, Path: child, Prefix: root},
	); err != nil {
		t.Fatalf("RecordInstallEntries: %v", err)
	}
	service, err := NewManagedUninstaller(fixture.Root, fixture.Home, NewFileRemover(fixture.Home))
	if err != nil {
		t.Fatalf("NewManagedUninstaller: %v", err)
	}
	hostname, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	return service, fixture.Home, hostname, root, child
}

func TestApprovedApplyRemovesOverlappingInstallRootChildrenWithoutFalseStale(t *testing.T) {
	service, _, hostname, root, child := overlappingInstallRootFixture(t)
	plan, err := service.Plan(UninstallRequest{Mode: UninstallPlanMode, Scope: ScopeRuntime, ConfirmTarget: hostname, KeepData: true})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if len(plan.Disk) != 2 {
		t.Fatalf("plan disk = %#v, want snapshots for install root and child", plan.Disk)
	}
	childSnapshot, _ := frozenDiskSnapshotForPath(plan, child)
	parentSnapshot, _ := frozenDiskSnapshotForPath(plan, root)
	if strings.HasPrefix(childSnapshot.Fingerprint, disjointFingerprintPrefix) {
		t.Fatalf("child fingerprint unexpectedly disjoint-encoded: %q", childSnapshot.Fingerprint)
	}
	if !strings.HasPrefix(parentSnapshot.Fingerprint, disjointFingerprintPrefix) {
		t.Fatalf("affected ancestor fingerprint = %q, want %q prefix", parentSnapshot.Fingerprint, disjointFingerprintPrefix)
	}
	if got, want := disjointVerificationExclusions(plan, root), []string{child}; len(got) != 1 || got[0] != want[0] {
		t.Fatalf("parent exclusions = %#v, want only exact child %q", got, child)
	}
	request := UninstallRequest{
		Mode: UninstallApplyMode, PlanID: plan.ID, Scope: plan.Scope, ConfirmTarget: hostname,
		KeepData: plan.KeepData, ReviewVersion: ReviewVersion(plan), ExplicitlyApproved: true,
	}
	receipt, err := service.ApplyApproved(request)
	if err != nil {
		t.Fatalf("ApplyApproved: %v", err)
	}
	if len(receipt.Removed) != 2 {
		t.Fatalf("receipt removed = %#v, want child and install root", receipt.Removed)
	}
	for _, path := range []string{child, root} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("%s still exists: %v", path, err)
		}
	}
}

func TestApprovedApplyResumesOverlappingInstallRootAfterChildRemoved(t *testing.T) {
	service, _, hostname, root, child := overlappingInstallRootFixture(t)
	plan, err := service.Plan(UninstallRequest{Mode: UninstallPlanMode, Scope: ScopeRuntime, ConfirmTarget: hostname, KeepData: true})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	// Simulate an interrupted attempt: the child disappearance landed on disk
	// before the progress record did.
	plan.Attempts = []RemovalAttempt{{StartedAt: "2026-12-29T00:00:00Z", Applied: []RemovalReceiptEntry{}}}
	if err := os.Remove(child); err != nil {
		t.Fatal(err)
	}
	if err := service.(*uninstallService).writeUninstallPlan(plan); err != nil {
		t.Fatal(err)
	}
	request := UninstallRequest{
		Mode: UninstallApplyMode, PlanID: plan.ID, Scope: plan.Scope, ConfirmTarget: hostname,
		KeepData: plan.KeepData, ReviewVersion: ReviewVersion(plan), ExplicitlyApproved: true,
	}
	receipt, err := service.ApplyApproved(request)
	if err != nil {
		t.Fatalf("resumed ApplyApproved: %v", err)
	}
	if len(receipt.Removed) != 2 {
		t.Fatalf("resumed receipt removed = %#v, want recorded child and install root", receipt.Removed)
	}
	if _, err := os.Lstat(root); !os.IsNotExist(err) {
		t.Fatalf("install root still exists after resume: %v", err)
	}
}

// A switched file or unplanned sibling in the remaining parent after an
// approved child removal must survive and refuse the ancestor deletion.
func TestApprovedApplyRefusesChangedRemainingParentAfterPartialChildRemoval(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(t *testing.T, root string) string
	}{
		{
			name: "switched-file",
			mutate: func(t *testing.T, root string) string {
				t.Helper()
				remaining := filepath.Join(root, "remaining.txt")
				if err := os.WriteFile(remaining, []byte("SWITCH"), 0o644); err != nil {
					t.Fatal(err)
				}
				return remaining
			},
		},
		{
			name: "unplanned-sibling",
			mutate: func(t *testing.T, root string) string {
				t.Helper()
				added := filepath.Join(root, "unexpected.txt")
				if err := os.WriteFile(added, []byte("new sibling"), 0o644); err != nil {
					t.Fatal(err)
				}
				return added
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service, home, hostname, root, child := overlappingInstallRootFixture(t)
			remaining := filepath.Join(root, "remaining.txt")
			if err := os.WriteFile(remaining, []byte("stable"), 0o644); err != nil {
				t.Fatal(err)
			}
			plan, err := service.Plan(UninstallRequest{Mode: UninstallPlanMode, Scope: ScopeRuntime, ConfirmTarget: hostname, KeepData: true})
			if err != nil {
				t.Fatalf("Plan: %v", err)
			}
			request := UninstallRequest{
				Mode: UninstallApplyMode, PlanID: plan.ID, Scope: plan.Scope, ConfirmTarget: hostname,
				KeepData: plan.KeepData, ReviewVersion: ReviewVersion(plan), ExplicitlyApproved: true,
			}
			concrete := service.(*uninstallService)
			realRemover := NewFileRemover(home)
			concrete.remover = failPathVerifiedRemover{delegate: realRemover, failPath: root}
			if _, err := service.ApplyApproved(request); err == nil {
				t.Fatal("partial apply unexpectedly succeeded")
			}
			if _, err := os.Lstat(child); !os.IsNotExist(err) {
				t.Fatalf("approved child did not disappear in partial apply: %v", err)
			}
			if _, err := os.Lstat(root); err != nil {
				t.Fatalf("install root disappeared during partial apply: %v", err)
			}

			survivor := tc.mutate(t, root)
			concrete.remover = realRemover
			if _, err := service.ApplyApproved(request); err == nil {
				t.Fatal("retry deleted a changed remaining parent")
			} else if got := safetyCode(t, err); got != "plan_stale" {
				t.Fatalf("retry safety code = %q, want plan_stale: %v", got, err)
			}
			if _, err := os.Lstat(root); err != nil {
				t.Fatalf("changed install root did not survive: %v", err)
			}
			if _, err := os.Lstat(survivor); err != nil {
				t.Fatalf("changed sibling %s did not survive: %v", survivor, err)
			}
		})
	}
}

// A historical aggregate ancestor fingerprint cannot be checked once an
// approved child disappears; it must refuse stale rather than accept drift.
func TestApprovedApplyRefusesHistoricalAggregateAfterPartialRemoval(t *testing.T) {
	service, home, hostname, root, child := overlappingInstallRootFixture(t)
	plan, err := service.Plan(UninstallRequest{Mode: UninstallPlanMode, Scope: ScopeRuntime, ConfirmTarget: hostname, KeepData: true})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	legacyFingerprint, exists, err := snapshotPath(root)
	if err != nil || !exists {
		t.Fatalf("legacy aggregate snapshot: %q %v %v", legacyFingerprint, exists, err)
	}
	for i := range plan.Disk {
		if filepath.Clean(plan.Disk[i].Path) == filepath.Clean(root) {
			plan.Disk[i].Fingerprint = legacyFingerprint
		}
	}
	if err := service.(*uninstallService).writeUninstallPlan(plan); err != nil {
		t.Fatal(err)
	}
	request := UninstallRequest{
		Mode: UninstallApplyMode, PlanID: plan.ID, Scope: plan.Scope, ConfirmTarget: hostname,
		KeepData: plan.KeepData, ReviewVersion: ReviewVersion(plan), ExplicitlyApproved: true,
	}
	if _, err := service.ApplyApproved(request); err == nil {
		t.Fatal("historical aggregate plan accepted after child removal")
	} else if got := safetyCode(t, err); got != "plan_stale" {
		t.Fatalf("safety code = %q, want plan_stale: %v", got, err)
	}
	if _, err := os.Lstat(child); !os.IsNotExist(err) {
		t.Fatalf("approved child was not removed before ancestor refusal: %v", err)
	}
	if _, err := os.Lstat(root); err != nil {
		t.Fatalf("ancestor with uncheckable aggregate did not survive: %v", err)
	}
	if _, err := os.Lstat(home); err != nil {
		t.Fatalf("home disappeared: %v", err)
	}
}

// Volatile subtrees are never excluded from a disjoint parent digest.
func TestDisjointParentSnapshotNeverExcludesVolatileSubtree(t *testing.T) {
	service, _, hostname, root, child := overlappingInstallRootFixture(t)
	volatile := filepath.Join(root, "live-state")
	if err := os.MkdirAll(volatile, 0o755); err != nil {
		t.Fatal(err)
	}
	volatileFile := filepath.Join(volatile, "heartbeat")
	if err := os.WriteFile(volatileFile, []byte("before"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RecordInstallEntries(filepath.Dir(filepath.Dir(root)), InstallEntry{
		Scope: ScopeAgent, Kind: EntryDirectory, Path: volatile, Prefix: root, Volatile: true,
	}); err != nil {
		t.Fatalf("RecordInstallEntries: %v", err)
	}
	plan, err := service.Plan(UninstallRequest{Mode: UninstallPlanMode, Scope: ScopeAll, ConfirmTarget: hostname, KeepData: true})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if got := disjointVerificationExclusions(plan, root); len(got) != 1 || got[0] != child {
		t.Fatalf("parent exclusions = %#v, want only exact child %q", got, child)
	}
	for _, snapshot := range plan.Disk {
		if filepath.Clean(snapshot.Path) == filepath.Clean(volatile) {
			t.Fatalf("volatile subtree was snapshotted: %#v", plan.Disk)
		}
	}
	if err := os.WriteFile(volatileFile, []byte("after!"), 0o600); err != nil {
		t.Fatal(err)
	}
	request := UninstallRequest{
		Mode: UninstallApplyMode, PlanID: plan.ID, Scope: plan.Scope, ConfirmTarget: hostname,
		KeepData: plan.KeepData, ReviewVersion: ReviewVersion(plan), ExplicitlyApproved: true,
	}
	if _, err := service.ApplyApproved(request); err == nil {
		t.Fatal("volatile subtree change was excluded from parent verification")
	} else if got := safetyCode(t, err); got != "plan_stale" {
		t.Fatalf("safety code = %q, want plan_stale: %v", got, err)
	}
	if data, err := os.ReadFile(volatileFile); err != nil || string(data) != "after!" {
		t.Fatalf("volatile change = %q, %v; want preserved", data, err)
	}
}

// A fake remover returning fs.ErrNotExist while the target still exists must
// not be recorded as an idempotent effect.
func TestApprovedApplyDoesNotCountErrNotExistWhileTargetExists(t *testing.T) {
	fixture := testkitgo.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	t.Setenv("VROOLI_ROOT", fixture.Root)
	home := fixture.Home
	path := filepath.Join(home, "owned", "tool.txt")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("present"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RecordInstallEntries(home, InstallEntry{Scope: ScopeRuntime, Kind: EntryFile, Path: path, Prefix: filepath.Dir(path)}); err != nil {
		t.Fatalf("RecordInstallEntries: %v", err)
	}
	service, err := NewManagedUninstaller(fixture.Root, home, errNotExistRemover{})
	if err != nil {
		t.Fatal(err)
	}
	hostname, _ := os.Hostname()
	plan, err := service.Plan(UninstallRequest{Mode: UninstallPlanMode, Scope: ScopeRuntime, ConfirmTarget: hostname, KeepData: true})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	concrete := service.(*uninstallService)
	plan.Attempts = []RemovalAttempt{{StartedAt: "2026-12-29T00:00:00Z", Applied: []RemovalReceiptEntry{}}}
	if err := concrete.writeUninstallPlan(plan); err != nil {
		t.Fatal(err)
	}
	request := UninstallRequest{
		Mode: UninstallApplyMode, PlanID: plan.ID, Scope: plan.Scope, ConfirmTarget: hostname,
		KeepData: plan.KeepData, ReviewVersion: ReviewVersion(plan), ExplicitlyApproved: true,
	}
	if _, err := service.ApplyApproved(request); err == nil || !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("ApplyApproved err = %v, want fs.ErrNotExist refusal", err)
	}
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("existing target disappeared: %v", err)
	}
	incomplete, found, err := service.IncompletePlan()
	if err != nil || !found || len(incomplete.Applied) != 0 {
		t.Fatalf("incomplete plan = %#v found=%v err=%v, want no applied effect", incomplete, found, err)
	}
}

// Interrupted apply stays idempotent for recorded progress while a new file
// recreated on a previously applied path survives and remains visible to Verify.
func TestApprovedApplyPreservesRecreatedFileOnPreviouslyAppliedPath(t *testing.T) {
	fixture := testkitgo.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	t.Setenv("VROOLI_ROOT", fixture.Root)
	home := fixture.Home
	dir := filepath.Join(home, "owned")
	first := filepath.Join(dir, "one.txt")
	second := filepath.Join(dir, "two.txt")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{first, second} {
		if err := os.WriteFile(path, []byte("owned"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := RecordInstallEntries(home, InstallEntry{Scope: ScopeRuntime, Kind: EntryFile, Path: path, Prefix: dir}); err != nil {
			t.Fatalf("RecordInstallEntries(%s): %v", path, err)
		}
	}
	service, err := NewManagedUninstaller(fixture.Root, home, NewFileRemover(home))
	if err != nil {
		t.Fatal(err)
	}
	hostname, _ := os.Hostname()
	plan, err := service.Plan(UninstallRequest{Mode: UninstallPlanMode, Scope: ScopeRuntime, ConfirmTarget: hostname, KeepData: true})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	request := UninstallRequest{
		Mode: UninstallApplyMode, PlanID: plan.ID, Scope: plan.Scope, ConfirmTarget: hostname,
		KeepData: plan.KeepData, ReviewVersion: ReviewVersion(plan), ExplicitlyApproved: true,
	}
	concrete := service.(*uninstallService)
	realRemover := NewFileRemover(home)
	concrete.remover = failPathVerifiedRemover{delegate: realRemover, failPath: second}
	if _, err := service.ApplyApproved(request); err == nil {
		t.Fatal("partial apply unexpectedly succeeded")
	}
	if _, err := os.Lstat(first); !os.IsNotExist(err) {
		t.Fatalf("first file was not removed before failure: %v", err)
	}
	if err := os.WriteFile(first, []byte("recreated"), 0o600); err != nil {
		t.Fatal(err)
	}
	concrete.remover = realRemover
	receipt, err := service.ApplyApproved(request)
	if err != nil {
		t.Fatalf("retry ApplyApproved: %v", err)
	}
	if len(receipt.Removed) != 2 {
		t.Fatalf("retry receipt removed = %#v, want both recorded effects", receipt.Removed)
	}
	if data, err := os.ReadFile(first); err != nil || string(data) != "recreated" {
		t.Fatalf("recreated file = %q, %v; want preserved", data, err)
	}
	if _, err := os.Lstat(second); !os.IsNotExist(err) {
		t.Fatalf("second file still exists after retry: %v", err)
	}
	verification, err := service.Verify(UninstallRequest{
		Mode: UninstallVerifyMode, PlanID: plan.ID, ConfirmTarget: hostname, Scope: ScopeRuntime, ReviewVersion: ReviewVersion(plan),
	})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if verification.Complete || len(verification.Remaining) != 1 || verification.Remaining[0].Path != first {
		t.Fatalf("verification = %#v, want recreated path remaining", verification)
	}
}

// Fake recorders that do not implement the optional verified extension still
// run the frozen predicate before their Remove call, and deeper directory
// entries run before their ancestors.
func TestApplyOrderingRemovesNestedDirectoriesBeforeAncestor(t *testing.T) {
	fixture := testkitgo.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	t.Setenv("VROOLI_ROOT", fixture.Root)
	home := fixture.Home
	root := filepath.Join(home, ".vrooli", "tree")
	nested := filepath.Join(root, "nested")
	leaf := filepath.Join(nested, "leaf.txt")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(leaf, []byte("leaf"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RecordInstallEntries(home,
		InstallEntry{Scope: ScopeRuntime, Kind: EntryDirectory, Path: root, Prefix: filepath.Join(home, ".vrooli")},
		InstallEntry{Scope: ScopeRuntime, Kind: EntryDirectory, Path: nested, Prefix: root},
		InstallEntry{Scope: ScopeRuntime, Kind: EntryFile, Path: leaf, Prefix: nested},
	); err != nil {
		t.Fatalf("RecordInstallEntries: %v", err)
	}
	service, err := NewManagedUninstaller(fixture.Root, home, NewFileRemover(home))
	if err != nil {
		t.Fatal(err)
	}
	hostname, _ := os.Hostname()
	plan, err := service.Plan(UninstallRequest{Mode: UninstallPlanMode, Scope: ScopeRuntime, ConfirmTarget: hostname, KeepData: true})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	positions := map[string]int{}
	for i, entry := range plan.Remove {
		positions[filepath.Clean(entry.Path)] = i
	}
	if !(positions[filepath.Clean(leaf)] < positions[filepath.Clean(nested)] && positions[filepath.Clean(nested)] < positions[filepath.Clean(root)]) {
		t.Fatalf("removal order = %#v, want leaf, nested, root", plan.Remove)
	}
	receipt, err := service.ApplyApproved(UninstallRequest{
		Mode: UninstallApplyMode, PlanID: plan.ID, Scope: plan.Scope, ConfirmTarget: hostname,
		KeepData: plan.KeepData, ReviewVersion: ReviewVersion(plan), ExplicitlyApproved: true,
	})
	if err != nil {
		t.Fatalf("ApplyApproved: %v", err)
	}
	if len(receipt.Removed) != 3 {
		t.Fatalf("receipt removed = %#v, want leaf, nested, root", receipt.Removed)
	}
	if _, err := os.Lstat(root); !os.IsNotExist(err) {
		t.Fatalf("root still exists: %v", err)
	}
}

type failPathVerifiedRemover struct {
	delegate Remover
	failPath string
}

func (r failPathVerifiedRemover) Remove(entry InstallEntry) error {
	if filepath.Clean(entry.Path) == filepath.Clean(r.failPath) {
		return errors.New("simulated interrupted stop")
	}
	return r.delegate.Remove(entry)
}

func (r failPathVerifiedRemover) RemoveVerified(entry InstallEntry, verify func() error) error {
	if filepath.Clean(entry.Path) == filepath.Clean(r.failPath) {
		return errors.New("simulated interrupted stop")
	}
	if verifier, ok := r.delegate.(verifiedRemover); ok {
		return verifier.RemoveVerified(entry, verify)
	}
	if verify != nil {
		if err := verify(); err != nil {
			return err
		}
	}
	return r.delegate.Remove(entry)
}

type errNotExistRemover struct{}

func (errNotExistRemover) Remove(InstallEntry) error { return fs.ErrNotExist }

// Each separately snapshotted child is verified independently; a switched child
// refuses before the ancestor deletion even though the parent's disjoint digest
// excludes that child subtree.
func TestApprovedApplyRefusesChangedOverlappingChildBeforeAncestor(t *testing.T) {
	service, _, hostname, root, child := overlappingInstallRootFixture(t)
	plan, err := service.Plan(UninstallRequest{Mode: UninstallPlanMode, Scope: ScopeRuntime, ConfirmTarget: hostname, KeepData: true})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if err := os.WriteFile(child, []byte("switch"), 0o755); err != nil {
		t.Fatal(err)
	}
	request := UninstallRequest{
		Mode: UninstallApplyMode, PlanID: plan.ID, Scope: plan.Scope, ConfirmTarget: hostname,
		KeepData: plan.KeepData, ReviewVersion: ReviewVersion(plan), ExplicitlyApproved: true,
	}
	if _, err := service.ApplyApproved(request); err == nil {
		t.Fatal("changed overlapping child was accepted")
	} else if got := safetyCode(t, err); got != "plan_stale" {
		t.Fatalf("safety code = %q, want plan_stale: %v", got, err)
	}
	for _, path := range []string{child, root} {
		if _, err := os.Lstat(path); err != nil {
			t.Fatalf("%s did not survive refusal: %v", path, err)
		}
	}
}
