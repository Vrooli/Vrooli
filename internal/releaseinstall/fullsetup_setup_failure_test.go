package releaseinstall

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/cliinstall"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

func fullSetupCheckOK(readiness FullSetupReadiness, id string) (bool, bool) {
	for _, check := range readiness.Checks {
		if check.ID == id {
			return check.OK, true
		}
	}
	return false, false
}

func TestFullSetupSetupExitFailureIsDurableAndAllowsExactRetry(t *testing.T) {
	ctx := t.Context()
	f, anchor := fullSetupFixture(t)
	home := t.TempDir()
	req := fullSetupRequest(f, anchor, home)
	req.RunSetup = true
	lookPath := fullSetupLookPath()
	setupCalls := 0
	req.RunSetupCommand = func(context.Context, string, []string, []string, io.Reader, io.Writer, io.Writer) (int, error) {
		setupCalls++
		if setupCalls == 1 {
			return 2, nil
		}
		return 0, nil
	}
	plan, prepared, err := reviewPreparedFullSetup(ctx, req, anchor, lookPath)
	if err != nil {
		t.Fatal(err)
	}
	prepared.close()
	outcome, err := confirmFullSetup(ctx, req, plan.ReviewSHA256, anchor, lookPath)
	var setupExit *SetupExitError
	if !errors.As(err, &setupExit) || setupExit.Code != 2 {
		t.Fatalf("setup failure error = %v, want SetupExitError code 2", err)
	}
	if outcome.Complete || !outcome.SetupRan || outcome.SetupExitCode != 2 || !outcome.Result.SetupRan || outcome.Result.SetupExitCode != 2 {
		t.Fatalf("failed outcome = %+v", outcome)
	}
	if outcome.Verification.State != "setup-failed" || outcome.Verification.Ready || outcome.Verification.FullHost {
		t.Fatalf("failed verification = %+v, must not fabricate ready", outcome.Verification)
	}
	if !hasFullSetupBlocker(outcome.Verification.Blockers, "setup-failed") {
		t.Fatalf("failed verification blockers = %+v", outcome.Verification.Blockers)
	}
	if ok, found := fullSetupCheckOK(outcome.Verification, "installation-evidence"); !found || !ok {
		t.Fatalf("failed verification did not record authenticated evidence: %+v", outcome.Verification.Checks)
	}
	if proof, _, proofErr := readFullSetupProof(home, anchor); proofErr != nil || proof == nil || proof.Identity.ManifestSHA256 != plan.Release.ManifestSHA256 {
		t.Fatalf("persisted proof = %+v, %v", proof, proofErr)
	}
	pending, err := readFullSetupPending(home)
	if err != nil || pending == nil || pending.Setup == nil ||
		pending.Setup.Stage != fullSetupSetupStageExit || !pending.Setup.Ran || pending.Setup.ExitCode != 2 {
		t.Fatalf("durable pending = %+v, %v", pending, err)
	}
	record, err := cliinstall.LoadInstallRecord(home)
	if err != nil || !lifecycleDrillHasPath(record.Entries, fullSetupPendingPath(home)) {
		t.Fatalf("pending failure record is not owned for removal: %+v, %v", record.Entries, err)
	}

	reopened, err := verifyFullSetupWithAnchor(ctx, home, lookPath, anchor, false)
	if err != nil || reopened.State != "setup-failed" || reopened.Ready || reopened.FullHost ||
		!hasFullSetupBlocker(reopened.Blockers, "setup-failed") {
		t.Fatalf("reopened readiness = %+v, %v", reopened, err)
	}
	for _, id := range []string{"installation-evidence", "release-identity", "account-binding", "source-tree", "ownership-ledger"} {
		if ok, found := fullSetupCheckOK(reopened, id); !found || !ok {
			t.Fatalf("reopened check %s = %v found=%v: %+v", id, ok, found, reopened.Checks)
		}
	}
	if ok, found := fullSetupCheckOK(reopened, fullSetupOperationCheckID); !found || ok {
		t.Fatalf("reopened operation check = %v found=%v", ok, found)
	}
	if _, ok, runtimeErr := verifiedFullSetupRuntime(ctx, home, plan.Target, anchor); runtimeErr == nil || ok {
		t.Fatalf("setup-failed installation was exposed as verified runtime: ok=%v err=%v", ok, runtimeErr)
	}
	identity, err := identifyFullSetupInstallationWithAnchor(ctx, home, anchor)
	if err != nil {
		t.Fatal(err)
	}
	if !identity.Present || !identity.Verified || !identity.Managed || !identity.RemovalCompatible ||
		identity.State != "setup-failed" || identity.RemovalScope != cliinstall.ScopeAll ||
		identity.SourceDigest != f.sourceDigest || identity.ManifestSHA256 != plan.Release.ManifestSHA256 {
		t.Fatalf("setup-failed identity = %+v", identity)
	}
	encoded, err := json.Marshal(identity)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{home, plan.Location.InstallDir, plan.Location.SourceDir, ReceiptPath(home)} {
		if strings.Contains(string(encoded), forbidden) {
			t.Fatalf("identity leaked %q: %s", forbidden, encoded)
		}
	}

	// Tampered durable state must not stay green or become removable.
	pendingPath := fullSetupPendingPath(home)
	validPending, err := os.ReadFile(pendingPath)
	if err != nil {
		t.Fatal(err)
	}
	invalid := *pending
	invalidSetup := *pending.Setup
	invalidSetup.Stage = "made-up"
	invalid.Setup = &invalidSetup
	rawInvalid, err := json.Marshal(invalid)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pendingPath, rawInvalid, 0o600); err != nil {
		t.Fatal(err)
	}
	tampered, err := verifyFullSetupWithAnchor(ctx, home, lookPath, anchor, false)
	if err != nil || tampered.State != "damaged" || tampered.Ready || tampered.FullHost ||
		!hasFullSetupBlocker(tampered.Blockers, "check-failed:"+fullSetupOperationCheckID) {
		t.Fatalf("tampered pending readiness = %+v, %v", tampered, err)
	}
	tamperedIdentity, err := identifyFullSetupInstallationWithAnchor(ctx, home, anchor)
	if err != nil || tamperedIdentity.Verified || tamperedIdentity.Managed || tamperedIdentity.State != "damaged" {
		t.Fatalf("tampered pending identity = %+v, %v", tamperedIdentity, err)
	}
	mismatched := *pending
	mismatchedSetup := *pending.Setup
	mismatched.Setup = &mismatchedSetup
	mismatched.Version = "v9.9.9"
	rawMismatch, err := json.Marshal(mismatched)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pendingPath, rawMismatch, 0o600); err != nil {
		t.Fatal(err)
	}
	mismatchReadiness, err := verifyFullSetupWithAnchor(ctx, home, lookPath, anchor, false)
	if err != nil || mismatchReadiness.State != "damaged" || mismatchReadiness.Ready || mismatchReadiness.FullHost {
		t.Fatalf("mismatched pending readiness = %+v, %v", mismatchReadiness, err)
	}
	if err := os.WriteFile(pendingPath, validPending, 0o600); err != nil {
		t.Fatal(err)
	}

	_, bridgeName, _ := publicbundle.Paths(plan.Target, false)
	installedBridge := filepath.Join(plan.Location.InstallDir, bridgeName)
	originalBridge, err := os.ReadFile(installedBridge)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(installedBridge, append(append([]byte(nil), originalBridge...), []byte("changed\n")...), 0o755); err != nil {
		t.Fatal(err)
	}
	changed, err := verifyFullSetupWithAnchor(ctx, home, lookPath, anchor, false)
	if err != nil || changed.State != "damaged" || changed.Ready || changed.FullHost ||
		!hasFullSetupBlocker(changed.Blockers, "check-failed:bridge-cli") {
		t.Fatalf("changed file readiness = %+v, %v", changed, err)
	}
	changedIdentity, err := identifyFullSetupInstallationWithAnchor(ctx, home, anchor)
	if err != nil || changedIdentity.Verified || changedIdentity.Managed || changedIdentity.State != "damaged" {
		t.Fatalf("changed file identity = %+v, %v", changedIdentity, err)
	}
	if err := os.WriteFile(installedBridge, originalBridge, 0o755); err != nil {
		t.Fatal(err)
	}

	work := writeTransitionUserWork(t, home)
	b := transitionFixture(t, f, "v1.3.0", transitionRevB, "source revision two\n", "1.18.0")
	reqB := upgradeRequest(req, b, anchor, "v1.3.0", transitionRevB)
	upgrade, err := reviewUpgradePlan(ctx, reqB, anchor, lookPath)
	if err != nil {
		t.Fatal(err)
	}
	if upgrade.State != "blocked" ||
		!hasFullSetupBlocker(upgrade.Blockers, "setup-failed") ||
		!hasFullSetupBlocker(upgrade.Blockers, "full-setup-in-progress") ||
		!hasFullSetupBlocker(upgrade.Blockers, "current-installation-not-ready") {
		t.Fatalf("upgrade plan on setup failure = %+v", upgrade)
	}
	if _, err := confirmFullSetupUpgrade(ctx, reqB, upgrade.ReviewSHA256, anchor, lookPath); err == nil || !strings.Contains(err.Error(), "blocked") {
		t.Fatalf("blocked upgrade confirm error = %v", err)
	}
	if _, err := os.Lstat(fullSetupTransitionPlanPath(home)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("blocked upgrade left a transition marker: %v", err)
	}
	assertTransitionUserWork(t, work)

	retryPlan, retryPrepared, err := reviewPreparedFullSetup(ctx, req, anchor, lookPath)
	if err != nil {
		t.Fatal(err)
	}
	retryPrepared.close()
	if retryPlan.State != "recovering" || retryPlan.ReviewSHA256 != plan.ReviewSHA256 || len(retryPlan.Blockers) != 0 {
		t.Fatalf("exact retry plan = %+v", retryPlan)
	}
	changedPlanReq := req
	changedPlanReq.RunSetup = false
	changedPlan, changedPrepared, err := reviewPreparedFullSetup(ctx, changedPlanReq, anchor, lookPath)
	if err != nil {
		t.Fatal(err)
	}
	changedPrepared.close()
	if changedPlan.State != "blocked" || !hasFullSetupBlocker(changedPlan.Blockers, "different-full-setup-in-progress") {
		t.Fatalf("changed retry plan = %+v", changedPlan)
	}

	retried, err := confirmFullSetup(ctx, req, plan.ReviewSHA256, anchor, lookPath)
	if err != nil || !retried.Complete || !retried.SetupRan || retried.SetupExitCode != 0 ||
		retried.Verification.State != "ready" || !retried.Verification.Ready || !retried.Verification.FullHost {
		t.Fatalf("retry outcome = %+v, err=%v", retried, err)
	}
	if setupCalls != 2 {
		t.Fatalf("setup calls = %d, want 2", setupCalls)
	}
	if _, err := os.Lstat(fullSetupPendingPath(home)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pending record survived successful retry: %v", err)
	}
	assertTransitionUserWork(t, work)
}

func TestFullSetupSetupLaunchFailureKeepsOwnedRemovalReadyLinux(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the real removal fixture is qualified on Linux")
	}
	ctx := t.Context()
	f, anchor := lifecycleDrillFixture(t)
	home := t.TempDir()
	req := fullSetupRequest(f, anchor, home)
	req.RunSetup = true
	req.RunSetupCommand = func(context.Context, string, []string, []string, io.Reader, io.Writer, io.Writer) (int, error) {
		return 0, errors.New("fixture launch failed")
	}
	lookPath := fullSetupLookPath()
	plan, prepared, err := reviewPreparedFullSetup(ctx, req, anchor, lookPath)
	if err != nil {
		t.Fatal(err)
	}
	prepared.close()
	outcome, err := confirmFullSetup(ctx, req, plan.ReviewSHA256, anchor, lookPath)
	var staged *installStageError
	if err == nil || !errors.As(err, &staged) || staged.stage != installStageSetupDispatch {
		t.Fatalf("launch failure error = %v", err)
	}
	if outcome.Complete || outcome.SetupRan || outcome.SetupExitCode != 0 || outcome.Result.SetupRan ||
		outcome.Verification.State != "setup-failed" || outcome.Verification.Ready || outcome.Verification.FullHost {
		t.Fatalf("launch failure outcome = %+v", outcome)
	}
	if !strings.Contains(outcome.Message, "could not be started") || strings.Contains(outcome.Message, "fixture launch failed") {
		t.Fatalf("launch failure message = %q", outcome.Message)
	}
	pending, err := readFullSetupPending(home)
	if err != nil || pending == nil || pending.Setup == nil ||
		pending.Setup.Stage != fullSetupSetupStageDispatch || pending.Setup.Ran || pending.Setup.ExitCode != 0 {
		t.Fatalf("launch failure pending = %+v, %v", pending, err)
	}
	reopened, err := verifyFullSetupWithAnchor(ctx, home, lookPath, anchor, false)
	if err != nil || reopened.State != "setup-failed" || reopened.Ready || reopened.FullHost {
		t.Fatalf("launch failure reopen = %+v, %v", reopened, err)
	}
	identity, err := identifyFullSetupInstallationWithAnchor(ctx, home, anchor)
	if err != nil || !identity.Present || !identity.Verified || !identity.Managed ||
		identity.State != "setup-failed" || !identity.RemovalCompatible {
		t.Fatalf("launch failure identity = %+v, %v", identity, err)
	}

	personal := map[string]string{
		filepath.Join(home, ".vrooli", "apps", "notes", "keep.txt"):   "made by the person\n",
		filepath.Join(home, ".vrooli", "data", "records", "keep.txt"): "saved data\n",
		filepath.Join(home, ".vrooli", "secrets.json"):                "{\"kept\":true}\n",
		filepath.Join(home, "bin", "unrelated.txt"):                   "unrelated file\n",
	}
	for path, body := range personal {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	contractRoot := repocontract.SourceRootInCache(home, f.sourceDigest)
	owner, err := cliinstall.NewManagedUninstaller(contractRoot, home, cliinstall.NewFileRemover(home))
	if err != nil {
		t.Fatal(err)
	}
	hostname, err := os.Hostname()
	if err != nil || strings.TrimSpace(hostname) == "" {
		t.Fatalf("hostname = %q, %v", hostname, err)
	}
	uninstallPlan, err := owner.Plan(cliinstall.UninstallRequest{
		Mode: cliinstall.UninstallPlanMode, Scope: cliinstall.ScopeAll,
		ConfirmTarget: hostname, KeepData: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !FullSetupRemovalPlanMatches(home, uninstallPlan) {
		t.Fatalf("setup-failed removal plan was not recognized: %+v", uninstallPlan)
	}
	if !lifecycleDrillHasPath(uninstallPlan.Remove, fullSetupPendingPath(home)) {
		t.Fatalf("removal plan did not include the owned setup failure record: %+v", uninstallPlan.Remove)
	}
	for _, expected := range []string{outcome.Result.BinaryPath, fullSetupEvidenceDir(home), ReceiptPath(home), repocontract.SourceRootPointerPath(home)} {
		if !lifecycleDrillHasPath(uninstallPlan.Remove, expected) && !lifecycleDrillHasPath(uninstallPlan.Remove, filepath.Dir(expected)) {
			t.Fatalf("removal plan missing %s: %+v", expected, uninstallPlan.Remove)
		}
	}
	for path := range personal {
		if lifecycleDrillHasPath(uninstallPlan.Remove, path) || lifecycleDrillHasPath(uninstallPlan.Remove, filepath.Dir(path)) {
			t.Fatalf("removal plan claimed personal work %s: %+v", path, uninstallPlan.Remove)
		}
	}
	reviewVersion := owner.ReviewVersion(uninstallPlan)
	applyRequest := cliinstall.UninstallRequest{
		Mode: cliinstall.UninstallApplyMode, PlanID: uninstallPlan.ID, Scope: cliinstall.ScopeAll,
		ConfirmTarget: hostname, KeepData: true, ReviewVersion: reviewVersion, ExplicitlyApproved: true,
	}
	unapproved := applyRequest
	unapproved.ExplicitlyApproved = false
	if _, err := owner.ApplyApproved(unapproved); err == nil {
		t.Fatal("unapproved setup-failed removal was accepted")
	}
	stale := applyRequest
	stale.ReviewVersion = strings.Repeat("0", 64)
	if _, err := owner.ApplyApproved(stale); err == nil {
		t.Fatal("stale setup-failed removal was accepted")
	}
	if _, err := os.Stat(outcome.Result.BinaryPath); err != nil {
		t.Fatalf("refused removal changed installed CLI: %v", err)
	}
	if _, err := owner.ApplyApproved(applyRequest); err != nil {
		t.Fatalf("approved setup-failed removal: %v", err)
	}
	verification, err := owner.Verify(cliinstall.UninstallRequest{
		Mode: cliinstall.UninstallVerifyMode, PlanID: uninstallPlan.ID, Scope: cliinstall.ScopeAll,
		ConfirmTarget: hostname, ReviewVersion: reviewVersion, KeepData: true,
	})
	if err != nil || !verification.Complete || len(verification.Remaining) != 0 {
		t.Fatalf("removal verification = %+v, %v", verification, err)
	}
	for path, body := range personal {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != body {
			t.Fatalf("preserved work %s = %q, %v", path, got, err)
		}
	}
	if _, err := os.Lstat(fullSetupPendingPath(home)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("setup failure record survived removal: %v", err)
	}
	afterIdentity, err := identifyFullSetupInstallationWithAnchor(ctx, home, anchor)
	if err != nil || afterIdentity.Present || afterIdentity.Managed || afterIdentity.State != "absent" {
		t.Fatalf("identity after removal = %+v, %v", afterIdentity, err)
	}
}

func TestFullSetupRollbackRefusesSetupFailedCurrentInstallation(t *testing.T) {
	ctx := t.Context()
	f, anchor := fullSetupFixture(t)
	home := t.TempDir()
	req := installTransitionBase(t, f, anchor, home)
	work := writeTransitionUserWork(t, home)
	b := transitionFixture(t, f, "v1.3.0", transitionRevB, "source revision two\n", "1.18.0")
	reqB := upgradeRequest(req, b, anchor, "v1.3.0", transitionRevB)
	upgradePlan, err := reviewUpgradePlan(ctx, reqB, anchor, fullSetupLookPath())
	if err != nil || upgradePlan.State != "ready" {
		t.Fatalf("upgrade plan = %+v, %v", upgradePlan, err)
	}
	upgraded, err := confirmFullSetupUpgrade(ctx, reqB, upgradePlan.ReviewSHA256, anchor, fullSetupLookPath())
	if err != nil || !upgraded.Complete || !upgraded.Verification.Ready {
		t.Fatalf("upgrade outcome = %+v, %v", upgraded, err)
	}
	failReq := reqB
	failReq.RunSetup = true
	failReq.RunSetupCommand = func(context.Context, string, []string, []string, io.Reader, io.Writer, io.Writer) (int, error) {
		return 2, nil
	}
	failPlan, prepared, err := reviewPreparedFullSetup(ctx, failReq, anchor, fullSetupLookPath())
	if err != nil {
		t.Fatal(err)
	}
	prepared.close()
	if failPlan.State != "repairing" || len(failPlan.Blockers) != 0 {
		t.Fatalf("same-release confirm plan = %+v", failPlan)
	}
	failed, err := confirmFullSetup(ctx, failReq, failPlan.ReviewSHA256, anchor, fullSetupLookPath())
	var setupExit *SetupExitError
	if !errors.As(err, &setupExit) || setupExit.Code != 2 || failed.Verification.State != "setup-failed" ||
		failed.Verification.Ready || failed.Verification.FullHost {
		t.Fatalf("setup failure after upgrade = %+v, %v", failed, err)
	}
	rollback, err := reviewRollbackPlan(ctx, home, anchor, fullSetupLookPath())
	if err != nil {
		t.Fatal(err)
	}
	if rollback.State != "blocked" || !hasFullSetupBlocker(rollback.Blockers, "current-installation-not-ready") {
		t.Fatalf("rollback plan on setup failure = %+v", rollback)
	}
	if _, err := confirmFullSetupRollback(ctx, home, rollback.ReviewSHA256, anchor, fullSetupLookPath()); err == nil || !strings.Contains(err.Error(), "blocked") {
		t.Fatalf("blocked rollback confirm error = %v", err)
	}
	if _, err := os.Lstat(fullSetupTransitionPlanPath(home)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("blocked rollback left a transition marker: %v", err)
	}
	receipt, found, err := ReadReceipt(home)
	if err != nil || !found || receipt.Version != "v1.3.0" {
		t.Fatalf("receipt after blocked rollback = %+v found=%v err=%v", receipt, found, err)
	}
	assertTransitionUserWork(t, work)
}
