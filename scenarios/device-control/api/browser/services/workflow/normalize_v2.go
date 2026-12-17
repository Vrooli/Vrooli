// Package workflow owns schema-native normalization for V2 workflow ingress.
package workflow

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"

	"github.com/vrooli/api-core/jsonvalue"
	"github.com/vrooli/api-core/workflows"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	contractvalues "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
)

// NormalizeExecuteAdhocRequest applies V2 schema-native short-form
// normalization to raw JSON bytes for the ExecuteAdhocRequest endpoint.
//
// Transformations:
//   - JsonValue wrapping for initial_params, initial_store, env
//   - executionViewport (camelCase) → viewport_width/viewport_height
//   - Removes unsupported UI settings (defaultStepTimeoutMs)
//   - Unknown parameter fields are moved to initial_params
//
// Removed transformations:
//   - execution_params → parameters: Removed 2024-12 after confirming no clients
//     use this field. All known callers (test-genie, UI) use "parameters" directly.
func NormalizeExecuteAdhocRequest(body []byte) ([]byte, error) {
	if len(body) == 0 {
		return []byte("{}"), nil
	}

	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		// If it doesn't unmarshal, return as-is and let proto unmarshal handle the error
		return body, nil
	}

	// 1. Normalize execution parameters (move unknown fields to initial_params)
	if params, ok := raw["parameters"].(map[string]any); ok && params != nil {
		normalizeExecutionParameterAliases(params)
		NormalizeExecutionParameters(params)
		jsonvalue.WrapMaps(params, "initial_params", "initialParams", "initial_store", "initialStore", "env")
	}

	// 2. Normalize workflow definition fields for proto compatibility
	flow, snake := raw["flow_definition"]
	if camel, present := raw["flowDefinition"]; present {
		if snake {
			return nil, fmt.Errorf("execution request must contain exactly one flow definition")
		}
		flow = camel
	}
	if flowDef, ok := flow.(map[string]any); ok && flowDef != nil {
		if err := RejectLegacyWorkflowNodes(flowDef); err != nil {
			return nil, err
		}
		NormalizeWorkflowDefinitionV2(flowDef)
	}

	return json.Marshal(raw)
}

// executionParameterFieldNames is derived from the canonical descriptor so
// normalization cannot silently drift behind ExecutionParameters additions.
// Both proto field names and ProtoJSON names are accepted at ingress.
var executionParameterFieldNames = func() map[string]string {
	fields := (&basexecution.ExecutionParameters{}).ProtoReflect().Descriptor().Fields()
	names := make(map[string]string, fields.Len()*2)
	for i := 0; i < fields.Len(); i++ {
		field := fields.Get(i)
		jsonName := field.JSONName()
		names[string(field.Name())] = jsonName
		names[jsonName] = jsonName
	}
	return names
}()

// normalizeExecutionParameterAliases resolves snake_case/proto-JSON aliases
// before the JsonValue wrappers are rebuilt. If both spellings are supplied,
// the ProtoJSON JSON-name spelling wins.
func normalizeExecutionParameterAliases(params map[string]any) {
	for name, jsonName := range executionParameterFieldNames {
		if name == jsonName {
			continue
		}
		value, exists := params[name]
		if !exists {
			continue
		}
		if _, alreadyPresent := params[jsonName]; !alreadyPresent {
			params[jsonName] = value
		}
		delete(params, name)
	}
}

// NormalizeExecutionParameters moves unknown fields in params to initial_params.
// This allows users to pass custom workflow parameters directly in params
// without needing to nest them in initial_params.
//
// Example:
//
//	Input:  {"username": "test", "initial_params": {"existing": "value"}}
//	Output: {"initial_params": {"existing": "value", "username": "test"}}
func NormalizeExecutionParameters(params map[string]any) {
	if params == nil {
		return
	}

	// Find unknown fields
	unknownFields := make(map[string]any)
	for key, value := range params {
		if _, known := executionParameterFieldNames[key]; !known {
			unknownFields[key] = value
		}
	}

	// If no unknown fields, return as-is
	if len(unknownFields) == 0 {
		return
	}

	// Move unknown fields to initial_params
	initialParamsKey := "initial_params"
	var initialParams map[string]any
	if ip, ok := params["initialParams"].(map[string]any); ok {
		initialParams = ip
		initialParamsKey = "initialParams"
	} else if ip, ok := params["initial_params"].(map[string]any); ok {
		initialParams = ip
	}
	if initialParams == nil {
		initialParams = make(map[string]any)
	}

	for key, value := range unknownFields {
		// Don't overwrite existing values in initial_params
		if _, exists := initialParams[key]; !exists {
			initialParams[key] = value
		}
		delete(params, key)
	}

	params[initialParamsKey] = initialParams
}

// NormalizeWorkflowSettings normalizes UI-oriented settings in a workflow definition
// to match the expected proto schema.
//
// Transformations:
//   - executionViewport.width → viewport_width
//   - executionViewport.height → viewport_height
//   - Removes unsupported UI settings (defaultStepTimeoutMs, executionViewport)
func NormalizeWorkflowSettings(flowDef map[string]any) {
	settings, ok := flowDef["settings"].(map[string]any)
	if !ok || settings == nil {
		return
	}
	normalizeViewportSettings(settings)
}

// NormalizeWorkflowDefinitionV2Bytes selects the same authored graph and
// execution metadata as the catalog, then prepares it for browser ingress.
func NormalizeWorkflowDefinitionV2Bytes(body []byte) ([]byte, error) {
	if len(bytes.TrimSpace(body)) == 0 {
		return body, nil
	}
	document, err := workflows.ResolveDocumentJSON(body)
	if err != nil {
		return nil, err
	}
	if err := RejectLegacyWorkflowNodes(document.Definition); err != nil {
		return nil, err
	}
	NormalizeWorkflowDefinitionV2(document.Definition)
	return json.Marshal(document.Definition)
}

// RejectLegacyWorkflowNodes makes the V2-only workflow boundary explicit.
// Action-bearing nodes must use the typed action oneof; the historical
// node.type + node.data representation is never upgraded during execution.
func RejectLegacyWorkflowNodes(doc map[string]any) error {
	nodes, ok := doc["nodes"].([]any)
	if !ok {
		return nil
	}
	for index, rawNode := range nodes {
		node, ok := rawNode.(map[string]any)
		if !ok || node == nil {
			continue
		}
		if _, hasAction := node["action"]; hasAction {
			continue
		}
		if _, hasType := node["type"]; hasType {
			return fmt.Errorf("workflow node %d uses legacy type/data shape; provide action instead", index)
		}
	}
	return nil
}

// NormalizeWorkflowDefinitionV2 keeps editor-only settings out of the browser
// contract, then applies the same graph vocabulary used by Workflow Health.
func NormalizeWorkflowDefinitionV2(doc map[string]any) {
	NormalizeWorkflowSettings(doc)
	maps.Copy(doc, workflows.CanonicalDefinition(doc))
}

func normalizeViewportSettings(settings map[string]any) {
	viewport, ok := settings["executionViewport"].(map[string]any)
	if ok && viewport != nil {
		if width, ok := viewport["width"]; ok {
			settings["viewport_width"] = contractvalues.ToInt32Val(width)
		}
		if height, ok := viewport["height"]; ok {
			settings["viewport_height"] = contractvalues.ToInt32Val(height)
		}
		delete(settings, "executionViewport")
	}
	delete(settings, "defaultStepTimeoutMs")
}
