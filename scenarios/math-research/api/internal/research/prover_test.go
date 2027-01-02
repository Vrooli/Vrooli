package research

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/schedule"
	agentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
	agentdomain "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/workspace-sandbox/v1/workspace"
	"github.com/vrooli/vrooli/packages/proto/gen/go/workspace-sandbox/v1/workspace/workspaceconnect"
	"google.golang.org/protobuf/types/known/structpb"

	"math-research/internal/verify"
)

const (
	fixtureExecutionID = "c793ee5a-4a13-4946-bd9c-2b1b0463a77a"
	fixtureRunID       = "f5053d04-3027-4af1-9d62-c8b7ca2940cc"
	fixtureSandboxID   = "0c38b8de-3aa8-439a-80c8-09aa1388eb4b"
	fixtureProof       = "by\n  intro a ha\n  apply Real.one_lt_exp_iff.mpr\n  positivity\n"
)

func TestProverRecoveryRetainsLateExactBytesBeforeIndependentChecking(t *testing.T) {
	ctx := t.Context()
	checkerAvailable := false
	service := newTestResearchService(t, checkerFunc(func(_ context.Context, target, proof []byte) (verify.Receipt, error) {
		if string(proof) != fixtureProof {
			t.Fatalf("checker did not receive the exact candidate: %q", proof)
		}
		if !checkerAvailable {
			return verify.Receipt{}, errors.New("checker offline")
		}
		return verify.Receipt{Verdict: "verified", TargetSHA256: digest(string(target)), CandidateSHA256: digest(string(proof))}, nil
	}), schedule.System())
	prepared := prepareProverFixture(t, service, "late")
	owner := proverFixture(t, prepared, agentdomain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_BUDGET_EXHAUSTED)
	owner.run.Result = &agentdomain.RunResult{Structured: &agentdomain.StructuredResult{
		Status: agentdomain.StructuredResultStatus_STRUCTURED_RESULT_STATUS_SUCCESS,
		Value:  []byte(`{"outcome":"checkpoint","proof":"","checkpoint":"Use positivity of a² / 2."}`),
	}}
	sandbox := proverPatch(map[string]string{proofPath: fixtureProof})
	stop := configureProverFixture(t, service, owner, sandbox)

	handoff, err := service.RecoverProverHandoff(ctx, prepared.Problem.ID, prepared.Attempt.ID, fixtureExecutionID)
	if err != nil {
		t.Fatal(err)
	}
	if handoff.Proof != fixtureProof || handoff.ProofSource != "sandbox/"+proofPath || handoff.CheckpointSource != "run/structured_result" {
		t.Fatalf("unexpected handoff: %#v", handoff)
	}
	if a := handoff.Accounting; a.GrossTokens != 195983 || a.NonCacheTokens != 40975 || a.CacheReadTokens != 155008 || a.ChargeMicroUSD == nil || *a.ChargeMicroUSD != 0 || !a.Complete {
		t.Fatalf("terminal accounting was not retained: %#v", a)
	}
	if _, err := service.FinishAttempt(ctx, prepared.Problem.ID, prepared.Attempt.ID, fixtureExecutionID, handoff.Checkpoint, handoff.Proof); !errors.Is(err, ErrCheckUnavailable) {
		t.Fatalf("checker outage was not visible: %v", err)
	}
	stop()
	retained, err := service.RecoverProverHandoff(ctx, prepared.Problem.ID, prepared.Attempt.ID, fixtureExecutionID)
	if err != nil || retained.ProofSHA256() != digest(fixtureProof) || retained.Checkpoint != handoff.Checkpoint {
		t.Fatalf("handoff did not survive owner outage: %#v, %v", retained, err)
	}
	if _, err := service.FinishAttempt(ctx, prepared.Problem.ID, prepared.Attempt.ID, fixtureExecutionID, handoff.Checkpoint, ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("finish discarded the retained candidate: %v", err)
	}
	checkerAvailable = true
	finished, err := service.FinishAttempt(ctx, prepared.Problem.ID, prepared.Attempt.ID, fixtureExecutionID, retained.Checkpoint, retained.Proof)
	if err != nil || finished.Verdict != "verified" || finished.ProofReceiptID == "" || finished.CandidateHash != digest(fixtureProof) {
		t.Fatalf("late candidate was not independently verified: %#v, %v", finished, err)
	}
}

func TestCancelledProverRecoveryKeepsPartialLeanForResume(t *testing.T) {
	ctx := t.Context()
	service := newTestResearchService(t, nil, schedule.System())
	prepared := prepareProverFixture(t, service, "cancelled")
	owner := proverFixture(t, prepared, agentdomain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_CANCELLED)
	owner.account.ChargeMeasured = false
	owner.account.TokensKnown = false
	checkpoint := "Partial Lean:\r\n`have h : True := ?_`\nNext, try `True.intro`."
	configureProverFixture(t, service, owner, proverPatch(map[string]string{checkpointPath: checkpoint}))

	handoff, err := service.RecoverProverHandoff(ctx, prepared.Problem.ID, prepared.Attempt.ID, fixtureExecutionID)
	if err != nil || handoff.Proof != "" || handoff.Checkpoint != checkpoint || handoff.CheckpointSource != "sandbox/"+checkpointPath ||
		handoff.Accounting.Complete || handoff.Accounting.TokensKnown || handoff.Accounting.ChargeMicroUSD != nil {
		t.Fatalf("cancelled handoff did not keep the exact checkpoint and unknown usage: %#v, %v", handoff, err)
	}
	if _, err := service.FinishAttempt(ctx, prepared.Problem.ID, prepared.Attempt.ID, fixtureExecutionID, handoff.Checkpoint, ""); err != nil {
		t.Fatal(err)
	}
	next, err := service.PrepareAttempt(ctx, prepared.Problem.ID, "resumed", prepared.Attempt.ID)
	if err != nil || next.ResumeCheckpoint != checkpoint {
		t.Fatalf("resume checkpoint changed: %#v, %v", next, err)
	}
}

func TestProverRecoveryRejectsDifferentAttemptAndIncompleteWorkspace(t *testing.T) {
	service := newTestResearchService(t, nil, schedule.System())
	prepared := prepareProverFixture(t, service, "expected")
	wrong := prepared
	wrong.Attempt.ID = "other-attempt"
	owner := proverFixture(t, wrong, agentdomain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_CANCELLED)
	patch := proverPatch(map[string]string{checkpointPath: "Partial checkpoint"})
	configureProverFixture(t, service, owner, patch)
	if _, err := service.RecoverProverHandoff(t.Context(), prepared.Problem.ID, prepared.Attempt.ID, fixtureExecutionID); !errors.Is(err, ErrPrecondition) {
		t.Fatalf("accepted the wrong attempt: %v", err)
	}
	owner.execution.Input = proverFixture(t, prepared, owner.execution.Status).execution.Input
	patch.Files[0].Size++
	if _, err := service.RecoverProverHandoff(t.Context(), prepared.Problem.ID, prepared.Attempt.ID, fixtureExecutionID); !errors.Is(err, ErrProverUnavailable) {
		t.Fatalf("accepted incomplete sandbox evidence: %v", err)
	}
	if _, err := service.repo.GetProverHandoff(t.Context(), prepared.Problem.ID, prepared.Attempt.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unavailable evidence was committed: %v", err)
	}
}

func prepareProverFixture(t *testing.T, service *Service, id string) PreparedAttempt {
	t.Helper()
	problem, err := service.RegisterProblem(t.Context(), Problem{
		ID: "scalar", SourceURL: "https://example.com/scalar", Statement: "The exponential inequality is strict.", Target: "immutable Lean target",
	})
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := service.PrepareAttempt(t.Context(), problem.ID, id, "")
	if err != nil {
		t.Fatal(err)
	}
	return prepared
}

type proverOwnerFixture struct {
	apiconnect.UnimplementedAgentManagerServiceHandler
	execution *agentdomain.WorkflowExecution
	attempt   *agentdomain.WorkflowNodeAttempt
	run       *agentdomain.Run
	account   *agentv1.RunAccounting
}

func proverFixture(t *testing.T, prepared PreparedAttempt, status agentdomain.WorkflowExecutionStatus) *proverOwnerFixture {
	t.Helper()
	inputs, err := structpb.NewValue(map[string]any{
		"attemptId": prepared.Attempt.ID, "problemId": prepared.Problem.ID, "sourceUrl": prepared.Problem.SourceURL,
		"statement": prepared.Problem.Statement, "target": prepared.Problem.Target, "checkpoint": prepared.ResumeCheckpoint,
	})
	if err != nil {
		t.Fatal(err)
	}
	key := "workflow/" + fixtureExecutionID + "/node/prove/attempt/1"
	sandboxID := fixtureSandboxID
	return &proverOwnerFixture{
		execution: &agentdomain.WorkflowExecution{Id: fixtureExecutionID, Owner: "math-research", WorkflowKey: proverWorkflow,
			DefinitionDigest: "sha256:fixture", Status: status, Input: inputs, BudgetUsage: &agentdomain.WorkflowBudgetUsage{AccountingComplete: true}},
		attempt: &agentdomain.WorkflowNodeAttempt{ExecutionId: fixtureExecutionID, NodeId: "prove", ProfileIdentity: "profile:math-research/prover", RunId: fixtureRunID, IdempotencyKey: key},
		run:     &agentdomain.Run{Id: fixtureRunID, SandboxId: &sandboxID, IdempotencyKey: key, Tag: "math-research-prover"},
		account: &agentv1.RunAccounting{RunId: fixtureRunID, Terminal: true, TokensKnown: true, ChargeMeasured: true,
			Tokens: 195983, NonCacheTokens: 40975, CacheReadTokens: 155008, Turns: 1, WallSeconds: 90, Model: "gpt-6-luna"},
	}
}

func (f *proverOwnerFixture) GetWorkflowExecutionResult(_ context.Context, r *connect.Request[agentv1.GetWorkflowExecutionResultRequest]) (*connect.Response[agentv1.WorkflowExecutionResponse], error) {
	if !r.Msg.ExplicitlyAuthorized || r.Msg.ExecutionId != f.execution.Id {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("wrong result identity"))
	}
	return connect.NewResponse(&agentv1.WorkflowExecutionResponse{Execution: f.execution}), nil
}

func (f *proverOwnerFixture) ListWorkflowExecutionRuns(context.Context, *connect.Request[agentv1.ListWorkflowExecutionRunsRequest]) (*connect.Response[agentv1.ListWorkflowExecutionRunsResponse], error) {
	return connect.NewResponse(&agentv1.ListWorkflowExecutionRunsResponse{Attempts: []*agentdomain.WorkflowNodeAttempt{f.attempt}}), nil
}

func (f *proverOwnerFixture) GetRun(context.Context, *connect.Request[agentv1.GetRunRequest]) (*connect.Response[agentv1.GetRunResponse], error) {
	return connect.NewResponse(&agentv1.GetRunResponse{Run: f.run}), nil
}

func (f *proverOwnerFixture) GetRunAccounting(context.Context, *connect.Request[agentv1.GetRunAccountingRequest]) (*connect.Response[agentv1.RunAccounting], error) {
	return connect.NewResponse(f.account), nil
}

type sandboxOwnerFixture struct {
	workspaceconnect.UnimplementedWorkspaceSandboxServiceHandler
	patch *workspacev1.GetSandboxDiffResponse
}

func (f sandboxOwnerFixture) GetSandboxDiff(_ context.Context, r *connect.Request[workspacev1.GetSandboxDiffRequest]) (*connect.Response[workspacev1.GetSandboxDiffResponse], error) {
	if r.Msg.SandboxId != f.patch.SandboxId {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("wrong sandbox identity"))
	}
	return connect.NewResponse(f.patch), nil
}

func configureProverFixture(t *testing.T, service *Service, owner *proverOwnerFixture, patch *workspacev1.GetSandboxDiffResponse) func() {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle(apiconnect.NewAgentManagerServiceHandler(owner))
	mux.Handle(workspaceconnect.NewWorkspaceSandboxServiceHandler(sandboxOwnerFixture{patch: patch}))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	service.prover = ownerProverReader{client: server.Client(), resolve: func(context.Context, string) (string, error) { return server.URL, nil }}
	return server.Close
}

func proverPatch(files map[string]string) *workspacev1.GetSandboxDiffResponse {
	var output strings.Builder
	patch := &workspacev1.GetSandboxDiffResponse{Success: true, SandboxId: fixtureSandboxID}
	for path, content := range files {
		patch.Files = append(patch.Files, &workspacev1.DiffFile{Path: path, ChangeType: "added", Size: int64(len(content))})
		qualified := "scenarios/math-research/" + path
		lines := strings.Split(strings.TrimSuffix(content, "\n"), "\n")
		fmt.Fprintf(&output, "diff --git a/%s b/%s\nnew file mode 100644\n--- /dev/null\n+++ b/%s\n@@ -0,0 +1,%d @@\n", qualified, qualified, qualified, len(lines))
		for _, line := range lines {
			fmt.Fprintf(&output, "+%s\n", line)
		}
		if !strings.HasSuffix(content, "\n") {
			output.WriteString("\\ No newline at end of file\n")
		}
	}
	patch.UnifiedDiff = output.String()
	patch.PatchSha256 = digest(patch.UnifiedDiff)
	return patch
}
