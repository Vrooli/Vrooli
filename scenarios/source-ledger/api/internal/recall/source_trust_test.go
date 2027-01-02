package recall

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/shared"

	"source-ledger/internal/classification"
	localdb "source-ledger/internal/database"
	"source-ledger/internal/facets"
	"source-ledger/internal/forest"
	"source-ledger/internal/journal"
	"source-ledger/internal/policy"
	"source-ledger/internal/sourcepolicy"
)

const (
	disputed    = sharedv1.TrustState_TRUST_STATE_DISPUTED
	accepted    = sharedv1.TrustState_TRUST_STATE_ACCEPTED
	unreviewed  = sharedv1.TrustState_TRUST_STATE_UNREVIEWED
	quarantined = sharedv1.TrustState_TRUST_STATE_QUARANTINED
)

func newTrustFixture(t *testing.T) *sql.DB {
	t.Helper()
	ctx := context.Background()
	routed, err := apidb.Open(ctx, apidb.Config{Driver: apidb.DriverSQLite, DSN: "file:" + t.Name() + "?mode=memory&cache=shared"})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, routed.Close()) })
	db := routed.Primary()
	require.NoError(t, apidb.EnsureSchemas(ctx, db, apidb.SchemaProviderFunc(localdb.SystemSchema),
		apidb.SchemaProviderFunc(journal.Schema), apidb.SchemaProviderFunc(facets.Schema), apidb.SchemaProviderFunc(forest.Schema), apidb.SchemaProviderFunc(Schema)))
	return db
}

func TestQuarantineRemovesAffectedAncestorsAndRetainsEvidenceForAudit(t *testing.T) {
	db := newTrustFixture(t)
	ctx := policy.WithScope(context.Background(), "team-main")
	repo := journal.NewSQLiteRepository(db)
	canopy := forest.NewSQLiteRepository(db)
	query := NewSQLiteSource(db).WithTextSnapshot()
	trust := sourcepolicy.NewRepository(db)
	for _, e := range []journal.Entry{
		{ID: "withdrawn", Source: sourcepolicy.Reference{SourceID: "authority", ArtifactURI: "urn:certificate", ArtifactVersion: "v1", EvidenceChainID: "certificate-v1"}},
		{ID: "copied", Source: sourcepolicy.Reference{SourceID: "website", EvidenceChainID: "certificate-v1"}},
		{ID: "account", RoutingHint: "defect-account", Evidence: `{"evidence_ids":["withdrawn"]}`},
		{ID: "new-version", Source: sourcepolicy.Reference{SourceID: "authority", ArtifactURI: "urn:certificate", ArtifactVersion: "v2"}},
		{ID: "independent"},
		{ID: "other-leaf", Scope: "team-other", Source: sourcepolicy.Reference{SourceID: "authority", ArtifactURI: "urn:certificate", ArtifactVersion: "v1", EvidenceChainID: "certificate-v1"}},
	} {
		e.Body, e.Kind, e.FacetID = e.ID, "test", "unclassified"
		if e.Scope == "" {
			e.Scope = "team-main"
		}
		_, err := repo.Append(ctx, e, nil)
		require.NoError(t, err)
	}
	create := func(id, a, b, bKind string) {
		t.Helper()
		_, err := canopy.CreateSummary(ctx, forest.Summary{ID: id, Body: id, FacetID: "unclassified"}, []forest.Edge{{ChildID: a, ChildKind: "entry"}, {ChildID: b, ChildKind: bKind}})
		require.NoError(t, err)
	}
	create("bad-child", "withdrawn", "copied", "entry")
	create("bad-parent", "account", "bad-child", "summary")
	create("unaffected", "new-version", "independent", "entry")
	before, err := query.TextNodes(ctx)
	require.NoError(t, err)
	require.Len(t, before, 8)
	for _, node := range before {
		if node.ID == "bad-child" {
			require.ElementsMatch(t, []string{"withdrawn", "copied"}, node.CitationIDs)
		}
	}
	target := sourcepolicy.Target{Kind: "chain", ID: "certificate-v1"}
	decision, invalidated, err := trust.Set(ctx, "team-main", sourcepolicy.Decision{Target: target, State: disputed, Reason: "conflicting evidence", Reviewer: "reviewer"}, 0)
	require.NoError(t, err)
	require.EqualValues(t, 1, decision.Revision)
	require.Zero(t, invalidated)
	afterDispute, err := query.TextNodes(ctx)
	require.NoError(t, err)
	for _, n := range afterDispute {
		switch n.ID {
		case "withdrawn", "copied", "account", "bad-child", "bad-parent":
			require.Equal(t, disputed, n.Trust, n.ID)
		}
	}

	decision, invalidated, err = trust.Set(ctx, "team-main", sourcepolicy.Decision{Target: target, State: quarantined, Reason: "certificate withdrawn", Reviewer: "reviewer"}, 1)
	require.NoError(t, err)
	require.EqualValues(t, 2, decision.Revision)
	require.Equal(t, 2, invalidated)
	after, err := query.TextNodes(ctx)
	require.NoError(t, err)
	ids := make([]string, 0, len(after))
	for _, n := range after {
		ids = append(ids, n.ID)
	}
	require.ElementsMatch(t, []string{"new-version", "independent", "unaffected"}, ids)
	ambient, err := query.AmbientNodes(ctx, 4)
	require.NoError(t, err)
	require.Len(t, ambient, 1)
	require.Equal(t, "unaffected", ambient[0].ID)
	categorized, err := query.CategoryNodes(ctx, map[string][]string{"withdrawn": {"test"}, "account": {"test"}, "new-version": {"test"}})
	require.NoError(t, err)
	require.Len(t, categorized, 1)
	require.Equal(t, "new-version", categorized[0].ID)

	_, err = canopy.CreateSummary(ctx, forest.Summary{ID: "inflight"}, []forest.Edge{{ChildID: "withdrawn", ChildKind: "entry"}, {ChildID: "bad-child", ChildKind: "summary"}})
	require.ErrorIs(t, err, forest.ErrCandidateChanged)
	_, err = repo.Get(journal.WithVisibleEvidence(ctx), "withdrawn")
	require.ErrorIs(t, err, sql.ErrNoRows)
	_, err = repo.Get(journal.WithVisibleEvidence(ctx), "account")
	require.ErrorIs(t, err, sql.ErrNoRows)
	audited, err := repo.Get(ctx, "withdrawn")
	require.NoError(t, err)
	require.Equal(t, quarantined, audited.Trust)
	require.Equal(t, "v1", audited.Source.ArtifactVersion)
	_, err = db.Exec(`UPDATE journal_source_references SET author='new' WHERE entry_id='withdrawn'`)
	require.ErrorContains(t, err, "immutable")
	_, err = db.Exec(`DELETE FROM source_trust_decisions`)
	require.ErrorContains(t, err, "immutable")

	other, err := query.TextNodes(policy.WithScope(context.Background(), "team-other"))
	require.NoError(t, err)
	require.Len(t, other, 1)
	require.Equal(t, unreviewed, other[0].Trust)
	_, _, err = trust.Set(ctx, "team-main", sourcepolicy.Decision{Target: target, State: unreviewed, Reviewer: "reviewer", Reason: "lift quarantine"}, 1)
	require.ErrorIs(t, err, sourcepolicy.ErrConflict)
	_, _, err = trust.Set(ctx, "team-main", sourcepolicy.Decision{Target: target, State: unreviewed, Reviewer: "reviewer", Reason: "lift quarantine"}, 2)
	require.NoError(t, err)
	history, latest, err := trust.List(ctx, "team-main", 1, 1)
	require.NoError(t, err)
	require.EqualValues(t, 3, latest)
	require.Len(t, history, 1)
	require.Equal(t, "certificate withdrawn", history[0].Reason)
	restored, err := query.TextNodes(ctx)
	require.NoError(t, err)
	require.Len(t, restored, 6)
}

func TestAcceptedPublisherCannotBeImpersonatedAndQuarantineAppliesToNewWrites(t *testing.T) {
	db := newTrustFixture(t)
	ctx := context.Background()
	repo := journal.NewSQLiteRepository(db)
	trust := sourcepolicy.NewRepository(db)
	principal := identity.Principal{Kind: identity.ActorHuman, Subject: "same-subject", Issuer: "issuer-one", Source: identity.SourceScenarioAuthenticator, Verified: true}
	publisher := sourcepolicy.SubmitterFromContext(identity.WithPrincipal(ctx, principal), "")
	principal.Issuer = "issuer-two"
	other := sourcepolicy.SubmitterFromContext(identity.WithPrincipal(ctx, principal), "")
	require.NotEqual(t, publisher.PrincipalID, other.PrincipalID)
	target := sourcepolicy.Target{Kind: "publisher", ID: publisher.PrincipalID}
	_, _, err := trust.Set(ctx, "agent-memory", sourcepolicy.Decision{Target: target, State: accepted, Reason: "validated publisher", Reviewer: "reviewer"}, 0)
	require.NoError(t, err)
	ref := sourcepolicy.Reference{SourceID: publisher.PrincipalID}
	for _, observed := range []struct {
		writer sourcepolicy.Submitter
		want   sharedv1.TrustState
	}{
		{publisher, accepted}, {other, unreviewed}, {sourcepolicy.Submitter{}, unreviewed},
	} {
		e, err := repo.Append(ctx, journal.Entry{Body: "claim", Kind: "test", FacetID: "unclassified", Source: ref, Submitter: observed.writer}, nil)
		require.NoError(t, err)
		require.Equal(t, observed.want, e.Trust)
		e, err = repo.Get(ctx, e.ID)
		require.NoError(t, err)
		require.Equal(t, observed.writer, e.Submitter)
		require.Equal(t, observed.want, e.Trust)
	}
	imported, err := repo.Append(ctx, journal.Entry{Body: "imported claim", Kind: "test", FacetID: "unclassified",
		ImportKey: "external-import", Source: ref, Submitter: publisher}, nil)
	require.NoError(t, err)
	require.Equal(t, unreviewed, imported.Trust)
	_, _, err = trust.Set(ctx, "agent-memory", sourcepolicy.Decision{Target: target, State: quarantined, Reason: "publisher suspended", Reviewer: "reviewer"}, 1)
	require.NoError(t, err)
	e, err := repo.Append(ctx, journal.Entry{Body: "new claim", Kind: "test", FacetID: "unclassified", Submitter: publisher}, nil)
	require.NoError(t, err)
	require.Equal(t, quarantined, e.Trust)
	_, err = repo.Get(journal.WithVisibleEvidence(ctx), e.ID)
	require.ErrorIs(t, err, sql.ErrNoRows)
}

func TestSourceTrustRanksReviewedEvidenceAndDeduplicatesEvidenceChains(t *testing.T) {
	nodes := source{
		{ID: "disputed", EntryID: "disputed", Text: "supplier certificate", Trust: disputed},
		{ID: "copy", EntryID: "copy", Text: "supplier certificate", Trust: unreviewed, Source: sourcepolicy.Reference{EvidenceChainID: "one"}},
		{ID: "reviewed", EntryID: "reviewed", Text: "supplier certificate", Trust: accepted, Source: sourcepolicy.Reference{EvidenceChainID: "one"}},
		{ID: "independent", EntryID: "independent", Text: "supplier certificate", Trust: unreviewed},
	}
	service := NewService(nodes, downEmbedder{}, Config{})
	hits, err := service.Recall(context.Background(), "supplier certificate", 10)
	require.NoError(t, err)
	require.Len(t, hits.Hits, 3)
	require.Equal(t, "reviewed", hits.Hits[0].Node.ID)
	require.Equal(t, "independent", hits.Hits[1].Node.ID)
	require.Equal(t, "disputed", hits.Hits[2].Node.ID)
}

type withdrawingSource struct {
	*SQLiteSource
	withdraw func()
}

func (s withdrawingSource) TextNodesWithStats(ctx context.Context) ([]Node, TextSnapshotStats, error) {
	nodes, stats, err := s.SQLiteSource.TextNodesWithStats(ctx)
	s.withdraw()
	return nodes, stats, err
}

func (s withdrawingSource) CategoryNodes(ctx context.Context, matches map[string][]string) ([]Node, error) {
	nodes, err := s.SQLiteSource.CategoryNodes(ctx, matches)
	s.withdraw()
	return nodes, err
}

func TestRecallRejectsHitsQuarantinedAfterProjection(t *testing.T) {
	for _, mode := range []string{"warm projection", "category listing"} {
		t.Run(mode, func(t *testing.T) {
			db := newTrustFixture(t)
			ctx := policy.WithScope(t.Context(), "team-main")
			_, err := journal.NewSQLiteRepository(db).Append(ctx, journal.Entry{ID: "withdrawn", Scope: "team-main", Body: "certificate", Kind: "test", FacetID: "unclassified", Source: sourcepolicy.Reference{SourceID: "authority", EvidenceChainID: "certificate-v1"}}, nil)
			require.NoError(t, err)
			source := NewSQLiteSource(db).WithTextSnapshot()
			embed := queryFixture(func(string) ([]float64, error) { return []float64{1}, nil })
			read := func(src Source) (Result, error) {
				svc := NewService(src, embed, Config{})
				if mode == "category listing" {
					svc.SetClassificationIndex(categoryIndexFixture{
						categories: []classification.Category{{ID: "defect", Name: "Defects"}},
						matches:    map[string][]string{"withdrawn": {"defect"}},
					})
					return svc.RecallCategory(ctx, "", 1, "Defects")
				}
				return svc.Recall(ctx, "certificate", 1)
			}
			warm, err := read(source)
			require.NoError(t, err)
			require.Len(t, warm.Hits, 1)
			withdrawing := withdrawingSource{source, func() {
				_, _, err := sourcepolicy.NewRepository(db).Set(ctx, "team-main", sourcepolicy.Decision{Target: sourcepolicy.Target{Kind: "chain", ID: "certificate-v1"}, State: quarantined, Reason: "withdrawn", Reviewer: "reviewer"}, 0)
				require.NoError(t, err)
			}}
			stale, err := read(withdrawing)
			require.Empty(t, stale.Hits)
			require.ErrorIs(t, err, ErrSnapshotChanged)
			current, err := read(source)
			require.NoError(t, err)
			require.Empty(t, current.Hits)

		})
	}
}
