package access

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"tunnel-manager/internal/logging"
)

const (
	// DefaultInterval is how often all addresses are looked at.
	DefaultInterval = 5 * time.Minute
	// roundBudget ends a round that hangs.
	roundBudget = 3 * time.Minute
)

// Notifier hands a notice to the person.
type Notifier interface {
	Send(ctx context.Context, n Notice) error
}

// Watcher makes a round at start, after every change to the tunnel, every few
// minutes, and a minute after something was seen open for the first time.
type Watcher struct {
	service  *service
	notifier Notifier
	logger   logging.Logger
	interval time.Duration
	poke     chan struct{}
	// after is a test seam for time.After.
	after func(time.Duration) <-chan time.Time
}

// WatcherConfig wires a watcher.
type WatcherConfig struct {
	Service  *service
	Notifier Notifier
	Logger   logging.Logger
	Interval time.Duration
}

// NewWatcher builds the watcher.
func NewWatcher(c WatcherConfig) *Watcher {
	if c.Interval <= 0 {
		c.Interval = DefaultInterval
	}
	if c.Logger == nil {
		c.Logger = logging.Default()
	}
	return &Watcher{service: c.Service, notifier: c.Notifier, logger: c.Logger, interval: c.Interval,
		poke: make(chan struct{}, 1), after: time.After}
}

// Changed asks for a round soon. It never waits.
func (w *Watcher) Changed() {
	select {
	case w.poke <- struct{}{}:
	default:
	}
}

// Run makes rounds until ctx ends.
func (w *Watcher) Run(ctx context.Context) {
	for ctx.Err() == nil {
		next := w.interval
		if w.once(ctx) {
			next = min(next, secondLook+time.Second)
		}
		select {
		case <-ctx.Done():
		case <-w.poke:
		case <-w.after(next):
		}
	}
}

// once makes a round and says whether something needs another look soon: what
// was seen open once, and what just came back.
func (w *Watcher) once(ctx context.Context) (waiting bool) {
	round, cancel := context.WithTimeout(ctx, roundBudget)
	defer cancel()
	start := w.service.deps.Clock.Now().UTC()
	result, err := w.service.Repair(round, Order{})
	if err != nil && ctx.Err() == nil {
		w.logger.Printf("[tunnel-manager] access round failed (will retry): %v", err)
	}
	for _, s := range result.Steps {
		w.logger.Printf("[tunnel-manager] access %s %s host=%q", s.Action, s.Outcome, s.Host)
	}
	if err := w.service.deliver(ctx, w.notifier, start); err != nil && ctx.Err() == nil {
		w.logger.Printf("[tunnel-manager] access notice not delivered (will retry): %v", err)
	}
	return slices.ContainsFunc(result.Steps, func(s Step) bool {
		return s.Outcome == Waiting || s.Action == ReopenAddress && s.Outcome == Done
	})
}

// deliver sends the notice that is waiting. One that isn't accepted stays for
// the next round. What waited since before this round, which started at start,
// is brought up to date first, so that the person gets one message about how
// things are and not one for each time they changed.
func (s *service) deliver(ctx context.Context, to Notifier, start time.Time) error {
	if to == nil {
		return nil
	}
	waiting, err := s.deps.Store.waitingNotices(ctx)
	if err != nil {
		return err
	}
	if len(waiting) > 0 && waiting[0].Since.Before(start) {
		waiting, err = s.refreshNotices(ctx, waiting, start)
		if err != nil {
			return err
		}
	}
	for _, n := range waiting {
		if err := to.Send(ctx, n); err != nil {
			return err
		}
		if err := s.deps.Store.dropNotice(ctx, n.ID); err != nil {
			return err
		}
	}
	return nil
}

// A delayed notice describes the latest observation. Keep the previous
// delivery identifier if its content still matches.
func (s *service) refreshNotices(ctx context.Context, waiting []Notice, start time.Time) ([]Notice, error) {
	last := s.lastReport()
	if last == nil || last.CheckedAt.Before(start) {
		return nil, nil
	}
	now, err := s.catchUp(ctx, waiting[0].Since, *last)
	if err != nil {
		return nil, err
	}
	if len(waiting) == 1 && now != nil && now.Title == waiting[0].Title && now.Body == waiting[0].Body {
		return waiting, nil
	}
	if err := s.deps.Store.rewriteNotices(ctx, waiting, now); err != nil {
		return nil, err
	}
	return s.deps.Store.waitingNotices(ctx)
}

// staleAfter is when the last look is too old to rely on.
const staleAfter = 4 * DefaultInterval

// Healthy says, for the health answer, what is wrong with the published
// addresses right now.
func (s *service) Healthy(ctx context.Context) error {
	last := s.lastReport()
	if last == nil {
		return errors.New("the published addresses haven't been checked yet")
	}
	if age := s.deps.Clock.Now().Sub(last.CheckedAt); age > staleAfter {
		return fmt.Errorf("the published addresses were last checked %s ago", age.Round(time.Minute))
	}
	open := 0
	for _, f := range last.Findings {
		if f.Address.Published && f.State == Open && f.Declared == nil {
			open++
		}
	}
	closures, err := s.deps.Store.Closures(ctx)
	if err != nil {
		return err
	}
	if open > 0 || len(closures) > 0 {
		return fmt.Errorf("%s open to everyone, %s closed because of it", plural(open, "address is", "addresses are"), plural(len(closures), "address is", "addresses are"))
	}
	return nil
}
