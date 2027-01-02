package certification

import (
	"context"
	"strings"
	"testing"

	browserbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	browserexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	browsertimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type browserAssertionOwnerFake struct {
	execution *browserexecution.Execution
	timeline  *browsertimeline.ExecutionTimeline
	gotExec   string
	gotTime   string
}

func (f *browserAssertionOwnerFake) GetExecution(_ context.Context, id string) (*browserexecution.Execution, error) {
	f.gotExec = id
	return f.execution, nil
}

func (f *browserAssertionOwnerFake) GetExecutionTimeline(_ context.Context, id string) (*browsertimeline.ExecutionTimeline, error) {
	f.gotTime = id
	return f.timeline, nil
}

func TestVerifyBrowserAssertionOwnerReceiptBindsExecutionTargetAndAssertionEvent(t *testing.T) {
	result, assertion, owner := browserOwnerFixture(t)
	const executionID = "00000000-0000-4000-8000-000000000077"
	const nodeID = "00000000-0000-4000-8000-000000000078"
	proof, err := VerifyBrowserAssertionOwnerReceipt(context.Background(), owner, result, assertion)
	if err != nil {
		t.Fatal(err)
	}
	if owner.gotExec != executionID || owner.gotTime != executionID || proof.NodeID != nodeID || proof.TargetMachine != result.Target.MachineID || proof.TargetNode != result.Target.NodeID || proof.TargetGeneration != result.Target.Generation {
		t.Fatalf("Device Control owner proof lost execution or target identity: %+v (reads %q/%q)", proof, owner.gotExec, owner.gotTime)
	}
	if err := validateBrowserAssertionOwnerProof(&proof, result.Target, &assertion); err != nil {
		t.Fatalf("valid Device Control owner proof failed projection validation: %v", err)
	}
}

func TestVerifyBrowserAssertionOwnerReceiptRefusesTargetDriftDuplicateAndFailedAssertion(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(DriverResult, *browserAssertionOwnerFake)
		want   string
	}{
		{"target drift", func(_ DriverResult, owner *browserAssertionOwnerFake) {
			owner.execution.Parameters.Env[browserTargetNodeParam] = &commonv1.JsonValue{Kind: &commonv1.JsonValue_StringValue{StringValue: "other-node"}}
		}, "target environment"},
		{"failed assertion", func(_ DriverResult, owner *browserAssertionOwnerFake) {
			owner.timeline.Entries[0].Context.Assertion.Success = false
		}, "no successful assertion"},
		{"duplicate event", func(_ DriverResult, owner *browserAssertionOwnerFake) {
			duplicate := *owner.timeline.Entries[0]
			owner.timeline.Entries = append(owner.timeline.Entries, &duplicate)
		}, "duplicate timeline"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result, assertion, owner := browserOwnerFixture(t)
			tc.mutate(result, owner)
			if _, err := VerifyBrowserAssertionOwnerReceipt(context.Background(), owner, result, assertion); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("owner evidence should fail with %q, got %v", tc.want, err)
			}
		})
	}
}

func browserOwnerFixture(t *testing.T) (DriverResult, TestGenieAssertionProof, *browserAssertionOwnerFake) {
	t.Helper()
	const executionID = "00000000-0000-4000-8000-000000000077"
	const workflowID = "00000000-0000-4000-8000-000000000079"
	const nodeID = "00000000-0000-4000-8000-000000000078"
	result := DriverResult{Cell: CellID{CaseID: "UX-01", Lane: LaneBrowserUI, TargetGround: TargetGroundQEMU}, Target: Target{Ground: TargetGroundQEMU, MachineID: "local-qemu:guest-7", NodeID: "node-7", Generation: 3, Transport: "bridge", Architecture: "amd64", OS: "ubuntu-24.04"}}
	assertion := TestGenieAssertionProof{Envelope: TestGenieAssertionArtifact{AssertionOwner: "Device Control", OwnerReceiptRef: "device-control-execution://" + executionID + "/" + nodeID}}
	completed := timestamppb.Now()
	env := map[string]*commonv1.JsonValue{
		browserTargetMachineParam:    {Kind: &commonv1.JsonValue_StringValue{StringValue: result.Target.MachineID}},
		browserTargetNodeParam:       {Kind: &commonv1.JsonValue_StringValue{StringValue: result.Target.NodeID}},
		browserTargetGenerationParam: {Kind: &commonv1.JsonValue_IntValue{IntValue: int64(result.Target.Generation)}},
	}
	execution := &browserexecution.Execution{ExecutionId: executionID, WorkflowId: workflowID, Status: browserbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED, CompletedAt: completed, Parameters: &browserexecution.ExecutionParameters{Env: env}, Result: &browserexecution.ExecutionResult{Success: true}}
	node := nodeID
	entry := &browsertimeline.TimelineEntry{Id: "event-1", NodeId: &node, Context: &browserbase.EventContext{Origin: &browserbase.EventContext_ExecutionId{ExecutionId: executionID}, Success: new(true), Assertion: &browserbase.AssertionResult{Mode: browserbase.AssertionMode_ASSERTION_MODE_VISIBLE, Selector: "[data-testid=ready]", Success: true}}}
	owner := &browserAssertionOwnerFake{execution: execution, timeline: &browsertimeline.ExecutionTimeline{ExecutionId: executionID, WorkflowId: workflowID, Status: browserbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED, CompletedAt: completed, Entries: []*browsertimeline.TimelineEntry{entry}}}
	return result, assertion, owner
}
