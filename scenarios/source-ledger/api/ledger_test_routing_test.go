package main

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/storage"

	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/dev-routing/v1/routing"
	routingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/dev-routing/v1/routing/routing_v1connect"
	facetsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/facets"
	facetsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/facets/facets_v1connect"
	forestv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/forest"
	forestconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/forest/forest_v1connect"
	journalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/journal"
	journalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/journal/journal_v1connect"
	scopesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/scopes"
	scopesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/scopes/scopesv1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/shared"

	facetsH "source-ledger/handlers/facets"
	forestH "source-ledger/handlers/forest"
	journalH "source-ledger/handlers/journal"
	scopesH "source-ledger/handlers/scopes"
	"source-ledger/internal/access"
	"source-ledger/internal/facets"
	"source-ledger/internal/journal"
	"source-ledger/internal/policy"
	"source-ledger/internal/server"
	"source-ledger/internal/sourcepolicy"
)

func TestDevelopmentLeaseIsolatesJournalFacetForestAndPolicyMutations(t *testing.T) {
	t.Setenv(apihttp.TestModeForceEnableEnv, "1")
	ctx := t.Context()
	root := t.TempDir()
	authorityPath := filepath.Join(root, "authority.db")
	db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: authorityPath})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, initializeLedgerSchema(ctx, db.Primary()))

	defaults := policy.BuiltInDefaults()
	registry := policy.NewRegistry(db, defaults)
	require.NoError(t, registry.Ensure(ctx, defaults))
	facetService := facets.NewService(facets.NewSQLiteRepository(db))
	require.NoError(t, facetService.Seed(ctx))
	ledger := journal.NewService(journal.NewSQLiteRepository(db, db.Reader()), nil, facetService)
	primary, err := ledger.Append(ctx, journal.Entry{Body: "authoritative evidence", Kind: "memory", FacetID: "episode"})
	require.NoError(t, err)
	authorityTarget := defaults.FrontierTarget + 10
	originalPolicy, err := registry.SetOverride(ctx, "", policy.Override{FrontierTarget: &authorityTarget})
	require.NoError(t, err)

	const seededSummary = `INSERT INTO summaries(id,body,facet_id,created_at,depth,generation) VALUES (?,?,?,?,1,1)`
	_, err = db.ExecContext(ctx, seededSummary, "primary-summary", "authoritative summary", "episode", time.Now().Format(time.RFC3339Nano))
	require.NoError(t, err)
	configureLeasedLedger(db, defaults)
	roots := filerouting.New(storage.Paths{
		ConfigDir: filepath.Join(root, "config"), DataDir: filepath.Join(root, "data"),
		CacheDir: filepath.Join(root, "cache"), StateDir: filepath.Join(root, "state"), LogsDir: filepath.Join(root, "logs"),
	})
	accessRepo := access.NewSQLiteRepository(db, db.Reader())
	gate := &access.Gate{
		Service:   access.NewService(accessRepo, time.Now),
		IsPrivate: func(context.Context) bool { return true }, // Synthetic OS-private listener.
		TrustRevision: func(ctx context.Context, scope string) (int64, error) {
			return sourcepolicy.Revision(ctx, db.Reader(), scope)
		},
	}
	app := server.New(server.Deps{Clock: schedule.System()},
		journalH.Module(ledger, nil, nil, sourcepolicy.NewRepository(db, db.Reader())),
		facetsH.Module(db, nil, registry),
		scopesH.Module(db, registry, nil),
		forestH.Module(forestH.NewService(db, nil, defaults.FrontierTarget, registry), nil),
	)
	host := httptest.NewServer(ledgerIngress(app.Handler(), db, roots, gate))
	t.Cleanup(host.Close)
	routing := routingconnect.NewRoutingServiceClient(host.Client(), host.URL)
	journalClient := journalconnect.NewJournalServiceClient(host.Client(), host.URL)
	facetClient := facetsconnect.NewFacetsServiceClient(host.Client(), host.URL)
	forestClient := forestconnect.NewForestServiceClient(host.Client(), host.URL)
	scopeClient := scopesconnect.NewScopesServiceClient(host.Client(), host.URL)

	_, err = journalClient.AppendEntry(ctx, leasedRequest(&journalv1.AppendEntryRequest{Body: "no lease", Kind: "memory"}))
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
	routingLease := "source-ledger-isolation-" + uuid.NewString()
	authorityAlias := filepath.Join(root, "authority-alias.db")
	require.NoError(t, os.Symlink(authorityPath, authorityAlias))
	_, err = routing.InstallTestPool(ctx, connect.NewRequest(&routingv1.InstallTestPoolRequest{
		Dsn: authorityAlias, LeaseId: routingLease, EmptyConfig: true,
	}))
	require.ErrorContains(t, err, "leased database must differ from the authoritative ledger")
	_, err = routing.InstallTestPool(ctx, connect.NewRequest(&routingv1.InstallTestPoolRequest{
		Dsn: filepath.Join(root, "fixture.db"), LeaseId: routingLease, EmptyConfig: true,
	}))
	require.NoError(t, err)
	leaseCtx, err := db.PinTestPool(ctx, routingLease)
	require.NoError(t, err)
	_, err = db.ExecContext(leaseCtx, seededSummary, "leased-summary", "fixture summary", "episode", time.Now().Format(time.RFC3339Nano))
	require.NoError(t, err)

	_, err = journalClient.GetEntry(ctx, leasedRequest(&journalv1.GetEntryRequest{Id: primary.ID}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	captured, err := journalClient.AppendEntry(ctx, leasedRequest(&journalv1.AppendEntryRequest{Body: "test evidence", Kind: "memory", FacetId: "episode"}))
	require.NoError(t, err)
	leaseID := captured.Msg.GetEntry().GetId()
	_, err = facetClient.AssignFacet(ctx, leasedRequest(&facetsv1.AssignFacetRequest{EntryId: leaseID, FacetId: "thread"}))
	require.NoError(t, err)
	_, err = forestClient.RebuildForest(ctx, leasedRequest(&forestv1.RebuildForestRequest{}))
	require.NoError(t, err)

	initialTestPolicy, err := scopeClient.GetPolicy(ctx, leasedRequest(&scopesv1.GetPolicyRequest{}))
	require.NoError(t, err)
	require.EqualValues(t, defaults.FrontierTarget, initialTestPolicy.Msg.GetEffective().GetFrontierTarget())

	target := int32(defaults.FrontierTarget + 1)
	_, err = scopeClient.SetPolicy(ctx, leasedRequest(&scopesv1.SetPolicyRequest{FrontierTarget: &target}))
	require.NoError(t, err)
	testPolicy, err := scopeClient.GetPolicy(ctx, leasedRequest(&scopesv1.GetPolicyRequest{}))
	require.NoError(t, err)
	require.Equal(t, target, testPolicy.Msg.GetEffective().GetFrontierTarget())
	livePolicy, err := scopeClient.GetPolicy(ctx, connect.NewRequest(&scopesv1.GetPolicyRequest{}))
	require.NoError(t, err)
	require.EqualValues(t, originalPolicy.FrontierTarget, livePolicy.Msg.GetEffective().GetFrontierTarget())
	_, err = scopeClient.ReplaceCorpusAccess(ctx, leasedRequest(&scopesv1.ReplaceCorpusAccessRequest{
		Policy: &scopesv1.CorpusAccessPolicy{Mode: string(access.Local), Owner: access.LocalOwner},
		Reason: "exercise the leased ACL writer",
	}))
	require.NoError(t, err)
	revision := int64(0)
	_, err = journalClient.SetSourceTrust(ctx, leasedRequest(&journalv1.SetSourceTrustRequest{
		Target: &sharedv1.TrustTarget{Identifier: &sharedv1.TrustTarget_EntryId{EntryId: leaseID}},
		State:  sharedv1.TrustState_TRUST_STATE_ACCEPTED,
		Reason: "exercise the leased trust writer", ExpectedRevision: &revision,
	}))
	require.NoError(t, err)

	leaseData := ledgerStoreCounts(t, leaseCtx, db)
	authority := ledgerStoreCounts(t, ctx, db)
	require.Equal(t, ledgerCounts{entries: 1, assignments: 2, overrides: 1, accessRevisions: 1, retries: 1, trustRevisions: 1}, leaseData)
	require.Equal(t, ledgerCounts{entries: 1, assignments: 1, summaries: 1, overrides: 1, retries: 1}, authority)
	_, err = journalClient.GetEntry(ctx, connect.NewRequest(&journalv1.GetEntryRequest{Id: leaseID}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	_, err = routing.ClearTestPool(ctx, connect.NewRequest(&routingv1.ClearTestPoolRequest{LeaseId: routingLease}))
	require.NoError(t, err)
	_, err = journalClient.AppendEntry(ctx, leasedRequest(&journalv1.AppendEntryRequest{Body: "cleared lease", Kind: "memory"}))
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
	_, err = ledger.Append(leaseCtx, journal.Entry{Body: "stale lease", Kind: "memory", FacetID: "episode"})
	require.Error(t, err)
	require.Equal(t, authority, ledgerStoreCounts(t, ctx, db))
	require.Zero(t, db.LeaseStats().PrimaryDuringTestModeRequests)
}

func leasedRequest[T any](message *T) *connect.Request[T] {
	req := connect.NewRequest(message)
	req.Header().Set(apihttp.TestModeHeader, apihttp.TestModeValue)
	return req
}

type ledgerCounts struct {
	entries, assignments, summaries, overrides, accessRevisions, retries, trustRevisions int
}

func ledgerStoreCounts(t *testing.T, ctx context.Context, db database.SQLExecutor) ledgerCounts {
	t.Helper()
	var counts ledgerCounts
	require.NoError(t, db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM entries),
		(SELECT COUNT(*) FROM facet_assignments),
		(SELECT COUNT(*) FROM summaries),
		(SELECT COUNT(*) FROM scope_policies),
		(SELECT COUNT(*) FROM corpus_access_revisions),
		(SELECT COUNT(*) FROM journal_retry_queue),
		(SELECT COUNT(*) FROM source_trust_decisions)`).
		Scan(&counts.entries, &counts.assignments, &counts.summaries, &counts.overrides,
			&counts.accessRevisions, &counts.retries, &counts.trustRevisions))
	return counts
}
