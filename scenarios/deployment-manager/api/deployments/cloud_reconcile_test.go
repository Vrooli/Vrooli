package deployments

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"deployment-manager/profiles"
	"deployment-manager/releases"

	"github.com/gorilla/mux"
)

type reconcileHealthOwner struct {
	sample    CloudHealthResult
	requests  []DeploymentHealthRequest
	downloads int
}

func (owner *reconcileHealthOwner) CheckDeploymentHealth(_ context.Context, req DeploymentHealthRequest) (*CloudHealthResult, error) {
	owner.requests = append(owner.requests, req)
	current := owner.sample
	current.ObservedAt = time.Now().UTC()
	return &current, nil
}

func (owner *reconcileHealthOwner) Verify(context.Context, *releases.VerifyCall) (*releases.VerifyOutcome, error) {
	owner.downloads++
	return &releases.VerifyOutcome{}, nil
}

func TestCloudReconciliationPreservesPublication(t *testing.T) {
	t.Run("existing", func(t *testing.T) { checkCloudReconciliation(t, false) })
	t.Run("provisioned", func(t *testing.T) { checkCloudReconciliation(t, true) })
}

type cloudReconciliationFixture struct {
	repo     *releases.SQLRepository
	handler  *releases.Handler
	release  *releases.Release
	step     *releases.CloudStep
	query    releases.PredecessorQuery
	orch     *Orchestrator
	journey  *targetVerificationClientFake
	deployed *publicationOwner
	owner    *reconcileHealthOwner
}

func prepareCloudReconciliation(t *testing.T, provision bool) *cloudReconciliationFixture {
	t.Helper()
	ctx := t.Context()
	_, repo := publicationLedger(t)
	orch, journey, req := cloudPublicationFixture(t, repo, "observed", "east", provision)
	deployed := orch.cloudClient.(*publicationOwner)
	result, err := orch.RunDeploy(ctx, req)
	if err != nil || result == nil || result.Status != releases.StatusPublished {
		t.Fatalf("deploy %+v err=%v", result, err)
	}
	if err := repo.UpdateOperation(ctx, req.OperationID, releases.OperationComplete, "complete", ""); err != nil {
		t.Fatal(err)
	}
	release, err := repo.Get(ctx, req.ReleaseID)
	if err != nil {
		t.Fatal(err)
	}
	step, err := repo.GetCloudStep(ctx, req.OperationID)
	if err != nil {
		t.Fatal(err)
	}
	owner := &reconcileHealthOwner{sample: CloudHealthResult{Healthy: true, DeploymentID: "east", ObservedReleaseDigest: deployed.receipt.BundleSHA256}}
	orch.cloudClient = owner
	cfg := &fakeLPBSConfigRepo{cfg: &profiles.LPBSReleaseConfig{ProfileID: req.ProfileID, LPBSAppKey: "configured-for-desktop"}}
	authorized := func(context.Context) error { return nil }
	handler := releases.NewHandler(repo, cfg, owner, orch, nil).WithIdentityRepository(repo).WithReadAuthorization(authorized).WithExecutionAuthorization(authorized)
	destination, err := repo.RegisterDestinationRevision(ctx, releases.CloudDestinationRevision("next-profile-revision", "web-console", "staging", "east", req.CloudTargetID, deployed.receipt.DestinationDomain))
	if err != nil {
		t.Fatal(err)
	}
	preview := &releases.CloudUpdatePreview{DeploymentID: "east", TargetID: req.CloudTargetID, CurrentBundleSHA256: deployed.receipt.BundleSHA256, CurrentReleaseDigest: deployed.receipt.ReleaseDigest}
	query := releases.PredecessorQuery{ProfileID: req.ProfileID, Channel: req.Channel, DestinationRevisionID: destination.ID, Commit: "next-commit", ArtifactDigest: "next-artifact", Targets: req.Platforms, Scenario: "web-console", Preview: preview}
	return &cloudReconciliationFixture{
		repo: repo, handler: handler, release: release, step: step, query: query, orch: orch, journey: journey, deployed: deployed, owner: owner,
	}
}

func (f *cloudReconciliationFixture) compareObservations(t *testing.T) {
	t.Helper()
	ctx, orch, release := t.Context(), f.orch, f.release
	direct, err := orch.ObserveCloudHealth(ctx, release.OperationID)
	if err != nil {
		t.Fatal(err)
	}
	observed, err := orch.ObserveRelease(ctx, release)
	if err != nil || observed == nil || observed.ExpectedReleaseDigest != direct.ExpectedReleaseDigest || observed.ObservedReleaseDigest != direct.ObservedReleaseDigest {
		t.Errorf("generic cloud observation differs from service check: expected=%s got=%+v err=%v", direct.ExpectedReleaseDigest, observed, err)
	}
}

func checkCloudReconciliation(t *testing.T, provision bool) {
	t.Helper()
	fixture := prepareCloudReconciliation(t, provision)
	handler, owner := fixture.handler, fixture.owner
	fixture.assertPublished(t)
	fixture.compareObservations(t)
	if w := checkReleaseRoute(http.MethodPost, handler.Reconcile); w.Code != http.StatusOK {
		t.Errorf("reconcile %d %s", w.Code, w.Body.String())
	}
	fixture.assertPublished(t)
	next := "deployment-manager releases observe-cloud-health " + fixture.release.OperationID
	if w := checkReleaseRoute(http.MethodPost, handler.Verify); w.Code != http.StatusPreconditionFailed || !strings.Contains(w.Body.String(), next) {
		t.Errorf("desktop verification %d, want exact cloud action", w.Code)
	}
	fixture.assertPublished(t)
	drift := "sha256:" + strings.Repeat("e", 64)
	owner.sample.ObservedReleaseDigest = drift
	owner.sample.Healthy = false
	owner.sample.ReasonCode = HealthReasonReleaseMismatch
	if w := checkReleaseRoute(http.MethodPost, handler.Reconcile); w.Code != http.StatusPreconditionFailed || !strings.Contains(w.Body.String(), next) {
		t.Errorf("drift reconciliation %d, want current service action", w.Code)
	}
	fixture.assertPublished(t)
	fixture.query.Preview.CurrentBundleSHA256 = drift
	if prior, err := fixture.repo.PublishedPredecessor(t.Context(), fixture.query); err == nil || prior != nil {
		t.Error("changed serving bundle was accepted as the reviewed predecessor")
	}
	fixture.assertOwnerCalls(t)
}

func (f *cloudReconciliationFixture) assertOwnerCalls(t *testing.T) {
	t.Helper()
	owner, deployed, journey := f.owner, f.deployed, f.journey
	if len(owner.requests) != 4 || owner.downloads != 0 || deployed.deploys != 1 || journey.waitCalls != 1 {
		t.Errorf("health=%d downloads=%d deployments=%d journeys=%d", len(owner.requests), owner.downloads, deployed.deploys, journey.waitCalls)
	}
	for _, request := range owner.requests {
		if request.DeploymentID != "east" || request.ExpectedReleaseDigest != deployed.receipt.BundleSHA256 {
			t.Errorf("health received the wrong identity: %+v", request)
		}
	}
}

func checkReleaseRoute(method string, f http.HandlerFunc) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := mux.SetURLVars(httptest.NewRequest(method, "/api/v1/releases/observed?deep=true", nil), map[string]string{"release_id": "observed"})
	f(w, r)
	return w
}

func (f *cloudReconciliationFixture) assertPublished(t *testing.T) {
	t.Helper()
	ctx := t.Context()
	predecessor, err := f.repo.PublishedPredecessor(ctx, f.query)
	if err != nil || predecessor == nil || predecessor.ID != f.release.ID {
		t.Errorf("published predecessor lost: %v", err)
	}
	after, err := f.repo.GetCloudStep(ctx, f.step.OperationID)
	if err != nil || !reflect.DeepEqual(f.step, after) {
		t.Errorf("service observation rewrote the release proof: %v", err)
	}
	f.assertDossier(t)
}

func (f *cloudReconciliationFixture) assertDossier(t *testing.T) {
	t.Helper()
	w := checkReleaseRoute(http.MethodGet, f.handler.Dossier)
	var d releases.ReleaseDossier
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &d) != nil || d.Release == nil {
		t.Fatalf("dossier %d %s", w.Code, w.Body.String())
	}
	if d.Release.Status != releases.StatusPublished || len(d.Release.VerificationEvidence) != 0 || !d.Health.PublicationVerified || d.Health.Status != "healthy" || len(d.Health.Alerts) != 0 {
		t.Errorf("publication changed: release=%s evidence=%d health=%s verified=%t", d.Release.Status, len(d.Release.VerificationEvidence), d.Health.Status, d.Health.PublicationVerified)
	}
}

func TestCloudReconciliationRequiresAuthorizedBoundTarget(t *testing.T) {
	fixture := prepareCloudReconciliation(t, false)
	h := fixture.handler
	h.WithExecutionAuthorization(func(context.Context) error { return context.Canceled })
	for _, endpoint := range []http.HandlerFunc{h.Verify, h.Reconcile} {
		if w := checkReleaseRoute(http.MethodPost, endpoint); w.Code != http.StatusUnauthorized {
			t.Fatalf("missing authority returned %d", w.Code)
		}
	}
	h.WithExecutionAuthorization(func(context.Context) error { return nil })
	fixture.orch.cloudClient = nil
	if w := checkReleaseRoute(http.MethodPost, h.Reconcile); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("missing service health owner returned %d", w.Code)
	}
	h.WithIdentityRepository(&candidateIdentityFake{})
	for _, endpoint := range []http.HandlerFunc{h.Verify, h.Reconcile} {
		if w := checkReleaseRoute(http.MethodPost, endpoint); w.Code != http.StatusPreconditionFailed {
			t.Fatalf("missing destination returned %d", w.Code)
		}
	}
	if fixture.owner.downloads != 0 || len(fixture.owner.requests) != 0 {
		t.Fatal("blocked verification reached a provider")
	}
	h.WithIdentityRepository(fixture.repo)
	fixture.assertPublished(t)
}
