package protoconv

import (
	"bytes"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"google.golang.org/protobuf/encoding/protojson"
)

func containsJSONField(data []byte, field string) bool {
	return bytes.Contains(data, []byte(`"`+field+`"`))
}

func TestExecutionToProto(t *testing.T) {
	now := time.Now().UTC()
	completed := now.Add(2 * time.Minute)
	parent := uuid.New()

	exec := &database.ExecutionIndex{
		ID:            uuid.New(),
		WorkflowID:    uuid.New(),
		Status:        database.ExecutionStatusRunning,
		StartedAt:     now,
		CompletedAt:   &completed,
		ResumedFromID: &parent,
		ResultPath:    "private-result-path",
		CreatedAt:     now.Add(-time.Minute),
		UpdatedAt:     now,
		ErrorMessage:  "boom",
	}

	pb, err := ExecutionToProto(exec)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if pb.GetExecutionId() != exec.ID.String() {
		t.Fatalf("expected id %s, got %s", exec.ID, pb.GetExecutionId())
	}
	if pb.GetWorkflowId() != exec.WorkflowID.String() {
		t.Fatalf("expected workflow_id %s, got %s", exec.WorkflowID, pb.GetWorkflowId())
	}
	if pb.GetResumedFrom() != parent.String() || !pb.CompletedAt.AsTime().Equal(completed) {
		t.Fatal("missing execution lifecycle fields")
	}
	if pb.Parameters != nil || bytes.Contains([]byte(pb.String()), []byte("private-result-path")) {
		t.Fatal("exposed private receipt fields")
	}
	if pb.Error == nil || pb.GetError() != "boom" {
		t.Fatalf("expected error \"boom\", got %v", pb.Error)
	}

	// Ensure JSON uses proto field names (snake_case).
	data, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(pb)
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	if !containsJSONField(data, "workflow_id") {
		t.Fatalf("expected workflow_id field in marshalled JSON: %s", string(data))
	}
}

// [REQ:BAS-RH-J24] Malformed receipts must not become successful public responses.
func TestRecordingReceiptValidation(t *testing.T) {
	for _, stamp := range []string{"", "invalid", "2026-09-22T12:00:00+25:00"} {
		if _, err := StartRecordingToProto(&driver.StartRecordingResponse{SessionID: "s", RecordingID: "r", StartedAt: stamp}); err == nil {
			t.Errorf("accepted start timestamp %q", stamp)
		}
		if _, err := StopRecordingToProto(&driver.StopRecordingResponse{SessionID: "s", RecordingID: "r", StoppedAt: stamp}); err == nil {
			t.Errorf("accepted stop timestamp %q", stamp)
		}
	}
	if _, err := StartRecordingToProto(nil); err == nil {
		t.Error("accepted nil start")
	}
	if _, err := StopRecordingToProto(nil); err == nil {
		t.Error("accepted nil stop")
	}
	if _, err := RecordingStatusToProto(nil); err == nil {
		t.Error("accepted nil status")
	}
	for _, count := range []int{-1, 2147483648} {
		if _, err := StopRecordingToProto(&driver.StopRecordingResponse{SessionID: "s", RecordingID: "r", StoppedAt: "2026-09-22T12:00:00Z", ActionCount: count}); err == nil {
			t.Errorf("accepted stop count %d", count)
		}
		if _, err := RecordingStatusToProto(&driver.RecordingStatusResponse{SessionID: "s", ActionCount: count}); err == nil {
			t.Errorf("accepted status count %d", count)
		}
	}
	idle, err := RecordingStatusToProto(&driver.RecordingStatusResponse{SessionID: "s"})
	if err != nil || idle.GetStartedAt() != nil || idle.GetIsRecording() {
		t.Fatalf("idle receipt not preserved: %v, %v", idle, err)
	}
}
