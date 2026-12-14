package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"git-control-tower/internal/stagedmessages"

	"connectrpc.com/connect"
	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	ampb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	advisoryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/advisory"
)

func (p *stagedMessageAgent) project(ctx context.Context, client stagedMessageWorkflowAPI, e *ampb.WorkflowExecution, in stagedmessages.DraftInput) (stagedmessages.Execution, error) {
	if err := stagedMessageExecutionIdentity(e, stagedMessageInputWorkflowKey(in)); err != nil {
		return stagedmessages.Execution{}, err
	}
	out := stagedmessages.Execution{ID: e.GetId(), Status: stagedMessageStatus(e.GetStatus()), Phase: e.GetCurrentNodeId()}
	out.Error = stagedMessageTerminalError(e)
	if reason := e.GetTerminalReason(); reason != nil {
		out.ErrorCode = reason.GetCode()
		out.Retryable = reason.GetRetryable()
		if reason.GetCode() == "structured_result_invalid" {
			// Legacy staged-message revisions required JSON even when the agent
			// returned the new XML contract. A new GCT retry adopts the saved input
			// under the active raw-handoff revision, so this format failure is
			// recoverable without changing the staged selection.
			out.Retryable = true
		}
		if reason.GetCode() == "provider_admission_maintenance" {
			out.Error = "Agent execution is paused for Workspace Sandbox maintenance; no agent work started."
			out.ExecutionStarted = false
			out.ExecutionStartedKnown = true
			out.TokensUsed, out.TokensKnown = 0, true
		}
		if reason.GetCode() == "sandbox_lifecycle_unavailable" {
			// Agent Manager emits this only when Workspace Sandbox rejected
			// process creation before a provider process existed.
			out.Error = reason.GetMessage()
			out.ExecutionStarted = false
			out.ExecutionStartedKnown = true
			out.TokensUsed, out.TokensKnown = 0, true
		}
	}
	if e.GetStatus() == ampb.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_BUDGET_EXHAUSTED {
		out.ErrorCode = "budget_exhausted"
		out.Retryable = false
	}
	if charge := e.GetChargeReceipt(); charge != nil && charge.GetMeasured() && charge.AmountMicroUsd != nil {
		out.ChargeMicroUSD = charge.GetAmountMicroUsd()
		out.ChargeKnown = true
	}
	if usage := e.GetBudgetUsage(); usage != nil {
		out.TokensUsed = int64(usage.GetTokens())
		out.TokensKnown = usage.GetAccountingComplete()
	}
	if out.Status == "failed" && out.ErrorCode == "agent_execution_failed" && !out.ExecutionStartedKnown && p.childRun != nil {
		if usage := e.GetBudgetUsage(); usage != nil && usage.GetChildren() == 1 && usage.GetAccountingComplete() && usage.GetTokens() == 0 {
			p.projectLegacySandboxLifecycleFailure(ctx, client, e, &out)
		}
	}
	if e.GetStatus() == ampb.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_SUCCEEDED {
		out.ExecutionStarted, out.ExecutionStartedKnown = true, true
	}
	if out.ErrorCode == "provider_admission_maintenance" {
		// The terminal reason is an owner-issued pre-launch receipt; aggregate
		// workflow accounting can remain incomplete for charging without making
		// this provider's known zero token usage unknown.
		out.ExecutionStarted = false
		out.TokensUsed, out.TokensKnown = 0, true
		out.ChargeMicroUSD, out.ChargeKnown = 0, true
	}
	if out.ErrorCode == "sandbox_lifecycle_unavailable" {
		out.ExecutionStarted = false
		out.TokensUsed, out.TokensKnown = 0, true
	}
	if out.Status != "succeeded" {
		return out, nil
	}
	result, err := client.GetWorkflowExecutionResult(ctx, stagedMessageRequest(ctx, &apipb.GetWorkflowExecutionResultRequest{ExecutionId: e.GetId(), ExplicitlyAuthorized: true}))
	if err != nil {
		return out, stagedmessages.EvidenceReadError{Cause: fmt.Errorf("read message workflow result: %w", err)}
	}
	finished := result.Msg.GetExecution()
	if err := stagedMessageExecutionIdentity(finished, stagedMessageInputWorkflowKey(in)); err != nil {
		return stagedmessages.Execution{}, err
	}
	if finished.GetId() != e.GetId() || finished.GetIdempotencyKey() != e.GetIdempotencyKey() || finished.GetStatus() != ampb.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_SUCCEEDED {
		return stagedmessages.Execution{}, errors.New("message workflow result identity or terminal state changed")
	}
	var eligible map[int]bool
	if in.FormatVersion >= 3 {
		if p.evidence == nil && in.FormatVersion != 4 {
			return out, stagedmessages.EvidenceReadError{Cause: errors.New("durable supplied evidence reader unavailable")}
		}
		if p.evidence != nil {
			eligible, err = p.evidence(ctx, in.JobID, in.Snapshot.RepositoryId, in.Snapshot.Digest, e.Id)
			if err != nil && in.FormatVersion != 4 {
				return out, stagedmessages.EvidenceReadError{Cause: err}
			}
			if err != nil {
				eligible = nil
			}
		}
	}
	var inventory map[int]bool
	if in.FormatVersion == 4 {
		if p.inventory != nil {
			inventory, err = p.inventory(ctx, in.JobID, in.Snapshot.RepositoryId, in.Snapshot.Digest, e.Id)
			if err != nil {
				inventory = nil
			}
		}
	}
	suggestion, err := decodeStagedMessageSynthesisResult(finished, in, eligible, inventory)
	if err != nil {
		// The workflow completed successfully, but GCT rejected its draft. Report
		// the validation failure as its own retryable category instead of leaking
		// the workflow's successful terminal code (for example, "completed").
		out.Status = "failed"
		out.ErrorCode = "invalid_structured_output"
		out.Retryable = true
		out.Error = "Invalid structured message result: " + err.Error()
		return out, nil
	}
	out.Result = suggestion
	// Count only whole patches verified against this canonical immutable input
	// and actually present in the finished workflow's compact prompt. Partial
	// excerpts and patches dropped by the prompt byte bound are not evidence.
	finishedInputJSON, err := json.Marshal(finished.GetInput().AsInterface())
	if err != nil {
		return stagedmessages.Execution{}, err
	}
	var finishedInput stagedMessageCompactInput
	if err := json.Unmarshal(finishedInputJSON, &finishedInput); err != nil {
		return stagedmessages.Execution{}, err
	}
	out.SuppliedEvidenceIDs, out.SuppliedInventoryIDs = stagedMessageSuppliedEvidence(in, finishedInput)
	return out, nil
}

// Captured workflow evidence is a v4 settlement contract. Older durable
// drafts may be resumed against a workflow revision that includes these
// optional compact-input fields; do not reinterpret those fields as v4
// receipts or make an otherwise successful legacy job impossible to settle.
func stagedMessageSuppliedEvidence(in stagedmessages.DraftInput, finishedInput stagedMessageCompactInput) ([]int, []int) {
	if in.FormatVersion != 4 {
		return nil, nil
	}
	var patches, inventory []int
	for _, detail := range finishedInput.DraftContext.Files {
		if detail.CompletePatch {
			patches = append(patches, detail.ID)
		}
	}
	if finishedInput.DraftContext.InventoryComplete {
		for _, detail := range finishedInput.DraftContext.Inventory {
			inventory = append(inventory, detail.ID)
		}
	}
	return patches, inventory
}

// Older Agent Manager receipts collapsed this exact pre-launch socket failure
// into agent_execution_failed. Recover its authoritative no-start evidence
// from the durable workflow attempt and run record; never infer it from a zero
// token count or a child run's started_at timestamp.
func (p *stagedMessageAgent) projectLegacySandboxLifecycleFailure(ctx context.Context, client stagedMessageWorkflowAPI, execution *ampb.WorkflowExecution, out *stagedmessages.Execution) {
	if client == nil || execution == nil || out == nil {
		return
	}
	trace, err := client.GetWorkflowExecutionTrace(ctx, stagedMessageRequest(ctx, &apipb.GetWorkflowExecutionTraceRequest{ExecutionId: execution.GetId(), Limit: 100}))
	if err != nil || trace == nil || trace.Msg == nil || trace.Msg.GetExecution().GetId() != execution.GetId() {
		return
	}
	var childRunID string
	var latestOrdinal int32 = -1
	for _, attempt := range trace.Msg.GetAttempts() {
		if attempt == nil || attempt.GetExecutionId() != execution.GetId() || attempt.GetNodeId() != execution.GetCurrentNodeId() || attempt.GetRunId() == "" || attempt.GetOrdinal() < latestOrdinal {
			continue
		}
		childRunID, latestOrdinal = attempt.GetRunId(), attempt.GetOrdinal()
	}
	if childRunID == "" {
		return
	}
	run, err := p.childRun(ctx, childRunID)
	if err != nil || run == nil || run.GetId() != childRunID || run.GetStatus() != ampb.RunStatus_RUN_STATUS_FAILED || !isLegacySandboxLifecycleSocketFailure(run.GetErrorMsg()) {
		return
	}
	out.ErrorCode = "sandbox_lifecycle_unavailable"
	out.Error = "Workspace Sandbox could not access its private lifecycle control socket. The agent did not start; check Workspace Sandbox health, then retry the saved input."
	out.Retryable = true
	out.ExecutionStarted, out.ExecutionStartedKnown = false, true
	out.TokensUsed, out.TokensKnown = 0, true
}

func isLegacySandboxLifecycleSocketFailure(message string) bool {
	const prefix = "start process: HTTP 503: "
	index := strings.LastIndex(message, prefix)
	if index < 0 {
		return false
	}
	var response struct {
		Error  string `json:"error"`
		Reason string `json:"reason"`
	}
	if json.Unmarshal([]byte(message[index+len(prefix):]), &response) != nil {
		return false
	}
	return response.Reason == "private_lifecycle_control_unavailable" || response.Error == "private lifecycle control socket is unavailable"
}

// Owner messages are authoritative. Some budget terminal records contain only
// typed coordinates, so preserve their meaning when no message was retained.
func stagedMessageTerminalError(e *ampb.WorkflowExecution) string {
	reason := e.GetTerminalReason()
	if message := reason.GetMessage(); message != "" {
		return message
	}
	if e.GetStatus() == ampb.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_BUDGET_EXHAUSTED || reason.GetCode() == "budget_exhausted" {
		switch reason.GetBudgetName() {
		case "tokens":
			return "Drafting stopped because the workflow token budget was exhausted."
		case "charge":
			return "Drafting stopped because the workflow spending budget was exhausted."
		case "wall_time":
			return "Drafting stopped because the workflow time budget was exhausted."
		default:
			return "Drafting stopped because a workflow budget was exhausted."
		}
	}
	return ""
}

func (p *stagedMessageAgent) AuthorizeEvidence(ctx context.Context, input stagedmessages.DraftInput, key, execution string) error {
	base, err := p.resolve(ctx)
	if err != nil {
		return err
	}
	// This exact input read is intentional: the ordinary Get response is
	// metadata only and cannot prove the immutable subject before GCT saves
	// its handle. Reuse the existing explicit payload read, including while running.
	response, err := p.workflow(base).GetWorkflowExecutionResult(ctx, stagedMessageRequest(ctx, &apipb.GetWorkflowExecutionResultRequest{ExecutionId: execution, ExplicitlyAuthorized: true}))
	if err != nil {
		return err
	}
	owner := response.Msg.GetExecution()
	if err = stagedMessageExecutionIdentity(owner, stagedMessageDeepWorkflowKey); err != nil {
		return connect.NewError(connect.CodePermissionDenied, err)
	}
	raw, err := json.Marshal(owner.GetInput().AsInterface())
	if err != nil {
		return err
	}
	var compact stagedMessageCompactInput
	if err = json.Unmarshal(raw, &compact); err != nil {
		return err
	}
	digest, err := stagedMessageInputDigest(input)
	if err != nil {
		return err
	}
	if owner.Id != execution || owner.IdempotencyKey != key || compact.FormatVersion != input.FormatVersion || (input.FormatVersion != 3 && input.FormatVersion != 4) || compact.DraftInputDigest != digest || compact.DraftContext.EvidenceJobID != input.JobID || compact.DraftContext.SnapshotDigest != input.Snapshot.Digest {
		return connect.NewError(connect.CodePermissionDenied, errors.New("workflow does not own this immutable evidence job"))
	}
	return nil
}

func stagedMessageStatus(status ampb.WorkflowExecutionStatus) string {
	switch status {
	case ampb.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_PENDING:
		return "queued"
	case ampb.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_RUNNING:
		return "running"
	case ampb.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_WAITING:
		return "awaiting_input"
	case ampb.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_CANCELLING:
		return "cancelling"
	case ampb.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_SUCCEEDED:
		return "succeeded"
	case ampb.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_CANCELLED:
		return "cancelled"
	case ampb.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_BLOCKED,
		ampb.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_ABSTAINED,
		ampb.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_BUDGET_EXHAUSTED,
		ampb.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_FAILED:
		return "failed"
	default:
		return "unknown"
	}
}

type stagedMessageResult struct {
	// Older retained workflow results may still contain this field. Current
	// workflows bind the result to their immutable input instead of echoing it.
	SnapshotDigest string   `json:"snapshot_digest,omitempty"`
	Title          string   `json:"title"`
	Body           string   `json:"body"`
	Trailers       []any    `json:"trailers"`
	CoveredPaths   []string `json:"covered_paths"`
	UncoveredPaths []string `json:"uncovered_paths"`
	Partial        bool     `json:"partial"`
	SourceIDs      []string `json:"source_ids"`
	Unknowns       []string `json:"unknowns"`
}

func decodeStrictStagedMessageJSON(encoded []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return errors.New("multiple result values")
	}
	return nil
}

func decodeStagedMessageResult(e *ampb.WorkflowExecution) (*advisoryv1.StagedMessageSuggestion, error) {
	input, ok := e.GetInput().AsInterface().(map[string]any)
	if !ok {
		return nil, errors.New("immutable input unavailable")
	}
	snapshot, ok := input["snapshot"].(map[string]any)
	if !ok {
		return nil, errors.New("immutable snapshot unavailable")
	}
	output, ok := e.GetOutput().AsInterface().(map[string]any)
	if !ok {
		return nil, errors.New("output unavailable")
	}
	encoded, err := json.Marshal(output["result"])
	if err != nil {
		return nil, err
	}
	if len(encoded) > 262144 {
		return nil, errors.New("output exceeds bounds")
	}
	var result stagedMessageResult
	if err := decodeStrictStagedMessageJSON(encoded, &result); err != nil {
		return nil, err
	}
	if strings.TrimSpace(result.Title) == "" || len(result.Title) > 200 || strings.ContainsAny(result.Title, "\r\n") || len(result.Body) > 8000 || len(result.Trailers) > 0 || len(result.Unknowns) > 32 || len(result.SourceIDs) > 20 {
		return nil, errors.New("message fields exceed contract or contain inferred trailers")
	}
	paths := map[string]bool{}
	fileEdits := map[string]int32{}
	var totalEdits, matchedEdits int32
	files, _ := snapshot["files"].([]any)
	for _, raw := range files {
		if file, ok := raw.(map[string]any); ok {
			if path, ok := file["path"].(string); ok {
				paths[path] = true
				if reason, _ := file["omission_reason"].(string); reason != "" {
					paths[path] = false
				}
				if binary, _ := file["binary"].(bool); binary {
					paths[path] = false
				}
				edits := int32(1)
				if count, ok := file["edit_count"].(float64); ok && count > 0 {
					edits = int32(count)
				}
				fileEdits[path] = edits
				totalEdits += edits
			}
		}
	}
	covered := map[string]bool{}
	for _, path := range result.CoveredPaths {
		if !paths[path] || covered[path] {
			return nil, errors.New("invalid or duplicate covered path")
		}
		covered[path] = true
		matchedEdits += fileEdits[path]
	}
	uncovered := map[string]bool{}
	for _, path := range result.UncoveredPaths {
		if _, exists := fileEdits[path]; !exists || covered[path] || uncovered[path] {
			return nil, errors.New("invalid or duplicate uncovered path")
		}
		uncovered[path] = true
	}
	for path := range paths {
		if !covered[path] && !uncovered[path] {
			return nil, errors.New("result omits file coverage")
		}
	}
	if (len(uncovered) > 0) != result.Partial {
		return nil, errors.New("uncovered files require partial disclosure")
	}
	sources := map[string]bool{}
	contexts, _ := input["contexts"].([]any)
	for _, raw := range contexts {
		if source, ok := raw.(map[string]any); ok {
			if id, ok := source["id"].(string); ok {
				sources[id] = true
			}
		}
	}
	seenSources := map[string]bool{}
	for _, id := range result.SourceIDs {
		if !sources[id] || seenSources[id] {
			return nil, errors.New("unknown or duplicate context source")
		}
		seenSources[id] = true
	}
	for _, unknown := range result.Unknowns {
		if len(unknown) > 1000 {
			return nil, errors.New("unknown disclosure exceeds bounds")
		}
	}
	return &advisoryv1.StagedMessageSuggestion{Id: e.GetId(), Title: result.Title, Body: result.Body, Coverage: &advisoryv1.StagedMessageCoverage{CoveredPaths: result.CoveredPaths, UncoveredPaths: result.UncoveredPaths, Partial: result.Partial, TotalEdits: totalEdits, MatchedEdits: matchedEdits}, SourceIds: result.SourceIDs, Unknowns: result.Unknowns}, nil
}
