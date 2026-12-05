package runmanager

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestFollowAfterResumesFromReceivedSequenceAndRejectsStaleCursor(t *testing.T) {
	const scenario, runID = "demo", "resume-run"
	bc := newBroadcasterWithLimits(replayLimits{events: 2, bytes: 1 << 20})
	bc.publish(Event{Kind: EventRunStarted})                     // sequence 1, already received by the client
	bc.publish(Event{Kind: EventPhaseStarted, Phase: "unit"})    // sequence 2
	bc.publish(Event{Kind: EventPhaseCompleted, Phase: "setup"}) // sequence 3; oldest retained is now 2

	m := &Manager{runs: map[string]*activeRun{
		runKey(scenario, runID): {scenario: scenario, runID: runID, bc: bc},
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Reconnecting with the last sequence received must replay strictly newer
	// events, without duplicating sequence 1.
	replay, live, err := m.FollowAfter(ctx, scenario, runID, 1)
	if err != nil {
		t.Fatalf("FollowAfter resume: %v", err)
	}
	if len(replay) != 2 || replay[0].Sequence != 2 || replay[0].Phase != "unit" || replay[1].Sequence != 3 || replay[1].Phase != "setup" {
		t.Fatalf("resume replay = %#v, want sequences 2 and 3", replay)
	}

	// The same public manager path streams later events after the replay/live
	// handoff, closing the reconnect gap.
	bc.publish(Event{Kind: EventPhaseCompleted, Phase: "unit"}) // sequence 4
	select {
	case ev := <-live:
		if ev.Sequence != 4 || ev.Kind != EventPhaseCompleted {
			t.Fatalf("live event = %#v, want sequence 4 phase_completed", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for event published after reconnect")
	}

	// Advance the two-event replay tail until sequence 2 is evicted. A cursor
	// at 0 remains an explicit request for the retained history, while a
	// nonzero cursor that fell behind the tail must fail visibly.
	bc.publish(Event{Kind: EventPhaseStarted, Phase: "integration"}) // sequence 5; tail is now 4..5
	_, _, err = m.FollowAfter(ctx, scenario, runID, 0)
	if err != nil {
		t.Fatalf("zero cursor should receive bounded retained history: %v", err)
	}
	_, _, err = m.FollowAfter(ctx, scenario, runID, 1)
	if !errors.Is(err, ErrStaleCursor) {
		t.Fatalf("stale cursor error = %v, want ErrStaleCursor", err)
	}
}
