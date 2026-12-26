package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"git-control-tower/internal/policygate"
	"git-control-tower/internal/releasedesk"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/provenance"
	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	ampb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	"google.golang.org/protobuf/types/known/structpb"
)

// Release Desk workflows. Each is text-only: one bounded packet in, raw XML
// text out, an enforced empty tool allowlist, a protected sandbox with no
// write paths and no network (see .vrooli/agent-manager/release-*.json).
var releaseWorkflowKeys = map[string]string{
	"area/" + releasedesk.TierFast:      "git-control-tower/release-area",
	"area/" + releasedesk.TierStrong:    "git-control-tower/release-area-strong",
	"themes/" + releasedesk.TierStrong:  "git-control-tower/release-themes",
	"draft/" + releasedesk.TierStrong:   "git-control-tower/release-draft",
	"section/" + releasedesk.TierStrong: "git-control-tower/release-section",
}

func releaseWorkflowKey(task releasedesk.Task) (string, error) {
	key, ok := releaseWorkflowKeys[task.Kind+"/"+task.Tier]
	if !ok {
		return "", releasedesk.PermanentError{Err: fmt.Errorf("no release workflow for %s on the %s tier", task.Kind, task.Tier)}
	}
	return key, nil
}

// releaseDeskAgent adapts Agent Manager workflow executions to the Release
// Desk provider seam. It shares the staged-message client: the same base URL
// resolution, the same forwarding transport (verified caller credentials are
// forwarded, never replaced by GCT's own identity) and the same status map.
type releaseDeskAgent struct {
	resolve  func(context.Context) (string, error)
	workflow func(string) stagedMessageWorkflowAPI
}

func newReleaseDeskProvider(s *Server) *releaseDeskAgent {
	staged, ok := newStagedMessageProvider(s).(*stagedMessageAgent)
	if !ok {
		return nil
	}
	return &releaseDeskAgent{resolve: staged.resolve, workflow: staged.workflow}
}

// CanStart reports whether ctx carries credentials Agent Manager accepts: the
// signed-in owner's verified proof or a verified agent identity. GCT forwards
// only these request-local credentials and never acts as itself, so a desk
// read without them leaves queued work untouched instead of failing it.
func (p *releaseDeskAgent) CanStart(ctx context.Context) bool {
	return len(policygate.VerifiedOwnerHeaders(ctx)) > 0 || provenance.ForwardedIdentityToken(ctx) != ""
}

func (p *releaseDeskAgent) Start(ctx context.Context, task releasedesk.Task, key string) (releasedesk.Execution, error) {
	workflowKey, err := releaseWorkflowKey(task)
	if err != nil {
		return releasedesk.Execution{}, err
	}
	if strings.TrimSpace(key) == "" || len(task.Packet) == 0 || len(task.Packet) > releasedesk.MaxPacketBytes {
		return releasedesk.Execution{}, releasedesk.PermanentError{Err: errors.New("a bounded packet and request key are required")}
	}
	var packet map[string]any
	if err := json.Unmarshal(task.Packet, &packet); err != nil {
		return releasedesk.Execution{}, releasedesk.PermanentError{Err: fmt.Errorf("release packet is not an object: %w", err)}
	}
	value, err := structpb.NewValue(map[string]any{"format_version": 1, "kind": task.Kind, "packet": packet})
	if err != nil {
		return releasedesk.Execution{}, releasedesk.PermanentError{Err: err}
	}
	base, err := p.resolve(ctx)
	if err != nil {
		return releasedesk.Execution{}, err
	}
	client := p.workflow(base)
	response, err := client.StartWorkflowExecution(ctx, stagedMessageRequest(ctx, &apipb.StartWorkflowExecutionRequest{Owner: "git-control-tower", WorkflowKey: workflowKey, Input: value, IdempotencyKey: key}))
	if err != nil {
		switch connect.CodeOf(err) {
		case connect.CodeInvalidArgument, connect.CodeNotFound, connect.CodePermissionDenied, connect.CodeFailedPrecondition:
			return releasedesk.Execution{}, releasedesk.PermanentError{Err: fmt.Errorf("Agent Manager refused the release workflow: %w", err)}
		}
		return releasedesk.Execution{}, fmt.Errorf("start release workflow: %w", err)
	}
	execution := response.Msg.GetExecution()
	if execution == nil || execution.GetIdempotencyKey() != key {
		return releasedesk.Execution{}, errors.New("release workflow returned an execution for a different request key")
	}
	return p.project(ctx, client, execution, workflowKey)
}

func (p *releaseDeskAgent) Get(ctx context.Context, id string, task releasedesk.Task) (releasedesk.Execution, error) {
	workflowKey, err := releaseWorkflowKey(task)
	if err != nil {
		return releasedesk.Execution{}, err
	}
	base, err := p.resolve(ctx)
	if err != nil {
		return releasedesk.Execution{}, err
	}
	client := p.workflow(base)
	response, err := client.GetWorkflowExecution(ctx, stagedMessageRequest(ctx, &apipb.GetWorkflowExecutionRequest{ExecutionId: id}))
	if err != nil {
		return releasedesk.Execution{}, err
	}
	if response.Msg.GetExecution().GetId() != id {
		return releasedesk.Execution{}, errors.New("execution owner returned a different requested handle")
	}
	return p.project(ctx, client, response.Msg.GetExecution(), workflowKey)
}

func (p *releaseDeskAgent) Cancel(ctx context.Context, id string, task releasedesk.Task) (releasedesk.Execution, error) {
	workflowKey, err := releaseWorkflowKey(task)
	if err != nil {
		return releasedesk.Execution{}, err
	}
	base, err := p.resolve(ctx)
	if err != nil {
		return releasedesk.Execution{}, err
	}
	client := p.workflow(base)
	current, err := client.GetWorkflowExecution(ctx, stagedMessageRequest(ctx, &apipb.GetWorkflowExecutionRequest{ExecutionId: id}))
	if err != nil {
		return releasedesk.Execution{}, err
	}
	execution := current.Msg.GetExecution()
	if err := stagedMessageExecutionIdentity(execution, workflowKey); err != nil || execution.GetId() != id {
		return releasedesk.Execution{}, errors.New("release workflow returned a missing or foreign execution identity")
	}
	if status := stagedMessageStatus(execution.GetStatus()); status != "queued" && status != "running" && status != "cancelling" && status != "awaiting_input" {
		return p.project(ctx, client, execution, workflowKey)
	}
	response, err := client.CancelWorkflowExecution(ctx, stagedMessageRequest(ctx, &apipb.WorkflowExecutionOperationRequest{
		ExecutionId: id, IdempotencyKey: "gct/release-desk/cancel/" + id, ExpectedVersion: execution.GetVersion(), Reason: "Operator cancelled the release run",
	}))
	if err != nil {
		if connect.CodeOf(err) == connect.CodeFailedPrecondition {
			return p.Get(ctx, id, task)
		}
		return releasedesk.Execution{}, err
	}
	return p.project(ctx, client, response.Msg.GetExecution(), workflowKey)
}

// project maps an owner execution and, once it succeeded, reads its raw text
// result. Validation happens in the Release Desk, never here.
func (p *releaseDeskAgent) project(ctx context.Context, client stagedMessageWorkflowAPI, e *ampb.WorkflowExecution, workflowKey string) (releasedesk.Execution, error) {
	if err := stagedMessageExecutionIdentity(e, workflowKey); err != nil {
		return releasedesk.Execution{}, err
	}
	out := releasedesk.Execution{ID: e.GetId(), Status: stagedMessageStatus(e.GetStatus()), Error: stagedMessageTerminalError(e)}
	if out.Status == "awaiting_input" {
		out.Status = "running"
	}
	if reason := e.GetTerminalReason(); reason != nil {
		out.ErrorCode, out.Retryable = reason.GetCode(), reason.GetRetryable()
	}
	if e.GetStatus() == ampb.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_BUDGET_EXHAUSTED {
		out.ErrorCode, out.Retryable = "budget_exhausted", true
	}
	if charge := e.GetChargeReceipt(); charge != nil && charge.GetMeasured() && charge.AmountMicroUsd != nil {
		out.ChargeMicroUSD, out.ChargeKnown = charge.GetAmountMicroUsd(), true
	}
	if usage := e.GetBudgetUsage(); usage != nil {
		out.TokensUsed, out.TokensKnown = int64(usage.GetTokens()), usage.GetAccountingComplete()
	}
	if out.Status != "succeeded" {
		return out, nil
	}
	result, err := client.GetWorkflowExecutionResult(ctx, stagedMessageRequest(ctx, &apipb.GetWorkflowExecutionResultRequest{ExecutionId: e.GetId(), ExplicitlyAuthorized: true}))
	if err != nil {
		return releasedesk.Execution{}, fmt.Errorf("read release workflow result: %w", err)
	}
	finished := result.Msg.GetExecution()
	if err := stagedMessageExecutionIdentity(finished, workflowKey); err != nil || finished.GetId() != e.GetId() || finished.GetIdempotencyKey() != e.GetIdempotencyKey() {
		return releasedesk.Execution{}, errors.New("release workflow result identity changed")
	}
	output, ok := finished.GetOutput().AsInterface().(map[string]any)
	if !ok {
		out.Status, out.ErrorCode, out.Error, out.Retryable = "failed", "missing_result", "The workflow finished without a text result.", true
		return out, nil
	}
	text, ok := output["result"].(string)
	if !ok || len(text) > 64<<10 {
		out.Status, out.ErrorCode, out.Error, out.Retryable = "failed", "missing_result", "The workflow result is missing or too large.", true
		return out, nil
	}
	out.Text = text
	return out, nil
}
