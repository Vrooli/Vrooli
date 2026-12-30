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
	"time"

	nodestate "github.com/vrooli/platform-go/nodestate"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/artifactlease"
	"github.com/vrooli/vrooli/internal/artifactledger"
	"github.com/vrooli/vrooli/internal/cliinstall"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

func reviewUpgradePlan(ctx context.Context, request FullSetupRequest, anchor []byte, lookPath func(string) (string, error)) (FullSetupTransitionPlan, error) {
	plan, prepared, err := reviewFullSetupUpgrade(ctx, request, anchor, lookPath)
	if prepared != nil {
		prepared.close()
	}
	return plan, err
}

func reviewRollbackPlan(ctx context.Context, home string, anchor []byte, lookPath func(string) (string, error)) (FullSetupTransitionPlan, error) {
	state, err := inspectFullSetupRollback(ctx, home, anchor, lookPath)
	return state.plan, err
}

func reviewOrdinaryPlan(ctx context.Context, request FullSetupRequest, anchor []byte, lookPath func(string) (string, error)) (FullSetupPlan, error) {
	plan, prepared, err := reviewPreparedFullSetup(ctx, request, anchor, lookPath)
	if prepared != nil {
		prepared.close()
	}
	return plan, err
}

const (
	transitionRevA = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	transitionRevB = "cccccccccccccccccccccccccccccccccccccccc"
)

func transitionCLIName() string {
	cli, _, _ := publicbundle.Paths(publicbundle.Target{OS: runtime.GOOS, Arch: runtime.GOARCH}, false)
	return cli
}

func transitionFixture(t *testing.T, base *fixtureRelease, version, revision, marker, extraResourceVersion string) *fixtureRelease {
	t.Helper()
	dir := t.TempDir()
	b := &fixtureRelease{
		dir: dir, targetOS: base.targetOS, targetArch: base.targetArch,
		asset: base.asset, sidecarAsset: base.sidecarAsset, vaultAsset: base.vaultAsset,
		sourceRootName: base.sourceRootName, privateKey: base.privateKey,
	}
	b.binaryPath = filepath.Join(dir, b.asset)
	b.sidecarPath = filepath.Join(dir, b.sidecarAsset)
	b.manifestPath = filepath.Join(dir, ManifestAsset)
	b.signaturePath = filepath.Join(dir, SignatureAsset)
	b.publicKeyPath = filepath.Join(dir, PublicKeyAsset)
	entries, err := os.ReadDir(base.dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(base.dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		info, err := entry.Info()
		if err != nil {
			t.Fatal(err)
		}
		writeFixtureFile(t, filepath.Join(dir, entry.Name()), raw, info.Mode().Perm())
	}
	script, err := os.ReadFile(base.binaryPath)
	if err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, b.binaryPath, append(script, []byte("# upgraded release\n")...), 0o755)
	archive := filepath.Join(dir, SourceAsset)
	writeSourceArchive(t, archive, []tarFixtureEntry{
		{name: "Vrooli/go.mod", body: "module github.com/vrooli/vrooli\n", mode: 0o644},
		{name: "Vrooli/source-marker", body: marker, mode: 0o644},
	})
	digest, err := fileSHA256(archive)
	if err != nil {
		t.Fatal(err)
	}
	b.sourceDigest = digest
	if extraResourceVersion != "" {
		extraAsset := "vault_extra_" + b.targetOS + "_" + b.targetArch
		writeFixtureFile(t, filepath.Join(dir, extraAsset), []byte("extra resource artifact\n"), 0o644)
		index := "vault\t1.17.6\t" + b.targetOS + "\t" + b.targetArch + "\t" + b.vaultAsset + "\n" +
			"vault\t" + extraResourceVersion + "\t" + b.targetOS + "\t" + b.targetArch + "\t" + extraAsset + "\n"
		writeFixtureFile(t, filepath.Join(dir, ResourceIndexAsset), []byte(index), 0o644)
	}
	b.addReleaseInfo(t, ReleaseInfo{
		Version: version, Revision: revision,
		Targets: []string{runtime.GOOS + "/" + runtime.GOARCH},
	})
	return b
}

func installTransitionBase(t *testing.T, f *fixtureRelease, anchor []byte, home string) FullSetupRequest {
	t.Helper()
	req := withFullSetupSuccess(fullSetupRequest(f, anchor, home))
	req.InstallDir = filepath.Join(home, "bin")
	plan, prepared, err := reviewPreparedFullSetup(t.Context(), req, anchor, fullSetupLookPath())
	if err != nil {
		t.Fatal(err)
	}
	prepared.close()
	if plan.State != "fresh" || len(plan.Blockers) != 0 {
		t.Fatalf("install plan = %+v", plan)
	}
	outcome, err := confirmFullSetup(t.Context(), req, plan.ReviewSHA256, anchor, fullSetupLookPath())
	if err != nil || !outcome.Complete || !outcome.Verification.Ready {
		t.Fatalf("install outcome=%+v err=%v", outcome, err)
	}
	return req
}

func upgradeRequest(req FullSetupRequest, f *fixtureRelease, anchor []byte, version, revision string) FullSetupRequest {
	next := req
	next.Source = FullSetupSource{ID: "signed", Files: f.dir}
	next.Version = version
	next.Revision = revision
	next.Publisher = publisherFingerprint(anchor)
	next = withFullSetupSuccess(next)
	return next
}

func writeTransitionUserWork(t *testing.T, home string) map[string]string {
	t.Helper()
	work := map[string]string{
		filepath.Join(home, ".vrooli", "apps", "notes", "keep.txt"):   "made by the person\n",
		filepath.Join(home, ".vrooli", "data", "records", "keep.txt"): "saved data\n",
		filepath.Join(home, "bin", "unrelated.txt"):                   "unrelated file\n",
	}
	for path, body := range work {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return work
}

func assertTransitionUserWork(t *testing.T, work map[string]string) {
	t.Helper()
	for path, body := range work {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != body {
			t.Fatalf("preserved work %s = %q, %v", path, got, err)
		}
	}
}

func TestFullSetupUpgradeAndRollbackReviewConfirm(t *testing.T) {
	ctx := t.Context()
	f, anchor := fullSetupFixture(t)
	home := t.TempDir()
	req := installTransitionBase(t, f, anchor, home)
	work := writeTransitionUserWork(t, home)
	binaryPath := filepath.Join(home, "bin", transitionCLIName())
	beforeBinary, err := os.ReadFile(binaryPath)
	if err != nil {
		t.Fatal(err)
	}
	b := transitionFixture(t, f, "v1.3.0", transitionRevB, "source revision two\n", "1.18.0")
	reqB := upgradeRequest(req, b, anchor, "v1.3.0", transitionRevB)

	// Ordinary full setup still refuses replacing a different installed release.
	ordinary, prepared, err := reviewPreparedFullSetup(ctx, reqB, anchor, fullSetupLookPath())
	if err != nil {
		t.Fatal(err)
	}
	prepared.close()
	if ordinary.State != "blocked" || !hasFullSetupBlocker(ordinary.Blockers, "existing-installation") {
		t.Fatalf("ordinary plan = %+v", ordinary)
	}
	if _, err := confirmFullSetup(ctx, reqB, ordinary.ReviewSHA256, anchor, fullSetupLookPath()); err == nil || !strings.Contains(err.Error(), "blocked") {
		t.Fatalf("ordinary confirm error = %v", err)
	}

	plan, err := reviewUpgradePlan(ctx, reqB, anchor, fullSetupLookPath())
	if err != nil {
		t.Fatal(err)
	}
	if plan.Operation != fullSetupOpUpgrade || plan.State != "ready" || !plan.Supported || len(plan.Blockers) != 0 ||
		plan.From.Version != "v1.2.3" || plan.Release.Version != "v1.3.0" ||
		plan.CurrentGeneration.SnapshotSHA256 == "" || plan.RetainedGeneration.ManifestSHA256 != plan.From.ManifestSHA256 ||
		plan.ReviewSHA256 == "" {
		t.Fatalf("upgrade plan = %+v", plan)
	}
	if _, err := confirmFullSetupUpgrade(ctx, reqB, strings.Repeat("0", 64), anchor, fullSetupLookPath()); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("stale upgrade error = %v", err)
	}
	if _, err := os.Lstat(fullSetupTransitionPlanPath(home)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale upgrade left transition marker: %v", err)
	}
	beforeBinaryAfterStale, err := os.ReadFile(binaryPath)
	if err != nil || string(beforeBinaryAfterStale) != string(beforeBinary) {
		t.Fatalf("stale upgrade changed installed CLI")
	}

	upgraded, err := confirmFullSetupUpgrade(ctx, reqB, plan.ReviewSHA256, anchor, fullSetupLookPath())
	if err != nil || !upgraded.Complete || upgraded.Verification.State != "ready" || !upgraded.Verification.Ready {
		t.Fatalf("upgrade outcome=%+v err=%v", upgraded, err)
	}
	assertTransitionUserWork(t, work)
	receipt, found, err := ReadReceipt(home)
	if err != nil || !found || receipt.Version != "v1.3.0" || receipt.Revision != transitionRevB {
		t.Fatalf("upgraded receipt = %+v found=%v err=%v", receipt, found, err)
	}
	extraArtifact := filepath.Join(nodestate.RuntimeArtifactsDir(home), "vault", "1.18.0", "vault_extra_"+runtime.GOOS+"_"+runtime.GOARCH)
	if _, err := os.Stat(extraArtifact); err != nil {
		t.Fatalf("upgraded extra resource artifact: %v", err)
	}
	marker, err := os.ReadFile(filepath.Join(repocontract.SourceRootInCache(home, b.sourceDigest), "source-marker"))
	if err != nil || string(marker) != "source revision two\n" {
		t.Fatalf("upgraded source marker = %q, %v", marker, err)
	}
	if _, err := os.Lstat(fullSetupGenerationDir(home, plan.RetainedGeneration.ManifestSHA256)); err != nil {
		t.Fatalf("retained generation missing: %v", err)
	}
	if _, err := os.Lstat(fullSetupGenerationDir(home, plan.Release.ManifestSHA256)); err != nil {
		t.Fatalf("current retained generation missing: %v", err)
	}
	history, err := readFullSetupTransitionRecord(home)
	if err != nil || history == nil || history.CurrentManifestSHA256 != plan.Release.ManifestSHA256 ||
		history.RetainedManifestSHA256 != plan.From.ManifestSHA256 {
		t.Fatalf("transition history = %+v err=%v", history, err)
	}
	if upgradedProof, _, proofErr := readFullSetupProof(home, anchor); proofErr != nil || upgradedProof == nil || !upgradedProof.Identity.SetupCompleted {
		t.Fatalf("upgraded setup evidence = %+v err=%v", upgradedProof, proofErr)
	}

	rollback, err := reviewRollbackPlan(ctx, home, anchor, fullSetupLookPath())
	if err != nil {
		t.Fatal(err)
	}
	if rollback.Operation != fullSetupOpRollback || rollback.State != "ready" || len(rollback.Blockers) != 0 ||
		rollback.From.Version != "v1.3.0" || rollback.Release.Version != "v1.2.3" ||
		rollback.RetainedGeneration.ManifestSHA256 != plan.From.ManifestSHA256 ||
		!containsString(rollback.RemovePaths, extraArtifact) {
		t.Fatalf("rollback plan = %+v", rollback)
	}
	if _, err := confirmFullSetupRollback(ctx, home, strings.Repeat("0", 64), anchor, fullSetupLookPath()); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatalf("stale rollback error = %v", err)
	}
	rolledBack, err := confirmFullSetupRollback(ctx, home, rollback.ReviewSHA256, anchor, fullSetupLookPath())
	if err != nil || !rolledBack.Complete || rolledBack.Verification.State != "ready" || !rolledBack.Verification.Ready {
		t.Fatalf("rollback outcome=%+v err=%v", rolledBack, err)
	}
	assertTransitionUserWork(t, work)
	if _, err := os.Lstat(extraArtifact); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rollback kept newer-release-only artifact: %v", err)
	}
	afterBinary, err := os.ReadFile(binaryPath)
	if err != nil || string(afterBinary) != string(beforeBinary) {
		t.Fatalf("rollback did not restore exact older CLI bytes")
	}
	receipt, found, err = ReadReceipt(home)
	if err != nil || !found || receipt.Version != "v1.2.3" || receipt.Revision != transitionRevA {
		t.Fatalf("rolled back receipt = %+v found=%v err=%v", receipt, found, err)
	}
	marker, err = os.ReadFile(filepath.Join(repocontract.SourceRootInCache(home, f.sourceDigest), "source-marker"))
	if err != nil || string(marker) != "source revision one\n" {
		t.Fatalf("rolled back source marker = %q, %v", marker, err)
	}
	if _, err := os.Lstat(fullSetupTransitionPlanPath(home)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rollback left transition marker: %v", err)
	}
	again, err := reviewRollbackPlan(ctx, home, anchor, fullSetupLookPath())
	if err != nil {
		t.Fatal(err)
	}
	if again.State != "blocked" || !hasFullSetupBlocker(again.Blockers, "no-retained-generation") {
		t.Fatalf("rollback after rollback = %+v", again)
	}
	verify, err := verifyFullSetupWithAnchor(ctx, home, fullSetupLookPath(), anchor, false)
	if err != nil || verify.State != "ready" || !verify.Ready || !verify.FullHost {
		t.Fatalf("verify after rollback = %+v err=%v", verify, err)
	}
	if rolledBackProof, _, proofErr := readFullSetupProof(home, anchor); proofErr != nil || rolledBackProof == nil || !rolledBackProof.Identity.SetupCompleted {
		t.Fatalf("rollback setup evidence = %+v err=%v", rolledBackProof, proofErr)
	}
}

func TestFullSetupRollbackRecoversInterruptedUpgrade(t *testing.T) {
	ctx := t.Context()
	f, anchor := fullSetupFixture(t)
	home := t.TempDir()
	req := installTransitionBase(t, f, anchor, home)
	work := writeTransitionUserWork(t, home)
	binaryPath := filepath.Join(home, "bin", transitionCLIName())
	beforeBinary, err := os.ReadFile(binaryPath)
	if err != nil {
		t.Fatal(err)
	}
	b := transitionFixture(t, f, "v1.3.0", transitionRevB, "source revision two\n", "1.18.0")
	reqB := upgradeRequest(req, b, anchor, "v1.3.0", transitionRevB)
	reqB.RunSetup = true
	reqB.RunSetupCommand = func(_ context.Context, _ string, args, _ []string, _ io.Reader, _, _ io.Writer) (int, error) {
		want := "setup account --profile " + reqB.Profile
		if strings.Join(args, " ") != want {
			t.Fatalf("upgrade exceeded the approved setup scope: %q, want %q", args, want)
		}
		return 7, nil
	}
	plan, err := reviewUpgradePlan(ctx, reqB, anchor, fullSetupLookPath())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := confirmFullSetupUpgrade(ctx, reqB, plan.ReviewSHA256, anchor, fullSetupLookPath()); err == nil {
		t.Fatal("interrupted upgrade unexpectedly completed")
	}
	if _, err := os.Lstat(fullSetupTransitionPlanPath(home)); err != nil {
		t.Fatalf("interrupted upgrade did not retain transition marker: %v", err)
	}
	// Ordinary repair is blocked while a transition is pending, and readiness
	// never claims the mixed installation is ready.
	if ordinary, err := reviewOrdinaryPlan(ctx, reqB, anchor, fullSetupLookPath()); err != nil || ordinary.State != "blocked" || !hasFullSetupBlocker(ordinary.Blockers, "full-setup-transition-in-progress") {
		t.Fatalf("ordinary review during interrupted upgrade = %+v err=%v", ordinary, err)
	}
	verify, err := verifyFullSetupWithAnchor(ctx, home, fullSetupLookPath(), anchor, false)
	if err != nil {
		t.Fatal(err)
	}
	if verify.State == "ready" || verify.Ready || verify.FullHost {
		t.Fatalf("interrupted upgrade reported ready = %+v", verify)
	}

	rollback, err := reviewRollbackPlan(ctx, home, anchor, fullSetupLookPath())
	if err != nil {
		t.Fatal(err)
	}
	if rollback.State != "recovering" || len(rollback.Blockers) != 0 || rollback.Release.Version != "v1.2.3" {
		t.Fatalf("recovery rollback plan = %+v", rollback)
	}
	recovered, err := confirmFullSetupRollback(ctx, home, rollback.ReviewSHA256, anchor, fullSetupLookPath())
	if err != nil || !recovered.Complete || !recovered.Verification.Ready || !recovered.Verification.FullHost {
		t.Fatalf("recovery rollback outcome=%+v err=%v", recovered, err)
	}
	assertTransitionUserWork(t, work)
	afterBinary, err := os.ReadFile(binaryPath)
	if err != nil || string(afterBinary) != string(beforeBinary) {
		t.Fatalf("recovery rollback did not restore exact CLI bytes")
	}
	extraArtifact := filepath.Join(nodestate.RuntimeArtifactsDir(home), "vault", "1.18.0", "vault_extra_"+runtime.GOOS+"_"+runtime.GOARCH)
	if _, err := os.Lstat(extraArtifact); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("recovery rollback kept newer-release-only artifact: %v", err)
	}
	if _, err := os.Lstat(fullSetupTransitionPlanPath(home)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("recovery rollback left transition marker: %v", err)
	}
	verify, err = verifyFullSetupWithAnchor(ctx, home, fullSetupLookPath(), anchor, false)
	if err != nil || verify.State != "ready" || !verify.Ready || !verify.FullHost {
		t.Fatalf("verify after recovery = %+v err=%v", verify, err)
	}
}

func TestFullSetupTransitionHardRefusalsBeforeMutation(t *testing.T) {
	ctx := t.Context()
	f, anchor := fullSetupFixture(t)
	b := transitionFixture(t, f, "v1.3.0", transitionRevB, "source revision two\n", "1.18.0")
	lookPath := fullSetupLookPath()
	planAndConfirmUpgrade := func(t *testing.T, req FullSetupRequest) {
		t.Helper()
		plan, err := reviewUpgradePlan(ctx, req, anchor, lookPath)
		if err != nil {
			t.Fatal(err)
		}
		if plan.State != "blocked" || len(plan.Blockers) == 0 {
			t.Fatalf("upgrade was not blocked: %+v", plan)
		}
		before := filepath.Join(req.Home, "bin", transitionCLIName())
		beforeBytes, _ := os.ReadFile(before)
		if _, err := confirmFullSetupUpgrade(ctx, req, plan.ReviewSHA256, anchor, lookPath); err == nil || !strings.Contains(err.Error(), "blocked") {
			t.Fatalf("blocked confirm error = %v", err)
		}
		if _, err := os.Lstat(fullSetupTransitionPlanPath(req.Home)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("blocked confirm left transition marker")
		}
		afterBytes, _ := os.ReadFile(before)
		if string(beforeBytes) != string(afterBytes) {
			t.Fatal("blocked confirm changed installed CLI")
		}
	}
	t.Run("files-only-upgrade", func(t *testing.T) {
		req := installTransitionBase(t, f, anchor, t.TempDir())
		upgrade := upgradeRequest(req, b, anchor, "v1.3.0", transitionRevB)
		upgrade.RunSetup = false
		plan, err := reviewUpgradePlan(ctx, upgrade, anchor, lookPath)
		if err != nil || !hasFullSetupBlocker(plan.Blockers, "upgrade-requires-setup") {
			t.Fatalf("files-only upgrade did not explain required setup: %+v %v", plan, err)
		}
		planAndConfirmUpgrade(t, upgrade)
	})
	t.Run("modified-installed-file", func(t *testing.T) {
		home := t.TempDir()
		req := installTransitionBase(t, f, anchor, home)
		_, bridgeName, _ := publicbundle.Paths(publicbundle.Target{OS: runtime.GOOS, Arch: runtime.GOARCH}, false)
		path := filepath.Join(home, "bin", bridgeName)
		if err := os.WriteFile(path, []byte("changed by person\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		planAndConfirmUpgrade(t, upgradeRequest(req, b, anchor, "v1.3.0", transitionRevB))
	})
	t.Run("modified-source-tree", func(t *testing.T) {
		home := t.TempDir()
		req := installTransitionBase(t, f, anchor, home)
		root := repocontract.SourceRootInCache(home, f.sourceDigest)
		if err := os.WriteFile(filepath.Join(root, "source-marker"), []byte("edited\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		planAndConfirmUpgrade(t, upgradeRequest(req, b, anchor, "v1.3.0", transitionRevB))
	})
	t.Run("active-service", func(t *testing.T) {
		home := t.TempDir()
		req := installTransitionBase(t, f, anchor, home)
		if err := cliinstall.RecordServiceInstall(home, cliinstall.ScopeAgent, filepath.Join(home, "bridge.service"), "systemd", "vrooli-bridge", ""); err != nil {
			t.Fatal(err)
		}
		plan, err := reviewUpgradePlan(ctx, upgradeRequest(req, b, anchor, "v1.3.0", transitionRevB), anchor, lookPath)
		if err != nil {
			t.Fatal(err)
		}
		if !hasFullSetupBlocker(plan.Blockers, "active-service") {
			t.Fatalf("active service plan = %+v", plan)
		}
	})
	t.Run("missing-dependency", func(t *testing.T) {
		home := t.TempDir()
		req := installTransitionBase(t, f, anchor, home)
		plan, err := reviewUpgradePlan(ctx, upgradeRequest(req, b, anchor, "v1.3.0", transitionRevB), anchor, fullSetupLookPath("pnpm"))
		if err != nil {
			t.Fatal(err)
		}
		if plan.State != "blocked" || !hasFullSetupBlocker(plan.Blockers, "current-installation-not-ready") {
			t.Fatalf("missing dependency plan = %+v", plan)
		}
	})
	t.Run("incompatible-profile-and-location", func(t *testing.T) {
		home := t.TempDir()
		req := installTransitionBase(t, f, anchor, home)
		profileReq := upgradeRequest(req, b, anchor, "v1.3.0", transitionRevB)
		profileReq.Profile = "production"
		plan, err := reviewUpgradePlan(ctx, profileReq, anchor, lookPath)
		if err != nil {
			t.Fatal(err)
		}
		if !hasFullSetupBlocker(plan.Blockers, "incompatible-profile") {
			t.Fatalf("profile plan = %+v", plan)
		}
		locationReq := upgradeRequest(req, b, anchor, "v1.3.0", transitionRevB)
		locationReq.InstallDir = filepath.Join(home, "other-bin")
		plan, err = reviewUpgradePlan(ctx, locationReq, anchor, lookPath)
		if err != nil {
			t.Fatal(err)
		}
		if !hasFullSetupBlocker(plan.Blockers, "incompatible-location") {
			t.Fatalf("location plan = %+v", plan)
		}
	})
	t.Run("unclear-ownership", func(t *testing.T) {
		home := t.TempDir()
		req := installTransitionBase(t, f, anchor, home)
		if err := cliinstall.ForgetInstallEntriesUnder(home, filepath.Join(home, "bin")); err != nil {
			t.Fatal(err)
		}
		plan, err := reviewUpgradePlan(ctx, upgradeRequest(req, b, anchor, "v1.3.0", transitionRevB), anchor, lookPath)
		if err != nil {
			t.Fatal(err)
		}
		if plan.State != "blocked" || !hasFullSetupBlocker(plan.Blockers, "unclear-ownership") {
			t.Fatalf("ownership plan = %+v", plan)
		}
	})
	t.Run("same-release-not-an-upgrade", func(t *testing.T) {
		home := t.TempDir()
		req := installTransitionBase(t, f, anchor, home)
		plan, err := reviewUpgradePlan(ctx, req, anchor, lookPath)
		if err != nil {
			t.Fatal(err)
		}
		if !hasFullSetupBlocker(plan.Blockers, "not-an-upgrade") {
			t.Fatalf("same release plan = %+v", plan)
		}
	})
	t.Run("existing-unknown-source-tree", func(t *testing.T) {
		home := t.TempDir()
		req := installTransitionBase(t, f, anchor, home)
		unknown := repocontract.SourceRootInCache(home, b.sourceDigest)
		if err := os.MkdirAll(unknown, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(unknown, "go.mod"), []byte("module unknown\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		plan, err := reviewUpgradePlan(ctx, upgradeRequest(req, b, anchor, "v1.3.0", transitionRevB), anchor, lookPath)
		if err != nil {
			t.Fatal(err)
		}
		if plan.State != "blocked" || !hasFullSetupBlocker(plan.Blockers, "existing-source-tree") {
			t.Fatalf("unknown source tree plan = %+v", plan)
		}
	})
	t.Run("occupied-target-only-artifact", func(t *testing.T) {
		home := t.TempDir()
		req := installTransitionBase(t, f, anchor, home)
		occupied := filepath.Join(nodestate.RuntimeArtifactsDir(home), "vault", "1.18.0", "vault_extra_"+runtime.GOOS+"_"+runtime.GOARCH)
		if err := os.MkdirAll(filepath.Dir(occupied), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(occupied, []byte("unrelated\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		plan, err := reviewUpgradePlan(ctx, upgradeRequest(req, b, anchor, "v1.3.0", transitionRevB), anchor, lookPath)
		if err != nil {
			t.Fatal(err)
		}
		if plan.State != "blocked" || !hasFullSetupBlocker(plan.Blockers, "destination-occupied") {
			t.Fatalf("occupied destination plan = %+v", plan)
		}
		got, err := os.ReadFile(occupied)
		if err != nil || string(got) != "unrelated\n" {
			t.Fatalf("occupied unrelated file changed: %q %v", got, err)
		}
	})
	t.Run("modified-current-file-blocks-rollback", func(t *testing.T) {
		home := t.TempDir()
		req := installTransitionBase(t, f, anchor, home)
		reqB := upgradeRequest(req, b, anchor, "v1.3.0", transitionRevB)
		plan, err := reviewUpgradePlan(ctx, reqB, anchor, lookPath)
		if err != nil {
			t.Fatal(err)
		}
		if outcome, err := confirmFullSetupUpgrade(ctx, reqB, plan.ReviewSHA256, anchor, lookPath); err != nil || !outcome.Complete {
			t.Fatalf("upgrade = %+v err=%v", outcome, err)
		}
		_, bridgeName, _ := publicbundle.Paths(publicbundle.Target{OS: runtime.GOOS, Arch: runtime.GOARCH}, false)
		changedPath := filepath.Join(home, "bin", bridgeName)
		if err := os.WriteFile(changedPath, []byte("changed after upgrade\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		rollback, err := reviewRollbackPlan(ctx, home, anchor, lookPath)
		if err != nil {
			t.Fatal(err)
		}
		if rollback.State != "blocked" || !hasFullSetupBlocker(rollback.Blockers, "modified-current-file") {
			t.Fatalf("modified file rollback plan = %+v", rollback)
		}
		if _, err := confirmFullSetupRollback(ctx, home, rollback.ReviewSHA256, anchor, lookPath); err == nil {
			t.Fatal("rollback of modified file was accepted")
		}
		got, err := os.ReadFile(changedPath)
		if err != nil || string(got) != "changed after upgrade\n" {
			t.Fatalf("modified file was not preserved: %q %v", got, err)
		}
	})
	t.Run("modified-retained-source-blocks-rollback", func(t *testing.T) {
		home := t.TempDir()
		req := installTransitionBase(t, f, anchor, home)
		reqB := upgradeRequest(req, b, anchor, "v1.3.0", transitionRevB)
		plan, err := reviewUpgradePlan(ctx, reqB, anchor, lookPath)
		if err != nil {
			t.Fatal(err)
		}
		if outcome, err := confirmFullSetupUpgrade(ctx, reqB, plan.ReviewSHA256, anchor, lookPath); err != nil || !outcome.Complete {
			t.Fatalf("upgrade = %+v err=%v", outcome, err)
		}
		root := repocontract.SourceRootInCache(home, f.sourceDigest)
		if err := os.WriteFile(filepath.Join(root, "source-marker"), []byte("edited after upgrade\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		rollback, err := reviewRollbackPlan(ctx, home, anchor, lookPath)
		if err != nil {
			t.Fatal(err)
		}
		if rollback.State != "blocked" || !hasFullSetupBlocker(rollback.Blockers, "source-tree-changed") {
			t.Fatalf("modified source rollback plan = %+v", rollback)
		}
	})
	t.Run("tampered-retained-snapshot-blocks-rollback", func(t *testing.T) {
		home := t.TempDir()
		req := installTransitionBase(t, f, anchor, home)
		reqB := upgradeRequest(req, b, anchor, "v1.3.0", transitionRevB)
		plan, err := reviewUpgradePlan(ctx, reqB, anchor, lookPath)
		if err != nil {
			t.Fatal(err)
		}
		if outcome, err := confirmFullSetupUpgrade(ctx, reqB, plan.ReviewSHA256, anchor, lookPath); err != nil || !outcome.Complete {
			t.Fatalf("upgrade = %+v err=%v", outcome, err)
		}
		dir := fullSetupGenerationDir(home, plan.From.ManifestSHA256)
		entries, err := os.ReadDir(filepath.Join(dir, fullSetupGenerationFilesName))
		if err != nil || len(entries) == 0 {
			t.Fatalf("snapshot files = %v err=%v", entries, err)
		}
		if err := os.WriteFile(filepath.Join(dir, fullSetupGenerationFilesName, entries[0].Name()), []byte("tampered\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		rollback, err := reviewRollbackPlan(ctx, home, anchor, lookPath)
		if err != nil {
			t.Fatal(err)
		}
		if rollback.State != "blocked" || !hasFullSetupBlocker(rollback.Blockers, "retained-generation-unavailable") {
			t.Fatalf("tampered snapshot rollback plan = %+v", rollback)
		}
	})
}

func TestFullSetupTransitionEvidenceStaysPrivateAndNoCodeRunsOnRollback(t *testing.T) {
	ctx := t.Context()
	f, anchor := fullSetupFixture(t)
	home := t.TempDir()
	req := installTransitionBase(t, f, anchor, home)
	b := transitionFixture(t, f, "v1.3.0", transitionRevB, "source revision two\n", "")
	reqB := upgradeRequest(req, b, anchor, "v1.3.0", transitionRevB)
	plan, err := reviewUpgradePlan(ctx, reqB, anchor, fullSetupLookPath())
	if err != nil {
		t.Fatal(err)
	}
	if outcome, err := confirmFullSetupUpgrade(ctx, reqB, plan.ReviewSHA256, anchor, fullSetupLookPath()); err != nil || !outcome.Complete {
		t.Fatalf("upgrade = %+v err=%v", outcome, err)
	}
	// A retained generation that would execute if invoked must never be run
	// by rollback; only its bytes are hashed and restored.
	ran := filepath.Join(home, "rollback-ran.txt")
	marker := filepath.Join(fullSetupGenerationDir(home, plan.From.ManifestSHA256), fullSetupGenerationMetaName)
	raw, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	var record fullSetupGenerationRecord
	if err := json.Unmarshal(raw, &record); err != nil {
		t.Fatal(err)
	}
	if len(record.Files) == 0 || record.Receipt.Version != "v1.2.3" {
		t.Fatalf("retained record = %+v", record)
	}
	t.Setenv("VROOLI_SETUP_RECORD", ran)
	rollback, err := reviewRollbackPlan(ctx, home, anchor, fullSetupLookPath())
	if err != nil || len(rollback.Blockers) != 0 {
		t.Fatalf("rollback review = %+v err=%v", rollback, err)
	}
	if outcome, err := confirmFullSetupRollback(ctx, home, rollback.ReviewSHA256, anchor, fullSetupLookPath()); err != nil || !outcome.Complete {
		t.Fatalf("rollback = %+v err=%v", outcome, err)
	}
	if _, err := os.Lstat(ran); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rollback executed installed code: %v", err)
	}
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func ledgerHasPath(t *testing.T, home, path string) bool {
	t.Helper()
	record, err := cliinstall.LoadInstallRecord(home)
	if err != nil {
		t.Fatal(err)
	}
	clean := filepath.Clean(path)
	for _, entry := range record.Entries {
		if filepath.Clean(entry.Path) == clean {
			return true
		}
	}
	return false
}

func upgradeAndConfirm(t *testing.T, req FullSetupRequest, next *fixtureRelease, anchor []byte, version, revision string) FullSetupTransitionOutcome {
	t.Helper()
	plan, err := reviewUpgradePlan(t.Context(), upgradeRequest(req, next, anchor, version, revision), anchor, fullSetupLookPath())
	if err != nil {
		t.Fatal(err)
	}
	if plan.State != "ready" || len(plan.Blockers) != 0 {
		t.Fatalf("upgrade plan = %+v", plan)
	}
	outcome, err := confirmFullSetupUpgrade(t.Context(), upgradeRequest(req, next, anchor, version, revision), plan.ReviewSHA256, anchor, fullSetupLookPath())
	if err != nil || !outcome.Complete {
		t.Fatalf("upgrade outcome=%+v err=%v", outcome, err)
	}
	return outcome
}

func TestFullSetupRollbackGuardReceiptsAndRefusals(t *testing.T) {
	ctx := t.Context()
	f, anchor := fullSetupFixture(t)
	b := transitionFixture(t, f, "v1.3.0", transitionRevB, "source revision two\n", "1.18.0")

	t.Run("held-lease-on-removal-and-target", func(t *testing.T) {
		home := t.TempDir()
		req := installTransitionBase(t, f, anchor, home)
		upgradeAndConfirm(t, req, b, anchor, "v1.3.0", transitionRevB)
		extraArtifact := filepath.Join(nodestate.RuntimeArtifactsDir(home), "vault", "1.18.0", "vault_extra_"+runtime.GOOS+"_"+runtime.GOARCH)
		if _, err := artifactlease.Claim(extraArtifact, artifactlease.Owner{Node: "test"}, "", time.Hour, time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
		plan, err := reviewRollbackPlan(ctx, home, anchor, fullSetupLookPath())
		if err != nil {
			t.Fatal(err)
		}
		if plan.State != "blocked" || !hasFullSetupBlocker(plan.Blockers, "active-lease") {
			t.Fatalf("held removal lease plan = %+v", plan)
		}
		if _, err := confirmFullSetupRollback(ctx, home, plan.ReviewSHA256, anchor, fullSetupLookPath()); err == nil {
			t.Fatal("rollback accepted held removal lease")
		}
		if _, err := os.Stat(extraArtifact); err != nil {
			t.Fatalf("held removal lease path was changed: %v", err)
		}
		if err := artifactlease.Remove(extraArtifact); err != nil {
			t.Fatal(err)
		}
		binaryPath := filepath.Join(home, "bin", transitionCLIName())
		if _, err := artifactlease.Claim(binaryPath, artifactlease.Owner{Node: "test"}, "", time.Hour, time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
		before, err := os.ReadFile(binaryPath)
		if err != nil {
			t.Fatal(err)
		}
		plan, err = reviewRollbackPlan(ctx, home, anchor, fullSetupLookPath())
		if err != nil {
			t.Fatal(err)
		}
		if plan.State != "blocked" || !hasFullSetupBlocker(plan.Blockers, "active-lease") {
			t.Fatalf("held target lease plan = %+v", plan)
		}
		if _, err := confirmFullSetupRollback(ctx, home, plan.ReviewSHA256, anchor, fullSetupLookPath()); err == nil {
			t.Fatal("rollback accepted held target lease")
		}
		after, err := os.ReadFile(binaryPath)
		if err != nil || string(after) != string(before) {
			t.Fatal("held target lease target was clobbered")
		}
		if err := artifactlease.Remove(binaryPath); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("changed-mode-and-symlink-ancestor", func(t *testing.T) {
		home := t.TempDir()
		req := installTransitionBase(t, f, anchor, home)
		upgradeAndConfirm(t, req, b, anchor, "v1.3.0", transitionRevB)
		extraArtifact := filepath.Join(nodestate.RuntimeArtifactsDir(home), "vault", "1.18.0", "vault_extra_"+runtime.GOOS+"_"+runtime.GOARCH)
		if err := os.Chmod(extraArtifact, 0o600); err != nil {
			t.Fatal(err)
		}
		plan, err := reviewRollbackPlan(ctx, home, anchor, fullSetupLookPath())
		if err != nil {
			t.Fatal(err)
		}
		if plan.State != "blocked" || !hasFullSetupBlocker(plan.Blockers, "modified-current-file") {
			t.Fatalf("changed mode plan = %+v", plan)
		}
		if err := os.Chmod(extraArtifact, 0o755); err != nil {
			t.Fatal(err)
		}
		vaultRoot := filepath.Join(nodestate.RuntimeArtifactsDir(home), "vault")
		moved := vaultRoot + ".moved"
		if err := os.Rename(vaultRoot, moved); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(moved, vaultRoot); err != nil {
			t.Skipf("symlink fixture unavailable: %v", err)
		}
		plan, err = reviewRollbackPlan(ctx, home, anchor, fullSetupLookPath())
		if err != nil {
			t.Fatal(err)
		}
		if plan.State != "blocked" || !hasFullSetupBlocker(plan.Blockers, "unsafe-path") {
			t.Fatalf("symlink ancestor plan = %+v", plan)
		}
		if _, err := confirmFullSetupRollback(ctx, home, plan.ReviewSHA256, anchor, fullSetupLookPath()); err == nil {
			t.Fatal("rollback accepted redirected ancestor")
		}
		if _, err := os.Stat(filepath.Join(moved, "1.18.0", filepath.Base(extraArtifact))); err != nil {
			t.Fatalf("redirected ancestor target was changed: %v", err)
		}
	})
	t.Run("changed-between-review-and-confirm", func(t *testing.T) {
		home := t.TempDir()
		req := installTransitionBase(t, f, anchor, home)
		upgradeAndConfirm(t, req, b, anchor, "v1.3.0", transitionRevB)
		plan, err := reviewRollbackPlan(ctx, home, anchor, fullSetupLookPath())
		if err != nil || plan.State != "ready" {
			t.Fatalf("rollback review = %+v err=%v", plan, err)
		}
		binaryPath := filepath.Join(home, "bin", transitionCLIName())
		if err := os.WriteFile(binaryPath, []byte("changed after review\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := confirmFullSetupRollback(ctx, home, plan.ReviewSHA256, anchor, fullSetupLookPath()); err == nil {
			t.Fatal("rollback clobbered a file changed after review")
		}
		got, err := os.ReadFile(binaryPath)
		if err != nil || string(got) != "changed after review\n" {
			t.Fatalf("changed target was not preserved: %q %v", got, err)
		}
	})
	t.Run("absent-authorized-appearance-never-deleted", func(t *testing.T) {
		home := t.TempDir()
		req := installTransitionBase(t, f, anchor, home)
		reqB := upgradeRequest(req, b, anchor, "v1.3.0", transitionRevB)
		reqB.RunSetup = true
		reqB.RunSetupCommand = func(context.Context, string, []string, []string, io.Reader, io.Writer, io.Writer) (int, error) {
			return 7, nil
		}
		plan, err := reviewUpgradePlan(ctx, reqB, anchor, fullSetupLookPath())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := confirmFullSetupUpgrade(ctx, reqB, plan.ReviewSHA256, anchor, fullSetupLookPath()); err == nil {
			t.Fatal("interrupted upgrade unexpectedly completed")
		}
		extraArtifact := filepath.Join(nodestate.RuntimeArtifactsDir(home), "vault", "1.18.0", "vault_extra_"+runtime.GOOS+"_"+runtime.GOARCH)
		if err := os.Remove(extraArtifact); err != nil {
			t.Fatal(err)
		}
		rollback, err := reviewRollbackPlan(ctx, home, anchor, fullSetupLookPath())
		if err != nil || rollback.State != "recovering" {
			t.Fatalf("absent rollback review = %+v err=%v", rollback, err)
		}
		if len(rollback.RemovePaths) != 0 || len(rollback.Removals) != 1 || rollback.Removals[0].Path != extraArtifact || rollback.Removals[0].Present {
			t.Fatalf("absent plan removals = %+v paths=%v", rollback.Removals, rollback.RemovePaths)
		}
		if err := os.WriteFile(extraArtifact, []byte("appeared later\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := confirmFullSetupRollback(ctx, home, rollback.ReviewSHA256, anchor, fullSetupLookPath()); err == nil {
			t.Fatal("rollback accepted appearing absent-authorized path")
		}
		got, err := os.ReadFile(extraArtifact)
		if err != nil || string(got) != "appeared later\n" {
			t.Fatalf("appeared path was deleted or changed: %q %v", got, err)
		}
	})
	t.Run("guarded-remove-receipt-and-absent-never-deleted", func(t *testing.T) {
		home := t.TempDir()
		req := installTransitionBase(t, f, anchor, home)
		upgradeAndConfirm(t, req, b, anchor, "v1.3.0", transitionRevB)
		extraArtifact := filepath.Join(nodestate.RuntimeArtifactsDir(home), "vault", "1.18.0", "vault_extra_"+runtime.GOOS+"_"+runtime.GOARCH)
		record, _, err := verifyStoredFullSetupGeneration(ctx, home, anchor, currentTarget(), transitionManifestForFixture(t, b))
		if err != nil {
			t.Fatal(err)
		}
		// Wrong expected bytes must abandon under Guard and preserve the file.
		info, err := os.Lstat(extraArtifact)
		if err != nil {
			t.Fatal(err)
		}
		bad := FullSetupTransitionRemoval{Path: extraArtifact, SHA256: strings.Repeat("0", 64), Mode: uint32(info.Mode().Perm()), Present: true}
		if err := fullSetupGuardRemoveExact(ctx, home, record, bad, false); err == nil {
			t.Fatal("guarded removal accepted wrong bytes")
		}
		if _, err := os.Stat(extraArtifact); err != nil {
			t.Fatalf("abandoned guarded removal deleted file: %v", err)
		}
		digest, err := fileSHA256(extraArtifact)
		if err != nil {
			t.Fatal(err)
		}
		missingApproved := FullSetupTransitionRemoval{Path: extraArtifact, SHA256: digest, Mode: uint32(info.Mode().Perm()), Present: false}
		if err := fullSetupGuardRemoveExact(ctx, home, record, missingApproved, false); err == nil {
			t.Fatal("absent-authorized path was deleted after appearing")
		}
		if _, err := os.Stat(extraArtifact); err != nil {
			t.Fatalf("absent-authorized appearance was deleted: %v", err)
		}
		rollback, err := reviewRollbackPlan(ctx, home, anchor, fullSetupLookPath())
		if err != nil || rollback.State != "ready" {
			t.Fatalf("rollback review = %+v err=%v", rollback, err)
		}
		outcome, err := confirmFullSetupRollback(ctx, home, rollback.ReviewSHA256, anchor, fullSetupLookPath())
		if err != nil || !outcome.Complete {
			t.Fatalf("rollback = %+v err=%v", outcome, err)
		}
		ledger, err := artifactledger.New(home)
		if err != nil {
			t.Fatal(err)
		}
		receipts, err := ledger.Read()
		if err != nil {
			t.Fatal(err)
		}
		foundRemoved := false
		for _, receipt := range receipts {
			if receipt.Path == extraArtifact && receipt.Outcome == artifactledger.OutcomeRemoved &&
				receipt.Component == "releaseinstall.ConfirmFullSetupRollback" {
				foundRemoved = true
			}
		}
		if !foundRemoved {
			t.Fatalf("rollback removal has no guarded receipt: %+v", receipts)
		}
		if ledgerHasPath(t, home, extraArtifact) {
			t.Fatalf("rollback left phantom ledger entry for %s", extraArtifact)
		}
	})
}

func transitionManifestForFixture(t *testing.T, f *fixtureRelease) string {
	t.Helper()
	raw, err := os.ReadFile(f.manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	return hashBytes(raw)
}

func TestFullSetupTransitionCleanupPreservesUnknownNestedEvidence(t *testing.T) {
	ctx := t.Context()
	f, anchor := fullSetupFixture(t)
	home := t.TempDir()
	req := installTransitionBase(t, f, anchor, home)
	b := transitionFixture(t, f, "v1.3.0", transitionRevB, "source revision two\n", "")
	reqB := upgradeRequest(req, b, anchor, "v1.3.0", transitionRevB)
	reqB.RunSetup = true
	reqB.RunSetupCommand = func(context.Context, string, []string, []string, io.Reader, io.Writer, io.Writer) (int, error) {
		return 9, nil
	}
	plan, err := reviewUpgradePlan(ctx, reqB, anchor, fullSetupLookPath())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := confirmFullSetupUpgrade(ctx, reqB, plan.ReviewSHA256, anchor, fullSetupLookPath()); err == nil {
		t.Fatal("interrupted upgrade unexpectedly completed")
	}
	evidenceDir := fullSetupTransitionEvidenceDir(home)
	unknownNested := filepath.Join(evidenceDir, "foreign-nested.txt")
	unknownTop := filepath.Join(fullSetupTransitionRoot(home), "foreign-top.txt")
	if err := os.WriteFile(unknownNested, []byte("preserve me\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(unknownTop, []byte("preserve me too\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := clearFullSetupTransitionMarker(home); err == nil {
		t.Fatal("transition cleanup removed unknown nested evidence")
	}
	for _, path := range []string{unknownNested, unknownTop, filepath.Join(evidenceDir, ManifestAsset), fullSetupTransitionPlanPath(home)} {
		if _, err := os.Lstat(path); err != nil {
			t.Fatalf("refused transition cleanup removed %s: %v", path, err)
		}
	}
	if err := os.Remove(unknownNested); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(unknownTop); err != nil {
		t.Fatal(err)
	}
	// The interrupted upgrade state remains recoverable after removing the
	// injected unknown files.
	rollback, err := reviewRollbackPlan(ctx, home, anchor, fullSetupLookPath())
	if err != nil || rollback.State != "recovering" {
		t.Fatalf("rollback review after cleanup refusal = %+v err=%v", rollback, err)
	}
	if outcome, err := confirmFullSetupRollback(ctx, home, rollback.ReviewSHA256, anchor, fullSetupLookPath()); err != nil || !outcome.Complete {
		t.Fatalf("recovery rollback after cleanup refusal = %+v err=%v", outcome, err)
	}
	if _, err := os.Lstat(fullSetupTransitionRoot(home)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("normal transition cleanup left transition directory: %v", err)
	}
}

func TestFullSetupRepeatedTransitionsPruneGenerationsAndPreserveUncertain(t *testing.T) {
	ctx := t.Context()
	f, anchor := fullSetupFixture(t)
	home := t.TempDir()
	req := installTransitionBase(t, f, anchor, home)
	b := transitionFixture(t, f, "v1.3.0", transitionRevB, "source revision two\n", "1.18.0")
	upgradeAndConfirm(t, req, b, anchor, "v1.3.0", transitionRevB)
	aManifest := mustManifestHash(t, f)
	bManifest := mustManifestHash(t, b)
	rollback, err := reviewRollbackPlan(ctx, home, anchor, fullSetupLookPath())
	if err != nil || rollback.State != "ready" {
		t.Fatalf("rollback plan = %+v err=%v", rollback, err)
	}
	if _, err := confirmFullSetupRollback(ctx, home, rollback.ReviewSHA256, anchor, fullSetupLookPath()); err != nil {
		t.Fatal(err)
	}
	assertGenerationSet(t, home, aManifest)
	for _, manifest := range []string{aManifest} {
		if !ledgerHasPath(t, home, fullSetupGenerationDir(home, manifest)) {
			t.Fatalf("generation %s is not recorded in the ownership ledger", manifest)
		}
	}
	extraB := filepath.Join(nodestate.RuntimeArtifactsDir(home), "vault", "1.18.0", "vault_extra_"+runtime.GOOS+"_"+runtime.GOARCH)
	if ledgerHasPath(t, home, extraB) {
		t.Fatalf("rollback left phantom ledger entry for %s", extraB)
	}
	if _, err := os.Lstat(repocontract.SourceCacheDir(home, b.sourceDigest)); err != nil {
		t.Fatalf("rollback removed canonical source cache for newer release: %v", err)
	}
	if _, err := os.Lstat(repocontract.SourceCacheDir(home, f.sourceDigest)); err != nil {
		t.Fatalf("rollback removed canonical retained source cache: %v", err)
	}
	// Repeated cycle with a new release must keep only current + retained
	// generation snapshots and preserve canonical source caches.
	c := transitionFixture(t, f, "v1.4.0", "dddddddddddddddddddddddddddddddddddddddd", "source revision three\n", "1.19.0")
	upgradeAndConfirm(t, req, c, anchor, "v1.4.0", "dddddddddddddddddddddddddddddddddddddddd")
	cManifest := mustManifestHash(t, c)
	assertGenerationSet(t, home, aManifest, cManifest)
	rollback, err = reviewRollbackPlan(ctx, home, anchor, fullSetupLookPath())
	if err != nil || rollback.State != "ready" {
		t.Fatalf("second rollback plan = %+v err=%v", rollback, err)
	}
	if _, err := confirmFullSetupRollback(ctx, home, rollback.ReviewSHA256, anchor, fullSetupLookPath()); err != nil {
		t.Fatal(err)
	}
	assertGenerationSet(t, home, aManifest)
	if ledgerHasPath(t, home, fullSetupGenerationDir(home, bManifest)) || ledgerHasPath(t, home, fullSetupGenerationDir(home, cManifest)) {
		t.Fatal("pruned generation left phantom ledger entry")
	}
	if _, err := os.Lstat(repocontract.SourceCacheDir(home, c.sourceDigest)); err != nil {
		t.Fatalf("rollback removed canonical source cache for latest release: %v", err)
	}
	// An unverifiable generation directory is preserved over retention limits.
	uncertain := fullSetupGenerationDir(home, strings.Repeat("e", 64))
	if err := os.MkdirAll(filepath.Join(uncertain, "foreign"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(uncertain, "foreign", "keep.txt"), []byte("keep\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	d := transitionFixture(t, f, "v1.5.0", "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", "source revision four\n", "1.20.0")
	// Use a distinct manifest hash for the uncertain directory so it cannot be
	// confused with any real release.
	outcome := upgradeAndConfirm(t, req, d, anchor, "v1.5.0", "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee")
	if got, err := os.ReadFile(filepath.Join(uncertain, "foreign", "keep.txt")); err != nil || string(got) != "keep\n" {
		t.Fatalf("prune removed uncertain generation: %q %v", got, err)
	}
	if !strings.Contains(outcome.Message, "Preserved uncertain retained generation state") {
		t.Fatalf("uncertain generation warning missing: %q", outcome.Message)
	}
}

func mustManifestHash(t *testing.T, f *fixtureRelease) string {
	t.Helper()
	raw, err := os.ReadFile(f.manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	return hashBytes(raw)
}

func assertGenerationSet(t *testing.T, home string, manifests ...string) {
	t.Helper()
	wanted := map[string]bool{}
	for _, manifest := range manifests {
		wanted[manifest] = true
	}
	entries, err := os.ReadDir(fullSetupGenerationRoot(home))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, entry := range entries {
		if isHexSHA256(entry.Name()) {
			got[entry.Name()] = true
		}
	}
	if len(got) != len(wanted) {
		t.Fatalf("generation set = %v, want %v", got, wanted)
	}
	for manifest := range wanted {
		if !got[manifest] {
			t.Fatalf("generation set = %v, missing %s", got, manifest)
		}
	}
}
