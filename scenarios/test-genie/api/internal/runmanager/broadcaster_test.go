package runmanager

import (
	"strings"
	"testing"
)

func TestReplayLimitsReadFromInjectedEnvironment(t *testing.T) {
	values := map[string]string{
		"TEST_GENIE_EVENT_REPLAY_MAX_EVENTS": " 7 ",
		"TEST_GENIE_EVENT_REPLAY_MAX_BYTES":  "not-a-number",
	}
	limits := replayLimitsFromEnvironment(func(name string) string { return values[name] })
	if limits.events != 7 || limits.bytes != defaultReplayByteLimit {
		t.Fatalf("replay limits = %+v, want events=7 and default bytes=%d", limits, defaultReplayByteLimit)
	}
}

func TestBroadcasterAppliesInjectedReplayLimits(t *testing.T) {
	values := map[string]string{
		"TEST_GENIE_EVENT_REPLAY_MAX_EVENTS": "2",
		"TEST_GENIE_EVENT_REPLAY_MAX_BYTES":  "1048576",
	}
	b := newBroadcasterWithEnvironment(func(name string) string { return values[name] })
	for _, kind := range []string{EventRunStarted, EventPhaseStarted, EventPhaseCompleted} {
		b.publish(Event{Kind: kind})
	}
	replay, _, cancel := b.subscribe()
	defer cancel()
	if len(replay) != 2 || replay[0].Kind != EventPhaseStarted || replay[1].Kind != EventPhaseCompleted {
		t.Fatalf("replay = %#v, want the newest two events from injected limit", replay)
	}
}

func TestBroadcasterAppliesByteBudgetAndTruncatesMessages(t *testing.T) {
	b := newBroadcasterWithLimits(replayLimits{events: 10, bytes: 250})
	b.publish(Event{Kind: EventPhaseProgress, Message: strings.Repeat("a", maxEventMessageBytes+100)})
	b.publish(Event{Kind: EventPhaseProgress, Message: strings.Repeat("b", 80)})
	b.publish(Event{Kind: EventPhaseProgress, Message: strings.Repeat("c", 80)})

	replay, _, cancel := b.subscribe()
	defer cancel()
	if len(replay) == 0 || len(replay) > 2 {
		t.Fatalf("replay count = %d, want bounded non-empty tail", len(replay))
	}
	for _, event := range replay {
		if len(event.Message) > maxEventMessageBytes+len("… [truncated]") {
			t.Fatalf("message size = %d, exceeds bounded event message", len(event.Message))
		}
	}
}

func TestCompactEventDoesNotRetainTerminalResult(t *testing.T) {
	// Event intentionally has no result field. This test pins the replay
	// contract to its compact scalar fields so a future terminal payload cannot
	// quietly become an in-memory owner of complete phase evidence.
	event := compactEvent(Event{Kind: EventRunCompleted, Message: "complete"})
	if event.Kind != EventRunCompleted || event.Message != "complete" {
		t.Fatalf("compact terminal event = %#v", event)
	}
}
