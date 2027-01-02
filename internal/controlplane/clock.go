package controlplane

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

const (
	clockEvery = 20 * time.Second
	// stillWanted is how late a job may start after the computer was off or
	// asleep. An older one is recorded as missed.
	stillWanted = 12 * time.Hour
)

// Clock runs the jobs of the shared clock when they are due. One runs per
// computer, inside the runtime supervisor.
type Clock struct {
	Door *Door
	Logf func(format string, args ...any)

	running sync.WaitGroup
	mu      sync.Mutex
	busy    map[string]bool
}

// NewClock is the clock of this computer.
func NewClock(door *Door, logf func(string, ...any)) *Clock {
	return &Clock{Door: door, Logf: logf, busy: map[string]bool{}}
}

// Run keeps the clock until ctx ends, and then waits for what it started.
func (c *Clock) Run(ctx context.Context) error {
	store, err := c.Door.writer(ctx)
	if err != nil {
		return err
	}
	defer store.Close()
	defer c.running.Wait()
	if err := store.FailUnfinishedClockRuns(ctx, "Vrooli stopped while it ran."); err != nil {
		return err
	}
	every := time.NewTicker(clockEvery)
	defer every.Stop()
	for {
		if err := c.tick(ctx, store); err != nil && ctx.Err() == nil {
			c.Logf("the shared clock could not look at its jobs: %v", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-every.C:
		}
	}
}

// Tick looks at the shared clock once and waits for every job that this look
// started. Run uses the same look on its own loop without waiting for the jobs.
func (c *Clock) Tick(ctx context.Context) error {
	store, err := c.Door.writer(ctx)
	if err != nil {
		return err
	}
	defer store.Close()
	var started sync.WaitGroup
	err = c.look(ctx, store, &started)
	started.Wait()
	return err
}

// tick starts every job that became due since the last tick.
func (c *Clock) tick(ctx context.Context, store *scenarioruntime.SQLiteStore) error {
	return c.look(ctx, store, &c.running)
}

func (c *Clock) look(ctx context.Context, store *scenarioruntime.SQLiteStore, running *sync.WaitGroup) error {
	now := c.Door.now().Round(0)
	since, err := store.ClockCheckedUntil(ctx)
	if errors.Is(err, scenarioruntime.ErrNotFound) {
		return store.SetClockCheckedUntil(ctx, now) // the first time ever: nothing is overdue
	}
	if err != nil {
		return err
	}
	settings, err := c.Door.settings().Effective(ctx)
	if err != nil {
		return err
	}
	for id, job := range settings.Jobs {
		if !job.On {
			continue
		}
		due, err := lastDue(job, since.In(now.Location()), now)
		if err != nil {
			c.Logf("job %s: %v", id, err)
			continue
		}
		if due.IsZero() {
			continue
		}
		if err := c.start(ctx, store, id, job, due, now, running); err != nil {
			return err
		}
	}
	return store.SetClockCheckedUntil(ctx, now)
}

// lastDue is the newest time in (since, now] at which a job was due, or zero.
// After days without power a daily job is wanted once, not once for each day.
func lastDue(job Job, since, now time.Time) (time.Time, error) {
	if week := now.AddDate(0, 0, -8); since.Before(week) {
		since = week
	}
	var last time.Time
	for {
		next, err := job.Schedule.Next(since)
		if err != nil || next.After(now) {
			return last, err
		}
		last, since = next, next
	}
}

func (c *Clock) start(ctx context.Context, store *scenarioruntime.SQLiteStore, id string, job Job, due, now time.Time, running *sync.WaitGroup) error {
	due = due.UTC()
	run := scenarioruntime.JobRun{JobID: id, App: job.App, DueAt: &due}
	missed := func(why string) error {
		run.StartedAt, run.FinishedAt, run.Outcome, run.Message = now, &now, scenarioruntime.JobMissed, why
		if _, err := store.StartJobRun(ctx, run); err != nil && !errors.Is(err, scenarioruntime.ErrJobRunExists) {
			return err
		}
		return nil
	}
	if now.Sub(due) > stillWanted {
		return missed("The computer was off or asleep.")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.busy[id] {
		return missed("The time before was still running.")
	}
	run, err := store.StartJobRun(ctx, run)
	if errors.Is(err, scenarioruntime.ErrJobRunExists) {
		return nil
	}
	if err != nil {
		return err
	}
	c.busy[id] = true
	running.Go(func() {
		defer func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			delete(c.busy, id)
		}()
		done, err := c.Door.finishJob(ctx, store, run, job)
		if err != nil {
			c.Logf("job %s: its end was not recorded: %v", id, err)
		}
		c.Logf("job %s: %s", id, done.Outcome)
	})
	return nil
}
