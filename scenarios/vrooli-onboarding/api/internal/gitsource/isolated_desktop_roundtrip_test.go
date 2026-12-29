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

	"github.com/vrooli/repo-contract-go/repocontracttest"
	"github.com/vrooli/vrooli/internal/appdata"
	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/internal/applist"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/releasetest"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/apply"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/house"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
)

const isolatedDesktopSignPath = "/__test__/desktop-release-sign"

type isolatedDesktopSignResult struct {
	EntrySigned            json.RawMessage `json:"entry_signed"`
	ComponentArchiveBase64 string          `json:"component_archive_base64"`
	Startup                json.RawMessage `json:"startup"`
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
	NoPrivateLeak                 bool   `json:"no_private_leak"`
}

// TestIsolatedDesktopRoundTripConsumerHelper is the Onboarding bundled desktop
// half of the isolated source-compilation round trip. It uses appinstall in
// bundled mode with a freshly staged, pinned desktop catalog, drives the real
// gitsource HTTP client/service/package store and Onboarding planner, and
// verifies the installed compressed package, its signed desktop startup proof,
// saved data, reopen and negative tampering. It is launched by the sourcebuild
// opt-in desktop proof as a separate process in a disjoint temp HOME.
func TestIsolatedDesktopRoundTripConsumerHelper(t *testing.T) {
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
	var ready crossModuleConsumerReady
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
	result := isolatedDesktopResult{
		ProducerRoot: ready.ProducerRoot, ProducerState: ready.ProducerState,
		ConsumerRoot: root, ConsumerHome: home, ConsumerState: state,
		Scenario: ready.Scenario, Version: ready.Version, Branch: ready.Branch, Commit: ready.Commit,
	}
	if ready.ProducerRoot == root || ready.ProducerState == state || ready.ProducerRoot == state || ready.ProducerState == root {
		t.Fatal("producer and consumer roots are not disjoint")
	}
	w := newBundledDesktopWorld(t, anchor, root, home, state)
	service := w.serviceWith(t, anchor, ready.ProducerURL)
	result.BundledMode = true

	if _, err := service.InspectSource(context.Background(), InspectRequest{
		RepositoryKind: RepositoryPersonal, Repository: ready.Repository,
		Scenario: ready.Scenario, Branch: ready.Branch, BuildTarget: TargetDesktop, Platform: "linux",
	}); crossModuleErrorCode(err) != "permission_denied" {
		t.Fatalf("unauthenticated desktop inspect error = %v", err)
	}
	result.UnauthorizedRefused = true
	if code, body := crossModulePost(t, ready.ProducerURL, producerInspectPath, "", map[string]any{}); code != http.StatusForbidden {
		t.Fatalf("producer unauthenticated status=%d body=%s", code, body)
	}
	result.ProducerUnauthorizedRefused = true

	var inspected InspectResult
	handoffLocalContext(t, func(ctx context.Context) {
		inspected, err = service.InspectSource(ctx, InspectRequest{
			RepositoryKind: RepositoryPersonal, Repository: ready.Repository,
			Scenario: ready.Scenario, Branch: ready.Branch, BuildTarget: TargetDesktop, Platform: "linux",
		})
		if err != nil {
			t.Fatalf("InspectSource desktop selected branch: %v", err)
		}
	})
	if inspected.ReviewHandle == "" || !validHandle(inspected.ReviewHandle, "gitreview-") ||
		inspected.Inspection.Reference.Kind != ReferenceBranch ||
		inspected.Inspection.Reference.Name != ready.Branch ||
		inspected.Inspection.Reference.Commit != ready.Commit ||
		inspected.Inspection.Source.ScenarioVersion != ready.Version ||
		!inspected.Inspection.Plan.RequiresStartupProof ||
		inspected.Inspection.Plan.OS != "linux" || inspected.Inspection.Plan.Arch != "amd64" {
		t.Fatalf("desktop selected-branch inspection = %+v", inspected)
	}
	if _, err := service.ExecuteSource(context.Background(), "local", inspected.ReviewHandle); crossModuleErrorCode(err) != "permission_denied" {
		t.Fatalf("wrong actor desktop review error = %v", err)
	}
	result.WrongActorRefused = true

	var executed ExecuteResult
	handoffLocalContext(t, func(ctx context.Context) {
		executed, err = service.ExecuteSource(ctx, "local", inspected.ReviewHandle)
		if err != nil {
			t.Fatalf("ExecuteSource desktop: %v", err)
		}
	})
	if executed.Status != StatusCandidateValidated || executed.PackageHandle != "" ||
		executed.Artifact.Signed || executed.Artifact.App.StartupProof ||
		executed.Reference.Commit != ready.Commit || executed.Version != ready.Version ||
		!strings.Contains(executed.Isolation, "workspace-sandbox") {
		t.Fatalf("unsigned protected desktop candidate = %+v", executed)
	}
	if !containsString(executed.Outstanding, "native_startup_proof") || !containsString(executed.Outstanding, "release_signing") {
		t.Fatalf("desktop candidate outstanding = %v", executed.Outstanding)
	}
	result.CandidateValidated = true

	code, body := crossModulePost(t, ready.ProducerURL, isolatedDesktopSignPath, handoffToken, map[string]string{"artifact_sha256": executed.Artifact.SHA256})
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
	// before anything is stored or installed.
	var missingStartupErr error
	handoffLocalContext(t, func(ctx context.Context) {
		_, missingStartupErr = service.BindSource(ctx, "local", inspected.ReviewHandle, string(signed.EntrySigned), signed.ComponentArchiveBase64)
	})
	if crossModuleErrorCode(missingStartupErr) != "failed_precondition" {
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
	var wrongStartupErr error
	handoffLocalContext(t, func(ctx context.Context) {
		_, wrongStartupErr = service.BindSource(ctx, "local", inspected.ReviewHandle, string(signed.EntrySigned), signed.ComponentArchiveBase64, string(wrongStarted))
	})
	if crossModuleErrorCode(wrongStartupErr) != "failed_precondition" {
		t.Fatalf("wrong startup proof refusal = %v", wrongStartupErr)
	}
	if _, err := os.Lstat(filepath.Join(state, "gitsource", "packages")); !os.IsNotExist(err) {
		t.Fatalf("wrong startup bind wrote an onboarding stage: %v", err)
	}
	result.WrongStartupRefused = true

	var bound ExecuteResult
	handoffLocalContext(t, func(ctx context.Context) {
		bound, err = service.BindSource(ctx, "local", inspected.ReviewHandle, string(signed.EntrySigned), signed.ComponentArchiveBase64, string(signed.Startup))
		if err != nil {
			t.Fatalf("BindSource desktop: %v", err)
		}
	})
	if bound.Status != StatusArtifactVerified || bound.PackageHandle == "" ||
		!validHandle(bound.PackageHandle, "gitpkg-") ||
		bound.Reference.Commit != ready.Commit || bound.Version != ready.Version ||
		!bound.Artifact.Signed || !bound.Artifact.App.StartupProof ||
		bound.Artifact.EntryName != entryFile || bound.Artifact.App.ID != ready.Scenario ||
		bound.Artifact.App.OS != "linux" || bound.Artifact.App.Arch != "amd64" {
		t.Fatalf("bound desktop result = %+v", bound)
	}
	stageDir := filepath.Join(state, "gitsource", "packages", bound.Artifact.SHA256)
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
	if handoffHash(storedEntry) != bound.Artifact.EntrySHA256 || handoffHash(storedArchive) != bound.Artifact.SHA256 ||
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

	var planned PlanResult
	handoffLocalContext(t, func(ctx context.Context) {
		planned, err = service.PlanSource(ctx, "local", bound.PackageHandle)
		if err != nil {
			t.Fatalf("PlanSource desktop: %v", err)
		}
	})
	if planned.PlanID == "" || planned.AppID != ready.Scenario || planned.Version != ready.Version {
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
	result.ArtifactSHA256 = bound.Artifact.SHA256
	result.EntrySHA256 = bound.Artifact.EntrySHA256
	result.StartupSHA256 = handoffHash(storedStartup)
	result.ReleaseID = provenance.ReleaseID
	result.Fingerprint = offer.Fingerprint

	contract, _, err := appinstall.DesktopFiles(w.root)
	if err != nil {
		t.Fatal(err)
	}
	appsRoot, err := contract.AppsRoot(home)
	if err != nil {
		t.Fatal(err)
	}
	desktopData, err := appdata.OpenDesktop(home, appsRoot, ready.Scenario, anchor).DesktopDataDir()
	if err != nil {
		t.Fatal(err)
	}
	dataPath := filepath.Join(desktopData, "notes")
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
	handoffLocalContext(t, func(ctx context.Context) {
		if _, err := reopenedService.PlanSource(ctx, "local", bound.PackageHandle); err != nil {
			t.Fatalf("reopened desktop PlanSource: %v", err)
		}
	})
	result.PlanReopened = true
	for _, value := range []any{inspected, executed, bound, planned} {
		encoded, _ := json.Marshal(value)
		for _, private := range []string{ready.Repository, ready.ProducerRoot, state} {
			if private != "" && strings.Contains(string(encoded), private) {
				t.Fatalf("desktop consumer result leaked private path: %s", encoded)
			}
		}
	}
	result.NoPrivateLeak = true

	wrongKey := releasetest.NewKey(t)
	wrongWorld := newBundledDesktopWorld(t, wrongKey.PublicPEM, t.TempDir(), t.TempDir(), t.TempDir())
	wrongService := wrongWorld.serviceWith(t, wrongKey.PublicPEM, ready.ProducerURL)
	var wrongInspected InspectResult
	handoffLocalContext(t, func(ctx context.Context) {
		wrongInspected, err = wrongService.InspectSource(ctx, InspectRequest{
			RepositoryKind: RepositoryPersonal, Repository: ready.Repository,
			Scenario: ready.Scenario, Branch: ready.Branch, BuildTarget: TargetDesktop, Platform: "linux",
		})
		if err != nil {
			t.Fatalf("wrong-owner desktop InspectSource: %v", err)
		}
	})
	var wrongBindErr error
	handoffLocalContext(t, func(ctx context.Context) {
		_, wrongBindErr = wrongService.BindSource(ctx, "local", wrongInspected.ReviewHandle, string(signed.EntrySigned), signed.ComponentArchiveBase64, string(signed.Startup))
	})
	if crossModuleErrorCode(wrongBindErr) != "failed_precondition" {
		t.Fatalf("wrong desktop publisher refusal = %v", wrongBindErr)
	}
	if wrongProvenance, err := wrongWorld.apps.Provenance(context.Background(), ready.Scenario); err != nil || wrongProvenance.Installed {
		t.Fatalf("wrong desktop owner left installed app: %+v, %v", wrongProvenance, err)
	}
	if _, err := os.Lstat(filepath.Join(wrongWorld.state, "gitsource", "packages", bound.Artifact.SHA256)); !os.IsNotExist(err) {
		t.Fatalf("wrong desktop owner wrote a package stage: %v", err)
	}
	result.WrongOwnerRefused = true

	if code, body := crossModulePost(t, ready.ProducerURL, crossModuleCorruptPath, handoffToken, map[string]string{"artifact_sha256": bound.Artifact.SHA256}); code != http.StatusOK {
		t.Fatalf("corrupt desktop stage seam status=%d body=%s", code, body)
	}
	var changedProducerErr error
	handoffLocalContext(t, func(ctx context.Context) {
		_, changedProducerErr = service.BindSource(ctx, "local", inspected.ReviewHandle, string(signed.EntrySigned), signed.ComponentArchiveBase64, string(signed.Startup))
	})
	if crossModuleErrorCode(changedProducerErr) != "failed_precondition" {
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
	handoffLocalContext(t, func(ctx context.Context) {
		if _, err := reopenedService.PlanSource(ctx, "local", bound.PackageHandle); err == nil {
			t.Fatal("changed onboarding desktop startup proof was accepted on reopen")
		}
	})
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
	handoffLocalContext(t, func(ctx context.Context) {
		if _, err := reopenedService.PlanSource(ctx, "local", bound.PackageHandle); err == nil {
			t.Fatal("changed onboarding desktop stage was accepted on reopen")
		}
	})
	if still, err := reopenedApps.Provenance(context.Background(), ready.Scenario); err != nil || !still.Installed || still != provenance {
		t.Fatalf("installed desktop provenance changed after stage tamper: %+v, %v", still, err)
	}
	result.ChangedConsumerRefused = true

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

func newBundledDesktopWorld(t *testing.T, anchor []byte, root, home, state string) *handoffWorld {
	t.Helper()
	for _, dir := range []string{root, home, state} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	sourceRoot := filepath.Join(root, "catalog-source")
	if err := os.MkdirAll(filepath.Join(sourceRoot, "install"), 0o700); err != nil {
		t.Fatal(err)
	}
	repocontracttest.WriteRepoContract(t, sourceRoot, "scenarios")
	if err := os.WriteFile(filepath.Join(sourceRoot, "install", "vrooli-release.pub"), anchor, 0o600); err != nil {
		t.Fatal(err)
	}
	catalogRoot := filepath.Join(root, "catalog")
	pin, err := applist.StageDesktop(context.Background(), applist.DesktopStage{
		Root: sourceRoot, Out: catalogRoot, OS: "linux", Arch: "amd64",
	})
	if err != nil {
		t.Fatalf("stage bundled desktop catalog: %v", err)
	}
	for _, dir := range []string{filepath.Join(catalogRoot, "scenarios"), filepath.Join(catalogRoot, "resources")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	previousPin := applist.DesktopLayoutSHA256
	applist.DesktopLayoutSHA256 = pin
	t.Cleanup(func() { applist.DesktopLayoutSHA256 = previousPin })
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
