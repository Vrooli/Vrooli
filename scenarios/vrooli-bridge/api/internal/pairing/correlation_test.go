package pairing_test

import (
	"encoding/base64"
	"testing"

	"github.com/stretchr/testify/require"
	"vrooli-bridge/internal/pairing"
)

func issueCorrelated(t *testing.T, f *pairingFixture, correlation string, scopes []string) string {
	t.Helper()
	issued, err := f.svc.IssueCodeForEnrollment(f.ctx, "mac", scopes, 0, correlation)
	require.NoError(t, err)
	return issued.Code
}

func correlatedKey() string {
	return base64.StdEncoding.EncodeToString(make([]byte, 32))
}

func TestCorrelatedRedemptionConcurrentReplayConverges(t *testing.T) {
	f := newPairingFixture(t)
	code := issueCorrelated(t, f, "attempt-concurrent", nil)
	key := correlatedKey()
	type outcome struct {
		id  string
		err error
	}
	results := make(chan outcome, 2)
	for range 2 {
		go func() {
			id, err := f.svc.Redeem(f.ctx, code, key, pairing.NodeFacts{OS: "darwin", Arch: "amd64"})
			results <- outcome{id, err}
		}()
	}
	first, second := <-results, <-results
	require.NoError(t, first.err)
	require.NoError(t, second.err)
	require.Equal(t, first.id, second.id)
	require.Len(t, f.reg.nodes, 1)
}

// [REQ:BRG-MEC-002] A replayed correlated redemption converges to one Node,
// and its durable correlation can be reconciled after a process interruption.
func TestCorrelatedRedemptionIsReplaySafe(t *testing.T) {
	f := newPairingFixture(t)
	code := issueCorrelated(t, f, "attempt-1", []string{"demo:read"})
	key := correlatedKey()
	first, err := f.svc.Redeem(f.ctx, code, key, pairing.NodeFacts{OS: "darwin", Arch: "amd64"})
	require.NoError(t, err)
	second, err := f.svc.Redeem(f.ctx, code, key, pairing.NodeFacts{OS: "darwin", Arch: "amd64"})
	require.NoError(t, err)
	require.Equal(t, first, second)
	resumed, err := f.svc.ReconcileEnrollments(f.ctx)
	require.NoError(t, err)
	require.Zero(t, resumed)
}

// A new Bridge-owned onboarding attempt for a node with an intact key must
// converge to the existing registry identity rather than create a duplicate.
func TestCorrelatedRedemptionReusesActiveCredential(t *testing.T) {
	f := newPairingFixture(t)
	key := correlatedKey()
	first, err := f.svc.Redeem(f.ctx, issueCorrelated(t, f, "attempt-first", nil), key, pairing.NodeFacts{OS: "darwin", Arch: "amd64"})
	require.NoError(t, err)
	second, err := f.svc.Redeem(f.ctx, issueCorrelated(t, f, "attempt-reconcile", []string{"demo:read"}), key, pairing.NodeFacts{OS: "darwin", Arch: "amd64"})
	require.NoError(t, err)
	require.Equal(t, first, second)
	require.Len(t, f.reg.nodes, 1)
	require.Equal(t, []string{"demo:read"}, f.reg.updates[first])

	third, err := f.svc.Redeem(f.ctx, issueCorrelated(t, f, "attempt-preserve", nil), key, pairing.NodeFacts{OS: "darwin", Arch: "amd64"})
	require.NoError(t, err)
	require.Equal(t, first, third)
	require.Equal(t, []string{"demo:read"}, f.reg.updates[first], "empty scopes preserve the explicit grant")
	resolved, paired, err := f.svc.ResolveEnrollment(f.ctx, "attempt-reconcile")
	require.NoError(t, err)
	require.True(t, paired)
	require.Equal(t, first, resolved)
}

// [REQ:BRG-MEC-002] A credential-write interruption leaves a correlated saga
// resumable without creating a duplicate node or credential.
func TestCorrelatedRedemptionRecoversAfterCredentialWriteFailure(t *testing.T) {
	f := newPairingFixture(t)
	_, err := f.db.ExecContext(f.ctx, `CREATE TRIGGER fail_pairing_credential_insert
		BEFORE INSERT ON node_credentials
		BEGIN SELECT RAISE(ABORT, 'injected credential failure'); END`)
	require.NoError(t, err)
	key := correlatedKey()
	_, err = f.svc.Redeem(f.ctx, issueCorrelated(t, f, "attempt-credential-failure", []string{"demo:read"}), key, pairing.NodeFacts{OS: "darwin", Arch: "amd64"})
	require.Error(t, err)
	nodeID := f.reg.nodes["attempt-credential-failure"]
	require.NotEmpty(t, nodeID)
	saga, err := f.repo.GetEnrollmentSaga(f.ctx, "attempt-credential-failure")
	require.NoError(t, err)
	require.Equal(t, "node_registered", saga.State)
	require.Equal(t, nodeID, saga.NodeID)
	_, active, err := f.repo.ActivePublicKey(f.ctx, nodeID)
	require.NoError(t, err)
	require.False(t, active, "a failed credential write must not leave an active credential")

	_, err = f.db.ExecContext(f.ctx, `DROP TRIGGER fail_pairing_credential_insert`)
	require.NoError(t, err)
	resumed, err := f.svc.ReconcileEnrollments(f.ctx)
	require.NoError(t, err)
	require.Equal(t, 1, resumed)
	saga, err = f.repo.GetEnrollmentSaga(f.ctx, "attempt-credential-failure")
	require.NoError(t, err)
	require.Equal(t, "completed", saga.State)
	resolved, paired, err := f.svc.ResolveEnrollment(f.ctx, "attempt-credential-failure")
	require.NoError(t, err)
	require.True(t, paired)
	require.Equal(t, nodeID, resolved)
	_, active, err = f.repo.ActivePublicKey(f.ctx, nodeID)
	require.NoError(t, err)
	require.True(t, active)
}
