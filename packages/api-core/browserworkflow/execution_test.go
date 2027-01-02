package browserworkflow

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	basbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	basexec "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type receiptOwner struct {
	receipt *basexec.Execution
	request *connect.Request[basapi.WaitForExecutionRequest]
}

func (o *receiptOwner) WaitForExecution(_ context.Context, req *connect.Request[basapi.WaitForExecutionRequest]) (*connect.Response[basapi.GetExecutionResponse], error) {
	o.request = req
	return connect.NewResponse(&basapi.GetExecutionResponse{Execution: o.receipt}), nil
}

func TestWaitForTerminalRequiresMatchingCompleteReceipt(t *testing.T) {
	now := timestamppb.Now()
	for _, receipt := range []*basexec.Execution{
		nil,
		{ExecutionId: "foreign", Status: basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED, CompletedAt: now},
		{ExecutionId: "child", Status: basbase.ExecutionStatus_EXECUTION_STATUS_RUNNING, CompletedAt: now},
		{ExecutionId: "child", Status: basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED},
	} {
		owner := &receiptOwner{receipt: receipt}
		if got, err := WaitForTerminal(t.Context(), owner, "child", time.Minute, ""); got != nil || connect.CodeOf(err) != connect.CodeDataLoss {
			t.Fatalf("accepted unmatched or incomplete receipt %+v", got)
		}
	}
}

func TestWaitForTerminalPreservesFailureWithinOwnerBudget(t *testing.T) {
	owner := &receiptOwner{receipt: &basexec.Execution{ExecutionId: "child", Status: basbase.ExecutionStatus_EXECUTION_STATUS_FAILED, CompletedAt: timestamppb.Now()}}
	got, err := WaitForTerminal(t.Context(), owner, "child", 2*time.Hour, "trace")
	if err != nil || got != owner.receipt || owner.request.Msg.TimeoutMs != 75000 || owner.request.Msg.ExecutionId != "child" || owner.request.Header().Get("X-Trace") != "trace" {
		t.Fatalf("receipt mismatch %+v, %v, %+v", got, err, owner.request)
	}
}
