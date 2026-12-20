package workflows

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/vrooli/api-core/internal/jsondocument"
	"github.com/vrooli/api-core/jsonvalue"
	workflowv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"google.golang.org/protobuf/encoding/protojson"
)

// Document separates the authored/catalog envelope from the V2 graph that
// Device Control validates and executes. Persisted workflows are WorkflowSummary-like
// documents with a nested flow_definition; reusable assets can be bare V2
// definitions. Workflow Health supports both without weakening V2 validation.
type Document struct {
	Definition            map[string]any
	Catalog               map[string]any
	Envelope              bool
	UnknownEnvelopeFields []string
}

var knownEnvelopeFields = map[string]struct{}{
	"id": {}, "project_id": {}, "folder_path": {}, "created_at": {}, "updated_at": {},
	"name": {}, "description": {}, "tags": {}, "version": {}, "metadata": {},
	"flow_definition": {}, "definition_v2": {}, "flowDefinition": {}, "definitionV2": {},
	"projectId": {}, "folderPath": {}, "createdAt": {}, "updatedAt": {},
}

// ResolveDocument identifies the authored file shape. It never discards
// fields from the graph: the selected definition is decoded strictly later.
func ResolveDocument(doc map[string]any) (Document, error) {
	var key string
	for _, field := range []string{"flow_definition", "definition_v2", "flowDefinition", "definitionV2"} {
		if _, exists := doc[field]; !exists {
			continue
		}
		_, nodes := doc["nodes"]
		_, edges := doc["edges"]
		if key != "" || nodes || edges {
			return Document{}, fmt.Errorf("workflow must contain exactly one graph")
		}
		key = field
	}
	if key == "" {
		return Document{Definition: doc, Catalog: doc}, nil
	}
	definition, ok := doc[key].(map[string]any)
	if !ok || definition == nil {
		return Document{}, fmt.Errorf("workflow envelope field %q must be an object", key)
	}
	catalog, graph, err := resolveEnvelopeMetadata(doc, definition)
	if err != nil {
		return Document{}, err
	}
	var unknown []string
	for field := range doc {
		if _, known := knownEnvelopeFields[field]; !known {
			unknown = append(unknown, field)
		}
	}
	sort.Strings(unknown)
	return Document{Definition: graph, Catalog: catalog, Envelope: true, UnknownEnvelopeFields: unknown}, nil
}

// A persisted catalog may hold the only execution mode and safety labels.
// Carry these into the graph handed to the browser. Catalog-only annotations
// must never replace graph content or relax a more restrictive declaration.
func resolveEnvelopeMetadata(doc, definition map[string]any) (map[string]any, map[string]any, error) {
	outer, _, err := objectField(doc, "metadata")
	if err != nil {
		return nil, nil, err
	}
	inner, _, err := objectField(definition, "metadata")
	if err != nil {
		return nil, nil, err
	}
	if len(outer) == 0 && len(inner) == 0 {
		return doc, definition, nil
	}
	outerMode, err := declaredMode(outer)
	if err != nil {
		return nil, nil, err
	}
	innerMode, err := declaredMode(inner)
	if err != nil {
		return nil, nil, err
	}
	if outerMode != "" && innerMode != "" && outerMode != innerMode {
		return nil, nil, fmt.Errorf("workflow envelope metadata.execution_mode %q conflicts with graph execution mode %q", outerMode, innerMode)
	}

	labels := map[string]any{}
	for _, meta := range []map[string]any{inner, outer} {
		declared, _, err := objectField(meta, "labels")
		if err != nil {
			return nil, nil, err
		}
		for name, raw := range declared {
			value, ok := raw.(string)
			if !ok {
				return nil, nil, fmt.Errorf("workflow metadata label %s must be a string", name)
			}
			if existing, found := labels[name]; found && existing != value {
				switch name {
				case "requires_confirmation", "routed_isolation", "seed", "reset", "mutates_target", "mutates_repository":
					return nil, nil, fmt.Errorf("workflow envelope conflicts with graph metadata label %s", name)
				}
			}
			labels[name] = value
		}
	}
	if reset := getString(outer, "reset"); reset != "" {
		if existing, found := labels["reset"].(string); found && normalizeReset(existing) != normalizeReset(reset) {
			return nil, nil, fmt.Errorf("workflow envelope conflicts with graph reset")
		}
		labels["reset"] = reset
	}

	metadata := map[string]any{}
	maps.Copy(metadata, inner)
	if len(labels) > 0 {
		metadata["labels"] = labels
	}
	if mode := firstNonEmpty(innerMode, outerMode); mode != "" {
		delete(metadata, "executionMode")
		metadata["execution_mode"] = mode
	}
	graph := maps.Clone(definition)
	graph["metadata"] = metadata
	catalogMetadata := maps.Clone(metadata)
	maps.Copy(catalogMetadata, outer)
	if len(labels) > 0 {
		catalogMetadata["labels"] = labels
	}
	catalog := maps.Clone(doc)
	catalog["metadata"] = catalogMetadata
	return catalog, graph, nil
}

// ProtoJSON accepts numeric enum values as well as names. Classify them
// before comparing metadata layers so a numeric write mode cannot be masked.
func declaredMode(metadata map[string]any) (string, error) {
	raw, present := metadata["execution_mode"]
	if camel, exists := metadata["executionMode"]; exists {
		if present {
			return "", fmt.Errorf("duplicate execution_mode in workflow metadata")
		}
		raw = camel
	}
	if raw == nil {
		return "", nil
	}
	if name, ok := raw.(string); ok {
		mode := normalizeMode(name)
		if mode == "" {
			return "", fmt.Errorf("empty workflow execution mode")
		}
		return mode, nil
	}
	data, err := json.Marshal(raw)
	if err == nil {
		var value int32
		if json.Unmarshal(data, &value) == nil {
			if name, ok := workflowv1.ExecutionMode_name[value]; ok {
				return normalizeMode(name), nil
			}
		}
	}
	return "", fmt.Errorf("invalid workflow execution mode")
}

func objectField(doc map[string]any, key string) (map[string]any, bool, error) {
	raw, present := doc[key]
	if !present || raw == nil {
		return nil, false, nil
	}
	value, ok := raw.(map[string]any)
	if !ok {
		return nil, true, fmt.Errorf("%s must be an object", key)
	}
	return value, true, nil
}

// DecodeDefinition validates an authored workflow against Device Control's canonical
// WorkflowDefinitionV2 schema. Unknown fields remain errors: workflow-health
// must report schema drift during static validation, not defer it to execution.
func DecodeDefinition(definition map[string]any) (*workflowv1.WorkflowDefinitionV2, error) {
	document, err := ResolveDocument(definition)
	if err != nil {
		return nil, err
	}
	return decodeGraph(document.Definition)
}

func decodeGraph(definition map[string]any) (*workflowv1.WorkflowDefinitionV2, error) {
	data, err := json.Marshal(CanonicalDefinition(definition))
	if err != nil {
		return nil, fmt.Errorf("marshal normalized workflow definition: %w", err)
	}
	var out workflowv1.WorkflowDefinitionV2
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("decode WorkflowDefinitionV2: %w", err)
	}
	if err := CheckGraph(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DecodeDefinitionJSON is the static-validation entry point for authored
// workflow files. It shares the execution decoder exactly.
func DecodeDefinitionJSON(data []byte) (*workflowv1.WorkflowDefinitionV2, error) {
	definition, err := jsondocument.ParseObject(data, maxCatalogBytes)
	if err != nil {
		return nil, err
	}
	return DecodeDefinition(definition)
}

// ResolveDocumentJSON parses an authored workflow once for callers that
// need both the catalog envelope and the V2 graph.
func ResolveDocumentJSON(data []byte) (Document, error) {
	definition, err := jsondocument.ParseObject(data, maxCatalogBytes)
	if err != nil {
		return Document{}, err
	}
	return ResolveDocument(definition)
}

// CanonicalDefinition prepares a V2 graph for ProtoJSON without changing the
// authored map. Catalog validation and browser execution share this boundary.
// Leave unknown values and collisions for the typed decoder to reject.
func CanonicalDefinition(definition map[string]any) map[string]any {
	out := maps.Clone(definition)
	if metadata, ok := definition["metadata"].(map[string]any); ok {
		normalized := maps.Clone(metadata)
		for _, field := range []string{"execution_mode", "executionMode"} {
			mode, _ := metadata[field].(string)
			switch strings.ToLower(strings.TrimSpace(mode)) {
			case "observer", "mutating", "destructive", "unspecified":
				normalized[field] = "EXECUTION_MODE_" + strings.ToUpper(strings.TrimSpace(mode))
			}
		}
		if reset, ok := metadata["reset"].(string); ok {
			labels, _, err := objectField(metadata, "labels")
			if current, found := labels["reset"]; err == nil && (!found || current == reset) {
				merged := map[string]any{"reset": reset}
				maps.Copy(merged, labels)
				normalized["labels"] = merged
				delete(normalized, "reset")
			}
		}
		out["metadata"] = normalized
	}
	nodes, ok := definition["nodes"].([]any)
	if !ok {
		typed, ok := definition["nodes"].([]map[string]any)
		if !ok {
			return out
		}
		nodes = make([]any, len(typed))
		for i := range typed {
			nodes[i] = typed[i]
		}
	}
	normalized := slices.Clone(nodes)
	for i, raw := range nodes {
		node, _ := raw.(map[string]any)
		action, _ := node["action"].(map[string]any)
		payload, name := canonicalPayload(action)
		if payload == nil {
			continue
		}
		updated := maps.Clone(action)
		updated[name] = payload
		record := maps.Clone(node)
		record["action"] = updated
		normalized[i] = record
	}
	out["nodes"] = normalized
	if _, explicit := definition["edges"]; !explicit {
		if edges := sequenceEdges(normalized); len(edges) > 0 {
			out["edges"] = edges
		}
	}
	return out
}

func canonicalPayload(action map[string]any) (map[string]any, string) {
	if navigate, ok := action["navigate"].(map[string]any); ok {
		updated := maps.Clone(navigate)
		for _, key := range []string{"destination_type", "destinationType"} {
			switch strings.ToLower(getString(navigate, key)) {
			case "url", "scenario":
				updated[key] = "NAVIGATE_DESTINATION_TYPE_" + strings.ToUpper(getString(navigate, key))
			}
		}
		for _, key := range []string{"wait_until", "waitUntil"} {
			switch strings.ToLower(getString(navigate, key)) {
			case "load", "domcontentloaded", "networkidle", "commit":
				updated[key] = "NAVIGATE_WAIT_EVENT_" + strings.ToUpper(getString(navigate, key))
			}
		}
		return updated, "navigate"
	}
	if assertion, ok := action["assert"].(map[string]any); ok {
		updated := maps.Clone(assertion)
		if _, exists := assertion["mode"]; !exists {
			if mode, ok := assertion["assertMode"].(string); ok {
				updated["mode"] = mode
				delete(updated, "assertMode")
			}
		}
		if mode := canonicalAssertionMode(getString(updated, "mode")); mode != "" {
			updated["mode"] = mode
		}
		if _, exists := assertion["expected"]; !exists {
			if expected, ok := assertion["expectedValue"]; ok {
				updated["expected"] = jsonvalue.Wrap(expected)
				delete(updated, "expectedValue")
			}
		}
		return updated, "assert"
	}
	subflow, _ := action["subflow"].(map[string]any)
	args, _ := subflow["args"].(map[string]any)
	if len(args) > 0 {
		updated := maps.Clone(subflow)
		jsonvalue.WrapMaps(updated, "args")
		return updated, "subflow"
	}
	return nil, ""
}

func canonicalAssertionMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "exists":
		return "ASSERTION_MODE_EXISTS"
	case "not_exists", "notexists":
		return "ASSERTION_MODE_NOT_EXISTS"
	case "visible":
		return "ASSERTION_MODE_VISIBLE"
	case "hidden":
		return "ASSERTION_MODE_HIDDEN"
	case "text_contains", "textcontains":
		return "ASSERTION_MODE_TEXT_CONTAINS"
	case "text_equals", "textequals":
		return "ASSERTION_MODE_TEXT_EQUALS"
	case "attribute_equals", "attributeequals":
		return "ASSERTION_MODE_ATTRIBUTE_EQUALS"
	case "attribute_contains", "attributecontains":
		return "ASSERTION_MODE_ATTRIBUTE_CONTAINS"
	default:
		return ""
	}
}
