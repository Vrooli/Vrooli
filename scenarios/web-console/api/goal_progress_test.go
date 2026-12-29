package main

import "testing"

func TestManagedGoalProgress(t *testing.T) {
	r := goalRecord{Goal: &conversationGoal{Status: "running", Mode: "managed"}, After: 3}
	o := goalObservation{Idle: true, OutputSequence: 4}
	check := func(want string) {
		t.Helper()
		if got := r.progress(o); got != want {
			t.Fatalf("progress = %q, want %q", got, want)
		}
	}
	check("Checking reply")
	r.Compaction = &pendingGoalCompaction{}
	check("Compacting context")
	r.Compaction = nil
	r.Pending = &goalReceipt{}
	check("Confirming delivery")
	r.Pending = nil
	r.After = 5
	check("")
	o.OutputSequence = 6
	o.Idle = false
	check("")
	o.Idle = true
	r.Goal.Status = "paused"
	check("")
	r.Goal.Status = "stalled"
	check("")
}
