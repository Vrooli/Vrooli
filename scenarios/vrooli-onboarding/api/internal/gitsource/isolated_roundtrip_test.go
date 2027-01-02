package gitsource

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/appinstall"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/releasetest"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/apply"
)

// TestIsolatedRoundTripConsumerHelper is the Onboarding half of the isolated
// source-compilation round trip. It is launched as a separate process by the
// sourcebuild owner proof with disjoint temp roots and home. It drives the real
// HTTP client, service, package store, shared planner and appinstall against
// the real protected sourcebuild server and checks the installed tree really
// is the compiled package that crossed the signed handoff.
func TestIsolatedRoundTripConsumerHelper(t *testing.T) {
	if strings.TrimSpace(os.Getenv(crossModuleRoleEnv)) != "consumer" {
		t.Skip("isolated roundtrip consumer helper process only")
	}
	dir := strings.TrimSpace(os.Getenv(crossModuleDirEnv))
	root := strings.TrimSpace(os.Getenv(crossModuleRootEnv))
	home := strings.TrimSpace(os.Getenv(crossModuleHomeEnv))
	state := strings.TrimSpace(os.Getenv(crossModuleStateEnv))
	temp := strings.TrimSpace(os.Getenv(crossModuleTempEnv))
	if dir == "" || root == "" || home == "" || state == "" || temp == "" {
		t.Fatal("isolated roundtrip consumer needs handoff dir, root, home, state and temp paths")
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
	result := crossModuleConsumerResult{
		ProducerRoot: ready.ProducerRoot, ProducerState: ready.ProducerState,
		ConsumerRoot: root, ConsumerHome: home, ConsumerState: state,
		Scenario: ready.Scenario, Version: ready.Version, Branch: ready.Branch, Commit: ready.Commit,
	}
	if ready.ProducerRoot == root || ready.ProducerState == state || ready.ProducerRoot == state || ready.ProducerState == root {
		t.Fatal("producer and consumer roots are not disjoint")
	}
	w := newHandoffWorldWith(t, anchor, root, home, state)
	service := w.serviceWith(t, anchor, ready.ProducerURL)

	if _, err := service.InspectSource(context.Background(), InspectRequest{
		RepositoryKind: RepositoryPersonal, Repository: ready.Repository,
		Scenario: ready.Scenario, BuildTarget: TargetPackage,
	}); crossModuleErrorCode(err) != "permission_denied" {
		t.Fatalf("unauthenticated inspect error = %v", err)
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
			Scenario: ready.Scenario, Branch: ready.Branch, BuildTarget: TargetPackage,
		})
		if err != nil {
			t.Fatalf("InspectSource selected branch: %v", err)
		}
	})
	if inspected.ReviewHandle == "" || !validHandle(inspected.ReviewHandle, "gitreview-") ||
		inspected.Inspection.Reference.Kind != ReferenceBranch ||
		inspected.Inspection.Reference.Name != ready.Branch ||
		inspected.Inspection.Reference.Commit != ready.Commit ||
		inspected.Inspection.Source.ScenarioVersion != ready.Version {
		t.Fatalf("selected-branch inspection = %+v", inspected)
	}
	if _, err := service.ExecuteSource(context.Background(), "local", inspected.ReviewHandle); crossModuleErrorCode(err) != "permission_denied" {
		t.Fatalf("wrong actor review error = %v", err)
	}
	result.WrongActorRefused = true

	var executed ExecuteResult
	handoffLocalContext(t, func(ctx context.Context) {
		executed, err = service.ExecuteSource(ctx, "local", inspected.ReviewHandle)
		if err != nil {
			t.Fatalf("ExecuteSource: %v", err)
		}
	})
	if executed.Status != StatusStagedNeedsReleaseSigning || executed.PackageHandle != "" ||
		executed.Artifact.Signed || !strings.Contains(executed.Isolation, "workspace-sandbox") ||
		executed.Reference.Commit != ready.Commit || executed.Version != ready.Version {
		t.Fatalf("unsigned protected build result = %+v", executed)
	}
	signed := crossModuleSignRelease(t, ready.ProducerURL, executed.Artifact.SHA256)
	if len(signed.EntrySigned) == 0 || signed.ComponentArchiveBase64 == "" {
		t.Fatal("release fixture did not sign the real compiled stage")
	}

	var bound ExecuteResult
	handoffLocalContext(t, func(ctx context.Context) {
		bound, err = service.BindSource(ctx, "local", inspected.ReviewHandle, string(signed.EntrySigned), signed.ComponentArchiveBase64)
		if err != nil {
			t.Fatalf("BindSource: %v", err)
		}
	})
	if bound.Status != StatusArtifactVerified || bound.PackageHandle == "" ||
		!validHandle(bound.PackageHandle, "gitpkg-") ||
		bound.Reference.Commit != ready.Commit || bound.Version != ready.Version ||
		!bound.Artifact.Signed || bound.Artifact.EntryName != entryFile ||
		bound.Artifact.App.ID != ready.Scenario || bound.Artifact.App.Version != ready.Version {
		t.Fatalf("bound result = %+v", bound)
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
	if handoffHash(storedEntry) != bound.Artifact.EntrySHA256 || handoffHash(storedArchive) != bound.Artifact.SHA256 {
		t.Fatal("onboarding-owned stage content does not match the bound identity")
	}
	var storedSigned component.SignedEntry
	if err := json.Unmarshal(storedEntry, &storedSigned); err != nil {
		t.Fatal(err)
	}
	if err := storedSigned.Verify(string(anchor)); err != nil {
		t.Fatalf("transferred signed entry: %v", err)
	}
	for _, value := range []any{inspected, executed, bound} {
		encoded, _ := json.Marshal(value)
		for _, private := range []string{ready.Repository, ready.ProducerRoot, state} {
			if private != "" && strings.Contains(string(encoded), private) {
				t.Fatalf("consumer result leaked private path: %s", encoded)
			}
		}
	}
	result.NoPrivateLeak = true

	var planned PlanResult
	handoffLocalContext(t, func(ctx context.Context) {
		planned, err = service.PlanSource(ctx, "local", bound.PackageHandle)
		if err != nil {
			t.Fatalf("PlanSource: %v", err)
		}
	})
	if planned.PlanID == "" || planned.AppID != ready.Scenario || planned.Version != ready.Version {
		t.Fatalf("plan result = %+v", planned)
	}
	plan := w.planner.lastPlan(t)
	step := findAddPackageStep(t, plan)
	if step.Change.GetSourceKind() != libraryv1.PackageSourceKind_PACKAGE_SOURCE_KIND_LOCAL_FILE {
		t.Fatalf("package source kind = %v", step.Change.GetSourceKind())
	}
	changeJSON, _ := json.Marshal(step.Change)
	if strings.Contains(string(changeJSON), stageDir) || strings.Contains(string(changeJSON), state) ||
		strings.Contains(string(changeJSON), ready.Commit) {
		t.Fatalf("public plan change leaked private source: %s", changeJSON)
	}
	agreed, err := apply.ReadAgreedPackage(step.Value)
	if err != nil {
		t.Fatal(err)
	}
	if agreed.Wish.App != ready.Scenario || agreed.Wish.Action != appinstall.ActionAdd ||
		agreed.Wish.Source != stageDir || agreed.Digest == "" {
		t.Fatalf("agreed package = %+v", agreed)
	}
	offer, err := w.apps.InspectSource(context.Background(), ready.Scenario, stageDir)
	if err != nil {
		t.Fatal(err)
	}
	if step.Change.GetSourceFingerprint() != offer.Fingerprint || offer.Publisher == "" || !offer.Compatible || !offer.Proof {
		t.Fatalf("offer = %+v fingerprint=%q", offer, step.Change.GetSourceFingerprint())
	}
	outcome, err := w.apps.Apply(context.Background(), agreed.Wish, agreed.Digest, nil)
	if err != nil || outcome.Sentence == "" {
		t.Fatalf("Apply = %+v, %v", outcome, err)
	}
	provenance, err := w.apps.Provenance(context.Background(), ready.Scenario)
	if err != nil || !provenance.Installed || provenance.Kind != appinstall.SourceLocalFile ||
		provenance.Fingerprint != offer.Fingerprint || provenance.Version != ready.Version ||
		provenance.ReleaseID != storedSigned.Entry.Release() {
		t.Fatalf("provenance = %+v, %v", provenance, err)
	}
	appDir := filepath.Join(home, ".vrooli", "apps", ready.Scenario)
	installedTree := filepath.Join(appDir, provenance.ReleaseID)
	markerRaw, err := os.ReadFile(filepath.Join(installedTree, ".vrooli", "app-package.json"))
	if err != nil {
		t.Fatalf("installed package marker: %v", err)
	}
	var marker component.AppMarker
	if err := json.Unmarshal(markerRaw, &marker); err != nil {
		t.Fatal(err)
	}
	if marker != storedSigned.Entry.Marker(marker.ContentSHA256) ||
		marker.ID != ready.Scenario || marker.Version != ready.Version ||
		marker.Publisher != component.VrooliPublisher || marker.ContentSHA256 == "" {
		t.Fatalf("installed package marker = %+v", marker)
	}
	compiled, err := os.Stat(filepath.Join(installedTree, "api", ready.Scenario+"-api"))
	if err != nil || !compiled.Mode().IsRegular() || compiled.Mode()&0o111 == 0 || compiled.Size() == 0 {
		t.Fatalf("installed compiled program = %+v, %v", compiled, err)
	}
	recordRaw, err := os.ReadFile(filepath.Join(appDir, provenance.ReleaseID+".source.json"))
	if err != nil || !strings.Contains(string(recordRaw), offer.Fingerprint) ||
		strings.Contains(string(recordRaw), stageDir) || strings.Contains(string(recordRaw), ready.Repository) {
		t.Fatalf("source record = %s, %v", recordRaw, err)
	}
	result.Installed = true
	result.ArtifactSHA256 = bound.Artifact.SHA256
	result.EntrySHA256 = bound.Artifact.EntrySHA256
	result.ReleaseID = provenance.ReleaseID
	result.Fingerprint = offer.Fingerprint

	dataPath := filepath.Join(home, ".vrooli", "data", "vrooli", ready.Scenario, "notes")
	if err := os.MkdirAll(filepath.Dir(dataPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dataPath, []byte("saved work"), 0o600); err != nil {
		t.Fatal(err)
	}
	reopenedApps, err := appinstall.Open(appinstall.Options{
		Root: root, Home: home, Runtime: handoffRuntime{},
		Key: anchor, Site: "http://127.0.0.1:1", OS: "linux", Arch: "amd64", Now: w.now,
	})
	if err != nil {
		t.Fatal(err)
	}
	reopenedProvenance, err := reopenedApps.Provenance(context.Background(), ready.Scenario)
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
		if app.ID == ready.Scenario && app.SourceKind == appinstall.SourceLocalFile && app.Installed != nil {
			found = true
		}
	}
	if !found {
		t.Fatalf("reopened library missing installed source app: %+v", installedLibrary)
	}
	result.Reopened = true
	result.SavedDataPreserved = true
	reopenedService := w.serviceWith(t, anchor, ready.ProducerURL)
	handoffLocalContext(t, func(ctx context.Context) {
		if _, err := reopenedService.PlanSource(ctx, "local", bound.PackageHandle); err != nil {
			t.Fatalf("reopened PlanSource: %v", err)
		}
	})
	result.PlanReopened = true

	wrongKey := releasetest.NewKey(t)
	wrongWorld := newHandoffWorldWith(t, wrongKey.PublicPEM, t.TempDir(), t.TempDir(), t.TempDir())
	wrongService := wrongWorld.serviceWith(t, wrongKey.PublicPEM, ready.ProducerURL)
	var wrongInspected InspectResult
	handoffLocalContext(t, func(ctx context.Context) {
		wrongInspected, err = wrongService.InspectSource(ctx, InspectRequest{
			RepositoryKind: RepositoryPersonal, Repository: ready.Repository,
			Scenario: ready.Scenario, Branch: ready.Branch, BuildTarget: TargetPackage,
		})
		if err != nil {
			t.Fatalf("wrong-owner InspectSource: %v", err)
		}
	})
	var wrongBindErr error
	handoffLocalContext(t, func(ctx context.Context) {
		_, wrongBindErr = wrongService.BindSource(ctx, "local", wrongInspected.ReviewHandle, string(signed.EntrySigned), signed.ComponentArchiveBase64)
	})
	if crossModuleErrorCode(wrongBindErr) != "failed_precondition" {
		t.Fatalf("wrong publisher refusal = %v", wrongBindErr)
	}
	if wrongProvenance, err := wrongWorld.apps.Provenance(context.Background(), ready.Scenario); err != nil || wrongProvenance.Installed {
		t.Fatalf("wrong owner left installed app: %+v, %v", wrongProvenance, err)
	}
	if _, err := os.Lstat(filepath.Join(wrongWorld.state, "gitsource", "packages", bound.Artifact.SHA256)); !os.IsNotExist(err) {
		t.Fatalf("wrong owner wrote a package stage: %v", err)
	}
	result.WrongOwnerRefused = true

	if code, body := crossModulePost(t, ready.ProducerURL, crossModuleCorruptPath, handoffToken, map[string]string{"artifact_sha256": bound.Artifact.SHA256}); code != http.StatusOK {
		t.Fatalf("corrupt-stage seam status=%d body=%s", code, body)
	}
	var changedProducerErr error
	handoffLocalContext(t, func(ctx context.Context) {
		_, changedProducerErr = service.BindSource(ctx, "local", inspected.ReviewHandle, string(signed.EntrySigned), signed.ComponentArchiveBase64)
	})
	if crossModuleErrorCode(changedProducerErr) != "failed_precondition" {
		t.Fatalf("changed producer refusal = %v", changedProducerErr)
	}
	result.ChangedProducerRefused = true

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
			t.Fatal("changed onboarding stage was accepted on reopen")
		}
	})
	if still, err := reopenedApps.Provenance(context.Background(), ready.Scenario); err != nil || !still.Installed || still != provenance {
		t.Fatalf("installed provenance changed after stage tamper: %+v, %v", still, err)
	}
	result.ChangedConsumerRefused = true

	crossModuleWriteResult(t, filepath.Join(dir, "result.json"), result)
}
