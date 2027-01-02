package flow_test

import (
	"testing"
	"time"

	"git-control-tower/internal/baseline"
	"git-control-tower/internal/baseline/lifecycleflow/flow/generated"
)

func TestBaselineIdentityLifecycleFormalReplay(t *testing.T) {
	generated.RunReplay(t, transitionProductionLifecycle)
}

func transitionProductionLifecycle(state generated.Status, event generated.Event) (generated.Status, error) {
	status := baseline.LifecycleStatus(state)
	generation := int64(1)
	runID := "run-current"
	if state == generated.BaselineIdentityLifecycleAbsent {
		status, generation, runID = "", 0, ""
	}
	record := baseline.LifecycleRecord{Scenario: "scenario", Branch: "main", Name: "before", Generation: generation, Status: status, RunID: runID}
	ownerEvent := map[generated.Event]baseline.LifecycleEvent{
		generated.BaselineIdentityLifecycleBeginCapture: baseline.LifecycleBeginCapture,
		generated.BaselineIdentityLifecycleReplaceRun:   baseline.LifecycleReplaceCaptureRun,
		generated.BaselineIdentityLifecycleMarkReady:    baseline.LifecycleMarkReady,
		generated.BaselineIdentityLifecycleMarkFailed:   baseline.LifecycleMarkFailed,
		generated.BaselineIdentityLifecycleMarkDeleted:  baseline.LifecycleMarkDeleted,
	}[event]
	if event == generated.BaselineIdentityLifecycleBeginCapture {
		runID = "run-next"
		if state == generated.BaselineIdentityLifecycleCapturing {
			runID = record.RunID
		}
	}
	if event == generated.BaselineIdentityLifecycleReplaceRun {
		runID = "run-retry"
	}
	if runID == "" && event == generated.BaselineIdentityLifecycleMarkDeleted {
		runID = "legacy-run"
	}
	expectedGeneration := generation
	if event == generated.BaselineIdentityLifecycleBeginCapture {
		expectedGeneration = baseline.LifecycleGenerationAny
	}
	expectedRunID := record.RunID
	if event == generated.BaselineIdentityLifecycleBeginCapture {
		expectedRunID = ""
	}
	next, err := baseline.TransitionLifecycle(record, ownerEvent, expectedGeneration, expectedRunID, runID, "formal replay", time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC))
	if next.Status == "" {
		return generated.BaselineIdentityLifecycleAbsent, err
	}
	return generated.Status(next.Status), err
}
