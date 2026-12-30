package appinstall

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/appdata"
	"github.com/vrooli/vrooli/internal/applist"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/releasetest"
	listv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// bundledComputer is a private bundled desktop fixture: a throwaway release
// key, an isolated catalog root and a home that starts empty. Its archives
// carry the repository's test-only startup proof so they qualify as bundled
// desktop packages. Nothing here executes a package or proves native start.
type bundledComputer struct {
	t    *testing.T
	key  releasetest.Key
	repo string
	home string
	run  fakeRuntime
	http *http.Client
	// calls counts requests through the controlled transport when set.
	calls atomic.Int32
}

type bundledCatalog struct {
	root string
	pin  string
}

type bundledPackage struct {
	publisher string
	released  time.Time
	stage     string
	signed    component.SignedEntry
	archive   []byte
	entry     []byte
}

func newBundledComputer(t *testing.T) *bundledComputer {
	t.Helper()
	repo, home := t.TempDir(), t.TempDir()
	testkitgo.WriteRepoContract(t, repo, "scenarios")
	key := releasetest.NewKey(t)
	must(t, os.MkdirAll(filepath.Join(repo, "install"), 0o755))
	must(t, os.WriteFile(filepath.Join(repo, "install", "vrooli-release.pub"), key.PublicPEM, 0o644))
	previous := applist.DesktopLayoutSHA256
	t.Cleanup(func() { applist.DesktopLayoutSHA256 = previous })
	return &bundledComputer{t: t, key: key, repo: repo, home: home,
		run: fakeRuntime{state: filepath.Join(t.TempDir(), "running"), root: repo, home: home}}
}

// desktopFiles is a minimal private desktop app tree. The binary and UI are
// non-executable fixture files named by DesktopLaunch; the fake runtime
// records which release was started instead of launching them.
func desktopFiles(says string) map[string]string {
	files := appFiles(says)
	files["api/alpha"] = "fixture binary " + says
	files["ui/index.html"] = "<html>" + says + "</html>"
	return files
}

// stagePackage packs one signed desktop package with its existing signed
// startup proof fixture. The proof is a test fixture; it does not attest a
// native start by this test.
func (b *bundledComputer) stagePackage(publisher string, released time.Time, says, artifactURL string) bundledPackage {
	b.t.Helper()
	return b.stagePackageOptions(publisher, released, says, artifactURL, true, true)
}

func (b *bundledComputer) stagePackageOptions(publisher string, released time.Time, says, artifactURL string, desktop, proof bool) bundledPackage {
	b.t.Helper()
	tree := filepath.Join(b.t.TempDir(), "tree")
	if desktop {
		writeFiles(b.t, tree, desktopFiles(says))
	} else {
		writeFiles(b.t, tree, appFiles(says))
	}
	stage := filepath.Join(b.t.TempDir(), "stage")
	must(b.t, os.MkdirAll(stage, 0o700))
	facts := component.Entry{
		Version: "1.0.0", Publisher: publisher, OS: "linux", Arch: "amd64", License: "MIT",
		ArtifactURL: artifactURL, ReleasedAt: released.UTC().Format(time.RFC3339),
	}
	if desktop {
		facts.Desktop = &component.DesktopLaunch{SchemaVersion: 1, Binary: "api/alpha", UI: "ui", Health: "/health"}
	}
	entry, err := component.PackApp(tree, filepath.Join(stage, "component.tar.gz"), facts)
	if err != nil {
		b.t.Fatal(err)
	}
	if desktop && proof {
		check := component.StartCheck{SchemaVersion: 2, SHA256: entry.SHA256, Started: true,
			CheckedAt: released.Add(time.Minute).UTC(), OS: entry.OS, Arch: entry.Arch,
			TreeSHA256: entry.TreeSHA256, Isolation: component.DesktopIsolation("linux")}
		rawCheck, err := json.Marshal(check)
		if err != nil {
			b.t.Fatal(err)
		}
		must(b.t, os.WriteFile(filepath.Join(stage, component.StartCheckFile), rawCheck, 0o600))
		if entry, err = entry.WithStartProof(stage); err != nil {
			b.t.Fatal(err)
		}
	}
	signed := b.key.Entry(b.t, entry)
	rawEntry, err := json.Marshal(signed)
	if err != nil {
		b.t.Fatal(err)
	}
	must(b.t, os.WriteFile(filepath.Join(stage, "entry.signed.json"), rawEntry, 0o600))
	archive, err := os.ReadFile(filepath.Join(stage, "component.tar.gz"))
	if err != nil {
		b.t.Fatal(err)
	}
	return bundledPackage{publisher: publisher, released: released, stage: stage, signed: signed, archive: archive, entry: rawEntry}
}

func (b *bundledComputer) baseTime(day int) time.Time {
	return time.Now().UTC().Truncate(time.Second).Add(-time.Duration(24-day) * time.Minute)
}

// catalog stages a private test catalog. With packages it pins a signed list
// that offers them as included desktop releases; with none it is an empty
// bundled installation whose acquisition comes only from explicit sources.
func (b *bundledComputer) catalog(packages ...bundledPackage) bundledCatalog {
	b.t.Helper()
	out := filepath.Join(b.t.TempDir(), "catalog")
	stage := applist.DesktopStage{Root: b.repo, Out: out, OS: "linux", Arch: "amd64"}
	if len(packages) > 0 {
		now := time.Now().UTC().Truncate(time.Second)
		list := &listv1.AppList{Sequence: 2, PublishedAt: timestamppb.New(now)}
		for _, p := range packages {
			entry := p.signed.Entry
			released, err := entry.Released()
			if err != nil {
				b.t.Fatal(err)
			}
			list.Apps = append(list.Apps, &listv1.ListedApp{Id: entry.ID, Name: "The " + entry.ID, Tagline: "Fixture.",
				Publisher: entry.Publisher, Price: listv1.AppPrice_APP_PRICE_INCLUDED,
				Packages: []*listv1.AppPackage{{Os: entry.OS, Arch: entry.Arch, Version: entry.Version,
					ReleasedAt: timestamppb.New(released), DownloadBytes: uint64(entry.Size), Sha256: entry.SHA256,
					EntryUrl: entry.ArtifactURL}}})
			stage.Packages = append(stage.Packages, p.stage)
		}
		rawList, err := protojson.Marshal(b.key.List(b.t, list))
		if err != nil {
			b.t.Fatal(err)
		}
		listPath := filepath.Join(b.t.TempDir(), "list.json")
		must(b.t, os.WriteFile(listPath, rawList, 0o600))
		stage.SignedList = listPath
	}
	pin, err := applist.StageDesktop(context.Background(), stage)
	if err != nil {
		b.t.Fatal(err)
	}
	return bundledCatalog{root: out, pin: pin}
}

func (b *bundledComputer) apps(cat bundledCatalog) *Apps {
	b.t.Helper()
	previous := applist.DesktopLayoutSHA256
	applist.DesktopLayoutSHA256 = cat.pin
	apps, err := Open(Options{Bundled: true, Root: cat.root, Home: b.home, Runtime: b.run,
		OS: "linux", Arch: "amd64", HTTP: b.http})
	applist.DesktopLayoutSHA256 = previous
	if err != nil {
		b.t.Fatal(err)
	}
	apps.free = func(string) (int64, error) { return b.room(), nil }
	return apps
}

func (b *bundledComputer) room() int64 { return 1 << 40 }

func (b *bundledComputer) data(name string) string {
	b.t.Helper()
	return read(b.t, filepath.Join(dataIn(b.home), name))
}

func (b *bundledComputer) running() string {
	b.t.Helper()
	path, err := os.ReadFile(b.run.state)
	if err != nil {
		return ""
	}
	return read(b.t, filepath.Join(string(path), "says"))
}

func (b *bundledComputer) look(apps *Apps) App {
	b.t.Helper()
	library, err := apps.Library(context.Background())
	if err != nil {
		b.t.Fatal(err)
	}
	if len(library.Unreadable) != 0 {
		b.t.Fatalf("unreadable: %v", library.Unreadable)
	}
	for _, item := range library.Apps {
		if item.ID == app {
			return item
		}
	}
	return App{}
}

func (b *bundledComputer) apply(apps *Apps, wish Wish) (Outcome, Plan, error) {
	b.t.Helper()
	plan, err := apps.Plan(context.Background(), wish)
	if err != nil {
		return Outcome{}, plan, err
	}
	if plan.Blocked != "" {
		return Outcome{}, plan, errors.New(plan.Blocked)
	}
	outcome, err := apps.Apply(context.Background(), wish, plan.Digest, nil)
	return outcome, plan, err
}

func TestBundledCatalogOfficialInstallUpdateRollbackAndOfflineReopen(t *testing.T) {
	b := newBundledComputer(t)
	b.http = &http.Client{Transport: countingTransport{calls: &b.calls}}
	first := b.stagePackage(component.VrooliPublisher, b.baseTime(1), "one", "https://example.test/package")
	if first.signed.Entry.ID != app || first.signed.Entry.Publisher != component.VrooliPublisher || !first.signed.Entry.HasDesktopProof() {
		t.Fatalf("first catalog release = %+v", first.signed.Entry)
	}
	cat1 := b.catalog(first)
	apps := b.apps(cat1)
	offer := b.look(apps)
	if offer.ID != app || offer.Offered == nil || !offer.Offered.Included || !offer.Offered.Qualified || offer.Offered.Publisher != component.VrooliPublisher {
		t.Fatalf("official bundled offer = %+v", offer)
	}
	wish := Wish{Action: ActionAdd, App: app}
	plan, err := apps.Plan(context.Background(), wish)
	if err != nil || plan.Blocked != "" || plan.To == nil || !plan.To.Included || !plan.To.Qualified || plan.To.Publisher != component.VrooliPublisher || plan.To.SourceKind != "" {
		t.Fatalf("official add plan = %+v, %v", plan, err)
	}
	if _, err := apps.Apply(context.Background(), wish, plan.Digest, nil); err != nil {
		t.Fatal(err)
	}
	if b.running() != "one" {
		t.Fatalf("running = %q", b.running())
	}
	look := b.look(apps)
	if look.Origin == "" || look.Installed == nil || !look.Installed.Included || !look.Installed.Qualified {
		t.Fatalf("installed official bundled app = %+v", look)
	}
	installedFirst := look.Installed.ID
	provenance, err := apps.Provenance(context.Background(), app)
	if err != nil || !provenance.Installed || provenance.Kind != SourceOfficial || provenance.Publisher != component.VrooliPublisher {
		t.Fatalf("official provenance = %+v, %v", provenance, err)
	}
	writeFiles(t, dataIn(b.home), map[string]string{"notes": "saved work"})
	// An official bundled install updates from the official list, not from a
	// separate local file.
	foreign := b.stagePackage(component.VrooliPublisher, b.baseTime(2), "foreign", "https://example.test/package")
	if blocked, err := apps.Plan(context.Background(), Wish{Action: ActionUpdate, App: app, Source: foreign.stage}); err != nil || !strings.Contains(blocked.Blocked, "official app list") || strings.Contains(blocked.Blocked, foreign.stage) {
		t.Fatalf("official origin source update = %+v, %v", blocked, err)
	}

	// A fresh process over the same bundled home sees the installed release
	// without asking the site or refreshing anything.
	reopened := b.apps(cat1)
	look = b.look(reopened)
	if look.Installed == nil || look.Installed.ID != b.look(apps).Installed.ID || b.running() != "one" {
		t.Fatalf("offline reopen = %+v, running %q", look, b.running())
	}

	second := b.stagePackage(component.VrooliPublisher, b.baseTime(2), "two", "https://example.test/package")
	if second.signed.Entry.ID != app || second.signed.Entry.Publisher != component.VrooliPublisher || !second.signed.Entry.HasDesktopProof() || second.signed.Entry.SHA256 == first.signed.Entry.SHA256 || !second.released.After(first.released) {
		t.Fatalf("second catalog release = %+v", second.signed.Entry)
	}
	cat2 := b.catalog(second)
	updated := b.apps(cat2)
	if look := b.look(updated); look.Update != UpdateAvailable {
		t.Fatalf("update state = %+v", look)
	}
	wish = Wish{Action: ActionUpdate, App: app}
	review, err := updated.Plan(context.Background(), wish)
	if err != nil || review.Blocked != "" || review.From == nil || review.From.ID != installedFirst || review.To == nil || review.To.ID == installedFirst || !review.To.Included || !review.To.Qualified || !review.To.ReleasedAt.Equal(second.released) {
		t.Fatalf("official update review = %+v, %v", review, err)
	}
	if b.running() != "one" || b.data("notes") != "saved work" {
		t.Fatalf("review changed state: running %q, notes %q", b.running(), b.data("notes"))
	}
	outcome, err := updated.Apply(context.Background(), wish, review.Digest, nil)
	if err != nil || outcome.Sentence == "" {
		t.Fatalf("official update = %+v, %v", outcome, err)
	}
	if b.running() != "two" || b.data("notes") != "saved work" {
		t.Fatalf("after official update running %q, notes %q", b.running(), b.data("notes"))
	}
	// Roll back to the release installed before the catalog update. It is no
	// longer included in catalog 2, but keeps its signed desktop proof offline.
	reopened = b.apps(cat2)
	if look := b.look(reopened); look.Previous == nil || look.Installed == nil || !look.Installed.Qualified {
		t.Fatalf("installed after catalog update = %+v", look)
	}
	wish = Wish{Action: ActionGoBack, App: app}
	review, err = reopened.Plan(context.Background(), wish)
	if err != nil || review.Blocked != "" || review.To == nil || review.To.ID != installedFirst || !review.To.Qualified {
		t.Fatalf("official go back review = %+v, %v", review, err)
	}
	if b.running() != "two" || b.data("notes") != "saved work" {
		t.Fatalf("go back review changed state: running %q, notes %q", b.running(), b.data("notes"))
	}
	outcome, err = reopened.Apply(context.Background(), wish, review.Digest, nil)
	if err != nil || outcome.Sentence == "" {
		t.Fatalf("official go back = %+v, %v", outcome, err)
	}
	if b.running() != "one" || b.data("notes") != "saved work" {
		t.Fatalf("after official go back running %q, notes %q", b.running(), b.data("notes"))
	}
	provenance, err = reopened.Provenance(context.Background(), app)
	if err != nil || !provenance.Installed || provenance.Publisher != component.VrooliPublisher {
		t.Fatalf("provenance after go back = %+v, %v", provenance, err)
	}
	if got := b.calls.Load(); got != 0 {
		t.Fatalf("bundled catalog lifecycle made %d network requests", got)
	}
}

// Changing the test fixture's release authority refuses the already installed
// release bytes even when the next catalog edition keeps the same app id and
// publisher name. Only the fixture trust anchor and release key change.
func TestBundledCatalogChangedReleaseAuthorityRefusesInstalledBytes(t *testing.T) {
	b := newBundledComputer(t)
	b.http = &http.Client{Transport: countingTransport{calls: &b.calls}}
	first := b.stagePackage(component.VrooliPublisher, b.baseTime(1), "one", "https://example.test/package")
	cat1 := b.catalog(first)
	apps := b.apps(cat1)
	if _, _, err := b.apply(apps, Wish{Action: ActionAdd, App: app}); err != nil {
		t.Fatal(err)
	}
	if b.running() != "one" {
		t.Fatalf("running = %q", b.running())
	}
	writeFiles(t, dataIn(b.home), map[string]string{"notes": "saved work"})
	installed := b.look(apps).Installed
	if installed == nil {
		t.Fatal("first release was not installed")
	}

	// Same app id and publisher, genuinely newer signed bytes, but a different
	// fixture release authority signs the second edition.
	newKey := releasetest.NewKey(t)
	b.key = newKey
	must(t, os.WriteFile(filepath.Join(b.repo, "install", "vrooli-release.pub"), newKey.PublicPEM, 0o644))
	second := b.stagePackage(component.VrooliPublisher, b.baseTime(2), "two", "https://example.test/package")
	if second.signed.Entry.ID != app || second.signed.Entry.Publisher != installed.Publisher || second.signed.Entry.Publisher != component.VrooliPublisher || !second.signed.Entry.HasDesktopProof() || !second.released.After(first.released) {
		t.Fatalf("second authority release = %+v, installed %+v", second.signed.Entry, installed)
	}
	cat2 := b.catalog(second)
	updated := b.apps(cat2)

	// The installed release was signed by the old authority, so it is unreadable
	// under the new one and the new catalog offer cannot replace it.
	library, err := updated.Library(context.Background())
	if err != nil {
		t.Fatalf("library after authority change = %v", err)
	}
	if reason := library.Unreadable[app]; !strings.Contains(reason, "key") {
		t.Fatalf("installed bytes refusal = %q", reason)
	} else if strings.Contains(reason, first.stage) || strings.Contains(reason, string(newKey.PublicPEM)) {
		t.Fatalf("installed bytes refusal leaked a path or key: %q", reason)
	}
	if class := library.Verification[app]; class != VerificationOtherInstallation {
		t.Fatalf("changed authority verification = %q", class)
	}
	if guidance := VerificationOtherInstallation.Reason(); !strings.Contains(guidance, "original Vrooli version and account") || strings.Contains(guidance, "Repair") || strings.Contains(guidance, "reset") || strings.Contains(guidance, "reinstall") {
		t.Fatalf("changed authority guidance = %q", guidance)
	}
	for _, item := range library.Apps {
		if item.ID == app && item.Installed != nil {
			t.Fatalf("installed old authority bytes were still accepted: %+v", item)
		}
	}
	for _, source := range []string{"", first.stage} {
		_, err := updated.Plan(context.Background(), Wish{Action: ActionUpdate, App: app, Source: source})
		if class, ok := appdata.OwnerClassOf(err); !ok || class != appdata.OwnerOtherInstallation {
			t.Fatalf("expected ownership refusal before considering an update, got %v", err)
		}
		if !strings.Contains(err.Error(), "open or back up") || strings.Contains(err.Error(), first.stage) {
			t.Fatalf("unsafe guidance under changed authority = %v", err)
		}
	}
	if _, err := updated.InspectSource(context.Background(), app, first.stage); err == nil || !strings.Contains(err.Error(), "right key") || strings.Contains(err.Error(), first.stage) {
		t.Fatalf("old authority inspect = %v", err)
	}
	if b.running() != "one" || b.data("notes") != "saved work" || b.calls.Load() != 0 {
		t.Fatalf("after changed authority refusal running %q, notes %q, calls %d", b.running(), b.data("notes"), b.calls.Load())
	}
}

func TestBundledLibraryProtectsUnknownOwnerRetainedWork(t *testing.T) {
	b := newBundledComputer(t)
	apps := b.apps(b.catalog())
	dir := filepath.Join(apps.appsRoot, "nooch", "config")
	must(t, os.MkdirAll(dir, 0o700))
	must(t, os.WriteFile(filepath.Join(dir, "saved.json"), []byte(`{"kept":true}`), 0o600))
	library, err := apps.Library(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if class := library.Verification["nooch"]; class != VerificationUnreadable {
		t.Fatalf("unknown owner verification = %q", class)
	}
	if reason := library.Unreadable["nooch"]; !strings.Contains(reason, "original Vrooli version and account") || strings.Contains(reason, dir) {
		t.Fatalf("unknown owner reason = %q", reason)
	}
	if _, claimed := library.RetainedBytes["nooch"]; claimed {
		t.Fatalf("unknown owner bytes were claimed: %v", library.RetainedBytes)
	}
	if _, copied := library.KeptData["nooch"]; copied {
		t.Fatalf("unknown owner copies were claimed: %v", library.KeptData)
	}
	if b.calls.Load() != 0 {
		t.Fatalf("unknown owner check made %d requests", b.calls.Load())
	}
}

// A bundled catalog can list an older included release while a person brings
// a newer signed release for the same app from a chosen local file. The
// explicit source is checked against its own signed entry, not mistaken for a
// package that must equal the catalog entry.
func TestBundledListedAppAcquiresNewerLocalSourceRelease(t *testing.T) {
	for _, publisher := range []string{component.VrooliPublisher, "Acme Apps"} {
		t.Run(publisher, func(t *testing.T) {
			b := newBundledComputer(t)
			catalogV1 := b.stagePackage(publisher, b.baseTime(1), "catalog-one", "https://example.test/package")
			cat := b.catalog(catalogV1)
			apps := b.apps(cat)
			ctx := context.Background()
			if look := b.look(apps); look.Offered == nil || !look.Offered.Included || look.Offered.Publisher != publisher {
				t.Fatalf("listed bundled offer = %+v", look)
			}
			sourceV2 := b.stagePackage(publisher, b.baseTime(2), "source-two", "https://example.test/package")
			wish := Wish{Action: ActionAdd, App: app, Source: sourceV2.stage}
			plan, err := apps.Plan(ctx, wish)
			if err != nil || plan.Blocked != "" || plan.To == nil || plan.To.SourceKind != SourceLocalFile || plan.To.Publisher != publisher || plan.To.ReleasedAt.Equal(b.baseTime(1)) {
				t.Fatalf("source add over listed app = %+v, %v", plan, err)
			}
			if _, err := apps.Apply(ctx, wish, plan.Digest, nil); err != nil {
				t.Fatal(err)
			}
			if b.running() != "source-two" {
				t.Fatalf("running = %q", b.running())
			}
			look := b.look(apps)
			if look.Installed == nil || look.Installed.SourceKind != SourceLocalFile || !look.Installed.Qualified || look.Update != UpdateCurrent {
				t.Fatalf("installed source over listed app = %+v", look)
			}
			sourceV3 := b.stagePackage(publisher, b.baseTime(3), "source-three", "https://example.test/package")
			outcome, plan, err := b.apply(apps, Wish{Action: ActionUpdate, App: app, Source: sourceV3.stage})
			if err != nil || outcome.Sentence == "" || plan.To == nil || plan.To.SourceKind != SourceLocalFile || !plan.To.Qualified {
				t.Fatalf("source update over listed app = %+v, %+v, %v", outcome, plan, err)
			}
			if b.running() != "source-three" {
				t.Fatalf("running after source update = %q", b.running())
			}
		})
	}
}

type countingTransport struct{ calls *atomic.Int32 }

func (c countingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	c.calls.Add(1)
	return nil, errors.New("unexpected network request")
}

func TestBundledSourceLocalFileLifecycleAndRefusals(t *testing.T) {
	for _, publisher := range []string{component.VrooliPublisher, "Acme Apps"} {
		t.Run(publisher, func(t *testing.T) {
			b := newBundledComputer(t)
			b.http = &http.Client{Transport: countingTransport{calls: &b.calls}}
			cat := b.catalog()
			apps := b.apps(cat)
			ctx := context.Background()

			// Negative package shapes are refused before any install.
			noProof := b.stagePackageOptions(publisher, b.baseTime(1), "unproven", "https://example.test/package", true, false)
			offer, err := apps.InspectSource(ctx, "", noProof.stage)
			if err != nil || !offer.Compatible || offer.Proof || offer.Kind != SourceLocalFile {
				t.Fatalf("no-proof inspect = %+v, %v", offer, err)
			}
			if plan, err := apps.Plan(ctx, Wish{Action: ActionAdd, App: app, Source: noProof.stage}); err != nil || !strings.Contains(plan.Blocked, "signed startup check") {
				t.Fatalf("no-proof plan = %+v, %v", plan, err)
			}
			notDesktop := b.stagePackageOptions(publisher, b.baseTime(1), "plain", "https://example.test/package", false, false)
			offer, err = apps.InspectSource(ctx, "", notDesktop.stage)
			if err != nil || offer.Compatible || !offer.Proof {
				t.Fatalf("non-desktop inspect = %+v, %v", offer, err)
			}
			if plan, err := apps.Plan(ctx, Wish{Action: ActionAdd, App: app, Source: notDesktop.stage}); err != nil || !strings.Contains(plan.Blocked, "different system or runtime") {
				t.Fatalf("non-desktop plan = %+v, %v", plan, err)
			}

			v1 := b.stagePackage(publisher, b.baseTime(1), "one", "https://example.test/package")
			offer, err = apps.InspectSource(ctx, "", v1.stage)
			if err != nil {
				t.Fatal(err)
			}
			if offer.AppID != app || offer.Publisher != publisher || offer.Kind != SourceLocalFile || !offer.Compatible || !offer.Proof || offer.Installed || offer.CanUpdate {
				t.Fatalf("local inspect = %+v", offer)
			}
			if offer.Fingerprint == "" || strings.Contains(offer.Fingerprint, v1.stage) {
				t.Fatalf("local fingerprint = %q", offer.Fingerprint)
			}
			wish := Wish{Action: ActionAdd, App: app, Source: v1.stage}
			plan, err := apps.Plan(ctx, wish)
			if err != nil || plan.Blocked != "" || plan.To == nil || plan.To.SourceKind != SourceLocalFile || plan.To.SourceFingerprint != offer.Fingerprint || !plan.To.Qualified || plan.To.Publisher != publisher {
				t.Fatalf("local add plan = %+v, %v", plan, err)
			}
			encoded, err := json.Marshal(plan)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(encoded), v1.stage) || strings.Contains(strings.Join(plan.Sentences, " "), v1.stage) {
				t.Fatalf("plan leaked local locator: %s", encoded)
			}
			outcome, err := apps.Apply(ctx, wish, plan.Digest, nil)
			if err != nil || outcome.Sentence == "" || strings.Contains(outcome.Sentence, v1.stage) {
				t.Fatalf("local add = %+v, %v", outcome, err)
			}
			if b.running() != "one" {
				t.Fatalf("running = %q", b.running())
			}
			look := b.look(apps)
			if look.Origin == "" || look.Installed == nil || look.Installed.Publisher != publisher || look.Installed.SourceKind != SourceLocalFile || look.Installed.SourceFingerprint != offer.Fingerprint || !look.Installed.Qualified {
				t.Fatalf("installed local source = %+v", look)
			}
			provenance, err := apps.Provenance(ctx, app)
			if err != nil || !provenance.Installed || provenance.Kind != SourceLocalFile || provenance.Fingerprint != offer.Fingerprint || provenance.Publisher != publisher || provenance.ReleaseID != look.Installed.ID {
				t.Fatalf("local provenance = %+v, %v", provenance, err)
			}
			record, err := os.ReadFile(filepath.Join(b.home, ".vrooli", "apps", app, look.Installed.ID+".source.json"))
			if err != nil || strings.Contains(string(record), v1.stage) || !strings.Contains(string(record), offer.Fingerprint) {
				t.Fatalf("source record = %s, %v", record, err)
			}
			writeFiles(t, dataIn(b.home), map[string]string{"notes": "saved work"})

			// A fresh process sees the same installed app and data offline.
			reopened := b.apps(cat)
			look = b.look(reopened)
			if look.Installed == nil || look.Installed.SourceKind != SourceLocalFile || b.running() != "one" || b.data("notes") != "saved work" {
				t.Fatalf("offline reopen = %+v, running %q", look, b.running())
			}

			v2 := b.stagePackage(publisher, b.baseTime(2), "two", "https://example.test/package")
			updatedOffer, err := reopened.InspectSource(ctx, app, v2.stage)
			if err != nil || !updatedOffer.Installed || !updatedOffer.CanUpdate || updatedOffer.Publisher != publisher {
				t.Fatalf("newer inspect = %+v, %v", updatedOffer, err)
			}
			sameOffer, err := reopened.InspectSource(ctx, app, v1.stage)
			if err != nil || !sameOffer.Installed || sameOffer.CanUpdate {
				t.Fatalf("same inspect = %+v, %v", sameOffer, err)
			}

			other := b.stagePackage("Other Publisher", b.baseTime(2), "other", "https://example.test/package")
			otherOffer, err := reopened.InspectSource(ctx, app, other.stage)
			if err != nil || !otherOffer.Installed || otherOffer.CanUpdate {
				t.Fatalf("other publisher inspect = %+v, %v", otherOffer, err)
			}
			blocked, err := reopened.Plan(ctx, Wish{Action: ActionUpdate, App: app, Source: other.stage})
			if err != nil || !strings.Contains(blocked.Blocked, "not replaced") || strings.Contains(blocked.Blocked, other.stage) {
				t.Fatalf("cross-publisher update plan = %+v, %v", blocked, err)
			}
			if b.running() != "one" || b.data("notes") != "saved work" {
				t.Fatalf("cross-publisher plan changed state: running %q", b.running())
			}

			outcome, plan, err = b.apply(reopened, Wish{Action: ActionUpdate, App: app, Source: v2.stage})
			if err != nil || outcome.Sentence == "" || plan.To == nil || plan.To.SourceKind != SourceLocalFile || !plan.To.Qualified {
				t.Fatalf("local update = %+v, %+v, %v", outcome, plan, err)
			}
			if b.running() != "two" || b.data("notes") != "saved work" {
				t.Fatalf("after local update running %q, notes %q", b.running(), b.data("notes"))
			}
			provenance, err = reopened.Provenance(ctx, app)
			if err != nil || provenance.ReleaseID != b.look(reopened).Installed.ID || provenance.Kind != SourceLocalFile {
				t.Fatalf("provenance after update = %+v, %v", provenance, err)
			}

			// Roll back to the earlier source release without losing work.
			outcome, plan, err = b.apply(reopened, Wish{Action: ActionGoBack, App: app})
			if err != nil || outcome.Sentence == "" || plan.To == nil || !plan.To.Qualified {
				t.Fatalf("local go back = %+v, %+v, %v", outcome, plan, err)
			}
			if b.running() != "one" || b.data("notes") != "saved work" {
				t.Fatalf("after local go back running %q, notes %q", b.running(), b.data("notes"))
			}

			// A local archive changed after approval is refused; the running
			// release and saved work stay exactly as they were.
			v3 := b.stagePackage(publisher, b.baseTime(3), "three", "https://example.test/package")
			approved, err := reopened.Plan(ctx, Wish{Action: ActionUpdate, App: app, Source: v3.stage})
			if err != nil || approved.Blocked != "" {
				t.Fatalf("v3 plan = %+v, %v", approved, err)
			}
			tamperedArchive := filepath.Join(v3.stage, "component.tar.gz")
			rawArchive, err := os.ReadFile(tamperedArchive)
			if err != nil {
				t.Fatal(err)
			}
			rawArchive[len(rawArchive)/2] ^= 0xff
			must(t, os.WriteFile(tamperedArchive, rawArchive, 0o600))
			if _, err := reopened.Apply(ctx, Wish{Action: ActionUpdate, App: app, Source: v3.stage}, approved.Digest, nil); err == nil || strings.Contains(err.Error(), v3.stage) {
				t.Fatalf("tampered local archive = %v", err)
			}
			if b.running() != "one" || b.data("notes") != "saved work" {
				t.Fatalf("tampered archive changed state: running %q", b.running())
			}

			// A changed startup receipt, a forged entry and a path-less refusal
			// never echo the private local path.
			badStart := b.stagePackage(publisher, b.baseTime(4), "four", "https://example.test/package")
			startPath := filepath.Join(badStart.stage, component.StartCheckFile)
			rawStart, err := os.ReadFile(startPath)
			if err != nil {
				t.Fatal(err)
			}
			var check component.StartCheck
			if err := json.Unmarshal(rawStart, &check); err != nil {
				t.Fatal(err)
			}
			check.Started = false
			rawStart, err = json.Marshal(check)
			if err != nil {
				t.Fatal(err)
			}
			must(t, os.WriteFile(startPath, rawStart, 0o600))
			if _, err := reopened.InspectSource(ctx, app, badStart.stage); err == nil || strings.Contains(err.Error(), badStart.stage) {
				t.Fatalf("tampered startup receipt = %v", err)
			}

			forged := b.stagePackage(publisher, b.baseTime(5), "five", "https://example.test/package")
			entryPath := filepath.Join(forged.stage, "entry.signed.json")
			var signed component.SignedEntry
			if err := json.Unmarshal(forged.entry, &signed); err != nil {
				t.Fatal(err)
			}
			signed.Entry.Version = "9.9.9"
			rawForged, err := json.Marshal(signed)
			if err != nil {
				t.Fatal(err)
			}
			must(t, os.WriteFile(entryPath, rawForged, 0o600))
			if _, err := reopened.InspectSource(ctx, app, forged.stage); err == nil || strings.Contains(err.Error(), forged.stage) {
				t.Fatalf("tampered signed entry = %v", err)
			}

			// Removing the app keeps the work and its publisher binding; a
			// different publisher cannot claim that saved work in this desktop.
			if _, _, err := b.apply(reopened, Wish{Action: ActionRemove, App: app}); err != nil {
				t.Fatalf("remove = %v", err)
			}
			if b.data("notes") != "saved work" {
				t.Fatalf("remove lost saved work: %q", b.data("notes"))
			}
			if plan, err := reopened.Plan(ctx, Wish{Action: ActionAdd, App: app, Source: other.stage}); err != nil || !strings.Contains(plan.Blocked, "different publisher") {
				t.Fatalf("cross-publisher add after removal = %+v, %v", plan, err)
			}
			if b.data("notes") != "saved work" {
				t.Fatalf("refused cross-publisher add changed data: %q", b.data("notes"))
			}
			if got := b.calls.Load(); got != 0 {
				t.Fatalf("local route made %d network requests", got)
			}
		})
	}
}

func TestBundledSourceHTTPSLinkLifecycleAndRefusals(t *testing.T) {
	for _, publisher := range []string{component.VrooliPublisher, "Acme Apps"} {
		t.Run(publisher, func(t *testing.T) {
			b := newBundledComputer(t)
			cat := b.catalog()
			ctx := context.Background()
			var mu sync.RWMutex
			var servedEntry, servedArchive []byte
			var up atomic.Bool
			up.Store(true)
			mux := http.NewServeMux()
			mux.HandleFunc("GET /entry", func(w http.ResponseWriter, r *http.Request) {
				mu.RLock()
				entry := servedEntry
				mu.RUnlock()
				if !up.Load() {
					http.Error(w, "gone", http.StatusServiceUnavailable)
					return
				}
				_, _ = w.Write(entry)
			})
			mux.HandleFunc("GET /package", func(w http.ResponseWriter, r *http.Request) {
				mu.RLock()
				archive := servedArchive
				mu.RUnlock()
				if !up.Load() {
					http.Error(w, "gone", http.StatusServiceUnavailable)
					return
				}
				_, _ = w.Write(archive)
			})
			mux.HandleFunc("GET /redirect", func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "http://127.0.0.1:1/entry", http.StatusFound)
			})
			server := httptest.NewTLSServer(mux)
			defer server.Close()
			serve := func(p bundledPackage) {
				mu.Lock()
				servedEntry, servedArchive = p.entry, p.archive
				mu.Unlock()
			}
			artifactURL := server.URL + "/package"
			b.http = server.Client()
			apps := b.apps(cat)
			sourceURL := server.URL + "/entry"

			v1 := b.stagePackage(publisher, b.baseTime(1), "one", artifactURL)
			serve(v1)
			offer, err := apps.InspectSource(ctx, "", sourceURL)
			if err != nil {
				t.Fatal(err)
			}
			if offer.Kind != SourceHTTPSLink || offer.AppID != app || offer.Publisher != publisher || !offer.Compatible || !offer.Proof || offer.Installed || offer.CanUpdate {
				t.Fatalf("https inspect = %+v", offer)
			}
			if offer.Fingerprint == "" || strings.Contains(offer.Fingerprint, server.URL) {
				t.Fatalf("https fingerprint = %q", offer.Fingerprint)
			}
			wish := Wish{Action: ActionAdd, App: app, Source: sourceURL}
			plan, err := apps.Plan(ctx, wish)
			if err != nil || plan.Blocked != "" || plan.To == nil || plan.To.SourceKind != SourceHTTPSLink || plan.To.SourceFingerprint != offer.Fingerprint || !plan.To.Qualified || plan.To.Publisher != publisher {
				t.Fatalf("https add plan = %+v, %v", plan, err)
			}
			encoded, err := json.Marshal(plan)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(encoded), server.URL) || strings.Contains(strings.Join(plan.Sentences, " "), server.URL) {
				t.Fatalf("plan leaked source link: %s", encoded)
			}
			outcome, err := apps.Apply(ctx, wish, plan.Digest, nil)
			if err != nil || outcome.Sentence == "" || strings.Contains(outcome.Sentence, server.URL) {
				t.Fatalf("https add = %+v, %v", outcome, err)
			}
			if b.running() != "one" {
				t.Fatalf("running = %q", b.running())
			}
			look := b.look(apps)
			if look.Installed == nil || look.Installed.SourceKind != SourceHTTPSLink || look.Installed.SourceFingerprint != offer.Fingerprint || !look.Installed.Qualified || look.Installed.Publisher != publisher {
				t.Fatalf("installed https source = %+v", look)
			}
			provenance, err := apps.Provenance(ctx, app)
			if err != nil || !provenance.Installed || provenance.Kind != SourceHTTPSLink || provenance.Fingerprint != offer.Fingerprint || provenance.Publisher != publisher || provenance.ReleaseID != look.Installed.ID {
				t.Fatalf("https provenance = %+v, %v", provenance, err)
			}
			record, err := os.ReadFile(filepath.Join(b.home, ".vrooli", "apps", app, look.Installed.ID+".source.json"))
			if err != nil || strings.Contains(string(record), server.URL) || !strings.Contains(string(record), offer.Fingerprint) {
				t.Fatalf("https source record = %s, %v", record, err)
			}
			writeFiles(t, dataIn(b.home), map[string]string{"notes": "saved work"})

			v2 := b.stagePackage(publisher, b.baseTime(2), "two", artifactURL)
			serve(v2)
			updatedOffer, err := apps.InspectSource(ctx, app, sourceURL)
			if err != nil || !updatedOffer.Installed || !updatedOffer.CanUpdate || updatedOffer.Publisher != publisher {
				t.Fatalf("https newer inspect = %+v, %v", updatedOffer, err)
			}
			outcome, plan, err = b.apply(apps, Wish{Action: ActionUpdate, App: app, Source: sourceURL})
			if err != nil || outcome.Sentence == "" || plan.To == nil || plan.To.SourceKind != SourceHTTPSLink || !plan.To.Qualified {
				t.Fatalf("https update = %+v, %+v, %v", outcome, plan, err)
			}
			if b.running() != "two" || b.data("notes") != "saved work" {
				t.Fatalf("after https update running %q, notes %q", b.running(), b.data("notes"))
			}
			outcome, plan, err = b.apply(apps, Wish{Action: ActionGoBack, App: app})
			if err != nil || outcome.Sentence == "" || plan.To == nil || !plan.To.Qualified {
				t.Fatalf("https go back = %+v, %+v, %v", outcome, plan, err)
			}
			if b.running() != "one" || b.data("notes") != "saved work" {
				t.Fatalf("after https go back running %q, notes %q", b.running(), b.data("notes"))
			}

			// A same-length changed download after approval is refused.
			v3 := b.stagePackage(publisher, b.baseTime(3), "three", artifactURL)
			serve(v3)
			approved, err := apps.Plan(ctx, Wish{Action: ActionUpdate, App: app, Source: sourceURL})
			if err != nil || approved.Blocked != "" {
				t.Fatalf("https v3 plan = %+v, %v", approved, err)
			}
			badArchive := append([]byte(nil), v3.archive...)
			badArchive[len(badArchive)/2] ^= 0xff
			mu.Lock()
			servedArchive = badArchive
			mu.Unlock()
			if _, err := apps.Apply(ctx, Wish{Action: ActionUpdate, App: app, Source: sourceURL}, approved.Digest, nil); err == nil {
				t.Fatal("tampered HTTPS artifact was accepted")
			}
			if b.running() != "one" || b.data("notes") != "saved work" {
				t.Fatalf("tampered https archive changed state: running %q", b.running())
			}

			// A different publisher cannot replace it from a separate link.
			other := b.stagePackage("Other Publisher", b.baseTime(4), "other", artifactURL)
			serve(other)
			blocked, err := apps.Plan(ctx, Wish{Action: ActionUpdate, App: app, Source: sourceURL})
			if err != nil || !strings.Contains(blocked.Blocked, "not replaced") || strings.Contains(blocked.Blocked, server.URL) {
				t.Fatalf("https cross-publisher plan = %+v, %v", blocked, err)
			}
			if b.running() != "one" || b.data("notes") != "saved work" {
				t.Fatalf("cross-publisher https plan changed state: running %q", b.running())
			}

			// A forged signed entry is refused without echoing the link.
			var forged component.SignedEntry
			if err := json.Unmarshal(v3.entry, &forged); err != nil {
				t.Fatal(err)
			}
			forged.Entry.Version = "9.9.9"
			rawForged, err := json.Marshal(forged)
			if err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			servedEntry = rawForged
			mu.Unlock()
			if _, err := apps.InspectSource(ctx, app, sourceURL); err == nil || strings.Contains(err.Error(), server.URL) {
				t.Fatalf("forged https entry = %v", err)
			}

			// Redirects to plain HTTP stay refused, and the link is not echoed.
			if _, err := apps.InspectSource(ctx, app, server.URL+"/redirect"); err == nil || strings.Contains(err.Error(), server.URL) || strings.Contains(err.Error(), "127.0.0.1") {
				t.Fatalf("https redirect guard = %v", err)
			}

			// Reopen with the source unreachable: the installed release and
			// saved work still open, and an offline update changes nothing.
			mu.Lock()
			up.Store(false)
			mu.Unlock()
			server.Close()
			offline := b.apps(cat)
			look = b.look(offline)
			if look.Installed == nil || look.Installed.SourceKind != SourceHTTPSLink || b.running() != "one" || b.data("notes") != "saved work" {
				t.Fatalf("offline reopen = %+v, running %q", look, b.running())
			}
			offlinePlan, err := offline.Plan(ctx, Wish{Action: ActionUpdate, App: app, Source: sourceURL})
			if err != nil || offlinePlan.Blocked == "" || strings.Contains(offlinePlan.Blocked, server.URL) {
				t.Fatalf("offline update plan = %+v, %v", offlinePlan, err)
			}
			if b.running() != "one" || b.data("notes") != "saved work" {
				t.Fatalf("offline update plan changed state: running %q", b.running())
			}
		})
	}
}
