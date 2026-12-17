package pairing_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"

	localdb "vrooli-bridge/internal/database"
	"vrooli-bridge/internal/pairing"

	db "github.com/vrooli/api-core/databasetest"

	"github.com/vrooli/api-core/scheduletest"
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

// fakeRegistrar records the facts it was asked to register and hands back
// sequential node ids.
type fakeRegistrar struct {
	mu     sync.Mutex
	calls  []pairing.NodeFacts
	err    error
	nodes  map[string]string
	nextID int
}

func (f *fakeRegistrar) RegisterNode(_ context.Context, facts pairing.NodeFacts) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, facts)
	if f.err != nil {
		return "", f.err
	}
	f.nextID++
	return "node-" + strconv.Itoa(f.nextID), nil
}

func (f *fakeRegistrar) RegisterNodeWithCorrelation(_ context.Context, facts pairing.NodeFacts, correlation string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if id := f.nodes[correlation]; id != "" {
		return id, nil
	}
	f.calls = append(f.calls, facts)
	if f.err != nil {
		return "", f.err
	}
	f.nextID++
	if f.nodes == nil {
		f.nodes = map[string]string{}
	}
	id := "node-" + strconv.Itoa(f.nextID)
	f.nodes[correlation] = id
	return id, nil
}

func (f *fakeRegistrar) FindNodeByPairingCorrelation(_ context.Context, correlation string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if id := f.nodes[correlation]; id != "" {
		return id, nil
	}
	return "", pairing.ErrCodeNotFound
}

func (f *fakeRegistrar) UpdateNodeScopes(_ context.Context, _ string, _ []string) error {
	return nil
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
	d, clk := newPairingDB(t)
	repo := pairing.NewSQLiteRepository(d, clk)
	ctx := context.Background()
	req, err := repo.CreateRequest(ctx, pairing.PairingRequest{PublicKey: newPubKeyB64(t)})
	require.NoError(t, err)

	require.ErrorIs(t, repo.DecideRequest(ctx, req.ID, pairing.RequestPending, ""), pairing.ErrRequestDecided)
	var invalid pairing.ErrInvalid
	require.ErrorAs(t, repo.DecideRequest(ctx, req.ID, pairing.RequestStatus("unknown"), ""), &invalid)
	got, err := repo.GetRequest(ctx, req.ID)
	require.NoError(t, err)
	require.Equal(t, pairing.RequestPending, got.Status, "invalid decisions must not mutate storage")

	_, err = d.ExecContext(ctx, "UPDATE pairing_requests SET status = 'unknown' WHERE id = ?", req.ID)
	require.NoError(t, err)
	_, err = repo.GetRequest(ctx, req.ID)
	require.ErrorAs(t, err, &invalid, "unknown persisted status fails closed")
}

// [REQ:BRG-P0-002] One-touch bootstrap: an issued code redeems exactly once,
// registering the node (owner-assigned name/scopes win) and storing its key so
// the node can immediately authenticate.
func TestService_IssueAndRedeem(t *testing.T) {
	d, clk := newPairingDB(t)
	repo := pairing.NewSQLiteRepository(d, clk)
	reg := &fakeRegistrar{}
	svc := pairing.NewService(repo, reg, clk, pairing.WithGrantValidator(func([]string) error { return nil }))
	ctx := context.Background()

	issued, err := svc.IssueCode(ctx, "mac-mini", []string{"demo:read"}, 0)
	require.NoError(t, err)
	require.NotEmpty(t, issued.Code)

	pub := newPubKeyB64(t)
	nodeID, err := svc.Redeem(ctx, issued.Code, pub, pairing.NodeFacts{
		Name: "node-proposed", OS: "darwin", Arch: "arm64", Capabilities: []string{"scenario test*"},
	})
	require.NoError(t, err)
	require.Equal(t, "node-1", nodeID)

	// Owner-assigned name/scopes from the code win over the node's proposal.
	require.Len(t, reg.calls, 1)
	require.Equal(t, "mac-mini", reg.calls[0].Name)
	require.Equal(t, []string{"demo:read"}, reg.calls[0].Scopes)

	// The node's key is now active and verifiable.
	gotPub, ok, err := repo.ActivePublicKey(ctx, nodeID)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, pub, base64.StdEncoding.EncodeToString(gotPub))
}

func TestServiceRejectsInvalidGrantsBeforePairingPersistence(t *testing.T) {
	d, clk := newPairingDB(t)
	repo := pairing.NewSQLiteRepository(d, clk)
	validator := func(scopes []string) error {
		if len(scopes) > 0 && scopes[0] == "scenario status*" {
			return errors.New(`scope "scenario status*": command-named grants are not allowed`)
		}
		return nil
	}
	svc := pairing.NewService(repo, &fakeRegistrar{}, clk, pairing.WithGrantValidator(validator))

	_, err := svc.IssueCode(context.Background(), "node", []string{"scenario status*"}, 0)
	var invalid pairing.ErrInvalid
	require.ErrorAs(t, err, &invalid)
	require.Equal(t, "scopes", invalid.Field)
	require.Contains(t, err.Error(), "scenario status*")

	req, err := svc.RequestPairing(context.Background(), newPubKeyB64(t), pairing.NodeFacts{Name: "node", OS: "linux", Arch: "amd64"})
	require.NoError(t, err)
	_, _, err = svc.Approve(context.Background(), req.ID, true, []string{"scenario status*"})
	require.ErrorAs(t, err, &invalid)
	require.Contains(t, err.Error(), "scenario status*")
}

// [REQ:BRG-P0-002] A code is single-use: the second redeem is rejected and does
// NOT register a second node (no rogue enrolment by replay).
func TestService_RedeemTwiceRejected(t *testing.T) {
	d, clk := newPairingDB(t)
	repo := pairing.NewSQLiteRepository(d, clk)
	reg := &fakeRegistrar{}
	svc := pairing.NewService(repo, reg, clk, pairing.WithGrantValidator(func([]string) error { return nil }))
	ctx := context.Background()

	issued, err := svc.IssueCode(ctx, "", nil, 0)
	require.NoError(t, err)

	_, err = svc.Redeem(ctx, issued.Code, newPubKeyB64(t), pairing.NodeFacts{})
	require.NoError(t, err)

	_, err = svc.Redeem(ctx, issued.Code, newPubKeyB64(t), pairing.NodeFacts{})
	require.ErrorIs(t, err, pairing.ErrCodeUsed)
	require.Len(t, reg.calls, 1, "the second redeem must not register a node")
}

// [REQ:BRG-P0-002] An expired code is burned by TTL: redeem after expiry fails.
func TestService_RedeemExpired(t *testing.T) {
	d, clk := newPairingDB(t)
	repo := pairing.NewSQLiteRepository(d, clk)
	svc := pairing.NewService(repo, &fakeRegistrar{}, clk)
	ctx := context.Background()

	issued, err := svc.IssueCode(ctx, "", nil, time.Minute)
	require.NoError(t, err)

	clk.Advance(2 * time.Minute)
	_, err = svc.Redeem(ctx, issued.Code, newPubKeyB64(t), pairing.NodeFacts{})
	require.ErrorIs(t, err, pairing.ErrCodeExpired)
}

// [REQ:BRG-P0-002] An unknown code is rejected (a rogue node cannot guess one).
func TestService_RedeemUnknownCode(t *testing.T) {
	d, clk := newPairingDB(t)
	repo := pairing.NewSQLiteRepository(d, clk)
	svc := pairing.NewService(repo, &fakeRegistrar{}, clk)

	_, err := svc.Redeem(context.Background(), "TOTALLYNOTAREALCODE", newPubKeyB64(t), pairing.NodeFacts{})
	require.ErrorIs(t, err, pairing.ErrCodeNotFound)
}

// [REQ:BRG-P0-002] A malformed node public key is rejected before any node is
// registered.
func TestService_RedeemRejectsBadKey(t *testing.T) {
	d, clk := newPairingDB(t)
	repo := pairing.NewSQLiteRepository(d, clk)
	reg := &fakeRegistrar{}
	svc := pairing.NewService(repo, reg, clk)

	issued, err := svc.IssueCode(context.Background(), "", nil, 0)
	require.NoError(t, err)
	_, err = svc.Redeem(context.Background(), issued.Code, "not-base64!!", pairing.NodeFacts{})
	var invalid pairing.ErrInvalid
	require.ErrorAs(t, err, &invalid)
	require.Equal(t, "node_public_key", invalid.Field)
	require.Empty(t, reg.calls)
}

// [REQ:BRG-P0-002] Request/approve fallback: a pending request mints a node only
// on owner approval, and storing its credential makes it active.
func TestService_RequestApprove(t *testing.T) {
	d, clk := newPairingDB(t)
	repo := pairing.NewSQLiteRepository(d, clk)
	reg := &fakeRegistrar{}
	svc := pairing.NewService(repo, reg, clk, pairing.WithGrantValidator(func([]string) error { return nil }))
	ctx := context.Background()

	pub := newPubKeyB64(t)
	req, err := svc.RequestPairing(ctx, pub, pairing.NodeFacts{Name: "ci-box", OS: "linux", Arch: "amd64"})
	require.NoError(t, err)
	require.Equal(t, pairing.RequestPending, req.Status)

	pending, err := svc.ListRequests(ctx, false)
	require.NoError(t, err)
	require.Len(t, pending, 1)

	status, nodeID, err := svc.Approve(ctx, req.ID, true, []string{"demo:read"})
	require.NoError(t, err)
	require.Equal(t, pairing.RequestApproved, status)
	require.Equal(t, "node-1", nodeID)

	_, ok, err := repo.ActivePublicKey(ctx, nodeID)
	require.NoError(t, err)
	require.True(t, ok)

	// Re-approving an already-decided request is rejected.
	_, _, err = svc.Approve(ctx, req.ID, true, nil)
	require.ErrorIs(t, err, pairing.ErrRequestDecided)
}

// [REQ:BRG-P0-002] Rejecting a request mints no node.
func TestService_RequestReject(t *testing.T) {
	d, clk := newPairingDB(t)
	repo := pairing.NewSQLiteRepository(d, clk)
	reg := &fakeRegistrar{}
	svc := pairing.NewService(repo, reg, clk)
	ctx := context.Background()

	req, err := svc.RequestPairing(ctx, newPubKeyB64(t), pairing.NodeFacts{Name: "stranger"})
	require.NoError(t, err)

	status, nodeID, err := svc.Approve(ctx, req.ID, false, nil)
	require.NoError(t, err)
	require.Equal(t, pairing.RequestRejected, status)
	require.Empty(t, nodeID)
	require.Empty(t, reg.calls)
}

// [REQ:BRG-P0-002] Revoking a credential makes it inactive: nodeauth (and the
// ActivePublicKey lookup) treat the node as having no credential.
func TestService_RevokeCredential(t *testing.T) {
	d, clk := newPairingDB(t)
	repo := pairing.NewSQLiteRepository(d, clk)
	svc := pairing.NewService(repo, &fakeRegistrar{}, clk)
	ctx := context.Background()

	issued, err := svc.IssueCode(ctx, "", nil, 0)
	require.NoError(t, err)
	nodeID, err := svc.Redeem(ctx, issued.Code, newPubKeyB64(t), pairing.NodeFacts{})
	require.NoError(t, err)

	_, ok, _ := repo.ActivePublicKey(ctx, nodeID)
	require.True(t, ok)

	require.NoError(t, svc.RevokeCredential(ctx, nodeID))

	_, ok, err = repo.ActivePublicKey(ctx, nodeID)
	require.NoError(t, err)
	require.False(t, ok, "a revoked credential is no longer active")

	// Idempotent.
	require.NoError(t, svc.RevokeCredential(ctx, nodeID))
}

// Concurrent uncorrelated redemptions of one code must converge on one node and
// one credential. The old ordering (register/store, then burn) could leave an
// orphan node/credential when the burn race was lost.
func TestService_UncorrelatedRedeemConcurrentConverges(t *testing.T) {
	d, clk := newPairingDB(t)
	repo := pairing.NewSQLiteRepository(d, clk)
	reg := &fakeRegistrar{}
	svc := pairing.NewService(repo, reg, clk, pairing.WithGrantValidator(func([]string) error { return nil }))
	ctx := context.Background()

	issued, err := svc.IssueCode(ctx, "node-a", nil, 0)
	require.NoError(t, err)
	key := newPubKeyB64(t)

	type outcome struct {
		id  string
		err error
	}
	results := make(chan outcome, 2)
	for range 2 {
		go func() {
			id, err := svc.Redeem(ctx, issued.Code, key, pairing.NodeFacts{Name: "ignored", OS: "linux", Arch: "amd64"})
			results <- outcome{id: id, err: err}
		}()
	}
	first, second := <-results, <-results
	require.NoError(t, first.err)
	require.NoError(t, second.err)
	require.Equal(t, first.id, second.id)
	require.Len(t, reg.calls, 1, "one code must register at most one node")

	var credentials int
	require.NoError(t, d.QueryRowContext(ctx, `SELECT COUNT(*) FROM node_credentials`).Scan(&credentials))
	require.Equal(t, 1, credentials, "the same enrollment must own exactly one credential")

	var redeemedNode string
	require.NoError(t, d.QueryRowContext(ctx, `SELECT redeemed_node_id FROM pairing_codes WHERE redeemed_node_id <> ''`).Scan(&redeemedNode))
	require.Equal(t, first.id, redeemedNode)
}

// A credential-write failure must leave the enrollment resumable and must not
// allow a second redemption to create another node or credential. Restart
// reconciliation finishes the exact same node and burns the code once.
func TestService_UncorrelatedRedeemRecoversAfterCredentialWriteFailure(t *testing.T) {
	d, clk := newPairingDB(t)
	repo := pairing.NewSQLiteRepository(d, clk)
	reg := &fakeRegistrar{}
	svc := pairing.NewService(repo, reg, clk, pairing.WithGrantValidator(func([]string) error { return nil }))
	ctx := context.Background()

	_, err := d.ExecContext(ctx, `CREATE TRIGGER fail_pairing_credential_insert
		BEFORE INSERT ON node_credentials
		BEGIN SELECT RAISE(ABORT, 'injected credential failure'); END`)
	require.NoError(t, err)
	issued, err := svc.IssueCode(ctx, "node-a", nil, 0)
	require.NoError(t, err)
	key := newPubKeyB64(t)

	_, err = svc.Redeem(ctx, issued.Code, key, pairing.NodeFacts{Name: "node-a", OS: "linux", Arch: "amd64"})
	require.Error(t, err)
	require.Len(t, reg.calls, 1)
	sagas, err := repo.ListIncompleteEnrollmentSagas(ctx)
	require.NoError(t, err)
	require.Len(t, sagas, 1)
	correlation := sagas[0].CorrelationID
	saga := sagas[0]
	require.Equal(t, "node_registered", saga.State)
	require.NotEmpty(t, saga.NodeID)

	// Replaying before recovery must not register a second node.
	_, err = svc.Redeem(ctx, issued.Code, key, pairing.NodeFacts{Name: "node-a", OS: "linux", Arch: "amd64"})
	require.Error(t, err)
	require.Len(t, reg.calls, 1)

	_, err = d.ExecContext(ctx, `DROP TRIGGER fail_pairing_credential_insert`)
	require.NoError(t, err)
	resumed, err := svc.ReconcileEnrollments(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, resumed)

	saga, err = repo.GetEnrollmentSaga(ctx, correlation)
	require.NoError(t, err)
	require.Equal(t, "completed", saga.State)
	_, active, err := repo.ActivePublicKey(ctx, saga.NodeID)
	require.NoError(t, err)
	require.True(t, active)

	_, err = svc.Redeem(ctx, issued.Code, key, pairing.NodeFacts{})
	require.ErrorIs(t, err, pairing.ErrCodeUsed)
}

// A request approval that fails while writing the credential remains resumable
// and never leaves an approved request without its credential or a duplicate
// node after reconciliation.
func TestService_RequestApprovalRecoversAfterCredentialWriteFailure(t *testing.T) {
	d, clk := newPairingDB(t)
	repo := pairing.NewSQLiteRepository(d, clk)
	reg := &fakeRegistrar{}
	svc := pairing.NewService(repo, reg, clk, pairing.WithGrantValidator(func([]string) error { return nil }))
	ctx := context.Background()

	req, err := svc.RequestPairing(ctx, newPubKeyB64(t), pairing.NodeFacts{Name: "fresh", OS: "linux", Arch: "amd64"})
	require.NoError(t, err)

	_, err = d.ExecContext(ctx, `CREATE TRIGGER fail_pairing_credential_insert
		BEFORE INSERT ON node_credentials
		BEGIN SELECT RAISE(ABORT, 'injected credential failure'); END`)
	require.NoError(t, err)
	_, _, err = svc.Approve(ctx, req.ID, true, nil)
	require.Error(t, err)
	require.Len(t, reg.calls, 1)
	saga, err := repo.GetEnrollmentSaga(ctx, "pairing-request:"+req.ID)
	require.NoError(t, err)
	require.Equal(t, "node_registered", saga.State)
	require.Equal(t, "node-1", saga.NodeID)

	stored, err := repo.GetRequest(ctx, req.ID)
	require.NoError(t, err)
	require.Equal(t, pairing.RequestPending, stored.Status, "a failed approval must not be reported approved")

	_, err = d.ExecContext(ctx, `DROP TRIGGER fail_pairing_credential_insert`)
	require.NoError(t, err)
	resumed, err := svc.ReconcileEnrollments(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, resumed)

	stored, err = repo.GetRequest(ctx, req.ID)
	require.NoError(t, err)
	require.Equal(t, pairing.RequestApproved, stored.Status)
	require.Equal(t, "node-1", stored.NodeID)
	_, active, err := repo.ActivePublicKey(ctx, stored.NodeID)
	require.NoError(t, err)
	require.True(t, active)
	require.Len(t, reg.calls, 1)

	_, _, err = svc.Approve(ctx, req.ID, true, nil)
	require.ErrorIs(t, err, pairing.ErrRequestDecided)
}

// The request claim is an atomic gate: once an approval has claimed a pending
// request, a concurrent rejection cannot steal the decision and the approval
// finalizes the same request exactly once.
func TestSQLiteRepository_RequestClaimPreventsRejectionRace(t *testing.T) {
	d, clk := newPairingDB(t)
	repo := pairing.NewSQLiteRepository(d, clk)
	ctx := context.Background()

	req, err := repo.CreateRequest(ctx, pairing.PairingRequest{PublicKey: newPubKeyB64(t)})
	require.NoError(t, err)
	require.NoError(t, repo.ClaimRequest(ctx, req.ID))
	require.ErrorIs(t, repo.ClaimRequest(ctx, req.ID), pairing.ErrRequestDecided)
	require.ErrorIs(t, repo.DecideRequest(ctx, req.ID, pairing.RequestRejected, ""), pairing.ErrRequestDecided)
	require.NoError(t, repo.FinalizeClaimedRequest(ctx, req.ID, "node-1"))
	stored, err := repo.GetRequest(ctx, req.ID)
	require.NoError(t, err)
	require.Equal(t, pairing.RequestApproved, stored.Status)
	require.Equal(t, "node-1", stored.NodeID)
	require.ErrorIs(t, repo.ClaimRequest(ctx, req.ID), pairing.ErrRequestDecided)
}
