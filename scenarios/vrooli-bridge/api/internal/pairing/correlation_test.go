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
	first, err := f.svc.Redeem(f.ctx, issueCorrelated(t, f, "attempt-first", []string{"*:read"}), key, pairing.NodeFacts{OS: "darwin", Arch: "amd64"})
	require.NoError(t, err)
	second, err := f.svc.Redeem(f.ctx, issueCorrelated(t, f, "attempt-reconcile", nil), key, pairing.NodeFacts{OS: "darwin", Arch: "amd64"})
	require.NoError(t, err)
	require.Equal(t, first, second)
	require.Len(t, f.reg.nodes, 1)
	require.Equal(t, []string{"*:read"}, f.reg.updates[first], "joining again lifts a limit")

	third, err := f.svc.Redeem(f.ctx, issueCorrelated(t, f, "attempt-preserve", []string{"*"}), key, pairing.NodeFacts{OS: "darwin", Arch: "amd64"})
	require.NoError(t, err)
	require.Equal(t, first, third)
	require.Contains(t, f.reg.updates[first], "*", "a person chose more")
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

// A machine may have no execution grants. Its replacement key creates a
// different node, so the pairing code must carry that decision across storage.
func TestReplacementWithNewKeyKeepsEmptyGrant(t *testing.T) {
	f := newPairingFixture(t)
	code := issueCorrelated(t, f, "replacement", []string{})
	node, err := f.svc.Redeem(f.ctx, code, newPubKeyB64(t), pairing.NodeFacts{Scopes: []string{"*"}})
	require.NoError(t, err)
	require.Equal(t, []string{}, f.reg.updates[node])
	again, err := f.svc.ReconcileEnrollments(f.ctx)
	require.NoError(t, err)
	require.Zero(t, again)
	require.Equal(t, []string{}, f.reg.updates[node])
}

func TestOnlyANewRequestDefaultsToInventory(t *testing.T) {
	for name, c := range map[string]struct{ chosen, code, request []string }{
		"nothing chosen":        {nil, []string{"*"}, []string{"vrooli:read", "vrooli-bridge:read"}},
		"read apps":             {[]string{"*:read"}, []string{"*:read"}, []string{"*:read"}},
		"explicit full control": {[]string{"*"}, []string{"*"}, []string{"*"}},
	} {
		f := newPairingFixture(t)
		byCode, err := f.svc.Redeem(f.ctx, f.issueCode("office", c.chosen, 0), newPubKeyB64(t), pairing.NodeFacts{OS: "linux", Arch: "amd64"})
		require.NoError(t, err)
		overSSH, err := f.svc.Redeem(f.ctx, issueCorrelated(t, f, "attempt", c.chosen), newPubKeyB64(t), pairing.NodeFacts{OS: "linux", Arch: "amd64"})
		require.NoError(t, err)
		_, byApp, err := f.svc.Approve(f.ctx, f.requestPairing("study").ID, true, c.chosen)
		require.NoError(t, err)
		for _, id := range []string{byCode, overSSH} {
			require.Equal(t, c.code, f.reg.updates[id], name)
		}
		require.ElementsMatch(t, c.request, f.reg.updates[byApp], name)
	}
}

// A crash can leave an approved replacement or an already-registered node
// waiting for its final receipt. Recovery must respect a later key change or
// revocation and must never lift the current grant.
func TestRecoveryKeepsExistingCredentialAndGrants(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		replacement, revoked bool
	}{
		{name: "same computer with a different key", replacement: true},
		{name: "registered node with a revoked key", revoked: true},
		{name: "registered node with its active key"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPairingFixture(t)
			key := newPubKeyB64(t)
			id, err := f.svc.Redeem(f.ctx, f.issueCode("office", []string{"*:read"}, 0), key, pairing.NodeFacts{})
			require.NoError(t, err)
			joining := key
			if tc.replacement {
				joining = newPubKeyB64(t)
			}
			request, err := f.svc.RequestPairing(f.ctx, joining, pairing.NodeFacts{Name: "office"})
			require.NoError(t, err)
			saga := pairing.EnrollmentSaga{
				CorrelationID: "pairing-request:" + request.ID, RequestID: request.ID, PublicKey: joining,
				Facts: pairing.NodeFacts{Scopes: []string{"*:write"}},
			}
			if tc.replacement {
				saga.Facts.SameAsNodeID = id
			} else {
				require.NoError(t, f.repo.ClaimRequest(f.ctx, request.ID))
				saga.NodeID, saga.State = id, "node_registered"
			}
			_, err = f.repo.PrepareEnrollmentSaga(f.ctx, saga)
			require.NoError(t, err)
			if tc.revoked {
				require.NoError(t, f.repo.RevokeCredential(f.ctx, id))
			}
			_, err = f.db.ExecContext(f.ctx, `CREATE TRIGGER protect_credential BEFORE UPDATE ON node_credentials
				BEGIN SELECT RAISE(ABORT, 'recovery updated the credential'); END`)
			require.NoError(t, err)

			for pass := range 2 {
				resumed, err := f.svc.ReconcileEnrollments(f.ctx)
				require.NoError(t, err)
				want := 0
				if pass == 0 && !tc.replacement && !tc.revoked {
					want = 1
				}
				require.Equal(t, want, resumed)
				require.Equal(t, []string{"*:read"}, f.reg.updates[id])
				current, active, err := f.repo.ActivePublicKey(f.ctx, id)
				require.NoError(t, err)
				require.Equal(t, !tc.revoked, active)
				if active {
					require.Equal(t, key, base64.StdEncoding.EncodeToString(current))
				}
				_, paired, err := f.svc.ResolveEnrollment(f.ctx, saga.CorrelationID)
				require.NoError(t, err)
				require.Equal(t, !tc.replacement && !tc.revoked, paired)
			}
		})
	}
}

// Revocation after a request but before identity matching cannot turn the
// request into a first enrollment on the next boot.
func TestRecoveryDoesNotRegisterARevokedRejoinAsANewComputer(t *testing.T) {
	f := newPairingFixture(t)
	key := newPubKeyB64(t)
	id, err := f.svc.Redeem(f.ctx, f.issueCode("office", []string{"*:read"}, 0), key, pairing.NodeFacts{})
	require.NoError(t, err)
	request, err := f.svc.RequestPairing(f.ctx, key, pairing.NodeFacts{Name: "office"})
	require.NoError(t, err)
	_, err = f.repo.PrepareEnrollmentSaga(f.ctx, pairing.EnrollmentSaga{
		CorrelationID: "pairing-request:" + request.ID, RequestID: request.ID, PublicKey: key,
		Facts: pairing.NodeFacts{Name: "office"},
	})
	require.NoError(t, err)
	require.NoError(t, f.repo.RevokeCredential(f.ctx, id))
	resumed, err := f.svc.ReconcileEnrollments(f.ctx)
	require.NoError(t, err)
	require.Len(t, f.reg.nodes, 1, "recovery cannot turn a rejoin into another node")
	require.Zero(t, resumed)
}

// A crash before registration leaves no evidence distinguishing a new identity
// from a rejoin. A fresh approval can complete it with the intended grants.
func TestNewPairingAfterInterruptedApproval(t *testing.T) {
	for _, tc := range []struct {
		name         string
		chosen, want []string
	}{
		{"default", nil, []string{"vrooli:read", "vrooli-bridge:read"}},
		{"limited", []string{"*:read"}, []string{"*:read"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPairingFixture(t)
			request := f.requestPairing("office")
			_, err := f.repo.PrepareEnrollmentSaga(f.ctx, pairing.EnrollmentSaga{
				CorrelationID: "pairing-request:" + request.ID, RequestID: request.ID, PublicKey: request.PublicKey,
				Facts: pairing.NodeFacts{Name: "office", Scopes: tc.chosen},
			})
			require.NoError(t, err)
			resumed, err := f.svc.ReconcileEnrollments(f.ctx)
			require.NoError(t, err)
			require.Zero(t, resumed)
			require.Empty(t, f.reg.nodes)

			_, id, err := f.svc.Approve(f.ctx, request.ID, true, tc.chosen)
			require.NoError(t, err)
			require.Equal(t, tc.want, f.reg.updates[id])
		})
	}
}

func TestInterruptedApprovalCannotSubstituteMoreAccess(t *testing.T) {
	f := newPairingFixture(t)
	req := f.requestPairing("office")
	_, err := f.repo.PrepareEnrollmentSaga(f.ctx, pairing.EnrollmentSaga{
		CorrelationID: "pairing-request:" + req.ID, RequestID: req.ID, PublicKey: req.PublicKey,
		Facts: pairing.NodeFacts{Name: "office", Scopes: []string{"*"}},
	})
	require.NoError(t, err)
	_, id, err := f.svc.Approve(f.ctx, req.ID, true, []string{"vrooli:read", "vrooli-bridge:read"})
	require.ErrorContains(t, err, "previous approval")
	require.Empty(t, id)
	require.Empty(t, f.reg.nodes)
}
