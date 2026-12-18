package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"git-control-tower/internal/policygate"
	"git-control-tower/internal/stagedmessages"

	"connectrpc.com/connect"
	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	ampb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/structpb"
)

func (p *stagedMessageAgent) Start(ctx context.Context, in stagedmessages.DraftInput, key string) (stagedmessages.Execution, error) {
	if in.Snapshot == nil || in.Snapshot.GetDigest() == "" || len(in.Snapshot.GetFiles()) == 0 || strings.TrimSpace(key) == "" {
		return stagedmessages.Execution{}, connect.NewError(connect.CodeInvalidArgument, errors.New("immutable staged input and request key are required"))
	}
	if len(in.Contexts) > stagedmessages.MaxSelectedContexts || len(in.OperatorNote) > stagedmessages.MaxOperatorNoteBytes {
		return stagedmessages.Execution{}, connect.NewError(connect.CodeInvalidArgument, errors.New("draft input exceeds context or note bounds"))
	}
	// Agent Manager owns the workflow's trigger policy. When GCT has no
	// forwardable browser or agent proof, this request remains programmatic;
	// it is never promoted to a human initiator. The owner may admit or refuse
	// that initiator according to the workflow definition.
	if p.repository == nil {
		return stagedmessages.Execution{}, connect.NewError(connect.CodeFailedPrecondition, errors.New("registered repository resolver unavailable"))
	}
	directory, err := p.repository(ctx, in.Snapshot.GetRepositoryId())
	if err != nil {
		return stagedmessages.Execution{}, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("registered repository unavailable: %w", err))
	}
	if len(directory) > 4096 || !filepath.IsAbs(directory) || filepath.Clean(directory) != directory {
		return stagedmessages.Execution{}, connect.NewError(connect.CodeFailedPrecondition, errors.New("registered repository directory is invalid"))
	}
	input, err := packageStagedMessageInput(in, directory)
	if err != nil {
		return stagedmessages.Execution{}, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	value, err := structpb.NewValue(input)
	if err != nil {
		return stagedmessages.Execution{}, err
	}
	base, err := p.resolve(ctx)
	if err != nil {
		return stagedmessages.Execution{}, err
	}
	req := stagedMessageRequest(ctx, &apipb.StartWorkflowExecutionRequest{Owner: "git-control-tower", WorkflowKey: stagedMessageInputWorkflowKey(in), Input: value, IdempotencyKey: key})
	response, err := p.workflow(base).StartWorkflowExecution(ctx, req)
	if err != nil {
		if in.FormatVersion != 2 && connect.CodeOf(err) == connect.CodeInternal && strings.Contains(strings.ToLower(err.Error()), "missing format_version") {
			return stagedmessages.Execution{}, connect.NewError(connect.CodeFailedPrecondition, errors.New("legacy staged-message input is not accepted by the current workflow; refresh the staged selection and try again"))
		}
		return stagedmessages.Execution{}, fmt.Errorf("start message workflow: %w", err)
	}
	if response == nil || response.Msg == nil || response.Msg.GetExecution() == nil {
		return stagedmessages.Execution{}, errors.New("message workflow returned no execution")
	}
	execution := response.Msg.GetExecution()
	if execution.GetIdempotencyKey() != key {
		return stagedmessages.Execution{}, errors.New("message workflow returned an execution for a different request key")
	}
	return p.project(ctx, p.workflow(base), execution, in)
}

// CancelByKey atomically installs an owner-side cancellation fence and cancels
// an execution already admitted with the exact workflow key, if one exists.
func (p *stagedMessageAgent) CancelByKey(ctx context.Context, key string, in stagedmessages.DraftInput) (stagedmessages.DispatchCancellation, error) {
	if strings.TrimSpace(key) == "" {
		return stagedmessages.DispatchCancellation{}, connect.NewError(connect.CodeInvalidArgument, errors.New("workflow idempotency key is required"))
	}
	base, err := p.resolve(ctx)
	if err != nil {
		return stagedmessages.DispatchCancellation{}, err
	}
	workflowKey := stagedMessageInputWorkflowKey(in)
	body, err := json.Marshal(struct {
		Owner          string `json:"owner"`
		WorkflowKey    string `json:"workflowKey"`
		IdempotencyKey string `json:"idempotencyKey"`
		OperationKey   string `json:"operationKey"`
		Reason         string `json:"reason"`
	}{
		Owner: "git-control-tower", WorkflowKey: workflowKey, IdempotencyKey: key,
		OperationKey: stagedMessageCancelOperationKey(key), Reason: "Operator cancelled message drafting",
	})
	if err != nil {
		return stagedmessages.DispatchCancellation{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/api/v1/workflow-executions/cancel-by-idempotency-key", bytes.NewReader(body))
	if err != nil {
		return stagedmessages.DispatchCancellation{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	for name, values := range policygate.VerifiedOwnerHeaders(ctx) {
		for _, value := range values {
			request.Header.Add(name, value)
		}
	}
	response, err := p.httpClient.Do(request)
	if err != nil {
		return stagedmessages.DispatchCancellation{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return stagedmessages.DispatchCancellation{}, fmt.Errorf("Agent Manager workflow cancellation fence returned HTTP %d", response.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return stagedmessages.DispatchCancellation{}, fmt.Errorf("read Agent Manager workflow cancellation response: %w", err)
	}
	var payload struct {
		Fenced    bool            `json:"fenced"`
		Execution json.RawMessage `json:"execution"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return stagedmessages.DispatchCancellation{}, fmt.Errorf("decode Agent Manager workflow cancellation response: %w", err)
	}
	if !payload.Fenced {
		return stagedmessages.DispatchCancellation{}, errors.New("Agent Manager did not confirm the cancellation fence")
	}
	result := stagedmessages.DispatchCancellation{Fenced: true}
	if len(payload.Execution) == 0 || string(payload.Execution) == "null" {
		return result, nil
	}
	execution := &ampb.WorkflowExecution{}
	if err := protojson.Unmarshal(payload.Execution, execution); err != nil {
		return stagedmessages.DispatchCancellation{}, fmt.Errorf("decode fenced Agent Manager execution: %w", err)
	}
	if execution.GetIdempotencyKey() != key {
		return stagedmessages.DispatchCancellation{}, errors.New("Agent Manager cancellation returned a different idempotency key")
	}
	if err := stagedMessageExecutionIdentity(execution, workflowKey); err != nil {
		return stagedmessages.DispatchCancellation{}, connect.NewError(connect.CodePermissionDenied, err)
	}
	projected, err := p.project(ctx, p.workflow(base), execution, in)
	if err != nil {
		return stagedmessages.DispatchCancellation{}, err
	}
	result.Execution = &projected
	return result, nil
}

func stagedMessageCancelOperationKey(key string) string {
	digest := sha256.Sum256([]byte(key))
	return "gct/staged-message/cancel-by-key/" + hex.EncodeToString(digest[:])
}

func (p *stagedMessageAgent) Get(ctx context.Context, id string, in stagedmessages.DraftInput) (stagedmessages.Execution, error) {
	base, err := p.resolve(ctx)
	if err != nil {
		return stagedmessages.Execution{}, err
	}
	client := p.workflow(base)
	response, err := client.GetWorkflowExecution(ctx, stagedMessageRequest(ctx, &apipb.GetWorkflowExecutionRequest{ExecutionId: id}))
	if err != nil {
		return stagedmessages.Execution{}, err
	}
	if response.Msg.GetExecution().GetId() != id {
		return stagedmessages.Execution{}, errors.New("execution owner returned a different requested handle")
	}
	return p.project(ctx, client, response.Msg.GetExecution(), in)
}

func (p *stagedMessageAgent) Wait(ctx context.Context, id string, in stagedmessages.DraftInput, timeout time.Duration) (stagedmessages.Execution, error) {
	base, err := p.resolve(ctx)
	if err != nil {
		return stagedmessages.Execution{}, err
	}
	seconds := int32((timeout + time.Second - 1) / time.Second)
	if seconds < 1 {
		seconds = 1
	}
	if seconds > 60 {
		seconds = 60
	}
	client := p.workflow(base)
	response, err := client.WaitWorkflowExecution(ctx, stagedMessageRequest(ctx, &apipb.WaitWorkflowExecutionRequest{ExecutionId: id, TimeoutSeconds: seconds}))
	if err != nil {
		return stagedmessages.Execution{}, err
	}
	if response.Msg.GetExecution().GetId() != id {
		return stagedmessages.Execution{}, errors.New("execution owner returned a different requested handle")
	}
	return p.project(ctx, client, response.Msg.GetExecution(), in)
}

func (p *stagedMessageAgent) Cancel(ctx context.Context, id string, in stagedmessages.DraftInput) (stagedmessages.Execution, error) {
	base, err := p.resolve(ctx)
	if err != nil {
		return stagedmessages.Execution{}, err
	}
	client := p.workflow(base)
	current, err := client.GetWorkflowExecution(ctx, stagedMessageRequest(ctx, &apipb.GetWorkflowExecutionRequest{ExecutionId: id}))
	if err != nil {
		return stagedmessages.Execution{}, err
	}
	execution := current.Msg.GetExecution()
	if execution.GetId() != id {
		return stagedmessages.Execution{}, errors.New("execution owner returned a different requested handle")
	}
	if err := stagedMessageExecutionIdentity(execution, stagedMessageInputWorkflowKey(in)); err != nil {
		return stagedmessages.Execution{}, err
	}
	if status := stagedMessageStatus(execution.GetStatus()); !slices.Contains([]string{"queued", "running", "cancelling"}, status) {
		return p.project(ctx, client, execution, in)
	}
	response, err := client.CancelWorkflowExecution(ctx, stagedMessageRequest(ctx, &apipb.WorkflowExecutionOperationRequest{
		ExecutionId: id, IdempotencyKey: "gct/staged-message/cancel/" + id, ExpectedVersion: execution.GetVersion(), Reason: "Operator cancelled message drafting",
	}))
	if err != nil {
		if connect.CodeOf(err) == connect.CodeFailedPrecondition {
			return p.Get(ctx, id, in)
		}
		return stagedmessages.Execution{}, err
	}
	if response.Msg.GetExecution().GetId() != id {
		return stagedmessages.Execution{}, errors.New("execution owner returned a different requested handle")
	}
	return p.project(ctx, client, response.Msg.GetExecution(), in)
}

func stagedMessageInputWorkflowKey(in stagedmessages.DraftInput) string {
	if in.FormatVersion >= 3 {
		return stagedMessageDeepWorkflowKey
	}
	return stagedMessageWorkflowKey
}

func stagedMessageExecutionIdentity(e *ampb.WorkflowExecution, expected ...string) error {
	key := stagedMessageWorkflowKey
	if len(expected) > 0 {
		key = expected[0]
	}
	if e == nil || e.GetId() == "" || e.GetOwner() != "git-control-tower" || e.GetWorkflowKey() != key {
		return errors.New("message workflow returned missing or foreign execution identity")
	}
	return nil
}
