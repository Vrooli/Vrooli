package componenttests

import (
	"context"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// The browser behind every component test is one shared resource, so the
// process owns one bounded queue in front of it. A component-test run (a
// RunComponentTest call, a publish proof, a sweep step, a gate's capture)
// takes a slot for the whole run and every BAS capture inside it rides that
// slot; a capture made outside a run (a surface or generated-fixture capture)
// takes a slot for itself. No caller coordinates with another: nothing outside
// the API needs a lock to keep captures from contending.
//
// Waiters are served first-in first-out, and a waiter that gives up (its
// context ends) leaves the queue without consuming a slot.

// CaptureQueue bounds concurrent browser work and orders what waits for it.
type CaptureQueue struct {
	mu      sync.Mutex
	limit   int
	running []*queueEntry
	waiting []*queueEntry
	now     func() time.Time
	// flights collapses concurrent runs of one report identity into one.
	flights runFlights
}

type queueEntry struct {
	label      string
	enqueuedAt time.Time
	startedAt  time.Time
	granted    chan struct{}
}

// QueueEntry is one run or capture as the queue sees it.
type QueueEntry struct {
	Label      string
	Running    bool
	Position   int // 1-based place among those waiting; 0 while running
	EnqueuedAt time.Time
	StartedAt  time.Time
}

// QueueSnapshot is the queue at one instant: the running entries, then the
// waiting ones in the order they will be served.
type QueueSnapshot struct {
	Limit   int
	Entries []QueueEntry
}

// NewCaptureQueue returns a queue that admits at most limit holders at once
// (at least one).
func NewCaptureQueue(limit int) *CaptureQueue {
	if limit < 1 {
		limit = 1
	}
	return &CaptureQueue{limit: limit, now: time.Now}
}

// Acquire waits for a slot and returns the function that gives it back. It
// returns the context's error, holding nothing, if ctx ends first.
func (q *CaptureQueue) Acquire(ctx context.Context, label string) (func(), error) {
	entry := &queueEntry{label: label, enqueuedAt: q.now(), granted: make(chan struct{})}
	q.mu.Lock()
	q.waiting = append(q.waiting, entry)
	q.admitLocked()
	q.mu.Unlock()
	select {
	case <-entry.granted:
		return func() { q.release(entry) }, nil
	case <-ctx.Done():
		q.mu.Lock()
		stillWaiting := q.removeLocked(&q.waiting, entry)
		q.mu.Unlock()
		if !stillWaiting {
			// The slot was granted in the same instant; hand it straight back.
			q.release(entry)
		}
		return nil, ctx.Err()
	}
}

func (q *CaptureQueue) release(entry *queueEntry) {
	q.mu.Lock()
	q.removeLocked(&q.running, entry)
	q.admitLocked()
	q.mu.Unlock()
}

// admitLocked grants slots to the longest-waiting entries while there is room.
func (q *CaptureQueue) admitLocked() {
	for len(q.running) < q.limit && len(q.waiting) > 0 {
		next := q.waiting[0]
		q.waiting = q.waiting[1:]
		next.startedAt = q.now()
		q.running = append(q.running, next)
		close(next.granted)
	}
}

// removeLocked removes entry from list and reports whether it was there.
func (q *CaptureQueue) removeLocked(list *[]*queueEntry, entry *queueEntry) bool {
	for i, candidate := range *list {
		if candidate == entry {
			*list = append((*list)[:i:i], (*list)[i+1:]...)
			return true
		}
	}
	return false
}

// Snapshot reads the queue without changing it.
func (q *CaptureQueue) Snapshot() QueueSnapshot {
	q.mu.Lock()
	defer q.mu.Unlock()
	snapshot := QueueSnapshot{Limit: q.limit}
	for _, entry := range q.running {
		snapshot.Entries = append(snapshot.Entries, QueueEntry{Label: entry.label, Running: true, EnqueuedAt: entry.enqueuedAt, StartedAt: entry.startedAt})
	}
	for i, entry := range q.waiting {
		snapshot.Entries = append(snapshot.Entries, QueueEntry{Label: entry.label, Position: i + 1, EnqueuedAt: entry.enqueuedAt})
	}
	return snapshot
}

// TryAcquire takes a slot only if one is free and nobody is waiting for it, so
// it can never jump the queue. It returns false, holding nothing, otherwise.
func (q *CaptureQueue) TryAcquire(label string) (func(), bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.waiting) > 0 || len(q.running) >= q.limit {
		return nil, false
	}
	entry := &queueEntry{label: label, enqueuedAt: q.now(), granted: make(chan struct{})}
	entry.startedAt = entry.enqueuedAt
	close(entry.granted)
	q.running = append(q.running, entry)
	return func() { q.release(entry) }, true
}

// heldSlotKey marks a context that holds a slot of the queue stored under it.
type heldSlotKey struct{}

func heldQueue(ctx context.Context) *CaptureQueue {
	queue, _ := ctx.Value(heldSlotKey{}).(*CaptureQueue)
	return queue
}

// Hold takes a slot for a whole run and returns a context under which Within
// reuses it, so the run's captures never queue behind other runs.
func (q *CaptureQueue) Hold(ctx context.Context, label string) (context.Context, func(), error) {
	if heldQueue(ctx) == q {
		// Already inside a run: a nested run shares its slot instead of
		// waiting on one its own caller is holding.
		return ctx, func() {}, nil
	}
	release, err := q.Acquire(ctx, label)
	if err != nil {
		return ctx, nil, err
	}
	return context.WithValue(ctx, heldSlotKey{}, q), release, nil
}

// Within runs work under a slot: the one the context already holds, or a slot
// taken for this call alone.
func (q *CaptureQueue) Within(ctx context.Context, label string, work func(context.Context) error) error {
	if heldQueue(ctx) == q {
		return work(ctx)
	}
	release, err := q.Acquire(ctx, label)
	if err != nil {
		return err
	}
	defer release()
	return work(ctx)
}

// ForEach runs work(0..n-1). It always makes progress on the calling goroutine,
// which holds the run's slot; whenever the queue has a free slot and nobody
// waiting for it, it borrows that slot for one more worker, and gives each back
// the moment the work runs out. A lone run therefore uses the whole browser
// allowance and runs sharing it each keep to their own slot. work must be safe
// to call concurrently for different indexes; callers that cannot promise that
// pass concurrent=false.
func ForEach(ctx context.Context, n int, concurrent bool, work func(i int)) {
	queue := heldQueue(ctx)
	var next, active atomic.Int64
	var wg sync.WaitGroup
	var worker func()
	borrow := func() {
		if !concurrent || queue == nil || next.Load() >= int64(n)-active.Load() {
			return
		}
		release, ok := queue.TryAcquire("run helper")
		if !ok {
			return
		}
		active.Add(1)
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer release()
			defer active.Add(-1)
			worker()
		}()
	}
	worker = func() {
		for {
			borrow()
			i := next.Add(1) - 1
			if i >= int64(n) {
				return
			}
			work(int(i))
		}
	}
	active.Add(1)
	worker()
	wg.Wait()
}

// captureConcurrencyEnv names the setting for how many browser runs the API
// admits at once. Unset or invalid keeps defaultCaptureConcurrency.
const captureConcurrencyEnv = "RCL_BAS_CONCURRENCY"

// defaultCaptureConcurrency is measured, not guessed: see the throughput
// measurement recorded with the queue (LEDGER, 2026-11-26).
const defaultCaptureConcurrency = 2

func captureConcurrencyFrom(lookup func(string) string) int {
	if value, err := strconv.Atoi(strings.TrimSpace(lookup(captureConcurrencyEnv))); err == nil && value >= 1 {
		return value
	}
	return defaultCaptureConcurrency
}

var (
	sharedQueueOnce sync.Once
	sharedQueue     *CaptureQueue
)

// SharedCaptureQueue is the process's one queue in front of the browser. Every
// executor and service built without an explicit queue uses it.
func SharedCaptureQueue() *CaptureQueue {
	sharedQueueOnce.Do(func() { sharedQueue = NewCaptureQueue(captureConcurrencyFrom(os.Getenv)) })
	return sharedQueue
}
