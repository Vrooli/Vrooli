package main

import (
	"context"
	"testing"
	"time"
)

func receiptFixture(t *testing.T) *goalFixture {
	f := fixtureGoal(t)
	f.o.OpenCode = true
	f.o.ThreadID = "thread"
	f.request("start", 0)
	f.o.OutputSequence, f.o.Sequence = 6, 6
	f.o.Output = "more"
	return f
}

func TestGoalReceiptAfterManualEnter(t *testing.T) {
	f := receiptFixture(t)
	ctx := t.Context()
	f.send = func(_ context.Context, _ string, _ goalObservation, p string) error {
		f.sent = append(f.sent, p)
		return errGoalPasteTimeout
	}
	f.sweep(ctx)
	s := f.request("", 0)
	if s.Goal.Status != "stalled" || s.Goal.Turns != 1 {
		t.Fatal(s.Goal)
	}
	f.o.Idle = false
	f.o.UserDigest = goalPromptDigest("next")
	f.o.UserSequence = 6
	f.sweep(ctx)
	if s = f.request("", 0); s.Goal.Status != "stalled" {
		t.Fatal("old input acknowledged")
	}
	f.o.UserSequence, f.o.Sequence = 7, 7
	f.o.Binding = "other"
	f.sweep(ctx)
	if s = f.request("", 0); s.Goal.Status != "stalled" {
		t.Fatal("foreign input acknowledged")
	}
	f.o.Binding = "chat/thread"
	f.o.UserDigest = goalPromptDigest("something else")
	f.sweep(ctx)
	if s = f.request("", 0); s.Goal.Status != "stalled" {
		t.Fatal("wrong input acknowledged")
	}
	f.o.UserDigest = goalPromptDigest("next")
	f.sweep(ctx)
	f.sweep(ctx)
	if s = f.request("", 0); s.Goal.Status != "running" || s.Goal.Turns != 2 || len(f.sent) != 2 {
		t.Fatal(s.Goal, f.sent)
	}
}

func TestGoalReceiptRequiresNativeMessageAfterEnter(t *testing.T) {
	f := receiptFixture(t)
	ctx := t.Context()
	f.sweep(ctx)
	r, err := f.load(ctx, "chat")
	if err != nil || r.Pending == nil || r.Goal.Turns != 1 {
		t.Fatal(r, err)
	}
	r.Pending.Started = time.Now().Add(-30 * time.Second)
	if err := f.save(ctx, "chat", &r); err != nil {
		t.Fatal(err)
	}
	f.sweep(ctx)
	if s := f.request("", 0); s.Goal.Status != "stalled" || len(f.sent) != 2 {
		t.Fatal(s.Goal, f.sent)
	}
	f.o.UserSequence, f.o.Sequence = 7, 8
	f.o.UserDigest = goalPromptDigest("next")
	f.o.OutputSequence, f.o.Output = 8, "done"
	f.sweep(ctx)
	f.sweep(ctx)
	if s := f.request("", 0); s.Goal.Turns != 2 || len(s.Goal.Checks) != 1 || len(f.sent) != 2 {
		t.Fatal(s.Goal, f.sent)
	}
}

func TestGoalReceiptLegacyResumeAdoptsSubmittedTurn(t *testing.T) {
	f := receiptFixture(t)
	r, _ := f.load(t.Context(), "chat")
	r.After = 6
	r.note("stalled", "Review delivery", "Delivery could not be confirmed.")
	if err := f.save(t.Context(), "chat", &r); err != nil {
		t.Fatal(err)
	}
	f.o.Idle = false
	f.o.UserSequence, f.o.Sequence = 7, 7
	f.o.UserDigest = goalPromptDigest("next")
	if !f.request("", 0).CanTrack {
		t.Fatal("manual submission was not recognized")
	}
	s := f.request("track", r.Revision)
	if s.Goal.Status != "running" || s.Goal.Turns != 2 || len(f.sent) != 1 {
		t.Fatal(s.Goal, f.sent)
	}
}

func TestGoalReceiptLateReadAndOperatorControl(t *testing.T) {
	for _, action := range []string{"read", "pause", "stop"} {
		t.Run(action, func(t *testing.T) {
			f := receiptFixture(t)
			ctx := t.Context()
			f.sweep(ctx)
			r, err := f.load(ctx, "chat")
			if err != nil || r.Pending == nil {
				t.Fatal(err)
			}
			if action == "read" {
				r.Pending.Started = time.Now().Add(-7 * time.Hour)
				if err := f.save(ctx, "chat", &r); err != nil {
					t.Fatal(err)
				}
				f.sweep(ctx)
				if s := f.request("", 0); s.Goal.Status != "stalled" {
					t.Fatal(s.Goal)
				}
			} else {
				f.request(action, r.Revision)
			}
			f.o.UserSequence, f.o.Sequence = 7, 7
			f.o.Idle = false
			f.o.UserDigest = goalPromptDigest("next")
			f.sweep(ctx)
			s := f.request("", 0)
			want := map[string]string{"read": "running", "pause": "paused", "stop": "stopped"}[action]
			if s.Goal.Status != want || len(f.sent) != 2 {
				t.Fatal(s.Goal, f.sent)
			}
		})
	}
}

func TestGoalTrackAfterMissingVerdict(t *testing.T) {
	f := receiptFixture(t)
	r, _ := f.load(t.Context(), "chat")
	r.After = 6
	r.note("stalled", "Needs review", goalMissingVerdict)
	if err := f.save(t.Context(), "chat", &r); err != nil {
		t.Fatal(err)
	}
	f.o.UserDigest = goalPromptDigest("go further")
	f.o.UserSequence = 6
	if f.request("", 0).CanTrack {
		t.Fatal("adopted same turn")
	}
	f.o.UserSequence, f.o.Sequence = 7, 8
	f.o.OutputSequence, f.o.Output = 8, "GOAL-STATUS: continue - next film"
	f.o.UserAt, f.o.ReplyAt = time.Now().Add(-time.Minute), time.Now()
	if v := f.request("", 0); len(v.Recent) != 2 || v.Recent[0].Detail != "next film" || v.Revision != r.Revision {
		t.Fatal(v)
	}
	if !f.request("", 0).CanTrack {
		t.Fatal("missing later operator turn")
	}
	if s := f.request("track", r.Revision); s.Goal.Status != "running" || len(f.sent) != 1 {
		t.Fatal(s.Goal, f.sent)
	}
}
