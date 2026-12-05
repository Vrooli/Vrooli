package validationbroker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/workspace-sandbox/v1/workspace"
	workspaceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/workspace-sandbox/v1/workspace/workspaceconnect"
)

const (
	repositoryTestSuiteID     = "go-test-all-v1"
	repositoryTestSuiteDigest = "c86cb2d45e3d8bac40e85baa1e689f199939b663fdea1e3a2bec0f72bf995ad6"
)

type RepositoryTestOutcome string

const (
	RepositoryTestRunning              RepositoryTestOutcome = "running"
	RepositoryTestPassed               RepositoryTestOutcome = "passed"
	RepositoryTestFailed               RepositoryTestOutcome = "failed"
	RepositoryTestInfrastructureFailed RepositoryTestOutcome = "infrastructure_failed"
	RepositoryTestInterrupted          RepositoryTestOutcome = "interrupted"
)

// RepositoryTestRequest selects a Workspace Sandbox-owned allowlisted suite;
// it has no command, argv, or filesystem path field by design.
type RepositoryTestRequest struct {
	IdempotencyKey string
	CaseID         string
	SealDigest     string
	BaseTreeDigest string
	SuiteID        string
	SuiteDigest    string
	Timeout        time.Duration
}

type RepositoryTestResult struct {
	OperationID        string
	CaseID             string
	BaseTreeDigest     string
	SuiteID            string
	SuiteDigest        string
	Outcome            RepositoryTestOutcome
	ResultDigest       string
	SourceIntactBefore bool
	SourceIntactAfter  bool
	CleanupComplete    bool
	CleanupDigest      string
	ReceiptDigest      string
	Detail             string
}

type RepositoryTestRunner interface {
	Start(context.Context, RepositoryTestRequest) (RepositoryTestResult, error)
	Wait(context.Context, RepositoryTestResult, time.Duration) (RepositoryTestResult, error)
}

// LiveRepositoryTestRunner is Test Genie's typed adapter to Workspace
// Sandbox's narrow repository-suite owner. Source paths and test commands stay
// inside their owners; only content pins and the fixed suite identity cross RPC.
type LiveRepositoryTestRunner struct {
	Resolver   scenarioURLResolver
	HTTPClient connect.HTTPClient
}

func (r LiveRepositoryTestRunner) client(ctx context.Context) (workspaceconnect.WorkspaceSandboxServiceClient, error) {
	resolver := r.Resolver
	if resolver == nil {
		resolver = discovery.NewResolver(discovery.ResolverConfig{})
	}
	url, err := resolver.ResolveScenarioURLDefault(ctx, "workspace-sandbox")
	if err != nil {
		return nil, fmt.Errorf("resolve workspace-sandbox URL: %w", err)
	}
	client := r.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	return workspaceconnect.NewWorkspaceSandboxServiceClient(client, url), nil
}

func (r LiveRepositoryTestRunner) Start(ctx context.Context, request RepositoryTestRequest) (RepositoryTestResult, error) {
	if strings.TrimSpace(request.IdempotencyKey) == "" || strings.TrimSpace(request.CaseID) == "" || request.SealDigest == "" || request.BaseTreeDigest != request.SealDigest || request.SuiteID == "" || request.SuiteDigest == "" {
		return RepositoryTestResult{}, errors.New("repository test request requires idempotency, case, exact source tree, and pinned suite identity")
	}
	client, err := r.client(ctx)
	if err != nil {
		return RepositoryTestResult{}, err
	}
	response, err := client.StartRepositoryTest(ctx, connect.NewRequest(&workspacev1.StartRepositoryTestRequest{
		OperationIdempotencyKey: request.IdempotencyKey, CaseId: request.CaseID, SealDigest: request.SealDigest,
		BaseTreeDigest: request.BaseTreeDigest, SuiteId: request.SuiteID, SuiteDigest: request.SuiteDigest,
		TimeoutSeconds: boundedSeconds(request.Timeout, 600),
	}))
	if err != nil {
		return RepositoryTestResult{}, err
	}
	return repositoryTestResultFromStart(response.Msg), nil
}

func (r LiveRepositoryTestRunner) Wait(ctx context.Context, prior RepositoryTestResult, timeout time.Duration) (RepositoryTestResult, error) {
	if prior.OperationID == "" || prior.CaseID == "" || prior.BaseTreeDigest == "" || prior.SuiteDigest == "" {
		return RepositoryTestResult{}, errors.New("repository test wait requires the original owner operation and pins")
	}
	client, err := r.client(ctx)
	if err != nil {
		return RepositoryTestResult{}, err
	}
	response, err := client.WaitRepositoryTest(ctx, connect.NewRequest(&workspacev1.WaitRepositoryTestRequest{
		OperationId: prior.OperationID, CaseId: prior.CaseID, BaseTreeDigest: prior.BaseTreeDigest,
		SuiteDigest: prior.SuiteDigest, WaitSeconds: boundedSeconds(timeout, 30),
	}))
	if err != nil {
		return RepositoryTestResult{}, err
	}
	return repositoryTestResultFromWait(response.Msg), nil
}

func repositoryTestResultFromStart(response *workspacev1.StartRepositoryTestResponse) RepositoryTestResult {
	if response == nil {
		return RepositoryTestResult{}
	}
	return repositoryTestResult(response.GetOperationId(), response.GetCaseId(), response.GetBaseTreeDigest(), response.GetSuiteId(), response.GetSuiteDigest(), response.GetOutcome().String(), response.GetResultDigest(), response.GetSourceIntactBefore(), response.GetSourceIntactAfter(), response.GetCleanupComplete(), response.GetCleanupDigest(), response.GetDetail())
}

func repositoryTestResultFromWait(response *workspacev1.WaitRepositoryTestResponse) RepositoryTestResult {
	if response == nil {
		return RepositoryTestResult{}
	}
	return repositoryTestResult(response.GetOperationId(), response.GetCaseId(), response.GetBaseTreeDigest(), response.GetSuiteId(), response.GetSuiteDigest(), response.GetOutcome().String(), response.GetResultDigest(), response.GetSourceIntactBefore(), response.GetSourceIntactAfter(), response.GetCleanupComplete(), response.GetCleanupDigest(), response.GetDetail())
}

func repositoryTestResult(operationID, caseID, treeDigest, suiteID, suiteDigest, outcome, resultDigest string, sourceBefore, sourceAfter, cleanup bool, cleanupDigest, detail string) RepositoryTestResult {
	result := RepositoryTestResult{OperationID: operationID, CaseID: caseID, BaseTreeDigest: treeDigest, SuiteID: suiteID, SuiteDigest: suiteDigest, Outcome: parseRepositoryTestOutcome(outcome), ResultDigest: resultDigest, SourceIntactBefore: sourceBefore, SourceIntactAfter: sourceAfter, CleanupComplete: cleanup, CleanupDigest: cleanupDigest, Detail: detail}
	if result.Outcome != RepositoryTestRunning && result.Outcome != RepositoryTestInterrupted {
		if lowerSHA256Hex(result.ResultDigest) && result.CleanupComplete && lowerSHA256Hex(result.CleanupDigest) && result.SourceIntactBefore && result.SourceIntactAfter {
			encoded, _ := json.Marshal(result)
			sum := sha256.Sum256(encoded)
			result.ReceiptDigest = "sha256:" + hex.EncodeToString(sum[:])
		}
	}
	return result
}

func lowerSHA256Hex(value string) bool {
	if len(value) != sha256.Size*2 || strings.ToLower(value) != value {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size
}

func parseRepositoryTestOutcome(value string) RepositoryTestOutcome {
	switch value {
	case "REPOSITORY_TEST_OUTCOME_RUNNING":
		return RepositoryTestRunning
	case "REPOSITORY_TEST_OUTCOME_PASSED":
		return RepositoryTestPassed
	case "REPOSITORY_TEST_OUTCOME_FAILED":
		return RepositoryTestFailed
	case "REPOSITORY_TEST_OUTCOME_INTERRUPTED":
		return RepositoryTestInterrupted
	default:
		return RepositoryTestInfrastructureFailed
	}
}
