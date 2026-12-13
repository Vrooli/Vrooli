package n8n

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
)

const workflowOperationID = "f0a7d3e6-2a6b-4f8a-9714-1bb8be3eb1e2"

const syntheticWorkflowJSON = `{"id":"client-id-to-discard","name":"synthetic rehearsal","nodes":[{"id":"node-1","name":"Manual Start","type":"n8n-nodes-base.manualTrigger","typeVersion":1,"position":[0,0],"parameters":{}}],"connections":{},"active":true,"settings":{"executionOrder":"v1"}}`

func ownedRuntimeRunner(t *testing.T, runtimeID string) *fakeRunner {
	t.Helper()
	_, networkName := objectNames(testSandboxID)
	containerName, _ := objectNames(testSandboxID)
	return &fakeRunner{call: func(_ context.Context, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		switch {
		case joined == "info --format {{.DockerRootDir}}":
			return []byte("/var/lib/docker"), nil
		case len(args) >= 2 && args[0] == "container" && args[1] == "inspect":
			if args[len(args)-1] != containerName {
				return nil, fmt.Errorf("unexpected container: %s", joined)
			}
			return []byte(`[ {"Id":"owned-n8n","Config":{"Image":"` + ImageRef + `","Labels":{"com.vrooli.resource":"n8n","com.vrooli.sandbox-id":"` + testSandboxID + `","com.vrooli.runtime-id":"` + runtimeID + `","com.vrooli.object-kind":"container"}},"State":{"Running":true},"NetworkSettings":{"Ports":{"5678/tcp":[{"HostIp":"127.0.0.1","HostPort":"15678"}]},"Networks":{"` + networkName + `":{"Aliases":["` + n8nAlias(testSandboxID) + `"]}}}} ]`), nil
		case len(args) >= 2 && args[0] == "network" && args[1] == "inspect":
			return []byte(`[ {"Name":"` + networkName + `","Driver":"bridge","Internal":true,"Labels":{"com.vrooli.resource":"n8n","com.vrooli.sandbox-id":"` + testSandboxID + `","com.vrooli.runtime-id":"` + runtimeID + `","com.vrooli.object-kind":"network"},"Containers":{}} ]`), nil
		case strings.Contains(joined, readSyntheticOwnerIdentityProgram):
			return []byte(`{"sandboxId":"` + testSandboxID + `","runtimeId":"` + runtimeID + `","ownerId":"synthetic-owner-7"}`), nil
		default:
			return nil, fmt.Errorf("unexpected command: %s", joined)
		}
	}}
}

func TestImportSyntheticWorkflowUsesPinnedCLIAndNodeTmpfsStage(t *testing.T) {
	runner := ownedRuntimeRunner(t, runtimeIDFor(testSandboxID))
	baseCall := runner.call
	var importArgs []string
	runner.inputCall = func(_ context.Context, workflowBytes []byte, args ...string) ([]byte, error) {
		if strings.Join(args, "\x00") != strings.Join([]string{"exec", "--interactive", "--user", "node", "vrooli-n8n-5e33a6f0b1bf4f5d931595ba60d9e025", "node", "-e", stageWorkflowFileProgram, "/tmp/.vrooli-workflow-" + workflowIDFor(testSandboxID, runtimeIDFor(testSandboxID), uuid.MustParse(workflowOperationID)) + ".json"}, "\x00") {
			return nil, fmt.Errorf("unexpected input command: %s", strings.Join(args, " "))
		}
		var workflow map[string]json.RawMessage
		if err := json.Unmarshal(workflowBytes, &workflow); err != nil {
			return nil, err
		}
		var id string
		_ = json.Unmarshal(workflow["id"], &id)
		if len(id) == 0 || len(id) > 21 || id == "client-id-to-discard" || string(workflow["active"]) != "false" {
			return nil, fmt.Errorf("workflow ID/active state was not owner-sanitized")
		}
		if strings.Contains(string(workflowBytes), "client-id-to-discard") {
			return nil, fmt.Errorf("caller workflow ID was not removed")
		}
		if !strings.Contains(stageWorkflowFileProgram, "O_NOFOLLOW") || !strings.Contains(stageWorkflowFileProgram, "0o600") || strings.Contains(strings.Join(args, " "), "sh -c") {
			return nil, fmt.Errorf("workflow stage is not fixed, no-follow and private")
		}
		return nil, nil
	}
	runner.call = func(_ context.Context, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		if strings.Contains(joined, readSyntheticOwnerIdentityProgram) {
			return []byte(`{"sandboxId":"` + testSandboxID + `","runtimeId":"` + runtimeIDFor(testSandboxID) + `","ownerId":"synthetic-owner-7"}`), nil
		}
		if strings.Contains(joined, " n8n import:workflow ") {
			importArgs = append([]string(nil), args...)
			return []byte("Successfully imported 1 workflow."), nil
		}
		if strings.Contains(joined, " rm -f -- /tmp/.vrooli-workflow-") {
			return nil, nil
		}
		return baseCall(context.Background(), args...)
	}
	owner := &Owner{Runner: runner}
	operationID := uuid.MustParse(workflowOperationID)
	receipt, err := owner.ImportSyntheticWorkflow(context.Background(), testSandboxID, runtimeIDFor(testSandboxID), SyntheticWorkflowImport{OperationID: operationID, JSON: []byte(syntheticWorkflowJSON)})
	if err != nil {
		t.Fatal(err)
	}
	if receipt.Status != "imported-inactive" || receipt.WorkflowID != workflowIDFor(testSandboxID, runtimeIDFor(testSandboxID), operationID) || receipt.InputRetained {
		t.Fatalf("unexpected import receipt: %#v", receipt)
	}
	wantImport := []string{"exec", "--user", "node", "vrooli-n8n-5e33a6f0b1bf4f5d931595ba60d9e025", "n8n", "import:workflow", "--input=/tmp/.vrooli-workflow-" + receipt.WorkflowID + ".json", "--activeState=false", "--userId=synthetic-owner-7"}
	if strings.Join(importArgs, "\x00") != strings.Join(wantImport, "\x00") {
		t.Fatalf("import command = %#v, want %#v", importArgs, wantImport)
	}
	encodedReceipt, _ := json.Marshal(receipt)
	if strings.Contains(string(encodedReceipt), "synthetic-owner-7") {
		t.Fatal("internal owner identity leaked in workflow import receipt")
	}
	if len(runner.stdin) != 1 {
		t.Fatalf("workflow stdin count = %d, want 1", len(runner.stdin))
	}
}

func TestPrepareSyntheticWebhookAlwaysStaysInactiveAndKeepsItsRouteBoundToInput(t *testing.T) {
	const source = `{"name":"synthetic webhook","active":true,"nodes":[{"id":"source-node","name":"Webhook","type":"n8n-nodes-base.webhook","typeVersion":2.2,"position":[0,0],"parameters":{"httpMethod":"POST","path":"synthetic-event","responseMode":"onReceived","options":{}}}],"connections":{}}`
	const workflowID = "0123456789abcdefghij"
	prepared, credentials, err := prepareSyntheticWorkflow([]byte(source), workflowID, testSandboxID, runtimeIDFor(testSandboxID), "")
	if err != nil {
		t.Fatalf("prepare synthetic webhook: %v", err)
	}
	if len(credentials) != 0 {
		t.Fatalf("webhook with no credentials generated unexpected credential stand-ins: %d", len(credentials))
	}
	var workflow struct {
		ID     string `json:"id"`
		Active bool   `json:"active"`
		Nodes  []struct {
			Type       string `json:"type"`
			Parameters struct {
				Method string `json:"httpMethod"`
				Path   string `json:"path"`
			} `json:"parameters"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(prepared, &workflow); err != nil {
		t.Fatal(err)
	}
	if workflow.ID != workflowID || workflow.Active || len(workflow.Nodes) != 1 {
		t.Fatalf("webhook import was not owner-bound and inactive: %#v", workflow)
	}
	if workflow.Nodes[0].Type != "n8n-nodes-base.webhook" || workflow.Nodes[0].Parameters.Method != "POST" || workflow.Nodes[0].Parameters.Path != "synthetic-event" {
		t.Fatalf("webhook route/method did not remain attached to sanitized workflow: %#v", workflow.Nodes[0])
	}
}

func TestImportRejectsCredentialsBeforeDockerAndCleansPartialInput(t *testing.T) {
	credentialWorkflow := `{"name":"unsafe","nodes":[{"name":"node","type":"n8n-nodes-base.httpRequest","credentials":{"httpBasicAuth":{"id":"client-secret-id"}}}],"connections":{}}`
	runner := &fakeRunner{}
	owner := &Owner{Runner: runner}
	_, err := owner.ImportSyntheticWorkflow(context.Background(), testSandboxID, runtimeIDFor(testSandboxID), SyntheticWorkflowImport{OperationID: uuid.MustParse(workflowOperationID), JSON: []byte(credentialWorkflow)})
	if err == nil || len(runner.calls) != 0 {
		t.Fatalf("credential-bearing workflow should be refused before Docker calls, err=%v calls=%#v", err, runner.calls)
	}

	runner = ownedRuntimeRunner(t, runtimeIDFor(testSandboxID))
	baseCall := runner.call
	runner.inputCall = func(context.Context, []byte, ...string) ([]byte, error) { return nil, errors.New("stage interrupted") }
	runner.call = func(_ context.Context, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		if strings.Contains(joined, " rm -f -- /tmp/.vrooli-workflow-") {
			return nil, nil
		}
		return baseCall(context.Background(), args...)
	}
	owner = &Owner{Runner: runner}
	_, err = owner.ImportSyntheticWorkflow(context.Background(), testSandboxID, runtimeIDFor(testSandboxID), SyntheticWorkflowImport{OperationID: uuid.MustParse(workflowOperationID), JSON: []byte(syntheticWorkflowJSON)})
	if err == nil {
		t.Fatal("partial Docker copy unexpectedly succeeded")
	}
	for _, call := range runner.calls {
		if strings.Contains(strings.Join(call, " "), " n8n import:workflow ") {
			t.Fatalf("import ran after partial copy failed: %#v", runner.calls)
		}
	}
}

func TestPrepareSyntheticWorkflowAcceptsNativeExportMetadataSafely(t *testing.T) {
	const source = `{"name":"public export","nodeGroups":[{"name":"Display group","nodeIds":["node-1"]}],"nodes":[{"id":"node-1","name":"Manual Start","type":"n8n-nodes-base.manualTrigger","typeVersion":1,"position":[0,0],"parameters":{}}],"connections":{},"settings":{"executionOrder":"v1","binaryMode":"separate"}}`
	prepared, _, err := prepareSyntheticWorkflow([]byte(source), "0123456789abcdefghij", testSandboxID, runtimeIDFor(testSandboxID), "")
	if err != nil {
		t.Fatalf("prepare public n8n export: %v", err)
	}
	var workflow map[string]any
	if err := json.Unmarshal(prepared, &workflow); err != nil {
		t.Fatal(err)
	}
	if _, ok := workflow["nodeGroups"]; ok {
		t.Fatal("editor-only nodeGroups metadata was retained")
	}
	settings, ok := workflow["settings"].(map[string]any)
	if !ok || settings["binaryMode"] != "separate" {
		t.Fatalf("n8n-supported binaryMode was not preserved: %#v", workflow["settings"])
	}
	unsafe := strings.Replace(source, `"binaryMode":"separate"`, `"binaryMode":"external"`, 1)
	if _, _, err := prepareSyntheticWorkflow([]byte(unsafe), "0123456789abcdefghij", testSandboxID, runtimeIDFor(testSandboxID), ""); err == nil {
		t.Fatal("accepted an unsupported binary mode")
	}
}
