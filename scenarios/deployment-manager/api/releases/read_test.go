package releases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
)

func TestHealthEndpointUsesPublicationAndRecoveryLedgers(t *testing.T) {
	repo := newMockRepo()
	created := time.Now().UTC().Add(-2 * time.Minute)
	repo.store["release-health"] = &Release{
		ID: "release-health", Status: StatusPublished, CreatedAt: created,
		PublishedAt:          timePtr(created.Add(time.Minute)),
		Platforms:            []ReleasePlatform{{Platform: "linux", Status: PlatformStatusPublished}},
		VerificationEvidence: []VerificationItem{{Platform: "linux", Match: true, SHA512Match: true, CheckedAt: created.Add(time.Minute)}},
	}
	repo.publications = []PublicationReceipt{{CandidateID: "candidate-1", DestinationRevisionID: "destination-1", TargetID: "linux", ArtifactDigest: "sha512:artifact", DestinationObject: "lpbs://stable/linux/1", Producer: "lpbs", ExternalReceipt: "publish-1", Outcome: ReceiptVerified, ObservedAt: created.Add(time.Minute)}}
	handler := NewHandler(repo, newMockLPBSConfig(), nil, nil, nil).WithReadAuthorization(func(context.Context) error { return nil })
	req := mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/api/v1/releases/release-health/health", nil), map[string]string{"release_id": "release-health"})
	response := httptest.NewRecorder()
	handler.Health(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("health status=%d body=%s", response.Code, response.Body.String())
	}
	var health ReleaseHealth
	if err := json.NewDecoder(response.Body).Decode(&health); err != nil {
		t.Fatal(err)
	}
	if health.Status != "healthy" || !health.PublicationVerified {
		t.Fatalf("health=%+v", health)
	}
}

type cloudStepReadRepoFake struct {
	Repository
	operation *Operation
	step      *CloudStep
}

func (f cloudStepReadRepoFake) GetOperation(context.Context, string) (*Operation, error) {
	return f.operation, nil
}
func (f cloudStepReadRepoFake) GetCloudStep(context.Context, string) (*CloudStep, error) {
	return f.step, nil
}
func (f cloudStepReadRepoFake) RecordCloudStep(context.Context, CloudStep) error { return nil }

func TestGetOperationIncludesDurableCloudStep(t *testing.T) {
	step := &CloudStep{OperationID: "op-1", RequestKey: "dm-cloud:op-1", RequestDigest: "sha256:request", State: "operation_admitted", DeploymentID: "dep-1", OwnerOperationID: "s2c-op-1", ManagedDNSState: "pending", ManagedDNSReason: "awaiting owner receipt", ManagedDNSEvidenceSHA256: "sha256:standing"}
	repo := cloudStepReadRepoFake{Repository: newMockRepo(), operation: &Operation{ID: "op-1", ReleaseID: "rel-1", Status: OperationRunning}, step: step}
	if _, ok := interface{}(repo).(CloudStepRepository); !ok {
		t.Fatal("read repo does not satisfy cloud-step repository")
	}
	handler := NewHandler(repo, nil, nil, nil, nil).WithReadAuthorization(func(context.Context) error { return nil })
	req := mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/api/v1/release-operations/op-1", nil), map[string]string{"operation_id": "op-1"})
	response := httptest.NewRecorder()
	handler.GetOperation(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	var got Operation
	body := append([]byte(nil), response.Body.Bytes()...)
	if err := json.NewDecoder(response.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.CloudStep == nil || got.CloudStep.RequestKey != step.RequestKey || got.CloudStep.OwnerOperationID != step.OwnerOperationID || got.CloudStep.ManagedDNSState != "pending" || got.CloudStep.ManagedDNSReason != "awaiting owner receipt" || got.CloudStep.ManagedDNSEvidenceSHA256 != "sha256:standing" {
		t.Fatalf("cloud step read-back = %#v body=%s", got.CloudStep, string(body))
	}
}

func TestGetOperationIncludesRecoveryHandoffForDecisionRequired(t *testing.T) {
	// The cloud UI exercises this same HTTP response. Rebuild the projected
	// fields from the private request and durable step before comparing them.
	data, err := os.ReadFile("testdata/cloud_recovery_operation.json")
	if err != nil {
		t.Fatal(err)
	}
	op := &Operation{}
	if err := json.Unmarshal(data, op); err != nil {
		t.Fatal(err)
	}
	step := op.CloudStep
	op.CloudStep, op.CloudRecoveryHandoff, op.CloudExistingDeploymentID = nil, nil, ""
	op.RequestSnapshot = json.RawMessage(`{"cloud_existing_deployment_id":"dep-handoff"}`)
	repo := cloudStepReadRepoFake{Repository: newMockRepo(), operation: op, step: step}
	handler := NewHandler(repo, nil, nil, nil, nil).WithReadAuthorization(func(context.Context) error { return nil })
	req := mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/api/v1/release-operations/op-handoff", nil), map[string]string{"operation_id": op.ID})
	response := httptest.NewRecorder()
	handler.GetOperation(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	var got Operation
	if err := json.NewDecoder(response.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.CloudRecoveryHandoff == nil || got.CloudRecoveryHandoff.OperationID != op.ID || got.CloudRecoveryHandoff.State != "awaiting_human_decision" || got.CloudRecoveryHandoff.LastGoodReleaseDigest == "" || got.CloudRecoveryHandoff.Available {
		t.Fatalf("recovery handoff = %+v", got.CloudRecoveryHandoff)
	}
	var expected Operation
	if err := json.Unmarshal(data, &expected); err != nil {
		t.Fatal(err)
	}
	if got.CloudExistingDeploymentID != "dep-handoff" || !reflect.DeepEqual(got.CloudRecoveryHandoff, expected.CloudRecoveryHandoff) {
		t.Fatalf("cloud UI readback differs from the handler: %+v", got.CloudRecoveryHandoff)
	}
}

type operationIndexRepoFake struct {
	*mockRepo
	page       OperationIndexPage
	profileID  string
	pageToken  string
	pageSize   int
	listCalled bool
}

func (f *operationIndexRepoFake) ListOperationIDsByProfile(_ context.Context, profileID, token string, pageSize int) (OperationIndexPage, error) {
	f.listCalled = true
	f.profileID, f.pageToken, f.pageSize = profileID, token, pageSize
	return f.page, nil
}

func TestListOperationsByProfileRequiresReadAuthorizationAndPassesProfileScope(t *testing.T) {
	repo := &operationIndexRepoFake{mockRepo: newMockRepo(), page: OperationIndexPage{OperationIDs: []string{"op-1"}, NextPageToken: "opaque"}}
	var visibleProfileID string
	handler := NewHandler(repo, nil, nil, nil, nil).
		WithReadAuthorization(func(context.Context) error { return nil }).
		WithOperationProfileVisibility(func(_ context.Context, profileID string) (bool, error) {
			visibleProfileID = profileID
			return profileID == "profile-a", nil
		})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/profiles/profile-a/release-operations?page_size=10&page_token=cursor", nil)
	req = mux.SetURLVars(req, map[string]string{"profile_id": "profile-a"})
	response := httptest.NewRecorder()
	handler.ListOperationsByProfile(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	var page OperationIndexPage
	if err := json.NewDecoder(response.Body).Decode(&page); err != nil {
		t.Fatal(err)
	}
	if !repo.listCalled || visibleProfileID != "profile-a" || repo.profileID != "profile-a" || repo.pageToken != "cursor" || repo.pageSize != 10 {
		t.Fatalf("repository call = %+v", repo)
	}
	if len(page.OperationIDs) != 1 || page.OperationIDs[0] != "op-1" || page.NextPageToken != "opaque" {
		t.Fatalf("page = %+v", page)
	}
}

func TestListOperationsByProfileFailsClosedWithoutReadAuthorization(t *testing.T) {
	repo := &operationIndexRepoFake{mockRepo: newMockRepo()}
	handler := NewHandler(repo, nil, nil, nil, nil)
	req := mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/api/v1/profiles/profile-a/release-operations", nil), map[string]string{"profile_id": "profile-a"})
	response := httptest.NewRecorder()
	handler.ListOperationsByProfile(response, req)
	if response.Code != http.StatusUnauthorized || repo.listCalled {
		t.Fatalf("status=%d called=%v body=%s", response.Code, repo.listCalled, response.Body.String())
	}
}

func TestListOperationsByProfileFailsClosedWithoutProfileVisibility(t *testing.T) {
	repo := &operationIndexRepoFake{mockRepo: newMockRepo()}
	handler := NewHandler(repo, nil, nil, nil, nil).WithReadAuthorization(func(context.Context) error { return nil })
	req := mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/api/v1/profiles/profile-a/release-operations", nil), map[string]string{"profile_id": "profile-a"})
	response := httptest.NewRecorder()
	handler.ListOperationsByProfile(response, req)
	if response.Code != http.StatusServiceUnavailable || repo.listCalled {
		t.Fatalf("status=%d called=%v body=%s", response.Code, repo.listCalled, response.Body.String())
	}
}

type recoveryControlsFake struct {
	controls []string
}

func (recoveryControlsFake) Recover(context.Context, *RecoveryRequest, string, string) (*RecoveryReceipt, error) {
	return nil, errors.New("recovery is not used by this projection test")
}

func (f recoveryControlsFake) RecoveryControls(context.Context, string) ([]string, error) {
	return append([]string(nil), f.controls...), nil
}

func TestHealthProjectionUsesOwnerRecoveryControls(t *testing.T) {
	repo := newMockRepo()
	repo.store["release-controls"] = &Release{ID: "release-controls", DestinationRevisionID: "destination-lpbs"}
	handler := NewHandler(repo, nil, nil, nil, nil).WithReadAuthorization(func(context.Context) error { return nil }).WithRecoveryExecutor(recoveryControlsFake{controls: []string{"halt", "withdraw", "rollback", "forward_repair"}})
	req := mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/api/v1/releases/release-controls/health", nil), map[string]string{"release_id": "release-controls"})
	response := httptest.NewRecorder()
	handler.Health(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("health status=%d body=%s", response.Code, response.Body.String())
	}
	var health ReleaseHealth
	if err := json.NewDecoder(response.Body).Decode(&health); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(health.SupportedControls, []string{"halt", "withdraw", "rollback", "forward_repair"}) || !reflect.DeepEqual(health.UnsupportedControls, []string{"cohort_rollout"}) {
		t.Fatalf("recovery controls = supported=%v unsupported=%v", health.SupportedControls, health.UnsupportedControls)
	}
}

type ownerObservationFake struct{ bundle string }

func (ownerObservationFake) RunDeploy(context.Context, DeployRequest) (*DeployResult, error) {
	return nil, errors.New("deployment is not used by this reconciliation test")
}

func (f ownerObservationFake) ObserveRelease(context.Context, *Release) (*OwnerObservation, error) {
	return &OwnerObservation{
		DeploymentID:          "dep-human",
		TargetID:              "cloud:dep-human",
		ExpectedReleaseDigest: f.bundle,
		ObservedReleaseDigest: f.bundle,
		Healthy:               true,
		ObservedAt:            time.Now().UTC(),
	}, nil
}

func TestReconcileRoutesCloudOwnerObservation(t *testing.T) {
	for _, tc := range []struct {
		bundle string
		status int
	}{
		{"sha256:" + strings.Repeat("b", 64), http.StatusOK},
		{"sha256:current-bundle", http.StatusPreconditionFailed},
	} {
		repo, _, _ := validCloudRecoveryReconcileFixture(t)
		bindRecoveryPublication(t, repo, "landing-page-business-suite", "lpbs.example", tc.bundle)
		release := repo.store[repo.operation.ReleaseID]
		release.Status = StatusAmbiguous
		identity := &identityRepoFake{destination: &DestinationRevisionRecord{ID: release.DestinationRevisionID, Revision: DestinationRevision{Kind: "cloud", DestinationID: release.DeploymentID, Channel: release.Channel}}}
		handler := NewHandler(repo, nil, nil, ownerObservationFake{bundle: tc.bundle}, nil).WithAuthorization(func(context.Context) error { return nil }).WithIdentityRepository(identity)
		req := mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/reconcile", nil), map[string]string{"release_id": release.ID})
		response := httptest.NewRecorder()
		handler.Reconcile(response, req)
		if response.Code != tc.status {
			t.Fatalf("reconcile status=%d want=%d body=%s", response.Code, tc.status, response.Body.String())
		}
		got, err := repo.Get(context.Background(), release.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != StatusAmbiguous || len(got.VerificationEvidence) != 0 {
			t.Fatalf("cloud reconciliation standing = %#v", got)
		}
	}

}

func TestDossierMakesMissingIdentityProofExplicit(t *testing.T) {
	repo := newMockRepo()
	repo.store["release-dossier"] = &Release{
		ID: "release-dossier", Status: StatusPublished, CreatedAt: time.Now().UTC(),
	}
	handler := NewHandler(repo, newMockLPBSConfig(), nil, nil, nil).WithReadAuthorization(func(context.Context) error { return nil })
	req := mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/api/v1/releases/release-dossier/dossier", nil), map[string]string{"release_id": "release-dossier"})
	response := httptest.NewRecorder()
	handler.Dossier(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("dossier status=%d body=%s", response.Code, response.Body.String())
	}
	var dossier ReleaseDossier
	if err := json.NewDecoder(response.Body).Decode(&dossier); err != nil {
		t.Fatal(err)
	}
	if len(dossier.MissingProof) != 4 || dossier.MissingProof[0] != "identity_repository" {
		t.Fatalf("missing proof=%v", dossier.MissingProof)
	}
}

func TestHealthEndpointPublishesCanonicalAlertsWithoutChangingHealthResponse(t *testing.T) {
	repo := newMockRepo()
	repo.store["release-alert"] = &Release{
		ID: "release-alert", Status: StatusFailed, CreatedAt: time.Now().UTC(),
	}
	publisher := &alertPublisherFake{}
	handler := NewHandler(repo, newMockLPBSConfig(), nil, nil, nil).WithReadAuthorization(func(context.Context) error { return nil }).WithAlertPublisher(publisher)
	req := mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/api/v1/releases/release-alert/health", nil), map[string]string{"release_id": "release-alert"})
	response := httptest.NewRecorder()
	handler.Health(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("health status=%d body=%s", response.Code, response.Body.String())
	}
	if len(publisher.events) != 1 {
		t.Fatalf("published events=%d, want 1", len(publisher.events))
	}
	event := publisher.events[0]
	if event.EventType != "deployment-manager.release.alert.v1" || event.Source != "deployment-manager" {
		t.Fatalf("event identity=%+v", event)
	}
	if event.Payload["check_id"] != "failed_verification" || event.Payload["release_id"] != "release-alert" {
		t.Fatalf("event payload=%+v", event.Payload)
	}
	if event.Payload["message"] != "Release verification or publication failed. Next action: Inspect the failed stage and use an exact owner recovery action." {
		t.Fatalf("event message=%q", event.Payload["message"])
	}
}

func TestHealthEndpointDoesNotFailWhenAlertPublicationFails(t *testing.T) {
	repo := newMockRepo()
	repo.store["release-alert-error"] = &Release{
		ID: "release-alert-error", Status: StatusFailed, CreatedAt: time.Now().UTC(),
	}
	publisher := &alertPublisherFake{err: errors.New("events unavailable")}
	handler := NewHandler(repo, newMockLPBSConfig(), nil, nil, nil).WithReadAuthorization(func(context.Context) error { return nil }).WithAlertPublisher(publisher)
	req := mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/api/v1/releases/release-alert-error/health", nil), map[string]string{"release_id": "release-alert-error"})
	response := httptest.NewRecorder()
	handler.Health(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("health status=%d body=%s", response.Code, response.Body.String())
	}
}

func TestHealthEndpointAlertsOnSigningExpiry(t *testing.T) {
	repo := newMockRepo()
	created := time.Now().UTC().Add(-2 * time.Minute)
	repo.store["release-signing-expiry"] = &Release{
		ID: "release-signing-expiry", ProfileID: "profile-1", Status: StatusPublished, CreatedAt: created,
		PublishedAt: timePtr(created.Add(time.Minute)),
		Platforms:   []ReleasePlatform{{Platform: "windows-x64", Status: PlatformStatusPublished}},
		VerificationEvidence: []VerificationItem{{
			Platform: "windows-x64", Match: true, SHA512Match: true, CheckedAt: created.Add(time.Minute),
		}},
	}
	repo.publications = []PublicationReceipt{{CandidateID: "candidate-1", DestinationRevisionID: "destination-1", TargetID: "windows-x64", ArtifactDigest: "sha512:artifact", DestinationObject: "lpbs://stable/windows-x64/1", Producer: "lpbs", ExternalReceipt: "publish-1", Outcome: ReceiptVerified, ObservedAt: created.Add(time.Minute)}}
	handler := NewHandler(repo, newMockLPBSConfig(), nil, nil, nil).WithReadAuthorization(func(context.Context) error { return nil }).WithSigningExpiryLookup(signingExpiryFake{expiresAt: time.Now().UTC().Add(5 * 24 * time.Hour)})
	req := mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/api/v1/releases/release-signing-expiry/health", nil), map[string]string{"release_id": "release-signing-expiry"})
	response := httptest.NewRecorder()
	handler.Health(response, req)
	if response.Code != http.StatusOK {
		t.Fatalf("health status=%d body=%s", response.Code, response.Body.String())
	}
	var health ReleaseHealth
	if err := json.NewDecoder(response.Body).Decode(&health); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, alert := range health.Alerts {
		if alert.Code == "signing_expiry" && alert.Target == "windows-x64" && alert.Severity == "critical" {
			found = true
		}
	}
	if !found {
		t.Fatalf("signing expiry alert missing: %+v", health.Alerts)
	}
}

func TestListByProfileEmpty(t *testing.T) {
	repo := newMockRepo()
	cfg := newMockLPBSConfig()
	srv := httptest.NewServer(newServer(repo, cfg, nil, nil))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/api/v1/profiles/p1/releases")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	defer resp.Body.Close()
	var raw struct {
		Releases []*Release `json:"releases"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil || raw.Releases == nil || len(raw.Releases) != 0 {
		t.Fatalf("expected a present empty array, got %#v, %v", raw.Releases, err)
	}
}
