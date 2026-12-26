package releases

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"deployment-manager/profiles"

	"github.com/gorilla/mux"
)

func TestVerifyUsesDurablePublicationDigestForIdentityBoundRelease(t *testing.T) {
	repo := newMockRepo()
	_ = repo.Insert(context.Background(), &Release{
		ID: "identity-release", ProfileID: "p1", CandidateID: "candidate-1", DestinationRevisionID: "destination-1",
		Channel: "stable", ReleaseVersion: "1.0.0", Status: StatusPublished,
		Platforms: []ReleasePlatform{{Platform: "linux-x64"}},
	})
	repo.publications = []PublicationReceipt{{
		CandidateID: "candidate-1", DestinationRevisionID: "destination-1", TargetID: "linux-x64",
		ArtifactDigest: "sha512:published-bytes", DestinationObject: "lpbs://stable/linux-x64/1",
		Producer: "lpbs", ExternalReceipt: "upload-1", Outcome: ReceiptVerified, ObservedAt: time.Now().UTC(),
	}}
	cfg := newMockLPBSConfig()
	_ = cfg.Upsert(context.Background(), &profiles.LPBSReleaseConfig{ProfileID: "p1", LPBSAppKey: "myapp"})
	verifier := &mockVerifier{}
	handler := NewHandler(repo, cfg, verifier, nil, nil).WithAuthorization(func(context.Context) error { return nil })
	req := mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/api/v1/releases/identity-release/verify", nil), map[string]string{"release_id": "identity-release"})
	response := httptest.NewRecorder()
	handler.Verify(response, req)
	if response.Code != http.StatusOK || len(verifier.requests) != 1 || verifier.requests[0].ExpectedSHA512 != "published-bytes" {
		t.Fatalf("status=%d requests=%+v body=%s", response.Code, verifier.requests, response.Body.String())
	}
}

func TestVerifyMarksFailedOnMismatch(t *testing.T) {
	repo := newMockRepo()
	cfg := newMockLPBSConfig()
	_ = cfg.Upsert(context.Background(), &profiles.LPBSReleaseConfig{ProfileID: "p1", LPBSAppKey: "myapp"})
	rel := &Release{
		ID: "r1", ProfileID: "p1", Channel: "stable", ReleaseVersion: "1.0.0", Status: StatusPublished,
		Platforms: []ReleasePlatform{{Platform: "linux-x64"}, {Platform: "darwin-arm64"}},
	}
	_ = repo.Insert(context.Background(), rel)

	ver := &mockVerifier{outcomes: map[string]*VerifyOutcome{
		"linux-x64:1.0.0":    {Match: true, SHA512Match: true, ObservedVersion: "1.0.0"},
		"darwin-arm64:1.0.0": {Match: false, ObservedVersion: "0.9.9"},
	}}
	srv := httptest.NewServer(newServer(repo, cfg, ver, nil))
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/api/v1/releases/r1/verify", "application/json", nil)
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 (verify succeeds even when outcome failed), got %d", resp.StatusCode)
	}
	got, _ := repo.Get(context.Background(), "r1")
	if got.Status != StatusVerifyFailed {
		t.Errorf("expected status=verify_failed, got %q", got.Status)
	}
	if len(got.VerificationEvidence) != 2 {
		t.Errorf("expected 2 evidence items, got %d", len(got.VerificationEvidence))
	}
}

func TestVerifyRefusesSuccessWhenStatusPersistenceFails(t *testing.T) {
	repo := newMockRepo()
	repo.updateErr = errors.New("database unavailable")
	cfg := newMockLPBSConfig()
	_ = cfg.Upsert(context.Background(), &profiles.LPBSReleaseConfig{ProfileID: "p1", LPBSAppKey: "myapp"})
	_ = repo.Insert(context.Background(), &Release{ID: "r-status-error", ProfileID: "p1", Channel: "stable", ReleaseVersion: "1.0.0", Status: StatusPublished, Platforms: []ReleasePlatform{{Platform: "linux-x64"}}})
	srv := httptest.NewServer(newServer(repo, cfg, &mockVerifier{}, nil))
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/api/v1/releases/r-status-error/verify", "application/json", nil)
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected service unavailable when status persistence fails, got %d", resp.StatusCode)
	}
}

func TestVerifyMarksFailedWhenVerifierReturnsNil(t *testing.T) {
	repo := newMockRepo()
	cfg := newMockLPBSConfig()
	_ = cfg.Upsert(context.Background(), &profiles.LPBSReleaseConfig{ProfileID: "p1", LPBSAppKey: "myapp"})
	_ = repo.Insert(context.Background(), &Release{ID: "r-nil-result", ProfileID: "p1", Channel: "stable", ReleaseVersion: "1.0.0", Status: StatusPublished, Platforms: []ReleasePlatform{{Platform: "linux-x64"}}})
	ver := &mockVerifier{returnNil: true}
	srv := httptest.NewServer(newServer(repo, cfg, ver, nil))
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/api/v1/releases/r-nil-result/verify", "application/json", nil)
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status=%d, want recorded failed verification", resp.StatusCode)
	}
	got, _ := repo.Get(context.Background(), "r-nil-result")
	if got.Status != StatusVerifyFailed || len(got.VerificationEvidence) != 1 || got.VerificationEvidence[0].Error == "" {
		t.Fatalf("nil verifier result standing = %#v", got)
	}
}

func TestReconcilePreservesAmbiguousStandingWhenOwnerObservationMatches(t *testing.T) {
	repo := newMockRepo()
	_ = repo.Insert(context.Background(), &Release{
		ID: "ambiguous-release", ProfileID: "p1", Channel: "stable", ReleaseVersion: "1.0.0", Status: StatusAmbiguous,
		Platforms: []ReleasePlatform{{Platform: "linux-x64"}},
	})
	cfg := newMockLPBSConfig()
	_ = cfg.Upsert(context.Background(), &profiles.LPBSReleaseConfig{ProfileID: "p1", LPBSAppKey: "myapp"})
	srv := httptest.NewServer(newServer(repo, cfg, &mockVerifier{}, nil))
	defer srv.Close()
	resp, err := http.Post(srv.URL+"/api/v1/releases/ambiguous-release/reconcile", "application/json", nil)
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reconcile status=%d", resp.StatusCode)
	}
	got, _ := repo.Get(context.Background(), "ambiguous-release")
	if got.Status != StatusAmbiguous {
		t.Fatalf("reconcile cleared ambiguous standing: %q", got.Status)
	}
	if len(got.VerificationEvidence) != 1 || !got.VerificationEvidence[0].Match {
		t.Fatalf("reconcile evidence=%+v", got.VerificationEvidence)
	}
}

func TestVerifyReturns412WithoutAppKey(t *testing.T) {
	repo := newMockRepo()
	cfg := newMockLPBSConfig()
	_ = cfg.Upsert(context.Background(), &profiles.LPBSReleaseConfig{ProfileID: "p1"}) // missing app key
	rel := &Release{ID: "r1", ProfileID: "p1", Channel: "stable", ReleaseVersion: "1"}
	_ = repo.Insert(context.Background(), rel)

	ver := &mockVerifier{}
	srv := httptest.NewServer(newServer(repo, cfg, ver, nil))
	defer srv.Close()
	resp, err := http.Post(srv.URL+"/api/v1/releases/r1/verify", "application/json", nil)
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	if resp.StatusCode != http.StatusPreconditionFailed {
		t.Fatalf("expected 412, got %d", resp.StatusCode)
	}
}
