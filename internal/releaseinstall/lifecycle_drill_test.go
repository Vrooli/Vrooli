package releaseinstall

import (
	"archive/tar"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/cliinstall"
)

// lifecycleDrillArchive builds a realistic signed source tree: the existing
// fixture plus the repository contract that the cliinstall removal owner loads
// from the installed source root. Nothing here changes production behavior.
func lifecycleDrillArchive(t *testing.T, f *fixtureRelease) {
	t.Helper()
	repo := t.TempDir()
	testkitgo.WriteRepoContract(t, repo, "scenarios")
	entries := []tarFixtureEntry{
		{name: "Vrooli/source-marker", body: "source revision one\n", mode: 0o644},
	}
	err := filepath.WalkDir(repo, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(repo, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		name := "Vrooli/" + filepath.ToSlash(rel)
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			entries = append(entries, tarFixtureEntry{name: name, mode: 0o755, typeflag: tar.TypeDir})
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		mode := int64(0o644)
		if info.Mode()&0o111 != 0 {
			mode = 0o755
		}
		entries = append(entries, tarFixtureEntry{name: name, body: string(raw), mode: mode})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(f.dir, SourceAsset)
	writeSourceArchive(t, archive, entries)
	digest, err := fileSHA256(archive)
	if err != nil {
		t.Fatal(err)
	}
	f.sourceDigest = digest
}

func lifecycleDrillFixture(t *testing.T) (*fixtureRelease, []byte) {
	t.Helper()
	f := newFixtureRelease(t)
	lifecycleDrillArchive(t, f)
	f.addReleaseInfo(t, ReleaseInfo{
		Version:  "v1.2.3",
		Revision: strings.Repeat("b", 40),
		Targets:  []string{runtime.GOOS + "/" + runtime.GOARCH},
	})
	anchor, err := os.ReadFile(f.publicKeyPath)
	if err != nil {
		t.Fatal(err)
	}
	return f, anchor
}

func lifecycleDrillHasPath(entries []cliinstall.InstallEntry, path string) bool {
	clean := filepath.Clean(path)
	for _, entry := range entries {
		if filepath.Clean(entry.Path) == clean {
			return true
		}
	}
	return false
}

// TestFullSetupLifecycleDrillLinux drives the real releaseinstall owner and the
// real cliinstall managed uninstaller (including its native on-disk remover)
// over one throwaway signed release fixture in t.TempDir(). It changes no host
// state, registers no service, performs no reboot and contacts no network.
func TestFullSetupLifecycleDrillLinux(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the lifecycle drill is qualified on Linux with real file permissions and the fixture shell CLI")
	}
	ctx := t.Context()
	f, anchor := lifecycleDrillFixture(t)
	home := t.TempDir()
	recordPath := filepath.Join(t.TempDir(), "setup.record")
	t.Setenv("VROOLI_SETUP_RECORD", recordPath)
	lookPath := fullSetupLookPath()
	req := FullSetupRequest{
		Source:      FullSetupSource{ID: "signed", Files: f.dir},
		Version:     "v1.2.3",
		Revision:    strings.Repeat("b", 40),
		Publisher:   publisherFingerprint(anchor),
		Profile:     "development",
		Home:        home,
		RunSetup:    true,
		NoResources: false,
	}

	// 1. Review: read-only, exact signed identity, explicit approval boundaries.
	beforePath := os.Getenv("PATH")
	plan, prepared, err := reviewPreparedFullSetup(ctx, req, anchor, lookPath)
	if err != nil {
		t.Fatalf("review: %v", err)
	}
	prepared.close()
	if !plan.Supported || plan.State != "fresh" || len(plan.Blockers) != 0 || plan.ReviewSHA256 == "" {
		t.Fatalf("plan = %+v", plan)
	}
	if plan.Location.InstallDir != filepath.Join(home, ".vrooli", "bin") ||
		plan.Location.SourceDir != repocontract.SourceRootInCache(home, f.sourceDigest) ||
		!plan.Location.SourceIsCache {
		t.Fatalf("plan location = %+v", plan.Location)
	}
	if plan.Removal.Owner != "cliinstall ownership ledger and CLI uninstall" || !plan.Removal.SeparateApproval || !plan.Removal.KeepsAppData {
		t.Fatalf("plan removal = %+v", plan.Removal)
	}
	for _, boundary := range plan.ApprovalBoundaries {
		if boundary.Included || !boundary.RequiresSeparateApproval {
			t.Fatalf("approval boundary was included = %+v", boundary)
		}
	}
	for _, name := range []string{plan.Location.InstallDir, plan.Location.SourceDir, ReceiptPath(home)} {
		if _, err := os.Lstat(name); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("review changed %s: %v", name, err)
		}
	}
	if entries, err := os.ReadDir(home); err != nil || len(entries) != 0 {
		t.Fatalf("review wrote account home entries=%d err=%v", len(entries), err)
	}

	// 2. Authorization recheck: a stale or unauthorized confirmation runs
	// nothing, and the reviewed plan is still reproducible before approval.
	if _, err := confirmFullSetup(ctx, req, strings.Repeat("0", 64), anchor, lookPath); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("stale confirmation error = %v", err)
	}
	if _, err := confirmFullSetup(ctx, req, "", anchor, lookPath); err == nil || !strings.Contains(err.Error(), "reviewed full setup digest") {
		t.Fatalf("missing approval error = %v", err)
	}
	if _, err := os.Lstat(recordPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale confirmation ran setup: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(plan.Location.InstallDir, "vrooli")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale confirmation installed CLI: %v", err)
	}
	if _, err := os.Lstat(fullSetupPendingPath(home)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale confirmation left pending state: %v", err)
	}
	recheckedPlan, recheckedPrepared, err := reviewPreparedFullSetup(ctx, req, anchor, lookPath)
	if err != nil {
		t.Fatal(err)
	}
	recheckedPrepared.close()
	if recheckedPlan.ReviewSHA256 != plan.ReviewSHA256 || recheckedPlan.State != "fresh" {
		t.Fatalf("rechecked plan changed before approval: %+v vs %+v", recheckedPlan, plan)
	}

	// 3. Install and verify through the real installer/setup path.
	outcome, err := confirmFullSetup(ctx, req, plan.ReviewSHA256, anchor, lookPath)
	if err != nil {
		t.Fatalf("confirm: %v", err)
	}
	if !outcome.Complete || !outcome.SetupRan || outcome.SetupExitCode != 0 || !outcome.Verification.Ready || !outcome.Verification.FullHost {
		t.Fatalf("outcome = %+v", outcome)
	}
	if !outcome.Verification.Removal.Compatible || len(outcome.Verification.Removal.MissingOwnership) != 0 {
		t.Fatalf("removal readiness = %+v", outcome.Verification.Removal)
	}
	if _, err := os.Stat(recordPath); err != nil {
		t.Fatalf("setup did not run through the installed fixture CLI: %v", err)
	}
	if _, err := os.Lstat(fullSetupPendingPath(home)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pending record left after confirm: %v", err)
	}
	contractRoot := repocontract.SourceRootInCache(home, f.sourceDigest)
	if _, err := os.Stat(filepath.Join(contractRoot, ".vrooli", "repo-contract.json")); err != nil {
		t.Fatalf("installed source lacks repo contract for removal owner: %v", err)
	}

	// 4. Reload/reboot observation: build every owner client again from disk
	// with no process-local state. The installation remains ready and removal
	// managed, and no service/reboot/PATH effect was recorded.
	reloaded, err := verifyFullSetupWithAnchor(ctx, home, lookPath, anchor, false)
	if err != nil || reloaded.State != "ready" || !reloaded.Ready || !reloaded.FullHost {
		t.Fatalf("reloaded readiness = %+v, %v", reloaded, err)
	}
	identity, err := identifyFullSetupInstallationWithAnchor(ctx, home, anchor)
	if err != nil {
		t.Fatalf("identity after reload: %v", err)
	}
	if !identity.Present || !identity.Verified || !identity.Managed || !identity.RemovalCompatible ||
		identity.RemovalScope != cliinstall.ScopeAll || identity.SourceDigest != f.sourceDigest ||
		identity.State != "installed" && identity.State != "ready" {
		t.Fatalf("identity after reload = %+v", identity)
	}
	if os.Getenv("PATH") != beforePath {
		t.Fatal("full setup changed PATH")
	}
	record, err := cliinstall.LoadInstallRecord(home)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range record.Entries {
		if entry.Kind == cliinstall.EntryService {
			t.Fatalf("full setup registered a native service: %+v", entry)
		}
	}
	if _, err := os.Lstat(fullSetupEvidenceDir(home)); err != nil {
		t.Fatalf("reload lost signed installation evidence: %v", err)
	}

	// 5. Approved frozen removal plan with preservation through the real
	// cliinstall managed owner and its native file remover.
	work := map[string]string{
		filepath.Join(home, ".vrooli", "apps", "notes", "keep.txt"):   "made by the person\n",
		filepath.Join(home, ".vrooli", "data", "records", "keep.txt"): "saved data\n",
		filepath.Join(home, ".vrooli", "secrets.json"):                "{\"kept\":true}\n",
	}
	for path, body := range work {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	desktopShell := filepath.Join(t.TempDir(), "desktop-app", "Vrooli")
	if err := os.MkdirAll(filepath.Dir(desktopShell), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(desktopShell, []byte("desktop shell\n"), 0o700); err != nil {
		t.Fatal(err)
	}

	owner, err := cliinstall.NewManagedUninstaller(contractRoot, home, cliinstall.NewFileRemover(home))
	if err != nil {
		t.Fatalf("NewManagedUninstaller: %v", err)
	}
	hostname, err := os.Hostname()
	if err != nil || strings.TrimSpace(hostname) == "" {
		t.Fatalf("hostname: %q, %v", hostname, err)
	}
	uninstallPlan, err := owner.Plan(cliinstall.UninstallRequest{
		Mode: cliinstall.UninstallPlanMode, Scope: cliinstall.ScopeAll,
		ConfirmTarget: hostname, KeepData: true,
	})
	if err != nil {
		t.Fatalf("removal plan: %v", err)
	}
	for _, installed := range []string{
		outcome.Result.BinaryPath,
		plan.Location.SourceDir,
		fullSetupEvidenceDir(home),
		ReceiptPath(home),
		repocontract.SourceRootPointerPath(home),
	} {
		if !lifecycleDrillHasPath(uninstallPlan.Remove, installed) &&
			!lifecycleDrillHasPath(uninstallPlan.Remove, filepath.Dir(installed)) {
			t.Fatalf("removal plan did not include installed path %s: %+v", installed, uninstallPlan.Remove)
		}
	}
	if len(uninstallPlan.Retained) == 0 {
		t.Fatal("removal plan retained no customer work")
	}
	reviewVersion := owner.ReviewVersion(uninstallPlan)
	applyRequest := cliinstall.UninstallRequest{
		Mode: cliinstall.UninstallApplyMode, PlanID: uninstallPlan.ID, Scope: cliinstall.ScopeAll,
		ConfirmTarget: hostname, KeepData: true, ReviewVersion: reviewVersion, ExplicitlyApproved: true,
	}
	// Missing separate approval and stale review versions are refused before
	// any native remover runs.
	unapproved := applyRequest
	unapproved.ExplicitlyApproved = false
	if _, err := owner.ApplyApproved(unapproved); err == nil {
		t.Fatal("unapproved removal was accepted")
	}
	stale := applyRequest
	stale.ReviewVersion = strings.Repeat("0", 64)
	if _, err := owner.ApplyApproved(stale); err == nil {
		t.Fatal("stale removal approval was accepted")
	}
	if _, err := os.Stat(outcome.Result.BinaryPath); err != nil {
		t.Fatalf("refused removal changed installed CLI: %v", err)
	}
	rechecked, err := owner.Recheck(cliinstall.UninstallRequest{
		Mode: cliinstall.UninstallRecheckMode, PlanID: uninstallPlan.ID,
		ConfirmTarget: hostname, KeepData: true,
	})
	if err != nil {
		t.Fatalf("removal recheck: %v", err)
	}
	if owner.ReviewVersion(rechecked) != reviewVersion {
		t.Fatalf("review version changed on recheck: %q vs %q", owner.ReviewVersion(rechecked), reviewVersion)
	}
	if _, err := os.Stat(outcome.Result.BinaryPath); err != nil {
		t.Fatalf("recheck removed installed CLI: %v", err)
	}
	receipt, err := owner.ApplyApproved(applyRequest)
	if err != nil {
		t.Fatalf("approved removal: %v", err)
	}
	if len(receipt.Removed) == 0 {
		t.Fatalf("removal receipt is empty: %+v", receipt)
	}
	verification, err := owner.Verify(cliinstall.UninstallRequest{
		Mode: cliinstall.UninstallVerifyMode, PlanID: uninstallPlan.ID,
		Scope: cliinstall.ScopeAll, ConfirmTarget: hostname,
		ReviewVersion: reviewVersion, KeepData: true,
	})
	if err != nil {
		t.Fatalf("removal verify: %v", err)
	}
	if !verification.Complete || len(verification.Remaining) != 0 {
		t.Fatalf("removal verification = %+v", verification)
	}
	for _, installed := range []string{outcome.Result.BinaryPath, plan.Location.SourceDir, fullSetupEvidenceDir(home)} {
		if _, err := os.Lstat(installed); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("removed path still exists %s: %v", installed, err)
		}
	}
	for path, body := range work {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != body {
			t.Fatalf("kept work %s = %q, %v", path, got, err)
		}
	}
	if got, err := os.ReadFile(desktopShell); err != nil || string(got) != "desktop shell\n" {
		t.Fatalf("desktop shell changed = %q, %v", got, err)
	}
	afterIdentity, err := identifyFullSetupInstallationWithAnchor(ctx, home, anchor)
	if err != nil {
		t.Fatalf("identity after removal: %v", err)
	}
	afterVerify, err := verifyFullSetupWithAnchor(ctx, home, lookPath, anchor, false)
	if err != nil {
		t.Fatalf("verify after removal: %v", err)
	}
	if afterIdentity.Present || afterIdentity.Managed || afterIdentity.State != "absent" {
		t.Fatalf("identity after removal = %+v readiness=%+v", afterIdentity, afterVerify)
	}
	if entries, err := os.ReadDir(repocontract.SourceCacheRoot(home)); err == nil && len(entries) != 0 {
		t.Fatalf("removal left entries in the source cache: %+v", entries)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("inspect source cache after removal: %v", err)
	}
	if afterVerify.State != "absent" || afterVerify.Ready || afterVerify.FullHost {
		t.Fatalf("verify after removal = %+v", afterVerify)
	}
}
