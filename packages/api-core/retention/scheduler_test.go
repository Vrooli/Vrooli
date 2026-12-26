package retention

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/scheduletest"
)

// recordingClock composes the shared fake clock and records only the
// scheduler-specific facts these tests assert.
type recordingClock struct {
	*scheduletest.FakeClock
	mu           sync.Mutex
	asked        []time.Duration
	timerCreated chan struct{}
}

func newRecordingClock(start time.Time) *recordingClock {
	return &recordingClock{FakeClock: scheduletest.New(start), timerCreated: make(chan struct{}, 1)}
}

func (c *recordingClock) NewTimer(d time.Duration) schedule.Timer {
	timer := c.FakeClock.NewTimer(d)
	c.mu.Lock()
	c.asked = append(c.asked, d)
	c.mu.Unlock()
	select {
	case c.timerCreated <- struct{}{}:
	default:
	}
	return timer
}

// fire advances the clock and fires the most recently created timer, blocking
// until one exists so the test never races scheduler startup.
func (c *recordingClock) fire(t *testing.T, d time.Duration) {
	t.Helper()
	select {
	case <-c.timerCreated:
		c.Advance(d)
	case <-time.After(2 * time.Second):
		t.Fatal("no timer was created; the scheduler never armed one")
	}
}

func (c *recordingClock) intervalsAsked() []time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]time.Duration(nil), c.asked...)
}

func TestSchedulerRequiresAnEngine(t *testing.T) {
	if _, err := NewScheduler(SchedulerConfig{}); err == nil {
		t.Fatal("expected a scheduler without an engine to be rejected")
	}
}

func TestSchedulerDefaultsInterval(t *testing.T) {
	engine, err := NewEngine(EngineConfig{})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	s, err := NewScheduler(SchedulerConfig{Engine: engine})
	if err != nil {
		t.Fatalf("NewScheduler: %v", err)
	}
	if s.Interval() != DefaultInterval {
		t.Fatalf("Interval() = %v, want %v", s.Interval(), DefaultInterval)
	}
}

func TestSchedulerRunsOnStartAndOnEveryTick(t *testing.T) {
	var mu sync.Mutex
	cycles := 0

	pruner := &fakePruner{before: Usage{Bytes: 10}, after: Usage{Bytes: 5}, result: Result{Deleted: 1, After: Usage{Bytes: 5}}}
	engine := newTestEngine(t, specFor("b", Budget{MaxBytes: 100}, PrunerBuiltin), pruner)

	clock := newRecordingClock(time.Date(2026, 7, 31, 0, 0, 0, 0, time.UTC))
	done := make(chan struct{})
	s, err := NewScheduler(SchedulerConfig{
		Engine:     engine,
		Interval:   15 * time.Minute,
		Clock:      clock,
		RunOnStart: true,
		OnCycle: func(results []Result, err error) {
			mu.Lock()
			cycles++
			mu.Unlock()
			if err != nil {
				t.Errorf("cycle error: %v", err)
			}
			if len(results) != 1 {
				t.Errorf("cycle produced %d results, want 1", len(results))
			}
			done <- struct{}{}
		},
	})
	if err != nil {
		t.Fatalf("NewScheduler: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	go s.Run(ctx)

	<-done // the RunOnStart cycle
	clock.fire(t, 15*time.Minute)
	<-done // the first tick
	clock.fire(t, 15*time.Minute)
	<-done // the second tick

	cancel()
	select {
	case <-s.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("scheduler did not stop after its context was cancelled")
	}

	mu.Lock()
	got := cycles
	mu.Unlock()
	if got < 3 {
		t.Fatalf("ran %d cycles, want at least 3", got)
	}
	for _, d := range clock.intervalsAsked() {
		if d != 15*time.Minute {
			t.Fatalf("armed a timer for %v, want the configured 15m interval", d)
		}
	}
}

func TestSchedulerStopsOnContextCancel(t *testing.T) {
	engine, err := NewEngine(EngineConfig{})
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	s, err := NewScheduler(SchedulerConfig{Engine: engine, Interval: time.Hour, Clock: newRecordingClock(time.Now())})
	if err != nil {
		t.Fatalf("NewScheduler: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go s.Run(ctx)
	cancel()
	select {
	case <-s.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("scheduler did not stop after its context was cancelled")
	}
}

func TestSchedulerSurvivesACycleError(t *testing.T) {
	// A transient failure to open a database must not silently end retention for
	// the life of the process.
	var mu sync.Mutex
	errs := 0
	pruner := &fakePruner{measureErr: context.DeadlineExceeded}
	engine := newTestEngine(t, specFor("b", Budget{MaxBytes: 1}, PrunerBuiltin), pruner)

	clock := newRecordingClock(time.Now())
	done := make(chan struct{}, 4)
	s, err := NewScheduler(SchedulerConfig{
		Engine:     engine,
		Interval:   time.Minute,
		Clock:      clock,
		RunOnStart: true,
		OnCycle: func(_ []Result, err error) {
			mu.Lock()
			if err != nil {
				errs++
			}
			mu.Unlock()
			done <- struct{}{}
		},
	})
	if err != nil {
		t.Fatalf("NewScheduler: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.Run(ctx)

	<-done
	clock.fire(t, time.Minute)
	<-done

	mu.Lock()
	got := errs
	mu.Unlock()
	if got < 2 {
		t.Fatalf("observed %d cycle errors, want the scheduler to keep cycling after a failure", got)
	}
}
