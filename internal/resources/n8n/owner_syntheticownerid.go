package n8n

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
)

func syntheticOwnerID(ctx context.Context, runner quietCommandRunner, containerName, sandboxID, runtimeID string) (string, error) {
	output, exceeded, err := runner.RunStdoutLimitQuiet(ctx, maxSyntheticOwnerIdentityBytes, "exec", "--user", "node", containerName, "node", "-e", readSyntheticOwnerIdentityProgram)
	if err != nil || exceeded || len(output) > maxSyntheticOwnerIdentityBytes {
		return "", errors.New("could not read bounded synthetic task owner identity")
	}
	if string(output) == "__missing__" {
		return "", errors.New("synthetic task owner identity is missing")
	}
	var identity struct {
		SandboxID string `json:"sandboxId"`
		RuntimeID string `json:"runtimeId"`
		OwnerID   string `json:"ownerId"`
	}
	if err := json.Unmarshal(output, &identity); err != nil || identity.SandboxID != sandboxID || identity.RuntimeID != runtimeID || !validSyntheticOwnerID(identity.OwnerID) {
		return "", errors.New("synthetic task owner identity is malformed or belongs to another task")
	}
	return identity.OwnerID, nil
}

func validSyntheticOwnerID(value string) bool {
	if len(value) < 1 || len(value) > 128 {
		return false
	}
	for _, char := range value {
		if !(char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' || char == '_' || char == '-') {
			return false
		}
	}
	return true
}

func (o *Owner) Status(ctx context.Context, sandboxID string) (Runtime, error) {
	canonical, err := normalizeSandboxID(sandboxID)
	if err != nil {
		return Runtime{}, err
	}
	if _, err := o.dockerRoot(ctx); err != nil {
		return Runtime{}, err
	}
	runtimeID := runtimeIDFor(canonical)
	containerName, networkName := objectNames(canonical)
	container, found, err := o.inspectContainer(ctx, containerName)
	if err != nil {
		return Runtime{}, err
	}
	if !found {
		if _, networkFound, err := o.inspectNetwork(ctx, networkName, canonical, runtimeID); err != nil {
			return Runtime{}, err
		} else if networkFound {
			return Runtime{SandboxID: canonical, RuntimeID: runtimeID, Status: "cleanup-required"}, nil
		}
		return Runtime{SandboxID: canonical, RuntimeID: runtimeID, Status: "stopped"}, nil
	}
	if err := verifyN8nLabels(container.Config.Labels, canonical, runtimeID, "container"); err != nil {
		return Runtime{}, err
	}
	result, err := o.runtimeFromContainer(ctx, canonical, runtimeID, container)
	if err != nil {
		return Runtime{}, err
	}
	if !container.State.Running {
		result.Status = "stopped"
		return result, nil
	}
	if err := o.probeRuntimeReady(ctx, containerName, result); err != nil {
		result.Status = "unhealthy"
		result.HealthError = err.Error()
		return result, nil
	}
	result.Status = "running"
	return result, nil
}

// ImportSyntheticWorkflow imports exactly one inactive workflow into a
// verified Sandbox-owned task runtime. The JSON is staged only into the
// runtime's bounded tmpfs and removed after the Server CLI consumes it.
func (o *Owner) ImportSyntheticWorkflow(ctx context.Context, sandboxID, runtimeID string, request SyntheticWorkflowImport) (WorkflowImportReceipt, error) {
	canonical, err := normalizeSandboxID(sandboxID)
	if err != nil {
		return WorkflowImportReceipt{}, err
	}
	if runtimeID != runtimeIDFor(canonical) {
		return WorkflowImportReceipt{}, ErrForeignObject
	}
	if request.OperationID == uuid.Nil {
		return WorkflowImportReceipt{}, fmt.Errorf("workflow import operation ID must be a nonzero UUID")
	}
	workflowID := workflowIDFor(canonical, runtimeID, request.OperationID)
	workflowJSON, credentials, err := prepareSyntheticWorkflow(request.JSON, workflowID, canonical, runtimeID, request.PostgresCompanionRuntimeID)
	if err != nil {
		return WorkflowImportReceipt{}, err
	}
	canonical, containerName, err := o.ownedRunningContainer(ctx, canonical, runtimeID)
	if err != nil {
		return WorkflowImportReceipt{}, err
	}
	for _, credential := range credentials {
		if credential.Type == "postgres" {
			if err := o.verifyAttachedSyntheticCompanion(ctx, canonical, request.PostgresCompanionRuntimeID); err != nil {
				return WorkflowImportReceipt{}, err
			}
			break
		}
	}
	runner, ok := o.runner().(quietCommandRunner)
	if !ok {
		return WorkflowImportReceipt{}, fmt.Errorf("runtime command runner cannot guarantee workflow output redaction")
	}
	ownerID, err := syntheticOwnerID(ctx, runner, containerName, canonical, runtimeID)
	if err != nil {
		return WorkflowImportReceipt{}, err
	}
	path := "/tmp/.vrooli-workflow-" + workflowID + ".json"
	receipt := WorkflowImportReceipt{SandboxID: canonical, RuntimeID: runtimeID, OperationID: request.OperationID.String(), WorkflowID: workflowID, Status: "importing", CredentialCount: len(credentials)}
	if len(credentials) > 0 {
		credentialPath := "/tmp/.vrooli-credentials-" + workflowID + ".json"
		credentialJSON, marshalErr := json.Marshal(credentials)
		if marshalErr != nil || len(credentialJSON) > maxSyntheticCredentialJSON {
			return WorkflowImportReceipt{}, fmt.Errorf("synthetic credentials exceed the bounded import format")
		}
		if _, err := stageWorkflowJSON(ctx, runner, containerName, credentialPath, credentialJSON); err != nil {
			cleanupErr := removeWorkflowInput(ctx, runner, containerName, credentialPath)
			receipt.Status = "credential-stage-failed"
			if cleanupErr != nil {
				receipt.Status, receipt.InputRetained = "import-failed-cleanup-required", true
			}
			return receipt, errors.Join(fmt.Errorf("stage synthetic credentials for workflow %s: %w", workflowID, err), cleanupErr)
		}
		credentialArgs := []string{"exec", "--user", "node", containerName, "n8n", "import:credentials", "--input=" + credentialPath}
		if ownerID != "" {
			credentialArgs = append(credentialArgs, "--userId="+ownerID)
		}
		credentialOutput, outputExceeded, err := runner.RunStdoutLimitQuiet(ctx, maxCredentialImportOutput, credentialArgs...)
		cleanupErr := removeWorkflowInput(ctx, runner, containerName, credentialPath)
		if err != nil || outputExceeded || !strings.Contains(string(credentialOutput), fmt.Sprintf("Successfully imported %d credential", len(credentials))) || strings.Contains(string(credentialOutput), "Skipped ") {
			receipt.Status = "credential-import-failed"
			if cleanupErr != nil {
				receipt.Status, receipt.InputRetained = "import-failed-cleanup-required", true
			}
			return receipt, errors.Join(fmt.Errorf("n8n did not confirm importing all synthetic credentials for workflow %s", workflowID), cleanupErr)
		}
		if cleanupErr != nil {
			receipt.Status, receipt.InputRetained = "credentials-imported-input-retained", true
			return receipt, fmt.Errorf("synthetic credentials imported but their tmpfs input could not be removed: %w", cleanupErr)
		}
	}
	if _, err := stageWorkflowJSON(ctx, runner, containerName, path, workflowJSON); err != nil {
		cleanupErr := removeWorkflowInput(ctx, runner, containerName, path)
		receipt.Status = "stage-failed"
		if cleanupErr != nil {
			receipt.Status, receipt.InputRetained = "import-failed-cleanup-required", true
		}
		return receipt, errors.Join(fmt.Errorf("stage synthetic workflow %s in task tmpfs: %w", workflowID, err), cleanupErr)
	}
	importArgs := []string{"exec", "--user", "node", containerName, "n8n", "import:workflow", "--input=" + path, "--activeState=false"}
	if ownerID != "" {
		importArgs = append(importArgs, "--userId="+ownerID)
	}
	var importStdout, importStderr []byte
	var outputExceeded bool
	var importErr error
	if diagnosticRunner, ok := o.runner().(quietDiagnosticCommandRunner); ok {
		importStdout, importStderr, outputExceeded, importErr = diagnosticRunner.RunStdoutStderrLimitQuiet(ctx, 32<<10, 8<<10, importArgs...)
	} else {
		_, importErr = runner.RunQuiet(ctx, importArgs...)
	}
	if importErr != nil || outputExceeded {
		cleanupErr := removeWorkflowInput(ctx, runner, containerName, path)
		receipt.Status = "import-failed"
		if cleanupErr != nil {
			receipt.Status, receipt.InputRetained = "import-failed-cleanup-required", true
		}
		failureClass, diagnosticSHA256 := classifySyntheticWorkflowImportFailure(importStdout, importStderr)
		if outputExceeded {
			failureClass = "import-diagnostic-exceeded"
		}
		receipt.FailureClass = failureClass
		receipt.FailureDiagnosticSHA256 = diagnosticSHA256
		receipt.FailureDiagnosticBytes = len(importStdout) + len(importStderr)
		return receipt, errors.Join(fmt.Errorf("import synthetic workflow through n8n Server CLI failed (failureClass=%s diagnosticSha256=%s)", failureClass, diagnosticSHA256), cleanupErr)
	}
	if err := removeWorkflowInput(ctx, runner, containerName, path); err != nil {
		receipt.Status, receipt.InputRetained = "imported-input-retained", true
		return receipt, fmt.Errorf("workflow %s imported but its tmpfs input could not be removed: %w", workflowID, err)
	}
	receipt.Status = "imported-inactive"
	return receipt, nil
}

func stageWorkflowJSON(ctx context.Context, runner quietCommandRunner, containerName, path string, content []byte) ([]byte, error) {
	if !strings.HasPrefix(path, "/tmp/.vrooli-") || strings.Contains(path, "..") || !strings.HasSuffix(path, ".json") {
		return nil, fmt.Errorf("invalid owner-generated tmpfs staging path")
	}
	return runner.RunInputQuiet(ctx, content, "exec", "--interactive", "--user", "node", containerName, "node", "-e", stageWorkflowFileProgram, path)
}

// ExecuteSyntheticWorkflow selects only the deterministic workflow ID issued
// for this Sandbox and operation key. It never accepts arbitrary n8n commands
// or workflow IDs, and applies a fixed five-minute execution deadline.
func (o *Owner) ExecuteSyntheticWorkflow(ctx context.Context, sandboxID, runtimeID string, operationID uuid.UUID) (WorkflowExecutionReceipt, error) {
	canonical, err := normalizeSandboxID(sandboxID)
	if err != nil {
		return WorkflowExecutionReceipt{}, err
	}
	if runtimeID != runtimeIDFor(canonical) {
		return WorkflowExecutionReceipt{}, ErrForeignObject
	}
	if operationID == uuid.Nil {
		return WorkflowExecutionReceipt{}, fmt.Errorf("workflow execution operation ID must be a nonzero UUID")
	}
	canonical, containerName, err := o.ownedRunningContainer(ctx, canonical, runtimeID)
	if err != nil {
		return WorkflowExecutionReceipt{}, err
	}
	runner, ok := o.runner().(quietCommandRunner)
	if !ok {
		return WorkflowExecutionReceipt{}, fmt.Errorf("runtime command runner cannot guarantee workflow output redaction")
	}
	workflowID := workflowIDFor(canonical, runtimeID, operationID)
	runCtx, cancel := context.WithTimeout(ctx, syntheticWorkflowRunTTL)
	defer cancel()
	receipt := WorkflowExecutionReceipt{SandboxID: canonical, RuntimeID: runtimeID, OperationID: operationID.String(), WorkflowID: workflowID, Status: "failed"}
	var output []byte
	var failureOutput []byte
	var failureStderr []byte
	var outputExceeded bool
	var runErr error
	if diagnosticRunner, ok := runner.(quietDiagnosticCommandRunner); ok {
		var stderr []byte
		output, stderr, outputExceeded, runErr = diagnosticRunner.RunStdoutStderrLimitQuiet(runCtx, maxWorkflowExecutionOut, 8192, "exec", "--user", "node", containerName, "n8n", "execute", "--id", workflowID, "--rawOutput")
		failureStderr = stderr
		failureOutput = append(stderr, output...)
	} else {
		output, outputExceeded, runErr = runner.RunStdoutLimitQuiet(runCtx, maxWorkflowExecutionOut, "exec", "--user", "node", containerName, "n8n", "execute", "--id", workflowID, "--rawOutput")
		failureOutput = output
	}
	if runErr != nil {
		// n8n's CLI exits nonzero for a workflow whose nodes failed. When it
		// still returned its bounded raw-output envelope, retain only aggregate
		// execution evidence so a controlled fault can be recorded and repaired.
		if recordNonzeroExecutionOutput(&receipt, output) || len(failureStderr) > 0 && recordNonzeroExecutionOutput(&receipt, failureStderr) {
			return receipt, nil
		}
		receipt.FailureClass = classifyWorkflowExecutionFailure(failureOutput)
		if len(failureOutput) > 0 {
			receipt.FailureDiagnosticSHA256 = fmt.Sprintf("%x", sha256.Sum256(failureOutput))
			receipt.FailureDiagnosticBytes = len(failureOutput)
		}
		return receipt, fmt.Errorf("synthetic workflow execution failed")
	}
	if outputExceeded || len(output) > maxWorkflowExecutionOut {
		return receipt, fmt.Errorf("synthetic workflow %s output exceeded %d bytes", workflowID, maxWorkflowExecutionOut)
	}
	evidence, err := summarizeWorkflowExecution(output)
	if err != nil {
		receipt.FailureClass = "execution-result-shape-unsupported"
		receipt.FailureDiagnosticSHA256 = fmt.Sprintf("%x", sha256.Sum256(output))
		receipt.FailureDiagnosticBytes = len(output)
		receipt.FailureResultShape = workflowExecutionResultShape(output)
		return receipt, fmt.Errorf("synthetic workflow %s returned an unsupported result shape", workflowID)
	}
	receipt.Status = "completed"
	if evidence.FailedNodeExecutionCount > 0 {
		receipt.Status = "completed-with-node-errors"
		receipt.FailureClass = "workflow-run-error"
	}
	receipt.Evidence = evidence
	return receipt, nil
}

// workflowExecutionResultShape emits only a bounded schema category. It never
// returns JSON keys, node names, error text, or workflow output values.
func workflowExecutionResultShape(output []byte) string {
	if extracted := extractWorkflowExecutionJSON(output); len(extracted) > 0 && !bytes.Equal(extracted, output) {
		return "json-envelope-after-cli-prefix"
	} else if len(extracted) > 0 {
		output = extracted
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(output, &root); err != nil {
		return "invalid-json"
	}
	if root == nil {
		return "json-root-not-object"
	}
	var data map[string]json.RawMessage
	if raw, ok := root["data"]; !ok {
		return "data-missing"
	} else if json.Unmarshal(raw, &data) != nil || data == nil {
		return "data-not-object"
	}
	var resultData map[string]json.RawMessage
	if raw, ok := data["resultData"]; !ok {
		return "result-data-missing"
	} else if json.Unmarshal(raw, &resultData) != nil || resultData == nil {
		return "result-data-not-object"
	}
	raw, hasRunData := resultData["runData"]
	if !hasRunData {
		return "run-data-missing"
	}
	var runData map[string]json.RawMessage
	if json.Unmarshal(raw, &runData) != nil || runData == nil {
		return "run-data-not-object"
	}
	return "run-data-object"
}

func summarizeWorkflowExecution(output []byte) (WorkflowExecutionEvidence, error) {
	if len(output) == 0 {
		return WorkflowExecutionEvidence{}, errors.New("invalid execution JSON")
	}
	output = extractWorkflowExecutionJSON(output)
	if len(output) == 0 {
		return WorkflowExecutionEvidence{}, errors.New("invalid execution JSON")
	}
	var envelope struct {
		Data struct {
			ResultData struct {
				Error   json.RawMessage `json:"error"`
				RunData map[string][]struct {
					Error           json.RawMessage                `json:"error"`
					ExecutionStatus string                         `json:"executionStatus"`
					Data            map[string][][]json.RawMessage `json:"data"`
				} `json:"runData"`
			} `json:"resultData"`
		} `json:"data"`
	}
	if err := json.Unmarshal(output, &envelope); err != nil {
		return WorkflowExecutionEvidence{}, errors.New("missing n8n runData")
	}
	evidence := WorkflowExecutionEvidence{OutputSHA256: fmt.Sprintf("%x", sha256.Sum256(output)), OutputBytes: len(output), NodeCount: len(envelope.Data.ResultData.RunData)}
	for _, executions := range envelope.Data.ResultData.RunData {
		nodeItems := 0
		for _, execution := range executions {
			evidence.ExecutionCount++
			if len(execution.Error) > 0 && string(execution.Error) != "null" || execution.ExecutionStatus == "error" || execution.ExecutionStatus == "crashed" {
				evidence.FailedNodeExecutionCount++
			}
			for _, outputPorts := range execution.Data {
				for _, outputItems := range outputPorts {
					evidence.ItemCount += len(outputItems)
					nodeItems += len(outputItems)
				}
			}
		}
		evidence.NodeOutputItemCounts = append(evidence.NodeOutputItemCounts, nodeItems)
	}
	sort.Ints(evidence.NodeOutputItemCounts)
	workflowFailed := len(envelope.Data.ResultData.Error) > 0 && string(envelope.Data.ResultData.Error) != "null"
	if envelope.Data.ResultData.RunData == nil && !workflowFailed {
		return WorkflowExecutionEvidence{}, errors.New("missing n8n runData")
	}
	if workflowFailed && evidence.FailedNodeExecutionCount == 0 {
		// A workflow-level failure can occur before n8n records a node envelope.
		// Preserve the failure as one aggregate execution without exposing the
		// engine's error, node name, or partial output.
		evidence.ExecutionCount++
		evidence.FailedNodeExecutionCount++
	}
	return evidence, nil
}

// extractWorkflowExecutionJSON accepts raw JSON or one complete JSON object
// preceded by CLI log text. It rejects trailing bytes and does not expose or
// retain the surrounding log text. The summarizer still validates the n8n
// execution envelope before issuing evidence.
func extractWorkflowExecutionJSON(output []byte) []byte {
	if json.Valid(output) {
		return output
	}
	for offset, b := range output {
		if b != '{' {
			continue
		}
		candidate := output[offset:]
		decoder := json.NewDecoder(bytes.NewReader(candidate))
		var value json.RawMessage
		if decoder.Decode(&value) != nil || len(value) == 0 || !json.Valid(value) {
			continue
		}
		if len(bytes.TrimSpace(candidate[decoder.InputOffset():])) != 0 {
			continue
		}
		return value
	}
	return nil
}

func classifyWorkflowExecutionFailure(stderr []byte) string {
	if payload := extractWorkflowExecutionJSON(stderr); len(payload) > 0 {
		if class := classifyWorkflowJSONFailure(payload); class != "engine-execution-error" {
			return class
		}
	}
	message := strings.ToLower(string(stderr))
	switch {
	case len(message) == 0:
		return "engine-exit-no-diagnostic"
	case strings.Contains(message, "could not find workflow"), strings.Contains(message, "workflow not found"), strings.Contains(message, "no workflow with id"), strings.Contains(message, "workflow with the id") && strings.Contains(message, "does not exist"), strings.Contains(message, "workflow with id") && strings.Contains(message, "does not exist"):
		return "workflow-not-found"
	case strings.Contains(message, "user management is not initialized"):
		return "user-management-uninitialized"
	case strings.Contains(message, "instance owner") && strings.Contains(message, "not found"), strings.Contains(message, "owner") && strings.Contains(message, "not found"):
		return "instance-owner-not-found"
	case strings.Contains(message, "user") && strings.Contains(message, "not found"):
		return "owner-user-not-found"
	case strings.Contains(message, "no owner"):
		return "instance-owner-missing"
	case strings.Contains(message, "instance owner"):
		return "instance-owner-initialization-error"
	case strings.Contains(message, "database") && (strings.Contains(message, "connect") || strings.Contains(message, "locked")):
		return "database-unavailable"
	case strings.Contains(message, "not authorized"), strings.Contains(message, "unauthorized"):
		return "execution-permission-denied"
	case strings.Contains(message, "eaddrinuse"), strings.Contains(message, "address already in use"):
		return "task-runner-broker-port-conflict"
	case strings.Contains(message, "project") && (strings.Contains(message, "not found") || strings.Contains(message, "not assigned") || strings.Contains(message, "not accessible")):
		return "workflow-project-unavailable"
	case strings.Contains(message, "unknown command"), strings.Contains(message, "command not found"):
		return "cli-command-unavailable"
	case strings.Contains(message, "cannot find module"), strings.Contains(message, "module not found"):
		return "runtime-dependency-missing"
	case strings.Contains(message, "workflow is inactive"), strings.Contains(message, "workflow is not active"):
		return "workflow-state-invalid"
	case strings.Contains(message, "workflow did not return any data"):
		return "workflow-returned-no-data"
	case strings.Contains(message, "trigger") && (strings.Contains(message, "not found") || strings.Contains(message, "no trigger") || strings.Contains(message, "cannot start")):
		return "workflow-start-node-unavailable"
	case strings.Contains(message, "workflow") && strings.Contains(message, "invalid"):
		return "workflow-invalid"
	case strings.Contains(message, "unknown node"), strings.Contains(message, "node type") && strings.Contains(message, "not found"):
		return "node-type-unavailable"
	case strings.Contains(message, "timeout"), strings.Contains(message, "timed out"):
		return "execution-timeout"
	default:
		return classifyWorkflowJSONFailure(stderr)
	}
}
