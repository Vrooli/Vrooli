package validationbroker

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/workspace-sandbox/v1/workspace"
	workspaceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/workspace-sandbox/v1/workspace/workspaceconnect"
)

type repositoryTestRPCFixture struct {
	workspaceconnect.UnimplementedWorkspaceSandboxServiceHandler
	start           *workspacev1.StartRepositoryTestRequest
	wait            *workspacev1.WaitRepositoryTestRequest
	terminalOutcome workspacev1.RepositoryTestOutcome
	resultDigest    string
	cleanupDigest   string
	baseTreeDigest  string
	suiteID         string
	suiteDigest     string
	detail          string
}

func (f *repositoryTestRPCFixture) StartRepositoryTest(_ context.Context, req *connect.Request[workspacev1.StartRepositoryTestRequest]) (*connect.Response[workspacev1.StartRepositoryTestResponse], error) {
	f.start = req.Msg
	return connect.NewResponse(&workspacev1.StartRepositoryTestResponse{Success: true, OperationId: "owner-op", CaseId: req.Msg.GetCaseId(), BaseTreeDigest: req.Msg.GetBaseTreeDigest(), SuiteId: req.Msg.GetSuiteId(), SuiteDigest: req.Msg.GetSuiteDigest(), Outcome: workspacev1.RepositoryTestOutcome_REPOSITORY_TEST_OUTCOME_RUNNING}), nil
}

func (f *repositoryTestRPCFixture) WaitRepositoryTest(_ context.Context, req *connect.Request[workspacev1.WaitRepositoryTestRequest]) (*connect.Response[workspacev1.WaitRepositoryTestResponse], error) {
	f.wait = req.Msg
	baseTree, suiteID, suiteDigest := req.Msg.GetBaseTreeDigest(), "go-test-all-v1", req.Msg.GetSuiteDigest()
	if f.baseTreeDigest != "" {
		baseTree = f.baseTreeDigest
	}
	if f.suiteID != "" {
		suiteID = f.suiteID
	}
	if f.suiteDigest != "" {
		suiteDigest = f.suiteDigest
	}
	outcome := f.terminalOutcome
	if outcome == workspacev1.RepositoryTestOutcome_REPOSITORY_TEST_OUTCOME_UNSPECIFIED {
		outcome = workspacev1.RepositoryTestOutcome_REPOSITORY_TEST_OUTCOME_PASSED
	}
	resultDigest, cleanupDigest := f.resultDigest, f.cleanupDigest
	if resultDigest == "" {
		resultDigest = fixtureDigest("result")
	}
	if cleanupDigest == "" {
		cleanupDigest = fixtureDigest("cleanup")
	}
	return connect.NewResponse(&workspacev1.WaitRepositoryTestResponse{Success: true, OperationId: req.Msg.GetOperationId(), CaseId: req.Msg.GetCaseId(), BaseTreeDigest: baseTree, SuiteId: suiteID, SuiteDigest: suiteDigest, Outcome: outcome, ResultDigest: resultDigest, SourceIntactBefore: true, SourceIntactAfter: true, CleanupComplete: true, CleanupDigest: cleanupDigest, Detail: f.detail}), nil
}

type fixedScenarioURL string

func (u fixedScenarioURL) ResolveScenarioURLDefault(context.Context, string) (string, error) {
	return string(u), nil
}

func TestRepositoryTestResultDigestRequiresOwnerCleanupAndSourceProof(t *testing.T) {
	base := repositoryTestResult("owner-op", "lm22-fixture", "tree", "go-test-all-v1", "suite", "REPOSITORY_TEST_OUTCOME_PASSED", fixtureDigest("result"), true, true, true, fixtureDigest("cleanup"), "")
	if base.Outcome != RepositoryTestPassed || base.ReceiptDigest == "" {
		t.Fatalf("complete owner result=%#v", base)
	}
	for _, tc := range []struct {
		name                 string
		before, after, clean bool
		cleanupDigest        string
	}{
		{name: "cleanup missing", before: true, after: true, clean: false, cleanupDigest: ""},
		{name: "source changed", before: true, after: false, clean: true, cleanupDigest: fixtureDigest("cleanup")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := repositoryTestResult("owner-op", "lm22-fixture", "tree", "go-test-all-v1", "suite", "REPOSITORY_TEST_OUTCOME_PASSED", fixtureDigest("result"), tc.before, tc.after, tc.clean, tc.cleanupDigest, "")
			if got.ReceiptDigest != "" {
				t.Fatalf("accepted incomplete owner evidence: %#v", got)
			}
		})
	}
}

func TestRepositoryTestProjectionRejectsUnpinnedDigests(t *testing.T) {
	validResult := fixtureDigest("result")
	validCleanup := fixtureDigest("cleanup")
	for _, tc := range []struct{ name, result, cleanup string }{
		{"missing result", "", validCleanup},
		{"missing cleanup", validResult, ""},
		{"malformed result", "result", validCleanup},
		{"uppercase result", strings.ToUpper(validResult), validCleanup},
		{"malformed cleanup", validResult, "cleanup"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := repositoryTestResult("owner-op", "lm22-fixture", "tree", "go-test-all-v1", "suite", "REPOSITORY_TEST_OUTCOME_PASSED", tc.result, true, true, true, tc.cleanup, "")
			if got.ReceiptDigest != "" {
				t.Fatalf("accepted unpinned owner response: %#v", got)
			}
		})
	}
}

func TestLiveRepositoryTestRunnerUsesTypedOwnerPinsAndReturnsReceiptDigest(t *testing.T) {
	fixture := &repositoryTestRPCFixture{}
	path, rpcHandler := workspaceconnect.NewWorkspaceSandboxServiceHandler(fixture)
	router := http.NewServeMux()
	router.Handle(path, rpcHandler)
	server := httptest.NewServer(router)
	defer server.Close()
	runner := LiveRepositoryTestRunner{Resolver: fixedScenarioURL(server.URL), HTTPClient: server.Client()}
	request := RepositoryTestRequest{IdempotencyKey: "fixture-key", CaseID: "lm22-fixture", SealDigest: "tree-digest", BaseTreeDigest: "tree-digest", SuiteID: "go-test-all-v1", SuiteDigest: "suite-digest", Timeout: time.Minute}
	started, err := runner.Start(context.Background(), request)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if fixture.start == nil || fixture.start.GetSuiteDigest() != request.SuiteDigest || fixture.start.GetBaseTreeDigest() != request.BaseTreeDigest || fixture.start.GetTimeoutSeconds() != 60 {
		t.Fatalf("owner start request did not preserve pins: %#v", fixture.start)
	}
	finished, err := runner.Wait(context.Background(), started, 2*time.Second)
	if err != nil {
		t.Fatalf("Wait: %v", err)
	}
	if fixture.wait == nil || fixture.wait.GetOperationId() != "owner-op" || fixture.wait.GetSuiteDigest() != request.SuiteDigest || fixture.wait.GetWaitSeconds() != 2 {
		t.Fatalf("owner wait request did not attach to original operation: %#v", fixture.wait)
	}
	if finished.Outcome != RepositoryTestPassed || finished.ReceiptDigest == "" || !finished.CleanupComplete || !lowerSHA256Hex(finished.ResultDigest) || !lowerSHA256Hex(finished.CleanupDigest) {
		t.Fatalf("terminal owner receipt=%#v", finished)
	}
}
