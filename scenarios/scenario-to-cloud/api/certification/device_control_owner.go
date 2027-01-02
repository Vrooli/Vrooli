package certification

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/localhttp"
	browserapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	browserconnect "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api/apiconnect"
	browserbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	browserexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	browsertimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
)

const (
	browserTargetMachineParam    = "cl2_target_machine_id"
	browserTargetNodeParam       = "cl2_target_node_id"
	browserTargetGenerationParam = "cl2_target_generation"
)

// BrowserAssertionOwner is the owner read boundary for browser UI lane evidence.
type BrowserAssertionOwner interface {
	GetExecution(context.Context, string) (*browserexecution.Execution, error)
	GetExecutionTimeline(context.Context, string) (*browsertimeline.ExecutionTimeline, error)
}

// The execution owner is local to the certifying controller. Remote
// machine identity is proven by the workflow parameters and target receipt.
// A missing owner cannot redirect these reads to the target under test.
type deviceControlOwner struct {
	client browserconnect.ExecutionsServiceClient
}

func NewDeviceControlAssertionOwner(timeout time.Duration) BrowserAssertionOwner {
	transport := localhttp.NewScenarioTransport("device-control", false)
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	client := &http.Client{Timeout: timeout, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &deviceControlOwner{client: browserconnect.NewExecutionsServiceClient(client, localhttp.BaseURL)}
}

func (o *deviceControlOwner) GetExecution(ctx context.Context, id string) (*browserexecution.Execution, error) {
	response, err := o.client.GetExecution(ctx, connect.NewRequest(&browserapi.GetExecutionRequest{ExecutionId: id}))
	if err != nil {
		return nil, fmt.Errorf("read Device Control execution %q: %w", id, err)
	}
	if response == nil || response.Msg == nil || response.Msg.GetExecution() == nil {
		return nil, fmt.Errorf("Device Control returned no execution for %q", id)
	}
	return response.Msg.GetExecution(), nil
}

func (o *deviceControlOwner) GetExecutionTimeline(ctx context.Context, id string) (*browsertimeline.ExecutionTimeline, error) {
	response, err := o.client.GetExecutionTimeline(ctx, connect.NewRequest(&browserapi.GetExecutionTimelineRequest{ExecutionId: id}))
	if err != nil {
		return nil, fmt.Errorf("read Device Control execution timeline %q: %w", id, err)
	}
	if response == nil || response.Msg == nil {
		return nil, fmt.Errorf("Device Control returned no timeline for %q", id)
	}
	return response.Msg, nil
}

// BrowserAssertionOwnerProof retains the Device Control execution, exact target binding and
// successful assertion event that underlie a browser UI cell.
type BrowserAssertionOwnerProof struct {
	Owner            string `json:"owner"`
	ExecutionID      string `json:"execution_id"`
	WorkflowID       string `json:"workflow_id"`
	NodeID           string `json:"node_id"`
	EventID          string `json:"event_id"`
	TargetMachine    string `json:"target_machine_id"`
	TargetNode       string `json:"target_node_id"`
	TargetGeneration uint64 `json:"target_generation"`
	Status           string `json:"status"`
	AssertionMode    string `json:"assertion_mode"`
	Selector         string `json:"selector"`
	ArtifactRef      string `json:"artifact_ref"`
	SHA256           string `json:"sha256"`
}

type browserAssertionProofFields struct {
	Owner            string `json:"owner"`
	ExecutionID      string `json:"execution_id"`
	WorkflowID       string `json:"workflow_id"`
	NodeID           string `json:"node_id"`
	EventID          string `json:"event_id"`
	TargetMachine    string `json:"target_machine_id"`
	TargetNode       string `json:"target_node_id"`
	TargetGeneration uint64 `json:"target_generation"`
	Status           string `json:"status"`
	AssertionMode    string `json:"assertion_mode"`
	Selector         string `json:"selector"`
}

// VerifyBrowserAssertionOwnerReceipt reads Device Control's durable execution and timeline,
// requiring the exact matrix cell's named assertion node and target identity.
func VerifyBrowserAssertionOwnerReceipt(ctx context.Context, owner BrowserAssertionOwner, result DriverResult, assertion TestGenieAssertionProof) (BrowserAssertionOwnerProof, error) {
	if err := validateBrowserOwnerRequest(owner, result, assertion); err != nil {
		return BrowserAssertionOwnerProof{}, err
	}
	executionID, nodeID, err := parseBrowserOwnerReceipt(assertion.Envelope.OwnerReceiptRef)
	if err != nil {
		return BrowserAssertionOwnerProof{}, err
	}
	execution, err := owner.GetExecution(ctx, executionID)
	if err != nil {
		return BrowserAssertionOwnerProof{}, err
	}
	if err := validateBrowserExecution(execution, executionID); err != nil {
		return BrowserAssertionOwnerProof{}, err
	}
	if err := validateBrowserExecutionTarget(execution, result.Target); err != nil {
		return BrowserAssertionOwnerProof{}, err
	}
	timeline, err := owner.GetExecutionTimeline(ctx, executionID)
	if err != nil {
		return BrowserAssertionOwnerProof{}, err
	}
	if err := validateBrowserTimeline(timeline, executionID, execution.GetWorkflowId()); err != nil {
		return BrowserAssertionOwnerProof{}, err
	}
	assertionEvent, err := successfulBrowserAssertionEvent(timeline, executionID, nodeID)
	if err != nil {
		return BrowserAssertionOwnerProof{}, err
	}
	assertionResult := assertionEvent.GetContext().GetAssertion()
	fields := browserAssertionProofFields{Owner: "Device Control", ExecutionID: executionID, WorkflowID: execution.GetWorkflowId(), NodeID: nodeID, EventID: assertionEvent.GetId(), TargetMachine: result.Target.MachineID, TargetNode: result.Target.NodeID, TargetGeneration: result.Target.Generation, Status: execution.GetStatus().String(), AssertionMode: assertionResult.GetMode().String(), Selector: assertionResult.GetSelector()}
	return buildBrowserAssertionOwnerProof(fields)
}

func validateBrowserOwnerRequest(owner BrowserAssertionOwner, result DriverResult, assertion TestGenieAssertionProof) error {
	if result.Cell.Lane != LaneBrowserUI {
		return fmt.Errorf("Device Control assertion owner only supports browser_ui lane cells")
	}
	if owner == nil {
		return fmt.Errorf("Device Control assertion owner is required for browser_ui lane")
	}
	if assertion.Envelope.AssertionOwner != "Device Control" {
		return fmt.Errorf("Device Control assertion artifact has the wrong owner")
	}
	return nil
}

func parseBrowserOwnerReceipt(receiptRef string) (executionID, nodeID string, err error) {
	u, err := url.Parse(strings.TrimSpace(receiptRef))
	if err != nil || !validBrowserOwnerReceiptURL(u) {
		return "", "", fmt.Errorf("Device Control owner receipt must use device-control-execution://<execution-uuid>/<node-uuid>")
	}
	parsedExecutionID, err := uuid.Parse(u.Host)
	if err != nil {
		return "", "", fmt.Errorf("Device Control owner receipt execution id must be a UUID")
	}
	parts := strings.Split(strings.Trim(u.EscapedPath(), "/"), "/")
	if len(parts) != 1 {
		return "", "", fmt.Errorf("Device Control owner receipt must identify one assertion node")
	}
	parsedNodeID, err := url.PathUnescape(parts[0])
	if err != nil {
		return "", "", fmt.Errorf("Device Control owner receipt node id is invalid")
	}
	if _, err := uuid.Parse(parsedNodeID); err != nil {
		return "", "", fmt.Errorf("Device Control assertion node id must be a UUID")
	}
	return parsedExecutionID.String(), parsedNodeID, nil
}

func validBrowserOwnerReceiptURL(u *url.URL) bool {
	return u != nil && u.Scheme == "device-control-execution" && strings.TrimSpace(u.Host) != "" && u.User == nil && !strings.ContainsAny(u.Host, ":@") && u.RawQuery == "" && u.Fragment == ""
}

func validateBrowserExecution(execution *browserexecution.Execution, executionID string) error {
	if execution == nil || execution.GetExecutionId() != executionID || execution.GetStatus() != browserbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED || execution.GetCompletedAt() == nil || execution.GetResult() == nil || !execution.GetResult().GetSuccess() {
		return fmt.Errorf("Device Control execution %s is not successfully completed", executionID)
	}
	return nil
}

func validateBrowserExecutionTarget(execution *browserexecution.Execution, target Target) error {
	params := execution.GetParameters()
	if params == nil || params.GetEnv()[browserTargetMachineParam].GetStringValue() != target.MachineID || params.GetEnv()[browserTargetNodeParam].GetStringValue() != target.NodeID || params.GetEnv()[browserTargetGenerationParam].GetIntValue() != int64(target.Generation) {
		return fmt.Errorf("Device Control execution target environment does not match the admitted target identity")
	}
	return nil
}

func validateBrowserTimeline(timeline *browsertimeline.ExecutionTimeline, executionID, workflowID string) error {
	if timeline == nil || timeline.GetExecutionId() != executionID || timeline.GetWorkflowId() != workflowID || timeline.GetStatus() != browserbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED || timeline.GetCompletedAt() == nil {
		return fmt.Errorf("Device Control execution timeline identity or completion state does not match")
	}
	return nil
}

func successfulBrowserAssertionEvent(timeline *browsertimeline.ExecutionTimeline, executionID, nodeID string) (*browsertimeline.TimelineEntry, error) {
	var assertionEvent *browsertimeline.TimelineEntry
	for _, entry := range timeline.GetEntries() {
		if entry == nil || entry.GetNodeId() != nodeID {
			continue
		}
		if assertionEvent != nil {
			return nil, fmt.Errorf("Device Control assertion node %s has duplicate timeline events", nodeID)
		}
		assertionEvent = entry
	}
	if !isSuccessfulBrowserAssertionEvent(assertionEvent, executionID) {
		return nil, fmt.Errorf("Device Control execution has no successful assertion event for node %s", nodeID)
	}
	return assertionEvent, nil
}

func isSuccessfulBrowserAssertionEvent(entry *browsertimeline.TimelineEntry, executionID string) bool {
	if entry == nil || entry.GetContext() == nil || entry.GetContext().GetExecutionId() != executionID || !entry.GetContext().GetSuccess() {
		return false
	}
	assertion := entry.GetContext().GetAssertion()
	return assertion != nil && assertion.GetSuccess()
}

func buildBrowserAssertionOwnerProof(fields browserAssertionProofFields) (BrowserAssertionOwnerProof, error) {
	raw, err := json.Marshal(fields)
	if err != nil {
		return BrowserAssertionOwnerProof{}, fmt.Errorf("encode Device Control assertion owner proof: %w", err)
	}
	digest := sha256.Sum256(raw)
	sha := hex.EncodeToString(digest[:])
	artifactRef := fmt.Sprintf("device-control-execution://%s/%s?sha256=%s", fields.ExecutionID, url.PathEscape(fields.NodeID), sha)
	return BrowserAssertionOwnerProof{Owner: fields.Owner, ExecutionID: fields.ExecutionID, WorkflowID: fields.WorkflowID, NodeID: fields.NodeID, EventID: fields.EventID, TargetMachine: fields.TargetMachine, TargetNode: fields.TargetNode, TargetGeneration: fields.TargetGeneration, Status: fields.Status, AssertionMode: fields.AssertionMode, Selector: fields.Selector, ArtifactRef: artifactRef, SHA256: sha}, nil
}

func validateBrowserAssertionOwnerProof(proof *BrowserAssertionOwnerProof, target Target, assertion *TestGenieAssertionProof) error {
	if proof == nil || assertion == nil {
		return fmt.Errorf("browser UI passed receipt requires Device Control and Test Genie owner proofs")
	}
	if !validBrowserAssertionProof(proof, target) {
		return fmt.Errorf("Device Control assertion proof has incomplete or mismatched identity")
	}
	if !matchesBrowserAssertionOwnerReceipt(proof, assertion) {
		return fmt.Errorf("Device Control assertion proof does not match the lane owner receipt reference")
	}
	fields := browserAssertionProofFields{Owner: proof.Owner, ExecutionID: proof.ExecutionID, WorkflowID: proof.WorkflowID, NodeID: proof.NodeID, EventID: proof.EventID, TargetMachine: proof.TargetMachine, TargetNode: proof.TargetNode, TargetGeneration: proof.TargetGeneration, Status: proof.Status, AssertionMode: proof.AssertionMode, Selector: proof.Selector}
	raw, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(raw)
	sha := hex.EncodeToString(digest[:])
	if !matchesBrowserAssertionProofDigest(proof, sha) {
		return fmt.Errorf("Device Control assertion proof digest or ref does not match the owner fields")
	}
	return nil
}

func validBrowserAssertionProof(proof *BrowserAssertionOwnerProof, target Target) bool {
	return hasBrowserAssertionProofIdentity(proof) && matchesBrowserAssertionProofTarget(proof, target) && hasValidBrowserAssertionDetails(proof)
}

func hasValidBrowserAssertionDetails(proof *BrowserAssertionOwnerProof) bool {
	return proof.Status == browserbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED.String() && proof.AssertionMode != "" && proof.Selector != "" && proof.SHA256 != ""
}

func hasBrowserAssertionProofIdentity(proof *BrowserAssertionOwnerProof) bool {
	return proof.Owner == "Device Control" && proof.ExecutionID != "" && proof.WorkflowID != "" && proof.NodeID != "" && proof.EventID != ""
}

func matchesBrowserAssertionProofTarget(proof *BrowserAssertionOwnerProof, target Target) bool {
	return proof.TargetMachine == target.MachineID && proof.TargetNode == target.NodeID && proof.TargetGeneration == target.Generation
}

func matchesBrowserAssertionOwnerReceipt(proof *BrowserAssertionOwnerProof, assertion *TestGenieAssertionProof) bool {
	return assertion.Envelope.AssertionOwner == proof.Owner && assertion.Envelope.OwnerReceiptRef == "device-control-execution://"+proof.ExecutionID+"/"+url.PathEscape(proof.NodeID)
}

func matchesBrowserAssertionProofDigest(proof *BrowserAssertionOwnerProof, sha string) bool {
	return proof.SHA256 == sha && proof.ArtifactRef == fmt.Sprintf("device-control-execution://%s/%s?sha256=%s", proof.ExecutionID, url.PathEscape(proof.NodeID), sha)
}
