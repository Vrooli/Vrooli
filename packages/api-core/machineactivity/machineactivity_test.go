package machineactivity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vrooli/api-core/eventbus"
)

var start = time.Date(2026, 12, 18, 13, 0, 0, 0, time.UTC)

func at(minutes int) *time.Time {
	t := start.Add(time.Duration(minutes) * time.Minute)
	return &t
}

func running() Activity {
	progress := 64
	return Activity{SchemaVersion: SchemaVersion, JobID: "job-1", ObjectType: "image_job", Title: "Upscale 40 photos",
		Facts:      Facts{Category: CategoryGeneration, State: StateRunning, Detail: "26 of 40", ProgressPercent: &progress, PlannedStart: at(0), PlannedEnd: at(90), ActualStart: at(2)},
		OwnerRoute: "/jobs/job-1", Sequence: SequenceAt(start), ObservedAt: start}
}

func TestEventTypeFollowsTheBusSegmentConvention(t *testing.T) {
	if got := EventType("image-tools"); got != "image_tools.activity.v1" {
		t.Fatalf("EventType = %q", got)
	}
	if !strings.HasSuffix(EventType("agent-manager"), strings.TrimPrefix(EventPattern, "*")) {
		t.Fatalf("pattern %q does not cover the event type", EventPattern)
	}
}

func TestValidateAcceptsEachLifecycleState(t *testing.T) {
	queued := running()
	queued.State, queued.ActualStart, queued.ProgressPercent = StateQueued, nil, nil
	done := running()
	done.State, done.ActualEnd = StateDone, at(80)
	failed := done
	failed.State = StateFailed
	// A job canceled while queued ends without ever starting.
	canceled := queued
	canceled.State, canceled.ActualEnd = StateCanceled, at(5)
	for _, a := range []Activity{queued, running(), done, failed, canceled} {
		if err := a.Validate(); err != nil {
			t.Fatalf("%s: %v", a.State, err)
		}
	}
}

func TestValidateRefusesInconsistentObservations(t *testing.T) {
	cases := map[string]func(*Activity){
		"version":             func(a *Activity) { a.SchemaVersion = 2 },
		"job id":              func(a *Activity) { a.JobID = "../job" },
		"title":               func(a *Activity) { a.Title = " padded" },
		"long title":          func(a *Activity) { a.Title = strings.Repeat("a", 141) },
		"category":            func(a *Activity) { a.Category = "health" },
		"state":               func(a *Activity) { a.State = "paused" },
		"progress":            func(a *Activity) { p := 101; a.ProgressPercent = &p },
		"route scheme":        func(a *Activity) { a.OwnerRoute = "https://example.com" },
		"route protocol":      func(a *Activity) { a.OwnerRoute = "//example.com/x" },
		"sequence":            func(a *Activity) { a.Sequence = 0 },
		"observed":            func(a *Activity) { a.ObservedAt = time.Time{} },
		"no start":            func(a *Activity) { a.PlannedStart, a.PlannedEnd, a.ActualStart = nil, nil, nil; a.State = StateQueued },
		"planned order":       func(a *Activity) { a.PlannedEnd = at(0) },
		"running without end": func(a *Activity) { a.ActualStart = nil },
		"running with end":    func(a *Activity) { a.ActualEnd = at(5) },
		"queued started":      func(a *Activity) { a.State = StateQueued },
		"done without end":    func(a *Activity) { a.State = StateDone },
		"end before start":    func(a *Activity) { a.State = StateDone; a.ActualEnd = at(1) },
	}
	for name, mutate := range cases {
		a := running()
		mutate(&a)
		if err := a.Validate(); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s: err = %v", name, err)
		}
	}
}

func TestPayloadRoundTripsThroughDecode(t *testing.T) {
	payload, err := running().Payload()
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(payload)
	got, err := Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.Sequence != running().Sequence || *got.ProgressPercent != 64 || !got.ActualStart.Equal(*at(2)) || got.Category != CategoryGeneration {
		t.Fatalf("round trip = %+v", got)
	}
	if _, err := Decode([]byte(`{"schemaVersion":1,"unknown":true}`)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown field err = %v", err)
	}
}

type recordingEvents struct {
	mu     sync.Mutex
	events []eventbus.DomainEvent
	err    error
	block  chan struct{}
}

func (r *recordingEvents) PublishDomainEvent(ctx context.Context, event eventbus.DomainEvent) error {
	if r.block != nil {
		select {
		case <-r.block:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, event)
	return r.err
}

func TestPublisherSendsTheSourceEventType(t *testing.T) {
	events := &recordingEvents{}
	p := &Publisher{Source: "image-tools", Events: events, Logf: t.Logf}
	p.Publish(running())
	p.Wait()
	if len(events.events) != 1 {
		t.Fatalf("published %d events", len(events.events))
	}
	event := events.events[0]
	if event.Source != "image-tools" || event.EventType != "image_tools.activity.v1" || !event.Occurred.Equal(start) {
		t.Fatalf("event = %+v", event)
	}
	if event.Payload["jobId"] != "job-1" || event.Payload["state"] != "running" {
		t.Fatalf("payload = %v", event.Payload)
	}
}

func TestPublisherIsBestEffort(t *testing.T) {
	var logs []string
	logf := func(format string, args ...any) { logs = append(logs, fmt.Sprintf(format, args...)) }

	// An unreachable bus never blocks the caller and logs once per streak.
	block := make(chan struct{})
	events := &recordingEvents{err: errors.New("connection refused"), block: block}
	p := &Publisher{Source: "image-tools", Events: events, Timeout: time.Second, Logf: logf}
	returned := make(chan struct{})
	go func() {
		p.Publish(running())
		p.Publish(running())
		close(returned)
	}()
	select {
	case <-returned:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("Publish blocked on the bus")
	}
	close(block)
	p.Wait()
	if len(logs) != 1 || !strings.Contains(logs[0], "jobs are unaffected") {
		t.Fatalf("logs = %q", logs)
	}

	// An invalid observation is dropped with a log line, never sent.
	bad := running()
	bad.Title = ""
	p.Publish(bad)
	p.Wait()
	if len(events.events) != 2 || len(logs) != 2 {
		t.Fatalf("events=%d logs=%q", len(events.events), logs)
	}

	// A nil publisher (no bus configured) is a no-op.
	var none *Publisher
	none.Publish(running())
	none.Wait()
}
