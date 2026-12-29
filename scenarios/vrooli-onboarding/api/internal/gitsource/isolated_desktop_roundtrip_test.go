package gitsource

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/vrooli/internal/appinstall"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/releasetest"
	gitsourcev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/gitsource"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/apply"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/house"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
)

const isolatedDesktopSignPath = "/__test__/desktop-release-sign"

type isolatedDesktopSignResult struct {
	EntrySigned            json.RawMessage `json:"entry_signed"`
	ComponentArchiveBase64 string          `json:"component_archive_base64"`
	Startup                json.RawMessage `json:"startup"`
}

// isolatedDesktopReady extends the shared cross-module handshake with the
// producer-staged bundled desktop catalog and its build-time layout pin.
type isolatedDesktopReady struct {
	ProducerURL   string `json:"producer_url"`
	AnchorPEM     string `json:"anchor_pem"`
	Repository    string `json:"repository"`
	Commit        string `json:"commit"`
	Branch        string `json:"branch"`
	Scenario      string `json:"scenario"`
	Version       string `json:"version"`
	ProducerRoot  string `json:"producer_root"`
	ProducerState string `json:"producer_state"`
	ProducerTemp  string `json:"producer_temp"`
	CatalogRoot   string `json:"catalog_root"`
	CatalogPin    string `json:"catalog_pin"`
}

type isolatedDesktopResult struct {
	ProducerRoot                  string `json:"producer_root"`
	ProducerState                 string `json:"producer_state"`
	ConsumerRoot                  string `json:"consumer_root"`
	ConsumerHome                  string `json:"consumer_home"`
	ConsumerState                 string `json:"consumer_state"`
	Scenario                      string `json:"scenario"`
	Version                       string `json:"version"`
	Branch                        string `json:"branch"`
	Commit                        string `json:"commit"`
	ArtifactSHA256                string `json:"artifact_sha256"`
	EntrySHA256                   string `json:"entry_sha256"`
	StartupSHA256                 string `json:"startup_sha256"`
	ReleaseID                     string `json:"release_id"`
	Fingerprint                   string `json:"fingerprint"`
	CandidateValidated            bool   `json:"candidate_validated"`
	BundledMode                   bool   `json:"bundled_mode"`
	MissingStartupRefused         bool   `json:"missing_startup_refused"`
	WrongStartupRefused           bool   `json:"wrong_startup_refused"`
	Installed                     bool   `json:"installed"`
	QualifiedProof                bool   `json:"qualified_proof"`
	Reopened                      bool   `json:"reopened"`
	SavedDataPreserved            bool   `json:"saved_data_preserved"`
	PlanReopened                  bool   `json:"plan_reopened"`
	WrongOwnerRefused             bool   `json:"wrong_owner_refused"`
	WrongActorRefused             bool   `json:"wrong_actor_refused"`
	UnauthorizedRefused           bool   `json:"unauthorized_refused"`
	ProducerUnauthorizedRefused   bool   `json:"producer_unauthorized_refused"`
	ChangedProducerRefused        bool   `json:"changed_producer_refused"`
	ChangedConsumerRefused        bool   `json:"changed_consumer_refused"`
	ChangedConsumerStartupRefused bool   `json:"changed_consumer_startup_refused"`
	PublicConnectHandler          bool   `json:"public_connect_handler"`
	GeneratedConnectClient        bool   `json:"generated_connect_client"`
	NoPrivateLeak                 bool   `json:"no_private_leak"`
}

// IsolatedDesktopConnectTransport is implemented by the dedicated handler
// integration helper test in this directory (package gitsource_test). That test
// can import the public Onboarding Git Connect handlers without creating a cycle
// with this package, and it returns a real generated client bound to the actual
// handler Module and production service.
type IsolatedDesktopConnectTransport interface {
	Inspect(ctx context.Context, token string, request *gitsourcev1.InspectGitSourceRequest) (*gitsourcev1.InspectGitSourceResponse, error)
	Execute(ctx context.Context, token string, request *gitsourcev1.ExecuteGitSourceRequest) (*gitsourcev1.ExecuteGitSourceResponse, error)
	Bind(ctx context.Context, token string, request *gitsourcev1.BindGitSourceRequest) (*gitsourcev1.ExecuteGitSourceResponse, error)
	Plan(ctx context.Context, token string, request *gitsourcev1.PlanGitSourceRequest) (*gitsourcev1.PlanGitSourceResponse, error)
}

// IsolatedDesktopConnectFactory builds the public Connect transport around the
// production onboarding service for one local test identity set.
type IsolatedDesktopConnectFactory func(t *testing.T, service *Service, tokens ...string) IsolatedDesktopConnectTransport

// IsolatedDesktopHandlerAuthForTest reuses the existing verified local human
// fixture for the primary identity and gives any other distinct local identity
// the same shape for its own handler mount.
func IsolatedDesktopHandlerAuthForTest(token string) authn.Config {
	if strings.TrimSpace(token) == handoffToken {
		return fixtureOnboardingAuth()
	}
	return authn.Config{Providers: []authn.Provider{authn.NewPersonalLocalProviderWithSessionToken(token, "vrooli-onboarding:write")}}
}

// RunIsolatedDesktopRoundTripConsumer is the Onboarding bundled desktop half of
// the isolated source-compilation round trip. It uses appinstall in bundled mode
// with a freshly staged, pinned desktop catalog, drives the production gitsource
// service through the public Connect handler and real generated client supplied
// by connectFor, and verifies the installed compressed package, its signed
// desktop startup proof, saved data, reopen and negative tampering. It is
// launched by the sourcebuild opt-in desktop proof as a separate process in a
// disjoint temp HOME.
func RunIsolatedDesktopRoundTripConsumer(t *testing.T, connectFor IsolatedDesktopConnectFactory) {
	if strings.TrimSpace(os.Getenv(crossModuleRoleEnv)) != "consumer" {
		t.Skip("isolated desktop consumer helper process only")
	}
	dir := strings.TrimSpace(os.Getenv(crossModuleDirEnv))
	root := strings.TrimSpace(os.Getenv(crossModuleRootEnv))
	home := strings.TrimSpace(os.Getenv(crossModuleHomeEnv))
	state := strings.TrimSpace(os.Getenv(crossModuleStateEnv))
	temp := strings.TrimSpace(os.Getenv(crossModuleTempEnv))
	if dir == "" || root == "" || home == "" || state == "" || temp == "" {
		t.Fatal("isolated desktop consumer needs handoff dir, root, home, state and temp paths")
	}
	for _, path := range []string{root, home, state, temp} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	var ready isolatedDesktopReady
	rawReady, err := os.ReadFile(filepath.Join(dir, "ready.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(rawReady, &ready); err != nil {
		t.Fatal(err)
	}
	anchor := []byte(ready.AnchorPEM)
	if len(anchor) == 0 || strings.Contains(string(anchor), "PRIVATE KEY") {
		t.Fatal("producer handshake is missing its test-only public key")
	}
	if strings.TrimSpace(ready.CatalogRoot) == "" || strings.TrimSpace(ready.CatalogPin) == "" ||
		appinstall.DesktopPin() != ready.CatalogPin {
		t.Fatalf("consumer test binary is not linked to the producer-staged desktop catalog pin: pin=%q want=%q", appinstall.DesktopPin(), ready.CatalogPin)
	}
	result := isolatedDesktopResult{
		ProducerRoot: ready.ProducerRoot, ProducerState: ready.ProducerState,
		ConsumerRoot: root, ConsumerHome: home, ConsumerState: state,
		Scenario: ready.Scenario, Version: ready.Version, Branch: ready.Branch, Commit: ready.Commit,
	}
	if ready.ProducerRoot == root || ready.ProducerState == state || ready.ProducerRoot == state || ready.ProducerState == root {
		t.Fatal("producer and consumer roots are not disjoint")
	}
	w := newBundledDesktopWorld(t, ready.CatalogRoot, home, state)
	service := w.serviceWith(t, anchor, ready.ProducerURL)
	otherToken := "isolated-desktop-other-local-human"
	transport := connectFor(t, service, handoffToken, otherToken)
	result.BundledMode = true

	inspectRequest := &gitsourcev1.InspectGitSourceRequest{
		Target: "local", RepositoryKind: gitsourcev1.RepositoryKind_REPOSITORY_KIND_PERSONAL,
		Repository: ready.Repository, Scenario: ready.Scenario, Branch: ready.Branch,
		BuildTarget: gitsourcev1.GitBuildTarget_GIT_BUILD_TARGET_DESKTOP, Platform: "linux",
	}
	if _, err := transport.Inspect(context.Background(), "", inspectRequest); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("unauthenticated desktop inspect error = %v", err)
	}
	result.UnauthorizedRefused = true
	if code, body := crossModulePost(t, ready.ProducerURL, producerInspectPath, "", map[string]any{}); code != http.StatusForbidden {
		t.Fatalf("producer unauthenticated status=%d body=%s", code, body)
	}
	result.ProducerUnauthorizedRefused = true

	inspected, err := transport.Inspect(context.Background(), handoffToken, inspectRequest)
	if err != nil {
		t.Fatalf("InspectGitSource desktop selected branch: %v", err)
	}
	inspection := inspected.GetInspection()
	if inspected.GetReviewHandle() == "" || !validHandle(inspected.GetReviewHandle(), "gitreview-") ||
		inspection.GetReference().GetKind() != gitsourcev1.ReferenceKind_REFERENCE_KIND_BRANCH ||
		inspection.GetReference().GetName() != ready.Branch ||
		inspection.GetReference().GetCommit() != ready.Commit ||
		inspection.GetScenarioVersion() != ready.Version ||
		!inspection.GetRequiresStartupProof() ||
		inspection.GetBuildTarget() != TargetDesktop ||
		inspection.GetOs() != "linux" || inspection.GetArch() != "amd64" {
		t.Fatalf("desktop selected-branch inspection = %+v", inspected)
	}
	if _, err := transport.Execute(context.Background(), otherToken, &gitsourcev1.ExecuteGitSourceRequest{
		Target: "local", ReviewHandle: inspected.GetReviewHandle(),
	}); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("wrong actor desktop review error = %v", err)
	}
	result.WrongActorRefused = true

	executed, err := transport.Execute(context.Background(), handoffToken, &gitsourcev1.ExecuteGitSourceRequest{
		Target: "local", ReviewHandle: inspected.GetReviewHandle(),
	})
	if err != nil {
		t.Fatalf("ExecuteGitSource desktop: %v", err)
	}
	if executed.GetStatus() != StatusCandidateValidated || executed.GetPackageHandle() != "" ||
		executed.GetArtifact().GetSigned() || executed.GetArtifact().GetStartupProof() ||
		executed.GetReference().GetCommit() != ready.Commit || executed.GetVersion() != ready.Version ||
		!strings.Contains(executed.GetIsolation(), "workspace-sandbox") {
		t.Fatalf("unsigned protected desktop candidate = %+v", executed)
	}
	if !containsString(executed.GetOutstanding(), "native_startup_proof") || !containsString(executed.GetOutstanding(), "release_signing") {
		t.Fatalf("desktop candidate outstanding = %v", executed.GetOutstanding())
	}
	result.CandidateValidated = true

	code, body := crossModulePost(t, ready.ProducerURL, isolatedDesktopSignPath, handoffToken, map[string]string{"artifact_sha256": executed.GetArtifact().GetSha256()})
	if code != http.StatusOK {
		t.Fatalf("desktop release-sign seam status=%d body=%s", code, body)
	}
	var signed isolatedDesktopSignResult
	if err := json.Unmarshal(body, &signed); err != nil {
		t.Fatal(err)
	}
	if len(signed.EntrySigned) == 0 || signed.ComponentArchiveBase64 == "" || len(signed.Startup) == 0 {
		t.Fatal("desktop release seam did not return signed media with real started.json")
	}

	// A signed desktop entry without the real attached started.json is refused
	// through the public handler and real generated client before anything is
	// stored or installed.
	_, missingStartupErr := transport.Bind(context.Background(), handoffToken, &gitsourcev1.BindGitSourceRequest{
		Target: "local", ReviewHandle: inspected.GetReviewHandle(),
		EntrySignedJson: string(signed.EntrySigned), ComponentArchiveBase64: signed.ComponentArchiveBase64,
	})
	if connect.CodeOf(missingStartupErr) != connect.CodeFailedPrecondition {
		t.Fatalf("missing startup proof refusal = %v", missingStartupErr)
	}
	if _, err := os.Lstat(filepath.Join(state, "gitsource", "packages")); !os.IsNotExist(err) {
		t.Fatalf("refused bind wrote an onboarding stage: %v", err)
	}
	result.MissingStartupRefused = true

	var wrongCheck component.StartCheck
	if err := json.Unmarshal(signed.Startup, &wrongCheck); err != nil {
		t.Fatal(err)
	}
	wrongCheck.CheckedAt = wrongCheck.CheckedAt.Add(time.Hour)
	wrongStarted, err := json.Marshal(wrongCheck)
	if err != nil {
		t.Fatal(err)
	}
	wrongStartedJSON := string(wrongStarted)
	_, wrongStartupErr := transport.Bind(context.Background(), handoffToken, &gitsourcev1.BindGitSourceRequest{
		Target: "local", ReviewHandle: inspected.GetReviewHandle(),
		EntrySignedJson: string(signed.EntrySigned), ComponentArchiveBase64: signed.ComponentArchiveBase64,
		StartupJson: &wrongStartedJSON,
	})
	if connect.CodeOf(wrongStartupErr) != connect.CodeFailedPrecondition {
		t.Fatalf("wrong startup proof refusal = %v", wrongStartupErr)
	}
	if _, err := os.Lstat(filepath.Join(state, "gitsource", "packages")); !os.IsNotExist(err) {
		t.Fatalf("wrong startup bind wrote an onboarding stage: %v", err)
	}
	result.WrongStartupRefused = true

	startupJSON := string(signed.Startup)
	bound, err := transport.Bind(context.Background(), handoffToken, &gitsourcev1.BindGitSourceRequest{
		Target: "local", ReviewHandle: inspected.GetReviewHandle(),
		EntrySignedJson: string(signed.EntrySigned), ComponentArchiveBase64: signed.ComponentArchiveBase64,
		StartupJson: &startupJSON,
	})
	if err != nil {
		t.Fatalf("BindGitSource desktop: %v", err)
	}
	boundArtifact := bound.GetArtifact()
	if bound.GetStatus() != StatusArtifactVerified || bound.GetPackageHandle() == "" ||
		!validHandle(bound.GetPackageHandle(), "gitpkg-") ||
		bound.GetReference().GetCommit() != ready.Commit || bound.GetVersion() != ready.Version ||
		!boundArtifact.GetSigned() || !boundArtifact.GetStartupProof() ||
		boundArtifact.GetEntryName() != entryFile || boundArtifact.GetAppId() != ready.Scenario ||
		boundArtifact.GetAppOs() != "linux" || boundArtifact.GetAppArch() != "amd64" {
		t.Fatalf("bound desktop result = %+v", bound)
	}
	stageDir := filepath.Join(state, "gitsource", "packages", boundArtifact.GetSha256())
	storedEntry, err := os.ReadFile(filepath.Join(stageDir, entryFile))
	if err != nil {
		t.Fatal(err)
	}
	storedArchive, err := os.ReadFile(filepath.Join(stageDir, archiveFile))
	if err != nil {
		t.Fatal(err)
	}
	storedStartup, err := os.ReadFile(filepath.Join(stageDir, startCheckFile))
	if err != nil {
		t.Fatal(err)
	}
	if handoffHash(storedEntry) != boundArtifact.GetEntrySha256() || handoffHash(storedArchive) != boundArtifact.GetSha256() ||
		handoffHash(storedStartup) != handoffHash(signed.Startup) {
		t.Fatal("onboarding-owned desktop stage content does not match the bound identity")
	}
	var storedSigned component.SignedEntry
	if err := json.Unmarshal(storedEntry, &storedSigned); err != nil {
		t.Fatal(err)
	}
	if err := storedSigned.Verify(string(anchor)); err != nil {
		t.Fatalf("transferred signed desktop entry: %v", err)
	}
	if storedSigned.Entry.Desktop == nil || !storedSigned.Entry.HasDesktopProof() ||
		storedSigned.Entry.OS != "linux" || storedSigned.Entry.Arch != "amd64" {
		t.Fatalf("stored signed desktop entry lacks proof/launch: %+v", storedSigned.Entry)
	}
	if err := component.RequireStarted(stageDir, storedSigned.Entry); err != nil {
		t.Fatalf("stored signed desktop startup proof: %v", err)
	}

	planned, err := transport.Plan(context.Background(), handoffToken, &gitsourcev1.PlanGitSourceRequest{
		Target: "local", PackageHandle: bound.GetPackageHandle(),
	})
	if err != nil {
		t.Fatalf("PlanGitSource desktop: %v", err)
	}
	if planned.GetPlanId() == "" || planned.GetAppId() != ready.Scenario || planned.GetVersion() != ready.Version {
		t.Fatalf("desktop plan result = %+v", planned)
	}
	plan := w.planner.lastPlan(t)
	step := findAddPackageStep(t, plan)
	if step.Change.GetSourceKind() != libraryv1.PackageSourceKind_PACKAGE_SOURCE_KIND_LOCAL_FILE {
		t.Fatalf("desktop package source kind = %v", step.Change.GetSourceKind())
	}
	changeJSON, _ := json.Marshal(step.Change)
	if strings.Contains(string(changeJSON), stageDir) || strings.Contains(string(changeJSON), state) ||
		strings.Contains(string(changeJSON), ready.Commit) {
		t.Fatalf("public desktop plan change leaked private source: %s", changeJSON)
	}
	agreed, err := apply.ReadAgreedPackage(step.Value)
	if err != nil {
		t.Fatal(err)
	}
	if agreed.Wish.App != ready.Scenario || agreed.Wish.Action != appinstall.ActionAdd ||
		agreed.Wish.Source != stageDir || agreed.Digest == "" {
		t.Fatalf("agreed desktop package = %+v", agreed)
	}
	offer, err := w.apps.InspectSource(context.Background(), ready.Scenario, stageDir)
	if err != nil {
		t.Fatal(err)
	}
	if step.Change.GetSourceFingerprint() != offer.Fingerprint || offer.Publisher != component.VrooliPublisher ||
		!offer.Compatible || !offer.Proof || offer.Kind != appinstall.SourceLocalFile {
		t.Fatalf("bundled desktop offer = %+v fingerprint=%q", offer, step.Change.GetSourceFingerprint())
	}
	outcome, err := w.apps.Apply(context.Background(), agreed.Wish, agreed.Digest, nil)
	if err != nil || outcome.Sentence == "" {
		t.Fatalf("desktop Apply = %+v, %v", outcome, err)
	}
	provenance, err := w.apps.Provenance(context.Background(), ready.Scenario)
	if err != nil || !provenance.Installed || provenance.Kind != appinstall.SourceLocalFile ||
		provenance.Fingerprint != offer.Fingerprint || provenance.Version != ready.Version ||
		provenance.ReleaseID != storedSigned.Entry.Release() {
		t.Fatalf("desktop provenance = %+v, %v", provenance, err)
	}
	appDir := filepath.Join(home, ".vrooli", "apps", ready.Scenario)
	installedTree := filepath.Join(appDir, provenance.ReleaseID)
	markerRaw, err := os.ReadFile(filepath.Join(installedTree, ".vrooli", "app-package.json"))
	if err != nil {
		t.Fatalf("installed desktop package marker: %v", err)
	}
	var marker component.AppMarker
	if err := json.Unmarshal(markerRaw, &marker); err != nil {
		t.Fatal(err)
	}
	if marker != storedSigned.Entry.Marker(marker.ContentSHA256) ||
		marker.ID != ready.Scenario || marker.Version != ready.Version ||
		marker.Publisher != component.VrooliPublisher ||
		marker.Desktop.Binary == "" || marker.Desktop.UI == "" || marker.Desktop.Health == "" {
		t.Fatalf("installed desktop package marker = %+v", marker)
	}
	compiled, err := os.Stat(filepath.Join(installedTree, filepath.FromSlash(storedSigned.Entry.Desktop.Binary)))
	if err != nil || !compiled.Mode().IsRegular() || compiled.Mode()&0o111 == 0 || compiled.Size() == 0 {
		t.Fatalf("installed compiled desktop program = %+v, %v", compiled, err)
	}
	if uiInfo, err := os.Stat(filepath.Join(installedTree, filepath.FromSlash(storedSigned.Entry.Desktop.UI), "index.html")); err != nil || uiInfo.Size() == 0 {
		t.Fatalf("installed desktop UI = %+v, %v", uiInfo, err)
	}
	installedEntryRaw, err := os.ReadFile(filepath.Join(appDir, provenance.ReleaseID+".entry.json"))
	if err != nil {
		t.Fatal(err)
	}
	var installedEntry component.SignedEntry
	if err := json.Unmarshal(installedEntryRaw, &installedEntry); err != nil {
		t.Fatal(err)
	}
	if err := installedEntry.Verify(string(anchor)); err != nil || !installedEntry.Entry.HasDesktopProof() {
		t.Fatalf("installed desktop signed entry proof = %v", err)
	}
	recordRaw, err := os.ReadFile(filepath.Join(appDir, provenance.ReleaseID+".source.json"))
	if err != nil || !strings.Contains(string(recordRaw), offer.Fingerprint) ||
		strings.Contains(string(recordRaw), stageDir) || strings.Contains(string(recordRaw), ready.Repository) {
		t.Fatalf("desktop source record = %s, %v", recordRaw, err)
	}
	result.Installed = true
	result.ArtifactSHA256 = boundArtifact.GetSha256()
	result.EntrySHA256 = boundArtifact.GetEntrySha256()
	result.StartupSHA256 = handoffHash(storedStartup)
	result.ReleaseID = provenance.ReleaseID
	result.Fingerprint = offer.Fingerprint

	contract, _, err := appinstall.DesktopFiles(w.root)
	if err != nil {
		t.Fatal(err)
	}
	desktopApp, err := component.ResolveDesktopApp(context.Background(), contract, home, ready.Scenario, "", anchor)
	if err != nil {
		t.Fatalf("resolve installed desktop app data home: %v", err)
	}
	dataPath := filepath.Join(desktopApp.DataDir, "notes")
	if err := os.MkdirAll(filepath.Dir(dataPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dataPath, []byte("saved desktop work"), 0o600); err != nil {
		t.Fatal(err)
	}

	reopenedApps, err := appinstall.Open(appinstall.Options{
		Bundled: true, Root: w.root, Home: home, Runtime: handoffRuntime{},
		Site: "http://127.0.0.1:1", OS: "linux", Arch: "amd64", Now: w.now,
	})
	if err != nil {
		t.Fatal(err)
	}
	reopenedProvenance, err := reopenedApps.Provenance(context.Background(), ready.Scenario)
	if err != nil || reopenedProvenance != provenance {
		t.Fatalf("reopened desktop provenance = %+v, %v", reopenedProvenance, err)
	}
	if data, err := os.ReadFile(dataPath); err != nil || string(data) != "saved desktop work" {
		t.Fatalf("saved desktop data = %q, %v", data, err)
	}
	installedLibrary, err := reopenedApps.Library(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, app := range installedLibrary.Apps {
		if app.ID == ready.Scenario && app.SourceKind == appinstall.SourceLocalFile &&
			app.Installed != nil && app.Installed.Qualified && len(app.DesktopManifest) > 0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("reopened bundled desktop library missing qualified installed app: %+v", installedLibrary)
	}
	result.QualifiedProof = true
	result.Reopened = true
	result.SavedDataPreserved = true
	reopenedService := w.serviceWith(t, anchor, ready.ProducerURL)
	reopenedTransport := connectFor(t, reopenedService, handoffToken, otherToken)
	if _, err := reopenedTransport.Plan(context.Background(), handoffToken, &gitsourcev1.PlanGitSourceRequest{
		Target: "local", PackageHandle: bound.GetPackageHandle(),
	}); err != nil {
		t.Fatalf("reopened desktop PlanGitSource: %v", err)
	}
	result.PlanReopened = true
	for _, value := range []any{inspected, executed, bound, planned} {
		encoded, err := protojson.Marshal(value.(interface{ ProtoReflect() protoreflect.Message }))
		if err != nil {
			t.Fatal(err)
		}
		for _, private := range []string{ready.Repository, ready.ProducerRoot, state} {
			if private != "" && strings.Contains(string(encoded), private) {
				t.Fatalf("desktop consumer result leaked private path: %s", encoded)
			}
		}
	}
	result.NoPrivateLeak = true

	wrongKey := releasetest.NewKey(t)
	wrongWorld := newBundledDesktopWorld(t, ready.CatalogRoot, t.TempDir(), t.TempDir())
	wrongService := wrongWorld.serviceWith(t, wrongKey.PublicPEM, ready.ProducerURL)
	wrongTransport := connectFor(t, wrongService, handoffToken, otherToken)
	wrongInspected, err := wrongTransport.Inspect(context.Background(), handoffToken, inspectRequest)
	if err != nil {
		t.Fatalf("wrong-owner desktop InspectGitSource: %v", err)
	}
	_, wrongBindErr := wrongTransport.Bind(context.Background(), handoffToken, &gitsourcev1.BindGitSourceRequest{
		Target: "local", ReviewHandle: wrongInspected.GetReviewHandle(),
		EntrySignedJson: string(signed.EntrySigned), ComponentArchiveBase64: signed.ComponentArchiveBase64,
		StartupJson: &startupJSON,
	})
	if connect.CodeOf(wrongBindErr) != connect.CodeFailedPrecondition {
		t.Fatalf("wrong desktop publisher refusal = %v", wrongBindErr)
	}
	if wrongProvenance, err := wrongWorld.apps.Provenance(context.Background(), ready.Scenario); err != nil || wrongProvenance.Installed {
		t.Fatalf("wrong desktop owner left installed app: %+v, %v", wrongProvenance, err)
	}
	if _, err := os.Lstat(filepath.Join(wrongWorld.state, "gitsource", "packages", boundArtifact.GetSha256())); !os.IsNotExist(err) {
		t.Fatalf("wrong desktop owner wrote a package stage: %v", err)
	}
	result.WrongOwnerRefused = true

	if code, body := crossModulePost(t, ready.ProducerURL, crossModuleCorruptPath, handoffToken, map[string]string{"artifact_sha256": boundArtifact.GetSha256()}); code != http.StatusOK {
		t.Fatalf("corrupt desktop stage seam status=%d body=%s", code, body)
	}
	_, changedProducerErr := transport.Bind(context.Background(), handoffToken, &gitsourcev1.BindGitSourceRequest{
		Target: "local", ReviewHandle: inspected.GetReviewHandle(),
		EntrySignedJson: string(signed.EntrySigned), ComponentArchiveBase64: signed.ComponentArchiveBase64,
		StartupJson: &startupJSON,
	})
	if connect.CodeOf(changedProducerErr) != connect.CodeFailedPrecondition {
		t.Fatalf("changed desktop producer refusal = %v", changedProducerErr)
	}
	result.ChangedProducerRefused = true

	startedPath := filepath.Join(stageDir, startCheckFile)
	rawStarted, err := os.ReadFile(startedPath)
	if err != nil {
		t.Fatal(err)
	}
	rawStarted[len(rawStarted)/2] ^= 0xff
	if err := os.WriteFile(startedPath, rawStarted, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := reopenedTransport.Plan(context.Background(), handoffToken, &gitsourcev1.PlanGitSourceRequest{
		Target: "local", PackageHandle: bound.GetPackageHandle(),
	}); err == nil {
		t.Fatal("changed onboarding desktop startup proof was accepted on reopen")
	}
	if still, err := reopenedApps.Provenance(context.Background(), ready.Scenario); err != nil || !still.Installed || still != provenance {
		t.Fatalf("installed desktop provenance changed after startup tamper: %+v, %v", still, err)
	}
	result.ChangedConsumerStartupRefused = true
	if err := os.WriteFile(startedPath, storedStartup, 0o600); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(stageDir, archiveFile)
	rawArchive, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	rawArchive[len(rawArchive)/2] ^= 0xff
	if err := os.WriteFile(archivePath, rawArchive, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := reopenedTransport.Plan(context.Background(), handoffToken, &gitsourcev1.PlanGitSourceRequest{
		Target: "local", PackageHandle: bound.GetPackageHandle(),
	}); err == nil {
		t.Fatal("changed onboarding desktop stage was accepted on reopen")
	}
	if still, err := reopenedApps.Provenance(context.Background(), ready.Scenario); err != nil || !still.Installed || still != provenance {
		t.Fatalf("installed desktop provenance changed after stage tamper: %+v, %v", still, err)
	}
	result.ChangedConsumerRefused = true
	result.PublicConnectHandler = true
	result.GeneratedConnectClient = true

	rawResult, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	rawResult = append(rawResult, '\n')
	if err := os.WriteFile(filepath.Join(dir, "result.json"), rawResult, 0o600); err != nil {
		t.Fatal(err)
	}
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func newBundledDesktopWorld(t *testing.T, catalogRoot, home, state string) *handoffWorld {
	t.Helper()
	for _, dir := range []string{home, state} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	now := func() time.Time { return time.Unix(1_800_000_000, 0).UTC() }
	apps, err := appinstall.Open(appinstall.Options{
		Bundled: true, Root: catalogRoot, Home: home, Runtime: handoffRuntime{},
		Site: "http://127.0.0.1:1", OS: "linux", Arch: "amd64", Now: now,
	})
	if err != nil {
		t.Fatalf("open bundled desktop installer: %v", err)
	}
	contract, _, err := appinstall.DesktopFiles(catalogRoot)
	if err != nil {
		t.Fatal(err)
	}
	rooms := &house.Store{Dir: func(context.Context) (string, error) { return state, nil }, Now: now}
	lib := library.New(library.Config{
		Files:  &library.Files{Root: catalogRoot, Home: home, Bundled: true, Contract: contract},
		Offers: handoffOffers{apps: apps}, Control: handoffControl{}, House: rooms,
		Computer: func() library.Computer { return library.Computer{Name: "fixture", System: "linux"} },
		Now:      now, Installation: library.InstallationRoots{StateRoot: state, Source: "test"},
		Sources: library.NewPackageSources(apps),
	})
	return &handoffWorld{
		root: catalogRoot, home: home, state: state, apps: apps, now: now,
		planner: &handoffPlanner{planner: &library.Planner{Library: lib, Packages: apps, Host: handoffHost{}}},
	}
}
