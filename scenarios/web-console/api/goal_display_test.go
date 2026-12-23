package main

import (
	"context"
	"errors"
	"testing"
	"time"
	"web-console/internal/sessionstore"
)

func TestGoalDisplayRedraw(t *testing.T) {
	o := goalObservation{Binding: "pane", OpenCode: true, Managed: true, ThreadID: "native", ReplyID: "done", Sequence: 4, OutputSequence: 4, UserSequence: 3, DisplayPending: true}
	if got := settleGoalDisplay(o, o); !got.Idle || got.DisplayPending || got.Reason != "" {
		t.Fatal(got)
	}
	for name, change := range map[string]func(*goalObservation){
		"user input":      func(n *goalObservation) { n.InputRevision++ },
		"new message":     func(n *goalObservation) { n.Sequence++ },
		"new reply":       func(n *goalObservation) { n.ReplyID = "other" },
		"new pane":        func(n *goalObservation) { n.Binding = "other" },
		"busy or draft":   func(n *goalObservation) { n.DisplayPending = false },
		"unmatched usage": func(n *goalObservation) { n.UsagePending = true },
	} {
		t.Run(name, func(t *testing.T) {
			n := o
			change(&n)
			got := settleGoalDisplay(o, n)
			if got.Idle || got.confirmDisplay(o.displayKey()) || n.confirmDisplay(o.displayKey()) {
				t.Fatal(got)
			}
		})
	}
	w := &OpenCodeWatcher{claimed: map[string]string{"native": "chat"}, contextUsage: map[string]openCodeContextUsage{"native": {ObservedAt: time.Now(), StepPending: true}}}
	s := &Server{opencodeWatcher: &OpenCodeWatcherGroup{captures: []*OpenCodeWatcher{w}}}
	s.goalOpenCodeUsage(sessionstore.Metadata{}, &o)
	if o.Idle || o.DisplayPending || o.confirmDisplay(o.displayKey()) {
		t.Fatal(o)
	}
}

func TestGoalDisplayOverride(t *testing.T) {
	f := fixtureGoal(t)
	f.o.OpenCode, f.o.ThreadID, f.o.Idle, f.o.DisplayPending = true, "native", false, true
	q := goalRequest{Action: "start", Mode: "managed", Objective: "ship"}
	ctx := context.Background()
	_, err := f.process(ctx, "chat", q, false)
	var conflict goalDisplayConflict
	if !errors.As(err, &conflict) || len(f.sent) != 0 {
		t.Fatal(err)
	}
	q.DisplayConfirmation = string(conflict)
	f.o.InputRevision++
	if _, err = f.process(ctx, "chat", q, false); err == nil || len(f.sent) != 0 {
		t.Fatal("accepted stale confirmation")
	}
	q.DisplayConfirmation = f.o.displayKey()
	f.send = func(_ context.Context, _ string, o goalObservation, msg string) error {
		if !o.Idle || !o.DisplayConfirmed {
			t.Fatal(o)
		}
		f.sent = append(f.sent, msg)
		return nil
	}
	if _, err = f.process(ctx, "chat", q, false); err != nil || len(f.sent) != 1 {
		t.Fatal(err, f.sent)
	}
	if _, err = f.process(ctx, "chat", q, false); err == nil || len(f.sent) != 1 {
		t.Fatal("duplicate delivery")
	}
}
