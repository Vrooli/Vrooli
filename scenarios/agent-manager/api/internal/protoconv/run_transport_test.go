package protoconv

import (
	"testing"

	"agent-manager/internal/domain"

	"github.com/google/uuid"
)

// This file covers run transport behavior whose evidence must survive protobuf conversion.

func TestRunEventToProtoOversizedExitRemainsUnknown(t *testing.T) {
	code := int(4294967296)
	raw := `{"metadata":{"exit_code":4294967296}}`
	data := &domain.ToolResultEventData{ExitCode: &code, Success: true, RawOutputJSON: raw}
	got := RunEventToProto(&domain.RunEvent{ID: uuid.New(), RunID: uuid.New(), EventType: domain.EventTypeToolResult, Data: data}).GetToolResult()
	if got.ExitCode != nil || got.OutcomeKnown == nil || got.GetOutcomeKnown() || got.Success || got.RawOutputJson != raw {
		t.Fatalf("public=%+v", got)
	}
	if data.ExitCode != &code || !data.Success {
		t.Fatal("conversion rewrote durable evidence")
	}
}

func TestRunActionsReviewUnavailableReasonRoundTrip(t *testing.T) {
	want := "The workspace sandbox was deleted before this decision was completed."
	run := &domain.Run{ID: uuid.New(), Actions: &domain.RunActions{CanReview: true, CanApprove: false, CanReject: false, ReviewUnavailableReason: want}}
	got := RunFromProto(RunToProto(run))
	if got.Actions == nil || got.Actions.ReviewUnavailableReason != want {
		t.Fatalf("review unavailable reason did not round trip: %+v", got.Actions)
	}
}

func TestRunToProtoExposesAdmissionContractSnapshotAndBinding(t *testing.T) {
	parentID := uuid.New()
	raw := []byte("{\"target\": \"exact\"}\n")
	run := &domain.Run{ID: uuid.New(), AdmissionContracts: []domain.AdmissionContractSnapshot{{ContractID: "research:topic:stream", JSONSnapshot: raw, SHA256: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}}, AdmissionContractBinding: &domain.AdmissionContractBinding{ParentRunID: parentID.String(), ContractID: "research:topic:stream", SHA256: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}}
	got := RunToProto(run)
	if len(got.GetAdmissionContracts()) != 1 || string(got.GetAdmissionContracts()[0].GetJsonSnapshot()) != string(raw) || got.GetAdmissionContractBinding() == nil || got.GetAdmissionContractBinding().GetParentRunId() != parentID.String() {
		t.Fatalf("admission facts disappeared from exact run read: %+v", got)
	}
}
