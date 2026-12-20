package files

import (
	"context"
	"github.com/stretchr/testify/require"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func vectorCount(t *testing.T, s *Service) int {
	t.Helper()
	var count int
	require.NoError(t, s.store.db.QueryRowContext(t.Context(), "SELECT count(*) FROM vectors").Scan(&count))
	return count
}

func TestEmbeddingQueueDeduplicatesForegroundAndBackground(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.md", "zircon")
	write(t, root, "b.md", "other")
	s := newService(t, root, &conceptEmbedder{})
	search(t, s, Query{Text: "zircon"})
	work, err := s.embedWork(t.Context(), DefaultCorpus)
	require.NoError(t, err)
	require.Len(t, work, 2)
	require.Contains(t, work[0][1], "zircon")
	require.NotEqual(t, work[0][0], work[1][0])
}

func TestVectorWithdrawalAndReplay(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	write(t, root, "a.md", "zircon robust")
	write(t, root, "b.md", "zircon robust")
	write(t, root, "c.md", "planner schedule")
	s := newService(t, root, &conceptEmbedder{})
	q := Query{Text: "zircon"}
	search(t, s, q)
	work, err := s.embedWork(ctx, DefaultCorpus)
	require.NoError(t, err)
	require.NoError(t, s.embedAndStore(ctx, work))
	require.Equal(t, 2, vectorCount(t, s))
	require.NoError(t, os.Remove(filepath.Join(root, "a.md")))
	search(t, s, q)
	require.Equal(t, 2, vectorCount(t, s), "same content still visible in b")
	write(t, root, "feeds.json", `{"private":["b.md"]}`)
	search(t, s, q)
	require.Equal(t, 1, vectorCount(t, s))
	require.Equal(t, 1, s.vectors.size())
	require.NoError(t, s.embedAndStore(ctx, work), "late acknowledgement")
	require.Equal(t, 1, vectorCount(t, s))
	require.Equal(t, 1, s.vectors.size())
	res := search(t, s, Query{Text: "calendar"})
	require.Len(t, res.Hits, 1)
	require.Equal(t, "c.md", res.Hits[0].Path)
	write(t, root, "c.md", "invoice payment")
	search(t, s, q)
	require.Zero(t, vectorCount(t, s))
	require.Zero(t, s.vectors.size())
}

type batchReply struct {
	conceptEmbedder
	data [][]float64
}

func (b *batchReply) EmbedDocumentsWhenIdle(context.Context, []string) ([][]float64, error) {
	return b.data, nil
}

func TestInvalidVectorAndWriteFailureLeaveWholeBatchPending(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.md", "invoice")
	write(t, root, "b.md", "planner")
	encoder := &batchReply{}
	s := newService(t, root, encoder)
	ctx := t.Context()
	search(t, s, Query{Text: "absent"})
	work, err := s.embedWork(ctx, DefaultCorpus)
	require.NoError(t, err)
	require.Len(t, work, 2)
	for _, data := range [][][]float64{{{1}, {math.NaN()}}, {{1}, {2, 3}}, {{1}, {}}, {{1}}, {{1}, {2}, {3}}} {
		encoder.data = data
		require.Error(t, s.embedAndStore(ctx, work))
		require.Zero(t, vectorCount(t, s))
		require.Zero(t, s.vectors.size())
	}
	encoder.data = [][]float64{{1, 0, 0, 0}, {0, 1, 0, 0}}
	_, err = s.store.db.ExecContext(ctx, "CREATE TRIGGER fail_second BEFORE INSERT ON vectors WHEN (SELECT count(*) FROM vectors)>0 BEGIN SELECT RAISE(ABORT,'write fault'); END")
	require.NoError(t, err)
	require.ErrorContains(t, s.embedAndStore(ctx, work), "write fault")
	require.Zero(t, vectorCount(t, s))
	require.Zero(t, s.vectors.size())
	_, err = s.store.db.ExecContext(ctx, "DROP TRIGGER fail_second")
	require.NoError(t, err)
	require.NoError(t, s.embedAndStore(ctx, work))
	require.Equal(t, 2, vectorCount(t, s))
	require.Equal(t, 2, s.vectors.size())
}

func TestVectorTiesSurviveSwapDeleteAndRestart(t *testing.T) {
	var x vectorIndex
	x.loaded, x.pos = true, map[string]int{}
	q := []float64{1, 0}
	for _, h := range []string{"z", "d", "c", "b", "a"} {
		x.add(h, q)
	}
	x.remove([]string{"d"})
	want := []near{{"a", 1}, {"b", 1}}
	require.Equal(t, want, x.nearest(q, nil, 2))
	require.Empty(t, x.nearest(q, nil, 0))
	var rebuilt vectorIndex
	rebuilt.loaded, rebuilt.pos = true, map[string]int{}
	for _, h := range []string{"a", "b", "c", "z"} {
		rebuilt.add(h, q)
	}
	require.Equal(t, x.nearest(q, nil, 4), rebuilt.nearest(q, nil, 4))
}

type delayedEncoder struct {
	conceptEmbedder
	started chan struct{}
	release chan struct{}
}

func (e *delayedEncoder) EmbedDocumentsWhenIdle(ctx context.Context, texts []string) ([][]float64, error) {
	close(e.started)
	select {
	case <-e.release:
		return e.conceptEmbedder.EmbedDocumentsWhenIdle(ctx, texts)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestSyncWithdrawsWhileVectorIsInFlight(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.md", "zircon")
	encoder := &delayedEncoder{started: make(chan struct{}), release: make(chan struct{})}
	s := newService(t, root, encoder)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	search(t, s, Query{Text: "zircon"})
	work, err := s.embedWork(ctx, DefaultCorpus)
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- s.embedAndStore(ctx, work) }()
	select {
	case <-encoder.started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	write(t, root, "feeds.json", `{"private":["a.md"]}`)
	report, _, err := s.Sync(ctx, "", "", 0)
	require.NoError(t, err)
	require.Equal(t, 1, report.Removed)
	close(encoder.release)
	require.NoError(t, <-done)
	require.Zero(t, vectorCount(t, s))
	require.Zero(t, s.vectors.size())
}

func TestCorruptVectorDegradesToLexicalAndRecovers(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.md", "zircon robust")
	write(t, root, "b.md", "invoice")
	s := newService(t, root, &conceptEmbedder{})
	ctx := t.Context()
	require.True(t, s.syncCorpus(ctx, DefaultCorpus))
	s.embedBackground(ctx, DefaultCorpus)
	_, err := s.store.db.ExecContext(ctx, "UPDATE vectors SET vec=x'010203' WHERE hash=(SELECT max(hash) FROM vectors)")
	require.NoError(t, err)
	res := search(t, s, Query{Text: "zircon"})
	require.Equal(t, "lexical", res.Mode)
	require.Len(t, res.Hits, 1)
	require.Equal(t, "SEMANTIC_UNAVAILABLE", res.Degradations[0].Reason)
	_, err = s.store.db.ExecContext(ctx, "DELETE FROM vectors WHERE length(vec)=3")
	require.NoError(t, err)
	s.embedBackground(ctx, DefaultCorpus)
	require.Equal(t, "hybrid", search(t, s, Query{Text: "zircon"}).Mode)
	require.Equal(t, 2, s.vectors.size())
}
