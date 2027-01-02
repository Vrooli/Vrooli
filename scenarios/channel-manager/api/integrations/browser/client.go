// Package browser dispatches approved Channel Manager actions to Device
// Control. Protected profile state and raw evidence stay with the browser.
package browser

import (
	"context"
	"errors"
	common "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"net/http"
	"strings"
	"time"

	core "channel-manager/internal/channelmanager"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/localhttp"
	apiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api/apiconnect"
	executionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
)

type Client struct {
	workflows  apiconnect.WorkflowsServiceClient
	executions apiconnect.ExecutionsServiceClient
}

func NewClient() *Client {
	return NewClientWithTransport(localhttp.NewScenarioTransport("device-control", false))
}

func NewClientWithTransport(transport http.RoundTripper) *Client {
	return newClient(&http.Client{Transport: transport, Timeout: 10 * time.Second}, localhttp.BaseURL)
}

func newClient(client *http.Client, base string) *Client {
	return &Client{
		workflows:  apiconnect.NewWorkflowsServiceClient(client, base),
		executions: apiconnect.NewExecutionsServiceClient(client, base),
	}
}

const evidenceHeader = "X-Vrooli-Browser-Effect"

func lookupOperation(actionID string) *connect.Request[apiv1.GetExecutionRequest] {
	req := connect.NewRequest(&apiv1.GetExecutionRequest{})
	req.Header().Set("Idempotency-Key", "channel-manager/"+actionID)
	return req
}

// An older owner may ignore an unfamiliar header on a write. Only an
// explicit missing-key response proves support for keyed execution.
// A previous attempt is always lookup-only, even when it has no receipt.
func (c *Client) preflight(ctx context.Context, actionID string) error {
	_, err := c.executions.GetExecution(ctx, lookupOperation(actionID))
	var remote *connect.Error
	if !errors.As(err, &remote) || remote.Code() != connect.CodeNotFound || remote.Meta().Get(evidenceHeader) != "unverified" {
		return core.ErrReconcile
	}
	return nil
}

func (c *Client) Dispatch(ctx context.Context, profileRef, workflowRef, actionID string) (string, []string, error) {
	if strings.TrimSpace(profileRef) == "" || strings.TrimSpace(workflowRef) == "" || strings.TrimSpace(actionID) == "" {
		return "", nil, errors.New("browser dispatch requires profile, workflow and action")
	}
	workflow, pinned, err := core.PinnedWorkflow(workflowRef)
	if err != nil {
		return "", nil, err
	}
	if err := c.preflight(ctx, actionID); err != nil {
		return "", nil, err
	}
	req := connect.NewRequest(&apiv1.ExecuteWorkflowRequest{
		WorkflowId: workflow, WorkflowVersion: &pinned,
		Parameters: &executionv1.ExecutionParameters{
			SessionProfileId: &profileRef,
			InitialParams:    map[string]*common.JsonValue{"ACTION_ID": {Kind: &common.JsonValue_StringValue{StringValue: actionID}}},
		},
	})
	req.Header().Set("Idempotency-Key", "channel-manager/"+actionID)
	response, err := c.workflows.ExecuteWorkflow(ctx, req)
	if err != nil {
		return "", nil, errors.New("Device Control could not confirm dispatch. Check the original workflow run")
	}
	if response == nil || response.Header().Get(evidenceHeader) != "unverified" || response.Msg == nil || strings.TrimSpace(response.Msg.GetExecutionId()) == "" {
		return "", nil, errors.New("Device Control returned no execution ID")
	}
	return response.Msg.ExecutionId, nil, nil
}

// Inspect returns bounded identifiers for the requested run. A finished
// workflow cannot establish that the external platform action succeeded.
func (c *Client) Inspect(ctx context.Context, executionID string) (core.BrowserExecution, error) {
	if strings.TrimSpace(executionID) == "" {
		return core.BrowserExecution{}, errors.New("browser inspection requires an execution ID")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	execution, err := c.executions.GetExecution(ctx, connect.NewRequest(&apiv1.GetExecutionRequest{ExecutionId: executionID}))
	if err != nil || execution == nil || execution.Msg == nil || execution.Msg.GetExecution().GetExecutionId() != executionID {
		return core.BrowserExecution{}, errors.New("Device Control could not verify the requested execution")
	}
	run := execution.Msg.Execution
	result := core.BrowserExecution{ExecutionID: executionID, Status: strings.ToLower(run.GetStatus().String())}
	if run.GetError() != "" {
		result.Failure = "Browser execution failed. Review the run in Device Control."
	}
	pack, err := c.executions.GetExecutionReplayPackage(ctx, connect.NewRequest(&apiv1.GetExecutionArtifactsRequest{ExecutionId: executionID}))
	if err != nil || pack == nil || pack.Msg == nil || pack.Msg.Evidence == nil {
		return result, nil
	}
	if pack.Msg.GetExecutionId() != executionID || pack.Msg.GetEvidence().GetExecutionId() != executionID {
		return core.BrowserExecution{}, errors.New("browser evidence does not belong to this execution")
	}
	for _, artifact := range pack.Msg.GetEvidence().GetArtifacts() {
		if id := artifact.GetId(); id != "" && len(id) <= 256 && !strings.ContainsAny(id, "/\\?#\r\n") {
			result.ArtifactRefs = append(result.ArtifactRefs, id)
			if len(result.ArtifactRefs) >= 50 {
				break
			}
		}
	}
	return result, nil
}

// Lookup uses a read-only RPC, including when talking to an older Device
// Control that lacks lookup support and will reject the empty execution ID.
func (c *Client) Lookup(ctx context.Context, actionID string) (string, error) {
	if strings.TrimSpace(actionID) == "" {
		return "", core.ErrReconcile
	}
	result, err := c.executions.GetExecution(ctx, lookupOperation(actionID))
	if err != nil || result == nil || result.Header().Get(evidenceHeader) != "unverified" || result.Msg.GetExecution().GetExecutionId() == "" {
		return "", core.ErrReconcile
	}
	return result.Msg.Execution.ExecutionId, nil
}
