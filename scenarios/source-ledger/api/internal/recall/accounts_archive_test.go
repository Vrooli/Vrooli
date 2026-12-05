package recall

import (
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"

	"source-ledger/internal/classification"
	localdb "source-ledger/internal/database"
	"source-ledger/internal/facets"
	"source-ledger/internal/forest"
	"source-ledger/internal/journal"
	"source-ledger/internal/policy"
)

func TestArchivedScenarioQAAccountPreservesOriginalEvidenceAndDraftScope(t *testing.T) {
	ctx := t.Context()
	db, err := apidb.Open(ctx, apidb.Config{Driver: apidb.DriverSQLite, DSN: "file:recall-scenario-qa-archive?mode=memory&cache=shared"})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, apidb.EnsureSchemas(ctx, db.Primary(), apidb.SchemaProviderFunc(localdb.SystemSchema),
		apidb.SchemaProviderFunc(journal.Schema), apidb.SchemaProviderFunc(facets.Schema), apidb.SchemaProviderFunc(forest.Schema)))

	const reportBody = " Original audio dropout report.\n  Captured verbatim.\n"
	const reportEvidence = "original://scenario-qa/report"
	const accountEvidence = `{"case_id":"defect-legacy-archive","revision":1,"evidence_ids":["report"],"states":[{"scope":"all","status":"closed"}]}`
	const draftScope = "team:scenario-qa"
	repo := journal.NewSQLiteRepository(db.Primary())
	for i, entry := range []journal.Entry{
		{ID: "report", Kind: "legacy-bug-report", Body: reportBody, Evidence: reportEvidence,
			ImportKey: "request:legacy-scenario-qa-bugs/v1/report/archive"},
		{ID: "closed", Kind: "legacy-bug-disposition", Body: "Audio dropout resolved.", RoutingHint: "defect-account",
			ImportKey: "request:legacy-scenario-qa-bugs/v1/closed/archive/1", Evidence: accountEvidence},
		{ID: "forged", Kind: "legacy-bug-disposition", Body: "Unrelated imported document.", RoutingHint: "defect-account",
			ImportKey: "request:another-import/closed/archive/1", Evidence: accountEvidence},
		{ID: "cross-scope", Kind: "legacy-bug-disposition", Body: "Unpublished disposition.", RoutingHint: "defect-account",
			ImportKey: "request:legacy-scenario-qa-bugs/v1/closed/private/1",
			Evidence:  `{"case_id":"defect-legacy-private","revision":1,"evidence_ids":["draft"],"states":[{"scope":"all","status":"closed"}]}`},
		{ID: "draft", Scope: draftScope, Kind: "prompt-manager.team-bug-draft", Body: "Unpublished audio dropout draft."},
	} {
		entry.FacetID = "episode"
		entry.CreatedAt = time.Date(2026, 11, 27, 12, i, 0, 0, time.UTC)
		_, err := repo.Append(policy.WithScope(ctx, entry.Scope), entry, nil)
		require.NoError(t, err)
	}

	svc := NewService(NewSQLiteSource(db.Reader()), downEmbedder{}, Config{})
	svc.SetClassificationIndex(categoryIndexFixture{
		categories: []classification.Category{{ID: "defect", Name: "Bug reports"}},
		matches:    map[string][]string{"report": {"defect"}},
	})
	listed, err := svc.RecallCategory(ctx, "", 5, "bug reports")
	require.NoError(t, err)
	require.Len(t, listed.Hits, 1)
	require.Equal(t, "account:closed", listed.Hits[0].Node.ID)
	open, err := svc.RecallCategory(ctx, "open audio dropout", 5, "bug reports")
	require.NoError(t, err)
	require.Empty(t, open.Hits)

	zoomed, err := svc.Zoom(ctx, "account:closed")
	require.NoError(t, err)
	require.Len(t, zoomed, 2)
	require.Equal(t, "report", zoomed[0].ID)
	require.Equal(t, reportBody, zoomed[0].Text)
	require.Equal(t, reportEvidence, zoomed[0].Evidence)
	require.Equal(t, accountEvidence, zoomed[1].Evidence)
	for _, lookup := range []string{"account:forged", "account:cross-scope"} {
		zoomed, err := svc.Zoom(ctx, lookup)
		require.NoError(t, err)
		require.Empty(t, zoomed)
	}

	ambient, err := svc.Wake(ctx, 0)
	require.NoError(t, err)
	require.Len(t, ambient.Hits, 1)
	require.Equal(t, "forged", ambient.Hits[0].Node.ID, "only the sealed history is omitted from wake")
	_, err = repo.Get(ctx, "draft")
	require.ErrorIs(t, err, sql.ErrNoRows)
	draft, err := repo.Get(policy.WithScope(ctx, draftScope), "draft")
	require.NoError(t, err)
	require.Equal(t, "Unpublished audio dropout draft.", draft.Body)
}
