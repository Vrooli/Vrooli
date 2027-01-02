package baseline

import (
	"testing"
	"time"
)

func TestBaselineIdentityLifecyclePureOwnerReplay(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	current := LifecycleRecord{Scenario: "scenario", Branch: "main", Name: "before"}
	apply := func(event LifecycleEvent, generation int64, runID, message string) {
		t.Helper()
		expectedRunID := current.RunID
		if event == LifecycleBeginCapture {
			expectedRunID = ""
		}
		next, err := TransitionLifecycle(current, event, generation, expectedRunID, runID, message, now)
		if err != nil {
			t.Fatalf("TransitionLifecycle(%q, generation=%d): %v", event, generation, err)
		}
		current = next
	}
	apply(LifecycleBeginCapture, LifecycleGenerationAny, "run-1", "")
	if current.Generation != 1 || current.Status != LifecycleCapturing || current.RunID != "run-1" {
		t.Fatalf("first capture = %+v", current)
	}
	apply(LifecycleBeginCapture, LifecycleGenerationAny, "run-1", "") // identical run attachment resumes in place
	if current.Generation != 1 {
		t.Fatalf("same-run resume advanced generation: %+v", current)
	}
	apply(LifecycleReplaceCaptureRun, 1, "run-1-retry", "source changed; retrying")
	if current.Generation != 1 || current.RunID != "run-1-retry" || current.Error == "" {
		t.Fatalf("same-generation retry = %+v", current)
	}
	apply(LifecycleMarkReady, 1, "run-1-retry", "")
	apply(LifecycleMarkReady, 1, "run-1-retry", "") // exact settlement replay is idempotent
	if current.Status != LifecycleReady || current.Error != "" {
		t.Fatalf("ready capture = %+v", current)
	}
	apply(LifecycleMarkDeleted, 1, "run-1-retry", "deleted by operator")
	if current.Status != LifecycleDeleted || current.Generation != 1 {
		t.Fatalf("delete must retain generation tombstone: %+v", current)
	}

	beforeRejectedWrite := current
	if _, err := TransitionLifecycle(current, LifecycleMarkReady, 1, "run-1-retry", "run-1-retry", "", now); err == nil {
		t.Fatal("ready write reopened a deleted generation")
	}
	if current != beforeRejectedWrite {
		t.Fatal("rejected transition mutated the current value")
	}
	if _, err := TransitionLifecycle(current, LifecycleMarkFailed, 1, "run-old", "run-old", "stale", now); err == nil {
		t.Fatal("stale run settlement was accepted")
	}

	apply(LifecycleBeginCapture, LifecycleGenerationAny, "run-2", "")
	if current.Generation != 2 || current.Status != LifecycleCapturing || current.RunID != "run-2" {
		t.Fatalf("recapture after tombstone = %+v", current)
	}
	next, err := TransitionLifecycle(current, LifecycleReplaceCaptureRun, 2, "run-2", "run-2-a", "", now)
	if err != nil {
		t.Fatalf("first current capture retry rejected: %v", err)
	}
	current = next
	next, err = TransitionLifecycle(current, LifecycleReplaceCaptureRun, 2, "run-2-a", "run-2-b", "", now)
	if err != nil {
		t.Fatalf("second current capture retry rejected: %v", err)
	}
	current = next
	if _, err := TransitionLifecycle(current, LifecycleReplaceCaptureRun, 2, "run-2", "run-2-a", "stale intent", now); err == nil {
		t.Fatal("old same-generation snapshot intent regressed the retry run")
	}
	if _, err := TransitionLifecycle(current, LifecycleMarkFailed, 1, "run-1-retry", "run-1-retry", "stale failure", now); err == nil {
		t.Fatal("previous generation failure settled the current capture")
	}
	apply(LifecycleMarkFailed, 2, "run-2-b", "synthetic execution failure")
	apply(LifecycleBeginCapture, LifecycleGenerationAny, "run-3", "")
	if current.Generation != 3 || current.Status != LifecycleCapturing {
		t.Fatalf("recapture after failure = %+v", current)
	}
}

func TestSnapshotIntentRestoresLifecycleFence(t *testing.T) {
	intent := SnapshotIntent{LifecycleGeneration: 4, LifecyclePreviousRunID: "run-before-retry", Run: RunHandle{RunID: "run-after-retry"}}
	pending := intent.PendingCapture()
	if pending.LifecycleGeneration != 4 || pending.LifecyclePreviousRunID != "run-before-retry" || pending.Run.RunID != "run-after-retry" {
		t.Fatalf("restored pending capture lost lifecycle fence: %+v", pending)
	}
}

func TestBaselineIdentityLifecycleRejectsInvalidRunAndOverflow(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	base := LifecycleRecord{Scenario: "scenario", Branch: "main", Name: "before"}
	if _, err := TransitionLifecycle(base, LifecycleBeginCapture, LifecycleGenerationAny, "", "", "", now); err == nil {
		t.Fatal("capture without run identity was accepted")
	}
	base.Generation = int64(^uint64(0) >> 1)
	if _, err := TransitionLifecycle(base, LifecycleBeginCapture, LifecycleGenerationAny, "", "run-next", "", now); err == nil {
		t.Fatal("generation overflow was accepted")
	}
}
