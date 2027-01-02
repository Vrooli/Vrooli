package releases

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"deployment-manager/profiles"

	"github.com/vrooli/api-core/eventbus"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
)

func TestReleaseMutationAuthorizationDistinguishesIdentityFromCapability(t *testing.T) {
	h := NewHandler(nil, nil, nil, nil, nil).WithAuthorization(func(ctx context.Context) error {
		if _, ok := identity.PrincipalFromContext(ctx); !ok {
			return errors.New("missing principal")
		}
		return errors.New("missing write capability")
	})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/profiles/profile-1/releases/start", nil)
	req = mux.SetURLVars(req, map[string]string{"id": "profile-1"})
	req = req.WithContext(identity.WithPrincipal(req.Context(), identity.Principal{Kind: identity.ActorHuman, Subject: "operator", Verified: true}))
	rec := httptest.NewRecorder()
	h.Start(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("verified principal status = %d, want forbidden", rec.Code)
	}
}

func TestReleaseMutationsFailClosedWithoutAuthorization(t *testing.T) {
	handler := NewHandler(newMockRepo(), newMockLPBSConfig(), nil, &mockOrch{}, nil)
	router := mux.NewRouter()
	router.HandleFunc("/api/v1/profiles/{id}/releases/start", handler.Start).Methods(http.MethodPost)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/profiles/p1/releases/start", bytes.NewBufferString(`{"git_commit_hash":"commit-1","release_version":"1.0.0"}`))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("unconfigured release authorization status=%d body=%s", response.Code, response.Body.String())
	}
}

type mockRepo struct {
	mu           sync.Mutex
	store        map[string]*Release
	locked       map[string]bool
	insertErr    error
	updateErr    error
	recovery     []RecoveryReceipt
	publications []PublicationReceipt
	active       []*Operation
}

func newMockRepo() *mockRepo {
	return &mockRepo{store: map[string]*Release{}, locked: map[string]bool{}}
}

func (m *mockRepo) Insert(_ context.Context, rel *Release) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.insertErr != nil {
		return m.insertErr
	}
	m.store[rel.ID] = rel
	return nil
}

func (m *mockRepo) Get(_ context.Context, id string) (*Release, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rel, ok := m.store[id]
	if !ok {
		return nil, errors.New("not found")
	}
	return rel, nil
}

func (m *mockRepo) GetByIdempotencyKey(_ context.Context, profileID, key string) (*Release, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, rel := range m.store {
		if rel.ProfileID == profileID && rel.IdempotencyKey == key {
			return rel, nil
		}
	}
	return nil, nil
}

func (m *mockRepo) InsertWithOperation(ctx context.Context, rel *Release, _ *Operation) error {
	return m.Insert(ctx, rel)
}
func (m *mockRepo) GetOperation(_ context.Context, _ string) (*Operation, error) {
	return nil, errors.New("not found")
}
func (m *mockRepo) ListActiveOperations(_ context.Context) ([]*Operation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]*Operation(nil), m.active...), nil
}
func (m *mockRepo) UpdateOperation(_ context.Context, id, status, stage, errMsg string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, operation := range m.active {
		if operation != nil && operation.ID == id {
			operation.Status = status
			operation.ActiveStage = stage
			operation.Error = errMsg
		}
	}
	return nil
}

func (m *mockRepo) ListByProfile(_ context.Context, profileID string, _ int) ([]*Release, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*Release
	for _, r := range m.store {
		if r.ProfileID == profileID {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *mockRepo) UpdateStatus(_ context.Context, id, status string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.updateErr != nil {
		return m.updateErr
	}
	if rel, ok := m.store[id]; ok {
		rel.Status = status
	}
	return nil
}

func (m *mockRepo) SetDeploymentID(_ context.Context, id, deploymentID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rel, ok := m.store[id]; ok {
		rel.DeploymentID = deploymentID
	}
	return nil
}

func (m *mockRepo) SetVerificationEvidence(_ context.Context, id string, items []VerificationItem) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rel, ok := m.store[id]; ok {
		rel.VerificationEvidence = items
	}
	return nil
}

func (m *mockRepo) MarkPlatformPublished(_ context.Context, id, platform string, artifactID int64) error {
	return nil
}

func (m *mockRepo) MarkPlatformStatus(_ context.Context, id, platform, status, errMsg string) error {
	return nil
}

func (m *mockRepo) MarkSuperseded(_ context.Context, profileID, channel, exceptID string) error {
	return nil
}

func (m *mockRepo) AcquireProfileLock(_ context.Context, profileID string) (bool, func(), error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.locked[profileID] {
		return false, func() {}, nil
	}
	m.locked[profileID] = true
	return true, func() {
		m.mu.Lock()
		delete(m.locked, profileID)
		m.mu.Unlock()
	}, nil
}

func (m *mockRepo) RecordReadinessWaiver(_ context.Context, profileID, commit, reason, actor string) error {
	if profileID == "" || commit == "" || reason == "" || actor == "" {
		return errors.New("waiver fields required")
	}
	return nil
}

func (m *mockRepo) GetLatestReadiness(_ context.Context, _ string) (*ReadinessRecord, error) {
	return &ReadinessRecord{}, nil
}

func (m *mockRepo) RecordRecoveryReceipt(_ context.Context, receipt RecoveryReceipt) error {
	m.recovery = append(m.recovery, receipt)
	return nil
}

func (m *mockRepo) ListRecoveryReceipts(_ context.Context, _ string) ([]RecoveryReceipt, error) {
	return append([]RecoveryReceipt(nil), m.recovery...), nil
}

func (m *mockRepo) ListPublicationReceipts(_ context.Context, _ string) ([]PublicationReceipt, error) {
	return append([]PublicationReceipt(nil), m.publications...), nil
}

func (m *mockRepo) RecordPublicationReceipt(_ context.Context, _ string, receipt PublicationReceipt) error {
	m.publications = append(m.publications, receipt)
	return nil
}

type mockLPBSConfig struct {
	mu      sync.Mutex
	configs map[string]*profiles.LPBSReleaseConfig
	err     error
}

type alertPublisherFake struct {
	events []eventbus.DomainEvent
	err    error
}

func (p *alertPublisherFake) PublishDomainEvent(_ context.Context, event eventbus.DomainEvent) error {
	p.events = append(p.events, event)
	return p.err
}

type signingExpiryFake struct {
	expiresAt time.Time
}

func (s signingExpiryFake) LookupSigningExpiry(context.Context, string, string) (*SigningExpiry, error) {
	return &SigningExpiry{ExpiresAt: s.expiresAt}, nil
}

func newMockLPBSConfig() *mockLPBSConfig {
	return &mockLPBSConfig{configs: map[string]*profiles.LPBSReleaseConfig{}}
}

func (m *mockLPBSConfig) Get(_ context.Context, profileID string) (*profiles.LPBSReleaseConfig, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	return m.configs[profileID], nil
}

func (m *mockLPBSConfig) Upsert(_ context.Context, cfg *profiles.LPBSReleaseConfig) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.configs[cfg.ProfileID] = cfg
	return nil
}

func (m *mockLPBSConfig) Delete(_ context.Context, profileID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.configs, profileID)
	return nil
}

func TestCompatibilityReadRoutesFailClosedWithoutReadAuthorization(t *testing.T) {
	repo := newMockRepo()
	repo.store["release-read"] = &Release{ID: "release-read", Status: StatusPublished}
	handler := NewHandler(repo, nil, nil, nil, nil)
	request := mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/api/v1/releases/release-read/health", nil), map[string]string{"release_id": "release-read"})
	response := httptest.NewRecorder()
	handler.Health(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("health status=%d body=%s, want unauthorized", response.Code, response.Body.String())
	}
}

type mockOrch struct {
	called    int
	lastReq   DeployRequest
	result    *DeployResult
	err       error
	returnNil bool
}

func (m *mockOrch) RunDeploy(_ context.Context, req DeployRequest) (*DeployResult, error) {
	m.called++
	m.lastReq = req
	if m.err != nil {
		return nil, m.err
	}
	if m.returnNil {
		return nil, nil
	}
	if m.result != nil {
		return m.result, nil
	}
	return &DeployResult{Status: "complete"}, nil
}

type mockVerifier struct {
	outcomes  map[string]*VerifyOutcome
	err       error
	returnNil bool
	requests  []*VerifyCall
}

func (m *mockVerifier) Verify(_ context.Context, req *VerifyCall) (*VerifyOutcome, error) {
	m.requests = append(m.requests, req)
	if m.err != nil {
		return nil, m.err
	}
	if m.returnNil {
		return nil, nil
	}
	key := req.Platform + ":" + req.ExpectedVersion
	if v, ok := m.outcomes[key]; ok {
		return v, nil
	}
	return &VerifyOutcome{
		Match: true, SHA512Match: true, Platform: req.Platform, Channel: req.Channel,
		ExpectedVersion: req.ExpectedVersion, ObservedVersion: req.ExpectedVersion,
	}, nil
}

func newServer(repo Repository, cfg profiles.LPBSReleaseConfigRepository, ver LPBSVerifier, orch Orchestrator) http.Handler {
	h := NewHandler(repo, cfg, ver, orch, nil).WithAuthorization(func(context.Context) error { return nil }).WithReadAuthorization(func(context.Context) error { return nil })
	r := mux.NewRouter()
	r.HandleFunc("/api/v1/profiles/{id}/releases", h.ListByProfile).Methods("GET")
	r.HandleFunc("/api/v1/profiles/{id}/releases/start", h.Start).Methods("POST")
	r.HandleFunc("/api/v1/releases/{release_id}", h.Get).Methods("GET")
	r.HandleFunc("/api/v1/releases/{release_id}/verify", h.Verify).Methods("POST")
	r.HandleFunc("/api/v1/releases/{release_id}/reconcile", h.Reconcile).Methods("POST")
	return r
}

// Compile-time check that mockRepo satisfies Repository.
var _ Repository = (*mockRepo)(nil)
