package gitsource

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/authn"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/releasetest"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
)

type fakeClient struct {
	inspection   Inspection
	inspected    ProducerRequest
	receipt      Receipt
	built        ProducerRequest
	bindReceipt  Receipt
	bound        BindRequest
	stageContent StageContent
	stageReq     StageRequest
	inspectErr   error
	buildErr     error
	bindErr      error
	stageErr     error
}

func (f *fakeClient) Inspect(_ context.Context, request ProducerRequest) (Inspection, error) {
	f.inspected = request
	return f.inspection, f.inspectErr
}
func (f *fakeClient) Build(_ context.Context, request ProducerRequest) (Receipt, error) {
	f.built = request
	return f.receipt, f.buildErr
}
func (f *fakeClient) Bind(_ context.Context, request BindRequest) (Receipt, error) {
	f.bound = request
	return f.bindReceipt, f.bindErr
}
func (f *fakeClient) Stage(_ context.Context, request StageRequest) (StageContent, error) {
	f.stageReq = request
	if f.stageErr != nil {
		return StageContent{}, f.stageErr
	}
	if f.stageContent.ArtifactSHA256 != "" {
		return f.stageContent, nil
	}
	receipt := f.bindReceipt
	if receipt.Status == "" {
		receipt = f.receipt
	}
	return stageContentFor(receipt), nil
}

type fakeStore struct {
	dir   string
	got   StagePackage
	err   error
	calls int
}

func (f *fakeStore) Prepare(_ context.Context, stage StagePackage) (string, error) {
	f.calls++
	f.got = stage
	if f.err != nil || f.dir == "" {
		return f.dir, f.err
	}
	if err := os.MkdirAll(f.dir, 0700); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(f.dir, entryFile), stage.EntrySigned, 0600); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(f.dir, archiveFile), stage.Archive, 0600); err != nil {
		return "", err
	}
	if len(stage.Startup) > 0 {
		if err := os.WriteFile(filepath.Join(f.dir, startCheckFile), stage.Startup, 0600); err != nil {
			return "", err
		}
	}
	return f.dir, nil
}

type fakePlanner struct {
	wishes []*libraryv1.Wish
	id     string
}

func (f *fakePlanner) PlanChange(_ context.Context, wishes []*libraryv1.Wish) (*libraryv1.PlanChangeResponse, error) {
	f.wishes = wishes
	return &libraryv1.PlanChangeResponse{PlanId: f.id, PlanDigest: "digest"}, nil
}

func testInspection() Inspection {
	return Inspection{
		SchemaVersion: "1", Status: "inspected", ReviewSHA256: strings.Repeat("a", 64),
		Repository: Repository{Location: Location{Kind: "https", Value: "https://secret.example/repo.git"}, Reference: Reference{Kind: "branch", Name: "agi"}, Commit: strings.Repeat("b", 40)},
		Source:     Source{Snapshot: "pinned-git-commit", ContentManifestSHA256: strings.Repeat("c", 64), ScenarioTreeSHA256: strings.Repeat("d", 64), ScenarioRoot: "scenarios/demo", FileCount: 3, ScenarioVersion: "1.2.3"},
		Plan:       Plan{Target: "package", OS: "linux", Arch: "amd64", Builder: "scenario-package", Packaging: "desktop-component", Signing: "release-authority"},
		Requirements: []Requirement{
			{ID: "git", Satisfied: true, Detail: "git is available"},
			{ID: "workspace-sandbox", Satisfied: true, Detail: "protected"},
			{ID: "release-signing", Satisfied: true, Detail: "ready"},
			{ID: "trust-anchor", Satisfied: true, Detail: "configured"},
		},
	}
}

var (
	testArchiveBytes = []byte("verified signed archive")
	testArchiveHash  = hash(testArchiveBytes)
	testTreeHash     = strings.Repeat("2", 64)
)

func testSignedEntryBytes() []byte {
	signed, err := json.Marshal(component.SignedEntry{Entry: component.Entry{
		SchemaVersion: 1, Kind: component.KindApp, ID: "demo", Owner: "demo", Version: "1.2.3",
		OS: "linux", Arch: "amd64", SHA256: testArchiveHash, TreeSHA256: testTreeHash,
		Size: int64(len(testArchiveBytes)), License: "MIT", Manifest: json.RawMessage(`{}`),
	}})
	if err != nil {
		panic(err)
	}
	return signed
}

func testSignedEntrySHA() string { return hash(testSignedEntryBytes()) }

func testReceipt() Receipt {
	return Receipt{
		SchemaVersion: "1", Status: StatusArtifactVerified, ExecutionReviewSHA256: strings.Repeat("a", 64),
		Scenario: "demo", Version: "1.2.3", Target: "package",
		Repository: Repository{Reference: Reference{Kind: "branch", Name: "agi"}, Commit: strings.Repeat("b", 40)},
		Artifact: Artifact{Kind: "signed-app-package", Name: "component.tar.gz", SHA256: testArchiveHash, SizeBytes: int64(len(testArchiveBytes)), EntryName: entryFile, EntrySHA256: testSignedEntrySHA(), Signed: true,
			App: ArtifactApp{ID: "demo", Version: "1.2.3", OS: "linux", Arch: "amd64", SHA256: testArchiveHash, TreeSHA256: testTreeHash, SizeBytes: int64(len(testArchiveBytes)), Signed: true, StartupProof: false}},
		Isolation:   Isolation{Kind: "workspace-sandbox", Backend: "sandbox", Level: "full", Enforcements: []string{"network-deny", "filesystem-write-containment"}},
		StageHandle: "gitstage-test-handle",
	}
}

func stageContentFor(receipt Receipt) StageContent {
	return StageContent{
		SchemaVersion: producerStageSchemaVersion, StageHandle: receipt.StageHandle,
		ExecutionReviewSHA256: receipt.ExecutionReviewSHA256, Scenario: receipt.Scenario,
		Version: receipt.Version, Target: receipt.Target, Platform: receipt.Platform,
		ArtifactSHA256: receipt.Artifact.SHA256, ArtifactSizeBytes: receipt.Artifact.SizeBytes,
		EntryName: receipt.Artifact.EntryName, EntrySHA256: receipt.Artifact.EntrySHA256,
		StartupProof:           receipt.Artifact.App.StartupProof,
		EntrySigned:            json.RawMessage(testSignedEntryBytes()),
		ComponentArchiveBase64: base64.StdEncoding.EncodeToString(testArchiveBytes),
	}
}

func newService(t *testing.T, client Client, store PackageStore, planner Planner) *Service {
	t.Helper()
	now := time.Unix(1_800_000_000, 0)
	root := t.TempDir()
	return New(Config{
		Client: client, Packages: store, Planner: planner,
		StateDir: func(context.Context) (string, error) { return root, nil },
		Now:      func() time.Time { return now },
	})
}

func TestInspectPinsAndKeepsLocatorPrivate(t *testing.T) {
	client := &fakeClient{inspection: testInspection()}
	service := newService(t, client, &fakeStore{}, &fakePlanner{id: "plan-1"})
	result, err := service.InspectSource(context.Background(), InspectRequest{RepositoryKind: RepositoryOfficial, Scenario: "demo", Version: "1.2.3", BuildTarget: TargetPackage})
	if err != nil {
		t.Fatal(err)
	}
	if client.inspected.Repository != OfficialRepository {
		t.Fatalf("official repository = %q", client.inspected.Repository)
	}
	if result.ReviewHandle == "" || !validHandle(result.ReviewHandle, "gitreview-") {
		t.Fatalf("handle = %q", result.ReviewHandle)
	}
	if result.Inspection.Reference.Commit != testInspection().Repository.Commit || result.Inspection.Source.ScenarioTreeSHA256 == "" {
		t.Fatalf("inspection = %+v", result.Inspection)
	}
	encoded, _ := json.Marshal(result)
	if strings.Contains(string(encoded), "secret.example") || strings.Contains(string(encoded), "https://") {
		t.Fatalf("inspection leaked the repository locator: %s", encoded)
	}
	// The review handle is reusable only for a local request, and the repository
	// locator is sent only to the producer, never the response.
	if _, err := service.InspectSource(context.Background(), InspectRequest{RepositoryKind: RepositoryPersonal, Scenario: "demo", Version: "1.2.3"}); err == nil {
		t.Fatal("personal source without a repository was accepted")
	}
}

func TestInspectRefusesUnsupportedRequestsAndMissingPrerequisites(t *testing.T) {
	client := &fakeClient{inspection: testInspection()}
	service := newService(t, client, &fakeStore{}, &fakePlanner{id: "plan-1"})
	cases := []struct {
		name string
		req  InspectRequest
		want string
	}{
		{"remote", InspectRequest{Target: "other", RepositoryKind: RepositoryOfficial, Scenario: "demo", Version: "1.2.3"}, "failed_precondition"},
		{"missing repository", InspectRequest{RepositoryKind: RepositoryPersonal, Scenario: "demo", Version: "1.2.3"}, "invalid_argument"},
		{"two references", InspectRequest{RepositoryKind: RepositoryOfficial, Scenario: "demo", Version: "1.2.3", Branch: "agi", Tag: "v1"}, "invalid_argument"},
		{"branch and commit", InspectRequest{RepositoryKind: RepositoryOfficial, Scenario: "demo", Version: "1.2.3", Branch: "agi", Commit: strings.Repeat("b", 40)}, "invalid_argument"},
		{"short commit", InspectRequest{RepositoryKind: RepositoryOfficial, Scenario: "demo", Version: "1.2.3", Commit: "abc1234"}, "invalid_argument"},
		{"uppercase commit", InspectRequest{RepositoryKind: RepositoryOfficial, Scenario: "demo", Version: "1.2.3", Commit: strings.Repeat("B", 40)}, "invalid_argument"},
		{"missing scenario", InspectRequest{RepositoryKind: RepositoryOfficial, Version: "1.2.3"}, "invalid_argument"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			_, err := service.InspectSource(context.Background(), test.req)
			if err == nil || err.(*Error).Code != test.want {
				t.Fatalf("err = %v, want code %s", err, test.want)
			}
		})
	}
	commit := strings.Repeat("b", 40)
	client = &fakeClient{inspection: testInspection()}
	service = newService(t, client, &fakeStore{}, &fakePlanner{id: "plan-1"})
	if _, err := service.InspectSource(context.Background(), InspectRequest{RepositoryKind: RepositoryOfficial, Scenario: "demo", Version: "1.2.3", Commit: commit}); err != nil {
		t.Fatalf("full commit inspect: %v", err)
	}
	if client.inspected.Commit != commit || client.inspected.Branch != "" || client.inspected.Tag != "" {
		t.Fatalf("commit was not forwarded exclusively: %+v", client.inspected)
	}
	missing := &fakeClient{inspectErr: prerequisites("git is required for source acquisition", "workspace-sandbox protected isolation is required")}
	service = newService(t, missing, &fakeStore{}, &fakePlanner{id: "plan-1"})
	_, err := service.InspectSource(context.Background(), InspectRequest{RepositoryKind: RepositoryOfficial, Scenario: "demo", Version: "1.2.3"})
	if err == nil || !strings.Contains(err.Error(), "Source builds need tools") || strings.Contains(err.Error(), "https://") {
		t.Fatalf("prerequisite error = %v", err)
	}
}

func TestInspectResolvesExactVersionWhenOmitted(t *testing.T) {
	inspected := testInspection()
	inspected.Request.Version = ""
	client := &fakeClient{inspection: inspected, receipt: testReceipt()}
	service := newService(t, client, &fakeStore{dir: t.TempDir()}, &fakePlanner{id: "plan-1"})
	result, err := service.InspectSource(context.Background(), InspectRequest{RepositoryKind: RepositoryOfficial, Scenario: "demo"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Inspection.Source.ScenarioVersion != "1.2.3" {
		t.Fatalf("resolved inspection = %+v", result.Inspection)
	}
	built, err := service.ExecuteSource(context.Background(), "local", result.ReviewHandle)
	if err != nil {
		t.Fatal(err)
	}
	if client.built.Version != "1.2.3" || built.Version != "1.2.3" {
		t.Fatalf("producer request version = %q, result = %q", client.built.Version, built.Version)
	}
	if _, err := service.InspectSource(context.Background(), InspectRequest{RepositoryKind: RepositoryOfficial, Scenario: "demo", Version: "latest"}); err == nil {
		t.Fatal("floating version was accepted")
	}
}

func TestExecuteCarriesOnlyVerifiedSignedOutcomeIntoPlan(t *testing.T) {
	client := &fakeClient{inspection: testInspection(), receipt: testReceipt()}
	store := &fakeStore{dir: t.TempDir()}
	planner := &fakePlanner{id: "plan-review-1"}
	service := newService(t, client, store, planner)
	inspected, err := service.InspectSource(context.Background(), InspectRequest{RepositoryKind: RepositoryOfficial, Scenario: "demo", Version: "1.2.3"})
	if err != nil {
		t.Fatal(err)
	}
	built, err := service.ExecuteSource(context.Background(), "local", inspected.ReviewHandle)
	if err != nil {
		t.Fatal(err)
	}
	if built.Status != StatusArtifactVerified || built.PackageHandle == "" || built.Artifact.Signed != true {
		t.Fatalf("built = %+v", built)
	}
	if client.built.ExecutionReviewSHA256 != testInspection().ReviewSHA256 {
		t.Fatalf("execution review = %q", client.built.ExecutionReviewSHA256)
	}
	if store.got.Digest != testReceipt().Artifact.SHA256 || store.got.EntryName != entryFile || !store.got.Signed ||
		client.stageReq.StageHandle != testReceipt().StageHandle || client.stageReq.ExecutionReviewSHA256 != testInspection().ReviewSHA256 {
		t.Fatalf("stage request = %#v producer request = %#v", store.got, client.stageReq)
	}
	encoded, _ := json.Marshal(built)
	if strings.Contains(string(encoded), store.dir) || strings.Contains(string(encoded), "secret.example") {
		t.Fatalf("execute leaked private path: %s", encoded)
	}
	planned, err := service.PlanSource(context.Background(), "local", built.PackageHandle)
	if err != nil {
		t.Fatal(err)
	}
	if planned.PlanID != "plan-review-1" || len(planner.wishes) != 1 || planner.wishes[0].GetAddApp().GetSource() != store.dir {
		t.Fatalf("plan = %+v, wishes = %+v", planned, planner.wishes)
	}
}

func TestExecuteNeverHandsOffUnsignedOrUnverifiedPackages(t *testing.T) {
	for _, status := range []string{StatusStagedNeedsReleaseSigning, StatusCandidateValidated} {
		t.Run(status, func(t *testing.T) {
			receipt := testReceipt()
			receipt.Status = status
			receipt.Artifact.Signed = false
			receipt.Outstanding = []string{"release_signing"}
			client := &fakeClient{inspection: testInspection(), receipt: receipt}
			store := &fakeStore{dir: t.TempDir()}
			service := newService(t, client, store, &fakePlanner{id: "plan-1"})
			inspected, err := service.InspectSource(context.Background(), InspectRequest{RepositoryKind: RepositoryOfficial, Scenario: "demo", Version: "1.2.3"})
			if err != nil {
				t.Fatal(err)
			}
			result, err := service.ExecuteSource(context.Background(), "local", inspected.ReviewHandle)
			if err != nil {
				t.Fatal(err)
			}
			if result.PackageHandle != "" || store.calls != 0 || !strings.Contains(result.Guidance, "not signed") && !strings.Contains(result.Guidance, "not verified") {
				t.Fatalf("result = %+v, prepare calls = %d", result, store.calls)
			}
			if _, err := service.PlanSource(context.Background(), "local", "gitpkg-not-made"); err == nil {
				t.Fatal("unsigned result planned without a package handle")
			}
		})
	}
}

type captureHandler struct {
	path string
	body map[string]any
	auth string
}

func TestHTTPClientUsesTheRealProducerWireContract(t *testing.T) {
	capture := &captureHandler{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capture.path = r.URL.Path
		capture.auth = r.Header.Get("X-Vrooli-Local-Session")
		_ = json.NewDecoder(r.Body).Decode(&capture.body)
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/inspect") {
			_, _ = w.Write([]byte(`{"schema_version":"1","status":"inspected","review_sha256":"` + strings.Repeat("a", 64) + `","repository":{"location":{"kind":"https","value":"https://secret.example/repo.git"},"reference":{"kind":"branch","name":"agi"},"commit":"` + strings.Repeat("b", 40) + `"},"source":{"snapshot":"pinned-git-commit","content_manifest_sha256":"` + strings.Repeat("c", 64) + `","scenario_tree_sha256":"` + strings.Repeat("d", 64) + `","scenario_root":"scenarios/demo","file_count":3,"scenario_version":"1.2.3"},"plan":{"target":"package","os":"linux","arch":"amd64","builder":"scenario-package","packaging":"desktop-component","signing":"release-authority"},"requirements":[{"id":"git","satisfied":true}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"schema_version":"1","status":"staged_needs_release_signing","scenario":"demo","version":"1.2.3","target":"package","repository":{"location":{"kind":"https","value":"https://secret.example/repo.git"},"reference":{"kind":"branch","name":"agi"},"commit":"` + strings.Repeat("b", 40) + `"},"source":{"snapshot":"pinned-git-commit"},"artifact":{"kind":"unsigned-app-package","name":"component.tar.gz","sha256":"` + strings.Repeat("e", 64) + `","size_bytes":42,"entry_name":"entry.json","entry_sha256":"` + strings.Repeat("f", 64) + `","signed":false,"app":{"id":"demo","version":"1.2.3"}},"isolation":{"kind":"workspace-sandbox","level":"full"},"outstanding":["release_signing"]}`))
	}))
	defer server.Close()
	personal := authn.NewPersonalLocalProviderWithSessionToken("test-session", "deployment-manager:write")
	client := &HTTPClient{
		Auth:    func() authn.Config { return authn.Config{Providers: []authn.Provider{personal}} },
		Resolve: func(context.Context, string) (string, error) { return server.URL, nil },
	}
	incoming := httptest.NewRequest(http.MethodPost, "http://localhost/", nil)
	incoming.RemoteAddr = "127.0.0.1:12345"
	incoming.Header.Set("Authorization", "LocalSession test-session")
	inspectHandler := WithRequest(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		result, err := client.Inspect(r.Context(), ProducerRequest{Scenario: "demo", Version: "1.2.3", Repository: "https://secret.example/repo.git", Target: "package"})
		if err != nil {
			t.Fatalf("Inspect: %v", err)
		}
		if result.Repository.Commit != strings.Repeat("b", 40) || result.ReviewSHA256 != strings.Repeat("a", 64) {
			t.Fatalf("inspection = %+v", result)
		}
	}))
	inspectHandler.ServeHTTP(httptest.NewRecorder(), incoming)
	if capture.path != producerInspectPath || capture.auth != "test-session" || capture.body["scenario"] != "demo" {
		t.Fatalf("producer wire = path %q auth %q body %#v", capture.path, capture.auth, capture.body)
	}
	// Build maps the real receipt shape and maps no host path.
	buildHandler := WithRequest(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		result, err := client.Build(r.Context(), ProducerRequest{Scenario: "demo", Version: "1.2.3", Repository: "https://secret.example/repo.git", ExecutionReviewSHA256: strings.Repeat("a", 64)})
		if err != nil {
			t.Fatalf("Build: %v", err)
		}
		if result.Status != StatusStagedNeedsReleaseSigning || result.Artifact.EntryName != "entry.json" {
			t.Fatalf("receipt = %+v", result)
		}
	}))
	buildHandler.ServeHTTP(httptest.NewRecorder(), incoming)
	if capture.path != producerBuildPath || capture.body["execution_review_sha256"] != strings.Repeat("a", 64) {
		t.Fatalf("build wire = path %q body %#v", capture.path, capture.body)
	}
	bindHandler := WithRequest(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if _, err := client.Bind(r.Context(), BindRequest{
			Scenario: "demo", Version: "1.2.3", Repository: "https://secret.example/repo.git",
			ExecutionReviewSHA256: strings.Repeat("a", 64), EntrySigned: json.RawMessage(`{"id":"demo"}`), ComponentArchiveB64: "YXJjaGl2ZQ==",
		}); err != nil {
			t.Fatalf("Bind: %v", err)
		}
	}))
	bindHandler.ServeHTTP(httptest.NewRecorder(), incoming)
	if capture.path != producerBindPath || capture.body["entry_signed"] == nil || capture.body["component_archive_base64"] != "YXJjaGl2ZQ==" {
		t.Fatalf("bind wire = path %q body %#v", capture.path, capture.body)
	}
}

func TestLocalPackageStoreRequiresSignedDigestMatchingStage(t *testing.T) {
	fx := loadHandoffFixture(t)
	store := &LocalPackageStore{StateDir: func(context.Context) (string, error) { return t.TempDir(), nil }, PublisherKey: fx.anchor}
	packageStage := fixtureStagePackage(t, fx)
	stage, err := store.Prepare(context.Background(), packageStage)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(stage, archiveFile))
	if err != nil || string(got) != string(fx.archive) {
		t.Fatalf("stage archive mismatch: %v", err)
	}
	unsigned := packageStage
	unsigned.Signed = false
	if _, err := store.Prepare(context.Background(), unsigned); err == nil {
		t.Fatal("unsigned stage was accepted")
	}
	other := releasetest.NewKey(t)
	wrongKey := &LocalPackageStore{StateDir: func(context.Context) (string, error) { return t.TempDir(), nil }, PublisherKey: other.PublicPEM}
	if _, err := wrongKey.Prepare(context.Background(), packageStage); err == nil {
		t.Fatal("stage signed by a different publisher was accepted")
	}
	tampered := packageStage
	tampered.Archive = append([]byte(nil), packageStage.Archive...)
	tampered.Archive[len(tampered.Archive)/2] ^= 0xff
	if _, err := store.Prepare(context.Background(), tampered); err == nil {
		t.Fatal("tampered archive was accepted")
	}
	missing := packageStage
	missing.Digest = strings.Repeat("0", 64)
	if _, err := store.Prepare(context.Background(), missing); err == nil {
		t.Fatal("wrong content-addressed stage was accepted")
	}
}

func TestBindImportsSignedContentOnlyAndPlansTheVerifiedStage(t *testing.T) {
	receipt := testReceipt()
	client := &fakeClient{inspection: testInspection(), bindReceipt: receipt}
	store := &fakeStore{dir: t.TempDir()}
	planner := &fakePlanner{id: "plan-bind-1"}
	service := newService(t, client, store, planner)
	inspected, err := service.InspectSource(context.Background(), InspectRequest{RepositoryKind: RepositoryPersonal, Repository: "https://user:secret@example.invalid/app.git", Scenario: "demo", Version: "1.2.3", Commit: strings.Repeat("b", 40)})
	if err != nil {
		t.Fatal(err)
	}
	entry := `{"id":"demo","version":"1.2.3","publisher":"Vrooli"}`
	result, err := service.BindSource(context.Background(), "local", inspected.ReviewHandle, entry, "YXJjaGl2ZQ==")
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != StatusArtifactVerified || result.PackageHandle == "" || string(client.bound.EntrySigned) != entry || client.bound.ComponentArchiveB64 != "YXJjaGl2ZQ==" {
		t.Fatalf("bind result = %+v, request = %+v", result, client.bound)
	}
	if client.bound.ExecutionReviewSHA256 != testInspection().ReviewSHA256 || client.bound.Repository == "" || client.bound.Commit != strings.Repeat("b", 40) {
		t.Fatalf("bind request = %+v", client.bound)
	}
	encoded, _ := json.Marshal(result)
	if strings.Contains(string(encoded), "secret") || strings.Contains(string(encoded), "example.invalid") || strings.Contains(string(encoded), store.dir) {
		t.Fatalf("bind leaked private input: %s", encoded)
	}
	if _, err := service.BindSource(context.Background(), "local", inspected.ReviewHandle, "not-json", "YXJjaGl2ZQ=="); err == nil || err.(*Error).Code != "invalid_argument" {
		t.Fatalf("invalid entry error = %v", err)
	}
	if _, err := service.BindSource(context.Background(), "local", inspected.ReviewHandle, entry, "YXJjaGl2ZQ==", `{"started":true}`); err == nil || err.(*Error).Code != "invalid_argument" {
		t.Fatalf("package startup proof error = %v", err)
	}
}

func TestBindSourceForwardsDesktopStartupProofAndRefusesInvalidProof(t *testing.T) {
	client := &fakeClient{inspection: testInspection()}
	service := newService(t, client, &fakeStore{}, &fakePlanner{id: "plan-desktop-1"})
	inspected, err := service.InspectSource(context.Background(), InspectRequest{
		RepositoryKind: RepositoryPersonal, Repository: "https://fixture.invalid/private.git",
		Scenario: "desk", Version: "1.0.0", BuildTarget: TargetDesktop, Platform: "linux",
	})
	if err != nil {
		t.Fatal(err)
	}
	entry := `{"id":"desk","version":"1.0.0","publisher":"Vrooli"}`
	startup := `{"schema_version":2,"sha256":"` + testArchiveHash + `","started":true}`
	if _, err := service.BindSource(context.Background(), "local", inspected.ReviewHandle, entry, "YXJjaGl2ZQ==", startup); err != nil {
		t.Fatalf("desktop bind with startup: %v", err)
	}
	if client.bound.Startup == nil || string(client.bound.Startup) != startup || client.bound.Target != TargetDesktop {
		t.Fatalf("forwarded desktop bind request = %+v", client.bound)
	}
	for name, bad := range map[string]string{
		"invalid json": "{bad",
		"oversized":    `{"x":"` + strings.Repeat("x", 1<<20) + `"}`,
	} {
		if _, err := service.BindSource(context.Background(), "local", inspected.ReviewHandle, entry, "YXJjaGl2ZQ==", bad); err == nil || err.(*Error).Code != "invalid_argument" {
			t.Fatalf("%s startup proof error = %v", name, err)
		}
	}
}

func hash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
