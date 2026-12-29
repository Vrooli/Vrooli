package gitsource

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/internal/controlplane"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/releasetest"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/apply"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/house"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
)

const handoffFixtureRel = "../../../../deployment-manager/api/sourcebuild/testdata/git-library-handoff"

type producerHandoffFlow struct {
	Scenario          string `json:"scenario"`
	Version           string `json:"version"`
	Commit            string `json:"commit"`
	ReviewSHA256      string `json:"review_sha256"`
	ArtifactSHA256    string `json:"artifact_sha256"`
	EntrySHA256       string `json:"entry_sha256"`
	SignedEntrySHA256 string `json:"signed_entry_sha256"`
	StageHandle       string `json:"stage_handle"`
}

type producerHandoffPublisher struct {
	SchemaVersion int    `json:"schema_version"`
	Description   string `json:"description"`
	PublicKeyPEM  string `json:"public_key_pem"`
}

var handoffFixtureFileNames = []string{
	"bind.response.json",
	"build.response.json",
	"entry.json",
	"flow.json",
	"inspect.response.json",
	"publisher.json",
	"stage.response.json",
}

// exportHandoffFixture copies only the explicit non-ignored fixture files to a
// fresh directory and refuses extras. Every consumer fixture test therefore
// runs against the same files a clean Git export provides, never local
// ignored *.pem or *.tar.gz leftovers.
func exportHandoffFixture(t *testing.T, src string) string {
	t.Helper()
	expected := map[string]bool{}
	for _, name := range handoffFixtureFileNames {
		expected[name] = true
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	seen := map[string]bool{}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !expected[name] || seen[name] {
			t.Fatalf("fixture %q contains non-exportable or unexpected entry %q", src, name)
		}
		raw, err := os.ReadFile(filepath.Join(src, name))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "PRIVATE KEY") {
			t.Fatalf("fixture file %q contains private key material", name)
		}
		if err := os.WriteFile(filepath.Join(dst, name), raw, 0o600); err != nil {
			t.Fatal(err)
		}
		seen[name] = true
	}
	for _, name := range handoffFixtureFileNames {
		if !seen[name] {
			t.Fatalf("fixture %q is missing exportable file %q", src, name)
		}
	}
	return dst
}

type handoffFixture struct {
	dir        string
	flow       producerHandoffFlow
	inspect    []byte
	build      []byte
	bind       []byte
	stage      []byte
	anchor     []byte
	unsigned   []byte
	signed     []byte
	archive    []byte
	signedType component.SignedEntry
}

func loadHandoffFixture(t *testing.T) handoffFixture {
	t.Helper()
	dir, err := filepath.Abs(handoffFixtureRel)
	if err != nil {
		t.Fatal(err)
	}
	return loadHandoffFixtureFromDir(t, exportHandoffFixture(t, dir))
}

func loadHandoffFixtureFromDir(t *testing.T, dir string) handoffFixture {
	t.Helper()
	read := func(name string) []byte {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	stageRaw := read("stage.response.json")
	stage := StageContent{}
	if err := json.Unmarshal(stageRaw, &stage); err != nil {
		t.Fatal(err)
	}
	var publisher producerHandoffPublisher
	if err := json.Unmarshal(read("publisher.json"), &publisher); err != nil {
		t.Fatal(err)
	}
	anchor := []byte(publisher.PublicKeyPEM)
	if len(anchor) == 0 || strings.Contains(string(anchor), "PRIVATE KEY") {
		t.Fatal("publisher fixture does not carry a test-only public key")
	}
	signed := append([]byte(nil), stage.EntrySigned...)
	if len(signed) == 0 {
		t.Fatal("stage fixture is missing its signed entry")
	}
	archive, err := base64.StdEncoding.DecodeString(stage.ComponentArchiveBase64)
	if err != nil || len(archive) == 0 || base64.StdEncoding.EncodeToString(archive) != stage.ComponentArchiveBase64 {
		t.Fatalf("stage fixture archive does not decode cleanly: %v", err)
	}
	fx := handoffFixture{
		dir: dir, inspect: read("inspect.response.json"), build: read("build.response.json"),
		bind: read("bind.response.json"), stage: stageRaw, anchor: anchor,
		unsigned: read("entry.json"), signed: signed, archive: archive,
	}
	if err := json.Unmarshal(read("flow.json"), &fx.flow); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(fx.signed, &fx.signedType); err != nil {
		t.Fatal(err)
	}
	if err := fx.signedType.Verify(string(fx.anchor)); err != nil {
		t.Fatalf("fixture signature: %v", err)
	}
	return fx
}

func handoffHash(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

type fixtureServer struct {
	mu              sync.Mutex
	fx              handoffFixture
	seen            map[string]map[string]any
	failures        []string
	bindActor       string
	stageUsed       bool
	stageRefuseCode string
	root            string
	mutateStage     func(*StageContent)
}

const handoffToken = "handoff-session"

func fixtureProducerAuth() authn.Config {
	return authn.Config{Providers: []authn.Provider{authn.NewPersonalLocalProviderWithSessionToken(handoffToken, "deployment-manager:write")}}
}

func fixtureOnboardingAuth() authn.Config {
	return authn.Config{Providers: []authn.Provider{authn.NewPersonalLocalProviderWithSessionToken(handoffToken, "vrooli-onboarding:write")}}
}

func newFixtureServer(t *testing.T, fx handoffFixture) (*fixtureServer, *httptest.Server) {
	t.Helper()
	fixture := &fixtureServer{fx: fx, seen: map[string]map[string]any{}, root: t.TempDir()}
	if err := os.WriteFile(filepath.Join(fixture.root, "stage.response.json"), fx.stage, 0o600); err != nil {
		t.Fatal(err)
	}
	var bound Receipt
	if err := json.Unmarshal(fx.bind, &bound); err != nil {
		t.Fatal(err)
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fixture.mu.Lock()
		defer fixture.mu.Unlock()
		principal, ok := identity.PrincipalFromContext(r.Context())
		if !ok || !principal.IsVerified() || principal.Kind != identity.ActorHuman || !slices.Contains(principal.Scopes, "deployment-manager:write") {
			http.Error(w, "unauthorized", http.StatusForbidden)
			return
		}
		actor := string(principal.Source) + "/" + principal.Subject
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			fixture.failures = append(fixture.failures, "decode body: "+err.Error())
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		fixture.seen[r.URL.Path] = body
		check := func(ok bool, message string) bool {
			if !ok {
				fixture.failures = append(fixture.failures, message)
				http.Error(w, "fixture refusal", http.StatusUnprocessableEntity)
			}
			return ok
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case producerInspectPath:
			if !check(body["scenario"] == fx.flow.Scenario && body["version"] == fx.flow.Version &&
				body["commit"] == fx.flow.Commit && body["branch"] == nil && body["tag"] == nil, "inspect request did not carry exact commit") {
				return
			}
			_, _ = w.Write(fx.inspect)
		case producerBuildPath:
			if !check(body["commit"] == fx.flow.Commit && body["execution_review_sha256"] == fx.flow.ReviewSHA256, "build request did not carry exact commit and approval") {
				return
			}
			_, _ = w.Write(fx.build)
		case producerBindPath:
			if !check(body["commit"] == fx.flow.Commit && body["execution_review_sha256"] == fx.flow.ReviewSHA256, "bind request did not carry exact commit and approval") {
				return
			}
			fixture.bindActor = actor
			rawEntry, _ := body["entry_signed"].(map[string]any)
			var wantEntry map[string]any
			_ = json.Unmarshal(fx.signed, &wantEntry)
			rawArchive, _ := body["component_archive_base64"].(string)
			decoded, _ := base64.StdEncoding.DecodeString(rawArchive)
			if !check(reflect.DeepEqual(rawEntry, wantEntry) && string(decoded) == string(fx.archive), "bind request did not carry matching signed entry and archive content") {
				return
			}
			_, _ = w.Write(fx.bind)
		case producerStagePath:
			if fixture.stageRefuseCode != "" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"error":"stale review","code":"` + fixture.stageRefuseCode + `"}`))
				return
			}
			if !check(body["stage_handle"] == bound.StageHandle && body["stage_handle"] == fx.flow.StageHandle &&
				body["execution_review_sha256"] == fx.flow.ReviewSHA256 &&
				body["artifact_sha256"] == fx.flow.ArtifactSHA256 &&
				body["entry_name"] == entryFile && body["entry_sha256"] == fx.flow.SignedEntrySHA256 &&
				body["artifact_size_bytes"] == float64(len(fx.archive)) && body["startup_proof"] == false,
				"stage request did not carry exact handle, review and verified content identity") {
				return
			}
			if !check(!fixture.stageUsed, "replayed stage handle was accepted") {
				return
			}
			if !check(fixture.bindActor == "" || actor == fixture.bindActor, "stage handoff used by another account") {
				return
			}
			fixture.stageUsed = true
			rawStage, err := os.ReadFile(filepath.Join(fixture.root, "stage.response.json"))
			if err != nil {
				http.Error(w, "stage unavailable", http.StatusGone)
				return
			}
			if fixture.mutateStage != nil {
				var response StageContent
				if err := json.Unmarshal(rawStage, &response); err != nil {
					http.Error(w, "damaged stage", http.StatusInternalServerError)
					return
				}
				fixture.mutateStage(&response)
				rawStage, err = json.Marshal(response)
				if err != nil {
					http.Error(w, "damaged stage", http.StatusInternalServerError)
					return
				}
			}
			_, _ = w.Write(rawStage)
		default:
			http.NotFound(w, r)
		}
	})
	auth := fixtureProducerAuth()
	server := httptest.NewServer(authn.Middleware(auth)(handler))
	t.Cleanup(server.Close)
	return fixture, server
}

func (f *fixtureServer) assertClean(t *testing.T) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.failures) > 0 {
		t.Fatalf("fixture server refusals: %v", f.failures)
	}
}

func handoffLocalContext(t *testing.T, fn func(context.Context)) {
	t.Helper()
	incoming := httptest.NewRequest(http.MethodPost, "http://localhost/", nil)
	incoming.RemoteAddr = "127.0.0.1:12345"
	incoming.Header.Set("Authorization", "LocalSession "+handoffToken)
	handler := WithRequest(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { fn(r.Context()) }))
	authn.Middleware(fixtureOnboardingAuth())(handler).ServeHTTP(httptest.NewRecorder(), incoming)
}

type handoffOffers struct{ apps *appinstall.Apps }

func (o handoffOffers) Library(ctx context.Context) (appinstall.Library, error) {
	return o.apps.Library(ctx)
}

type handoffControl struct{}

func (handoffControl) Apps(context.Context) ([]controlplane.App, error)       { return nil, nil }
func (handoffControl) Engines(context.Context) ([]controlplane.Engine, error) { return nil, nil }
func (handoffControl) Wake(context.Context, string) (controlplane.Woken, error) {
	return controlplane.Woken{}, controlplane.ErrPutAway
}

type handoffHost struct{}

func (handoffHost) Missing(context.Context, []string) ([]library.HostChange, []string, error) {
	return nil, nil, nil
}

type handoffRuntime struct{}

func (handoffRuntime) Running(context.Context, string) (bool, error)              { return false, nil }
func (handoffRuntime) Start(context.Context, string, string) error                { return nil }
func (handoffRuntime) Stop(context.Context, string) error                         { return nil }
func (handoffRuntime) EnsureCommand(context.Context, string) error                { return nil }
func (handoffRuntime) RemoveCommand(context.Context, string) error                { return nil }
func (handoffRuntime) Missing(context.Context, []byte) ([]appinstall.Need, error) { return nil, nil }
func (handoffRuntime) Provide(context.Context, []byte, []appinstall.Need) error   { return nil }
func (handoffRuntime) Refusal(context.Context, string) (string, error)            { return "", nil }

type handoffPlanner struct {
	planner *library.Planner
	mu      sync.Mutex
	plans   []library.Plan
}

func (p *handoffPlanner) PlanChange(ctx context.Context, wishes []*libraryv1.Wish) (*libraryv1.PlanChangeResponse, error) {
	plan, err := p.planner.Plan(ctx, wishes)
	if err != nil {
		return nil, err
	}
	if len(plan.Blockers) > 0 {
		return nil, fmt.Errorf("plan blocked: %v", plan.Blockers)
	}
	p.mu.Lock()
	p.plans = append(p.plans, plan)
	id := fmt.Sprintf("plan-git-handoff-%d", len(p.plans))
	p.mu.Unlock()
	return &libraryv1.PlanChangeResponse{PlanId: id, PlanDigest: plan.Digest}, nil
}

func (p *handoffPlanner) lastPlan(t *testing.T) library.Plan {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.plans) == 0 {
		t.Fatal("planner was not called")
	}
	return p.plans[len(p.plans)-1]
}

type handoffWorld struct {
	root, home, state string
	apps              *appinstall.Apps
	planner           *handoffPlanner
	now               func() time.Time
}

func newHandoffWorld(t *testing.T, fx handoffFixture) *handoffWorld {
	t.Helper()
	return newHandoffWorldWith(t, fx.anchor, t.TempDir(), t.TempDir(), t.TempDir())
}

func newHandoffWorldWith(t *testing.T, anchor []byte, root, home, state string) *handoffWorld {
	t.Helper()
	repocontracttest.WriteRepoContract(t, root, "scenarios")
	now := func() time.Time { return time.Unix(1_800_000_000, 0).UTC() }
	apps, err := appinstall.Open(appinstall.Options{
		Root: root, Home: home, Runtime: handoffRuntime{},
		Key: anchor, Site: "http://127.0.0.1:1", OS: "linux", Arch: "amd64", Now: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	rooms := &house.Store{Dir: func(context.Context) (string, error) { return state, nil }, Now: now}
	lib := library.New(library.Config{
		Files: &library.Files{Root: root, Home: home}, Offers: handoffOffers{apps: apps},
		Control: handoffControl{}, House: rooms, Computer: func() library.Computer { return library.Computer{Name: "fixture", System: "linux"} },
		Now: now, Installation: library.InstallationRoots{StateRoot: state, Source: "test"},
		Sources: library.NewPackageSources(apps),
	})
	return &handoffWorld{
		root: root, home: home, state: state, apps: apps, now: now,
		planner: &handoffPlanner{planner: &library.Planner{Library: lib, Packages: apps, Host: handoffHost{}}},
	}
}

func fixtureStagePackage(t *testing.T, fx handoffFixture) StagePackage {
	t.Helper()
	entry := fx.signedType.Entry
	archiveSHA, signedSHA := handoffHash(fx.archive), handoffHash(fx.signed)
	if archiveSHA != fx.flow.ArtifactSHA256 || signedSHA != fx.flow.SignedEntrySHA256 || entry.SHA256 != archiveSHA {
		t.Fatal("fixture digests are inconsistent")
	}
	return StagePackage{
		StageHandle: fx.flow.StageHandle, ExecutionReviewSHA256: fx.flow.ReviewSHA256,
		Scenario: fx.flow.Scenario, Version: fx.flow.Version, Target: TargetPackage,
		Digest: archiveSHA, SizeBytes: int64(len(fx.archive)),
		EntryName: entryFile, EntrySHA256: signedSHA, Signed: true,
		StartupProof: entry.HasDesktopProof(),
		App: ArtifactApp{
			ID: entry.ID, Version: entry.Version, OS: entry.OS, Arch: entry.Arch,
			SHA256: entry.SHA256, TreeSHA256: entry.TreeSHA256, SizeBytes: entry.Size,
			Signed: true, StartupProof: entry.HasDesktopProof(),
		},
		EntrySigned: fx.signed, Archive: fx.archive,
	}
}

func (w *handoffWorld) service(t *testing.T, fx handoffFixture, server *httptest.Server) *Service {
	t.Helper()
	return w.serviceWith(t, fx.anchor, server.URL)
}

func (w *handoffWorld) serviceWith(t *testing.T, anchor []byte, producerURL string) *Service {
	t.Helper()
	personal := authn.NewPersonalLocalProviderWithSessionToken(handoffToken, "deployment-manager:write")
	client := &HTTPClient{
		Auth:    func() authn.Config { return authn.Config{Providers: []authn.Provider{personal}} },
		Resolve: func(context.Context, string) (string, error) { return producerURL, nil },
	}
	return New(Config{
		Client: client, Planner: w.planner, Now: w.now,
		Packages: &LocalPackageStore{StateDir: func(context.Context) (string, error) { return w.state, nil }, PublisherKey: anchor},
		StateDir: func(context.Context) (string, error) { return w.state, nil },
	})
}

func findAddPackageStep(t *testing.T, plan library.Plan) library.Step {
	t.Helper()
	for _, step := range plan.Steps {
		if step.Action == apply.AddPackage {
			return step
		}
	}
	t.Fatalf("plan has no AddPackage step: %+v", plan.Steps)
	return library.Step{}
}

func TestGitSourceFixtureHandoffInstallsSignedPackageAndPersistsAcrossReopen(t *testing.T) {
	fx := loadHandoffFixture(t)
	fixture, server := newFixtureServer(t, fx)
	w := newHandoffWorld(t, fx)
	service := w.service(t, fx, server)

	var inspected InspectResult
	var executed, bound ExecuteResult
	var planned PlanResult
	handoffLocalContext(t, func(ctx context.Context) {
		var err error
		inspected, err = service.InspectSource(ctx, InspectRequest{
			RepositoryKind: RepositoryPersonal, Repository: "https://fixture.invalid/private-demo-repo.git",
			Scenario: fx.flow.Scenario, Version: fx.flow.Version, Commit: fx.flow.Commit, BuildTarget: TargetPackage,
		})
		if err != nil {
			t.Fatalf("InspectSource: %v", err)
		}
		executed, err = service.ExecuteSource(ctx, "local", inspected.ReviewHandle)
		if err != nil {
			t.Fatalf("ExecuteSource: %v", err)
		}
		bound, err = service.BindSource(ctx, "local", inspected.ReviewHandle, string(fx.signed), base64.StdEncoding.EncodeToString(fx.archive))
		if err != nil {
			t.Fatalf("BindSource: %v", err)
		}
		planned, err = service.PlanSource(ctx, "local", bound.PackageHandle)
		if err != nil {
			t.Fatalf("PlanSource: %v", err)
		}
	})
	fixture.assertClean(t)
	if inspected.Inspection.Reference.Kind != ReferenceCommit || inspected.Inspection.Reference.Commit != fx.flow.Commit {
		t.Fatalf("inspection reference = %+v", inspected.Inspection.Reference)
	}
	if executed.Status != StatusStagedNeedsReleaseSigning || executed.PackageHandle != "" || executed.Artifact.Signed {
		t.Fatalf("unsigned build handed off a package: %+v", executed)
	}
	if bound.Status != StatusArtifactVerified || bound.PackageHandle == "" || !validHandle(bound.PackageHandle, "gitpkg-") ||
		bound.Reference.Commit != fx.flow.Commit || !bound.Artifact.Signed ||
		bound.Artifact.EntryName != entryFile || bound.Artifact.SHA256 != fx.flow.ArtifactSHA256 ||
		bound.Artifact.EntrySHA256 != fx.flow.SignedEntrySHA256 || bound.Artifact.App.ID != fx.flow.Scenario ||
		bound.Artifact.App.TreeSHA256 != fx.signedType.Entry.TreeSHA256 {
		t.Fatalf("bound = %+v", bound)
	}
	for _, result := range []InspectResult{inspected} {
		raw, _ := json.Marshal(result)
		if strings.Contains(string(raw), "fixture.invalid") || strings.Contains(string(raw), "private-demo-repo") || strings.Contains(string(raw), w.state) {
			t.Fatalf("inspection leaked private input: %s", raw)
		}
	}
	for _, result := range []ExecuteResult{executed, bound} {
		raw, _ := json.Marshal(result)
		if strings.Contains(string(raw), "fixture.invalid") || strings.Contains(string(raw), "private-demo-repo") || strings.Contains(string(raw), w.state) {
			t.Fatalf("execute leaked private input: %s", raw)
		}
	}
	// The fixture boundary must see the exact approval and exact commit.
	if fixture.seen[producerBuildPath]["commit"] != fx.flow.Commit ||
		fixture.seen[producerBuildPath]["execution_review_sha256"] != fx.flow.ReviewSHA256 ||
		fixture.seen[producerBindPath]["execution_review_sha256"] != fx.flow.ReviewSHA256 {
		t.Fatalf("producer requests = %+v", fixture.seen)
	}

	stageDir := filepath.Join(w.state, "gitsource", "packages", fx.flow.ArtifactSHA256)
	for name, want := range map[string][]byte{
		entryFile: fx.signed, archiveFile: fx.archive,
	} {
		got, err := os.ReadFile(filepath.Join(stageDir, name))
		if err != nil || string(got) != string(want) {
			t.Fatalf("onboarding-owned stage %s mismatch: %v", name, err)
		}
	}
	if handoffHash(fx.archive) != fx.flow.ArtifactSHA256 || handoffHash(fx.signed) != fx.flow.SignedEntrySHA256 {
		t.Fatal("fixture digests are inconsistent")
	}

	if planned.PlanID == "" || planned.AppID != fx.flow.Scenario || planned.Version != fx.flow.Version {
		t.Fatalf("plan result = %+v", planned)
	}
	plan := w.planner.lastPlan(t)
	step := findAddPackageStep(t, plan)
	if step.Change.GetSourceKind() != libraryv1.PackageSourceKind_PACKAGE_SOURCE_KIND_LOCAL_FILE {
		t.Fatalf("package change source kind = %v", step.Change.GetSourceKind())
	}
	changeJSON, _ := json.Marshal(step.Change)
	if strings.Contains(string(changeJSON), stageDir) || strings.Contains(string(changeJSON), w.state) || strings.Contains(string(changeJSON), fx.flow.Commit) {
		t.Fatalf("public plan change leaked private source or commit: %s", changeJSON)
	}
	agreed, err := apply.ReadAgreedPackage(step.Value)
	if err != nil {
		t.Fatal(err)
	}
	if agreed.Wish.App != fx.flow.Scenario || agreed.Wish.Action != appinstall.ActionAdd || agreed.Wish.Source != stageDir || agreed.Digest == "" {
		t.Fatalf("agreed package = %+v", agreed)
	}
	offer, err := w.apps.InspectSource(context.Background(), fx.flow.Scenario, stageDir)
	if err != nil {
		t.Fatal(err)
	}
	if step.Change.GetSourceFingerprint() != offer.Fingerprint || offer.Publisher == "" || !offer.Compatible || !offer.Proof {
		t.Fatalf("offer = %+v change fingerprint=%q", offer, step.Change.GetSourceFingerprint())
	}

	outcome, err := w.apps.Apply(context.Background(), agreed.Wish, agreed.Digest, nil)
	if err != nil || outcome.Sentence == "" {
		t.Fatalf("Apply = %+v, %v", outcome, err)
	}
	provenance, err := w.apps.Provenance(context.Background(), fx.flow.Scenario)
	if err != nil || !provenance.Installed || provenance.Kind != appinstall.SourceLocalFile ||
		provenance.Fingerprint != offer.Fingerprint || provenance.Version != fx.flow.Version ||
		provenance.ReleaseID != fx.signedType.Entry.Release() {
		t.Fatalf("provenance = %+v, %v", provenance, err)
	}

	appDir := filepath.Join(w.home, ".vrooli", "apps", fx.flow.Scenario)
	installedMarker, err := os.ReadFile(filepath.Join(appDir, provenance.ReleaseID, "MARKER"))
	if err != nil || strings.TrimSpace(string(installedMarker)) != "handoff" {
		t.Fatalf("installed marker = %q, %v", installedMarker, err)
	}
	recordRaw, err := os.ReadFile(filepath.Join(appDir, provenance.ReleaseID+".source.json"))
	if err != nil || !strings.Contains(string(recordRaw), offer.Fingerprint) ||
		strings.Contains(string(recordRaw), stageDir) || strings.Contains(string(recordRaw), "fixture.invalid") {
		t.Fatalf("source record = %s, %v", recordRaw, err)
	}
	installedEntryRaw, err := os.ReadFile(filepath.Join(appDir, provenance.ReleaseID+".entry.json"))
	if err != nil {
		t.Fatal(err)
	}
	var installedSigned component.SignedEntry
	if err := json.Unmarshal(installedEntryRaw, &installedSigned); err != nil {
		t.Fatal(err)
	}
	if err := installedSigned.Verify(string(fx.anchor)); err != nil {
		t.Fatalf("installed signed entry: %v", err)
	}

	// Saved app data and the installed proof survive a fresh process/open.
	dataPath := filepath.Join(w.home, ".vrooli", "data", "vrooli", fx.flow.Scenario, "notes")
	if err := os.MkdirAll(filepath.Dir(dataPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dataPath, []byte("saved work"), 0o600); err != nil {
		t.Fatal(err)
	}
	reopenedApps, err := appinstall.Open(appinstall.Options{
		Root: w.root, Home: w.home, Runtime: handoffRuntime{},
		Key: fx.anchor, Site: "http://127.0.0.1:1", OS: "linux", Arch: "amd64", Now: w.now,
	})
	if err != nil {
		t.Fatal(err)
	}
	reopenedProvenance, err := reopenedApps.Provenance(context.Background(), fx.flow.Scenario)
	if err != nil || reopenedProvenance != provenance {
		t.Fatalf("reopened provenance = %+v, %v", reopenedProvenance, err)
	}
	if data, err := os.ReadFile(dataPath); err != nil || string(data) != "saved work" {
		t.Fatalf("saved app data = %q, %v", data, err)
	}
	installedLibrary, err := reopenedApps.Library(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, app := range installedLibrary.Apps {
		if app.ID == fx.flow.Scenario && app.SourceKind == appinstall.SourceLocalFile && app.Installed != nil {
			found = true
		}
	}
	if !found {
		t.Fatalf("reopened library missing installed source app: %+v", installedLibrary)
	}
	// Reopen the Onboarding service over the same state and package handle.
	reopenedService := w.service(t, fx, server)
	handoffLocalContext(t, func(ctx context.Context) {
		if _, err := reopenedService.PlanSource(ctx, "local", bound.PackageHandle); err != nil {
			t.Fatalf("reopened PlanSource: %v", err)
		}
	})
}

// TestGitSourceStageTransferTwoTempRootHTTPIntegration verifies that the
// producer root and onboarding root share no filesystem. Only authenticated,
// bounded, verified content crosses HTTP into the onboarding-owned stage.
func TestGitSourceStageTransferTwoTempRootHTTPIntegration(t *testing.T) {
	fx := loadHandoffFixture(t)
	fixture, server := newFixtureServer(t, fx)
	w := newHandoffWorld(t, fx)
	if fixture.root == "" || fixture.root == w.state || fixture.root == w.root {
		t.Fatal("producer and onboarding roots are not separate")
	}
	service := w.service(t, fx, server)
	var bound ExecuteResult
	handoffLocalContext(t, func(ctx context.Context) {
		inspected, err := service.InspectSource(ctx, InspectRequest{
			RepositoryKind: RepositoryPersonal, Repository: "https://fixture.invalid/private-demo-repo.git",
			Scenario: fx.flow.Scenario, Version: fx.flow.Version, Commit: fx.flow.Commit, BuildTarget: TargetPackage,
		})
		if err != nil {
			t.Fatal(err)
		}
		bound, err = service.BindSource(ctx, "local", inspected.ReviewHandle, string(fx.signed), base64.StdEncoding.EncodeToString(fx.archive))
		if err != nil {
			t.Fatal(err)
		}
	})
	fixture.assertClean(t)
	if bound.PackageHandle == "" || bound.Status != StatusArtifactVerified {
		t.Fatalf("bound = %+v", bound)
	}
	stageDir := filepath.Join(w.state, "gitsource", "packages", fx.flow.ArtifactSHA256)
	if got, err := os.ReadFile(filepath.Join(stageDir, archiveFile)); err != nil || string(got) != string(fx.archive) {
		t.Fatalf("onboarding stage archive = %v", err)
	}
}

func TestGitSourceStageTransferRefusesStaleReplayTamperedIncompleteAndChangedPublisher(t *testing.T) {
	fx := loadHandoffFixture(t)
	bindOnce := func(t *testing.T, fixture *fixtureServer, server *httptest.Server, service *Service) (ExecuteResult, error) {
		t.Helper()
		var bound ExecuteResult
		var bindErr error
		handoffLocalContext(t, func(ctx context.Context) {
			inspected, err := service.InspectSource(ctx, InspectRequest{
				RepositoryKind: RepositoryPersonal, Repository: "https://fixture.invalid/private-demo-repo.git",
				Scenario: fx.flow.Scenario, Version: fx.flow.Version, Commit: fx.flow.Commit, BuildTarget: TargetPackage,
			})
			if err != nil {
				t.Fatal(err)
			}
			bound, bindErr = service.BindSource(ctx, "local", inspected.ReviewHandle, string(fx.signed), base64.StdEncoding.EncodeToString(fx.archive))
		})
		return bound, bindErr
	}

	t.Run("replayed handle", func(t *testing.T) {
		fixture, server := newFixtureServer(t, fx)
		w := newHandoffWorld(t, fx)
		service := w.service(t, fx, server)
		if bound, err := bindOnce(t, fixture, server, service); err != nil || bound.PackageHandle == "" {
			t.Fatalf("first bind = %+v, %v", bound, err)
		}
		fixture.mu.Lock()
		fixture.failures = nil
		fixture.stageUsed = true
		fixture.mu.Unlock()
		if _, err := bindOnce(t, fixture, server, service); err == nil {
			t.Fatal("replayed stage handle was accepted")
		}
	})

	t.Run("stale stage", func(t *testing.T) {
		fixture, server := newFixtureServer(t, fx)
		w := newHandoffWorld(t, fx)
		service := w.service(t, fx, server)
		fixture.mu.Lock()
		fixture.stageRefuseCode = "reference_changed"
		fixture.mu.Unlock()
		if _, err := bindOnce(t, fixture, server, service); err == nil || err.(*Error).Code != "aborted" {
			t.Fatalf("stale stage error = %v", err)
		}
	})

	t.Run("tampered archive and incomplete stage", func(t *testing.T) {
		for name, mutate := range map[string]func(*StageContent){
			"tampered archive": func(response *StageContent) {
				response.ComponentArchiveBase64 = base64.StdEncoding.EncodeToString([]byte("changed"))
			},
			"incomplete stage": func(response *StageContent) { response.EntrySigned = nil },
			"wrong digest":     func(response *StageContent) { response.ArtifactSHA256 = strings.Repeat("0", 64) },
		} {
			t.Run(name, func(t *testing.T) {
				fixture, server := newFixtureServer(t, fx)
				w := newHandoffWorld(t, fx)
				service := w.service(t, fx, server)
				fixture.mu.Lock()
				fixture.mutateStage = mutate
				fixture.mu.Unlock()
				if _, err := bindOnce(t, fixture, server, service); err == nil {
					t.Fatal("tampered or incomplete stage was accepted")
				}
				if _, err := w.apps.Provenance(context.Background(), fx.flow.Scenario); err != nil {
					t.Fatal(err)
				}
			})
		}
	})

	t.Run("changed publisher", func(t *testing.T) {
		fixture, server := newFixtureServer(t, fx)
		w := newHandoffWorld(t, fx)
		personal := authn.NewPersonalLocalProviderWithSessionToken(handoffToken, "deployment-manager:write")
		client := &HTTPClient{
			Auth:    func() authn.Config { return authn.Config{Providers: []authn.Provider{personal}} },
			Resolve: func(context.Context, string) (string, error) { return server.URL, nil },
		}
		other := releasetest.NewKey(t)
		service := New(Config{
			Client: client, Planner: w.planner, Now: w.now,
			Packages: &LocalPackageStore{StateDir: func(context.Context) (string, error) { return w.state, nil }, PublisherKey: other.PublicPEM},
			StateDir: func(context.Context) (string, error) { return w.state, nil },
		})
		if _, err := bindOnce(t, fixture, server, service); err == nil {
			t.Fatal("stage signed by another publisher was accepted")
		}
	})

	// A legacy artifact_verified receipt without an opaque stage handle cannot
	// reach the package store.
	t.Run("legacy missing stage handle", func(t *testing.T) {
		_, server := newFixtureServer(t, fx)
		w := newHandoffWorld(t, fx)
		service := w.service(t, fx, server)
		// Direct consumer check: the producer response has no stage handle.
		legacy := testReceipt()
		legacy.StageHandle = ""
		if _, err := service.fetchVerifiedStage(context.Background(), reviewRecord{Request: ProducerRequest{Scenario: "demo", Version: "1.2.3"}}, legacy); err == nil {
			t.Fatal("legacy verified receipt without a stage handle was accepted")
		}
	})
}

func TestGitSourceFixtureHandoffRefusesChangedSignedContent(t *testing.T) {
	fx := loadHandoffFixture(t)
	fixture, server := newFixtureServer(t, fx)
	w := newHandoffWorld(t, fx)
	service := w.service(t, fx, server)

	var bound ExecuteResult
	handoffLocalContext(t, func(ctx context.Context) {
		inspected, err := service.InspectSource(ctx, InspectRequest{
			RepositoryKind: RepositoryPersonal, Repository: "https://fixture.invalid/private-demo-repo.git",
			Scenario: fx.flow.Scenario, Version: fx.flow.Version, Commit: fx.flow.Commit, BuildTarget: TargetPackage,
		})
		if err != nil {
			t.Fatal(err)
		}
		bound, err = service.BindSource(ctx, "local", inspected.ReviewHandle, string(fx.signed), base64.StdEncoding.EncodeToString(fx.archive))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.PlanSource(ctx, "local", bound.PackageHandle); err != nil {
			t.Fatal(err)
		}
	})
	fixture.assertClean(t)
	plan := w.planner.lastPlan(t)
	step := findAddPackageStep(t, plan)
	agreed, err := apply.ReadAgreedPackage(step.Value)
	if err != nil {
		t.Fatal(err)
	}
	stageArchive := filepath.Join(w.state, "gitsource", "packages", fx.flow.ArtifactSHA256, archiveFile)
	raw, err := os.ReadFile(stageArchive)
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)/2] ^= 0xff
	if err := os.WriteFile(stageArchive, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := w.apps.Apply(context.Background(), agreed.Wish, agreed.Digest, nil); err == nil {
		t.Fatal("changed signed content was installed")
	}
	if provenance, err := w.apps.Provenance(context.Background(), fx.flow.Scenario); err != nil || provenance.Installed {
		t.Fatalf("changed content left installed app: %+v, %v", provenance, err)
	}
	if _, err := os.Lstat(filepath.Join(w.home, ".vrooli", "apps", fx.flow.Scenario)); !os.IsNotExist(err) {
		t.Fatalf("changed content left app folder: %v", err)
	}
}
