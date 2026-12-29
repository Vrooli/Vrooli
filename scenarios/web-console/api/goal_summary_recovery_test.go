package main

import (
	"context"
	"testing"
)

func TestGoalSummaryRecovery(t *testing.T) {
	for _, auto := range []bool{false, true} {
		f := fixtureGoal(t)
		f.request("start", 0)
		f.o.OpenCode = true
		f.o.ThreadID = "thread"
		f.o.Sequence, f.o.UserSequence, f.o.UserDigest = 6, 6, goalPromptDigest("ship")
		f.o.ReplyID = "step"
		f.o.InterruptedSummary = auto
		if !auto {
			f.o.OutputSequence = 7
			f.o.Sequence = 7
		}
		f.decide = func(context.Context, goalDecisionInput) (goalDecision, error) {
			return goalDecision{Status: "running", Prompt: "restore", Action: "continue", Compact: true}, nil
		}
		attempts := 0
		f.compact = func(_ context.Context, _ string, _ goalObservation, req string) (string, error) {
			if req == "" {
				attempts++
				return "retry", nil
			}
			if !auto && attempts == 1 {
				return "failed", nil
			}
			return "completed", nil
		}
		f.sweep(t.Context())
		if !auto {
			f.sweep(t.Context())
		}
		if len(f.sent) != 1 {
			t.Fatal("premature send")
		}
		f.sweep(t.Context())
		if len(f.sent) != 2 || f.sent[1] != "restore" || attempts != map[bool]int{true: 1, false: 2}[auto] {
			r, _ := f.load(t.Context(), "chat")
			t.Fatal(auto, attempts, f.sent, r.Goal.Reason)
		}
	}
}

func TestGoalSummaryFailureStopsAfterOneReplacement(t *testing.T) {
	f := fixtureGoal(t)
	f.request("start", 0)
	f.o.OpenCode, f.o.ThreadID, f.o.ReplyID = true, "thread", "step"
	f.o.Sequence, f.o.OutputSequence = 7, 7
	f.decide = func(context.Context, goalDecisionInput) (goalDecision, error) {
		return goalDecision{Status: "running", Prompt: "continue", Action: "continue", Compact: true}, nil
	}
	attempts := 0
	f.compact = func(_ context.Context, _ string, _ goalObservation, req string) (string, error) {
		if req != "" {
			return "failed", nil
		}
		attempts++
		if attempts == 1 {
			return "first", nil
		}
		return "second", nil
	}
	for range 6 {
		f.sweep(t.Context())
	}
	r, err := f.load(t.Context(), "chat")
	if err != nil || r.Goal.Status != "stalled" || attempts != 2 || len(f.sent) != 1 {
		t.Fatal(err, r.Goal, attempts, f.sent)
	}
}

func TestInterruptedSummaryDoesNotResumeUnrelatedInput(t *testing.T) {
	f := fixtureGoal(t)
	f.request("start", 0)
	f.o.OpenCode, f.o.InterruptedSummary, f.o.ThreadID, f.o.ReplyID = true, true, "thread", "step"
	f.o.Sequence, f.o.UserSequence, f.o.UserDigest = 7, 7, goalPromptDigest("different user request")
	f.decide = func(context.Context, goalDecisionInput) (goalDecision, error) {
		t.Fatal("decided on unrelated input")
		return goalDecision{}, nil
	}
	f.sweep(t.Context())
	r, err := f.load(t.Context(), "chat")
	if err != nil || r.Goal.Status != "stalled" || len(f.sent) != 1 {
		t.Fatal(err, r.Goal, f.sent)
	}
}

func TestGoalSummaryOutputLimit(t *testing.T) {
	for _, used := range []int64{425076, 0, 524288, 1010000} {
		f := fixtureGoal(t)
		v := f.request("start", 0)
		f.o.OpenCode, f.o.ThreadID, f.o.ReplyID = true, "thread", "step"
		f.o.Sequence, f.o.OutputSequence = 7, 7
		f.o.ContextLimit, f.o.ContextTokens = 1048576, used
		f.decide = func(_ context.Context, in goalDecisionInput) (goalDecision, error) {
			return goalDecision{Status: "running", Prompt: "continue " + in.Steering, Action: "continue", Compact: true}, nil
		}
		attempts := 0
		f.compact = func(_ context.Context, _ string, _ goalObservation, req string) (string, error) {
			if req != "" {
				return "summary_output_limit", nil
			}
			attempts++
			return "summary", nil
		}
		f.request("guide", v.Revision)
		f.sweep(t.Context())
		f.sweep(t.Context())
		r, _ := f.load(t.Context(), "chat")
		if used == 425076 {
			if attempts != 1 || len(f.sent) != 2 || r.Pending == nil || r.Compaction != nil {
				t.Fatal(used, attempts, f.sent, r.Goal.Reason)
			}
		} else {
			if attempts != 2 || len(f.sent) != 1 || r.Goal.Status != "stalled" {
				t.Fatal(used, attempts, f.sent, r.Goal.Reason)
			}
			f.o.ContextTokens = 425076
			f.request("guide", r.Revision)
			if attempts != 2 || len(f.sent) != 2 || f.sent[1] != "continue check docs" {
				t.Fatal("manual retry", attempts, f.sent)
			}
		}
	}
}
