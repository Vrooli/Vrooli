// Package calendar gives Workbench one minute clock, with no job state.
// The durable agenda decides what is due, who may run it and how to recover.
package calendar

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/robfig/cron/v3"
	"github.com/sirupsen/logrus"
)

type Clock struct {
	mu      sync.Mutex
	log     *logrus.Logger
	timer   *cron.Cron
	cancel  context.CancelFunc
	stopped context.Context
}

func New(log *logrus.Logger) *Clock {
	return &Clock{log: log, timer: cron.New(cron.WithChain(
		cron.SkipIfStillRunning(cron.DefaultLogger),
		cron.Recover(cron.DefaultLogger),
	))}
}

func (c *Clock) RegisterReviewSweep(sweep func(context.Context) error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if sweep == nil || c.cancel != nil || c.stopped != nil {
		return errors.New("expected one review handler before shutdown")
	}
	ctx, cancel := context.WithCancel(context.Background())
	if _, err := c.timer.AddFunc("* * * * *", func() {
		if ctx.Err() != nil {
			return
		}
		if err := sweep(ctx); err != nil && ctx.Err() == nil {
			c.log.WithError(err).Warn("Could not update scheduled reviews")
		}
	}); err != nil {
		cancel()
		return err
	}
	c.cancel = cancel
	c.timer.Start()
	return nil
}

func (c *Clock) IsRunning() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cancel != nil && c.stopped == nil
}

// StopContext always waits on the original drain, including after a timed-out
// shutdown. Browser resources must outlive any active review or monitor.
func (c *Clock) StopContext(ctx context.Context) error {
	c.mu.Lock()
	if c.stopped == nil {
		if c.cancel != nil {
			c.cancel()
		}
		c.stopped = c.timer.Stop()
	}
	done := c.stopped.Done()
	c.mu.Unlock()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

var parser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

func Parse(expression string) (cron.Schedule, error) {
	return parser.Parse(expression)
}

func NextOccurrence(expression, timezone string, after time.Time) (time.Time, error) {
	parsed, err := Parse(expression)
	if err != nil {
		return time.Time{}, err
	}
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return time.Time{}, err
	}
	next := parsed.Next(after.In(loc))
	if next.IsZero() {
		return time.Time{}, errors.New("no next occurrence")
	}
	return next, nil
}
