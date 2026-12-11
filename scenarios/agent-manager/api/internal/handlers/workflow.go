package handlers

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration"
	"agent-manager/internal/protoconv"
	"agent-manager/internal/workflowruntime"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/cli-core/cliutil"
	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	domainpb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func (h *Handler) StartWorkflowExecution(w http.ResponseWriter, r *http.Request) {
	var req apipb.StartWorkflowExecutionRequest
	if !h.readWorkflowProto(w, r, &req) {
		return
	}
	input, err := json.Marshal(req.Input.AsInterface())
	if err != nil {
		writeSimpleError(w, r, "input", "invalid workflow input")
		return
	}
	identityToken := r.Header.Get(cliutil.HeaderAgentIdentityToken)
	initiator := workflowInitiator(r.Context(), identityToken)
	execution, err := h.svc.StartWorkflowExecution(r.Context(), orchestration.StartWorkflowExecutionRequest{Owner: req.Owner, WorkflowKey: req.WorkflowKey, DefinitionDigest: req.DefinitionDigest, Input: input, IdempotencyKey: req.IdempotencyKey, Initiator: initiator, IdentityToken: identityToken, EngagementGrant: engagementGrantFromProto(req.EngagementGrant), ApprovalDigest: req.ApprovalDigest, GrantDigest: req.GrantDigest, ExecutionPreferences: executionPreferencesFromProto(req.ExecutionPreferences)})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeProtoJSON(w, http.StatusAccepted, &apipb.WorkflowExecutionResponse{Execution: workflowExecutionToProto(execution, false)})
}

func executionPreferencesFromProto(p *domainpb.ExecutionPreferences) *domain.ExecutionPreferences {
	if p == nil {
		return nil
	}
	return &domain.ExecutionPreferences{PreferredRunner: p.PreferredRunner, Model: p.Model, Effort: p.Effort}
}

func engagementGrantFromProto(grant *domainpb.WorkflowEngagementGrant) *domain.WorkflowEngagementGrant {
	if grant == nil {
		return nil
	}
	return &domain.WorkflowEngagementGrant{
		MaxTurns: int(grant.MaxTurns), MaxTokens: int(grant.MaxTokens),
		MaxChargeMicroUSD: grant.MaxChargeMicroUsd, MaxWallTimeSeconds: int(grant.MaxWallTimeSeconds),
		MaxNodeAttempts: int(grant.MaxNodeAttempts), MaxChildren: int(grant.MaxChildren),
		MaxConcurrency: int(grant.MaxConcurrency), MaxRecursion: int(grant.MaxRecursion),
		MaxRetries: int(grant.GetMaxRetries()), RetryLimitSet: grant.MaxRetries != nil, MaxWaitSeconds: int(grant.MaxWaitSeconds),
		AllowedEffects: append([]string(nil), grant.AllowedEffects...),
	}
}

func (h *Handler) ListWorkflowExecutions(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	items, err := h.svc.ListWorkflowExecutions(r.Context(), orchestration.ListWorkflowExecutionsRequest{
		Owner:          r.URL.Query().Get("owner"),
		WorkflowKey:    r.URL.Query().Get("workflow_key"),
		IdempotencyKey: r.URL.Query().Get("idempotency_key"),
		Status:         domain.WorkflowExecutionStatus(r.URL.Query().Get("status")),
		Limit:          limit,
		Offset:         offset,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	response := &apipb.ListWorkflowExecutionsResponse{Executions: make([]*domainpb.WorkflowExecution, 0, len(items))}
	for _, item := range items {
		response.Executions = append(response.Executions, workflowExecutionToProto(item, false))
	}
	writeProtoJSON(w, http.StatusOK, response)
}

type cancelWorkflowExecutionByKeyRequest struct {
	Owner          string `json:"owner"`
	WorkflowKey    string `json:"workflowKey"`
	IdempotencyKey string `json:"idempotencyKey"`
	OperationKey   string `json:"operationKey"`
	Reason         string `json:"reason"`
}

type cancelWorkflowExecutionByKeyResponse struct {
	Fenced    bool            `json:"fenced"`
	Execution json.RawMessage `json:"execution,omitempty"`
}

// CancelWorkflowExecutionByIdempotencyKey installs a durable admission fence
// before resolving and cancelling the exact owner workflow, if it exists.
func (h *Handler) CancelWorkflowExecutionByIdempotencyKey(w http.ResponseWriter, r *http.Request) {
	var req cancelWorkflowExecutionByKeyRequest
	decoder := json.NewDecoder(io.LimitReader(r.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		writeSimpleError(w, r, "body", "invalid cancellation-by-key request")
		return
	}
	if strings.TrimSpace(req.Owner) == "" || strings.TrimSpace(req.WorkflowKey) == "" || strings.TrimSpace(req.IdempotencyKey) == "" || strings.TrimSpace(req.OperationKey) == "" || len(req.Reason) > 512 {
		writeSimpleError(w, r, "body", "owner, workflowKey, idempotencyKey, operationKey, and bounded reason are required")
		return
	}
	if req.Owner != "git-control-tower" || (req.WorkflowKey != "git-control-tower/staged-message" && req.WorkflowKey != "git-control-tower/staged-message-deep") {
		writeSimpleError(w, r, "owner", "cancellation-by-key is restricted to Git Control Tower message workflows")
		return
	}
	result, err := h.svc.CancelWorkflowExecutionByIdempotencyKey(r.Context(), orchestration.WorkflowExecutionCancelByKeyRequest{
		Owner: req.Owner, WorkflowKey: req.WorkflowKey, IdempotencyKey: req.IdempotencyKey,
		OperationKey: req.OperationKey, Reason: req.Reason,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	response := cancelWorkflowExecutionByKeyResponse{Fenced: result.Fenced}
	if result.Execution != nil {
		raw, err := protojson.Marshal(workflowExecutionToProto(result.Execution, false))
		if err != nil {
			writeSimpleError(w, r, "execution", "failed to encode workflow cancellation result")
			return
		}
		response.Execution = raw
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(response); err != nil {
		writeSimpleError(w, r, "response", "failed to encode workflow cancellation response")
	}
}

func (h *Handler) GetWorkflowExecution(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		writeSimpleError(w, r, "id", "invalid workflow execution id")
		return
	}
	execution, err := h.svc.GetWorkflowExecution(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeProtoJSON(w, http.StatusOK, &apipb.WorkflowExecutionResponse{Execution: workflowExecutionToProto(execution, false)})
}

func (h *Handler) GetWorkflowExecutionResult(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("explicitly_authorized") != "true" {
		writeSimpleError(w, r, "explicitly_authorized", "explicit authorization is required to inspect workflow input and output")
		return
	}
	id, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		writeSimpleError(w, r, "id", "invalid workflow execution id")
		return
	}
	execution, err := h.svc.GetWorkflowExecution(r.Context(), id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	pbExecution := workflowExecutionToProto(execution, true)
	if attempts, listErr := h.svc.ListWorkflowExecutionRuns(r.Context(), id); listErr == nil {
		runIDs := make([]string, 0, len(attempts))
		for _, attempt := range attempts {
			if attempt.RunID != nil {
				runIDs = append(runIDs, attempt.RunID.String())
			}
		}
		pbExecution.Observations = h.workflowObservedReceipts(r.Context(), runIDs)
	}
	writeProtoJSON(w, http.StatusOK, &apipb.WorkflowExecutionResponse{Execution: pbExecution})
}

// LongWaitResponse lets the wait operation's timeout and request context
// govern its lifetime. The ordinary server write deadline would otherwise expire
// while the handler waits, losing the eventual response. Register this wrapper
// only on routes whose handler bounds its own wait: the REST and Connect
// workflow wait routes, run quiesce (at most MaxQuiesceTimeout), and the
// Connect run and children waits (at most orchestration.MaxRunWaitTimeout).
func LongWaitResponse(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := http.NewResponseController(w).SetWriteDeadline(time.Time{})
		// Writers without a transport (such as ResponseRecorder) have no socket
		// deadline. The production server wrappers expose Unwrap for this call.
		if err != nil && !errors.Is(err, http.ErrNotSupported) {
			writeError(w, r, fmt.Errorf("configure wait response deadline: %w", err))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *Handler) WaitWorkflowExecution(w http.ResponseWriter, r *http.Request) {
	var req apipb.WaitWorkflowExecutionRequest
	if !h.readWorkflowProto(w, r, &req) {
		return
	}
	id, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil || (req.ExecutionId != "" && req.ExecutionId != id.String()) {
		writeSimpleError(w, r, "executionId", "path and request execution ids must match")
		return
	}
	result, err := h.svc.WaitWorkflowExecution(r.Context(), id, time.Duration(req.TimeoutSeconds)*time.Second)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeProtoJSON(w, http.StatusOK, &apipb.WaitWorkflowExecutionResponse{
		Execution: workflowExecutionToProto(result.Execution, false),
		TimedOut:  result.TimedOut,
	})
}

func (h *Handler) GetWorkflowExecutionTrace(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil {
		writeSimpleError(w, r, "id", "invalid workflow execution id")
		return
	}
	after, _ := strconv.ParseInt(r.URL.Query().Get("after_sequence"), 10, 64)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	trace, err := h.svc.GetWorkflowExecutionTrace(r.Context(), id, after, limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	response := &apipb.GetWorkflowExecutionTraceResponse{Execution: workflowExecutionToProto(trace.Execution, false)}
	for _, attempt := range trace.Attempts {
		response.Attempts = append(response.Attempts, workflowAttemptToProto(attempt))
	}
	for _, entry := range trace.Journal {
		response.Journal = append(response.Journal, workflowJournalToProto(entry))
	}
	writeProtoJSON(w, http.StatusOK, response)
}

func (h *Handler) SignalWorkflowExecution(w http.ResponseWriter, r *http.Request) {
	var req apipb.SignalWorkflowExecutionRequest
	if !h.readWorkflowProto(w, r, &req) {
		return
	}
	id, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil || req.ExecutionId != id.String() {
		writeSimpleError(w, r, "executionId", "path and request execution ids must match")
		return
	}
	payload, err := json.Marshal(req.Payload.AsInterface())
	if err != nil {
		writeSimpleError(w, r, "payload", "invalid signal payload")
		return
	}
	result, err := h.svc.SignalWorkflowExecution(r.Context(), orchestration.WorkflowExecutionSignalRequest{ExecutionID: id, Signal: req.Signal, Payload: payload, IdempotencyKey: req.IdempotencyKey, ExpectedVersion: req.ExpectedVersion})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeProtoJSON(w, http.StatusOK, workflowOperationToProto(result))
}

func (h *Handler) CancelWorkflowExecution(w http.ResponseWriter, r *http.Request) {
	var req apipb.WorkflowExecutionOperationRequest
	if !h.readWorkflowProto(w, r, &req) {
		return
	}
	id, err := uuid.Parse(mux.Vars(r)["id"])
	if err != nil || req.ExecutionId != id.String() {
		writeSimpleError(w, r, "executionId", "path and request execution ids must match")
		return
	}
	result, err := h.svc.CancelWorkflowExecution(r.Context(), orchestration.WorkflowExecutionOperationRequest{ExecutionID: id, IdempotencyKey: req.IdempotencyKey, ExpectedVersion: req.ExpectedVersion, Reason: req.Reason})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeProtoJSON(w, http.StatusOK, workflowOperationToProto(result))
}

func workflowOperationToProto(result *orchestration.WorkflowExecutionOperationResult) *apipb.WorkflowExecutionOperationResponse {
	if result == nil {
		return &apipb.WorkflowExecutionOperationResponse{}
	}
	return &apipb.WorkflowExecutionOperationResponse{Execution: workflowExecutionToProto(result.Execution, false), Idempotent: result.Idempotent}
}

func (h *Handler) readWorkflowProto(w http.ResponseWriter, r *http.Request, req proto.Message) bool {
	body, err := io.ReadAll(io.LimitReader(r.Body, 300<<10))
	if err != nil {
		writeSimpleError(w, r, "body", "failed to read request body")
		return false
	}
	if err := protoconv.UnmarshalJSON(body, req); err != nil {
		writeSimpleError(w, r, "body", "invalid JSON request body")
		return false
	}
	if !h.validateProto(w, r, req) {
		return false
	}
	return true
}

func workflowDefinitionToProto(definition domain.WorkflowDefinition) *structpb.Struct {
	data, _ := json.Marshal(definition)
	var object map[string]any
	_ = json.Unmarshal(data, &object)
	value, _ := structpb.NewStruct(object)
	return value
}

func workflowDiagnosticsToProto(items []domain.WorkflowDiagnostic) []*domainpb.WorkflowDiagnostic {
	out := make([]*domainpb.WorkflowDiagnostic, 0, len(items))
	for _, item := range items {
		out = append(out, &domainpb.WorkflowDiagnostic{Code: item.Code, Path: item.Path, Message: item.Message, Severity: item.Severity})
	}
	return out
}

func workflowRevisionToProto(revision *domain.WorkflowRevision) *domainpb.WorkflowRevision {
	if revision == nil {
		return nil
	}
	return &domainpb.WorkflowRevision{Id: revision.ID.String(), Owner: revision.Owner, Key: revision.Key, SemanticVersion: revision.SemanticVersion, Digest: revision.Digest, Definition: workflowDefinitionToProto(revision.Definition), SourcePath: revision.SourcePath, SourceHash: revision.SourceHash, SourceUpdatedAt: timestamppb.New(revision.SourceUpdatedAt), Active: revision.Active, CreatedAt: timestamppb.New(revision.CreatedAt), PromptStale: revision.PromptStale}
}

func workflowReconcileToProto(result *orchestration.ReconcileScenarioWorkflowsResult) *apipb.ReconcileScenarioWorkflowsResponse {
	if result == nil {
		return &apipb.ReconcileScenarioWorkflowsResponse{}
	}
	items := make([]*apipb.WorkflowReconcileResult, 0, len(result.Results))
	for _, item := range result.Results {
		items = append(items, workflowReconcileResultToProto(item))
	}
	return &apipb.ReconcileScenarioWorkflowsResponse{Scenario: result.Scenario, Results: items, Created: int32(result.Created), Activated: int32(result.Activated), Unchanged: int32(result.Unchanged), Skipped: int32(result.Skipped), Failed: int32(result.Failed), DryRun: result.DryRun, ValidateOnly: result.ValidateOnly}
}

func workflowReconcileResultToProto(item orchestration.WorkflowReconcileResult) *apipb.WorkflowReconcileResult {
	status := apipb.WorkflowReconcileStatus_WORKFLOW_RECONCILE_STATUS_UNSPECIFIED
	switch item.Status {
	case orchestration.WorkflowReconcileCreated:
		status = apipb.WorkflowReconcileStatus_WORKFLOW_RECONCILE_STATUS_CREATED
	case orchestration.WorkflowReconcileActivated:
		status = apipb.WorkflowReconcileStatus_WORKFLOW_RECONCILE_STATUS_ACTIVATED
	case orchestration.WorkflowReconcileUnchanged:
		status = apipb.WorkflowReconcileStatus_WORKFLOW_RECONCILE_STATUS_UNCHANGED
	case orchestration.WorkflowReconcileSkipped:
		status = apipb.WorkflowReconcileStatus_WORKFLOW_RECONCILE_STATUS_SKIPPED
	case orchestration.WorkflowReconcileFailedValidation:
		status = apipb.WorkflowReconcileStatus_WORKFLOW_RECONCILE_STATUS_FAILED_VALIDATION
	}
	return &apipb.WorkflowReconcileResult{WorkflowKey: item.WorkflowKey, Version: item.Version, Digest: item.Digest, SourcePath: item.SourcePath, Status: status, Message: item.Message, Diagnostics: workflowDiagnosticsToProto(item.Diagnostics)}
}

func workflowExecutionToProto(x *domain.WorkflowExecution, includePayloads bool) *domainpb.WorkflowExecution {
	if x == nil {
		return nil
	}
	status := domainpb.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_UNSPECIFIED
	switch x.Status {
	case domain.WorkflowExecutionPending:
		status = domainpb.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_PENDING
	case domain.WorkflowExecutionRunning:
		status = domainpb.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_RUNNING
	case domain.WorkflowExecutionWaiting:
		status = domainpb.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_WAITING
	case domain.WorkflowExecutionSucceeded:
		status = domainpb.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_SUCCEEDED
	case domain.WorkflowExecutionBlocked:
		status = domainpb.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_BLOCKED
	case domain.WorkflowExecutionAbstained:
		status = domainpb.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_ABSTAINED
	case domain.WorkflowExecutionBudgetExhausted:
		status = domainpb.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_BUDGET_EXHAUSTED
	case domain.WorkflowExecutionFailed:
		status = domainpb.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_FAILED
	case domain.WorkflowExecutionCancelled:
		status = domainpb.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_CANCELLED
	case domain.WorkflowExecutionCancelling:
		status = domainpb.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_CANCELLING
	}
	toValue := func(raw json.RawMessage) *structpb.Value {
		if len(raw) == 0 {
			return nil
		}
		var value any
		if json.Unmarshal(raw, &value) != nil {
			return nil
		}
		out, _ := structpb.NewValue(value)
		return out
	}
	edges := map[string]int32{}
	for key, value := range x.EdgeTraversals {
		edges[key] = int32(value)
	}
	out := &domainpb.WorkflowExecution{Id: x.ID.String(), Owner: x.Owner, WorkflowKey: x.WorkflowKey, DefinitionDigest: x.DefinitionDigest, ApprovalDigest: x.ApprovalDigest, GrantDigest: x.GrantDigest, Status: status, CurrentNodeId: x.CurrentNodeID, BudgetUsage: &domainpb.WorkflowBudgetUsage{AccountingComplete: x.BudgetUsage.AccountingComplete, Turns: int32(x.BudgetUsage.Turns), Tokens: int32(x.BudgetUsage.Tokens), CostUsd: x.BudgetUsage.CostUSD, NodeAttempts: int32(x.BudgetUsage.NodeAttempts), Children: int32(x.BudgetUsage.Children), Retries: int32(x.BudgetUsage.Retries)}, EdgeTraversals: edges, Version: x.Version, IdempotencyKey: x.IdempotencyKey, Depth: int32(x.Depth), CreatedAt: timestamppb.New(x.CreatedAt), UpdatedAt: timestamppb.New(x.UpdatedAt)}
	if x.ExecutionPreferences != nil {
		out.ExecutionPreferences = &domainpb.ExecutionPreferences{PreferredRunner: x.ExecutionPreferences.PreferredRunner, Model: x.ExecutionPreferences.Model, Effort: x.ExecutionPreferences.Effort}
	}
	if x.EngagementGrant != nil {
		out.EngagementGrant = &domainpb.WorkflowEngagementGrant{
			MaxTurns: int32(x.EngagementGrant.MaxTurns), MaxTokens: int32(x.EngagementGrant.MaxTokens),
			MaxChargeMicroUsd: x.EngagementGrant.MaxChargeMicroUSD, MaxWallTimeSeconds: int32(x.EngagementGrant.MaxWallTimeSeconds),
			MaxNodeAttempts: int32(x.EngagementGrant.MaxNodeAttempts), MaxChildren: int32(x.EngagementGrant.MaxChildren),
			MaxConcurrency: int32(x.EngagementGrant.MaxConcurrency), MaxRecursion: int32(x.EngagementGrant.MaxRecursion),
			MaxWaitSeconds: int32(x.EngagementGrant.MaxWaitSeconds),
			AllowedEffects: append([]string(nil), x.EngagementGrant.AllowedEffects...),
		}
		if x.EngagementGrant.RetryLimitSet || x.EngagementGrant.MaxRetries > 0 {
			out.EngagementGrant.MaxRetries = proto.Int32(int32(x.EngagementGrant.MaxRetries))
		}
	}
	if x.Status.Terminal() {
		receipt := &domainpb.ChargeReceipt{Currency: "USD", MeteringBasis: "agent-manager.run.billing.marginal_charge_micro_usd", Measured: x.BudgetUsage.ChargeMeasured && x.BudgetUsage.AccountingComplete}
		if receipt.Measured {
			amount := x.BudgetUsage.ChargeMicroUSD
			receipt.AmountMicroUsd = &amount
			receipt.Note = "per-execution child-run billing; explicit subscription/local zero is verified against each run's saved billing basis"
		} else {
			receipt.MeteringBasis = "unmeasured"
			receipt.Note = "agent-manager could not attribute a complete marginal charge to this execution"
		}
		out.ChargeReceipt = receipt
	}
	if includePayloads {
		out.Input = toValue(x.Input)
		out.Output = toValue(x.Output)
	}
	if x.ParentExecutionID != nil {
		out.ParentExecutionId = x.ParentExecutionID.String()
	}
	if x.ParentAttemptID != nil {
		out.ParentAttemptId = x.ParentAttemptID.String()
	}
	if x.TerminalReason != nil {
		out.TerminalReason = &domainpb.WorkflowTerminalReason{Code: x.TerminalReason.Code, Message: x.TerminalReason.Message, Retryable: x.TerminalReason.Retryable, BudgetName: x.TerminalReason.BudgetName}
	}
	if x.EndedAt != nil {
		out.EndedAt = timestamppb.New(*x.EndedAt)
	}
	return out
}

func workflowAttemptToProto(a *domain.WorkflowNodeAttempt) *domainpb.WorkflowNodeAttempt {
	if a == nil {
		return nil
	}
	digest := sha256.Sum256(a.InputSnapshot)
	out := &domainpb.WorkflowNodeAttempt{Id: a.ID.String(), ExecutionId: a.ExecutionID.String(), NodeId: a.NodeID, Ordinal: int32(a.Ordinal), Strategy: string(a.Strategy), Status: string(a.Status), IdempotencyKey: a.IdempotencyKey, ConversationId: a.ConversationID, ErrorCode: a.ErrorCode, Version: a.Version, CreatedAt: timestamppb.New(a.CreatedAt), UpdatedAt: timestamppb.New(a.UpdatedAt), ProfileIdentity: a.ProfileIdentity, InputSnapshotDigest: fmt.Sprintf("sha256:%x", digest[:]), InputSnapshotSizeBytes: int64(len(a.InputSnapshot))}
	// Raw output is diagnostic evidence for failed structured extraction only;
	// successful model output remains in the protected durable result path.
	if a.ValidationError != "" {
		out.RawOutput = a.RawOutput
		out.ValidationError = a.ValidationError
	}
	if a.RunID != nil {
		out.RunId = a.RunID.String()
	}
	if a.SourceAttemptID != nil {
		out.SourceAttemptId = a.SourceAttemptID.String()
	}
	if a.ChildExecutionID != nil {
		out.ChildExecutionId = a.ChildExecutionID.String()
	}
	if a.CompletedAt != nil {
		out.CompletedAt = timestamppb.New(*a.CompletedAt)
	}
	return out
}

func workflowJournalToProto(entry *domain.WorkflowJournalEntry) *domainpb.WorkflowJournalEntry {
	if entry == nil {
		return nil
	}
	digest := sha256.Sum256(entry.Payload)
	out := &domainpb.WorkflowJournalEntry{Id: entry.ID.String(), ExecutionId: entry.ExecutionID.String(), Sequence: entry.Sequence, Kind: string(entry.Kind), NodeId: entry.NodeID, PayloadDigest: fmt.Sprintf("sha256:%x", digest[:]), PayloadSizeBytes: int64(len(entry.Payload)), CreatedAt: timestamppb.New(entry.CreatedAt)}
	if entry.AttemptID != nil {
		out.AttemptId = entry.AttemptID.String()
	}
	if entry.Kind == domain.WorkflowJournalSignal {
		var signal struct {
			Receipt       *workflowruntime.SignalSource `json:"notification_hub"`
			WaitStartedAt *time.Time                    `json:"waitStartedAt"`
		}
		if json.Unmarshal(entry.Payload, &signal) == nil && signal.Receipt != nil && signal.Receipt.AskID != "" {
			receipt := signal.Receipt
			out.ApprovalReceipt = &domainpb.WorkflowApprovalReceipt{
				AskId: receipt.AskID, RequesterRef: receipt.RequesterRef,
				ResolutionState: receipt.ResolutionState, ResolutionAt: receipt.ResolutionAt,
				AnsweredByIdentityKind:   receipt.AnsweredByIdentityKind,
				AnsweredByIdentitySource: receipt.AnsweredByIdentitySource,
			}
			if signal.WaitStartedAt != nil {
				stamp := timestamppb.New(*signal.WaitStartedAt)
				if stamp.IsValid() && !signal.WaitStartedAt.After(entry.CreatedAt) {
					out.ApprovalReceipt.WaitStartedAt = stamp
				}
			}
		}
	}
	return out
}
