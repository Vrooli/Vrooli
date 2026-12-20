package machineactivity

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/vrooli/api-core/eventbus"
)

// Events is the part of an eventbus.Client a publisher uses.
type Events interface {
	PublishDomainEvent(context.Context, eventbus.DomainEvent) error
}

// DefaultTimeout bounds one publish attempt.
const DefaultTimeout = 5 * time.Second

// Publisher reports a scenario's jobs. Publish never blocks the caller and
// never returns an error: a missing bus, a slow consumer or an invalid
// observation costs at most a log line, so job execution is never affected.
type Publisher struct {
	Source  string
	Events  Events
	Timeout time.Duration
	Logf    func(string, ...any)

	mu      sync.Mutex
	failing bool
	wg      sync.WaitGroup
}

// NewPublisher publishes as source through the discovered vrooli-events
// client. Callers register their event-publisher credential once per process
// with eventbus.UsePublisherCredentials, as for any other domain event.
func NewPublisher(ctx context.Context, source string) *Publisher {
	return &Publisher{Source: source, Events: eventbus.NewDiscoveredClient(ctx)}
}

// Publish sends a in the background.
func (p *Publisher) Publish(a Activity) {
	if p == nil || p.Events == nil {
		return
	}
	if a.SchemaVersion == 0 {
		a.SchemaVersion = SchemaVersion
	}
	if a.ObservedAt.IsZero() {
		a.ObservedAt = time.Now().UTC()
	}
	if err := a.Validate(); err != nil {
		p.logf("machine activity %s/%s not published: %v", p.Source, a.JobID, err)
		return
	}
	payload, err := a.Payload()
	if err != nil {
		p.logf("machine activity %s/%s not published: %v", p.Source, a.JobID, err)
		return
	}
	event := eventbus.DomainEvent{Source: p.Source, EventType: EventType(p.Source), Payload: payload, Occurred: a.ObservedAt}
	timeout := p.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		p.report(p.Events.PublishDomainEvent(ctx, event))
	}()
}

// Wait blocks until every started publish has finished. Tests and graceful
// shutdown use it; job code never needs to.
func (p *Publisher) Wait() {
	if p != nil {
		p.wg.Wait()
	}
}

// report logs the first failure of a streak and the recovery, not every event.
func (p *Publisher) report(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch {
	case err != nil && !p.failing:
		p.failing = true
		p.logf("machine activity from %s is not reaching Vrooli Events (jobs are unaffected): %v", p.Source, err)
	case err == nil && p.failing:
		p.failing = false
		p.logf("machine activity from %s is reaching Vrooli Events again", p.Source)
	}
}

func (p *Publisher) logf(format string, args ...any) {
	if p.Logf != nil {
		p.Logf(format, args...)
		return
	}
	log.Printf(format, args...)
}
