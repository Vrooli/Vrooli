package releases

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"deployment-manager/profiles"

	"github.com/gorilla/mux"
)

func TestStartRefusesNilOrchestratorResultAsAmbiguous(t *testing.T) {
	repo := newMockRepo()
	orch := &mockOrch{returnNil: true}
	handler := NewHandler(repo, newMockLPBSConfig(), nil, orch, nil).WithAuthorization(func(context.Context) error { return nil })
	router := mux.NewRouter()
	router.HandleFunc("/api/v1/profiles/{id}/releases/start", handler.Start).Methods(http.MethodPost)

	request := httptest.NewRequest(http.MethodPost, "/api/v1/profiles/p1/releases/start", bytes.NewBufferString(`{"git_commit_hash":"deadbeef","release_version":"1.0.0","platforms":["linux-x64"]}`))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d body=%s, want service unavailable", response.Code, response.Body.String())
	}
	for _, release := range repo.store {
		if release.Status != StatusAmbiguous {
			t.Fatalf("release status=%q, want ambiguous", release.Status)
		}
		return
	}
	t.Fatal("release was not persisted")
}

func TestStartRequiresExactApprovedReadinessIdentity(t *testing.T) {
	tests := []struct {
		name       string
		approval   *ReadinessApproval
		wantStatus int
		wantCalls  int
	}{
		{name: "artifact mismatch", approval: &ReadinessApproval{Key: "rr-1", ProfileID: "p1", CandidateCommit: "abc", ArtifactDigest: "sha256:other", Targets: []string{"linux-x64"}, Channel: "stable", Status: "approved", ApprovedAt: timePointer(time.Now())}, wantStatus: http.StatusPreconditionFailed},
		{name: "exact approved identity", approval: &ReadinessApproval{Key: "rr-1", ProfileID: "p1", CandidateCommit: "abc", ArtifactDigest: "sha256:candidate", Targets: []string{"linux-x64"}, Channel: "stable", Status: "approved", ApprovedAt: timePointer(time.Now())}, wantStatus: http.StatusOK, wantCalls: 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo, cfg, orch := newMockRepo(), newMockLPBSConfig(), &mockOrch{}
			handler := NewHandler(repo, cfg, nil, orch, nil).WithAuthorization(func(context.Context) error { return nil }).WithReadinessLookup(func(context.Context, string) (*ReadinessApproval, error) { return tc.approval, nil })
			router := mux.NewRouter()
			router.HandleFunc("/api/v1/profiles/{id}/releases/start", handler.Start).Methods(http.MethodPost)
			body := bytes.NewBufferString(`{"git_commit_hash":"abc","artifact_digest":"sha256:candidate","candidate_id":"candidate-1","destination_revision_id":"destination-1","authorization_epoch":1,"readiness_review_key":"rr-1","release_version":"1.0.0","channel":"stable","platforms":["linux-x64"]}`)
			request := httptest.NewRequest(http.MethodPost, "/api/v1/profiles/p1/releases/start", body)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != tc.wantStatus || orch.called != tc.wantCalls {
				t.Fatalf("status=%d calls=%d body=%s", response.Code, orch.called, response.Body.String())
			}
		})
	}
}

func timePointer(value time.Time) *time.Time { return &value }

func TestStartRequiresCommitAndVersion(t *testing.T) {
	repo := newMockRepo()
	cfg := newMockLPBSConfig()
	srv := httptest.NewServer(newServer(repo, cfg, nil, &mockOrch{}))
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/api/v1/profiles/p1/releases/start", "application/json", bytes.NewReader([]byte(`{}`)))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", resp.StatusCode)
	}
}

func TestStartHappyPath(t *testing.T) {
	repo := newMockRepo()
	cfg := newMockLPBSConfig()
	_ = cfg.Upsert(context.Background(), &profiles.LPBSReleaseConfig{ProfileID: "p1", LPBSAppKey: "myapp", DefaultChannel: "stable"})
	orch := &mockOrch{}
	srv := httptest.NewServer(newServer(repo, cfg, nil, orch))
	defer srv.Close()

	body := `{"git_commit_hash":"deadbeef","release_version":"1.0.0","platforms":["linux-x64"]}`
	resp, err := http.Post(srv.URL+"/api/v1/profiles/p1/releases/start", "application/json", bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	if orch.called != 1 {
		t.Errorf("expected orch called once, got %d", orch.called)
	}
	if orch.lastReq.Channel != "stable" {
		t.Errorf("expected channel=stable from default, got %q", orch.lastReq.Channel)
	}
	if orch.lastReq.GitCommitHash != "deadbeef" {
		t.Errorf("expected commit=deadbeef, got %q", orch.lastReq.GitCommitHash)
	}
	// Release inserted
	if len(repo.store) != 1 {
		t.Errorf("expected 1 release in store, got %d", len(repo.store))
	}
}

func TestStartFailsClosedWhenReleaseConfigurationCannotBeRead(t *testing.T) {
	repo := newMockRepo()
	cfg := &mockLPBSConfig{configs: map[string]*profiles.LPBSReleaseConfig{}, err: errors.New("database unavailable")}
	orch := &mockOrch{}
	srv := httptest.NewServer(newServer(repo, cfg, nil, orch))
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/api/v1/profiles/p1/releases/start", "application/json", bytes.NewReader([]byte(`{"git_commit_hash":"deadbeef","release_version":"1.0.0"}`)))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	if resp.StatusCode != http.StatusServiceUnavailable || orch.called != 0 || len(repo.store) != 0 {
		t.Fatalf("configuration failure status=%d orch_calls=%d releases=%d", resp.StatusCode, orch.called, len(repo.store))
	}
}

func TestStartPersistsVerifiedActorInsteadOfRequestLabel(t *testing.T) {
	repo := newMockRepo()
	cfg := newMockLPBSConfig()
	handler := NewHandler(repo, cfg, nil, &mockOrch{}, nil).WithAuthorization(func(context.Context) error { return nil }).WithActorResolver(func(context.Context) (string, error) {
		return "verified-reviewer", nil
	})
	router := mux.NewRouter()
	router.HandleFunc("/api/v1/profiles/{id}/releases/start", handler.Start).Methods(http.MethodPost)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/profiles/p1/releases/start", bytes.NewBufferString(`{"git_commit_hash":"deadbeef","release_version":"1.0.0","released_by":"forged-request-label"}`))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	for _, release := range repo.store {
		if release.ReleasedBy != "verified-reviewer" {
			t.Fatalf("released_by=%q, want verified-reviewer", release.ReleasedBy)
		}
		return
	}
	t.Fatal("release was not persisted")
}

func TestStartIdempotencyReplaysExistingRelease(t *testing.T) {
	repo := newMockRepo()
	cfg := newMockLPBSConfig()
	orch := &mockOrch{}
	handler := NewHandler(repo, cfg, nil, orch, nil).WithAuthorization(func(context.Context) error { return nil })
	router := mux.NewRouter()
	router.HandleFunc("/api/v1/profiles/{id}/releases/start", handler.Start).Methods(http.MethodPost)
	body := []byte(`{"git_commit_hash":"deadbeef","release_version":"1.0.0","platforms":["linux-x64"],"idempotency_key":"release-request-1"}`)
	for attempt := 0; attempt < 2; attempt++ {
		request := httptest.NewRequest(http.MethodPost, "/api/v1/profiles/p1/releases/start", bytes.NewReader(body))
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("attempt %d: status=%d body=%s", attempt, response.Code, response.Body.String())
		}
	}
	if orch.called != 1 {
		t.Fatalf("expected one orchestration for two identical requests, got %d", orch.called)
	}
}

func TestStartLockContentionReturns409(t *testing.T) {
	repo := newMockRepo()
	repo.locked["p1"] = true // pre-acquired by something else
	cfg := newMockLPBSConfig()
	srv := httptest.NewServer(newServer(repo, cfg, nil, &mockOrch{}))
	defer srv.Close()

	body := `{"git_commit_hash":"d","release_version":"1.0.0"}`
	resp, err := http.Post(srv.URL+"/api/v1/profiles/p1/releases/start", "application/json", bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409, got %d", resp.StatusCode)
	}
	var raw map[string]interface{}
	_ = json.NewDecoder(resp.Body).Decode(&raw)
	if raw["error"] != "release_in_flight" {
		t.Errorf("expected release_in_flight error, got %v", raw)
	}
}

func TestDurableStartBlocksProfileWithActiveOperation(t *testing.T) {
	repo := newMockRepo()
	repo.active = []*Operation{{ID: "op-1", ReleaseID: "release-1", ProfileID: "p1", Status: OperationRunning}}
	handler := NewHandler(repo, newMockLPBSConfig(), nil, &mockOrch{}, nil).WithAuthorization(func(context.Context) error { return nil }).WithDurableOperations(true)
	router := mux.NewRouter()
	router.HandleFunc("/api/v1/profiles/{id}/releases/start", handler.Start).Methods(http.MethodPost)

	request := httptest.NewRequest(http.MethodPost, "/api/v1/profiles/p1/releases/start", bytes.NewBufferString(`{"git_commit_hash":"deadbeef","release_version":"1.0.0"}`))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusConflict {
		t.Fatalf("status=%d body=%s, want conflict", response.Code, response.Body.String())
	}
	var body map[string]interface{}
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body["operation_id"] != "op-1" || body["release_id"] != "release-1" {
		t.Fatalf("active operation identity = %#v", body)
	}
	if len(repo.store) != 0 {
		t.Fatalf("blocked start inserted releases: %#v", repo.store)
	}
}

func TestResumeOperationsDoesNotRetryAmbiguousOwnerEffect(t *testing.T) {
	repo := newMockRepo()
	repo.active = []*Operation{
		{ID: "op-ambiguous", ReleaseID: "release-1", ProfileID: "p1", Status: OperationAmbiguous},
		{ID: "op-running", ReleaseID: "release-2", ProfileID: "p2", Status: OperationRunning},
		{ID: "op-corrupt", ReleaseID: "release-3", ProfileID: "p3", Status: OperationQueued, RequestSnapshot: json.RawMessage(`{"release_id":`)},
	}
	repo.store["release-2"] = &Release{ID: "release-2", Status: StatusPublishing}
	repo.store["release-3"] = &Release{ID: "release-3", Status: StatusPending}
	orch := &mockOrch{}
	handler := NewHandler(repo, newMockLPBSConfig(), nil, orch, nil).WithDurableOperations(true)
	if err := handler.ResumeOperations(context.Background()); err != nil {
		t.Fatalf("ResumeOperations() error = %v", err)
	}
	if orch.called != 0 {
		t.Fatalf("uncertain operation was retried %d time(s)", orch.called)
	}
	if repo.active[1].Status != OperationAmbiguous || repo.active[1].ActiveStage != "reconcile" {
		t.Fatalf("running operation standing = %#v, want ambiguous/reconcile", repo.active[1])
	}
	if repo.active[2].Status != OperationAmbiguous || repo.store["release-3"].Status != StatusAmbiguous {
		t.Fatalf("corrupt snapshot standing = operation=%#v release=%#v, want both ambiguous", repo.active[2], repo.store["release-3"])
	}
}

func TestStartUsesExplicitChannel(t *testing.T) {
	repo := newMockRepo()
	cfg := newMockLPBSConfig()
	_ = cfg.Upsert(context.Background(), &profiles.LPBSReleaseConfig{ProfileID: "p1", LPBSAppKey: "k", DefaultChannel: "stable"})
	orch := &mockOrch{}
	srv := httptest.NewServer(newServer(repo, cfg, nil, orch))
	defer srv.Close()

	body := `{"git_commit_hash":"d","release_version":"1.0.0","channel":"beta"}`
	resp, err := http.Post(srv.URL+"/api/v1/profiles/p1/releases/start", "application/json", bytes.NewReader([]byte(body)))
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	if orch.lastReq.Channel != "beta" {
		t.Errorf("expected channel=beta override, got %q", orch.lastReq.Channel)
	}
}

func TestNewReleaseIDIsHex32(t *testing.T) {
	id := newReleaseID()
	if len(id) != 32 {
		t.Errorf("expected 32-char hex id, got %q (len=%d)", id, len(id))
	}
	for _, ch := range id {
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f')) {
			t.Errorf("non-hex char in id: %c", ch)
		}
	}
}
