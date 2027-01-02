package n8n

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

func classifyWorkflowJSONFailure(diagnostic []byte) string {
	var envelope struct {
		Data struct {
			ResultData struct {
				Error json.RawMessage `json:"error"`
			} `json:"resultData"`
		} `json:"data"`
	}
	if err := json.Unmarshal(diagnostic, &envelope); err != nil || len(envelope.Data.ResultData.Error) == 0 || string(envelope.Data.ResultData.Error) == "null" {
		return "engine-execution-error"
	}
	var errorType struct {
		Name string `json:"name"`
		Type string `json:"type"`
	}
	if err := json.Unmarshal(envelope.Data.ResultData.Error, &errorType); err != nil {
		return "workflow-run-error"
	}
	switch strings.ToLower(strings.TrimSpace(errorType.Name + " " + errorType.Type)) {
	case "nodeoperationerror", "nodeoperationerror nodeoperationerror":
		return "node-operation-error"
	case "nodeapierror", "nodeapierror nodeapierror":
		return "node-api-error"
	case "workflowerror", "workflowerror workflowerror":
		return "workflow-run-error"
	case "usererror", "usererror usererror":
		return "workflow-user-error"
	default:
		return "workflow-run-error"
	}
}

func classifySyntheticWorkflowImportFailure(stdout, stderr []byte) (failureClass, diagnosticSHA256 string) {
	diagnostic := append(append([]byte(nil), stderr...), stdout...)
	if len(diagnostic) == 0 {
		return "server-cli-import-error", ""
	}
	lower := strings.ToLower(string(diagnostic))
	switch {
	case strings.Contains(lower, "no node type found"), strings.Contains(lower, "unknown node type"), strings.Contains(lower, "node type is not known"):
		failureClass = "node-type-unavailable"
	case strings.Contains(lower, "invalid workflow"), strings.Contains(lower, "workflow is invalid"), strings.Contains(lower, "workflow validation"):
		failureClass = "workflow-invalid"
	case strings.Contains(lower, "credential"):
		failureClass = "workflow-credential-invalid"
	case strings.Contains(lower, "database"), strings.Contains(lower, "sqlite"), strings.Contains(lower, "postgres"):
		failureClass = "database-unavailable"
	default:
		failureClass = "server-cli-import-error"
	}
	return failureClass, fmt.Sprintf("%x", sha256.Sum256(diagnostic))
}

func recordNonzeroExecutionOutput(receipt *WorkflowExecutionReceipt, output []byte) bool {
	evidence, err := summarizeWorkflowExecution(output)
	if err != nil {
		return false
	}
	receipt.Evidence = evidence
	if evidence.FailedNodeExecutionCount == 0 {
		receipt.FailureClass = "engine-exit-with-result"
		return false
	}
	receipt.Status = "completed-with-node-errors"
	receipt.FailureClass = "node-execution-error"
	return true
}

func (o *Owner) ownedRunningContainer(ctx context.Context, sandboxID, runtimeID string) (canonical, containerName string, err error) {
	canonical, err = normalizeSandboxID(sandboxID)
	if err != nil {
		return "", "", err
	}
	if runtimeID != runtimeIDFor(canonical) {
		return "", "", ErrForeignObject
	}
	if o.image() != ImageRef {
		return "", "", fmt.Errorf("workflow operations require the exact pinned n8n image")
	}
	if _, err = o.dockerRoot(ctx); err != nil {
		return "", "", err
	}
	containerName, _ = objectNames(canonical)
	container, found, inspectErr := o.inspectContainer(ctx, containerName)
	if inspectErr != nil {
		return "", "", inspectErr
	}
	if !found || !container.State.Running {
		return "", "", fmt.Errorf("n8n task runtime is not running")
	}
	if err = verifyN8nLabels(container.Config.Labels, canonical, runtimeID, "container"); err != nil {
		return "", "", err
	}
	if container.Config.Image != ImageRef {
		return "", "", fmt.Errorf("n8n task runtime does not use the exact pinned image")
	}
	if _, err = o.runtimeFromContainer(ctx, canonical, runtimeID, container); err != nil {
		return "", "", err
	}
	_, networkName := objectNames(canonical)
	if _, found, err = o.inspectNetwork(ctx, networkName, canonical, runtimeID); err != nil {
		return "", "", err
	} else if !found {
		return "", "", fmt.Errorf("n8n task runtime network is missing")
	}
	return canonical, containerName, nil
}

func (o *Owner) verifyAttachedSyntheticCompanion(ctx context.Context, sandboxID, companionRuntimeID string) error {
	if !companionRuntimePattern.MatchString(companionRuntimeID) {
		return fmt.Errorf("Postgres synthetic credentials require a valid attached companion runtime ID")
	}
	containerID, labels, err := o.findCompanion(ctx, sandboxID, companionRuntimeID)
	if err != nil {
		return fmt.Errorf("Postgres synthetic credentials require an owned companion: %w", err)
	}
	if labels[labelSandboxDecl] != "true" {
		return ErrCompanionDenied
	}
	container, err := o.inspectContainerByID(ctx, containerID)
	if err != nil {
		return err
	}
	_, networkName := objectNames(sandboxID)
	if !slices.Contains(container.NetworkSettings.Networks[networkName].Aliases, companionAlias(sandboxID, companionRuntimeID)) {
		return fmt.Errorf("Postgres synthetic credential companion is not attached to the task network")
	}
	for attachedNetwork := range container.NetworkSettings.Networks {
		if attachedNetwork != networkName && attachedNetwork != "none" {
			return fmt.Errorf("%w: Postgres synthetic credential companion has egress-capable network %q", ErrCompanionDenied, attachedNetwork)
		}
	}
	return nil
}

func removeWorkflowInput(ctx context.Context, runner quietCommandRunner, containerName, path string) error {
	_ = ctx // Cleanup remains bounded and runs even if the caller canceled its request.
	cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := runner.RunQuiet(cleanupCtx, "exec", "--user", "node", containerName, "rm", "-f", "--", path); err != nil && !isNotFound(err) {
		return fmt.Errorf("remove staged synthetic workflow from task tmpfs: %w", err)
	}
	return nil
}

func workflowIDFor(sandboxID, runtimeID string, operationID uuid.UUID) string {
	digest := sha256.Sum256([]byte("vrooli-n8n-workflow-v1\x00" + sandboxID + "\x00" + runtimeID + "\x00" + operationID.String()))
	return hex.EncodeToString(digest[:10])
}

type syntheticCredentialRecord struct {
	ID   string         `json:"id"`
	Name string         `json:"name"`
	Type string         `json:"type"`
	Data map[string]any `json:"data"`
}

func prepareSyntheticWorkflow(input []byte, workflowID, sandboxID, runtimeID, postgresCompanionRuntimeID string) ([]byte, []syntheticCredentialRecord, error) {
	if len(input) == 0 || len(input) > maxSyntheticWorkflowJSON {
		return nil, nil, fmt.Errorf("synthetic workflow JSON must contain 1..%d bytes", maxSyntheticWorkflowJSON)
	}
	var workflow map[string]any
	if err := json.Unmarshal(input, &workflow); err != nil || workflow == nil {
		return nil, nil, fmt.Errorf("synthetic workflow must be one JSON object")
	}
	// Node groups are editor layout metadata and do not affect execution. Accept
	// the field for public n8n exports, reject secret-shaped values, then strip it.
	if nodeGroups, exists := workflow["nodeGroups"]; exists {
		if err := rejectSensitiveWorkflowFields(map[string]any{"nodeGroups": nodeGroups}); err != nil {
			return nil, nil, err
		}
		delete(workflow, "nodeGroups")
	}
	allowed := map[string]bool{"name": true, "nodes": true, "connections": true, "settings": true, "id": true, "active": true, "versionId": true, "versionCounter": true, "triggerCount": true, "createdAt": true, "updatedAt": true, "tags": true, "meta": true}
	for key := range workflow {
		if !allowed[key] {
			return nil, nil, fmt.Errorf("synthetic workflow contains unsupported or client-state field %q", key)
		}
	}
	var name string
	var ok bool
	name, ok = workflow["name"].(string)
	if !ok || strings.TrimSpace(name) == "" || len(name) > 128 {
		return nil, nil, fmt.Errorf("synthetic workflow name must contain 1..128 characters")
	}
	nodes, ok := workflow["nodes"].([]any)
	if !ok || len(nodes) == 0 {
		return nil, nil, fmt.Errorf("synthetic workflow must contain at least one node")
	}
	credentials := map[string]syntheticCredentialRecord{}
	for _, value := range nodes {
		nodeObject, ok := value.(map[string]any)
		if !ok || nodeObject == nil {
			return nil, nil, fmt.Errorf("synthetic workflow nodes must be JSON objects")
		}
		if rawReferences, hasReferences := nodeObject["credentials"]; hasReferences {
			references, ok := rawReferences.(map[string]any)
			if !ok {
				return nil, nil, fmt.Errorf("workflow credential references must be objects")
			}
			syntheticReferences := map[string]any{}
			for credentialType, rawReference := range references {
				reference, ok := rawReference.(map[string]any)
				if !ok || len(reference) == 0 || len(reference) > 2 {
					return nil, nil, fmt.Errorf("workflow credential reference has unsupported fields")
				}
				for key := range reference {
					if key != "id" && key != "name" {
						return nil, nil, fmt.Errorf("workflow credential reference contains unsupported field %q", key)
					}
				}
				sourceID, _ := reference["id"].(string)
				sourceName, _ := reference["name"].(string)
				if (sourceID == "" && sourceName == "") || len(sourceID) > 256 || len(sourceName) > 128 {
					return nil, nil, fmt.Errorf("workflow credential reference needs a bounded source id or name")
				}
				profile, supported := syntheticCredentialProfile(credentialType)
				if !supported {
					return nil, nil, fmt.Errorf("workflow credential type %q has no synthetic profile", credentialType)
				}
				credentialID := syntheticCredentialID(sandboxID, runtimeID, credentialType, sourceID, sourceName)
				credentialName := "Vrooli synthetic " + credentialType + " " + credentialID[:8]
				data, err := profile(sandboxID, postgresCompanionRuntimeID)
				if err != nil {
					return nil, nil, err
				}
				credentials[credentialID] = syntheticCredentialRecord{ID: credentialID, Name: credentialName, Type: credentialType, Data: data}
				syntheticReferences[credentialType] = map[string]any{"id": credentialID, "name": credentialName}
			}
			nodeObject["credentials"] = syntheticReferences
		}
		if parameters, ok := nodeObject["parameters"].(map[string]any); ok {
			if rawType, found := parameters["nodeCredentialType"]; found {
				credentialType, ok := rawType.(string)
				if !ok {
					return nil, nil, fmt.Errorf("nodeCredentialType must be an allowlisted credential type string")
				}
				profile, supported := syntheticCredentialProfile(credentialType)
				if !supported {
					return nil, nil, fmt.Errorf("nodeCredentialType %q has no synthetic profile", credentialType)
				}
				refs, _ := nodeObject["credentials"].(map[string]any)
				if refs == nil {
					refs = map[string]any{}
					nodeObject["credentials"] = refs
				}
				if _, exists := refs[credentialType]; !exists {
					credentialID := syntheticCredentialID(sandboxID, runtimeID, credentialType, "node-type:"+credentialType, "")
					credentialName := "Vrooli synthetic " + credentialType + " " + credentialID[:8]
					data, err := profile(sandboxID, postgresCompanionRuntimeID)
					if err != nil {
						return nil, nil, err
					}
					credentials[credentialID] = syntheticCredentialRecord{ID: credentialID, Name: credentialName, Type: credentialType, Data: data}
					refs[credentialType] = map[string]any{"id": credentialID, "name": credentialName}
				}
				delete(parameters, "nodeCredentialType")
				if err := rejectSensitiveWorkflowFields(map[string]any{"parameters": parameters}); err != nil {
					return nil, nil, err
				}
				parameters["nodeCredentialType"] = credentialType
			}
		}
		if nodeType, ok := nodeObject["type"].(string); ok {
			parameters, _ := nodeObject["parameters"].(map[string]any)
			if requiredType := syntheticCredentialTypeForNode(nodeType, parameters); requiredType != "" {
				refs, _ := nodeObject["credentials"].(map[string]any)
				if refs == nil {
					refs = map[string]any{}
					nodeObject["credentials"] = refs
				}
				if _, exists := refs[requiredType]; !exists {
					profile, supported := syntheticCredentialProfile(requiredType)
					if !supported {
						return nil, nil, fmt.Errorf("pinned node credential type %q has no synthetic profile", requiredType)
					}
					credentialID := syntheticCredentialID(sandboxID, runtimeID, requiredType, "node-type:"+nodeType, "")
					credentialName := "Vrooli synthetic " + requiredType + " " + credentialID[:8]
					data, err := profile(sandboxID, postgresCompanionRuntimeID)
					if err != nil {
						return nil, nil, err
					}
					credentials[credentialID] = syntheticCredentialRecord{ID: credentialID, Name: credentialName, Type: requiredType, Data: data}
					refs[requiredType] = map[string]any{"id": credentialID, "name": credentialName}
				}
			}
		}
		for key, child := range nodeObject {
			if key == "credentials" {
				continue
			}
			if key == "parameters" {
				parameters, isObject := child.(map[string]any)
				if _, hasType := parameters["nodeCredentialType"]; isObject && hasType {
					continue
				}
			}
			if err := rejectSensitiveWorkflowFields(map[string]any{key: child}); err != nil {
				return nil, nil, err
			}
		}
	}
	if connections, ok := workflow["connections"].(map[string]any); !ok || connections == nil {
		return nil, nil, fmt.Errorf("synthetic workflow connections must be a JSON object")
	}
	if rawSettings, exists := workflow["settings"]; exists {
		settings, ok := rawSettings.(map[string]any)
		if !ok || settings == nil {
			return nil, nil, fmt.Errorf("synthetic workflow settings must be a JSON object")
		}
		if err := rejectSensitiveWorkflowFields(settings); err != nil {
			return nil, nil, err
		}
		allowedSettings := map[string]bool{"executionOrder": true, "timezone": true, "binaryMode": true, "saveDataErrorExecution": true, "saveDataSuccessExecution": true, "saveManualExecutions": true, "saveExecutionProgress": true, "executionTimeout": true, "callerPolicy": true, "availableInMCP": true}
		for key := range settings {
			if !allowedSettings[key] {
				return nil, nil, fmt.Errorf("synthetic workflow contains unsupported settings field %q", key)
			}
		}
		if binaryMode, exists := settings["binaryMode"]; exists {
			if binaryMode != "separate" && binaryMode != "combined" {
				return nil, nil, fmt.Errorf("synthetic workflow binaryMode must be separate or combined")
			}
		}
	}
	// Caller credential references now point only to owner-issued stand-ins.
	// Imported IDs/state are stripped so this workflow cannot overwrite another
	// entity or activate a trigger when the server CLI imports it.
	workflow["id"] = workflowID
	workflow["active"] = false
	delete(workflow, "versionId")
	delete(workflow, "versionCounter")
	delete(workflow, "triggerCount")
	delete(workflow, "createdAt")
	delete(workflow, "updatedAt")
	delete(workflow, "tags")
	delete(workflow, "meta")
	workflowJSON, err := json.Marshal(workflow)
	if err != nil {
		return nil, nil, err
	}
	credentialRecords := make([]syntheticCredentialRecord, 0, len(credentials))
	for _, record := range credentials {
		credentialRecords = append(credentialRecords, record)
	}
	return workflowJSON, credentialRecords, nil
}

type syntheticCredentialFactory func(sandboxID, companionRuntimeID string) (map[string]any, error)

func syntheticCredentialProfile(credentialType string) (syntheticCredentialFactory, bool) {
	const inertSyntheticValue = "vrooli-synthetic-no-egress"
	switch credentialType {
	case "gmailOAuth2":
		return func(string, string) (map[string]any, error) {
			return syntheticGoogleOAuthProfile(inertSyntheticValue, "https://www.googleapis.com/auth/gmail.modify https://www.googleapis.com/auth/gmail.send"), nil
		}, true
	case "googleSheetsOAuth2Api", "googleSheetsTriggerOAuth2Api":
		return func(string, string) (map[string]any, error) {
			return syntheticGoogleOAuthProfile(inertSyntheticValue, "https://www.googleapis.com/auth/drive.file https://www.googleapis.com/auth/spreadsheets https://www.googleapis.com/auth/drive.metadata"), nil
		}, true
	case "gitlabApi":
		return func(string, string) (map[string]any, error) {
			return map[string]any{"server": "https://gitlab.invalid", "accessToken": inertSyntheticValue}, nil
		}, true
	case "gitlabOAuth2Api":
		return func(string, string) (map[string]any, error) {
			return syntheticGenericOAuthProfile(inertSyntheticValue, "https://gitlab.invalid/oauth/authorize", "https://gitlab.invalid/oauth/token", "api"), nil
		}, true
	case "n8nApi":
		return func(string, string) (map[string]any, error) {
			return map[string]any{"apiKey": inertSyntheticValue, "baseUrl": "https://n8n.invalid/api/v1"}, nil
		}, true
	case "slackApi":
		return func(string, string) (map[string]any, error) {
			return map[string]any{"accessToken": inertSyntheticValue, "signatureSecret": inertSyntheticValue, "url": "https://slack.invalid"}, nil
		}, true
	case "telegramApi":
		return func(string, string) (map[string]any, error) {
			return map[string]any{"accessToken": inertSyntheticValue, "baseUrl": "https://telegram.invalid"}, nil
		}, true
	case "discordWebhookApi":
		return func(string, string) (map[string]any, error) {
			return map[string]any{"webhookUri": "https://discord.invalid/api/webhooks/vrooli/synthetic"}, nil
		}, true
	case "githubApi":
		return func(string, string) (map[string]any, error) {
			return map[string]any{"server": "https://api.github.com", "user": "synthetic", "accessToken": inertSyntheticValue}, nil
		}, true
	case "notionApi":
		return func(string, string) (map[string]any, error) {
			return map[string]any{"apiKey": inertSyntheticValue}, nil
		}, true
	case "supabaseApi":
		return func(string, string) (map[string]any, error) {
			return map[string]any{"host": "https://supabase.invalid", "serviceRole": inertSyntheticValue}, nil
		}, true
	case "wooCommerceApi":
		return func(string, string) (map[string]any, error) {
			return map[string]any{"url": "https://woocommerce.invalid", "consumerKey": inertSyntheticValue, "consumerSecret": inertSyntheticValue, "includeCredentialsInQuery": false}, nil
		}, true
	case "openAiApi":
		return func(string, string) (map[string]any, error) {
			return map[string]any{"apiKey": inertSyntheticValue, "organizationId": "", "url": "https://openai.invalid/v1", "header": false}, nil
		}, true
	case "pineconeApi":
		return func(string, string) (map[string]any, error) {
			return map[string]any{"apiKey": inertSyntheticValue}, nil
		}, true
	case "httpHeaderAuth":
		return func(string, string) (map[string]any, error) {
			return map[string]any{"name": "X-Vrooli-Synthetic", "value": inertSyntheticValue}, nil
		}, true
	case "postgres":
		return func(sandboxID, companionRuntimeID string) (map[string]any, error) {
			if !companionRuntimePattern.MatchString(companionRuntimeID) {
				return nil, fmt.Errorf("Postgres synthetic credentials require a declared companion runtime ID")
			}
			return map[string]any{
				"host": companionAlias(sandboxID, companionRuntimeID), "database": SyntheticPostgresDB,
				"user": "synthetic", "password": "vrooli-workflow-rehearsal-only", "port": 5432,
				"maxConnections": 2, "allowUnauthorizedCerts": false, "ssl": "disable",
			}, nil
		}, true
	default:
		return nil, false
	}
}
