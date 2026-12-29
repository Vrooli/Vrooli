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

	repocontract "github.com/vrooli/repo-contract-go"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/releasetest"
)

func (c *computer) sourceStageFrom(publisher string, day int, says string, artifactURL string) (string, component.SignedEntry) {
	c.t.Helper()
	tree := filepath.Join(c.t.TempDir(), "tree")
	writeFiles(c.t, tree, appFiles(says))
	stage := filepath.Join(c.t.TempDir(), "stage")
	must(c.t, os.MkdirAll(stage, 0o700))
	entry, err := component.PackApp(tree, filepath.Join(stage, "component.tar.gz"), component.Entry{
		Version: "1.0.0", Publisher: publisher, OS: "linux", Arch: "amd64", License: "MIT",
		ArtifactURL: artifactURL, ReleasedAt: time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC).Format(time.RFC3339),
	})
	if err != nil {
		c.t.Fatal(err)
	}
	signed := c.site.Key.Entry(c.t, entry)
	raw, err := json.Marshal(signed)
	if err != nil {
		c.t.Fatal(err)
	}
	must(c.t, os.WriteFile(filepath.Join(stage, "entry.signed.json"), raw, 0o600))
	return stage, signed
}

func (c *computer) localSource(day int, says string) (string, component.SignedEntry) {
	return c.sourceStageFrom(component.VrooliPublisher, day, says, "https://example.test/package")
}

func (c *computer) applySource(action Action, location string) (Outcome, Plan, error) {
	c.t.Helper()
	wish := Wish{Action: action, App: app, Source: location}
	plan, err := c.apps().Plan(context.Background(), wish)
	if err != nil {
		return Outcome{}, plan, err
	}
	if plan.Blocked != "" {
		return Outcome{}, plan, errors.New(plan.Blocked)
	}
	out, err := c.apps().Apply(context.Background(), wish, plan.Digest, nil)
	return out, plan, err
}

func TestLocalSourceAddsAndRecordsProvenanceWithoutLocator(t *testing.T) {
	c := newComputer(t)
	stage, _ := c.localSource(1, "one")
	inspect, err := c.apps().InspectSource(context.Background(), "", stage)
	if err != nil {
		t.Fatal(err)
	}
	if inspect.AppID != app || inspect.Kind != SourceLocalFile || !inspect.Compatible || !inspect.Proof || inspect.Installed || inspect.CanUpdate {
		t.Fatalf("inspect = %+v", inspect)
	}
	if inspect.Fingerprint == "" || strings.Contains(inspect.Fingerprint, stage) {
		t.Fatalf("fingerprint = %q", inspect.Fingerprint)
	}

	outcome, plan, err := c.applySource(ActionAdd, stage)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Sentence == "" || plan.Wish.Source != stage || plan.To == nil || plan.To.SourceKind != SourceLocalFile {
		t.Fatalf("outcome = %+v, plan = %+v", outcome, plan)
	}
	if c.running() != "one" {
		t.Fatalf("running = %q", c.running())
	}
	encoded, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), stage) || strings.Contains(strings.Join(plan.Sentences, " "), stage) {
		t.Fatalf("plan leaked private locator: %s", encoded)
	}
	look := c.look()
	if look.SourceKind != SourceLocalFile || look.SourceFingerprint != inspect.Fingerprint || look.Installed == nil || look.Installed.SourceKind != SourceLocalFile {
		t.Fatalf("look = %+v", look)
	}
	provenance, err := c.apps().Provenance(context.Background(), app)
	if err != nil {
		t.Fatal(err)
	}
	if !provenance.Installed || provenance.Kind != SourceLocalFile || provenance.Fingerprint != inspect.Fingerprint || provenance.ReleaseID != look.Installed.ID {
		t.Fatalf("provenance = %+v", provenance)
	}
	record, err := os.ReadFile(filepath.Join(c.appDir(), look.Installed.ID+".source.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(record), stage) || !strings.Contains(string(record), inspect.Fingerprint) {
		t.Fatalf("source record = %s", record)
	}

	newer, _ := c.localSource(2, "two")
	inspectNewer, err := c.apps().InspectSource(context.Background(), app, newer)
	if err != nil {
		t.Fatal(err)
	}
	if !inspectNewer.Installed || !inspectNewer.CanUpdate {
		t.Fatalf("newer inspect = %+v", inspectNewer)
	}
	same, _ := c.apps().InspectSource(context.Background(), app, stage)
	if !same.Installed || same.CanUpdate {
		t.Fatalf("same inspect = %+v", same)
	}
}

func TestLocalSourceThroughEntryFileAndOfflineUpdate(t *testing.T) {
	c := newComputer(t)
	stage, _ := c.localSource(1, "one")
	// A path to entry.signed.json with its archive beside it is the same stage.
	outcome, _, err := c.applySource(ActionAdd, filepath.Join(stage, "entry.signed.json"))
	if err != nil || outcome.Sentence == "" {
		t.Fatalf("add: %+v, %v", outcome, err)
	}
	// Updating from the official list is refused for a third-party install.
	plan := c.plan(Wish{Action: ActionUpdate, App: app})
	if !strings.Contains(plan.Blocked, "separate source") {
		t.Fatalf("official update of third-party app was not blocked: %q", plan.Blocked)
	}
	// A different publisher cannot replace it.
	other, _ := c.sourceStageFrom("Somebody else", 3, "other", "https://example.test/package")
	plan = c.plan(Wish{Action: ActionUpdate, App: app, Source: other})
	if !strings.Contains(plan.Blocked, "not replaced") {
		t.Fatalf("other publisher was not blocked: %q", plan.Blocked)
	}
	// The same publisher from an explicit local source works without the site.
	newer, _ := c.localSource(2, "two")
	outcome, _, err = c.applySource(ActionUpdate, newer)
	if err != nil || c.running() != "two" {
		t.Fatalf("update: %+v, %v, running %q", outcome, err, c.running())
	}
	provenance, err := c.apps().Provenance(context.Background(), app)
	if err != nil || provenance.ReleaseID != c.look().Installed.ID {
		t.Fatalf("provenance = %+v, %v", provenance, err)
	}
}

func TestLocalSourceRefusesChangedArtifactsAndPaths(t *testing.T) {
	c := newComputer(t)
	stage, _ := c.localSource(1, "one")
	wish := Wish{Action: ActionAdd, App: app, Source: stage}
	plan, err := c.apps().Plan(context.Background(), wish)
	if err != nil || plan.Blocked != "" {
		t.Fatalf("plan = %+v, %v", plan, err)
	}
	// Same size, different bytes after approval: the signed digest refuses it.
	archive := filepath.Join(stage, "component.tar.gz")
	raw, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)/2] ^= 0xff
	must(t, os.WriteFile(archive, raw, 0o600))
	if _, err := c.apps().Apply(context.Background(), wish, plan.Digest, nil); err == nil {
		t.Fatal("changed local artifact was accepted")
	}
	if c.look().Origin != "" {
		t.Fatal("changed local artifact left an installed app")
	}
	// A changed size is refused even at inspection.
	if _, err := c.apps().InspectSource(context.Background(), app, stage); err == nil || strings.Contains(err.Error(), stage) {
		t.Fatalf("changed size inspect = %v", err)
	}
	// A symlinked source is refused.
	link := filepath.Join(t.TempDir(), "link")
	must(t, os.Symlink(stage, link))
	if _, err := c.apps().InspectSource(context.Background(), app, link); err == nil || strings.Contains(err.Error(), link) {
		t.Fatalf("symlink inspect = %v", err)
	}
	// Insecure links, credentials, and fragments are refused without echoing them.
	for _, bad := range []string{"http://example.test/pkg", "https://user:pass@example.test/pkg", "https://example.test/pkg#frag"} {
		if _, err := c.apps().InspectSource(context.Background(), app, bad); err == nil {
			t.Errorf("accepted %q", bad)
		} else if strings.Contains(err.Error(), bad) || strings.Contains(err.Error(), "user:pass") {
			t.Errorf("error leaked locator: %v", err)
		}
	}
	// A package for another app is refused.
	otherStage, _ := c.localSource(1, "fresh")
	if _, err := c.apps().InspectSource(context.Background(), app, otherStage); err != nil {
		t.Fatalf("alpha inspect: %v", err)
	}
	if offer, err := c.apps().InspectSource(context.Background(), "beta", otherStage); err == nil || offer.AppID != "" {
		t.Fatalf("wrong app accepted: %+v, %v", offer, err)
	}
}

func tlsSourcePackage(t *testing.T, key interface {
	Entry(tb testing.TB, entry component.Entry) component.SignedEntry
}, day int, says string) (component.SignedEntry, []byte) {
	t.Helper()
	tree := filepath.Join(t.TempDir(), "tree")
	writeFiles(t, tree, appFiles(says))
	archive := filepath.Join(t.TempDir(), "component.tar.gz")
	entry, err := component.PackApp(tree, archive, component.Entry{
		Version: "1.0.0", Publisher: component.VrooliPublisher, OS: "linux", Arch: "amd64", License: "MIT",
		ArtifactURL: "https://example.test/placeholder", ReleasedAt: time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC).Format(time.RFC3339),
	})
	if err != nil {
		t.Fatal(err)
	}
	signed := key.Entry(t, entry)
	raw, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	return signed, raw
}

func TestHTTPSLinkInspectionAndUnavailableSourceRecovery(t *testing.T) {
	c := newComputer(t)
	signed, archive := tlsSourcePackage(t, c.site.Key, 1, "one")
	signedV2, archiveV2 := tlsSourcePackage(t, c.site.Key, 2, "two")
	var available atomic.Bool
	available.Store(true)
	var mu sync.RWMutex
	var serveEntry, serveArchive = signed, archive
	mux := http.NewServeMux()
	mux.HandleFunc("GET /entry", func(w http.ResponseWriter, r *http.Request) {
		mu.RLock()
		up, current := available.Load(), serveEntry
		mu.RUnlock()
		if !up {
			http.Error(w, "gone", http.StatusServiceUnavailable)
			return
		}
		_ = json.NewEncoder(w).Encode(current)
	})
	mux.HandleFunc("GET /package", func(w http.ResponseWriter, r *http.Request) {
		mu.RLock()
		up, data := available.Load(), serveArchive
		mu.RUnlock()
		if !up {
			http.Error(w, "gone", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write(data)
	})
	server := httptest.NewTLSServer(mux)
	defer server.Close()
	// Replace the placeholder artifact address before signing again.
	signed.Entry.ArtifactURL = server.URL + "/package"
	signed = c.site.Key.Entry(t, signed.Entry)
	signedV2.Entry.ArtifactURL = server.URL + "/package"
	signedV2 = c.site.Key.Entry(t, signedV2.Entry)
	mu.Lock()
	serveEntry, serveArchive = signed, archive
	mu.Unlock()

	apps := c.apps()
	apps.http = server.Client()
	sourceURL := server.URL + "/entry"
	offer, err := apps.InspectSource(context.Background(), "", sourceURL)
	if err != nil {
		t.Fatal(err)
	}
	if offer.Kind != SourceHTTPSLink || offer.AppID != app || offer.Installed || offer.CanUpdate {
		t.Fatalf("offer = %+v", offer)
	}
	wish := Wish{Action: ActionAdd, App: app, Source: sourceURL}
	plan, err := apps.Plan(context.Background(), wish)
	if err != nil || plan.Blocked != "" {
		t.Fatalf("plan = %+v, %v", plan, err)
	}
	// The plan never contains the private HTTPS link.
	encoded, _ := json.Marshal(plan)
	if strings.Contains(string(encoded), server.URL) {
		t.Fatalf("plan leaked source link: %s", encoded)
	}
	if _, err := apps.Apply(context.Background(), wish, plan.Digest, nil); err != nil {
		t.Fatal(err)
	}
	if c.running() != "one" {
		t.Fatalf("running = %q", c.running())
	}

	// Source unavailable: planning fails without changing anything.
	mu.Lock()
	available.Store(false)
	mu.Unlock()
	updateV2 := Wish{Action: ActionUpdate, App: app, Source: sourceURL}
	before := c.look().Installed.ID
	plan, err = apps.Plan(context.Background(), updateV2)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Blocked == "" || strings.Contains(plan.Blocked, server.URL) {
		t.Fatalf("unavailable plan = %+v", plan)
	}
	if got := c.look().Installed.ID; got != before {
		t.Fatalf("unavailable source changed installed release: %s", got)
	}

	// Source returns with a newer package: update succeeds again.
	mu.Lock()
	available.Store(true)
	serveEntry, serveArchive = signedV2, archiveV2
	mu.Unlock()
	plan, err = apps.Plan(context.Background(), updateV2)
	if err != nil || plan.Blocked != "" {
		t.Fatalf("recovered plan = %+v, %v", plan, err)
	}
	if _, err := apps.Apply(context.Background(), updateV2, plan.Digest, nil); err != nil {
		t.Fatal(err)
	}
	if c.running() != "two" {
		t.Fatalf("running = %q", c.running())
	}
}

func TestHTTPSLinkRejectsChangedArtifactAndInsecureAddress(t *testing.T) {
	c := newComputer(t)
	signed, archive := tlsSourcePackage(t, c.site.Key, 1, "one")
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/entry":
			_ = json.NewEncoder(w).Encode(signed)
		case "/package":
			// Same length, wrong bytes.
			bad := append([]byte(nil), archive...)
			bad[len(bad)/2] ^= 0xff
			if _, err := w.Write(bad); err != nil {
				t.Error(err)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	signed.Entry.ArtifactURL = server.URL + "/package"
	signed = c.site.Key.Entry(t, signed.Entry)
	apps := c.apps()
	apps.http = server.Client()
	wish := Wish{Action: ActionAdd, App: app, Source: server.URL + "/entry"}
	plan, err := apps.Plan(context.Background(), wish)
	if err != nil || plan.Blocked != "" {
		t.Fatalf("plan = %+v, %v", plan, err)
	}
	if _, err := apps.Apply(context.Background(), wish, plan.Digest, nil); err == nil {
		t.Fatal("changed HTTPS artifact was accepted")
	}
	if c.look().Origin != "" {
		t.Fatal("changed HTTPS artifact left an installed app")
	}
	// An artifact address that is not HTTPS is refused.
	signed.Entry.ArtifactURL = "http://127.0.0.1/package"
	bad := c.site.Key.Entry(t, signed.Entry)
	// The link itself must be HTTPS, so use a TLS server serving an entry with HTTP artifact.
	tlsServer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(bad)
	}))
	defer tlsServer.Close()
	apps.http = tlsServer.Client()
	if _, err := apps.InspectSource(context.Background(), app, tlsServer.URL+"/entry"); err == nil || strings.Contains(err.Error(), "http://127.0.0.1") {
		t.Fatalf("insecure artifact inspect = %v", err)
	}
}

func TestSourceFlagsAndUpdatesForOfficialApps(t *testing.T) {
	c := newComputer(t)
	c.offer(1, "one")
	c.do(ActionAdd)
	stage, _ := c.localSource(2, "two")
	apps := c.apps()
	plan, err := apps.Plan(context.Background(), Wish{Action: ActionUpdate, App: app, Source: stage})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan.Blocked, "official app list") {
		t.Fatalf("official app accepted third-party update: %q", plan.Blocked)
	}
	if _, err := apps.InspectSource(context.Background(), app, stage); err != nil {
		t.Fatal(err)
	}
	if offer, err := apps.InspectSource(context.Background(), app, stage); err != nil || !offer.Installed || offer.CanUpdate {
		t.Fatalf("official app offering source update: %+v, %v", offer, err)
	}
}

func TestSourceReportsCompatibilityAndProofFlags(t *testing.T) {
	c := newComputer(t)
	tree := filepath.Join(t.TempDir(), "tree")
	writeFiles(t, tree, appFiles("one"))
	stage := filepath.Join(t.TempDir(), "stage")
	must(t, os.MkdirAll(stage, 0o700))
	entry, err := component.PackApp(tree, filepath.Join(stage, "component.tar.gz"), component.Entry{
		Version: "1.0.0", Publisher: component.VrooliPublisher, OS: "windows", Arch: "amd64", License: "MIT",
		ArtifactURL: "https://example.test/package", ReleasedAt: "2026-12-01T00:00:00Z",
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(c.site.Key.Entry(t, entry))
	if err != nil {
		t.Fatal(err)
	}
	must(t, os.WriteFile(filepath.Join(stage, "entry.signed.json"), raw, 0o600))
	apps := c.apps()
	offer, err := apps.InspectSource(context.Background(), app, stage)
	if err != nil {
		t.Fatal(err)
	}
	if offer.Compatible || !offer.Proof {
		t.Fatalf("offer = %+v", offer)
	}
	plan, err := apps.Plan(context.Background(), Wish{Action: ActionAdd, App: app, Source: stage})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan.Blocked, "different operating system") {
		t.Fatalf("plan = %+v", plan)
	}
	if apps.sourceProof(component.Entry{Desktop: &component.DesktopLaunch{SchemaVersion: 1}}) {
		t.Fatal("desktop package without signed startup proof counted as proven")
	}
	if !apps.sourceProof(component.Entry{}) {
		t.Fatal("source-checkout package without desktop launch needs no proof")
	}
}

func TestSourceLifecycleSavedWorkRollbackRemovalAndTrust(t *testing.T) {
	c := newComputer(t)
	stage1, _ := c.localSource(1, "one")
	if _, _, err := c.applySource(ActionAdd, stage1); err != nil {
		t.Fatal(err)
	}
	if c.running() != "one" {
		t.Fatalf("running = %q", c.running())
	}
	writeFiles(t, dataIn(c.home), map[string]string{"notes": "saved work"})
	// A fresh Apps over the same home and root is the next start after a restart.
	fresh := c.apps()
	if ok, err := fresh.runtime.(fakeRuntime).Running(t.Context(), app); err != nil || !ok {
		t.Fatalf("running after restart = %v, %v", ok, err)
	}
	provenance, err := fresh.Provenance(t.Context(), app)
	if err != nil || !provenance.Installed || provenance.Kind != SourceLocalFile {
		t.Fatalf("provenance = %+v, %v", provenance, err)
	}
	if strings.Contains(provenance.Fingerprint, stage1) || strings.Contains(provenance.ReleaseID, stage1) {
		t.Fatalf("provenance leaked locator: %+v", provenance)
	}

	newer, _ := c.localSource(2, "two")
	inspect, err := fresh.InspectSource(t.Context(), app, newer)
	if err != nil || !inspect.Installed || !inspect.CanUpdate {
		t.Fatalf("inspect newer = %+v, %v", inspect, err)
	}
	if outcome, plan, err := c.applySource(ActionUpdate, newer); err != nil || outcome.Sentence == "" || plan.To.SourceKind != SourceLocalFile {
		t.Fatalf("update = %+v, %+v, %v", outcome, plan, err)
	}
	if c.running() != "two" || c.data("notes") != "saved work" {
		t.Fatalf("after update running %q, notes %q", c.running(), c.data("notes"))
	}

	if outcome, err := c.ask(Wish{Action: ActionGoBack, App: app}); err != nil || outcome.Sentence == "" {
		t.Fatalf("go back = %+v, %v", outcome, err)
	}
	if c.running() != "one" || c.data("notes") != "saved work" {
		t.Fatalf("after go back running %q, notes %q", c.running(), c.data("notes"))
	}

	if outcome, err := c.ask(Wish{Action: ActionRemove, App: app}); err != nil || outcome.Sentence == "" {
		t.Fatalf("remove = %+v, %v", outcome, err)
	}
	if c.look().Origin != "" || c.data("notes") != "saved work" {
		t.Fatalf("after remove origin %q, notes %q", c.look().Origin, c.data("notes"))
	}
	// Adding again after removal reuses the saved work.
	if _, _, err := c.applySource(ActionAdd, newer); err != nil {
		t.Fatal(err)
	}
	if c.running() != "two" || c.data("notes") != "saved work" {
		t.Fatalf("after re-add running %q, notes %q", c.running(), c.data("notes"))
	}

	// Changed copy after approval is refused and leaves the installed release.
	stage3, _ := c.localSource(3, "three")
	wish := Wish{Action: ActionUpdate, App: app, Source: stage3}
	plan, err := c.apps().Plan(t.Context(), wish)
	if err != nil || plan.Blocked != "" {
		t.Fatalf("plan = %+v, %v", plan, err)
	}
	archive := filepath.Join(stage3, "component.tar.gz")
	raw, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)/2] ^= 0xff
	must(t, os.WriteFile(archive, raw, 0o600))
	if _, err := c.apps().Apply(t.Context(), wish, plan.Digest, nil); err == nil {
		t.Fatal("changed source copy was accepted")
	}
	if c.running() != "two" {
		t.Fatalf("changed copy changed running app to %q", c.running())
	}

	// A package signed with another key is refused without echoing its path.
	otherSigned, otherArchive := tlsSourcePackage(t, releasetest.NewKey(t), 4, "other")
	otherStage := filepath.Join(t.TempDir(), "untrusted")
	must(t, os.MkdirAll(otherStage, 0o700))
	rawEntry, err := json.Marshal(otherSigned)
	if err != nil {
		t.Fatal(err)
	}
	must(t, os.WriteFile(filepath.Join(otherStage, "entry.signed.json"), rawEntry, 0o600))
	must(t, os.WriteFile(filepath.Join(otherStage, "component.tar.gz"), otherArchive, 0o600))
	if _, err := c.apps().InspectSource(t.Context(), app, otherStage); err == nil || strings.Contains(err.Error(), otherStage) {
		t.Fatalf("untrusted source = %v", err)
	}
}

func TestSourceUpdateWithoutTrustedCatalog(t *testing.T) {
	c := newComputer(t)
	stage1, _ := c.localSource(1, "one")
	if _, _, err := c.applySource(ActionAdd, stage1); err != nil {
		t.Fatal(err)
	}
	contract, err := repocontract.LoadDefault(c.root)
	if err != nil {
		t.Fatal(err)
	}
	state, err := contract.RuntimeHomeEntry(c.home, repocontract.HomeKeyState)
	if err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(state.AbsPath, "app-list", "kept.json")
	must(t, os.MkdirAll(filepath.Dir(kept), 0o700))
	must(t, os.WriteFile(kept, []byte(`{"schema_version":999}`), 0o600))

	apps := c.apps()
	library, err := apps.Library(t.Context())
	if err != nil {
		t.Fatalf("library without catalog: %v", err)
	}
	if library.Site.RefusedReason == "" {
		t.Fatal("unreadable catalog was not reported as refused")
	}
	found := false
	for _, item := range library.Apps {
		if item.ID == app && item.SourceKind == SourceLocalFile {
			found = true
		}
	}
	if !found {
		t.Fatalf("installed source app missing without catalog: %+v", library.Apps)
	}
	newer, _ := c.localSource(2, "two")
	inspect, err := apps.InspectSource(t.Context(), app, newer)
	if err != nil || !inspect.CanUpdate {
		t.Fatalf("inspect without catalog = %+v, %v", inspect, err)
	}
	if outcome, plan, err := c.applySource(ActionUpdate, newer); err != nil || outcome.Sentence == "" || plan.Blocked != "" {
		t.Fatalf("update without catalog = %+v, %+v, %v", outcome, plan, err)
	}
	if c.running() != "two" {
		t.Fatalf("running = %q", c.running())
	}
}

func TestPrivateWishJSONRoundTripAndRedaction(t *testing.T) {
	secret := "https://private.example.test/package?token=secret"
	wish := Wish{Action: ActionAdd, App: app, Source: secret}
	public, err := json.Marshal(wish)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(public), "private.example") || strings.Contains(string(public), "secret") {
		t.Fatalf("public wish JSON leaked source: %s", public)
	}
	planJSON, err := json.Marshal(Plan{Wish: wish, Digest: "abc"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(planJSON), "private.example") || strings.Contains(string(planJSON), "secret") {
		t.Fatalf("plan JSON leaked source: %s", planJSON)
	}
	private, err := wish.MarshalPrivate()
	if err != nil || !strings.Contains(string(private), secret) {
		t.Fatalf("private JSON = %s, %v", private, err)
	}
	var back Wish
	if err := json.Unmarshal(private, &back); err != nil {
		t.Fatal(err)
	}
	if back != wish {
		t.Fatalf("round trip = %+v, want %+v", back, wish)
	}
}
