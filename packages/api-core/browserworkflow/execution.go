package browserworkflow

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	basbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	basexec "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
)

// ExecutionWaiter joins one running browser execution by its exact owner ID.
type ExecutionWaiter interface {
	WaitForExecution(context.Context, *connect.Request[basapi.WaitForExecutionRequest]) (*connect.Response[basapi.GetExecutionResponse], error)
}

// WaitForTerminal joins the owner once. A deadline only detaches this wait.
// Callers retain the execution ID and choose whether to wait again or stop it.
func WaitForTerminal(ctx context.Context, client ExecutionWaiter, id string, budget time.Duration, trace string) (*basexec.Execution, error) {
	if id == "" || budget <= 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("execution id and positive wait budget required"))
	}
	// The generated contract accepts 1–75,000 ms. Leave room to deliver the
	// receipt or deadline response, within the parent context's own deadline.
	window := min(budget, 75*time.Second)
	waitCtx, cancel := context.WithTimeout(ctx, window+5*time.Second)
	defer cancel()
	req := connect.NewRequest(&basapi.WaitForExecutionRequest{ExecutionId: id, TimeoutMs: int32(max(1, window.Milliseconds()))})
	if trace != "" {
		req.Header().Set("X-Trace", trace)
	}
	resp, err := client.WaitForExecution(waitCtx, req)
	if err != nil {
		return nil, err
	}
	if resp != nil {
		receipt := resp.Msg.GetExecution()
		if receipt.GetExecutionId() == id && receipt.GetCompletedAt().IsValid() {
			switch receipt.GetStatus() {
			case basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED, basbase.ExecutionStatus_EXECUTION_STATUS_FAILED, basbase.ExecutionStatus_EXECUTION_STATUS_CANCELLED:
				return receipt, nil
			}
		}
	}
	return nil, connect.NewError(connect.CodeDataLoss, errors.New("missing or mismatched terminal execution receipt"))
}
