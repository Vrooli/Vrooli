package maintenance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"vrooli-memory/internal/harness"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/scheduletest"
)

type fakeImporter struct {
	runtimes []string
	order    *[]string
	mu       sync.Mutex
	started  chan struct{}
	release  chan struct{}
	err      map[string]error
}

func (f *fakeImporter) Runtimes() []string { return f.runtimes }
func (f *fakeImporter) Import(_ context.Context, runtime string, _ bool) (harness.ImportResult, error) {
	if f.order != nil {
		f.mu.Lock()
		*f.order = append(*f.order, "import:"+runtime)
		f.mu.Unlock()
	}
	if f.started != nil {
		select {
		case f.started <- struct{}{}:
		default:
		}
		<-f.release
	}
	return harness.ImportResult{Runtime: runtime, Seen: 1}, f.err[runtime]
}

type fakeProjector struct {
	runtimes []string
	order    *[]string
	err      map[string]error
}

func (f *fakeProjector) Runtimes() []string { return f.runtimes }
func (f *fakeProjector) Project(_ context.Context, runtime string, _ bool) (harness.ProjectionResult, error) {
	if f.order != nil {
		*f.order = append(*f.order, "project:"+runtime)
	}
	return harness.ProjectionResult{Path: runtime}, f.err[runtime]
}

type memoryStore struct {
	mu          sync.Mutex
	runs        []Run
	outcomes    map[string]map[string]Outcome
	compactions map[string]Compaction
}

func newMemoryStore() *memoryStore {
	return &memoryStore{outcomes: map[string]map[string]Outcome{}, compactions: map[string]Compaction{}}
}

func (s *memoryStore) PutCompaction(_ context.Context, id string, c Compaction) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.compactions[id] = c
	return nil
}

func (s *memoryStore) Begin(_ context.Context, run Run) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.runs = append(s.runs, run)
	s.outcomes[run.ID] = map[string]Outcome{}
	return nil
}

func (s *memoryStore) PutOutcome(_ context.Context, id string, o Outcome) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.outcomes[id][o.Runtime] = o
	return nil
}

func (s *memoryStore) Complete(_ context.Context, id string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.runs {
		if s.runs[i].ID == id {
			s.runs[i].CompletedAt = at
		}
	}
	return nil
}

func (s *memoryStore) Latest(_ context.Context) (Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.runs) == 0 {
		return Run{}, errors.New("no runs")
	}
	run := s.runs[len(s.runs)-1]
	run.Compaction = s.compactions[run.ID]
	for _, o := range s.outcomes[run.ID] {
		run.Outcomes = append(run.Outcomes, o)
	}
	return run, nil
}

func TestRunOnceImportsEveryRuntimeBeforeProjection(t *testing.T) {
	ctx := context.Background()
	order := []string{}
	store := newMemoryStore()
	service := NewService(store, &fakeImporter{runtimes: []string{"b", "a"}, order: &order, err: map[string]error{}}, &fakeProjector{runtimes: []string{"a"}, order: &order, err: map[string]error{}}, scheduletest.New(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)), 0)
	run, err := service.RunOnce(ctx)
	require.NoError(t, err)
	require.True(t, run)
	require.ElementsMatch(t, []string{"import:a", "import:b"}, order[:2])
	require.Equal(t, "project:a", order[2])
	got, err := service.Latest(ctx)
	require.NoError(t, err)
	require.Len(t, got.Outcomes, 2)
}

func TestRunOnceSkipsOverlap(t *testing.T) {
	started, release := make(chan struct{}, 1), make(chan struct{})
	store := newMemoryStore()
	service := NewService(store, &fakeImporter{runtimes: []string{"a"}, started: started, release: release, err: map[string]error{}}, &fakeProjector{runtimes: []string{"a"}, err: map[string]error{}}, scheduletest.New(time.Time{}), 0)
	done := make(chan struct{})
	go func() { _, _ = service.RunOnce(context.Background()); close(done) }()
	<-started
	second, err := service.RunOnce(context.Background())
	require.NoError(t, err)
	require.False(t, second)
	close(release)
	<-done
	got, err := service.Latest(context.Background())
	require.NoError(t, err)
	require.NotEmpty(t, got.ID)
}

func TestRunOnceRecordsFailureAndContinues(t *testing.T) {
	store := newMemoryStore()
	service := NewService(store, &fakeImporter{runtimes: []string{"broken", "healthy"}, err: map[string]error{"broken": errors.New("store missing")}}, &fakeProjector{runtimes: []string{"healthy"}, err: map[string]error{}}, scheduletest.New(time.Time{}), 0)
	_, err := service.RunOnce(context.Background())
	require.NoError(t, err)
	run, err := service.Latest(context.Background())
	require.NoError(t, err)
	byRuntime := map[string]Outcome{}
	for _, o := range run.Outcomes {
		byRuntime[o.Runtime] = o
	}
	require.Equal(t, "failed", byRuntime["broken"].ImportStatus)
	require.Equal(t, "completed", byRuntime["healthy"].ImportStatus)
	require.Equal(t, "completed", byRuntime["healthy"].ProjectionStatus)
}

func TestIntervalFromEnv(t *testing.T) {
	d, err := IntervalFromEnv(func(string) (string, bool) { return "15m", true })
	require.NoError(t, err)
	require.Equal(t, 15*time.Minute, d)
	d, err = IntervalFromEnv(func(string) (string, bool) { return "0", true })
	require.NoError(t, err)
	require.Zero(t, d)
	_, err = IntervalFromEnv(func(string) (string, bool) { return "nonsense", true })
	require.Error(t, err)
}

type fakeCompactor struct {
	scopes []string
	calls  []int
	known  []string
	result CompactionResult
	err    error
	run    func(string, int) CompactionResult
}

func (f *fakeCompactor) ListScopes(_ context.Context) ([]string, error) {
	return append([]string(nil), f.known...), nil
}

func (f *fakeCompactor) RunBounded(_ context.Context, scope string, limit int) (CompactionResult, error) {
	f.scopes = append(f.scopes, scope)
	f.calls = append(f.calls, limit)
	if f.run != nil {
		return f.run(scope, limit), f.err
	}
	return f.result, f.err
}

func TestRunOnceCompactsAfterProjectionSoAmbientMemoryIsNeverBlocked(t *testing.T) {
	order := []string{}
	store := newMemoryStore()
	merged := make(map[string]int)
	compactor := &fakeCompactor{
		known: []string{"agent-memory", "team:alpha", "team:beta"},
		run: func(scope string, limit int) CompactionResult {
			before := 100 - merged[scope]
			merged[scope] += limit
			return CompactionResult{CompactedCount: limit, EligibleFrontierBefore: before, EligibleFrontierAfter: 100 - merged[scope]}
		},
	}
	service := NewService(store,
		&fakeImporter{runtimes: []string{"a"}, order: &order, err: map[string]error{}},
		&fakeProjector{runtimes: []string{"a"}, order: &order, err: map[string]error{}},
		scheduletest.New(time.Time{}), 0).WithCompaction(compactor, 3)
	_, err := service.RunOnce(context.Background())
	require.NoError(t, err)
	require.Equal(t, []string{"agent-memory", "agent-memory", "team:alpha", "team:alpha", "team:beta", "team:beta"}, compactor.scopes,
		"scheduled compaction covers every registered scope in order, not a named subset")
	require.Equal(t, []int{2, 1, 2, 1, 2, 1}, compactor.calls, "each scope retains its budget across small admitted requests")
	require.Equal(t, []string{"import:a", "project:a"}, order,
		"projection completes before the backlog-scaled compaction pass starts")

	run, err := service.Latest(context.Background())
	require.NoError(t, err)
	require.Equal(t, "completed", store.compactions[run.ID].Status)
	require.Equal(t, 9, store.compactions[run.ID].Compacted, "three registered scopes at three merges each")
	require.Equal(t, 100, store.compactions[run.ID].FrontierBefore)
	require.Equal(t, 97, store.compactions[run.ID].FrontierAfter)
}

func TestCompactionFailureDoesNotStopProjection(t *testing.T) {
	order := []string{}
	store := newMemoryStore()
	compactor := &fakeCompactor{known: []string{"team:alpha"}, err: errors.New("provider unavailable")}
	service := NewService(store,
		&fakeImporter{runtimes: []string{"a"}, order: &order, err: map[string]error{}},
		&fakeProjector{runtimes: []string{"a"}, order: &order, err: map[string]error{}},
		scheduletest.New(time.Time{}), 0).WithCompaction(compactor, 10)
	_, err := service.RunOnce(context.Background())
	require.NoError(t, err, "a compaction failure is recorded, not propagated")

	run, err := service.Latest(context.Background())
	require.NoError(t, err)
	require.Equal(t, "failed", store.compactions[run.ID].Status)
	require.Contains(t, store.compactions[run.ID].Error, "provider unavailable")
	require.Contains(t, order, "project:a", "ambient memory still refreshes when the canopy stalls")
}

func TestCompactionNotConfiguredWhenLimitIsZero(t *testing.T) {
	store := newMemoryStore()
	compactor := &fakeCompactor{known: []string{"team:alpha"}}
	service := NewService(store,
		&fakeImporter{runtimes: []string{"a"}, err: map[string]error{}},
		&fakeProjector{runtimes: []string{"a"}, err: map[string]error{}},
		scheduletest.New(time.Time{}), 0).WithCompaction(compactor, 0)
	_, err := service.RunOnce(context.Background())
	require.NoError(t, err)
	require.Empty(t, compactor.calls)
	run, err := service.Latest(context.Background())
	require.NoError(t, err)
	require.Equal(t, "not_configured", store.compactions[run.ID].Status)
}

func TestScheduledCompactionRecordsEachScope(t *testing.T) {
	store := newMemoryStore()
	compactor := &fakeCompactor{
		known:  []string{"team:beta", "agent-memory", "team:alpha"},
		result: CompactionResult{CompactedCount: 2, EligibleFrontierBefore: 20, EligibleFrontierAfter: 18, Target: 16},
	}
	service := NewService(store,
		&fakeImporter{err: map[string]error{}},
		&fakeProjector{err: map[string]error{}},
		scheduletest.New(time.Time{}), 0).WithCompaction(compactor, 2)
	_, err := service.RunOnce(context.Background())
	require.NoError(t, err)
	run, err := service.Latest(context.Background())
	require.NoError(t, err)
	require.Len(t, run.Compaction.Scopes, 3)
	require.Equal(t, "agent-memory", run.Compaction.Scopes[0].Scope)
	require.Equal(t, "team:alpha", run.Compaction.Scopes[1].Scope)
	require.Equal(t, "team:beta", run.Compaction.Scopes[2].Scope)
	require.Equal(t, 6, run.Compaction.Compacted)
}

func TestCompactLimitFromEnv(t *testing.T) {
	n, err := CompactLimitFromEnv(func(string) (string, bool) { return "", false })
	require.NoError(t, err)
	require.Equal(t, DefaultCompactLimit, n)
	n, err = CompactLimitFromEnv(func(string) (string, bool) { return "0", true })
	require.NoError(t, err)
	require.Zero(t, n)
	_, err = CompactLimitFromEnv(func(string) (string, bool) { return "many", true })
	require.Error(t, err)
}

func TestComputeMaintenanceDrainsOneCompactionRequest(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 1, 7, 59, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "window.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"start":"2026-12-01T08:00:00Z","end":"2026-12-01T09:00:00Z"}`), 0600))
	clk := scheduletest.New(start)
	compactor := &fakeCompactor{
		known: []string{"agent-memory", "team:example"},
		run: func(_ string, limit int) CompactionResult {
			clk.Advance(time.Minute)
			return CompactionResult{CompactedCount: limit, EligibleFrontierBefore: 100, EligibleFrontierAfter: 90}
		},
	}
	store := newMemoryStore()
	service := NewService(store, &fakeImporter{}, &fakeProjector{}, clk, 0).
		WithCompaction(compactor, 3).
		WithComputeMaintenanceFile(path)
	_, err := service.RunOnce(ctx)
	require.NoError(t, err)
	run, err := service.Latest(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{"agent-memory"}, compactor.scopes)
	require.Equal(t, "paused", store.compactions[run.ID].Status)
	require.Equal(t, 2, store.compactions[run.ID].Compacted)
}
