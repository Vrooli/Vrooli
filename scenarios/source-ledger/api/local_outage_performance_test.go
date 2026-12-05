package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"source-ledger/internal/facets"
	"source-ledger/internal/forest"
	"source-ledger/internal/inference"
	"source-ledger/internal/journal"
	"source-ledger/internal/modules"
	"source-ledger/internal/recall"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
)

type unavailableInference struct{}

func (unavailableInference) Classify(ctx context.Context, _ string) (string, error) {
	return "", unavailableProvider(ctx)
}

func (unavailableInference) Embed(ctx context.Context, _ string, _ inference.EmbeddingTask) ([]float64, error) {
	return nil, unavailableProvider(ctx)
}

func (unavailableInference) EmbedQuery(ctx context.Context, _ string) ([]float64, error) {
	return nil, unavailableProvider(ctx)
}

func (unavailableInference) Summarize(ctx context.Context, _ string) (string, error) {
	return "", unavailableProvider(ctx)
}

func unavailableProvider(ctx context.Context) error {
	timer := time.NewTimer(8 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return errors.New("inference unavailable")
	}
}

// TestLocalOutagePerformance exercises the append and recall services against
// a disposable file-backed corpus. Set SOURCE_LEDGER_PERF_ENTRIES to run it.
func TestLocalOutagePerformance(t *testing.T) {
	rows := os.Getenv("SOURCE_LEDGER_PERF_ENTRIES")
	if rows == "" {
		t.Skip("set SOURCE_LEDGER_PERF_ENTRIES to run the local outage measurement")
	}
	corpusSize, err := strconv.Atoi(rows)
	if err != nil || corpusSize < 1 {
		t.Fatal("SOURCE_LEDGER_PERF_ENTRIES must be a positive integer")
	}

	ctx := t.Context()
	db := databasetest.NewSQLite(t)
	if err := database.EnsureSchemas(ctx, db, modules.AllSchemas()...); err != nil {
		t.Fatal(err)
	}
	repo := journal.NewSQLiteRepository(db)
	journalService := journal.NewService(repo, unavailableInference{})
	recallService := recall.NewService(recall.NewSQLiteSource(db).WithTextSnapshot(), unavailableInference{}, recall.Config{})
	body := strings.Repeat("diary memory work source ", 15)
	for i := range corpusSize {
		_, err := repo.Append(ctx, journal.Entry{
			Body: fmt.Sprintf("record %d %s", i, body), Kind: "memory", FacetID: journal.UnclassifiedFacet,
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
	}

	const sampleCount = 21
	var appendTimes, coldRecallTimes, warmRecallTimes, searchableTimes []time.Duration
	for i := range sampleCount {
		term := fmt.Sprintf("uniqueprobe%d", i)
		appendStart := time.Now()
		entry, err := journalService.Append(ctx, journal.Entry{Kind: "memory", Body: term})
		if err != nil {
			t.Fatal(err)
		}
		appendTimes = append(appendTimes, time.Since(appendStart))

		coldStart := time.Now()
		assertRecallHit(t, recallService, term, entry.ID)
		coldRecallTimes = append(coldRecallTimes, time.Since(coldStart))
		searchableTimes = append(searchableTimes, time.Since(appendStart))

		warmStart := time.Now()
		assertRecallHit(t, recallService, term, entry.ID)
		warmRecallTimes = append(warmRecallTimes, time.Since(warmStart))
	}
	t.Logf("measured corpus size %d, sample count %d, simulated provider failure 8 ms", corpusSize, sampleCount)
	for _, measurement := range []struct {
		name    string
		samples []time.Duration
	}{
		{"durable append", appendTimes},
		{"recall with invalidated projection", coldRecallTimes},
		{"recall with warm projection", warmRecallTimes},
		{"append through successful recall", searchableTimes},
	} {
		slices.Sort(measurement.samples)
		t.Logf("%s p50=%s p95=%s", measurement.name, measurement.samples[(sampleCount*50+99)/100-1], measurement.samples[(sampleCount*95+99)/100-1])
	}
}

func assertRecallHit(t *testing.T, service *recall.Service, term, entryID string) {
	t.Helper()
	result, err := service.Recall(t.Context(), term, 10)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Lexical || len(result.Hits) == 0 || result.Hits[0].Node.EntryID != entryID {
		t.Fatalf("expected the just-appended %q as the first lexical hit, got %+v", entryID, result)
	}
}

type stalledSummarizer struct {
	unavailableInference
	started chan struct{}
}

func (m stalledSummarizer) Summarize(ctx context.Context, _ string) (string, error) {
	select {
	case m.started <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return "", ctx.Err()
}

func TestAppendAndFindNewEvidenceWhileCompactionWaitsForProvider(t *testing.T) {
	ctx := t.Context()
	db := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(ctx, db, modules.AllSchemas()...))
	repo := journal.NewSQLiteRepository(db)
	facetRepo := facets.NewSQLiteRepository(db)
	require.NoError(t, facetRepo.Seed(ctx))
	for _, body := range []string{"old case from inventory", "old case from engineering"} {
		entry, err := repo.Append(ctx, journal.Entry{
			Kind: "memory", Body: body, FacetID: "episode", CreatedAt: time.Now().UTC().Add(-48 * time.Hour),
			FacetTexts: []journal.FacetText{{Kind: journal.TopicFacetKind, Text: body, Vector: []float64{1, 0}}},
		}, nil)
		require.NoError(t, err)
		_, err = facetRepo.Assign(ctx, facets.Assignment{EntryID: entry.ID, FacetID: "episode"})
		require.NoError(t, err)
	}

	model := stalledSummarizer{started: make(chan struct{}, 1)}
	compactor := forest.NewService(forest.NewSQLiteRepository(db), forest.NewSQLiteCandidateSource(db), model, forest.Config{Target: 1})
	compactionCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		_, err := compactor.RunBounded(compactionCtx, 1)
		done <- err
	}()
	t.Cleanup(func() {
		cancel()
		require.ErrorIs(t, <-done, context.Canceled)
	})
	select {
	case <-model.started:
	case <-time.After(3 * time.Second):
		t.Fatal("compaction did not reach the summarizer")
	}

	request, cancelRequest := context.WithTimeout(ctx, 2*time.Second)
	defer cancelRequest()
	service := journal.NewService(repo, model)
	created, err := service.Append(request, journal.Entry{Body: "iridiumproof", Kind: "memory"})
	require.NoError(t, err)
	search := recall.NewService(recall.NewSQLiteSource(db).WithTextSnapshot(), model, recall.Config{})
	result, err := search.Recall(request, "iridiumproof", 10)
	require.NoError(t, err)
	require.True(t, result.Lexical)
	require.NotEmpty(t, result.Hits)
	require.Equal(t, created.ID, result.Hits[0].Node.EntryID)
}
