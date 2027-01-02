package journal

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"source-ledger/internal/facets"
	"source-ledger/internal/inference"
	"source-ledger/internal/policy"

	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
)

func TestAppendRollsBackEvidenceAndExplicitFacetIfOutboxWriteFails(t *testing.T) {
	repo := journalDB(t)
	ctx := t.Context()
	require.NoError(t, apidb.EnsureSchemas(ctx, repo.db, apidb.SchemaProviderFunc(facets.Schema)))
	facetRepo := facets.NewSQLiteRepository(repo.db)
	require.NoError(t, facetRepo.Seed(ctx))
	service := NewService(repo, nil, facets.NewService(facetRepo))
	_, err := repo.db.ExecContext(ctx, `CREATE TRIGGER reject_outbox BEFORE INSERT ON journal_retry_queue
BEGIN SELECT RAISE(ABORT,'outbox unavailable'); END`)
	require.NoError(t, err)

	_, err = service.Append(ctx, Entry{Body: "atomic evidence", FacetID: "episode"})
	require.ErrorContains(t, err, "outbox unavailable")
	for _, table := range []string{"entries", "facet_assignments", "facet_texts", "journal_entry_positions", "journal_retry_queue"} {
		var count int
		require.NoError(t, repo.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+table).Scan(&count))
		require.Zero(t, count, table)
	}
}

func TestLegacyEnrichmentRecoveryIsIdempotentAndRoundRobinsScopes(t *testing.T) {
	repo := journalDB(t)
	ctx := t.Context()
	require.NoError(t, apidb.EnsureSchemas(ctx, repo.db, apidb.SchemaProviderFunc(facets.Schema)))
	_, err := repo.db.ExecContext(ctx, `CREATE TABLE scopes(id TEXT PRIMARY KEY);
INSERT INTO scopes(id) VALUES ('agent-memory'),('team-a'),('team-b')`)
	require.NoError(t, err)
	for _, scope := range []string{"agent-memory", "team-a", "team-b", "unregistered"} {
		_, err := repo.Append(ctx, Entry{
			Scope: scope, Kind: "memory", Body: "older capture", FacetID: UnclassifiedFacet,
			FacetTexts: []FacetText{{Kind: TopicFacetKind, Text: "older capture"}},
		}, nil)
		require.NoError(t, err)
	}

	require.NoError(t, RecoverEnrichment(ctx, repo.db.(*sql.DB)))
	require.NoError(t, RecoverEnrichment(ctx, repo.db.(*sql.DB)))
	var previous string
	for _, expected := range []string{"agent-memory", "team-a", "team-b", "agent-memory"} {
		next, err := repo.NextEnrichmentScope(ctx, previous)
		require.NoError(t, err)
		require.Equal(t, expected, next)
		status, err := repo.EnrichmentLiveness(policy.WithScope(ctx, next))
		require.NoError(t, err)
		require.EqualValues(t, 1, status.PendingEmbeddings)
		require.EqualValues(t, 1, status.PendingClassifications)
		previous = next
	}
}

type classifyWithSideEffect struct {
	classify func(context.Context) (string, error)
}

func (c classifyWithSideEffect) Classify(ctx context.Context, _ string) (string, error) {
	return c.classify(ctx)
}

func (classifyWithSideEffect) Embed(context.Context, string, inference.EmbeddingTask) ([]float64, error) {
	return []float64{1}, nil
}

func (classifyWithSideEffect) Summarize(context.Context, string) (string, error) { return "", nil }

func TestClassificationRetryPreservesManualAssignmentMadeDuringInference(t *testing.T) {
	repo := journalDB(t)
	ctx := t.Context()
	require.NoError(t, apidb.EnsureSchemas(ctx, repo.db, apidb.SchemaProviderFunc(facets.Schema)))
	facetRepo := facets.NewSQLiteRepository(repo.db)
	facetService := facets.NewService(facetRepo)
	require.NoError(t, facetRepo.Seed(ctx))
	entry, err := NewService(repo, nil, facetService).Append(ctx, Entry{Kind: "memory", Body: "classify this"})
	require.NoError(t, err)

	client := classifyWithSideEffect{classify: func(callCtx context.Context) (string, error) {
		err := facetService.Assign(callCtx, entry.ID, "standing-rule", "operator")
		return "episode", err
	}}
	service := NewService(repo, client, facetService)
	result, err := service.ProcessClassificationRetries(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, RetryResult{AlreadyResolved: 1}, result)
	history, err := facetRepo.Assignments(ctx, entry.ID)
	require.NoError(t, err)
	require.Len(t, history, 1)
	require.Equal(t, "operator", history[0].ActorID)
}

func TestQuarantinedEvidenceAndDerivedAccountWaitWithoutDiscardingJobs(t *testing.T) {
	repo := journalDB(t)
	ctx := t.Context()
	require.NoError(t, apidb.EnsureSchemas(ctx, repo.db, apidb.SchemaProviderFunc(facets.Schema)))
	service := NewService(repo, nil)
	result, err := service.Append(ctx, Entry{ID: "source", Body: "held evidence", Kind: "memory"})
	require.NoError(t, err)
	_, err = service.Append(ctx, Entry{
		ID: "derived", Body: "case account", Kind: "memory", RoutingHint: "defect-account",
		Evidence: `{"evidence_ids":["source"]}`,
	})
	require.NoError(t, err)
	_, err = repo.db.ExecContext(ctx, `INSERT INTO entry_source_trust(entry_id,scope,state) VALUES(?,?,4)`,
		result.ID, result.Scope)
	require.NoError(t, err)

	for _, id := range []string{"source", "derived"} {
		eligible, err := repo.EnrichmentEligible(ctx, id)
		require.NoError(t, err)
		require.False(t, eligible)
	}
	embeddings, err := repo.EmbeddingRetries(ctx, 10)
	require.NoError(t, err)
	require.Empty(t, embeddings)
	classifications, err := repo.ClassificationRetries(ctx, 10)
	require.NoError(t, err)
	require.Empty(t, classifications)

	_, err = repo.db.ExecContext(ctx, `DELETE FROM entry_source_trust WHERE entry_id=?`, result.ID)
	require.NoError(t, err)
	embeddings, err = repo.EmbeddingRetries(ctx, 10)
	require.NoError(t, err)
	require.Len(t, embeddings, 2)
	classifications, err = repo.ClassificationRetries(ctx, 10)
	require.NoError(t, err)
	require.Len(t, classifications, 2)
}

func TestLegacyRetryMigrationKeepsQueuedRowsDue(t *testing.T) {
	repo := journalDB(t)
	ctx := t.Context()
	entry, err := repo.Append(ctx, Entry{
		Body: "legacy retry", FacetID: UnclassifiedFacet,
		FacetTexts: []FacetText{{Kind: TopicFacetKind, Text: "legacy retry"}},
	}, nil)
	require.NoError(t, err)
	_, err = repo.db.ExecContext(ctx, `
DROP TABLE journal_retry_queue;
CREATE TABLE journal_retry_queue (
 id TEXT PRIMARY KEY, entry_id TEXT NOT NULL REFERENCES entries(id), reason TEXT NOT NULL, created_at TEXT NOT NULL
);
INSERT INTO journal_retry_queue VALUES ('legacy-work',?,'embed',?);`,
		entry.ID, entry.CreatedAt.Format(time.RFC3339Nano))
	require.NoError(t, err)

	require.NoError(t, EnsureMigrations(ctx, repo.db.(*sql.DB)))
	require.NoError(t, EnsureMigrations(ctx, repo.db.(*sql.DB)))
	var id string
	var attempts, due int64
	require.NoError(t, repo.db.QueryRowContext(ctx, `SELECT id,attempts,next_attempt_at FROM journal_retry_queue`).Scan(&id, &attempts, &due))
	require.Equal(t, "legacy-work", id)
	require.Zero(t, attempts)
	require.Zero(t, due)
	items, err := repo.EmbeddingRetries(ctx, 10)
	require.NoError(t, err)
	require.Len(t, items, 1)
	require.Equal(t, entry.ID, items[0].Entry.ID)
}
