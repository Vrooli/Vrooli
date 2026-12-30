package releaseinstall

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	nodestate "github.com/vrooli/platform-go/nodestate"
	repocontract "github.com/vrooli/repo-contract-go"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

func fullSetupFixture(t *testing.T) (*fixtureRelease, []byte) {
	t.Helper()
	f := newFixtureRelease(t)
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

func privateFixtureDir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o700); err != nil {
		t.Fatal(err)
	}
}

func fullSetupLookPath(missing ...string) func(string) (string, error) {
	missingSet := map[string]bool{}
	for _, name := range missing {
		missingSet[name] = true
	}
	return func(name string) (string, error) {
		if missingSet[name] {
			return "", errors.New("not found")
		}
		return "/fixture/bin/" + name, nil
	}
}

func withFullSetupSuccess(req FullSetupRequest) FullSetupRequest {
	req.RunSetup = true
	req.RunSetupCommand = func(context.Context, string, []string, []string, io.Reader, io.Writer, io.Writer) (int, error) {
		return 0, nil
	}
	return req
}

func fullSetupRequest(f *fixtureRelease, anchor []byte, home string) FullSetupRequest {
	return FullSetupRequest{
		Source:     FullSetupSource{ID: "signed", Files: f.dir},
		Version:    "v1.2.3",
		Revision:   strings.Repeat("b", 40),
		Publisher:  publisherFingerprint(anchor),
		Profile:    "development",
		Home:       home,
		InstallDir: filepath.Join(home, "bin"),
		RunSetup:   true,
	}
}

func TestFullSetupReviewConfirmVerifyReadinessAndRemovalCompatibility(t *testing.T) {
	ctx := t.Context()
	f, anchor := fullSetupFixture(t)
	home := t.TempDir()
	req := fullSetupRequest(f, anchor, home)
	lookPath := fullSetupLookPath()
	var setupPath string
	var setupArgs, setupEnv []string
	setupRuns := 0
	req.RunSetupCommand = func(_ context.Context, path string, args, env []string, _ io.Reader, _, _ io.Writer) (int, error) {
		setupRuns++
		setupPath, setupArgs, setupEnv = path, append([]string(nil), args...), append([]string(nil), env...)
		return 0, nil
	}
	plan, prepared, err := reviewPreparedFullSetup(ctx, req, anchor, lookPath)
	if err != nil {
		t.Fatalf("reviewPreparedFullSetup: %v", err)
	}
	prepared.close()
	if !plan.Supported || plan.State != "fresh" || len(plan.Blockers) != 0 || plan.ReviewSHA256 == "" {
		t.Fatalf("plan = %+v", plan)
	}
	if plan.Release.Version != "v1.2.3" || plan.Release.Revision != strings.Repeat("b", 40) ||
		plan.Release.Publisher != publisherFingerprint(anchor) || plan.Release.SourceDigest != f.sourceDigest ||
		plan.Release.Channel != ChannelRelease || plan.Release.Dirty {
		t.Fatalf("release = %+v", plan.Release)
	}
	if plan.Profile.Name != "development" || !plan.Selection.InstallSource || !plan.Selection.ResourceArtifacts || !plan.Selection.RunSetup {
		t.Fatalf("selection = %+v profile = %+v", plan.Selection, plan.Profile)
	}
	if plan.Acquisition.LocalBytes == 0 || plan.Acquisition.DownloadBytes != 0 || plan.Acquisition.TotalBytes == 0 {
		t.Fatalf("acquisition = %+v", plan.Acquisition)
	}
	if plan.Footprint.SourceExpandedBytes == 0 || len(plan.Footprint.Volumes) == 0 || len(plan.Footprint.Unknowns) < 2 {
		t.Fatalf("footprint = %+v", plan.Footprint)
	}
	foundWindows := false
	for _, boundary := range plan.ApprovalBoundaries {
		if boundary.Included || !boundary.RequiresSeparateApproval {
			t.Fatalf("boundary = %+v", boundary)
		}
		if boundary.Code == "windows-registration" {
			foundWindows = true
		}
	}
	if foundWindows != (runtime.GOOS == "windows") {
		t.Fatalf("windows boundary = %v", foundWindows)
	}
	for _, name := range []string{plan.Location.InstallDir, ReceiptPath(home), plan.Location.SourceDir} {
		if _, err := os.Lstat(name); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("review changed %s: %v", name, err)
		}
	}
	if _, err := confirmFullSetup(ctx, req, strings.Repeat("0", 64), anchor, lookPath); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("wrong digest error = %v", err)
	}
	otherLocation := req
	otherLocation.InstallDir = filepath.Join(home, "other-bin")
	if _, err := confirmFullSetup(ctx, otherLocation, plan.ReviewSHA256, anchor, lookPath); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("changed location error = %v", err)
	}
	otherProfile := req
	otherProfile.Profile = "production"
	if _, err := confirmFullSetup(ctx, otherProfile, plan.ReviewSHA256, anchor, lookPath); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("changed profile error = %v", err)
	}
	otherCost := req
	otherCost.NoResources = true
	if _, err := confirmFullSetup(ctx, otherCost, plan.ReviewSHA256, anchor, lookPath); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("changed selection cost error = %v", err)
	}
	otherSource := req
	otherSource.Source.ID = "other-source"
	if _, err := confirmFullSetup(ctx, otherSource, plan.ReviewSHA256, anchor, lookPath); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("changed branch error = %v", err)
	}
	if _, err := confirmFullSetup(ctx, req, "", anchor, lookPath); err == nil || !strings.Contains(err.Error(), "reviewed full setup digest") {
		t.Fatalf("missing approval error = %v", err)
	}
	if setupRuns != 0 {
		t.Fatal("stale confirmation ran setup")
	}
	outcome, err := confirmFullSetup(ctx, req, plan.ReviewSHA256, anchor, lookPath)
	if err != nil {
		t.Fatalf("confirmFullSetup: %v", err)
	}
	if !outcome.Complete || !outcome.SetupRan || outcome.SetupExitCode != 0 || outcome.Plan.ReviewSHA256 != plan.ReviewSHA256 {
		t.Fatalf("outcome = %+v", outcome)
	}
	if !outcome.Verification.Ready || !outcome.Verification.FullHost || outcome.Verification.State != "ready" || len(outcome.Verification.MissingDependencies) != 0 {
		t.Fatalf("readiness = %+v", outcome.Verification)
	}
	if !outcome.Verification.Removal.Compatible || len(outcome.Verification.Removal.MissingOwnership) != 0 {
		t.Fatalf("removal readiness = %+v", outcome.Verification.Removal)
	}
	if setupRuns != 1 || setupPath != outcome.Result.BinaryPath || strings.Join(setupArgs, " ") != "setup account --profile development" {
		t.Fatalf("setup runs=%d path=%q args=%v", setupRuns, setupPath, setupArgs)
	}
	envMatches := false
	for _, entry := range setupEnv {
		if entry == "VROOLI_SOURCE_ROOT="+plan.Location.SourceDir {
			envMatches = true
		}
	}
	if !envMatches {
		t.Fatalf("setup env missing source root: %v", setupEnv)
	}
	cli, _, _ := publicbundle.Paths(publicbundle.Target{OS: runtime.GOOS, Arch: runtime.GOARCH}, false)
	expectedBinary := filepath.Join(plan.Location.InstallDir, cli)
	if outcome.Result.BinaryPath != expectedBinary || outcome.Result.SourceRoot != plan.Location.SourceDir {
		t.Fatalf("result = %+v", outcome.Result)
	}
	receipt, found, err := ReadReceipt(home)
	if err != nil || !found {
		t.Fatalf("receipt found=%v err=%v", found, err)
	}
	if receipt.Version != "v1.2.3" || receipt.Revision != strings.Repeat("b", 40) ||
		receipt.SetupProfile != "development" || receipt.CLIOnly || receipt.Runtime != nil ||
		receipt.SourceDigest != f.sourceDigest || receipt.SourceRoot != plan.Location.SourceDir ||
		receipt.InstallDir != plan.Location.InstallDir || receipt.BinaryPath != expectedBinary {
		t.Fatalf("receipt = %+v", receipt)
	}
	marker, err := os.ReadFile(filepath.Join(plan.Location.SourceDir, "source-marker"))
	if err != nil || string(marker) != "source revision one\n" {
		t.Fatalf("source marker = %q, %v", marker, err)
	}
	artifact := filepath.Join(nodestate.RuntimeArtifactsDir(home), "vault", "1.17.6", f.vaultAsset)
	if info, err := os.Stat(artifact); err != nil || info.Size() == 0 {
		t.Fatalf("resource artifact = %v, %v", info, err)
	}
	verify, err := verifyFullSetup(ctx, home, lookPath)
	if err != nil || !verify.FullHost || !verify.Ready || verify.State != "ready" {
		t.Fatalf("verifyFullSetup = %+v, %v", verify, err)
	}
	if _, err := reviewRuntimeRemoval(ctx, home, publicbundle.Target{OS: "windows", Arch: "amd64"}, anchor); err == nil || !strings.Contains(err.Error(), "source installation") {
		t.Fatalf("runtime removal did not keep source separate: %v", err)
	}
	if entries, err := os.ReadDir(repocontract.SourceCacheRoot(home)); err == nil {
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), fullSetupQuarantinePrefix) {
				t.Fatalf("quarantine left behind: %s", entry.Name())
			}
		}
	}
	if _, err := os.Lstat(fullSetupPendingPath(home)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pending record left behind: %v", err)
	}
}

func TestFullSetupReviewRefusesInvalidPinsProfilesTrustAndTampering(t *testing.T) {
	ctx := t.Context()
	f, anchor := fullSetupFixture(t)
	base := fullSetupRequest(f, anchor, t.TempDir())
	lookPath := fullSetupLookPath()
	for name, mutate := range map[string]func(*FullSetupRequest){
		"minimal":   func(r *FullSetupRequest) { r.Profile = "minimal" },
		"publisher": func(r *FullSetupRequest) { r.Publisher = "sha256:" + strings.Repeat("0", 64) },
		"revision":  func(r *FullSetupRequest) { r.Revision = strings.Repeat("c", 40) },
		"redirection": func(r *FullSetupRequest) {
			r.Source.Files = filepath.Join(f.dir, "..")
		},
	} {
		t.Run(name, func(t *testing.T) {
			req := base
			mutate(&req)
			if _, _, err := reviewPreparedFullSetup(ctx, req, anchor, lookPath); err == nil {
				t.Fatal("invalid request accepted")
			}
		})
	}
	if _, _, err := reviewPreparedFullSetup(ctx, base, []byte("another anchor"), lookPath); err == nil || !strings.Contains(err.Error(), "public key") {
		t.Fatalf("substituted anchor error = %v", err)
	}
	if _, err := ReviewFullSetup(ctx, base); err == nil || !strings.Contains(err.Error(), "public key") {
		t.Fatalf("public operator accepted fixture trust: %v", err)
	}
	windowsBoundaries := fullSetupApprovalBoundaries(publicbundle.Target{OS: "windows", Arch: "amd64"})
	foundWindows := false
	for _, boundary := range windowsBoundaries {
		if boundary.Code == "windows-registration" && !boundary.Included && boundary.RequiresSeparateApproval {
			foundWindows = true
		}
	}
	if !foundWindows {
		t.Fatalf("windows approval boundary missing: %+v", windowsBoundaries)
	}
	f2, anchor2 := fullSetupFixture(t)
	archive := filepath.Join(f2.dir, SourceAsset)
	raw, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(archive, append(raw, 1), 0o644); err != nil {
		t.Fatal(err)
	}
	req := fullSetupRequest(f2, anchor2, t.TempDir())
	if _, _, err := reviewPreparedFullSetup(ctx, req, anchor2, lookPath); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("tampered source error = %v", err)
	}
}

func TestFullSetupRemoteDownloadSeamAndUnsupportedTarget(t *testing.T) {
	ctx := t.Context()
	f, anchor := fullSetupFixture(t)
	home := t.TempDir()
	req := fullSetupRequest(f, anchor, home)
	req.Source = FullSetupSource{ID: "signed", ReleaseURL: "https://fixture.invalid/release/v1.2.3"}
	req = withFullSetupSuccess(req)
	req.Download = func(assetURL, path string) error {
		if !strings.HasPrefix(assetURL, "https://fixture.invalid/release/v1.2.3/") {
			return errors.New("unexpected release address")
		}
		raw, err := os.ReadFile(filepath.Join(f.dir, filepath.Base(assetURL)))
		if err != nil {
			return err
		}
		return os.WriteFile(path, raw, 0o600)
	}
	plan, prepared, err := reviewPreparedFullSetup(ctx, req, anchor, fullSetupLookPath())
	if err != nil {
		t.Fatal(err)
	}
	prepared.close()
	if plan.Acquisition.DownloadBytes == 0 || plan.Acquisition.LocalBytes != 0 || plan.Location.ReleaseURL != req.Source.ReleaseURL {
		t.Fatalf("plan = %+v", plan)
	}
	outcome, err := confirmFullSetup(ctx, req, plan.ReviewSHA256, anchor, fullSetupLookPath())
	if err != nil || !outcome.Complete || !outcome.Verification.Ready {
		t.Fatalf("remote confirm outcome=%+v err=%v", outcome, err)
	}
	unsupported := fullSetupRequest(f, anchor, t.TempDir())
	unsupported.GOOS, unsupported.GOARCH = "freebsd", "amd64"
	blockedPlan, blockedPrep, err := reviewPreparedFullSetup(ctx, unsupported, anchor, fullSetupLookPath())
	if err != nil {
		t.Fatal(err)
	}
	blockedPrep.close()
	if blockedPlan.Supported || blockedPlan.State != "blocked" || len(blockedPlan.Blockers) == 0 || blockedPlan.Blockers[0].Code != "unsupported-target" {
		t.Fatalf("unsupported plan = %+v", blockedPlan)
	}
	if _, err := confirmFullSetup(ctx, unsupported, blockedPlan.ReviewSHA256, anchor, fullSetupLookPath()); err == nil || !strings.Contains(err.Error(), "unsupported-target") {
		t.Fatalf("unsupported confirm error = %v", err)
	}
}

func TestFullSetupCollisionProtectionPreservesExistingAndManagedState(t *testing.T) {
	ctx := t.Context()
	f, anchor := fullSetupFixture(t)
	lookPath := fullSetupLookPath()
	for name, setup := range map[string]func(*testing.T, string){
		"managed-runtime": func(t *testing.T, home string) {
			receipt := Receipt{Version: "v1.2.3", Revision: strings.Repeat("b", 40), Runtime: &repocontract.InstalledRuntime{ManifestSHA256: strings.Repeat("a", 64), Binding: "binding", OS: "windows", Arch: "amd64"}}
			if _, err := writeReceipt(home, receipt); err != nil {
				t.Fatal(err)
			}
		},
		"cli-only-receipt": func(t *testing.T, home string) {
			if _, err := writeReceipt(home, Receipt{Version: "v1.2.3", CLIOnly: true, SetupProfile: "minimal"}); err != nil {
				t.Fatal(err)
			}
		},
		"source-pointer": func(t *testing.T, home string) {
			if err := writeSourceRootPointer(home, filepath.Join(home, "existing-checkout")); err != nil {
				t.Fatal(err)
			}
		},
		"install-dir-occupied": func(t *testing.T, home string) {
			if err := os.MkdirAll(filepath.Join(home, "bin"), 0o755); err != nil {
				t.Fatal(err)
			}
			writeFixtureFile(t, filepath.Join(home, "bin", "foreign.txt"), []byte("mine"), 0o644)
		},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			setup(t, home)
			req := fullSetupRequest(f, anchor, home)
			plan, prepared, err := reviewPreparedFullSetup(ctx, req, anchor, lookPath)
			if err != nil {
				t.Fatal(err)
			}
			prepared.close()
			if plan.State != "blocked" || len(plan.Blockers) == 0 {
				t.Fatalf("plan = %+v", plan)
			}
			if _, err := confirmFullSetup(ctx, req, plan.ReviewSHA256, anchor, lookPath); err == nil || !strings.Contains(err.Error(), "blocked") {
				t.Fatalf("confirm error = %v", err)
			}
		})
	}
}

func TestFullSetupPartialRecoveryQuarantinesOwnSourceTreeAndRefusesStalePending(t *testing.T) {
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
	sourceRoot := plan.Location.SourceDir
	privateFixtureDir(t, filepath.Join(home, ".vrooli"))
	if err := os.MkdirAll(sourceRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, filepath.Join(sourceRoot, "go.mod"), []byte("module tampered\n"), 0o644)
	writeFixtureFile(t, filepath.Join(sourceRoot, "source-marker"), []byte("stale partial\n"), 0o644)
	pending := fullSetupPending{
		SchemaVersion: FullSetupSchemaVersion, ReviewSHA256: plan.ReviewSHA256, Version: "v1.2.3",
		SourceDigest: f.sourceDigest, Profile: "development", InstallDir: plan.Location.InstallDir, SourceRoot: sourceRoot,
	}
	if err := writeFullSetupPending(home, pending); err != nil {
		t.Fatal(err)
	}
	again, againPrep, err := reviewPreparedFullSetup(ctx, req, anchor, lookPath)
	if err != nil {
		t.Fatal(err)
	}
	againPrep.close()
	if again.State != "recovering" || again.ReviewSHA256 != plan.ReviewSHA256 || len(again.Blockers) != 0 {
		t.Fatalf("recovery plan = %+v", again)
	}
	changedBranch := req
	changedBranch.Profile = "production"
	blockedBranch, blockedBranchPrep, err := reviewPreparedFullSetup(ctx, changedBranch, anchor, lookPath)
	if err != nil {
		t.Fatal(err)
	}
	blockedBranchPrep.close()
	if blockedBranch.State != "blocked" || !hasFullSetupBlocker(blockedBranch.Blockers, "different-full-setup-in-progress") {
		t.Fatalf("changed branch recovery plan = %+v", blockedBranch)
	}
	if _, err := confirmFullSetup(ctx, changedBranch, plan.ReviewSHA256, anchor, lookPath); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("changed branch reattempt error = %v", err)
	}
	outcome, err := confirmFullSetup(ctx, req, plan.ReviewSHA256, anchor, lookPath)
	if err != nil || !outcome.Complete || !outcome.Verification.Ready {
		t.Fatalf("recovery confirm outcome=%+v err=%v", outcome, err)
	}
	marker, err := os.ReadFile(filepath.Join(sourceRoot, "source-marker"))
	if err != nil || string(marker) != "source revision one\n" {
		t.Fatalf("recovered source marker = %q, %v", marker, err)
	}
	if _, err := os.Lstat(fullSetupPendingPath(home)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pending cleared: %v", err)
	}
	explicitHome := t.TempDir()
	explicitReq := withFullSetupSuccess(fullSetupRequest(f, anchor, explicitHome))
	explicitReq.SourceDir = filepath.Join(explicitHome, "chosen", "Vrooli")
	explicitPlan, explicitPrep, err := reviewPreparedFullSetup(ctx, explicitReq, anchor, lookPath)
	if err != nil {
		t.Fatal(err)
	}
	explicitPrep.close()
	if err := os.MkdirAll(explicitReq.SourceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, filepath.Join(explicitReq.SourceDir, "source-marker"), []byte("stale explicit\n"), 0o644)
	if err := writeFullSetupPending(explicitHome, fullSetupPending{
		SchemaVersion: FullSetupSchemaVersion, ReviewSHA256: explicitPlan.ReviewSHA256, Version: "v1.2.3",
		SourceDigest: f.sourceDigest, Profile: "development", InstallDir: explicitPlan.Location.InstallDir, SourceRoot: explicitReq.SourceDir,
	}); err != nil {
		t.Fatal(err)
	}
	explicitAgain, explicitAgainPrep, err := reviewPreparedFullSetup(ctx, explicitReq, anchor, lookPath)
	if err != nil || explicitAgain.State != "recovering" || len(explicitAgain.Blockers) != 0 {
		t.Fatalf("explicit recovery plan=%+v err=%v", explicitAgain, err)
	}
	explicitAgainPrep.close()
	explicitOutcome, err := confirmFullSetup(ctx, explicitReq, explicitPlan.ReviewSHA256, anchor, lookPath)
	if err != nil || !explicitOutcome.Complete || !explicitOutcome.Verification.Ready {
		t.Fatalf("explicit recovery outcome=%+v err=%v", explicitOutcome, err)
	}
	marker, err = os.ReadFile(filepath.Join(explicitReq.SourceDir, "source-marker"))
	if err != nil || string(marker) != "source revision one\n" {
		t.Fatalf("explicit recovered marker=%q err=%v", marker, err)
	}
	entries, err := os.ReadDir(filepath.Dir(explicitReq.SourceDir))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), fullSetupQuarantinePrefix) {
			t.Fatalf("explicit quarantine left behind: %s", entry.Name())
		}
	}
	staleHome := t.TempDir()
	staleReq := fullSetupRequest(f, anchor, staleHome)
	staleReq.RunSetup = false
	stalePlan, stalePrep, err := reviewPreparedFullSetup(ctx, staleReq, anchor, lookPath)
	if err != nil {
		t.Fatal(err)
	}
	stalePrep.close()
	if err := writeFullSetupPending(staleHome, fullSetupPending{
		SchemaVersion: FullSetupSchemaVersion, ReviewSHA256: strings.Repeat("f", 64), Version: "v1.2.3",
		SourceDigest: f.sourceDigest, Profile: "development", InstallDir: stalePlan.Location.InstallDir, SourceRoot: stalePlan.Location.SourceDir,
	}); err != nil {
		t.Fatal(err)
	}
	blocked, blockedPrep, err := reviewPreparedFullSetup(ctx, staleReq, anchor, lookPath)
	if err != nil {
		t.Fatal(err)
	}
	blockedPrep.close()
	if blocked.State != "blocked" || !hasFullSetupBlocker(blocked.Blockers, "different-full-setup-in-progress") {
		t.Fatalf("stale pending plan = %+v", blocked)
	}
	if _, err := confirmFullSetup(ctx, staleReq, blocked.ReviewSHA256, anchor, lookPath); err == nil || !strings.Contains(err.Error(), "different-full-setup-in-progress") {
		t.Fatalf("stale pending confirm error = %v", err)
	}
}

func hasFullSetupBlocker(blockers []FullSetupBlocker, code string) bool {
	for _, blocker := range blockers {
		if blocker.Code == code {
			return true
		}
	}
	return false
}

func TestFullSetupStateFilesArePrivateAndPublicDirectoriesFailClosed(t *testing.T) {
	ctx := t.Context()
	if runtime.GOOS != "windows" {
		publicHome := t.TempDir()
		public := filepath.Join(publicHome, ".vrooli")
		if err := os.MkdirAll(public, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(public, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := writeReceipt(publicHome, Receipt{Version: "v1.0.0"}); err == nil || !strings.Contains(err.Error(), "group or other permissions") {
			t.Fatalf("public receipt dir accepted: %v", err)
		}
		if err := writeSourceRootPointer(publicHome, filepath.Join(publicHome, "checkout")); err == nil || !strings.Contains(err.Error(), "group or other permissions") {
			t.Fatalf("public source pointer dir accepted: %v", err)
		}
		if _, err := os.Lstat(ReceiptPath(publicHome)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("receipt was written into public dir: %v", err)
		}
		if _, err := os.Lstat(repocontract.SourceRootPointerPath(publicHome)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("source pointer was written into public dir: %v", err)
		}
		if info, err := os.Stat(public); err != nil || info.Mode().Perm()&0o077 == 0 {
			t.Fatalf("public directory was silently repaired or changed: %+v, %v", info, err)
		}
		f, anchor := fullSetupFixture(t)
		req := fullSetupRequest(f, anchor, publicHome)
		req.RunSetup = false
		plan, prepared, err := reviewPreparedFullSetup(ctx, req, anchor, fullSetupLookPath())
		if err != nil {
			t.Fatal(err)
		}
		prepared.close()
		if _, err := confirmFullSetup(ctx, req, plan.ReviewSHA256, anchor, fullSetupLookPath()); err == nil || !strings.Contains(err.Error(), "group or other permissions") {
			t.Fatalf("confirm accepted public state directory: %v", err)
		}
		if _, err := os.Lstat(req.InstallDir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("confirm changed install dir under public state: %v", err)
		}
		if _, err := os.Lstat(fullSetupPendingPath(publicHome)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("confirm wrote pending marker under public state: %v", err)
		}
	}
	privateHome := t.TempDir()
	if _, err := writeReceipt(privateHome, Receipt{Version: "v1.0.0"}); err != nil {
		t.Fatalf("private receipt: %v", err)
	}
	if err := writeSourceRootPointer(privateHome, filepath.Join(privateHome, "checkout")); err != nil {
		t.Fatalf("private source pointer: %v", err)
	}
	if runtime.GOOS != "windows" {
		for _, path := range []string{filepath.Join(privateHome, ".vrooli"), ReceiptPath(privateHome), repocontract.SourceRootPointerPath(privateHome)} {
			info, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm()&0o077 != 0 {
				t.Fatalf("private state permissions for %s = %v", path, info.Mode().Perm())
			}
		}
	}
}

func TestFullSetupHonestTypedReadinessForMissingDependenciesAndPartialInstalls(t *testing.T) {
	ctx := t.Context()
	f, anchor := fullSetupFixture(t)
	home := t.TempDir()
	req := withFullSetupSuccess(fullSetupRequest(f, anchor, home))
	missing := fullSetupLookPath("pnpm")
	plan, prepared, err := reviewPreparedFullSetup(ctx, req, anchor, missing)
	if err != nil {
		t.Fatal(err)
	}
	prepared.close()
	found := false
	for _, dep := range plan.Dependencies {
		if dep.Name == "pnpm" && !dep.Present {
			found = true
		}
	}
	if !found {
		t.Fatalf("dependencies = %+v", plan.Dependencies)
	}
	outcome, err := confirmFullSetup(ctx, req, plan.ReviewSHA256, anchor, missing)
	if err != nil {
		t.Fatalf("confirm with missing dependency: %v", err)
	}
	if !outcome.Complete || outcome.Verification.State != "installed" || outcome.Verification.FullHost || outcome.Verification.Ready {
		t.Fatalf("outcome = %+v", outcome)
	}
	if len(outcome.Verification.MissingDependencies) != 1 || outcome.Verification.MissingDependencies[0] != "pnpm" || !hasFullSetupBlocker(outcome.Verification.Blockers, "missing-dependency:pnpm") {
		t.Fatalf("readiness = %+v", outcome.Verification)
	}
	verify, err := verifyFullSetup(ctx, home, missing)
	if err != nil || verify.State != "installed" || verify.FullHost || verify.Ready {
		t.Fatalf("verify = %+v, %v", verify, err)
	}
	// A damaged installed file is reported separately from missing tools.
	_, bridgeName, _ := publicbundle.Paths(publicbundle.Target{OS: runtime.GOOS, Arch: runtime.GOARCH}, false)
	if err := os.Remove(filepath.Join(plan.Location.InstallDir, bridgeName)); err != nil {
		t.Fatal(err)
	}
	damaged, err := verifyFullSetup(ctx, home, missing)
	if err != nil || damaged.State != "damaged" || damaged.FullHost || damaged.Ready || !hasFullSetupBlocker(damaged.Blockers, "check-failed:bridge-cli") {
		t.Fatalf("damaged verify = %+v, %v", damaged, err)
	}

	empty := t.TempDir()
	absent, err := verifyFullSetup(ctx, empty, fullSetupLookPath())
	if err != nil || absent.State != "absent" || absent.FullHost || absent.Ready {
		t.Fatalf("absent = %+v, %v", absent, err)
	}
	cliHome := t.TempDir()
	cli, _, _ := publicbundle.Paths(publicbundle.Target{OS: runtime.GOOS, Arch: runtime.GOARCH}, false)
	writeFixtureFile(t, filepath.Join(publicbundle.RuntimeBinDir(cliHome), cli), []byte("cli only"), 0o755)
	cliOnly, err := verifyFullSetup(ctx, cliHome, fullSetupLookPath())
	if err != nil || cliOnly.State != "partial" || cliOnly.FullHost || cliOnly.Ready || !hasFullSetupBlocker(cliOnly.Blockers, "cli-only-installation") {
		t.Fatalf("cli only = %+v, %v", cliOnly, err)
	}
	sourceHome := t.TempDir()
	if err := writeSourceRootPointer(sourceHome, filepath.Join(sourceHome, "checkout")); err != nil {
		t.Fatal(err)
	}
	extracted, err := verifyFullSetup(ctx, sourceHome, fullSetupLookPath())
	if err != nil || extracted.State != "partial" || extracted.FullHost || extracted.Ready || !hasFullSetupBlocker(extracted.Blockers, "extracted-sources-only") {
		t.Fatalf("extracted sources = %+v, %v", extracted, err)
	}
	managedHome := t.TempDir()
	if _, err := writeReceipt(managedHome, Receipt{Version: "v1.2.3", Runtime: &repocontract.InstalledRuntime{ManifestSHA256: strings.Repeat("a", 64), Binding: "binding", OS: "windows", Arch: "amd64"}}); err != nil {
		t.Fatal(err)
	}
	managed, err := verifyFullSetup(ctx, managedHome, fullSetupLookPath())
	if err != nil || managed.State != "managed-minimal" || managed.FullHost || managed.Ready || !hasFullSetupBlocker(managed.Blockers, "managed-runtime-preserved") {
		t.Fatalf("managed minimal = %+v, %v", managed, err)
	}
}
