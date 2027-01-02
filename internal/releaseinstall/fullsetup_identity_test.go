package releaseinstall

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	nodestate "github.com/vrooli/platform-go/nodestate"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/cliinstall"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

func TestFullSetupPersistentProofReopensOfflineAndDetectsDrift(t *testing.T) {
	ctx := t.Context()
	f, anchor := fullSetupFixture(t)
	home := t.TempDir()
	req := withFullSetupSuccess(fullSetupRequest(f, anchor, home))
	lookPath := fullSetupLookPath()
	plan, prepared, err := reviewPreparedFullSetup(ctx, req, anchor, lookPath)
	if err != nil {
		t.Fatal(err)
	}
	prepared.close()
	outcome, err := confirmFullSetup(ctx, req, plan.ReviewSHA256, anchor, lookPath)
	if err != nil || !outcome.Complete || !outcome.Verification.Ready {
		t.Fatalf("confirm outcome=%+v err=%v", outcome, err)
	}
	evidenceDir := fullSetupEvidenceDir(home)
	identityRaw, err := os.ReadFile(filepath.Join(evidenceDir, fullSetupEvidenceIdentityName))
	if err != nil {
		t.Fatalf("read identity evidence: %v", err)
	}
	for _, forbidden := range []string{home, plan.Location.InstallDir, plan.Location.SourceDir, "source revision one"} {
		if strings.Contains(string(identityRaw), forbidden) {
			t.Fatalf("installation evidence contains private path or working tree data %q: %s", forbidden, identityRaw)
		}
	}
	entries, err := os.ReadDir(evidenceDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		raw, readErr := os.ReadFile(filepath.Join(evidenceDir, entry.Name()))
		if readErr != nil {
			t.Fatal(readErr)
		}
		if strings.Contains(string(raw), "source revision one") {
			t.Fatalf("evidence file %s copied source working tree", entry.Name())
		}
	}
	verifyReady := func() FullSetupReadiness {
		t.Helper()
		readiness, verifyErr := verifyFullSetupWithAnchor(ctx, home, lookPath, anchor, false)
		if verifyErr != nil {
			t.Fatalf("verifyFullSetupWithAnchor: %v", verifyErr)
		}
		return readiness
	}
	if readiness := verifyReady(); readiness.State != "ready" || !readiness.FullHost || !readiness.Ready {
		t.Fatalf("reopened readiness = %+v", readiness)
	}
	target := publicbundle.Target{OS: runtime.GOOS, Arch: runtime.GOARCH}
	_, bridgeName, _ := publicbundle.Paths(target, false)
	installedBridge := filepath.Join(plan.Location.InstallDir, bridgeName)
	originalBridge, err := os.ReadFile(filepath.Join(f.dir, publicbundle.BridgeCLIAssetName(target)))
	if err != nil {
		t.Fatal(err)
	}
	installedSidecar := installedBridge + publicbundle.SidecarSuffix
	originalSidecar, err := os.ReadFile(filepath.Join(f.dir, publicbundle.BridgeCLIAssetName(target)+publicbundle.SidecarSuffix))
	if err != nil {
		t.Fatal(err)
	}
	restoreInstalled := func(path string, raw []byte, mode os.FileMode) {
		t.Helper()
		_ = os.Remove(path)
		if err := os.WriteFile(path, raw, mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}

	// Altered installed bytes are detected and left in place, not deleted.
	if err := os.WriteFile(installedBridge, append(append([]byte(nil), originalBridge...), []byte("tampered\n")...), 0o755); err != nil {
		t.Fatal(err)
	}
	altered := verifyReady()
	if altered.State != "damaged" || !hasFullSetupBlocker(altered.Blockers, "check-failed:bridge-cli") {
		t.Fatalf("altered bridge readiness = %+v", altered)
	}
	if raw, err := os.ReadFile(installedBridge); err != nil || !strings.HasSuffix(string(raw), "tampered\n") {
		t.Fatalf("verify modified or deleted altered file: %q, %v", raw, err)
	}
	restoreInstalled(installedBridge, originalBridge, 0o755)

	// A symlink replacement is detected even when it points at matching bytes.
	if err := os.Remove(installedBridge); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(f.dir, publicbundle.BridgeCLIAssetName(target)), installedBridge); err != nil {
		restoreInstalled(installedBridge, originalBridge, 0o755)
		t.Logf("symlink fixture unavailable on %s: %v", runtime.GOOS, err)
	} else {
		linked := verifyReady()
		if linked.State != "damaged" || !hasFullSetupBlocker(linked.Blockers, "check-failed:bridge-cli") {
			t.Fatalf("symlinked bridge readiness = %+v", linked)
		}
		if info, err := os.Lstat(installedBridge); err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("verify replaced or deleted symlinked file: %+v, %v", info, err)
		}
		restoreInstalled(installedBridge, originalBridge, 0o755)
	}

	// Missing installed file is reported separately.
	if err := os.Remove(installedSidecar); err != nil {
		t.Fatal(err)
	}
	missing := verifyReady()
	if missing.State != "damaged" || !hasFullSetupBlocker(missing.Blockers, "check-failed:bridge-sidecars") {
		t.Fatalf("missing sidecar readiness = %+v", missing)
	}
	restoreInstalled(installedSidecar, originalSidecar, 0o644)

	artifact := filepath.Join(nodestate.RuntimeArtifactsDir(home), "vault", "1.17.6", f.vaultAsset)
	originalArtifact, err := os.ReadFile(artifact)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(artifact, append(append([]byte(nil), originalArtifact...), []byte("changed\n")...), 0o755); err != nil {
		t.Fatal(err)
	}
	changedArtifact := verifyReady()
	if changedArtifact.State != "damaged" || !hasFullSetupBlocker(changedArtifact.Blockers, "check-failed:resource-artifacts") {
		t.Fatalf("changed resource readiness = %+v", changedArtifact)
	}
	restoreInstalled(artifact, originalArtifact, 0o755)

	// Changed source material (altered existing file and foreign file) is
	// detected from the persisted source tree digest without deleting it.
	sourceMarker := filepath.Join(plan.Location.SourceDir, "source-marker")
	originalMarker, err := os.ReadFile(sourceMarker)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sourceMarker, []byte("changed source material\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	changedSource := verifyReady()
	if changedSource.State != "damaged" || !hasFullSetupBlocker(changedSource.Blockers, "check-failed:source-tree") {
		t.Fatalf("changed source readiness = %+v", changedSource)
	}
	restoreInstalled(sourceMarker, originalMarker, 0o644)
	foreignSource := filepath.Join(plan.Location.SourceDir, "foreign-after-setup.txt")
	if err := os.WriteFile(foreignSource, []byte("foreign\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	foreign := verifyReady()
	if foreign.State != "damaged" || !hasFullSetupBlocker(foreign.Blockers, "check-failed:source-tree") {
		t.Fatalf("foreign source readiness = %+v", foreign)
	}
	if _, err := os.Lstat(foreignSource); err != nil {
		t.Fatalf("verify deleted foreign source file: %v", err)
	}
	if err := os.Remove(foreignSource); err != nil {
		t.Fatal(err)
	}

	// A foreign file inside the closed evidence location is detected and kept.
	foreignEvidence := filepath.Join(evidenceDir, "foreign.txt")
	if err := os.WriteFile(foreignEvidence, []byte("foreign\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	foreignProof := verifyReady()
	if foreignProof.State != "damaged" || !hasFullSetupBlocker(foreignProof.Blockers, "check-failed:installation-evidence") {
		t.Fatalf("foreign evidence readiness = %+v", foreignProof)
	}
	if _, err := os.Lstat(foreignEvidence); err != nil {
		t.Fatalf("verify deleted foreign evidence file: %v", err)
	}
	if err := os.Remove(foreignEvidence); err != nil {
		t.Fatal(err)
	}

	// A changed compiled publisher anchor conflicts with the recorded proof.
	changedPublisher, err := verifyFullSetupWithAnchor(ctx, home, lookPath, []byte("a different compiled publisher key"), false)
	if err != nil {
		t.Fatal(err)
	}
	if changedPublisher.State != "conflict" || !hasFullSetupBlocker(changedPublisher.Blockers, "check-failed:release-publisher") {
		t.Fatalf("changed publisher readiness = %+v", changedPublisher)
	}
	if readiness := verifyReady(); readiness.State != "ready" {
		t.Fatalf("original publisher readiness after conflict = %+v", readiness)
	}

	// The same evidence copied into another account is detected as a mismatch.
	receipt, found, err := ReadReceipt(home)
	if err != nil || !found {
		t.Fatalf("receipt found=%v err=%v", found, err)
	}
	otherHome := t.TempDir()
	if _, err := writeReceipt(otherHome, receipt); err != nil {
		t.Fatal(err)
	}
	otherEvidence := fullSetupEvidenceDir(otherHome)
	privateFixtureDir(t, filepath.Dir(otherEvidence))
	privateFixtureDir(t, otherEvidence)
	for _, entry := range entries {
		raw, readErr := os.ReadFile(filepath.Join(evidenceDir, entry.Name()))
		if readErr != nil {
			t.Fatal(readErr)
		}
		if err := os.WriteFile(filepath.Join(otherEvidence, entry.Name()), raw, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(otherEvidence, entry.Name()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mismatched, err := verifyFullSetupWithAnchor(ctx, otherHome, lookPath, anchor, false)
	if err != nil {
		t.Fatal(err)
	}
	if mismatched.State != "conflict" || !hasFullSetupBlocker(mismatched.Blockers, "check-failed:account-binding") {
		t.Fatalf("mismatched account readiness = %+v", mismatched)
	}

	// An older receipt without signed evidence is honestly not ready.
	if err := os.RemoveAll(evidenceDir); err != nil {
		t.Fatal(err)
	}
	legacy := verifyReady()
	if legacy.State != "damaged" || legacy.FullHost || legacy.Ready || !hasFullSetupBlocker(legacy.Blockers, "check-failed:installation-evidence") {
		t.Fatalf("legacy receipt readiness = %+v", legacy)
	}
	repairPlan, repairPrepared, err := reviewPreparedFullSetup(ctx, req, anchor, lookPath)
	if err != nil {
		t.Fatal(err)
	}
	repairPrepared.close()
	if repairPlan.State != "repairing" || len(repairPlan.Blockers) != 0 {
		t.Fatalf("repair plan = %+v", repairPlan)
	}

	// An interrupted restart (pending marker plus missing evidence) is detected
	// and the same reviewed plan repairs it without touching unrelated files.
	if err := writeFullSetupPending(home, fullSetupPending{
		SchemaVersion: FullSetupSchemaVersion, ReviewSHA256: repairPlan.ReviewSHA256, Version: plan.Release.Version,
		SourceDigest: plan.Release.SourceDigest, Profile: plan.Profile.Name,
		InstallDir: plan.Location.InstallDir, SourceRoot: plan.Location.SourceDir,
	}); err != nil {
		t.Fatal(err)
	}
	interrupted := verifyReady()
	if interrupted.State != "damaged" || !hasFullSetupBlocker(interrupted.Blockers, "check-failed:operation-pending") {
		t.Fatalf("interrupted readiness = %+v", interrupted)
	}
	repaired, err := confirmFullSetup(ctx, req, repairPlan.ReviewSHA256, anchor, lookPath)
	if err != nil || !repaired.Complete || !repaired.Verification.Ready {
		t.Fatalf("repaired outcome=%+v err=%v", repaired, err)
	}
	if readiness := verifyReady(); readiness.State != "ready" || !readiness.Ready {
		t.Fatalf("repaired readiness = %+v", readiness)
	}
	if _, err := os.Lstat(fullSetupPendingPath(home)); !os.IsNotExist(err) {
		t.Fatalf("pending left after repair: %v", err)
	}
}

func TestFullSetupFilesOnlyIsInstalledNotReadyUntilRecordedSetupCompletes(t *testing.T) {
	ctx := t.Context()
	f, anchor := fullSetupFixture(t)
	home := t.TempDir()
	lookPath := fullSetupLookPath()
	req := fullSetupRequest(f, anchor, home)
	req.RunSetup = false
	req.NoResources = true
	plan, prepared, err := reviewPreparedFullSetup(ctx, req, anchor, lookPath)
	if err != nil {
		t.Fatal(err)
	}
	prepared.close()
	outcome, err := confirmFullSetup(ctx, req, plan.ReviewSHA256, anchor, lookPath)
	if err != nil || !outcome.Complete || outcome.SetupRan {
		t.Fatalf("files-only outcome=%+v err=%v", outcome, err)
	}
	if outcome.Verification.State != "installed" || outcome.Verification.Ready || outcome.Verification.FullHost ||
		!hasFullSetupBlocker(outcome.Verification.Blockers, "setup-not-completed") ||
		len(outcome.Verification.MissingDependencies) != 0 ||
		!strings.Contains(outcome.Verification.Message, "same full setup with setup enabled") {
		t.Fatalf("files-only readiness=%+v", outcome.Verification)
	}
	reopened, err := verifyFullSetupWithAnchor(ctx, home, lookPath, anchor, false)
	if err != nil || reopened.State != "installed" || reopened.Ready || reopened.FullHost ||
		!hasFullSetupBlocker(reopened.Blockers, "setup-not-completed") {
		t.Fatalf("files-only reopen=%+v err=%v", reopened, err)
	}
	proof, _, err := readFullSetupProof(home, anchor)
	if err != nil || proof == nil || proof.Identity.SetupCompleted {
		t.Fatalf("files-only proof=%+v err=%v", proof, err)
	}
	identityRaw, err := os.ReadFile(filepath.Join(fullSetupEvidenceDir(home), fullSetupEvidenceIdentityName))
	if err != nil || !strings.Contains(string(identityRaw), `"setup_completed": false`) {
		t.Fatalf("explicit setup evidence=%s err=%v", identityRaw, err)
	}
	if _, ok, runtimeErr := verifiedFullSetupRuntime(ctx, home, publicbundle.Target{OS: runtime.GOOS, Arch: runtime.GOARCH}, anchor); runtimeErr == nil || ok {
		t.Fatalf("files-only runtime ok=%v err=%v, want refusal", ok, runtimeErr)
	}

	// Repeating files-only repair never upgrades the trial to setup-complete.
	repairPlan, repairPrepared, err := reviewPreparedFullSetup(ctx, req, anchor, lookPath)
	if err != nil {
		t.Fatal(err)
	}
	repairPrepared.close()
	if repairPlan.State != "repairing" || len(repairPlan.Blockers) != 0 {
		t.Fatalf("files-only repair plan=%+v", repairPlan)
	}
	repaired, err := confirmFullSetup(ctx, req, repairPlan.ReviewSHA256, anchor, lookPath)
	if err != nil || !repaired.Complete || repaired.Verification.State != "installed" ||
		repaired.Verification.Ready || repaired.Verification.FullHost {
		t.Fatalf("files-only repair=%+v err=%v", repaired, err)
	}
	proof, _, err = readFullSetupProof(home, anchor)
	if err != nil || proof == nil || proof.Identity.SetupCompleted {
		t.Fatalf("files-only repair proof=%+v err=%v", proof, err)
	}

	// The exact same reviewed release can now run the recorded setup.
	setupReq := withFullSetupSuccess(req)
	setupPlan, setupPrepared, err := reviewPreparedFullSetup(ctx, setupReq, anchor, lookPath)
	if err != nil {
		t.Fatal(err)
	}
	setupPrepared.close()
	if setupPlan.State != "repairing" || len(setupPlan.Blockers) != 0 {
		t.Fatalf("setup review plan=%+v", setupPlan)
	}
	completed, err := confirmFullSetup(ctx, setupReq, setupPlan.ReviewSHA256, anchor, lookPath)
	if err != nil || !completed.Complete || !completed.SetupRan || completed.SetupExitCode != 0 ||
		!completed.Verification.Ready || !completed.Verification.FullHost || completed.Verification.State != "ready" {
		t.Fatalf("completed outcome=%+v err=%v", completed, err)
	}
	proof, _, err = readFullSetupProof(home, anchor)
	if err != nil || proof == nil || !proof.Identity.SetupCompleted {
		t.Fatalf("completed proof=%+v err=%v", proof, err)
	}
	if reopened, err := verifyFullSetupWithAnchor(ctx, home, lookPath, anchor, false); err != nil || reopened.State != "ready" ||
		!reopened.Ready || !reopened.FullHost {
		t.Fatalf("completed reopen=%+v err=%v", reopened, err)
	}
	if _, ok, runtimeErr := verifiedFullSetupRuntime(ctx, home, publicbundle.Target{OS: runtime.GOOS, Arch: runtime.GOARCH}, anchor); runtimeErr != nil || !ok {
		t.Fatalf("completed runtime ok=%v err=%v", ok, runtimeErr)
	}

	// A later files-only repair must not downgrade completed evidence.
	downgradePlan, downgradePrepared, err := reviewPreparedFullSetup(ctx, req, anchor, lookPath)
	if err != nil {
		t.Fatal(err)
	}
	downgradePrepared.close()
	downgraded, err := confirmFullSetup(ctx, req, downgradePlan.ReviewSHA256, anchor, lookPath)
	if err != nil || !downgraded.Complete || downgraded.SetupRan ||
		!downgraded.Verification.Ready || !downgraded.Verification.FullHost || downgraded.Verification.State != "ready" {
		t.Fatalf("downgrade repair=%+v err=%v", downgraded, err)
	}
	proof, _, err = readFullSetupProof(home, anchor)
	if err != nil || proof == nil || !proof.Identity.SetupCompleted {
		t.Fatalf("downgrade repair proof=%+v err=%v", proof, err)
	}
}

func TestFullSetupLegacyEvidenceWithoutSetupCompletionRepairsSafely(t *testing.T) {
	ctx := t.Context()
	f, anchor := fullSetupFixture(t)
	home := t.TempDir()
	lookPath := fullSetupLookPath()
	req := fullSetupRequest(f, anchor, home)
	req.RunSetup = false
	req.NoResources = true
	plan, prepared, err := reviewPreparedFullSetup(ctx, req, anchor, lookPath)
	if err != nil {
		t.Fatal(err)
	}
	prepared.close()
	if outcome, err := confirmFullSetup(ctx, req, plan.ReviewSHA256, anchor, lookPath); err != nil || !outcome.Complete {
		t.Fatalf("legacy baseline outcome=%+v err=%v", outcome, err)
	}
	identityPath := filepath.Join(fullSetupEvidenceDir(home), fullSetupEvidenceIdentityName)
	raw, err := os.ReadFile(identityPath)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	delete(fields, "setup_completed")
	legacyRaw, err := json.MarshalIndent(fields, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(identityPath, append(legacyRaw, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	legacy, err := verifyFullSetupWithAnchor(ctx, home, lookPath, anchor, false)
	if err != nil || legacy.State != "installed" || legacy.Ready || legacy.FullHost ||
		!hasFullSetupBlocker(legacy.Blockers, "setup-not-completed") ||
		!strings.Contains(legacy.Message, "same full setup with setup enabled") {
		t.Fatalf("legacy readiness=%+v err=%v", legacy, err)
	}
	repairReq := withFullSetupSuccess(req)
	repairPlan, repairPrepared, err := reviewPreparedFullSetup(ctx, repairReq, anchor, lookPath)
	if err != nil {
		t.Fatal(err)
	}
	repairPrepared.close()
	repaired, err := confirmFullSetup(ctx, repairReq, repairPlan.ReviewSHA256, anchor, lookPath)
	if err != nil || !repaired.Complete || !repaired.Verification.Ready || !repaired.Verification.FullHost {
		t.Fatalf("legacy repair outcome=%+v err=%v", repaired, err)
	}
	if ready, err := verifyFullSetupWithAnchor(ctx, home, lookPath, anchor, false); err != nil || !ready.Ready || !ready.FullHost {
		t.Fatalf("legacy repaired reopen=%+v err=%v", ready, err)
	}
}

func TestIdentifyFullSetupInstallationIsReadOnlyPathFreeAndRemovalAware(t *testing.T) {
	ctx := t.Context()
	f, anchor := fullSetupFixture(t)
	absentHome := t.TempDir()
	absent, err := identifyFullSetupInstallationWithAnchor(ctx, absentHome, anchor)
	if err != nil || absent.State != "absent" || absent.Present || absent.Verified || absent.Managed || absent.RemovalScope != "" {
		t.Fatalf("absent identity = %+v, %v", absent, err)
	}
	home := t.TempDir()
	req := fullSetupRequest(f, anchor, home)
	req.RunSetup = false
	lookPath := fullSetupLookPath()
	plan, prepared, err := reviewPreparedFullSetup(ctx, req, anchor, lookPath)
	if err != nil {
		t.Fatal(err)
	}
	prepared.close()
	outcome, err := confirmFullSetup(ctx, req, plan.ReviewSHA256, anchor, lookPath)
	if err != nil || !outcome.Complete {
		t.Fatalf("confirm outcome=%+v err=%v", outcome, err)
	}
	evidenceDir := fullSetupEvidenceDir(home)
	evidenceBefore := map[string]string{}
	entries, err := os.ReadDir(evidenceDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		path := filepath.Join(evidenceDir, entry.Name())
		digest, err := fileSHA256(path)
		if err != nil {
			t.Fatal(err)
		}
		evidenceBefore[entry.Name()] = digest
	}
	receiptDigest, err := fileSHA256(ReceiptPath(home))
	if err != nil {
		t.Fatal(err)
	}
	identity, err := identifyFullSetupInstallationWithAnchor(ctx, home, anchor)
	if err != nil {
		t.Fatal(err)
	}
	if !identity.Present || !identity.Verified || !identity.Managed || !identity.RemovalCompatible ||
		identity.RemovalOwner != "cliinstall ownership ledger and CLI uninstall" || identity.RemovalScope != cliinstall.ScopeAll ||
		identity.Version != "v1.2.3" || identity.Revision != strings.Repeat("b", 40) ||
		identity.Channel != ChannelRelease || identity.SourceDigest != f.sourceDigest ||
		identity.Publisher != publisherFingerprint(anchor) || identity.ManifestSHA256 != plan.Release.ManifestSHA256 ||
		identity.Profile != "development" || identity.Target != (publicbundle.Target{OS: runtime.GOOS, Arch: runtime.GOARCH}) {
		t.Fatalf("full identity = %+v", identity)
	}
	if identity.State != "installed" && identity.State != "ready" {
		t.Fatalf("verified identity state = %+v", identity)
	}
	encoded, err := json.Marshal(identity)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{home, plan.Location.InstallDir, plan.Location.SourceDir, ReceiptPath(home), "source revision one"} {
		if strings.Contains(string(encoded), forbidden) {
			t.Fatalf("exported identity leaked %q: %s", forbidden, encoded)
		}
	}
	for name, before := range evidenceBefore {
		after, err := fileSHA256(filepath.Join(evidenceDir, name))
		if err != nil || after != before {
			t.Fatalf("IdentifyFullSetupInstallation changed evidence %s: %v", name, err)
		}
	}
	if after, err := fileSHA256(ReceiptPath(home)); err != nil || after != receiptDigest {
		t.Fatalf("IdentifyFullSetupInstallation changed receipt: %v", err)
	}
	if _, err := os.Lstat(fullSetupPendingPath(home)); !os.IsNotExist(err) {
		t.Fatalf("IdentifyFullSetupInstallation created pending state: %v", err)
	}
	if _, err := os.Lstat(repocontract.SourceRootPointerPath(home)); err != nil {
		t.Fatalf("source pointer missing: %v", err)
	}

	target := publicbundle.Target{OS: runtime.GOOS, Arch: runtime.GOARCH}
	_, bridgeName, _ := publicbundle.Paths(target, false)
	if err := os.WriteFile(filepath.Join(plan.Location.InstallDir, bridgeName), []byte("replaced\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	damaged, err := identifyFullSetupInstallationWithAnchor(ctx, home, anchor)
	if err != nil {
		t.Fatal(err)
	}
	if !damaged.Present || damaged.Verified || damaged.Managed || damaged.State != "damaged" {
		t.Fatalf("damaged identity = %+v", damaged)
	}

	managedHome := t.TempDir()
	if _, err := writeReceipt(managedHome, Receipt{Version: "v1.2.3", Runtime: &repocontract.InstalledRuntime{ManifestSHA256: strings.Repeat("a", 64), Binding: "binding", OS: "windows", Arch: "amd64"}}); err != nil {
		t.Fatal(err)
	}
	managed, err := identifyFullSetupInstallationWithAnchor(ctx, managedHome, anchor)
	if err != nil || managed.Present || managed.Managed || managed.State != "managed-minimal" || managed.RemovalScope != "" {
		t.Fatalf("managed minimal identity = %+v, %v", managed, err)
	}
}
