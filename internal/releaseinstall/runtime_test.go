package releaseinstall

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/nodebundle"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

type runtimeFixture struct {
	*fixtureRelease
	anchor    []byte
	requested []string
	root      string
}

func newRuntimeFixture(t *testing.T) *runtimeFixture {
	t.Helper()
	f := newFixtureRelease(t)
	key, err := os.ReadFile(f.publicKeyPath)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	t.Chdir(t.TempDir())
	for _, name := range publicbundle.RuntimeDocuments() {
		if name == ".vrooli/repo-contract.json" {
			continue
		}
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		writeFixtureFile(t, path, []byte("{}"), 0600)
	}
	return &runtimeFixture{fixtureRelease: f, anchor: key, root: root}
}

func (f *runtimeFixture) optionsFor(t *testing.T, home, version string) Options {
	t.Helper()
	target := publicbundle.Target{OS: "windows", Arch: "amd64"}
	for _, asset := range publicbundle.RuntimeFiles(target) {
		content := "synthetic " + asset.Asset + " " + version
		if strings.HasSuffix(asset.Asset, publicbundle.SidecarSuffix) {
			content = strings.Repeat("a", 64) + "\n"
		}
		writeFixtureFile(t, filepath.Join(f.dir, asset.Asset), []byte(content), 0600)
	}
	if err := nodebundle.WriteRuntimeInfo(f.root, f.dir, version, target); err != nil {
		t.Fatal(err)
	}
	f.addReleaseInfo(t, ReleaseInfo{Version: version, Targets: []string{"windows/amd64"}})
	o := f.options(home)
	o.ReleaseBaseURL = "https://fixture.invalid/releases/" + version
	o.InstallSource = false
	o.GOOS, o.GOARCH = target.OS, target.Arch
	o.BinaryPath = filepath.Join(f.dir, publicbundle.CLIAssetName(target))
	o.SidecarPath = o.BinaryPath + publicbundle.SidecarSuffix
	o.Profile = "minimal"
	o.Runtime = &RuntimeSelection{Target: target, Version: version, ReviewOnly: true}
	o.Download = func(url, path string) error {
		asset := filepath.Base(url)
		f.requested = append(f.requested, asset)
		data, err := os.ReadFile(filepath.Join(f.dir, asset))
		if err != nil {
			return err
		}
		return os.WriteFile(path, data, 0600)
	}
	return o
}

func (f *runtimeFixture) prepare(t *testing.T, o Options) Result {
	t.Helper()
	f.requested = nil
	o.Runtime.ReviewOnly = true
	o.Runtime.ReviewedSHA256 = ""
	result, err := installRuntime(t.Context(), o, f.anchor)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.requested, []string{InfoAsset, publicbundle.RuntimeAssetName(o.Runtime.Target)}) || result.BinaryPath != "" ||
		result.Plan == nil || result.Plan.ReviewSHA256 == "" || result.Plan.RetainedBytes == 0 || len(result.Plan.Volumes) == 0 {
		t.Fatalf("review %+v, downloaded %v", result.Plan, f.requested)
	}
	o.Runtime.ReviewOnly = false
	o.Runtime.ReviewedSHA256 = result.Plan.ReviewSHA256
	return result
}

func TestWindowsManagedRuntimeReviewAndTrust(t *testing.T) {
	f := newRuntimeFixture(t)
	ctx := t.Context()
	home := t.TempDir()
	o := f.optionsFor(t, home, "v1.2.3")
	if _, err := Install(ctx, o); err == nil || !strings.Contains(err.Error(), "public key") {
		t.Fatalf("production accepted fixture key: %v", err)
	}
	review := f.prepare(t, o)
	if review.Plan.DownloadBytes == 0 || review.Plan.AcquiredBytes == 0 || review.Plan.ReuseBytes != 0 {
		t.Fatalf("initial transfer %+v", review.Plan)
	}
	for _, name := range []string{o.InstallDir, ReceiptPath(home)} {
		if _, err := os.Lstat(name); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("review changed installation", name, err)
		}
	}
	stale := o
	stale.InstallDir = filepath.Join(home, "elsewhere")
	if _, err := installRuntime(ctx, stale, f.anchor); err == nil {
		t.Fatal("accepted a changed location")
	}
	r, err := installRuntime(ctx, o, f.anchor)
	if err != nil {
		t.Fatal(err)
	}
	got, found, err := verifiedRuntime(ctx, home, o.Runtime.Target, f.anchor)
	if err != nil || !found || got.BinaryPath != r.BinaryPath || got.AgentSHA256 != hashBytes([]byte("synthetic "+publicbundle.AgentAssetName(o.Runtime.Target)+" v1.2.3")) || got.Runtime.ManifestSHA256 != review.Plan.ManifestSHA256 {
		t.Fatal("verified selection", got, found, err)
	}
	retry := f.prepare(t, o)
	if retry.Plan.DownloadBytes != 0 || retry.Plan.ReuseBytes != review.Plan.RetainedBytes {
		t.Fatalf("retry transfer %+v", retry.Plan)
	}
	f.requested = nil
	if _, err := installRuntime(ctx, o, f.anchor); err != nil || len(f.requested) != 2 {
		t.Fatal(err, f.requested)
	}
	writeFixtureFile(t, filepath.Join(r.InstallDir, "unexpected"), []byte("stranger"), 0600)
	if _, _, err := verifiedRuntime(ctx, home, o.Runtime.Target, f.anchor); err == nil {
		t.Fatal("extra file bypassed verification")
	}
	if _, err := installRuntime(ctx, o, f.anchor); err == nil {
		t.Fatal("reused a damaged generation")
	}
}

func TestWindowsManagedRuntimeInterruptedUpdateAndRecovery(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	f := newRuntimeFixture(t)
	makeVersion := func(version string) Options {
		o := f.optionsFor(t, home, version)
		o.InstallDir = filepath.Join(home, "Citron vert 杏", "bin")
		return o
	}
	o := makeVersion("v1.0.0")
	target := o.Runtime.Target
	a := f.prepare(t, o).Plan.ManifestSHA256
	first, err := installRuntime(ctx, o, f.anchor)
	if err != nil {
		t.Fatal(err)
	}
	checkActive := func(digest string) {
		t.Helper()
		r, found, err := verifiedRuntime(ctx, home, target, f.anchor)
		if err != nil || !found || r.Runtime.ManifestSHA256 != digest {
			t.Fatalf("active release %s: %v %v", r.Version, found, err)
		}
	}
	checkActive(a)
	if _, err := Install(ctx, f.options(home)); err == nil || !strings.Contains(err.Error(), "managed connection") {
		t.Fatal("legacy install replaced managed state", err)
	}
	writeFixtureFile(t, filepath.Join(home, "my work"), []byte("untouched"), 0600)
	next := makeVersion("v1.0.1")
	b := f.prepare(t, next).Plan.ManifestSHA256
	interrupted := next
	interrupted.Download = func(asset, path string) error {
		if filepath.Base(asset) == publicbundle.AgentAssetName(target) {
			return errors.New("connection lost")
		}
		return next.Download(asset, path)
	}
	if _, err := installRuntime(ctx, interrupted, f.anchor); err == nil || !strings.Contains(err.Error(), "connection lost") {
		t.Fatal("interrupted update", err)
	}
	checkActive(a)
	damaged := next
	damaged.Download = func(asset, path string) error {
		if err := next.Download(asset, path); err != nil {
			return err
		}
		if filepath.Base(asset) == publicbundle.AgentAssetName(target) {
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			raw[0] ^= 1
			return os.WriteFile(path, raw, 0600)
		}
		return nil
	}
	if _, err := installRuntime(ctx, damaged, f.anchor); err == nil {
		t.Fatal("tampered agent accepted")
	}
	checkActive(a)

	// Simulate ending the installer immediately after staging, before the
	// single receipt switch. Review re-measures the complete retained copy.
	r, err := next.runtimeBootstrap(ctx, f.anchor)
	if err != nil {
		t.Fatal(err)
	}
	if err := next.stageRuntime(ctx, r, false); err != nil {
		t.Fatal(err)
	}
	checkActive(a)
	review := f.prepare(t, next).Plan
	if review.ReuseBytes != review.RetainedBytes || review.DownloadBytes != 0 || review.PreviousSHA256 != a {
		t.Fatalf("retained copy %+v", review)
	}
	second, err := installRuntime(ctx, next, f.anchor)
	if err != nil {
		t.Fatal(err)
	}
	checkActive(b)
	downgrade := makeVersion("v1.0.0")
	if _, err := installRuntime(ctx, downgrade, f.anchor); err == nil {
		t.Fatal("accepted a downgrade without recovery selection")
	}
	if _, err := recoverRuntime(ctx, home, a, b, target, f.anchor); err == nil {
		t.Fatal("accepted stale approval")
	}
	checkActive(b)

	// Recovery must work even with a broken current program, but it must
	// refuse to use a damaged predecessor.
	writeFixtureFile(t, second.BinaryPath, []byte("corrupt"), 0700)
	if _, _, err := verifiedRuntime(ctx, home, target, f.anchor); err == nil {
		t.Fatal("corrupt active program verified")
	}
	writeFixtureFile(t, filepath.Join(first.InstallDir, "extra"), []byte("unknown"), 0600)
	if _, err := recoverRuntime(ctx, home, b, a, target, f.anchor); err == nil {
		t.Fatal("recovered from damaged release")
	}
	if err := os.Remove(filepath.Join(first.InstallDir, "extra")); err != nil {
		t.Fatal(err)
	}
	restored, err := recoverRuntime(ctx, home, b, a, target, f.anchor)
	if err != nil || restored.BinaryPath != first.BinaryPath {
		t.Fatal("recovery", restored, err)
	}
	checkActive(a)
	if data, err := os.ReadFile(filepath.Join(home, "my work")); err != nil || string(data) != "untouched" {
		t.Fatal("work changed", err)
	}
}

func TestWindowsManagedRuntimeBlockedReceiptDoesNotAdvertiseStagedCLI(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	f := newRuntimeFixture(t)
	o := f.optionsFor(t, home, "v1.0.0")
	current := f.prepare(t, o).Plan.ManifestSHA256
	first, err := installRuntime(ctx, o, f.anchor)
	if err != nil {
		t.Fatal(err)
	}
	next := f.optionsFor(t, home, "v1.0.1")
	review := f.prepare(t, next).Plan
	// Make receipt publication unavailable without interfering with
	// staging or the separate installation ledger.
	lock := first.ReceiptPath + ".write.lock"
	if err := os.Rename(lock, lock+".retained"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(lock, 0o700); err != nil {
		t.Fatal(err)
	}
	failed, err := installRuntime(ctx, next, f.anchor)
	if err == nil || !strings.Contains(err.Error(), "review") || failed.BinaryPath != "" || failed.Plan == nil {
		t.Fatalf("unconfirmed selection advertised %q: %v", failed.BinaryPath, err)
	}
	old, ok, err := verifiedRuntime(ctx, home, o.Runtime.Target, f.anchor)
	if err != nil || !ok || old.Runtime.ManifestSHA256 != current {
		t.Fatal("old release unavailable", err)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(lock+".retained", lock); err != nil {
		t.Fatal(err)
	}
	if _, err := installRuntime(ctx, next, f.anchor); err == nil {
		t.Fatal("accepted a stale transfer review")
	}
	retry := f.prepare(t, next).Plan
	if retry.ReviewSHA256 == review.ReviewSHA256 || retry.ReuseBytes != review.RetainedBytes || retry.DownloadBytes != 0 {
		t.Fatalf("inaccurate retry: %+v", retry)
	}
	if result, err := installRuntime(ctx, next, f.anchor); err != nil || result.BinaryPath == "" {
		t.Fatalf("retry did not activate the intact staged copy: %v", err)
	}
}

func TestWindowsManagedRuntimeRepairAndReentry(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	f := newRuntimeFixture(t)
	o := f.optionsFor(t, home, "v1.0.0")
	review := f.prepare(t, o)
	digest := review.Plan.ManifestSHA256
	first, err := installRuntime(ctx, o, f.anchor)
	if err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, first.BinaryPath, []byte("corrupt"), 0700)
	noRepair := o
	noRepairSelection := *o.Runtime
	noRepair.Runtime = &noRepairSelection
	noRepairSelection.ReviewOnly = true
	noRepairSelection.ReviewedSHA256 = ""
	f.requested = nil
	if _, err := installRuntime(ctx, noRepair, f.anchor); err == nil || !strings.Contains(err.Error(), "Repair") {
		t.Fatalf("damaged active release without repair: %v", err)
	}

	// Simulate a reboot after moving the selected generation aside but
	// before publishing its replacement, plus an abandoned stage.
	final := first.InstallDir
	quarantine := filepath.Join(filepath.Dir(final), ".repair-"+digest)
	if err := os.Rename(final, quarantine); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(filepath.Dir(final), ".staging-leftover")
	if err := os.Mkdir(stale, 0700); err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, filepath.Join(stale, "partial"), []byte("partial"), 0600)

	repairOptions := o
	repairSelection := *o.Runtime
	repairOptions.Runtime = &repairSelection
	repairSelection.ReviewOnly = true
	repairSelection.ReviewedSHA256 = ""
	repairSelection.Repair = true
	f.requested = nil
	planned, err := installRuntime(ctx, repairOptions, f.anchor)
	if err != nil {
		t.Fatal(err)
	}
	if !planned.Plan.Repair || planned.Plan.ReuseBytes != 0 || planned.Plan.ManifestSHA256 != digest ||
		planned.Plan.PreviousSHA256 != digest || planned.Plan.RetainedBytes == 0 || planned.BinaryPath != "" {
		t.Fatalf("repair review: %+v", planned.Plan)
	}
	if _, err := os.Lstat(stale); err != nil {
		t.Fatalf("review changed interrupted staging: %v", err)
	}
	if _, err := os.Lstat(final); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("review changed the selected generation: %v", err)
	}
	repairSelection.ReviewOnly = false
	repairSelection.ReviewedSHA256 = planned.Plan.ReviewSHA256
	repaired, err := installRuntime(ctx, repairOptions, f.anchor)
	if err != nil {
		t.Fatal(err)
	}
	if !repaired.Plan.Repair || repaired.BinaryPath != first.BinaryPath || repaired.Plan.ReviewSHA256 != planned.Plan.ReviewSHA256 {
		t.Fatalf("repair result: %+v", repaired)
	}
	got, found, err := verifiedRuntime(ctx, home, o.Runtime.Target, f.anchor)
	if err != nil || !found || got.Runtime.ManifestSHA256 != digest {
		t.Fatalf("repaired active release: %v %v", found, err)
	}
	raw, err := os.ReadFile(repaired.BinaryPath)
	if err != nil || string(raw) == "corrupt" {
		t.Fatalf("repaired bytes were not restored: %q %v", raw, err)
	}
	for _, path := range []string{stale, quarantine} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("interrupted state remains at %s: %v", path, err)
		}
	}
	retry := f.prepare(t, o)
	if retry.Plan.ReuseBytes != retry.Plan.RetainedBytes || retry.Plan.DownloadBytes != 0 || retry.Plan.Repair {
		t.Fatalf("repaired generation was not reused: %+v", retry.Plan)
	}
}

func TestWindowsManagedRuntimeRepairRequiresTheSelectedRelease(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	f := newRuntimeFixture(t)
	o := f.optionsFor(t, home, "v1.0.0")
	review := f.prepare(t, o)
	first, err := installRuntime(ctx, o, f.anchor)
	if err != nil {
		t.Fatal(err)
	}
	receipt, found, err := ReadReceipt(home)
	if err != nil || !found || receipt.Runtime == nil || receipt.Runtime.ManifestSHA256 != review.Plan.ManifestSHA256 {
		t.Fatal(receipt, found, err)
	}
	writeFixtureFile(t, receipt.BinaryPath, []byte("corrupt"), 0700)
	other := f.optionsFor(t, home, "v1.0.1")
	selection := *other.Runtime
	selection.Repair = true
	selection.ReviewOnly = true
	selection.ReviewedSHA256 = ""
	other.Runtime = &selection
	if _, err := installRuntime(ctx, other, f.anchor); err == nil || !strings.Contains(err.Error(), "Repair") || !strings.Contains(err.Error(), "selected") {
		t.Fatalf("repair accepted a different release: %v", err)
	}
	active, found, err := ReadReceipt(home)
	if err != nil || !found || active.Runtime == nil || active.Runtime.ManifestSHA256 != receipt.Runtime.ManifestSHA256 ||
		active.Version != receipt.Version || active.BinaryPath != receipt.BinaryPath {
		t.Fatalf("failed repair changed selection: %+v %v %v", active, found, err)
	}
	if raw, err := os.ReadFile(receipt.BinaryPath); err != nil || string(raw) != "corrupt" {
		t.Fatalf("failed repair changed the selected generation: %q %v", raw, err)
	}
	entries, err := os.ReadDir(filepath.Dir(first.InstallDir))
	if err != nil || len(entries) != 1 || entries[0].Name() != review.Plan.ManifestSHA256 {
		t.Fatalf("failed repair created another generation: %v %v", entries, err)
	}
}

func TestWindowsManagedRuntimeRequiresReviewAndFixedRelease(t *testing.T) {
	ctx := t.Context()
	f := newRuntimeFixture(t)
	o := f.optionsFor(t, t.TempDir(), "v1.2.3")
	for name, alter := range map[string]func(*Options){
		"unsupported": func(o *Options) { o.Runtime.Target.Arch = "arm64" },
		"source":      func(o *Options) { o.InstallSource = true },
		"setup":       func(o *Options) { o.RunSetup = true },
		"floating":    func(o *Options) { o.Runtime.Version = "latest" },
		"profile":     func(o *Options) { o.Profile = "standard" },
		"unreviewed":  func(o *Options) { o.Runtime.ReviewOnly = false },
		"credentials": func(o *Options) { o.ReleaseBaseURL = "https://user@example.invalid/release" },
		"plaintext":   func(o *Options) { o.ReleaseBaseURL = "http://fixture.invalid" },
	} {
		t.Run(name, func(t *testing.T) {
			modified, selection := o, *o.Runtime
			modified.Runtime = &selection
			alter(&modified)
			if _, err := installRuntime(ctx, modified, f.anchor); err == nil || len(f.requested) != 0 {
				t.Fatalf("unsafe selection %v, acquired %v", err, f.requested)
			}
		})
	}
	f.prepare(t, o)
	f.requested = nil
	o.Runtime.ReviewedSHA256 = strings.Repeat("0", 64)
	if _, err := installRuntime(ctx, o, f.anchor); err == nil || len(f.requested) != 2 {
		t.Fatalf("stale approval %v, acquired %v", err, f.requested)
	}
	if entries, err := os.ReadDir(o.Home); err != nil || len(entries) != 0 {
		t.Fatal("unapproved home was changed", entries, err)
	}
	f.addReleaseInfo(t, ReleaseInfo{Version: "v1.2.3", Targets: []string{"windows/amd64"}, Dirty: true})
	o.Runtime.ReviewOnly = true
	o.Runtime.ReviewedSHA256 = ""
	if _, err := installRuntime(ctx, o, f.anchor); err == nil || !strings.Contains(err.Error(), "clean fixed release") {
		t.Fatal("dirty build", err)
	}
	o = f.optionsFor(t, o.Home, "v1.2.3")
	writeFixtureFile(t, o.SignaturePath, []byte("bad"), 0600)
	f.requested = nil
	if _, err := installRuntime(ctx, o, f.anchor); err == nil || len(f.requested) != 0 {
		t.Fatalf("signature failure %v, acquired %v", err, f.requested)
	}
}

func TestWindowsManagedRuntimeLocalFiles(t *testing.T) {
	f := newRuntimeFixture(t)
	o := f.optionsFor(t, t.TempDir(), "v1.2.3")
	o.Runtime.Files = f.dir
	if _, err := installRuntime(t.Context(), o, f.anchor); err == nil {
		t.Fatal("accepted two sources")
	}
	o.Download = nil
	o.ReleaseBaseURL = ""
	if err := o.applyDefaults(); err != nil {
		t.Fatal(err)
	}
	result, err := installRuntime(t.Context(), o, f.anchor)
	if err != nil {
		t.Fatal(err)
	}
	if result.Plan.LocalBytes == 0 || result.Plan.DownloadBytes != 0 || len(f.requested) > 0 {
		t.Fatal("local file accounting", result.Plan, f.requested)
	}
	o.Runtime.ReviewOnly = false
	o.Runtime.ReviewedSHA256 = result.Plan.ReviewSHA256
	if _, err := installRuntime(t.Context(), o, f.anchor); err != nil {
		t.Fatal(err)
	}
	if _, found, err := verifiedRuntime(t.Context(), o.Home, o.Runtime.Target, f.anchor); err != nil || !found {
		t.Fatal(found, err)
	}
}

func (f *runtimeFixture) optionsForLegacyV1(t *testing.T, home, version string) Options {
	t.Helper()
	o := f.optionsFor(t, home, version)
	target := o.Runtime.Target
	name := publicbundle.RuntimeAssetName(target)
	raw, err := os.ReadFile(filepath.Join(f.dir, name))
	if err != nil {
		t.Fatal(err)
	}
	var info publicbundle.RuntimeInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		t.Fatal(err)
	}
	info.SchemaVersion = publicbundle.RuntimeSchemaV1
	companion := publicbundle.CompanionAssetName(target)
	delete(info.Assets, companion)
	delete(info.Assets, companion+publicbundle.SidecarSuffix)
	encoded, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, filepath.Join(f.dir, name), append(encoded, '\n'), 0600)
	for _, asset := range []string{companion, companion + publicbundle.SidecarSuffix} {
		if err := os.Remove(filepath.Join(f.dir, asset)); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
	}
	f.addReleaseInfo(t, ReleaseInfo{Version: version, Targets: []string{"windows/amd64"}})
	return o
}

func runtimeFetchedAssets(t *testing.T, dir string, target publicbundle.Target) ([]string, uint64) {
	t.Helper()
	cli := publicbundle.CLIAssetName(target)
	assets := []string{}
	var total uint64
	for _, file := range publicbundle.RuntimeFiles(target) {
		if file.Asset == cli || file.Asset == cli+publicbundle.SidecarSuffix {
			continue
		}
		info, err := os.Lstat(filepath.Join(dir, file.Asset))
		if err != nil {
			t.Fatal(err)
		}
		assets = append(assets, file.Asset)
		total += uint64(info.Size())
	}
	return assets, total
}

func TestWindowsManagedRuntimeCompanionReviewInstallRepairAndTamper(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	f := newRuntimeFixture(t)
	o := f.optionsFor(t, home, "v1.2.3")
	target := o.Runtime.Target
	companionAsset := publicbundle.CompanionAssetName(target)
	companionPath := filepath.Join(f.dir, companionAsset)
	companionBytes, err := os.ReadFile(companionPath)
	if err != nil {
		t.Fatal(err)
	}

	review := f.prepare(t, o)
	fetchedAssets, expected := runtimeFetchedAssets(t, f.dir, target)
	if review.Plan.DownloadBytes != expected || review.Plan.RetainedBytes < expected {
		t.Fatalf("review bytes do not include the exact companion assets: %+v want download=%d", review.Plan, expected)
	}
	if review.Plan.LocalBytes != 0 || len(f.requested) != 2 {
		t.Fatalf("review acquired unexpected assets: %+v %v", review.Plan, f.requested)
	}

	f.requested = nil
	installed, err := installRuntime(ctx, o, f.anchor)
	if err != nil {
		t.Fatal(err)
	}
	wantRequested := append([]string{InfoAsset, publicbundle.RuntimeAssetName(target)}, fetchedAssets...)
	if strings.Join(f.requested, ",") != strings.Join(wantRequested, ",") {
		t.Fatalf("install acquired %v, want exact signed assets %v", f.requested, wantRequested)
	}
	got, found, err := verifiedRuntime(ctx, home, target, f.anchor)
	if err != nil || !found || got.Companion == nil {
		t.Fatalf("verified runtime companion = %+v, %v %v", got.Companion, found, err)
	}
	wantPath := filepath.Join(installed.InstallDir, publicbundle.WindowsCompanion)
	if got.Companion.Path != wantPath || got.Companion.Asset != companionAsset || got.Companion.Version != "v1.2.3" ||
		got.Companion.Revision != got.Revision || got.Companion.ManifestSHA256 != got.Runtime.ManifestSHA256 {
		t.Fatalf("companion identity = %+v", got.Companion)
	}
	raw, err := os.ReadFile(wantPath)
	if err != nil || string(raw) != string(companionBytes) {
		t.Fatalf("installed companion = %q, %v", raw, err)
	}
	info, err := os.Lstat(wantPath)
	if err != nil || info.Mode().Perm()&0o077 != 0 || info.Mode().Perm()&0o100 == 0 {
		t.Fatalf("companion permissions = %v, %v", info.Mode(), err)
	}
	sidecar, err := os.ReadFile(wantPath + publicbundle.SidecarSuffix)
	if err != nil || strings.TrimSpace(string(sidecar)) != strings.Repeat("a", 64) {
		t.Fatalf("companion sidecar = %q, %v", sidecar, err)
	}

	// Tampering or removing the companion fails closed; only exact-release
	// repair restores the signed bytes.
	writeFixtureFile(t, wantPath, []byte("unsigned companion"), 0700)
	if _, _, err := verifiedRuntime(ctx, home, target, f.anchor); err == nil {
		t.Fatal("tampered companion verified")
	}
	repair := o
	selection := *o.Runtime
	repair.Runtime = &selection
	selection.ReviewOnly = true
	selection.ReviewedSHA256 = ""
	selection.Repair = true
	f.requested = nil
	planned, err := installRuntime(ctx, repair, f.anchor)
	if err != nil || !planned.Plan.Repair || planned.Plan.ManifestSHA256 != review.Plan.ManifestSHA256 {
		t.Fatalf("repair review = %+v, %v", planned.Plan, err)
	}
	selection.ReviewOnly = false
	selection.ReviewedSHA256 = planned.Plan.ReviewSHA256
	if _, err := installRuntime(ctx, repair, f.anchor); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(wantPath); err != nil || string(raw) != string(companionBytes) {
		t.Fatalf("repaired companion = %q, %v", raw, err)
	}
	if err := os.Remove(wantPath); err != nil {
		t.Fatal(err)
	}
	if _, _, err := verifiedRuntime(ctx, home, target, f.anchor); err == nil {
		t.Fatal("missing companion verified")
	}
	repair.Runtime.ReviewOnly = true
	repair.Runtime.ReviewedSHA256 = ""
	planned, err = installRuntime(ctx, repair, f.anchor)
	if err != nil || !planned.Plan.Repair {
		t.Fatalf("missing companion repair review = %+v, %v", planned.Plan, err)
	}
	repair.Runtime.ReviewOnly = false
	repair.Runtime.ReviewedSHA256 = planned.Plan.ReviewSHA256
	if _, err := installRuntime(ctx, repair, f.anchor); err != nil {
		t.Fatal(err)
	}
	if _, found, err := verifiedRuntime(ctx, home, target, f.anchor); err != nil || !found {
		t.Fatalf("repaired runtime unavailable: %v %v", found, err)
	}
}

func TestWindowsManagedRuntimeRejectsUnsignedAndFingerprintMismatchedCompanion(t *testing.T) {
	target := publicbundle.Target{OS: "windows", Arch: "amd64"}
	companionAsset := publicbundle.CompanionAssetName(target)

	t.Run("unsigned", func(t *testing.T) {
		f := newRuntimeFixture(t)
		o := f.optionsFor(t, t.TempDir(), "v1.2.3")
		if err := os.Remove(filepath.Join(f.dir, companionAsset)); err != nil {
			t.Fatal(err)
		}
		f.addReleaseInfo(t, ReleaseInfo{Version: "v1.2.3", Targets: []string{"windows/amd64"}})
		if _, err := installRuntime(t.Context(), o, f.anchor); err == nil || !strings.Contains(err.Error(), companionAsset) {
			t.Fatalf("unsigned companion accepted: %v", err)
		}
	})
	t.Run("fingerprint", func(t *testing.T) {
		f := newRuntimeFixture(t)
		o := f.optionsFor(t, t.TempDir(), "v1.2.3")
		writeFixtureFile(t, filepath.Join(f.dir, companionAsset+publicbundle.SidecarSuffix), []byte(strings.Repeat("b", 64)+"\n"), 0600)
		if err := nodebundle.WriteRuntimeInfo(f.root, f.dir, "v1.2.3", target); err != nil {
			t.Fatal(err)
		}
		f.addReleaseInfo(t, ReleaseInfo{Version: "v1.2.3", Targets: []string{"windows/amd64"}})
		if _, err := installRuntime(t.Context(), o, f.anchor); err == nil || !strings.Contains(err.Error(), "build fingerprints") {
			t.Fatalf("mismatched companion fingerprint accepted: %v", err)
		}
	})
}

func TestWindowsManagedRuntimeLegacyV1UpgradesWithoutSurpriseCompanionDownload(t *testing.T) {
	ctx := t.Context()
	home := t.TempDir()
	f := newRuntimeFixture(t)
	legacy := f.optionsForLegacyV1(t, home, "v1.0.0")
	target := legacy.Runtime.Target
	review := f.prepare(t, legacy)
	expected := uint64(0)
	cli := publicbundle.CLIAssetName(target)
	for _, file := range publicbundle.RuntimeFilesForSchema(publicbundle.RuntimeSchemaV1, target) {
		if file.Asset == cli || file.Asset == cli+publicbundle.SidecarSuffix {
			continue
		}
		info, err := os.Lstat(filepath.Join(f.dir, file.Asset))
		if err != nil {
			t.Fatal(err)
		}
		expected += uint64(info.Size())
	}
	if review.Plan.DownloadBytes != expected {
		t.Fatalf("legacy review bytes = %d, want %d without companion", review.Plan.DownloadBytes, expected)
	}
	f.requested = nil
	first, err := installRuntime(ctx, legacy, f.anchor)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range f.requested {
		if strings.HasPrefix(name, "device-control-companion") {
			t.Fatalf("legacy install downloaded companion asset %s", name)
		}
	}
	got, found, err := verifiedRuntime(ctx, home, target, f.anchor)
	if err != nil || !found || got.Companion != nil {
		t.Fatalf("legacy verified companion = %+v, %v %v", got.Companion, found, err)
	}
	if _, err := os.Lstat(filepath.Join(first.InstallDir, publicbundle.WindowsCompanion)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("legacy generation unexpectedly has companion: %v", err)
	}

	next := f.optionsFor(t, home, "v1.0.1")
	nextReview := f.prepare(t, next)
	if nextReview.Plan.PreviousSHA256 != review.Plan.ManifestSHA256 {
		t.Fatalf("upgrade previous = %q", nextReview.Plan.PreviousSHA256)
	}
	second, err := installRuntime(ctx, next, f.anchor)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(second.InstallDir, publicbundle.WindowsCompanion)); err != nil {
		t.Fatalf("upgraded generation missing companion: %v", err)
	}
	got, found, err = verifiedRuntime(ctx, home, target, f.anchor)
	if err != nil || !found || got.Companion == nil {
		t.Fatalf("upgraded verified companion = %+v, %v %v", got.Companion, found, err)
	}
	previous, found, err := verifiedPreviousRuntime(ctx, home, target, f.anchor)
	if err != nil || !found || previous.Version != "v1.0.0" {
		t.Fatalf("legacy predecessor = %+v, %v %v", previous, found, err)
	}
	plan, err := reviewRuntimeRemoval(ctx, home, target, f.anchor)
	if err != nil {
		t.Fatal(err)
	}
	result, err := confirmRuntimeRemoval(ctx, home, plan.ReviewSHA256, target, f.anchor, os.RemoveAll)
	if err != nil || !result.Complete {
		t.Fatalf("removal = %+v, %v", result, err)
	}
	for _, dir := range []string{first.InstallDir, second.InstallDir} {
		if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("removal left generation %s: %v", dir, err)
		}
	}
}
