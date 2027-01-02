package journal

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	localdb "source-ledger/internal/database"
	"source-ledger/internal/facets"
	"source-ledger/internal/inference"
	"source-ledger/internal/testutil/mocks"

	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
	db "github.com/vrooli/api-core/databasetest"
)

func journalDB(t *testing.T) *SQLiteRepository {
	t.Helper()
	d := db.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), d, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(Schema)))
	return NewSQLiteRepository(d)
}

func TestAppendPreservesWriteOrderAndFacetEmbeddings(t *testing.T) { // [REQ:VMEM-P0-001] [REQ:VMEM-P0-002] [REQ:VMEM-P1-005]
	repo := journalDB(t)
	client := &mocks.FakeInference{ClassifyOut: "project", EmbedOut: []float64{0.1, 0.2}}
	svc := NewService(repo, client)
	for _, body := range []string{"first", "second", "third"} {
		_, err := svc.Append(context.Background(), Entry{Body: body, Kind: "memory"})
		require.NoError(t, err)
	}
	entries, err := repo.List(context.Background(), 10)
	require.NoError(t, err)
	require.Len(t, entries, 3)
	for i, body := range []string{"first", "second", "third"} {
		require.Equal(t, body, entries[i].Body)
		require.NotEmpty(t, entries[i].ID)
		require.Len(t, entries[i].FacetTexts, 1)
	}
}

// An entry is embedded once, as its body. The rule and entities views this
// replaced were the body behind a fixed prefix (0.97-0.99 cosine to the topic
// vector on real data), so each append cost three embedding calls for no recall.
func TestEnrichmentEmbedsEachEntryOnce(t *testing.T) { // [REQ:VMEM-P1-005]
	repo := journalDB(t)
	client := &mocks.FakeInference{ClassifyOut: "episode", EmbedOut: []float64{0.1, 0.2}}
	entry, err := NewService(repo, client).Append(context.Background(), Entry{Body: "one memory", Kind: "memory"})
	require.NoError(t, err)
	require.Len(t, entry.FacetTexts, 1)
	require.Equal(t, TopicFacetKind, entry.FacetTexts[0].Kind)
	require.Equal(t, "one memory", entry.FacetTexts[0].Text)
	require.Empty(t, client.EmbedTasks)
	require.Empty(t, entry.FacetTexts[0].Vector)
	svc := NewService(repo, client)
	for pass := 0; pass < 2; pass++ {
		_, err := svc.ProcessEmbeddingRetries(t.Context(), 10)
		require.NoError(t, err)
	}
	require.Len(t, client.EmbedTasks, 1)
}

func TestClassifierFailureStillAppendsUnclassifiedEntry(t *testing.T) { // [REQ:VMEM-P0-002]
	repo := journalDB(t)
	client := &mocks.FakeInference{ClassifyErr: errors.New("gateway unavailable"), EmbedOut: []float64{1}}
	entry, err := NewService(repo, client).Append(context.Background(), Entry{Body: "never lose this", Kind: "memory"})
	require.NoError(t, err)
	require.Equal(t, UnclassifiedFacet, entry.FacetID)
	stored, err := repo.Get(context.Background(), entry.ID)
	require.NoError(t, err)
	require.Equal(t, UnclassifiedFacet, stored.FacetID)
	var queuedEntryID, reason string
	require.NoError(t, repo.db.QueryRowContext(context.Background(), `SELECT entry_id, reason FROM journal_retry_queue WHERE reason='classify'`).Scan(&queuedEntryID, &reason))
	require.Equal(t, entry.ID, queuedEntryID)
	require.Equal(t, "classify", reason)
}

type contextualTestInference struct{ kind string }

func (f *contextualTestInference) Classify(context.Context, string) (string, error) {
	return "thread", nil
}

func (f *contextualTestInference) ClassifyEntry(_ context.Context, _ string, kind string) (string, error) {
	f.kind = kind
	return "episode", nil
}

func (*contextualTestInference) Embed(context.Context, string, inference.EmbeddingTask) ([]float64, error) {
	return []float64{1}, nil
}
func (*contextualTestInference) Summarize(context.Context, string) (string, error) { return "", nil }

func TestEnrichmentPassesValidatedEntryKindToContextualClassifier(t *testing.T) {
	repo := journalDB(t)
	require.NoError(t, apidb.EnsureSchemas(t.Context(), repo.db, apidb.SchemaProviderFunc(facets.Schema)))
	facetsRepo := facets.NewSQLiteRepository(repo.db)
	require.NoError(t, facetsRepo.Seed(t.Context()))
	client := &contextualTestInference{}
	service := NewService(repo, client, facets.NewService(facetsRepo))
	entry, err := service.Append(t.Context(), Entry{Body: "Trigger: request\nApproach: work\nEvidence: tests\nOutcome: done", Kind: "work-record"})
	require.NoError(t, err)
	require.Empty(t, client.kind)
	require.Equal(t, UnclassifiedFacet, entry.FacetID)
	_, err = service.ProcessClassificationRetries(t.Context(), 10)
	require.NoError(t, err)
	require.Equal(t, "work-record", client.kind)
	assignments, err := facetsRepo.Assignments(t.Context(), entry.ID)
	require.NoError(t, err)
	require.Len(t, assignments, 1)
	require.Equal(t, "episode", assignments[0].FacetID)
}

func TestAppendPreservesExplicitFacetForDeterministicImports(t *testing.T) {
	repo := journalDB(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), repo.db, apidb.SchemaProviderFunc(facets.Schema)))
	facetRepo := facets.NewSQLiteRepository(repo.db)
	require.NoError(t, facetRepo.Seed(context.Background()))
	svc := NewService(repo, &mocks.FakeInference{ClassifyOut: "episode", EmbedOut: []float64{1}}, facets.NewService(facetRepo))

	entry, err := svc.Append(context.Background(), Entry{Body: `{"decision":"keep"}`, Scope: "agent-memory", FacetID: "standing-rule"})
	require.NoError(t, err)
	require.Equal(t, "standing-rule", entry.FacetID)
	stored, err := repo.Get(context.Background(), entry.ID)
	require.NoError(t, err)
	require.Equal(t, "standing-rule", stored.FacetID)
}

func TestRepositoryExposesNoMutationMethods(t *testing.T) { // [REQ:VMEM-P0-001]
	typ := reflect.TypeOf((*Repository)(nil)).Elem()
	for i := 0; i < typ.NumMethod(); i++ {
		name := typ.Method(i).Name
		require.NotContains(t, name, "Update")
		require.NotContains(t, name, "Delete")
	}
}

func TestProcessClassificationRetriesAppendsFacetAssignmentAndAcknowledgesQueue(t *testing.T) {
	d := db.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), d, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(Schema), apidb.SchemaProviderFunc(facets.Schema)))
	repo := NewSQLiteRepository(d)
	fr := facets.NewSQLiteRepository(d)
	require.NoError(t, fr.Seed(context.Background()))
	failing := &mocks.FakeInference{ClassifyErr: errors.New("unavailable"), EmbedOut: []float64{1}}
	entry, err := NewService(repo, failing, facets.NewService(fr)).Append(context.Background(), Entry{Body: "keep this rule", Kind: "memory"})
	require.NoError(t, err)
	require.Equal(t, UnclassifiedFacet, entry.FacetID)

	result, err := NewService(repo, &mocks.FakeInference{ClassifyOut: "standing-rule"}, facets.NewService(fr)).ProcessClassificationRetries(context.Background(), 10)
	require.NoError(t, err)
	require.Equal(t, 1, result.Processed)
	assignments, err := fr.Assignments(context.Background(), entry.ID)
	require.NoError(t, err)
	require.Len(t, assignments, 1)
	require.Equal(t, "standing-rule", assignments[0].FacetID)
	var queued int
	require.NoError(t, d.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM journal_retry_queue WHERE reason='classify'`).Scan(&queued))
	require.Zero(t, queued)
	stored, err := repo.Get(context.Background(), entry.ID)
	require.NoError(t, err)
	require.Equal(t, UnclassifiedFacet, stored.FacetID, "entry rows remain immutable; facet history owns retry correction")
}

func TestProcessEmbeddingRetriesRestoresMissingVectorAndAcknowledgesQueue(t *testing.T) {
	d := db.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), d, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(Schema)))
	repo := NewSQLiteRepository(d)
	failing := &mocks.FakeInference{ClassifyOut: "episode", EmbedErr: errors.New("unavailable")}
	entry, err := NewService(repo, failing).Append(context.Background(), Entry{Body: "recover vectors", Kind: "memory"})
	require.NoError(t, err)
	require.Len(t, entry.FacetTexts, 1)
	var pending int
	require.NoError(t, d.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM journal_retry_queue WHERE entry_id=? AND reason='embed'`, entry.ID).Scan(&pending))
	require.Equal(t, 1, pending, "a failed Embed invocation leaves a durable missing-vector retry")
	result, err := NewService(repo, &mocks.FakeInference{EmbedOut: []float64{0.1, 0.2}}).ProcessEmbeddingRetries(context.Background(), 10)
	require.NoError(t, err)
	require.Equal(t, 1, result.Processed)
	var vectors, queued int
	require.NoError(t, d.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM embeddings`).Scan(&vectors))
	require.Equal(t, 1, vectors)
	require.NoError(t, d.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM journal_retry_queue WHERE reason='embed'`).Scan(&queued))
	require.Zero(t, queued)
}

type ruleTestInference struct{ classifyCalls int }

func (f *ruleTestInference) Classify(context.Context, string) (string, error) {
	f.classifyCalls++
	return "gotcha", nil
}

func (*ruleTestInference) Embed(context.Context, string, inference.EmbeddingTask) ([]float64, error) {
	return []float64{1, 0}, nil
}
func (*ruleTestInference) Summarize(context.Context, string) (string, error) { return "", nil }

func TestRuleMatchAssignsWithoutCallingClassifierAndRecordsProvenance(t *testing.T) {
	d := db.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), d, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(Schema), apidb.SchemaProviderFunc(facets.Schema)))
	repo := NewSQLiteRepository(d)
	fr := facets.NewSQLiteRepository(d)
	require.NoError(t, fr.Seed(context.Background()))
	rule, err := fr.CreateRule(context.Background(), facets.Rule{ID: "source-episode", Priority: 1, FacetID: "episode", SourceRuntime: "swarm-manager"})
	require.NoError(t, err)
	_, err = fr.DryRunRule(context.Background(), rule.ID)
	require.NoError(t, err)
	require.NoError(t, fr.EnableRule(context.Background(), rule.ID))
	client := &ruleTestInference{}
	entry, err := NewService(repo, client, facets.NewService(fr)).Append(context.Background(), Entry{Body: "imported work", Kind: "work-record", Attribution: Attribution{SourceRuntime: "swarm-manager"}})
	require.NoError(t, err)
	require.Equal(t, "episode", entry.FacetID)
	require.Zero(t, client.classifyCalls)
	assignments, err := fr.Assignments(context.Background(), entry.ID)
	require.NoError(t, err)
	require.Len(t, assignments, 1)
	require.Equal(t, "rule:source-episode", assignments[0].ActorID)
}

type slowAppendInference struct {
	mocks.FakeInference
	calls int
}

func (f *slowAppendInference) Classify(ctx context.Context, _ string) (string, error) {
	f.calls++
	<-ctx.Done()
	return "", ctx.Err()
}

func (f *slowAppendInference) Embed(ctx context.Context, _ string, _ inference.EmbeddingTask) ([]float64, error) {
	f.calls++
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestAppendNeverCallsInferenceAndPersistsRetry(t *testing.T) {
	repo := journalDB(t)
	for _, facet := range []string{"", "episode"} {
		t.Run("facet="+facet, func(t *testing.T) {
			client := &slowAppendInference{}
			entry, err := NewService(repo, client).Append(context.Background(), Entry{Body: "Durable despite slow providers", FacetID: facet, Kind: "work-record"})
			require.NoError(t, err)
			require.Zero(t, client.calls, "append must perform no model work")
			stored, err := repo.Get(context.Background(), entry.ID)
			require.NoError(t, err)
			require.Equal(t, entry.Body, stored.Body)
			var queued int
			require.NoError(t, repo.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM journal_retry_queue WHERE entry_id=?`, entry.ID).Scan(&queued))
			if facet == "" {
				require.Equal(t, 2, queued)
			} else {
				require.Equal(t, 1, queued)
			}
		})
	}
}

type recordingRetryInference struct {
	texts []string
	fail  string
}

func (f *recordingRetryInference) Classify(context.Context, string) (string, error) {
	return "episode", nil
}
func (f *recordingRetryInference) Summarize(context.Context, string) (string, error) { return "", nil }
func (f *recordingRetryInference) Embed(_ context.Context, text string, _ inference.EmbeddingTask) ([]float64, error) {
	f.texts = append(f.texts, text)
	if text == f.fail {
		return nil, errors.New("unavailable")
	}
	return []float64{1, 2}, nil
}

func TestEmbeddingRetrySkipsExistingVectorsAndMovesFailureBehindOtherWork(t *testing.T) {
	repo := journalDB(t)
	ctx := context.Background()
	first := Entry{ID: "first", Scope: "agent-memory", Body: "first", FacetID: "episode", CreatedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), FacetTexts: []FacetText{{ID: "f1", Kind: "topic", Text: "already", Vector: []float64{1}}, {ID: "f2", Kind: "rule", Text: "fail"}}}
	second := Entry{ID: "second", Scope: "agent-memory", Body: "second", FacetID: "episode", CreatedAt: first.CreatedAt.Add(time.Second), FacetTexts: []FacetText{{ID: "s1", Kind: "topic", Text: "next"}}}
	_, err := repo.Append(ctx, first, []string{"embed"})
	require.NoError(t, err)
	_, err = repo.Append(ctx, second, []string{"embed"})
	require.NoError(t, err)
	client := &recordingRetryInference{fail: "fail"}
	result, err := NewService(repo, client).ProcessEmbeddingRetries(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, 1, result.Deferred)
	require.Equal(t, []string{"fail"}, client.texts)
	result, err = NewService(repo, client).ProcessEmbeddingRetries(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, 1, result.Processed)
	require.Equal(t, []string{"fail", "next"}, client.texts)
}

func TestEmbeddingRetryBatchIncludesOldestAndNewest(t *testing.T) {
	repo := journalDB(t)
	ctx := context.Background()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i, id := range []string{"old", "middle", "new"} {
		_, err := repo.Append(ctx, Entry{ID: id, Scope: "agent-memory", Body: id, FacetID: "episode", CreatedAt: base.Add(time.Duration(i) * time.Second), FacetTexts: []FacetText{{ID: id + "-f", Text: id}}}, []string{"embed"})
		require.NoError(t, err)
	}
	items, err := repo.EmbeddingRetries(ctx, 2)
	require.NoError(t, err)
	require.Len(t, items, 2)
	require.Equal(t, "old", items[0].Entry.ID)
	require.Equal(t, "new", items[1].Entry.ID)
}

// A route that keeps failing is probed a few times per pass, not once per
// queued item: the rest of the batch stays queued without extra calls.
func TestEmbeddingRetryStopsAfterConsecutiveFailures(t *testing.T) {
	repo := journalDB(t)
	ctx := context.Background()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i, id := range []string{"a", "b", "c", "d", "e"} {
		_, err := repo.Append(ctx, Entry{ID: id, Scope: "agent-memory", Body: id, FacetID: "episode", CreatedAt: base.Add(time.Duration(i) * time.Second), FacetTexts: []FacetText{{ID: id + "-f", Kind: TopicFacetKind, Text: id}}}, []string{"embed"})
		require.NoError(t, err)
	}
	client := &mocks.FakeInference{EmbedErr: errors.New("gateway unavailable")}
	result, err := NewService(repo, client).ProcessEmbeddingRetries(ctx, 10)
	require.NoError(t, err)
	require.Equal(t, MaxConsecutiveInferenceFailures, result.Deferred)
	require.Len(t, client.EmbedTasks, MaxConsecutiveInferenceFailures)
	status, err := repo.EnrichmentLiveness(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 5, status.PendingEmbeddings, "no queued embedding is dropped by a failing route")
	require.EqualValues(t, 3, status.DeferredEmbeddings)
	due, err := repo.EmbeddingRetries(ctx, 10)
	require.NoError(t, err)
	require.Len(t, due, 2, "deferred retries become eligible after their durable backoff")
}

func TestEmbeddingRetryCancellationDoesNotReorderQueue(t *testing.T) {
	repo := journalDB(t)
	ctx, cancel := context.WithCancel(context.Background())
	_, err := repo.Append(context.Background(), Entry{ID: "a", Scope: "agent-memory", Body: "a", FacetID: "episode", FacetTexts: []FacetText{{ID: "a-f", Kind: TopicFacetKind, Text: "a"}}}, []string{"embed"})
	require.NoError(t, err)
	cancel()
	_, err = NewService(repo, &mocks.FakeInference{EmbedErr: context.Canceled}).ProcessEmbeddingRetries(ctx, 10)
	require.Error(t, err)
}

// unmatchedFacets is a resolver that never matches a rule, so classification
// falls through to the inference client.
type unmatchedFacets struct{}

func (unmatchedFacets) Validate(context.Context, string) error { return nil }

func (unmatchedFacets) MatchRule(context.Context, string, string, string, string, string) (string, string, bool, error) {
	return "", "", false, nil
}

// seedClassificationRetry appends one unclassifiable entry and forces its
// classification retry to the given attempt count.
func seedClassificationRetry(t *testing.T, repo *SQLiteRepository, attempts int) string {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, apidb.EnsureSchemas(ctx, repo.db, apidb.SchemaProviderFunc(facets.Schema)))
	entry, err := NewService(repo, &mocks.FakeInference{ClassifyErr: errors.New("unavailable")}).Append(ctx, Entry{Body: "unplaceable body", Kind: "memory"})
	require.NoError(t, err)
	require.Equal(t, UnclassifiedFacet, entry.FacetID)
	_, err = repo.db.ExecContext(ctx, `UPDATE journal_retry_queue SET attempts=? WHERE reason='classify' AND entry_id=?`, attempts, entry.ID)
	require.NoError(t, err)
	return entry.ID
}

// A decisive failure — the classifier's own empty/unclassified answer, which
// returns instantly and repeats identically — must not be retried forever.
// Once its few attempts are spent the job is retired, so a permanently
// unplaceable entry stops spending an inference call and logging on every pass.
func TestClassificationRetryRetiresWhenItCannotMakeProgress(t *testing.T) {
	repo := journalDB(t)
	ctx := context.Background()
	id := seedClassificationRetry(t, repo, maxClassificationDefinitiveAttempts-1)
	service := NewService(repo, &mocks.FakeInference{ClassifyOut: UnclassifiedFacet}, unmatchedFacets{})
	result, err := service.ProcessClassificationRetries(ctx, 10)
	require.NoError(t, err)
	require.Equal(t, 1, result.Retired)
	require.Empty(t, result.Deferred)
	var queued int
	require.NoError(t, repo.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM journal_retry_queue WHERE reason='classify' AND entry_id=?`, id).Scan(&queued))
	require.Zero(t, queued, "a retired classification job leaves no queue row")
}

// Before the cap is reached a job is deferred (not retired), so a genuine
// transient outage still recovers.
func TestClassificationRetryDefersBeforeItRetires(t *testing.T) {
	repo := journalDB(t)
	ctx := context.Background()
	id := seedClassificationRetry(t, repo, 0)
	service := NewService(repo, &mocks.FakeInference{ClassifyOut: UnclassifiedFacet}, unmatchedFacets{})
	result, err := service.ProcessClassificationRetries(ctx, 10)
	require.NoError(t, err)
	require.Equal(t, 1, result.Deferred)
	require.Zero(t, result.Retired)
	var queued int
	require.NoError(t, repo.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM journal_retry_queue WHERE reason='classify' AND entry_id=?`, id).Scan(&queued))
	require.Equal(t, 1, queued, "a deferred classification job stays queued for its backoff")
}
