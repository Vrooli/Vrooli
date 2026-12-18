package access

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	recallv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/recall"
	recall "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/recall/recall_v1connect"
	scopesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/scopes"
	scopes "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/scopes/scopesv1connect"
	_ "modernc.org/sqlite"
)

const teamA = "team:one"
const teamB = "team:two"

func accessFixture(t *testing.T) (*Service, *sql.DB, time.Time) {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(`CREATE TABLE scopes(id TEXT PRIMARY KEY);
INSERT INTO scopes VALUES ('agent-memory'), ('team:one'), ('team:two');`)
	require.NoError(t, err)
	_, err = db.Exec(Schema())
	require.NoError(t, err)
	now := time.Now().UTC().Truncate(time.Second)
	service := NewService(NewSQLiteRepository(db, db), func() time.Time { return now })
	return service, db, now
}

func teamPolicy(tenant, owner string, until time.Time, grants ...Grant) Policy {
	return Policy{Mode: Team, Tenant: tenant, Owner: owner, OwnerProvider: string(identity.SourceScenarioAuthenticator), OwnerIssuer: "scenario-authenticator", ValidUntil: until, Grants: grants}
}

func authorizedRun(now time.Time) identity.Principal {
	return identity.Principal{
		Verified: true, Subject: "run-one", Owner: "alice", Kind: identity.ActorAgent,
		Source: identity.SourceAgentProvenance, Scopes: []string{"source-ledger:read"},
		Grant: &identity.OperationGrant{ID: "operator-grant", Approver: "alice", ExpiresAt: now.Add(time.Hour),
			Operations: []string{"ledger.read"}, Targets: []string{"source-ledger:corpus/" + teamA}},
	}
}

func TestCorpusRevisionAndDelegation(t *testing.T) {
	ctx := context.Background()
	svc, db, now := accessFixture(t)
	grant := Grant{Kind: string(identity.ActorAgent), Provider: string(identity.SourceAgentProvenance), Subject: "run-one", Permissions: []Permission{Read}}
	good := teamPolicy("one", "alice", now.Add(time.Hour), grant)
	rev, err := svc.Replace(ctx, teamA, good, 0, LocalOwner, "provision team corpus")
	require.NoError(t, err)
	require.EqualValues(t, 1, rev)
	_, err = svc.Replace(ctx, teamB, teamPolicy("two", "bob", now.Add(time.Hour)), 0, LocalOwner, "provision second tenant")
	require.NoError(t, err)

	for _, scope := range []string{"agent-memory", teamA, "absent"} {
		_, err := svc.Authorize(ctx, scope, recall.RecallServiceRecallProcedure, Read, false)
		require.ErrorIs(t, err, ErrIdentityRequired)
	}
	_, err = svc.Authorize(ctx, "agent-memory", recall.RecallServiceRecallProcedure, Read, true)
	require.NoError(t, err)
	_, err = svc.Authorize(ctx, teamA, recall.RecallServiceRecallProcedure, Read, true)
	require.ErrorIs(t, err, ErrIdentityRequired)

	agent := identity.WithPrincipal(ctx, authorizedRun(now))
	_, err = svc.Authorize(agent, teamA, recall.RecallServiceRecallProcedure, Read, false)
	require.NoError(t, err)
	_, err = svc.Authorize(agent, teamB, recall.RecallServiceRecallProcedure, Read, false)
	require.ErrorIs(t, err, ErrDenied)
	_, err = svc.Authorize(agent, teamA, recall.RecallServiceZoomProcedure, Audit, false)
	require.ErrorIs(t, err, ErrDenied)
	_, err = svc.Authorize(agent, teamA, recall.RecallServiceRecallProcedure, Append, false)
	require.ErrorIs(t, err, ErrDenied)
	for _, source := range []identity.AuthSource{identity.SourceCloudflareAccess, identity.SourceUIFailOpen} {
		otherProvider := identity.WithPrincipal(ctx, identity.Principal{Verified: true, Subject: "alice", Kind: identity.ActorHuman, Source: source, Scopes: []string{"source-ledger:read"}})
		_, err := svc.Authorize(otherProvider, teamA, recall.RecallServiceRecallProcedure, Read, false)
		require.Error(t, err)
	}

	_, err = svc.Replace(ctx, teamA, good, 0, LocalOwner, "stale editor")
	require.ErrorIs(t, err, ErrConflict)
	_, err = svc.Replace(ctx, teamA, teamPolicy("two", "bob", now.Add(time.Hour)), 1, LocalOwner, "unexpected tenant move")
	require.ErrorIs(t, err, ErrInvalid)
	_, err = svc.Replace(ctx, teamA, teamPolicy("one", "alice", now.Add(time.Minute)), 1, LocalOwner, "revoke delegated membership")
	require.NoError(t, err)
	_, err = svc.Authorize(agent, teamA, recall.RecallServiceRecallProcedure, Read, false)
	require.ErrorIs(t, err, ErrDenied)
	var auditCount int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM corpus_access_revisions WHERE scope=?`, teamA).Scan(&auditCount))
	require.Equal(t, 2, auditCount)
	_, err = db.Exec(`DELETE FROM corpus_access_revisions WHERE scope=?`, teamA)
	require.ErrorContains(t, err, "access revisions are immutable")
}

type pausedRecall struct {
	recall.UnimplementedRecallServiceHandler
	beforeReturn func()
}

func (r pausedRecall) Recall(context.Context, *connect.Request[recallv1.RecallRequest]) (*connect.Response[recallv1.RecallResponse], error) {
	r.beforeReturn()
	return connect.NewResponse(&recallv1.RecallResponse{Hits: []*recallv1.RecallHit{{Text: "restricted evidence"}}}), nil
}

func TestUnaryGateFencesInFlightEvidence(t *testing.T) {
	ctx := context.Background()
	svc, _, now := accessFixture(t)
	grant := Grant{Kind: string(identity.ActorAgent), Provider: string(identity.SourceAgentProvenance), Subject: "run-one", Permissions: []Permission{Read}}
	team := teamPolicy("one", "alice", now.Add(time.Hour), grant)
	_, err := svc.Replace(ctx, teamA, team, 0, LocalOwner, "provision")
	require.NoError(t, err)
	var trust atomic.Int64
	var action atomic.Int32
	gate := &Gate{Service: svc, IsPrivate: func(context.Context) bool { return false }, TrustRevision: func(context.Context, string) (int64, error) { return trust.Load(), nil }}
	mux := http.NewServeMux()
	mux.Handle(recall.NewRecallServiceHandler(pausedRecall{beforeReturn: func() {
		switch action.Load() {
		case 1:
			trust.Add(1)
		case 2:
			next := team
			next.Grants = nil
			if _, err := svc.Replace(ctx, teamA, next, 1, LocalOwner, "revoke in flight"); err != nil {
				t.Error(err)
			}
		}
	}}, ConnectOptions()...))
	mux.Handle(scopes.NewScopesServiceHandler(scopes.UnimplementedScopesServiceHandler{}, ConnectOptions()...))
	handler := gate.Middleware(mux)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Test-only identity injection simulates successful ingress verification.
		if r.Header.Get("Authorization") == "Bearer test-fixture" {
			r = r.WithContext(identity.WithPrincipal(r.Context(), authorizedRun(now)))
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	client := recall.NewRecallServiceClient(server.Client(), server.URL)

	request := func(scope string, authenticated bool) *connect.Request[recallv1.RecallRequest] {
		req := connect.NewRequest(&recallv1.RecallRequest{Scope: scope})
		req.Header().Set("X-Forwarded-For", "127.0.0.1")
		req.Header().Set("X-Local-Owner", "true")
		if authenticated {
			req.Header().Set("Authorization", "Bearer test-fixture")
		}
		return req
	}
	_, err = client.Recall(ctx, request("agent-memory", false))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	response, err := client.Recall(ctx, request(teamA, true))
	require.NoError(t, err)
	require.Equal(t, "restricted evidence", response.Msg.GetHits()[0].GetText())
	require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
	revision := response.Header().Get(RevisionHeader)
	require.Equal(t, "1.0", revision)

	recheck := func() (*connect.Response[scopesv1.GetPolicyResponse], error) {
		req := connect.NewRequest(&scopesv1.GetPolicyRequest{Scope: teamA})
		req.Header().Set("Authorization", "Bearer test-fixture")
		req.Header().Set(ExpectedRevisionHeader, revision)
		req.Header().Set(ExpectedOperationHeader, recall.RecallServiceRecallProcedure)
		return scopes.NewScopesServiceClient(server.Client(), server.URL).GetPolicy(ctx, req)
	}
	checked, err := recheck()
	require.NoError(t, err)
	require.Nil(t, checked.Msg.GetEffective())
	require.Equal(t, revision, checked.Header().Get(RevisionHeader))

	action.Store(1)
	response, err = client.Recall(ctx, request(teamA, true))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	require.Nil(t, response)
	_, err = recheck()
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))

	action.Store(2)
	response, err = client.Recall(ctx, request(teamA, true))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	require.Nil(t, response)
	_, err = recheck()
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
}

func TestExpiredTeamSnapshotFailsIndependentlyOfPrivatePersonal(t *testing.T) {
	ctx := context.Background()
	svc, _, now := accessFixture(t)
	next := teamPolicy("one", "alice", now.Add(time.Minute), Grant{
		Kind: "human", Provider: "scenario_authenticator", Issuer: "scenario-authenticator", Realm: "one",
		Subject: "reader", Permissions: []Permission{Read},
	})
	_, err := svc.Replace(ctx, teamA, next, 0, LocalOwner, "provision time-bounded corpus")
	require.NoError(t, err)
	p := identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceScenarioAuthenticator,
		Issuer: "scenario-authenticator", Realm: "one", Subject: "reader", Verified: true, Scopes: []string{"source-ledger:read"}}
	reader := identity.WithPrincipal(ctx, p)
	_, err = svc.Authorize(reader, teamA, recall.RecallServiceRecallProcedure, Read, false)
	require.NoError(t, err)
	p.Realm = "two"
	_, err = svc.Authorize(identity.WithPrincipal(ctx, p), teamA, recall.RecallServiceRecallProcedure, Read, false)
	require.ErrorIs(t, err, ErrDenied)

	svc.now = func() time.Time { return now.Add(time.Minute) }
	_, err = svc.Authorize(reader, teamA, recall.RecallServiceRecallProcedure, Read, false)
	require.ErrorIs(t, err, ErrExpired)
	_, err = svc.Authorize(ctx, "agent-memory", recall.RecallServiceRecallProcedure, Read, true)
	require.NoError(t, err)
}

func TestPrivateBrowserCannotActAsOwnerOrEnterTeamCorpus(t *testing.T) {
	ctx := context.Background()
	svc, _, now := accessFixture(t)
	_, err := svc.Replace(ctx, teamA, teamPolicy("one", "alice", now.Add(time.Hour)), 0, LocalOwner, "provision team")
	require.NoError(t, err)
	gate := &Gate{
		Service: svc, IsPrivate: func(context.Context) bool { return false },
		IsPersonalBrowser: func(context.Context) bool { return true },
	}
	_, err = gate.authorize(ctx, "agent-memory", recall.RecallServiceRecallProcedure, Read)
	require.NoError(t, err)
	_, err = gate.authorize(ctx, "agent-memory", recall.RecallServiceRecallProcedure, Audit)
	require.ErrorIs(t, err, ErrDenied)
	_, err = gate.authorize(ctx, teamA, recall.RecallServiceRecallProcedure, Read)
	require.ErrorIs(t, err, ErrDenied)
}

func TestWriteFenceRejectsExpiredGrantAtSameRevision(t *testing.T) {
	_, db, now := accessFixture(t)
	ctx := context.WithValue(context.Background(), revisionKey{}, authorizationRevision{
		scope: "agent-memory", access: 0, expiresAt: now.Add(-time.Second),
	})
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()
	require.ErrorIs(t, CheckWriteRevision(ctx, tx, "agent-memory"), ErrExpired)
}

func TestOpenLocalAllowsAnonymousButStillProtectsTeamPolicy(t *testing.T) {
	ctx := context.Background()
	svc, _, now := accessFixture(t)
	_, err := svc.Replace(ctx, teamA, teamPolicy("one", "alice", now.Add(time.Hour)), 0, LocalOwner, "enable team access")
	require.NoError(t, err)
	gate := &Gate{OpenLocal: true, Service: svc, IsPrivate: func(context.Context) bool { return false }}
	_, err = gate.authorize(ctx, "agent-memory", recall.RecallServiceRecallProcedure, Read)
	require.NoError(t, err)
	_, err = gate.authorize(ctx, teamA, recall.RecallServiceRecallProcedure, Read)
	require.ErrorIs(t, err, ErrIdentityRequired)
	called := false
	handler := gate.Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/installation-operation", nil))
	require.True(t, called)
	gate.OpenLocal = false
	called = false
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/installation-operation", nil))
	require.False(t, called)
	require.Equal(t, http.StatusForbidden, response.Code)
}
