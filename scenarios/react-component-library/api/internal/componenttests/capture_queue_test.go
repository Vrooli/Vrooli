package componenttests

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"react-component-library/internal/components"

	"github.com/stretchr/testify/require"
)

func waitUntil(t *testing.T, what string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestCaptureQueueAdmitsAtMostItsLimitAndServesInArrivalOrder(t *testing.T) {
	queue := NewCaptureQueue(1)
	ctx := context.Background()
	releaseA, err := queue.Acquire(ctx, "a")
	require.NoError(t, err)

	var order []string
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, label := range []string{"c", "d", "e"} {
		wg.Add(1)
		go func(label string) {
			defer wg.Done()
			release, err := queue.Acquire(ctx, label)
			require.NoError(t, err)
			mu.Lock()
			order = append(order, label)
			mu.Unlock()
			release()
		}(label)
		waitUntil(t, label+" to queue", func() bool {
			for _, entry := range queue.Snapshot().Entries {
				if entry.Label == label {
					return true
				}
			}
			return false
		})
	}

	snapshot := queue.Snapshot()
	require.Equal(t, 1, snapshot.Limit)
	require.Len(t, snapshot.Entries, 4)
	for i, want := range []struct {
		label    string
		running  bool
		position int
	}{{"a", true, 0}, {"c", false, 1}, {"d", false, 2}, {"e", false, 3}} {
		got := snapshot.Entries[i]
		require.Equal(t, want.label, got.Label)
		require.Equal(t, want.running, got.Running)
		require.Equal(t, want.position, got.Position, want.label)
	}

	releaseA()
	wg.Wait()
	require.Equal(t, []string{"c", "d", "e"}, order, "waiters are served first in, first out")
	require.Empty(t, queue.Snapshot().Entries)
}

func TestCaptureQueueWithLimitTwoRunsTwoAtOnceAndQueuesTheThird(t *testing.T) {
	queue := NewCaptureQueue(2)
	releaseA, err := queue.Acquire(context.Background(), "a")
	require.NoError(t, err)
	releaseB, err := queue.Acquire(context.Background(), "b")
	require.NoError(t, err)
	granted := make(chan func(), 1)
	go func() {
		release, _ := queue.Acquire(context.Background(), "c")
		granted <- release
	}()
	waitUntil(t, "c to queue", func() bool { return len(queue.Snapshot().Entries) == 3 })
	select {
	case <-granted:
		t.Fatal("a third holder was admitted past the limit")
	default:
	}
	releaseA()
	releaseC := <-granted
	releaseB()
	releaseC()
}

func TestCaptureQueueWaiterThatGivesUpLeavesWithoutTakingASlot(t *testing.T) {
	queue := NewCaptureQueue(1)
	release, err := queue.Acquire(context.Background(), "holder")
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := queue.Acquire(ctx, "gives-up")
		done <- err
	}()
	waitUntil(t, "the waiter to queue", func() bool { return len(queue.Snapshot().Entries) == 2 })
	cancel()
	require.ErrorIs(t, <-done, context.Canceled)
	require.Len(t, queue.Snapshot().Entries, 1, "only the holder remains")

	release()
	next, err := queue.Acquire(context.Background(), "next")
	require.NoError(t, err, "the abandoned wait must not have consumed the freed slot")
	next()
}

func TestCaptureQueueRunHoldsOneSlotForItsCapturesAndALoneCaptureTakesItsOwn(t *testing.T) {
	queue := NewCaptureQueue(1)
	ctx, release, err := queue.Hold(context.Background(), "run")
	require.NoError(t, err)
	// Inside the run, captures do not queue behind the run's own slot.
	for i := 0; i < 3; i++ {
		require.NoError(t, queue.Within(ctx, "capture", func(context.Context) error {
			require.Len(t, queue.Snapshot().Entries, 1)
			return nil
		}))
	}
	// A capture with no run takes a slot for itself, so it waits for the run.
	var ran atomic.Bool
	done := make(chan struct{})
	go func() {
		_ = queue.Within(context.Background(), "lone", func(context.Context) error { ran.Store(true); return nil })
		close(done)
	}()
	waitUntil(t, "the lone capture to queue", func() bool { return len(queue.Snapshot().Entries) == 2 })
	require.False(t, ran.Load())
	release()
	<-done
	require.True(t, ran.Load())
}

// A run started inside a run shares its caller's slot; with one slot it must
// not wait on itself.
func TestCaptureQueueHoldInsideARunSharesItsSlot(t *testing.T) {
	queue := NewCaptureQueue(1)
	ctx, release, err := queue.Hold(context.Background(), "outer")
	require.NoError(t, err)
	inner, releaseInner, err := queue.Hold(ctx, "inner")
	require.NoError(t, err)
	require.Len(t, queue.Snapshot().Entries, 1)
	releaseInner()
	require.Len(t, queue.Snapshot().Entries, 1, "the nested run does not give back the outer run's slot")
	require.NotNil(t, inner)
	release()
	require.Empty(t, queue.Snapshot().Entries)
}

func TestCaptureConcurrencyComesFromTheEnvironmentOrTheMeasuredDefault(t *testing.T) {
	lookup := func(value string) func(string) string {
		return func(name string) string {
			require.Equal(t, captureConcurrencyEnv, name)
			return value
		}
	}
	require.Equal(t, defaultCaptureConcurrency, captureConcurrencyFrom(lookup("")))
	require.Equal(t, 4, captureConcurrencyFrom(lookup(" 4 ")))
	for _, invalid := range []string{"0", "-1", "many"} {
		require.Equal(t, defaultCaptureConcurrency, captureConcurrencyFrom(lookup(invalid)), invalid)
	}
}

// blockingExecutor holds every story until released, counting how many are in
// flight at once.
type blockingExecutor struct {
	inFlight, peak *atomic.Int32
	release        chan struct{}
}

func (e blockingExecutor) ExecuteStory(ctx context.Context, _, _, _ string) (StoryExecution, error) {
	now := e.inFlight.Add(1)
	for {
		peak := e.peak.Load()
		if now <= peak || e.peak.CompareAndSwap(peak, now) {
			break
		}
	}
	defer e.inFlight.Add(-1)
	select {
	case <-e.release:
	case <-ctx.Done():
		return StoryExecution{}, ctx.Err()
	}
	return StoryExecution{Passed: true}, nil
}

func queueTestService(t *testing.T, queue *CaptureQueue, executor StoryExecutor, versions ...string) (*Service, map[string]string) {
	t.Helper()
	root := components.Component{ID: "root", CatalogID: "controls.root", LibraryID: "rcl:root", Slug: "root", AssetKind: components.AssetKindComponent}
	byVersion := map[string]components.ComponentVersion{}
	contracts := stories{}
	for _, version := range versions {
		byVersion["root@"+version] = components.ComponentVersion{ComponentID: root.ID, Version: version, Content: "export const Root = () => null", ContentSHA256: "root"}
		contracts["root@"+version] = componentStory("default")
	}
	runner := Runner{Assets: assets{root: root, versions: byVersion}, Stories: contracts, Executor: executor,
		Revision: func(_ context.Context, _, version string) (string, error) { return "rev-" + version, nil }}
	return NewService(runner, &readbackRepository{reports: map[string]Report{}}).WithQueue(queue), nil
}

// Two different versions queue behind one slot; the second starts only when the
// first finishes, and the queue shows it waiting meanwhile.
func TestServiceAdmitsRunsThroughTheQueueOneSlotAtATime(t *testing.T) {
	var inFlight, peak atomic.Int32
	executor := blockingExecutor{inFlight: &inFlight, peak: &peak, release: make(chan struct{})}
	queue := NewCaptureQueue(1)
	service, _ := queueTestService(t, queue, executor, "1.0.0", "2.0.0")

	results := make(chan error, 2)
	for _, version := range []string{"1.0.0", "2.0.0"} {
		go func(version string) {
			_, _, err := service.RunWithReuse(context.Background(), Request{ComponentID: "root", Version: version})
			results <- err
		}(version)
	}
	waitUntil(t, "one run in the browser and one waiting", func() bool {
		entries := queue.Snapshot().Entries
		return inFlight.Load() == 1 && len(entries) == 2 && entries[1].Position == 1
	})
	require.Equal(t, int32(1), peak.Load())
	close(executor.release)
	require.NoError(t, <-results)
	require.NoError(t, <-results)
	require.Equal(t, int32(1), peak.Load(), "the queue never let two runs into the browser")
}

// Callers of the same inputs share one run even while it is still waiting for
// its slot: the second never joins the queue, and is served the first's report.
func TestServiceServesOneRunToCallersWhoAskedWhileItWaitedForASlot(t *testing.T) {
	var inFlight, peak atomic.Int32
	executor := blockingExecutor{inFlight: &inFlight, peak: &peak, release: make(chan struct{})}
	queue := NewCaptureQueue(1)
	service, _ := queueTestService(t, queue, executor, "1.0.0")
	_, releaseSlot, err := queue.Hold(context.Background(), "someone else")
	require.NoError(t, err)

	type outcome struct {
		reused bool
		err    error
	}
	results := make(chan outcome, 2)
	for i := 0; i < 2; i++ {
		go func() {
			_, reused, err := service.RunWithReuse(context.Background(), Request{ComponentID: "root", Version: "1.0.0"})
			results <- outcome{reused, err}
		}()
	}
	waitUntil(t, "the run to be waiting behind the other holder", func() bool { return len(queue.Snapshot().Entries) == 2 })
	time.Sleep(30 * time.Millisecond)
	require.Len(t, queue.Snapshot().Entries, 2, "the second caller joined the first run instead of queueing")
	releaseSlot()
	close(executor.release)
	first, second := <-results, <-results
	require.NoError(t, first.err)
	require.NoError(t, second.err)
	require.NotEqual(t, first.reused, second.reused, "exactly one of the two callers executed; the other was served its report")
}

func TestForEachIsSequentialWithoutAHeldSlotOrWithoutConcurrencyConsent(t *testing.T) {
	for name, tc := range map[string]struct {
		ctx        func() (context.Context, func())
		concurrent bool
	}{
		"no slot held": {func() (context.Context, func()) { return context.Background(), func() {} }, true},
		"not concurrent": {func() (context.Context, func()) {
			ctx, release, err := NewCaptureQueue(4).Hold(context.Background(), "run")
			require.NoError(t, err)
			return ctx, release
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, release := tc.ctx()
			defer release()
			var inFlight, peak atomic.Int32
			ForEach(ctx, 6, tc.concurrent, func(int) {
				now := inFlight.Add(1)
				for p := peak.Load(); now > p && !peak.CompareAndSwap(p, now); p = peak.Load() {
				}
				time.Sleep(2 * time.Millisecond)
				inFlight.Add(-1)
			})
			require.Equal(t, int32(1), peak.Load())
		})
	}
}

// A lone run borrows every free slot, runs each index exactly once, and gives
// the slots back.
func TestForEachABusyRunBorrowsFreeSlotsAndReturnsThem(t *testing.T) {
	queue := NewCaptureQueue(3)
	ctx, release, err := queue.Hold(context.Background(), "run")
	require.NoError(t, err)
	var inFlight, peak atomic.Int32
	var seen sync.Map
	ForEach(ctx, 12, true, func(i int) {
		_, duplicate := seen.LoadOrStore(i, true)
		require.False(t, duplicate, "index %d ran twice", i)
		now := inFlight.Add(1)
		for p := peak.Load(); now > p && !peak.CompareAndSwap(p, now); p = peak.Load() {
		}
		time.Sleep(10 * time.Millisecond)
		require.LessOrEqual(t, len(queue.Snapshot().Entries), 3, "never more holders than the limit")
		inFlight.Add(-1)
	})
	for i := 0; i < 12; i++ {
		_, ran := seen.Load(i)
		require.True(t, ran, "index %d never ran", i)
	}
	require.Equal(t, int32(3), peak.Load(), "a lone run uses the whole allowance")
	require.Len(t, queue.Snapshot().Entries, 1, "only the run's own slot is still held")
	release()
}

// Slots someone else is waiting for are never borrowed.
func TestForEachDoesNotBorrowASlotWhileARunWaits(t *testing.T) {
	queue := NewCaptureQueue(2)
	ctx, release, err := queue.Hold(context.Background(), "run")
	require.NoError(t, err)
	otherRelease, err := queue.Acquire(context.Background(), "other")
	require.NoError(t, err)
	finished := make(chan struct{})
	defer close(finished)
	go func() {
		if r, err := queue.Acquire(context.Background(), "waiting"); err == nil {
			<-finished
			r()
		}
	}()
	waitUntil(t, "a run to be waiting", func() bool { return len(queue.Snapshot().Entries) == 3 })
	otherRelease() // the freed slot goes to the waiting run, first in line, not to a borrower
	var peak, inFlight atomic.Int32
	ForEach(ctx, 4, true, func(int) {
		now := inFlight.Add(1)
		for p := peak.Load(); now > p && !peak.CompareAndSwap(p, now); p = peak.Load() {
		}
		time.Sleep(3 * time.Millisecond)
		inFlight.Add(-1)
	})
	require.Equal(t, int32(1), peak.Load())
	release()
}
