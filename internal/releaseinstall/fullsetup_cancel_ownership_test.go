package releaseinstall

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/cliinstall"
)

type cancelOnWrite struct {
	once   sync.Once
	cancel context.CancelFunc
	match  string
}

func (w *cancelOnWrite) Write(p []byte) (int, error) {
	if strings.Contains(string(p), w.match) {
		w.once.Do(w.cancel)
	}
	return len(p), nil
}

func assertFullSetupCheck(t *testing.T, readiness FullSetupReadiness, id string) {
	t.Helper()
	ok, found := fullSetupCheckOK(readiness, id)
	if !found || !ok {
		t.Fatalf("check %s = %v found=%v: %+v", id, ok, found, readiness.Checks)
	}
}

// TestFullSetupCanceledSetupPreservesEvidenceAndOwnedRemoval reproduces the
// interrupted setup race: the request is canceled while the external setup
// command runs and setup exits -1. The committed signed files must keep
// verifiable offline evidence, stay observable as setup-failed and not ready,
// and remain safely removable only while their exact bytes are intact.
func TestFullSetupCanceledSetupPreservesEvidenceAndOwnedRemoval(t *testing.T) {
	f, anchor := lifecycleDrillFixture(t)
	home := t.TempDir()
	req := fullSetupRequest(f, anchor, home)
	req.RunSetup = true
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	req.RunSetupCommand = func(context.Context, string, []string, []string, io.Reader, io.Writer, io.Writer) (int, error) {
		cancel()
		return -1, nil
	}
	lookPath := fullSetupLookPath()
	plan, prepared, err := reviewPreparedFullSetup(t.Context(), req, anchor, lookPath)
	if err != nil {
		t.Fatal(err)
	}
	prepared.close()
	if plan.State != "fresh" || len(plan.Blockers) != 0 {
		t.Fatalf("plan = %+v", plan)
	}
	outcome, err := confirmFullSetup(ctx, req, plan.ReviewSHA256, anchor, lookPath)
	var setupExit *SetupExitError
	if !errors.Is(err, context.Canceled) || !errors.As(err, &setupExit) || setupExit.Code != -1 {
		t.Fatalf("interrupted confirm error = %v, want context canceled and setup exit -1", err)
	}
	if outcome.Complete || !outcome.SetupRan || outcome.SetupExitCode != -1 || outcome.Result.SetupExitCode != -1 {
		t.Fatalf("interrupted outcome = %+v", outcome)
	}
	if outcome.Verification.State != "setup-failed" || outcome.Verification.Ready || outcome.Verification.FullHost {
		t.Fatalf("interrupted verification = %+v, must not fabricate ready", outcome.Verification)
	}
	if !hasFullSetupBlocker(outcome.Verification.Blockers, "setup-failed") {
		t.Fatalf("interrupted blockers = %+v", outcome.Verification.Blockers)
	}
	assertFullSetupCheck(t, outcome.Verification, "installation-evidence")

	// A fresh service verification with a new context must still see the
	// signed evidence, the setup failure and safe ownership.
	reopened, err := verifyFullSetupWithAnchor(t.Context(), home, lookPath, anchor, false)
	if err != nil || reopened.State != "setup-failed" || reopened.Ready || reopened.FullHost ||
		!hasFullSetupBlocker(reopened.Blockers, "setup-failed") {
		t.Fatalf("reopened readiness = %+v, %v", reopened, err)
	}
	for _, id := range []string{"installation-evidence", "release-identity", "account-binding", "source-tree", "ownership-ledger"} {
		assertFullSetupCheck(t, reopened, id)
	}
	if ok, found := fullSetupCheckOK(reopened, fullSetupOperationCheckID); !found || ok {
		t.Fatalf("reopened operation check = %v found=%v", ok, found)
	}
	if _, ok, runtimeErr := verifiedFullSetupRuntime(t.Context(), home, plan.Target, anchor); runtimeErr == nil || ok {
		t.Fatalf("interrupted setup was exposed as verified runtime: ok=%v err=%v", ok, runtimeErr)
	}
	proof, _, proofErr := readFullSetupProof(home, anchor)
	if proofErr != nil || proof == nil || proof.Identity.SetupCompleted ||
		proof.Identity.ManifestSHA256 != plan.Release.ManifestSHA256 {
		t.Fatalf("persisted proof = %+v, %v", proof, proofErr)
	}
	pending, err := readFullSetupPending(home)
	if err != nil || pending == nil || pending.Setup == nil ||
		pending.Setup.Stage != fullSetupSetupStageExit || !pending.Setup.Ran || pending.Setup.ExitCode != -1 {
		t.Fatalf("durable pending = %+v, %v", pending, err)
	}
	identity, err := identifyFullSetupInstallationWithAnchor(t.Context(), home, anchor)
	if err != nil || !identity.Present || !identity.Verified || !identity.Managed ||
		!identity.RemovalCompatible || identity.State != "setup-failed" || identity.RemovalScope != cliinstall.ScopeAll {
		t.Fatalf("interrupted identity = %+v, %v", identity, err)
	}

	hostname, err := os.Hostname()
	if err != nil || strings.TrimSpace(hostname) == "" {
		t.Fatalf("hostname = %q, %v", hostname, err)
	}
	contractRoot := repocontract.SourceRootInCache(home, f.sourceDigest)
	owner, err := cliinstall.NewManagedUninstaller(contractRoot, home, cliinstall.NewFileRemover(home))
	if err != nil {
		t.Fatal(err)
	}
	uninstallPlan, err := owner.Plan(cliinstall.UninstallRequest{
		Mode: cliinstall.UninstallPlanMode, Scope: cliinstall.ScopeAll,
		ConfirmTarget: hostname, KeepData: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !FullSetupRemovalPlanMatches(home, uninstallPlan) {
		t.Fatalf("interrupted removal plan was not recognized: %+v", uninstallPlan)
	}
	if !lifecycleDrillHasPath(uninstallPlan.Remove, fullSetupPendingPath(home)) {
		t.Fatalf("removal plan missing owned setup failure record: %+v", uninstallPlan.Remove)
	}
	reviewVersion := owner.ReviewVersion(uninstallPlan)
	applyRequest := cliinstall.UninstallRequest{
		Mode: cliinstall.UninstallApplyMode, PlanID: uninstallPlan.ID, Scope: cliinstall.ScopeAll,
		ConfirmTarget: hostname, KeepData: true, ReviewVersion: reviewVersion, ExplicitlyApproved: true,
	}
	unapproved := applyRequest
	unapproved.ExplicitlyApproved = false
	if _, err := owner.ApplyApproved(unapproved); err == nil {
		t.Fatal("unapproved interrupted-setup removal was accepted")
	}
	stale := applyRequest
	stale.ReviewVersion = strings.Repeat("0", 64)
	if _, err := owner.ApplyApproved(stale); err == nil {
		t.Fatal("stale interrupted-setup removal was accepted")
	}
	if _, err := os.Stat(outcome.Result.BinaryPath); err != nil {
		t.Fatalf("refused removal changed installed CLI: %v", err)
	}

	// Modified bytes are never safe or removable.
	original, err := os.ReadFile(outcome.Result.BinaryPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outcome.Result.BinaryPath, append(append([]byte(nil), original...), []byte("tampered\n")...), 0o755); err != nil {
		t.Fatal(err)
	}
	tampered, err := verifyFullSetupWithAnchor(t.Context(), home, lookPath, anchor, false)
	if err != nil || tampered.State != "damaged" || tampered.Ready || tampered.FullHost ||
		!hasFullSetupBlocker(tampered.Blockers, "check-failed:cli-binary") {
		t.Fatalf("tampered readiness = %+v, %v", tampered, err)
	}
	tamperedIdentity, err := identifyFullSetupInstallationWithAnchor(t.Context(), home, anchor)
	if err != nil || tamperedIdentity.Verified || tamperedIdentity.Managed || tamperedIdentity.State != "damaged" {
		t.Fatalf("tampered identity = %+v, %v", tamperedIdentity, err)
	}
	if err := os.WriteFile(outcome.Result.BinaryPath, original, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.ApplyApproved(applyRequest); err != nil {
		t.Fatalf("approved interrupted-setup removal: %v", err)
	}
	for _, path := range []string{outcome.Result.BinaryPath, fullSetupPendingPath(home)} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("removed path %s still exists: %v", path, err)
		}
	}
}

// TestFullSetupCanceledFilesCommitKeepsIncompleteOwnership verifies that
// cancellation during a files-only commit does not leave committed signed
// bytes without evidence. The installation is recorded as incomplete (setup
// not ready), is safely removable while intact, and the original cancellation
// stays observable.
func TestFullSetupCanceledFilesCommitKeepsIncompleteOwnership(t *testing.T) {
	f, anchor := fullSetupFixture(t)
	home := t.TempDir()
	req := fullSetupRequest(f, anchor, home)
	req.RunSetup = false
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	req.Stdout = &cancelOnWrite{cancel: cancel, match: "Recorded source root"}
	lookPath := fullSetupLookPath()
	plan, prepared, err := reviewPreparedFullSetup(t.Context(), req, anchor, lookPath)
	if err != nil {
		t.Fatal(err)
	}
	prepared.close()
	if _, err := confirmFullSetup(ctx, req, strings.Repeat("0", 64), anchor, lookPath); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("stale files-only confirm error = %v", err)
	}
	outcome, err := confirmFullSetup(ctx, req, plan.ReviewSHA256, anchor, lookPath)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("interrupted files-only error = %v, want context canceled", err)
	}
	if outcome.Verification.State != "installed" || outcome.Verification.Ready || outcome.Verification.FullHost ||
		!hasFullSetupBlocker(outcome.Verification.Blockers, "setup-not-completed") {
		t.Fatalf("interrupted files-only verification = %+v", outcome.Verification)
	}
	assertFullSetupCheck(t, outcome.Verification, "installation-evidence")
	if len(outcome.Verification.MissingDependencies) > 0 {
		t.Fatalf("unexpected missing dependencies: %+v", outcome.Verification.MissingDependencies)
	}
	proof, _, proofErr := readFullSetupProof(home, anchor)
	if proofErr != nil || proof == nil || proof.Identity.SetupCompleted ||
		proof.Identity.ManifestSHA256 != plan.Release.ManifestSHA256 {
		t.Fatalf("files-only proof = %+v, %v", proof, proofErr)
	}
	if pending, err := readFullSetupPending(home); err != nil || pending != nil {
		t.Fatalf("files-only pending survived: %+v, %v", pending, err)
	}
	reopened, err := verifyFullSetupWithAnchor(t.Context(), home, lookPath, anchor, false)
	if err != nil || reopened.State != "installed" || reopened.Ready || reopened.FullHost ||
		!hasFullSetupBlocker(reopened.Blockers, "setup-not-completed") {
		t.Fatalf("reopened files-only readiness = %+v, %v", reopened, err)
	}
	identity, err := identifyFullSetupInstallationWithAnchor(t.Context(), home, anchor)
	if err != nil || !identity.Present || !identity.Verified || !identity.Managed ||
		!identity.RemovalCompatible || identity.State != "installed" {
		t.Fatalf("files-only identity = %+v, %v", identity, err)
	}
}

// TestFullSetupCanceledUpgradePreservesEvidenceAndRollback checks the same
// interruption race on the upgrade path: the committed target keeps signed
// evidence and ownership, stays not ready, and rollback to the retained
// verified generation remains available without disturbing user work.
func TestFullSetupCanceledUpgradePreservesEvidenceAndRollback(t *testing.T) {
	f, anchor := fullSetupFixture(t)
	home := t.TempDir()
	req := installTransitionBase(t, f, anchor, home)
	work := writeTransitionUserWork(t, home)
	b := transitionFixture(t, f, "v1.3.0", transitionRevB, "source revision two\n", "1.18.0")
	reqB := upgradeRequest(req, b, anchor, "v1.3.0", transitionRevB)
	lookPath := fullSetupLookPath()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	reqB.RunSetupCommand = func(context.Context, string, []string, []string, io.Reader, io.Writer, io.Writer) (int, error) {
		cancel()
		return -1, nil
	}
	plan, err := reviewUpgradePlan(t.Context(), reqB, anchor, lookPath)
	if err != nil || plan.State != "ready" {
		t.Fatalf("upgrade plan = %+v, %v", plan, err)
	}
	outcome, err := confirmFullSetupUpgrade(ctx, reqB, plan.ReviewSHA256, anchor, lookPath)
	var setupExit *SetupExitError
	if !errors.Is(err, context.Canceled) || !errors.As(err, &setupExit) || setupExit.Code != -1 {
		t.Fatalf("interrupted upgrade error = %v", err)
	}
	if outcome.Complete || outcome.Verification.Ready || outcome.Verification.FullHost {
		t.Fatalf("interrupted upgrade outcome = %+v", outcome)
	}
	assertFullSetupCheck(t, outcome.Verification, "installation-evidence")
	proof, _, proofErr := readFullSetupProof(home, anchor)
	if proofErr != nil || proof == nil || proof.Identity.SetupCompleted ||
		proof.Identity.ManifestSHA256 != plan.Release.ManifestSHA256 || proof.Identity.Version != "v1.3.0" {
		t.Fatalf("interrupted upgrade proof = %+v, %v", proof, proofErr)
	}
	if marker, markerErr := readFullSetupTransitionMarker(home); markerErr != nil || marker == nil {
		t.Fatalf("interrupted upgrade marker = %+v, %v", marker, markerErr)
	}
	rollback, err := reviewRollbackPlan(t.Context(), home, anchor, lookPath)
	if err != nil || rollback.State == "blocked" || len(rollback.Blockers) != 0 {
		t.Fatalf("rollback plan after interruption = %+v, %v", rollback, err)
	}
	if _, err := confirmFullSetupRollback(t.Context(), home, strings.Repeat("0", 64), anchor, lookPath); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("stale rollback error = %v", err)
	}
	rolledBack, err := confirmFullSetupRollback(t.Context(), home, rollback.ReviewSHA256, anchor, lookPath)
	if err != nil || !rolledBack.Complete || !rolledBack.Verification.Ready || rolledBack.Verification.State != "ready" {
		t.Fatalf("rollback after interruption = %+v, %v", rolledBack, err)
	}
	assertTransitionUserWork(t, work)
	receipt, found, err := ReadReceipt(home)
	if err != nil || !found || receipt.Version != "v1.2.3" || receipt.Revision != transitionRevA {
		t.Fatalf("rolled back receipt = %+v found=%v err=%v", receipt, found, err)
	}
}
