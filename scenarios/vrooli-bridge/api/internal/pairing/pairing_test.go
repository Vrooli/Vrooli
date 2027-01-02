package pairing_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
	db "github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/scheduletest"

	localdb "vrooli-bridge/internal/database"
	"vrooli-bridge/internal/pairing"
)

func newPairingDB(t *testing.T) (*sql.DB, *scheduletest.FakeClock) {
	t.Helper()
	clk := scheduletest.New(time.Date(2026, 6, 18, 12, 0, 0, 0, time.UTC))
	d := db.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), d,
		apidb.SchemaProviderFunc(localdb.SystemSchema),
		apidb.SchemaProviderFunc(pairing.Schema),
	))
	return d, clk
}

type testRegistrar struct {
	mu      sync.Mutex
	calls   []pairing.NodeFacts
	updates map[string][]string
	nodes   map[string]string
	nextID  int
	// onRegister runs before a node is made, to hold a redemption open.
	onRegister func()
}

func newTestRegistrar() *testRegistrar {
	return &testRegistrar{updates: map[string][]string{}, nodes: map[string]string{}}
}

func (r *testRegistrar) RegisterNodeWithCorrelation(_ context.Context, facts pairing.NodeFacts, correlation string) (string, error) {
	if r.onRegister != nil {
		r.onRegister()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if id := r.nodes[correlation]; id != "" {
		return id, nil
	}
	r.calls = append(r.calls, facts)
	r.nextID++
	id := "node-" + strconv.Itoa(r.nextID)
	r.nodes[correlation] = id
	// What the node holds, so that a later join can be seen to keep it.
	r.updates[id] = slices.Clone(facts.Scopes)
	return id, nil
}

func (r *testRegistrar) FindNodeByPairingCorrelation(_ context.Context, correlation string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if id := r.nodes[correlation]; id != "" {
		return id, nil
	}
	return "", pairing.ErrCodeNotFound
}

func (r *testRegistrar) AddNodeScopes(_ context.Context, nodeID string, scopes []string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, scope := range scopes {
		if !slices.Contains(r.updates[nodeID], scope) {
			r.updates[nodeID] = append(r.updates[nodeID], scope)
		}
	}
	return nil
}

func (r *testRegistrar) NodeName(_ context.Context, nodeID string) (string, error) {
	return "name of " + nodeID, nil
}

type pairingFixture struct {
	t    *testing.T
	ctx  context.Context
	db   *sql.DB
	clk  *scheduletest.FakeClock
	repo pairing.Repository
	reg  *testRegistrar
	svc  *pairing.Service
}

func newPairingFixture(t *testing.T, opts ...pairing.Option) *pairingFixture {
	t.Helper()
	d, clk := newPairingDB(t)
	reg := newTestRegistrar()
	repo := pairing.NewSQLiteRepository(d, clk)
	all := []pairing.Option{pairing.WithGrantValidator(func([]string) error { return nil })}
	all = append(all, opts...)
	return &pairingFixture{
		t: t, ctx: context.Background(), db: d, clk: clk, repo: repo, reg: reg,
		svc: pairing.NewService(repo, reg, clk, all...),
	}
}

func (f *pairingFixture) issueCode(name string, scopes []string, ttl time.Duration) string {
	f.t.Helper()
	issued, err := f.svc.IssueCode(f.ctx, name, scopes, ttl)
	require.NoError(f.t, err)
	require.NotEmpty(f.t, issued.Code)
	return issued.Code
}

func (f *pairingFixture) requestPairing(name string) pairing.PairingRequest {
	f.t.Helper()
	req, err := f.svc.RequestPairing(f.ctx, newPubKeyB64(f.t), pairing.NodeFacts{Name: name, OS: "linux", Arch: "amd64"})
	require.NoError(f.t, err)
	return req
}

func newPubKeyB64(t *testing.T) string {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(pub)
}

func TestRequestStatusTransitionGraphRejectsInvalidAndTerminalEdges(t *testing.T) {
	req := pairing.PairingRequest{Status: pairing.RequestPending}
	require.NoError(t, req.TransitionTo(pairing.RequestApproved))
	require.Equal(t, pairing.RequestApproved, req.Status)
	require.ErrorIs(t, req.TransitionTo(pairing.RequestRejected), pairing.ErrRequestDecided)
	require.Equal(t, pairing.RequestApproved, req.Status, "terminal decisions cannot be reversed")

	var invalid pairing.ErrInvalid
	require.ErrorAs(t, req.TransitionTo(pairing.RequestStatus("unknown")), &invalid)
	require.Equal(t, pairing.RequestApproved, req.Status)
}

func TestSQLiteRepository_DecideRequestRejectsInvalidTargetsAndUnknownStoredState(t *testing.T) {
	f := newPairingFixture(t)
	req := f.requestPairing("node")

	require.ErrorIs(t, f.repo.DecideRequest(f.ctx, req.ID, pairing.RequestPending, ""), pairing.ErrRequestDecided)
	var invalid pairing.ErrInvalid
	require.ErrorAs(t, f.repo.DecideRequest(f.ctx, req.ID, pairing.RequestStatus("unknown"), ""), &invalid)
	got, err := f.repo.GetRequest(f.ctx, req.ID)
	require.NoError(t, err)
	require.Equal(t, pairing.RequestPending, got.Status, "invalid decisions must not mutate storage")

	_, err = f.db.ExecContext(f.ctx, "UPDATE pairing_requests SET status = 'unknown' WHERE id = ?", req.ID)
	require.NoError(t, err)
	_, err = f.repo.GetRequest(f.ctx, req.ID)
	require.ErrorAs(t, err, &invalid, "unknown persisted status fails closed")
}

// [REQ:BRG-P0-002] One-touch bootstrap: an issued code redeems exactly once,
// registering the node (owner-assigned name/scopes win) and storing its key so
// the node can immediately authenticate.
func TestService_IssueAndRedeem(t *testing.T) {
	f := newPairingFixture(t)
	code := f.issueCode("mac-mini", []string{"demo:read"}, 0)
	pub := newPubKeyB64(t)

	nodeID, err := f.svc.Redeem(f.ctx, code, pub, pairing.NodeFacts{
		Name: "node-proposed", OS: "darwin", Arch: "arm64", Capabilities: []string{"scenario test*"},
	})
	require.NoError(t, err)
	require.Equal(t, "node-1", nodeID)
	require.Len(t, f.reg.calls, 1)
	require.Equal(t, "mac-mini", f.reg.calls[0].Name)
	require.Equal(t, []string{"demo:read"}, f.reg.calls[0].Scopes)

	gotPub, ok, err := f.repo.ActivePublicKey(f.ctx, nodeID)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, pub, base64.StdEncoding.EncodeToString(gotPub))
}

func TestServiceRejectsInvalidGrantsBeforePairingPersistence(t *testing.T) {
	validator := func(scopes []string) error {
		if len(scopes) > 0 && scopes[0] == "scenario status*" {
			return errors.New(`scope "scenario status*": command-named grants are not allowed`)
		}
		return nil
	}
	f := newPairingFixture(t, pairing.WithGrantValidator(validator))

	_, err := f.svc.IssueCode(f.ctx, "node", []string{"scenario status*"}, 0)
	var invalid pairing.ErrInvalid
	require.ErrorAs(t, err, &invalid)
	require.Equal(t, "scopes", invalid.Field)
	require.Contains(t, err.Error(), "scenario status*")

	req := f.requestPairing("node")
	_, _, err = f.svc.Approve(f.ctx, req.ID, true, []string{"scenario status*"})
	require.ErrorAs(t, err, &invalid)
	require.Contains(t, err.Error(), "scenario status*")
}

// [REQ:BRG-P0-002] A code is single-use: the second redeem is rejected and does
// NOT register a second node (no rogue enrolment by replay).
func TestService_RedeemTwiceRejected(t *testing.T) {
	f := newPairingFixture(t)
	code := f.issueCode("", nil, 0)
	_, err := f.svc.Redeem(f.ctx, code, newPubKeyB64(t), pairing.NodeFacts{})
	require.NoError(t, err)
	_, err = f.svc.Redeem(f.ctx, code, newPubKeyB64(t), pairing.NodeFacts{})
	require.ErrorIs(t, err, pairing.ErrCodeUsed)
	require.Len(t, f.reg.calls, 1, "the second redeem must not register a node")
}

// [REQ:BRG-P0-002] An expired code is burned by TTL: redeem after expiry fails.
func TestService_RedeemExpired(t *testing.T) {
	f := newPairingFixture(t)
	code := f.issueCode("", nil, time.Minute)
	f.clk.Advance(2 * time.Minute)
	_, err := f.svc.Redeem(f.ctx, code, newPubKeyB64(t), pairing.NodeFacts{})
	require.ErrorIs(t, err, pairing.ErrCodeExpired)
}

// [REQ:BRG-P0-002] An unknown code is rejected (a rogue node cannot guess one).
func TestService_RedeemUnknownCode(t *testing.T) {
	f := newPairingFixture(t)
	_, err := f.svc.Redeem(f.ctx, "TOTALLYNOTAREALCODE", newPubKeyB64(t), pairing.NodeFacts{})
	require.ErrorIs(t, err, pairing.ErrCodeNotFound)
}

// [REQ:BRG-P0-002] A malformed node public key is rejected before any node is
// registered.
func TestService_RedeemRejectsBadKey(t *testing.T) {
	f := newPairingFixture(t)
	code := f.issueCode("", nil, 0)
	_, err := f.svc.Redeem(f.ctx, code, "not-base64!!", pairing.NodeFacts{})
	var invalid pairing.ErrInvalid
	require.ErrorAs(t, err, &invalid)
	require.Equal(t, "node_public_key", invalid.Field)
	require.Empty(t, f.reg.calls)
}

// [REQ:BRG-P0-002] Request/approve fallback: a pending request mints a node only
// on owner approval, and storing its credential makes it active.
func TestService_RequestApprove(t *testing.T) {
	f := newPairingFixture(t)
	req := f.requestPairing("ci-box")
	require.Equal(t, pairing.RequestPending, req.Status)
	pending, err := f.svc.ListRequests(f.ctx, false)
	require.NoError(t, err)
	require.Len(t, pending, 1)

	status, nodeID, err := f.svc.Approve(f.ctx, req.ID, true, []string{"demo:read"})
	require.NoError(t, err)
	require.Equal(t, pairing.RequestApproved, status)
	require.Equal(t, "node-1", nodeID)
	_, ok, err := f.repo.ActivePublicKey(f.ctx, nodeID)
	require.NoError(t, err)
	require.True(t, ok)

	_, _, err = f.svc.Approve(f.ctx, req.ID, true, nil)
	require.ErrorIs(t, err, pairing.ErrRequestDecided)
}

// [REQ:BRG-P0-002] Rejecting a request mints no node.
func TestService_RequestReject(t *testing.T) {
	f := newPairingFixture(t)
	req := f.requestPairing("stranger")
	status, nodeID, err := f.svc.Approve(f.ctx, req.ID, false, nil)
	require.NoError(t, err)
	require.Equal(t, pairing.RequestRejected, status)
	require.Empty(t, nodeID)
	require.Empty(t, f.reg.calls)
}

// [REQ:BRG-P0-002] Revoking a credential makes it inactive: nodeauth (and the
// ActivePublicKey lookup) treat the node as having no credential.
func TestService_RevokeCredential(t *testing.T) {
	f := newPairingFixture(t)
	code := f.issueCode("", nil, 0)
	nodeID, err := f.svc.Redeem(f.ctx, code, newPubKeyB64(t), pairing.NodeFacts{})
	require.NoError(t, err)
	_, ok, _ := f.repo.ActivePublicKey(f.ctx, nodeID)
	require.True(t, ok)

	require.NoError(t, f.svc.RevokeCredential(f.ctx, nodeID))
	_, ok, err = f.repo.ActivePublicKey(f.ctx, nodeID)
	require.NoError(t, err)
	require.False(t, ok, "a revoked credential is no longer active")
	require.NoError(t, f.svc.RevokeCredential(f.ctx, nodeID))
}

// Concurrent uncorrelated redemptions of one code must converge on one node and
// one credential.
func TestService_UncorrelatedRedeemConcurrentConverges(t *testing.T) {
	f := newPairingFixture(t)
	code := f.issueCode("node-a", nil, 0)
	key := newPubKeyB64(t)

	type outcome struct {
		id  string
		err error
	}
	entered, release := make(chan struct{}), make(chan struct{})
	f.reg.onRegister = func() { close(entered); <-release }
	results := make(chan outcome, 2)
	redeem := func() {
		id, err := f.svc.Redeem(f.ctx, code, key, pairing.NodeFacts{Name: "ignored", OS: "linux", Arch: "amd64"})
		results <- outcome{id, err}
	}
	go redeem()
	<-entered
	go redeem()
	// The second caller has nothing to signal while it waits on the first.
	time.Sleep(100 * time.Millisecond)
	close(release)
	first, second := <-results, <-results
	require.NoError(t, first.err)
	require.NoError(t, second.err)
	require.Equal(t, first.id, second.id)
	require.Len(t, f.reg.calls, 1, "one code must register at most one node")

	var credentials int
	require.NoError(t, f.db.QueryRowContext(f.ctx, `SELECT COUNT(*) FROM node_credentials`).Scan(&credentials))
	require.Equal(t, 1, credentials, "the same enrollment must own exactly one credential")
	var redeemedNode string
	require.NoError(t, f.db.QueryRowContext(f.ctx, `SELECT redeemed_node_id FROM pairing_codes WHERE redeemed_node_id <> ''`).Scan(&redeemedNode))
	require.Equal(t, first.id, redeemedNode)
}

func TestService_UncorrelatedRedeemRecoversAfterCredentialWriteFailure(t *testing.T) {
	f := newPairingFixture(t)
	_, err := f.db.ExecContext(f.ctx, `CREATE TRIGGER fail_pairing_credential_insert
		BEFORE INSERT ON node_credentials
		BEGIN SELECT RAISE(ABORT, 'injected credential failure'); END`)
	require.NoError(t, err)
	code := f.issueCode("node-a", nil, 0)
	key := newPubKeyB64(t)
	facts := pairing.NodeFacts{Name: "node-a", OS: "linux", Arch: "amd64"}

	_, err = f.svc.Redeem(f.ctx, code, key, facts)
	require.Error(t, err)
	require.Len(t, f.reg.calls, 1)
	sagas, err := f.repo.ListIncompleteEnrollmentSagas(f.ctx)
	require.NoError(t, err)
	require.Len(t, sagas, 1)
	correlation := sagas[0].CorrelationID
	require.Equal(t, "node_registered", sagas[0].State)

	_, err = f.svc.Redeem(f.ctx, code, key, facts)
	require.Error(t, err)
	require.Len(t, f.reg.calls, 1)

	_, err = f.db.ExecContext(f.ctx, `DROP TRIGGER fail_pairing_credential_insert`)
	require.NoError(t, err)
	resumed, err := f.svc.ReconcileEnrollments(f.ctx)
	require.NoError(t, err)
	require.Equal(t, 1, resumed)
	saga, err := f.repo.GetEnrollmentSaga(f.ctx, correlation)
	require.NoError(t, err)
	require.Equal(t, "completed", saga.State)
	_, active, err := f.repo.ActivePublicKey(f.ctx, saga.NodeID)
	require.NoError(t, err)
	require.True(t, active)
	_, err = f.svc.Redeem(f.ctx, code, key, pairing.NodeFacts{})
	require.ErrorIs(t, err, pairing.ErrCodeUsed)
}

func TestService_RequestApprovalRecoversAfterCredentialWriteFailure(t *testing.T) {
	f := newPairingFixture(t)
	req := f.requestPairing("fresh")
	_, err := f.db.ExecContext(f.ctx, `CREATE TRIGGER fail_pairing_credential_insert
		BEFORE INSERT ON node_credentials
		BEGIN SELECT RAISE(ABORT, 'injected credential failure'); END`)
	require.NoError(t, err)
	_, _, err = f.svc.Approve(f.ctx, req.ID, true, nil)
	require.Error(t, err)
	require.Len(t, f.reg.calls, 1)
	saga, err := f.repo.GetEnrollmentSaga(f.ctx, "pairing-request:"+req.ID)
	require.NoError(t, err)
	require.Equal(t, "node_registered", saga.State)
	require.Equal(t, "node-1", saga.NodeID)
	stored, err := f.repo.GetRequest(f.ctx, req.ID)
	require.NoError(t, err)
	require.Equal(t, pairing.RequestPending, stored.Status, "a failed approval must not be reported approved")

	_, err = f.db.ExecContext(f.ctx, `DROP TRIGGER fail_pairing_credential_insert`)
	require.NoError(t, err)
	resumed, err := f.svc.ReconcileEnrollments(f.ctx)
	require.NoError(t, err)
	require.Equal(t, 1, resumed)
	stored, err = f.repo.GetRequest(f.ctx, req.ID)
	require.NoError(t, err)
	require.Equal(t, pairing.RequestApproved, stored.Status)
	require.Equal(t, "node-1", stored.NodeID)
	_, active, err := f.repo.ActivePublicKey(f.ctx, stored.NodeID)
	require.NoError(t, err)
	require.True(t, active)
	require.Len(t, f.reg.calls, 1)
	_, _, err = f.svc.Approve(f.ctx, req.ID, true, nil)
	require.ErrorIs(t, err, pairing.ErrRequestDecided)
}

func TestSQLiteRepository_RequestClaimPreventsRejectionRace(t *testing.T) {
	f := newPairingFixture(t)
	req := f.requestPairing("node")
	require.NoError(t, f.repo.ClaimRequest(f.ctx, req.ID))
	require.ErrorIs(t, f.repo.ClaimRequest(f.ctx, req.ID), pairing.ErrRequestDecided)
	require.ErrorIs(t, f.repo.DecideRequest(f.ctx, req.ID, pairing.RequestRejected, ""), pairing.ErrRequestDecided)
	require.NoError(t, f.repo.FinalizeClaimedRequest(f.ctx, req.ID, "node-1"))
	stored, err := f.repo.GetRequest(f.ctx, req.ID)
	require.NoError(t, err)
	require.Equal(t, pairing.RequestApproved, stored.Status)
	require.Equal(t, "node-1", stored.NodeID)
	require.ErrorIs(t, f.repo.ClaimRequest(f.ctx, req.ID), pairing.ErrRequestDecided)
}
