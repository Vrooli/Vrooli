package releaseinstall

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

func windowsFullSetupFixture(t *testing.T, companion bool) (*fixtureRelease, []byte) {
	t.Helper()
	f := newFixtureReleaseForTarget(t, "windows", "amd64")
	if companion {
		target := publicbundle.Target{OS: "windows", Arch: "amd64"}
		asset := publicbundle.CompanionAssetName(target)
		writeFixtureFile(t, filepath.Join(f.dir, asset), []byte("MZ companion fixture\n"), 0o755)
		writeFixtureFile(t, filepath.Join(f.dir, asset+publicbundle.SidecarSuffix), []byte("release-fingerprint\n"), 0o644)
	}
	f.addReleaseInfo(t, ReleaseInfo{
		Version: "v1.2.3", Revision: strings.Repeat("b", 40),
		Targets: []string{"windows/amd64"},
	})
	anchor, err := os.ReadFile(f.publicKeyPath)
	if err != nil {
		t.Fatal(err)
	}
	return f, anchor
}

func windowsFullSetupRequest(f *fixtureRelease, anchor []byte, home string) FullSetupRequest {
	req := fullSetupRequest(f, anchor, home)
	req.GOOS, req.GOARCH = "windows", "amd64"
	req.RunSetup = false
	return req
}

func installWindowsFullSetup(t *testing.T, companion bool) (*fixtureRelease, []byte, string, FullSetupPlan, FullSetupOutcome) {
	t.Helper()
	ctx := t.Context()
	f, anchor := windowsFullSetupFixture(t, companion)
	home := t.TempDir()
	req := windowsFullSetupRequest(f, anchor, home)
	plan, prepared, err := reviewPreparedFullSetup(ctx, req, anchor, fullSetupLookPath())
	if err != nil {
		t.Fatalf("review: %v", err)
	}
	prepared.close()
	if plan.State != "fresh" || len(plan.Blockers) != 0 {
		t.Fatalf("plan = %+v", plan)
	}
	outcome, err := confirmFullSetup(ctx, req, plan.ReviewSHA256, anchor, fullSetupLookPath())
	if err != nil {
		t.Fatalf("confirm: %v", err)
	}
	if !outcome.Complete || outcome.Verification.State != "ready" || !outcome.Verification.Ready || !outcome.Verification.Removal.Compatible {
		t.Fatalf("outcome = %+v", outcome)
	}
	return f, anchor, home, plan, outcome
}

func TestFullSetupWindowsCompanionReviewInstallOwnershipRemovalAndVerify(t *testing.T) {
	ctx := t.Context()
	target := publicbundle.Target{OS: "windows", Arch: "amd64"}
	legacy, legacyAnchor := windowsFullSetupFixture(t, false)
	legacyHome := t.TempDir()
	legacyPlan, legacyPrep, err := reviewPreparedFullSetup(ctx, windowsFullSetupRequest(legacy, legacyAnchor, legacyHome), legacyAnchor, fullSetupLookPath())
	if err != nil {
		t.Fatal(err)
	}
	legacyPrep.close()

	f, anchor, home, plan, _ := installWindowsFullSetup(t, true)
	asset := publicbundle.CompanionAssetName(target)
	companionPath := filepath.Join(plan.Location.InstallDir, publicbundle.WindowsCompanion)
	companionBytes, err := os.ReadFile(filepath.Join(f.dir, asset))
	if err != nil {
		t.Fatal(err)
	}
	sidecarPath := companionPath + publicbundle.SidecarSuffix
	sidecarBytes, err := os.ReadFile(filepath.Join(f.dir, asset+publicbundle.SidecarSuffix))
	if err != nil {
		t.Fatal(err)
	}
	installed, err := os.ReadFile(companionPath)
	if err != nil || string(installed) != string(companionBytes) {
		t.Fatalf("installed companion = %q, %v", installed, err)
	}
	installedSidecar, err := os.ReadFile(sidecarPath)
	if err != nil || string(installedSidecar) != string(sidecarBytes) {
		t.Fatalf("installed companion sidecar = %q, %v", installedSidecar, err)
	}
	// The Windows x64 review/install preview includes the exact companion
	// binary and sidecar bytes; the legacy release preview omits them.
	wantDelta := uint64(len(companionBytes) + len(sidecarBytes))
	if plan.Acquisition.LocalBytes != legacyPlan.Acquisition.LocalBytes+wantDelta || plan.Footprint.InstalledBytes != legacyPlan.Footprint.InstalledBytes+wantDelta {
		t.Fatalf("v2 preview = %+v / %+v; legacy = %+v / %+v", plan.Acquisition, plan.Footprint, legacyPlan.Acquisition, legacyPlan.Footprint)
	}
	assertInstalledRecordContains(t, home, companionPath, sidecarPath)

	companion, err := verifiedFullSetupCompanion(ctx, home, target, anchor)
	if err != nil || companion == nil {
		t.Fatalf("verified companion = %+v, %v", companion, err)
	}
	wantDigest, err := fileSHA256(companionPath)
	if err != nil || companion.SHA256 != wantDigest {
		t.Fatalf("companion digest = %q want %q (%v)", companion.SHA256, wantDigest, err)
	}
	if companion.Path != companionPath || companion.Asset != asset || companion.Version != "v1.2.3" ||
		companion.Revision != strings.Repeat("b", 40) || companion.ManifestSHA256 != plan.Release.ManifestSHA256 {
		t.Fatalf("companion identity = %+v", companion)
	}
	readiness, err := verifyFullSetupForTargetWithAnchor(ctx, home, fullSetupLookPath(), anchor, false, target)
	if err != nil || readiness.State != "ready" {
		t.Fatalf("readiness = %+v, %v", readiness, err)
	}
	foundCompanion := map[string]bool{}
	for _, check := range readiness.Checks {
		if strings.HasPrefix(check.ID, "companion-") {
			foundCompanion[check.ID] = check.OK
		}
	}
	if !foundCompanion["companion-binary"] || !foundCompanion["companion-sidecar"] {
		t.Fatalf("companion checks = %+v", readiness.Checks)
	}
	// Inspect is read-only and adds no files.
	evidenceBefore, _ := os.ReadDir(fullSetupEvidenceDir(home))
	again, err := verifiedFullSetupCompanion(ctx, home, target, anchor)
	if err != nil || again == nil || again.SHA256 != companion.SHA256 {
		t.Fatalf("second verify = %+v, %v", again, err)
	}
	evidenceAfter, _ := os.ReadDir(fullSetupEvidenceDir(home))
	if len(evidenceBefore) != len(evidenceAfter) {
		t.Fatalf("inspect changed evidence files: %d -> %d", len(evidenceBefore), len(evidenceAfter))
	}
}

func TestFullSetupWindowsLegacyV1WithoutCompanionIsValidAndUnavailable(t *testing.T) {
	ctx := t.Context()
	target := publicbundle.Target{OS: "windows", Arch: "amd64"}
	_, anchor, home, plan, _ := installWindowsFullSetup(t, false)
	companionPath := filepath.Join(plan.Location.InstallDir, publicbundle.WindowsCompanion)
	if _, err := os.Lstat(companionPath); !os.IsNotExist(err) {
		t.Fatalf("legacy install wrote companion: %v", err)
	}
	if companion, err := verifiedFullSetupCompanion(ctx, home, target, anchor); err != nil || companion != nil {
		t.Fatalf("legacy companion = %+v, %v", companion, err)
	}
	// A stray file with the companion name is never claimed or activated for a
	// legacy release that does not publish it.
	writeFixtureFile(t, companionPath, []byte("stray"), 0o755)
	writeFixtureFile(t, companionPath+publicbundle.SidecarSuffix, []byte("release-fingerprint\n"), 0o644)
	if companion, err := verifiedFullSetupCompanion(ctx, home, target, anchor); err != nil || companion != nil {
		t.Fatalf("stray legacy companion = %+v, %v", companion, err)
	}
}

func TestFullSetupWindowsCompanionRejectsTamperSymlinkAndSameSidecarText(t *testing.T) {
	ctx := t.Context()
	target := publicbundle.Target{OS: "windows", Arch: "amd64"}
	f, anchor, home, plan, _ := installWindowsFullSetup(t, true)
	asset := publicbundle.CompanionAssetName(target)
	companionPath := filepath.Join(plan.Location.InstallDir, publicbundle.WindowsCompanion)
	sidecarPath := companionPath + publicbundle.SidecarSuffix
	originalCompanion, err := os.ReadFile(companionPath)
	if err != nil {
		t.Fatal(err)
	}
	originalSidecar, err := os.ReadFile(sidecarPath)
	if err != nil {
		t.Fatal(err)
	}
	restore := func(path string, raw []byte, mode os.FileMode) {
		t.Helper()
		_ = os.Remove(path)
		if err := os.WriteFile(path, raw, mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	assertDamaged := func(id string) {
		t.Helper()
		readiness, err := verifyFullSetupForTargetWithAnchor(ctx, home, fullSetupLookPath(), anchor, false, target)
		if err != nil || readiness.State != "damaged" || !hasFullSetupBlocker(readiness.Blockers, "check-failed:"+id) {
			t.Fatalf("readiness = %+v, %v", readiness, err)
		}
		if companion, err := verifiedFullSetupCompanion(ctx, home, target, anchor); err == nil || companion != nil {
			t.Fatalf("tampered companion accepted: %+v, %v", companion, err)
		}
	}
	writeFixtureFile(t, companionPath, append(append([]byte(nil), originalCompanion...), []byte("tampered")...), 0o755)
	assertDamaged("companion-binary")
	restore(companionPath, originalCompanion, 0o755)

	// Same trimmed freshness text as the CLI sidecar is insufficient: the
	// on-disk bytes must match the signed companion sidecar asset digest.
	writeFixtureFile(t, sidecarPath, []byte(strings.TrimSpace("release-fingerprint\n")), 0o644)
	assertDamaged("companion-sidecar")
	restore(sidecarPath, originalSidecar, 0o644)

	if err := os.Remove(companionPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(f.dir, asset), companionPath); err != nil {
		t.Logf("symlink fixture unavailable: %v", err)
	} else {
		assertDamaged("companion-binary")
	}
	restore(companionPath, originalCompanion, 0o755)
	if err := os.Remove(sidecarPath); err != nil {
		t.Fatal(err)
	}
	assertDamaged("companion-sidecar")
	restore(sidecarPath, originalSidecar, 0o644)
	if companion, err := verifiedFullSetupCompanion(ctx, home, target, anchor); err != nil || companion == nil {
		t.Fatalf("restored companion = %+v, %v", companion, err)
	}
}

func TestFullSetupWindowsCompanionRejectsPartialOrMismatchedPublication(t *testing.T) {
	ctx := t.Context()
	target := publicbundle.Target{OS: "windows", Arch: "amd64"}
	asset := publicbundle.CompanionAssetName(target)
	t.Run("binary-only", func(t *testing.T) {
		f, anchor := windowsFullSetupFixture(t, false)
		writeFixtureFile(t, filepath.Join(f.dir, asset), []byte("companion"), 0o755)
		f.addReleaseInfo(t, ReleaseInfo{Version: "v1.2.3", Revision: strings.Repeat("b", 40), Targets: []string{"windows/amd64"}})
		req := windowsFullSetupRequest(f, anchor, t.TempDir())
		if _, _, err := reviewPreparedFullSetup(ctx, req, anchor, fullSetupLookPath()); err == nil || !strings.Contains(err.Error(), asset) {
			t.Fatalf("partial companion accepted: %v", err)
		}
	})
	t.Run("sidecar-only", func(t *testing.T) {
		f, anchor := windowsFullSetupFixture(t, false)
		writeFixtureFile(t, filepath.Join(f.dir, asset+publicbundle.SidecarSuffix), []byte("release-fingerprint\n"), 0o644)
		f.addReleaseInfo(t, ReleaseInfo{Version: "v1.2.3", Revision: strings.Repeat("b", 40), Targets: []string{"windows/amd64"}})
		req := windowsFullSetupRequest(f, anchor, t.TempDir())
		if _, _, err := reviewPreparedFullSetup(ctx, req, anchor, fullSetupLookPath()); err == nil || !strings.Contains(err.Error(), asset) {
			t.Fatalf("partial companion sidecar accepted: %v", err)
		}
	})
	t.Run("different-sidecar-bytes", func(t *testing.T) {
		f, anchor := windowsFullSetupFixture(t, true)
		writeFixtureFile(t, filepath.Join(f.dir, asset+publicbundle.SidecarSuffix), []byte("release-fingerprint"), 0o644)
		f.addReleaseInfo(t, ReleaseInfo{Version: "v1.2.3", Revision: strings.Repeat("b", 40), Targets: []string{"windows/amd64"}})
		req := windowsFullSetupRequest(f, anchor, t.TempDir())
		if _, _, err := reviewPreparedFullSetup(ctx, req, anchor, fullSetupLookPath()); err == nil || !strings.Contains(err.Error(), "build fingerprints") {
			t.Fatalf("mismatched companion sidecar accepted: %v", err)
		}
	})
}

func TestFullSetupWindowsCompanionRepairAndPreviousInstallationProtection(t *testing.T) {
	ctx := t.Context()
	target := publicbundle.Target{OS: "windows", Arch: "amd64"}
	f, anchor, home, plan, _ := installWindowsFullSetup(t, true)
	companionPath := filepath.Join(plan.Location.InstallDir, publicbundle.WindowsCompanion)
	original, err := os.ReadFile(companionPath)
	if err != nil {
		t.Fatal(err)
	}
	// Same exact release repair restores a damaged companion.
	writeFixtureFile(t, companionPath, []byte("damaged companion"), 0o755)
	req := windowsFullSetupRequest(f, anchor, home)
	repairPlan, repairPrep, err := reviewPreparedFullSetup(ctx, req, anchor, fullSetupLookPath())
	if err != nil {
		t.Fatal(err)
	}
	repairPrep.close()
	if repairPlan.State != "repairing" || len(repairPlan.Blockers) != 0 {
		t.Fatalf("repair plan = %+v", repairPlan)
	}
	outcome, err := confirmFullSetup(ctx, req, repairPlan.ReviewSHA256, anchor, fullSetupLookPath())
	if err != nil || !outcome.Complete || !outcome.Verification.Ready {
		t.Fatalf("repair outcome = %+v, %v", outcome, err)
	}
	restored, err := os.ReadFile(companionPath)
	if err != nil || string(restored) != string(original) {
		t.Fatalf("repair companion = %q, %v", restored, err)
	}

	// A different signed manifest for the same version/revision (for example a
	// legacy v1 manifest over a v2 installation) is refused before mutation.
	asset := publicbundle.CompanionAssetName(target)
	for _, name := range []string{asset, asset + publicbundle.SidecarSuffix} {
		if err := os.Remove(filepath.Join(f.dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	f.addReleaseInfo(t, ReleaseInfo{Version: "v1.2.3", Revision: strings.Repeat("b", 40), Targets: []string{"windows/amd64"}})
	blocked, blockedPrep, err := reviewPreparedFullSetup(ctx, req, anchor, fullSetupLookPath())
	if err != nil {
		t.Fatal(err)
	}
	blockedPrep.close()
	if blocked.State != "blocked" || !hasFullSetupBlocker(blocked.Blockers, "existing-installation") {
		t.Fatalf("different manifest plan = %+v", blocked)
	}
	if _, err := confirmFullSetup(ctx, req, blocked.ReviewSHA256, anchor, fullSetupLookPath()); err == nil || !strings.Contains(err.Error(), "existing-installation") {
		t.Fatalf("different manifest confirm accepted: %v", err)
	}
	// The prior v2 installation and evidence remain intact and verified.
	if companion, err := verifiedFullSetupCompanion(ctx, home, target, anchor); err != nil || companion == nil {
		t.Fatalf("prior companion changed = %+v, %v", companion, err)
	}
}

func TestInstallVerifiedFilePreservesPreviousDestinationOnTamper(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source")
	destination := filepath.Join(dir, "installed")
	writeFixtureFile(t, source, []byte("tampered bytes"), 0o755)
	writeFixtureFile(t, destination, []byte("previous installation"), 0o755)
	expected, err := fileSHA256(destination)
	if err != nil {
		t.Fatal(err)
	}
	asset := publicbundle.CompanionAssetName(publicbundle.Target{OS: "windows", Arch: "amd64"})
	manifest := Manifest{asset: expected}
	if err := installVerifiedFile(manifest, asset, source, destination, 0o755); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("tampered source accepted: %v", err)
	}
	raw, err := os.ReadFile(destination)
	if err != nil || string(raw) != "previous installation" {
		t.Fatalf("previous installation changed = %q, %v", raw, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") {
			t.Fatalf("staged temp file left behind: %s", entry.Name())
		}
	}
}
