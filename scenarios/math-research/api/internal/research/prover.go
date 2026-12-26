package research

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/discovery"
	agentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
	agentdomain "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/workspace-sandbox/v1/workspace"
	"github.com/vrooli/vrooli/packages/proto/gen/go/workspace-sandbox/v1/workspace/workspaceconnect"
)

const (
	proverWorkflow  = "math-research/prove"
	proofPath       = "prover-workspace/Proof.lean"
	checkpointPath  = "prover-workspace/Checkpoint.md"
	maxProofBytes   = 32768
	maxHandoffBytes = 16384
)

type ProverAccounting struct {
	GrossTokens, NonCacheTokens, CacheReadTokens, Turns, WallSeconds int64
	TokensKnown, Complete                                            bool
	ChargeMicroUSD                                                   *int64
	Model                                                            string
}

type ProverHandoff struct {
	ExecutionID, RunID, SandboxID, DefinitionDigest  string
	Proof, Checkpoint, ProofSource, CheckpointSource string
	Accounting                                       ProverAccounting
}

func (h ProverHandoff) ProofSHA256() string {
	if h.Proof == "" {
		return ""
	}
	return digest(h.Proof)
}

func (h ProverHandoff) CheckpointSHA256() string {
	if h.Checkpoint == "" {
		return ""
	}
	return digest(h.Checkpoint)
}

type proverEvidenceReader interface {
	Recover(context.Context, string, PreparedAttempt) (ProverHandoff, error)
}

func (s *Service) RecoverProverHandoff(ctx context.Context, problemID, attemptID, executionID string) (ProverHandoff, error) {
	if id, err := uuid.Parse(executionID); err != nil || id.String() != executionID {
		return ProverHandoff{}, fmt.Errorf("%w: invalid prover execution ID", ErrInvalid)
	}
	prepared, err := s.GetAttempt(ctx, problemID, attemptID)
	if err != nil {
		return ProverHandoff{}, err
	}
	if prepared.ExecutionID != "" && prepared.ExecutionID != executionID {
		return ProverHandoff{}, fmt.Errorf("%w: different prover execution ID", ErrConflict)
	}
	saved, err := s.repo.GetProverHandoff(ctx, problemID, attemptID)
	if err == nil {
		if saved.ExecutionID != executionID {
			return ProverHandoff{}, fmt.Errorf("%w: different retained prover execution ID", ErrConflict)
		}
		return saved, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return ProverHandoff{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	problem, err := s.GetProblem(ctx, problemID)
	if err != nil {
		return ProverHandoff{}, err
	}
	var checkpoint string
	if prepared.ResumeFrom != "" {
		prior, err := s.GetAttempt(ctx, problemID, prepared.ResumeFrom)
		if err != nil {
			return ProverHandoff{}, err
		}
		checkpoint = prior.Checkpoint
	}
	handoff, err := s.prover.Recover(ctx, executionID, PreparedAttempt{Attempt: prepared, Problem: problem, ResumeCheckpoint: checkpoint})
	if err != nil {
		return ProverHandoff{}, err
	}
	if handoff.ExecutionID != executionID {
		return ProverHandoff{}, fmt.Errorf("%w: unexpected recovered execution ID", ErrProverUnavailable)
	}
	return s.repo.RetainProverHandoff(ctx, problemID, attemptID, handoff)
}

type agentProverReader interface {
	GetWorkflowExecutionResult(context.Context, *connect.Request[agentv1.GetWorkflowExecutionResultRequest]) (*connect.Response[agentv1.WorkflowExecutionResponse], error)
	ListWorkflowExecutionRuns(context.Context, *connect.Request[agentv1.ListWorkflowExecutionRunsRequest]) (*connect.Response[agentv1.ListWorkflowExecutionRunsResponse], error)
	GetRun(context.Context, *connect.Request[agentv1.GetRunRequest]) (*connect.Response[agentv1.GetRunResponse], error)
	GetRunAccounting(context.Context, *connect.Request[agentv1.GetRunAccountingRequest]) (*connect.Response[agentv1.RunAccounting], error)
}

type ownerProverReader struct {
	resolve func(context.Context, string) (string, error)
	client  *http.Client
}

func newProverEvidenceReader() ownerProverReader {
	return ownerProverReader{
		resolve: discovery.ResolveScenarioURLDefault,
		client:  &http.Client{Timeout: 15 * time.Second},
	}
}

func (r ownerProverReader) Recover(ctx context.Context, id string, prepared PreparedAttempt) (ProverHandoff, error) {
	base, err := r.resolve(ctx, "agent-manager")
	if err != nil {
		return ProverHandoff{}, fmt.Errorf("%w: locate Agent Manager: %w", ErrProverUnavailable, err)
	}
	agent := apiconnect.NewAgentManagerServiceClient(r.client, base, connect.WithReadMaxBytes(4<<20))
	return recoverOwnerProver(ctx, agent, r.readSandbox, id, prepared)
}

type sandboxProverReader func(context.Context, string) (*workspacev1.GetSandboxDiffResponse, error)

func (r ownerProverReader) readSandbox(ctx context.Context, id string) (*workspacev1.GetSandboxDiffResponse, error) {
	base, err := r.resolve(ctx, "workspace-sandbox")
	if err != nil {
		return nil, err
	}
	client := workspaceconnect.NewWorkspaceSandboxServiceClient(r.client, base, connect.WithReadMaxBytes(8<<20))
	resp, err := client.GetSandboxDiff(ctx, connect.NewRequest(&workspacev1.GetSandboxDiffRequest{SandboxId: id}))
	if err != nil {
		return nil, err
	}
	return resp.Msg, nil
}

func recoverOwnerProver(ctx context.Context, agent agentProverReader, readSandbox sandboxProverReader, id string, prepared PreparedAttempt) (ProverHandoff, error) {
	response, err := agent.GetWorkflowExecutionResult(ctx, connect.NewRequest(&agentv1.GetWorkflowExecutionResultRequest{ExecutionId: id, ExplicitlyAuthorized: true}))
	if err != nil {
		return ProverHandoff{}, fmt.Errorf("%w: read execution result: %w", ErrProverUnavailable, err)
	}
	execution := response.Msg.GetExecution()
	if err := validateProverExecution(execution, id, prepared); err != nil {
		return ProverHandoff{}, err
	}
	handoff := ProverHandoff{ExecutionID: id, DefinitionDigest: execution.GetDefinitionDigest()}
	var result proverResult
	output := execution.GetOutput().GetStructValue().GetFields()["result"]
	if output != nil {
		result.decode(output.MarshalJSON())
		handoff.takeResult(result, "workflow/output")
	}
	attempts, err := agent.ListWorkflowExecutionRuns(ctx, connect.NewRequest(&agentv1.ListWorkflowExecutionRunsRequest{ExecutionId: id}))
	if err != nil {
		return ProverHandoff{}, fmt.Errorf("%w: read prover run identity: %w", ErrProverUnavailable, err)
	}
	var attempt *agentdomain.WorkflowNodeAttempt
	for _, node := range attempts.Msg.GetAttempts() {
		if node.GetRunId() == "" {
			continue
		}
		if attempt != nil || node.GetExecutionId() != id || node.GetNodeId() != "prove" || node.GetProfileIdentity() != "profile:math-research/prover" {
			return ProverHandoff{}, fmt.Errorf("%w: unexpected prover workflow run identity", ErrPrecondition)
		}
		attempt = node
	}
	if attempt == nil {
		return handoff, nil
	}
	runID := attempt.GetRunId()
	runResponse, err := agent.GetRun(ctx, connect.NewRequest(&agentv1.GetRunRequest{RunId: runID}))
	if err != nil {
		return ProverHandoff{}, fmt.Errorf("%w: read retained prover run: %w", ErrProverUnavailable, err)
	}
	run := runResponse.Msg.GetRun()
	if run.GetId() != runID || run.GetIdempotencyKey() != attempt.GetIdempotencyKey() || run.GetTag() != "math-research-prover" {
		return ProverHandoff{}, fmt.Errorf("%w: different retained prover run", ErrPrecondition)
	}
	handoff.RunID, handoff.SandboxID = runID, run.GetSandboxId()
	account, err := agent.GetRunAccounting(ctx, connect.NewRequest(&agentv1.GetRunAccountingRequest{RunId: runID}))
	if err != nil {
		return ProverHandoff{}, fmt.Errorf("%w: read terminal prover accounting: %w", ErrProverUnavailable, err)
	}
	if account.Msg.GetRunId() != runID || !account.Msg.GetTerminal() {
		return ProverHandoff{}, fmt.Errorf("%w: prover accounting has not reached its terminal state", ErrProverUnavailable)
	}
	handoff.Accounting = proverAccounting(execution, account.Msg)
	if structured := run.GetResult().GetStructured(); structured.GetStatus() == agentdomain.StructuredResultStatus_STRUCTURED_RESULT_STATUS_SUCCESS {
		var candidate proverResult
		candidate.decode(structured.GetValue(), nil)
		handoff.takeResult(candidate, "run/structured_result")
	}
	if handoff.SandboxID == "" || (handoff.Proof != "" && handoff.Checkpoint != "") {
		return handoff, nil
	}
	sandbox, err := readSandbox(ctx, handoff.SandboxID)
	if err != nil {
		return ProverHandoff{}, fmt.Errorf("%w: read retained prover sandbox: %w", ErrProverUnavailable, err)
	}
	if err := handoff.takeSandbox(sandbox); err != nil {
		return ProverHandoff{}, err
	}
	return handoff, nil
}

func validateProverExecution(execution *agentdomain.WorkflowExecution, id string, prepared PreparedAttempt) error {
	if execution.GetId() != id || execution.GetOwner() != "math-research" || execution.GetWorkflowKey() != proverWorkflow || execution.GetDefinitionDigest() == "" {
		return fmt.Errorf("%w: execution does not identify the Math Research prover", ErrPrecondition)
	}
	inputs := execution.GetInput().GetStructValue().GetFields()
	p := prepared.Problem
	if inputs["problemId"].GetStringValue() != p.ID || inputs["target"].GetStringValue() != p.Target ||
		inputs["sourceUrl"].GetStringValue() != p.SourceURL || inputs["statement"].GetStringValue() != p.Statement ||
		inputs["checkpoint"].GetStringValue() != prepared.ResumeCheckpoint {
		return fmt.Errorf("%w: execution input differs from the registered problem and predecessor", ErrPrecondition)
	}
	if inputs["attemptId"].GetStringValue() != prepared.Attempt.ID && prepared.Attempt.ExecutionID != id {
		return fmt.Errorf("%w: execution input does not identify the pending attempt", ErrPrecondition)
	}
	switch execution.GetStatus() {
	case agentdomain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_SUCCEEDED,
		agentdomain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_BLOCKED,
		agentdomain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_ABSTAINED,
		agentdomain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_BUDGET_EXHAUSTED,
		agentdomain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_FAILED,
		agentdomain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_CANCELLED:
		return nil
	default:
		return fmt.Errorf("%w: prover execution is not terminal", ErrPrecondition)
	}
}

func proverAccounting(execution *agentdomain.WorkflowExecution, account *agentv1.RunAccounting) ProverAccounting {
	usage := ProverAccounting{
		GrossTokens: account.GetTokens(), NonCacheTokens: account.GetNonCacheTokens(), CacheReadTokens: account.GetCacheReadTokens(),
		Turns: account.GetTurns(), WallSeconds: account.GetWallSeconds(), TokensKnown: account.GetTokensKnown(), Model: account.GetModel(),
		Complete: execution.GetBudgetUsage().GetAccountingComplete() && account.GetTokensKnown() && account.GetChargeMeasured(),
	}
	if account.GetChargeMeasured() {
		charge := account.GetChargeMicroUsd()
		usage.ChargeMicroUSD = &charge
	}
	return usage
}

type proverResult struct {
	Outcome, Proof, Checkpoint string
}

func (r *proverResult) decode(raw []byte, err error) {
	if err != nil || json.Unmarshal(raw, r) != nil {
		*r = proverResult{}
	}
}

func (h *ProverHandoff) takeResult(r proverResult, source string) {
	if h.Checkpoint == "" && (r.Outcome == "candidate" || r.Outcome == "checkpoint") && usableArtifact(r.Checkpoint, maxHandoffBytes) {
		h.Checkpoint, h.CheckpointSource = r.Checkpoint, source
	}
	if h.Proof == "" && r.Outcome == "candidate" && usableArtifact(r.Proof, maxProofBytes) {
		h.Proof, h.ProofSource = r.Proof, source
	}
}

func usableArtifact(s string, limit int) bool {
	return len(s) <= limit && utf8.ValidString(s) && !strings.ContainsRune(s, 0) && strings.TrimSpace(s) != ""
}
