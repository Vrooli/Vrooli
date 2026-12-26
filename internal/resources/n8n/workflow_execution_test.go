package n8n

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestExecuteSyntheticWorkflowUsesOnlyOwnerDerivedWorkflowID(t *testing.T) {
	runner := ownedRuntimeRunner(t, runtimeIDFor(testSandboxID))
	baseCall := runner.call
	var executeArgs []string
	secretSentinel := "private-source-value-81"
	runner.call = func(_ context.Context, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		if strings.Contains(joined, " n8n execute ") {
			executeArgs = append([]string(nil), args...)
			return []byte(`{"data":{"resultData":{"runData":{"Create contact":[{"data":{"main":[[{"json":{"id":"` + secretSentinel + `","token":"secret-value"}},{"json":{"id":"2"}}]]}}],"Read rows":[{"data":{"main":[[{"json":{"email":"customer@example.invalid"}}]],"ai_tool":[[{"json":{"input":"other connection"}}]]}}]}}}}`), nil
		}
		return baseCall(context.Background(), args...)
	}
	owner := &Owner{Runner: runner}
	operationID := uuid.MustParse(workflowOperationID)
	receipt, err := owner.ExecuteSyntheticWorkflow(context.Background(), testSandboxID, runtimeIDFor(testSandboxID), operationID)
	if err != nil {
		t.Fatal(err)
	}
	wantID := workflowIDFor(testSandboxID, runtimeIDFor(testSandboxID), operationID)
	want := []string{"exec", "--user", "node", "vrooli-n8n-5e33a6f0b1bf4f5d931595ba60d9e025", "n8n", "execute", "--id", wantID, "--rawOutput"}
	if receipt.WorkflowID != wantID || receipt.Status != "completed" || receipt.Evidence.NodeCount != 2 || receipt.Evidence.ExecutionCount != 2 || receipt.Evidence.ItemCount != 4 || receipt.Evidence.OutputBytes == 0 || receipt.Evidence.OutputSHA256 == "" {
		t.Fatalf("unexpected execute receipt: %#v", receipt)
	}
	encoded, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), secretSentinel) || strings.Contains(string(encoded), "secret-value") || strings.Contains(string(encoded), "customer@example.invalid") || strings.Contains(string(encoded), "Create contact") {
		t.Fatalf("execution receipt exposed output values or node names: %s", encoded)
	}
	if strings.Join(executeArgs, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("execute command = %#v, want %#v", executeArgs, want)
	}
}

func TestExecuteSyntheticWorkflowDoesNotExposeRuntimeErrorOutput(t *testing.T) {
	runner := ownedRuntimeRunner(t, runtimeIDFor(testSandboxID))
	baseCall := runner.call
	runner.call = func(ctx context.Context, args ...string) ([]byte, error) {
		if strings.Contains(strings.Join(args, " "), " n8n execute ") {
			return []byte("raw runtime log containing private-value-99"), errors.New("runtime error private-value-99")
		}
		return baseCall(ctx, args...)
	}
	owner := &Owner{Runner: runner}
	receipt, err := owner.ExecuteSyntheticWorkflow(context.Background(), testSandboxID, runtimeIDFor(testSandboxID), uuid.MustParse(workflowOperationID))
	if err == nil || receipt.Status != "failed" || strings.Contains(err.Error(), "private-value-99") {
		t.Fatalf("execution failure leaked runtime output: receipt=%+v err=%v", receipt, err)
	}
}

func TestSummarizeWorkflowExecutionRejectsUnsupportedShapes(t *testing.T) {
	for _, output := range [][]byte{nil, []byte(`not json`), []byte(`{"data":{}}`)} {
		if evidence, err := summarizeWorkflowExecution(output); err == nil || evidence.OutputSHA256 != "" {
			t.Fatalf("unsupported result shape accepted: evidence=%+v err=%v", evidence, err)
		}
	}
}

func TestSummarizeWorkflowExecutionReportsNodeErrorWithoutLeakingIt(t *testing.T) {
	secret := "node error private payload"
	output := []byte(`{"data":{"resultData":{"runData":{"HTTP Request":[{"error":{"message":"` + secret + `"}},{"executionStatus":"crashed","data":{"main":[[]]}}]}}}}`)
	evidence, err := summarizeWorkflowExecution(output)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(evidence)
	if err != nil {
		t.Fatal(err)
	}
	if evidence.NodeCount != 1 || evidence.ExecutionCount != 2 || evidence.FailedNodeExecutionCount != 2 || strings.Contains(string(encoded), secret) || strings.Contains(string(encoded), "HTTP Request") {
		t.Fatalf("node failure evidence leaked output or lost failure count: %+v %s", evidence, encoded)
	}
}

func TestSummarizeWorkflowExecutionAcceptsCompleteEnvelopeAfterCLIText(t *testing.T) {
	output := []byte("n8n cli status line\n" + `{"data":{"resultData":{"runData":{"Set":[{"data":{"main":[[{"json":{"marker":"synthetic"}}]]}}]}}}}`)
	evidence, err := summarizeWorkflowExecution(output)
	if err != nil {
		t.Fatalf("summarize CLI output envelope: %v", err)
	}
	if evidence.NodeCount != 1 || evidence.ExecutionCount != 1 || evidence.ItemCount != 1 || len(evidence.NodeOutputItemCounts) != 1 || evidence.NodeOutputItemCounts[0] != 1 {
		t.Fatalf("CLI output aggregate evidence = %+v", evidence)
	}
}

func TestExecuteSyntheticWorkflowRejectsNonPinnedRuntimeImage(t *testing.T) {
	runner := ownedRuntimeRunner(t, runtimeIDFor(testSandboxID))
	baseCall := runner.call
	executed := false
	runner.call = func(ctx context.Context, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		if len(args) >= 2 && args[0] == "container" && args[1] == "inspect" {
			data, err := baseCall(ctx, args...)
			return []byte(strings.Replace(string(data), `"Image":"`+ImageRef+`"`, `"Image":"n8nio/n8n:other"`, 1)), err
		}
		if strings.Contains(joined, " n8n execute ") {
			executed = true
		}
		return baseCall(ctx, args...)
	}
	owner := &Owner{Runner: runner}
	if _, err := owner.ExecuteSyntheticWorkflow(context.Background(), testSandboxID, runtimeIDFor(testSandboxID), uuid.MustParse(workflowOperationID)); err == nil {
		t.Fatal("execution accepted a task runtime on a non-pinned image")
	}
	if executed {
		t.Fatal("execution command ran before pinned image identity was verified")
	}
	customOwnerRunner := &fakeRunner{}
	customOwner := &Owner{Runner: customOwnerRunner, Image: "n8nio/n8n:custom"}
	if _, err := customOwner.ExecuteSyntheticWorkflow(context.Background(), testSandboxID, runtimeIDFor(testSandboxID), uuid.MustParse(workflowOperationID)); err == nil || len(customOwnerRunner.calls) != 0 {
		t.Fatalf("custom owner image reached Docker or was accepted: calls=%#v err=%v", customOwnerRunner.calls, err)
	}
}

func TestLimitedCaptureCapsRetainedWorkflowOutput(t *testing.T) {
	capture := &limitedCapture{limit: 5}
	if count, err := capture.Write([]byte("1234")); err != nil || count != 4 {
		t.Fatalf("first write = %d, %v", count, err)
	}
	if count, err := capture.Write([]byte("567890")); err != nil || count != 6 {
		t.Fatalf("second write = %d, %v", count, err)
	}
	if capture.buffer.String() != "12345" || !capture.exceeded {
		t.Fatalf("capture retained unbounded output or missed truncation: content=%q exceeded=%t", capture.buffer.String(), capture.exceeded)
	}
}

func TestClassifyWorkflowExecutionFailureDoesNotReturnEngineContent(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{name: "empty diagnostic", input: "", want: "engine-exit-no-diagnostic"},
		{name: "missing workflow", input: "Could not find workflow with ID secret-workflow-id", want: "workflow-not-found"},
		{name: "missing workflow from n8n CLI", input: "The workflow with the id \"secret-workflow-id\" does not exist.", want: "workflow-not-found"},
		{name: "owner bootstrap", input: "Instance owner not found", want: "instance-owner-not-found"},
		{name: "user management uninitialized", input: "User management is not initialized", want: "user-management-uninitialized"},
		{name: "missing owner record", input: "No owner is configured", want: "instance-owner-missing"},
		{name: "missing owner user", input: "User not found", want: "owner-user-not-found"},
		{name: "database", input: "database connection failed", want: "database-unavailable"},
		{name: "missing node", input: "Unknown node type n8n-nodes-base.privateNode", want: "node-type-unavailable"},
		{name: "timeout", input: "execution timed out", want: "execution-timeout"},
		{name: "ambiguous permission text", input: "permission denied", want: "engine-execution-error"},
		{name: "authorization denied", input: "request unauthorized", want: "execution-permission-denied"},
		{name: "task runner broker port conflict", input: "listen EADDRINUSE: address already in use 127.0.0.1:5679", want: "task-runner-broker-port-conflict"},
		{name: "unassigned project", input: "The workflow project is not assigned.", want: "workflow-project-unavailable"},
		{name: "missing cli command", input: "unknown command execute", want: "cli-command-unavailable"},
		{name: "unknown engine error", input: "private response body secret-value", want: "engine-execution-error"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got := classifyWorkflowExecutionFailure([]byte(test.input))
			if got != test.want {
				t.Fatalf("failure class = %q, want %q", got, test.want)
			}
			if strings.Contains(got, "secret") || strings.Contains(got, "private") {
				t.Fatalf("failure class leaked engine content: %q", got)
			}
		})
	}
}

func TestClassifyWorkflowJSONFailureUsesOnlySafeTypeEnum(t *testing.T) {
	input := []byte(`{"data":{"resultData":{"error":{"name":"NodeApiError","message":"private response body secret"}}}}`)
	if got := classifyWorkflowExecutionFailure(input); got != "node-api-error" {
		t.Fatalf("failure class = %q, want node-api-error", got)
	}
}

func TestClassifySyntheticWorkflowImportFailureRetainsOnlyClassAndHash(t *testing.T) {
	stdout := []byte(`No node type found: private node data`)
	class, digest := classifySyntheticWorkflowImportFailure(stdout, nil)
	if class != "node-type-unavailable" || len(digest) != 64 || strings.Contains(class, "private") || strings.Contains(digest, "private") {
		t.Fatalf("import diagnostic class=%q digest=%q", class, digest)
	}
	class, digest = classifySyntheticWorkflowImportFailure(nil, []byte(`private engine output`))
	if class != "server-cli-import-error" || len(digest) != 64 {
		t.Fatalf("unknown import diagnostic class=%q digest=%q", class, digest)
	}
	if class, digest = classifySyntheticWorkflowImportFailure(nil, nil); class != "server-cli-import-error" || digest != "" {
		t.Fatalf("empty import diagnostic class=%q digest=%q", class, digest)
	}
}

func TestRecordNonzeroExecutionOutputKeepsOnlyAggregateNodeFailureEvidence(t *testing.T) {
	output := []byte(`{"data":{"resultData":{"runData":{"HTTP Request":[{"error":{"message":"HTTP request failed: secret response"},"executionStatus":"error","data":{"main":[[{"json":{"secret":"raw-output"}}]]}}]}}}}`)
	receipt := WorkflowExecutionReceipt{Status: "failed"}
	if !recordNonzeroExecutionOutput(&receipt, output) {
		t.Fatal("valid failed-node output was not recorded")
	}
	if receipt.Status != "completed-with-node-errors" || receipt.FailureClass != "node-execution-error" || receipt.Evidence.FailedNodeExecutionCount != 1 || receipt.Evidence.ItemCount != 1 {
		t.Fatalf("receipt = %#v, want aggregate failed-node evidence", receipt)
	}
	encoded, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "secret") || strings.Contains(string(encoded), "raw-output") {
		t.Fatalf("receipt leaked raw execution content: %s", encoded)
	}
}

func TestSummarizeWorkflowExecutionPreservesWorkflowErrorWithoutRunData(t *testing.T) {
	output := []byte(`{"data":{"resultData":{"error":{"name":"WorkflowRunError","message":"secret response body"}}}}`)
	evidence, err := summarizeWorkflowExecution(output)
	if err != nil {
		t.Fatalf("summarize workflow-level failure: %v", err)
	}
	if evidence.ExecutionCount != 1 || evidence.FailedNodeExecutionCount != 1 || evidence.OutputBytes != len(output) {
		t.Fatalf("workflow failure evidence = %#v", evidence)
	}
}
