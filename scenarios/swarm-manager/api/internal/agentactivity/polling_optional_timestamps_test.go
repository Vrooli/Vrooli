package agentactivity

import (
	"reflect"
	"testing"

	"swarm-manager/internal/agentmanager"
)

func TestApplyRunStateKeepsKnownTimestampsWhenRefreshOmitsThem(t *testing.T) {
	t.Parallel()

	record := Record{
		ActivityID: "activity-1",
		Status:     StatusRunning,
		StartedAt:  "2026-11-22T11:00:00Z",
		UpdatedAt:  "2026-11-22T11:03:00Z",
		TaskID:     "task-7",
	}
	before := record

	changed, err := applyRunStateToRecord(&record, agentmanager.RunState{Status: "running"})
	if err != nil {
		t.Fatalf("applyRunStateToRecord: %v", err)
	}
	if changed {
		t.Fatal("refresh without optional timestamps reported a change")
	}
	if !reflect.DeepEqual(record, before) {
		t.Fatalf("refresh changed persisted record: got %+v, want %+v", record, before)
	}
}
