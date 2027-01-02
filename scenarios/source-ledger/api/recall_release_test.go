package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	recallv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/recall"
	recallconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/recall/recall_v1connect"
	scopesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/scopes"
	scopesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/scopes/scopesv1connect"

	handler "source-ledger/handlers/recall"
	"source-ledger/internal/access"
	"source-ledger/internal/journal"
	"source-ledger/internal/policy"
	"source-ledger/internal/recall"
	"source-ledger/internal/sourcepolicy"
)

type releaseEmbedder struct{}

func (releaseEmbedder) EmbedQuery(context.Context, string) ([]float64, error) {
	return []float64{1}, nil
}

func TestRecallReleaseDetectsSupersessionWithoutPolicyChange(t *testing.T) {
	ctx := t.Context()
	db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: filepath.Join(t.TempDir(), "ledger.db")})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, initializeLedgerSchema(ctx, db.Primary()))
	defaults := policy.BuiltInDefaults()
	require.NoError(t, policy.NewRegistry(db, defaults).Ensure(ctx, defaults))
	repo := journal.NewSQLiteRepository(db)
	appendEntry := func(id, scope string) {
		_, err := repo.Append(ctx, journal.Entry{ID: id, Scope: scope, Kind: "memory", FacetID: "episode", Body: "certificate"}, nil)
		require.NoError(t, err)
	}
	appendEntry("first", "agent-memory")
	source := recall.NewSQLiteSource(db.Reader()).WithTextSnapshot()
	gate := &access.Gate{
		Service:        access.NewService(access.NewSQLiteRepository(db, db.Reader()), time.Now),
		IsPrivate:      func(context.Context) bool { return true },
		RecallRevision: source.RecallRevision,
		TrustRevision: func(ctx context.Context, scope string) (int64, error) {
			return sourcepolicy.Revision(ctx, db.Reader(), scope)
		},
	}
	mux := http.NewServeMux()
	mux.Handle(recallconnect.NewRecallServiceHandler(handler.NewConnectHandler(recall.NewService(source, releaseEmbedder{}, recall.Config{}), nil), access.ConnectOptions()...))
	mux.Handle(scopesconnect.NewScopesServiceHandler(scopesconnect.UnimplementedScopesServiceHandler{}, access.ConnectOptions()...))
	host := httptest.NewServer(gate.Middleware(mux))
	t.Cleanup(host.Close)
	client := recallconnect.NewRecallServiceClient(host.Client(), host.URL)
	read := func() *connect.Response[recallv1.RecallResponse] {
		resp, err := client.Recall(ctx, connect.NewRequest(&recallv1.RecallRequest{Query: "certificate"}))
		require.NoError(t, err)
		return resp
	}
	initial := read()
	require.Len(t, initial.Msg.GetHits(), 1)
	projection := initial.Header().Get(access.RecallRevisionHeader)
	require.NotEmpty(t, projection)
	check := func() string {
		req := connect.NewRequest(&scopesv1.GetPolicyRequest{})
		req.Header().Set(access.ExpectedOperationHeader, recallconnect.RecallServiceRecallProcedure)
		req.Header().Set(access.ExpectedRevisionHeader, initial.Header().Get(access.RevisionHeader))
		resp, err := scopesconnect.NewScopesServiceClient(host.Client(), host.URL).GetPolicy(ctx, req)
		require.NoError(t, err)
		require.Equal(t, initial.Header().Get(access.RevisionHeader), resp.Header().Get(access.RevisionHeader))
		return resp.Header().Get(access.RecallRevisionHeader)
	}
	require.Equal(t, projection, check())
	appendEntry("other", "team:another")
	require.Equal(t, projection, check())
	_, err = db.ExecContext(ctx, `INSERT INTO marks(id,entry_id,kind,created_at) VALUES ('correction','first','superseded','2026-12-14T00:00:00Z')`)
	require.NoError(t, err)
	current := check()
	require.NotEmpty(t, current)
	require.NotEqual(t, projection, current)
	fresh := read()
	require.Empty(t, fresh.Msg.GetHits())
	require.Equal(t, current, fresh.Header().Get(access.RecallRevisionHeader))
}
