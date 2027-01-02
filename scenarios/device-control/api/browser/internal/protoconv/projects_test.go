package protoconv

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
)

func TestProjectStatsToProto(t *testing.T) {
	now := time.Now()
	stats := &database.ProjectStats{
		ProjectID:      uuid.New(),
		WorkflowCount:  5,
		ExecutionCount: 7,
		LastExecution:  &now,
	}

	pb := ProjectStatsToProto(stats.ProjectID, stats)
	if pb.ProjectId != stats.ProjectID.String() {
		t.Fatalf("project_id mismatch")
	}
	if pb.WorkflowCount != int32(stats.WorkflowCount) {
		t.Fatalf("workflow_count mismatch")
	}
	if pb.ExecutionCount != int32(stats.ExecutionCount) {
		t.Fatalf("execution_count mismatch")
	}
	if pb.LastExecution == nil || !pb.LastExecution.AsTime().Equal(now) {
		t.Fatalf("expected last_execution set")
	}
}

func TestProjectStatsKeepRequestedIdentity(t *testing.T) {
	id := uuid.New()
	for _, stats := range []*database.ProjectStats{nil, {ProjectID: uuid.New(), WorkflowCount: 3, ExecutionCount: 4}} {
		pb := ProjectStatsToProto(id, stats)
		if pb.ProjectId != id.String() || pb.WorkflowCount != 0 || pb.ExecutionCount != 0 || pb.LastExecution != nil {
			t.Error("project received unrelated statistics")
		}
	}
}
