package validator

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func newTestValidator(t *testing.T) *Validator {
	t.Helper()
	validator, err := NewValidator()
	if err != nil {
		t.Fatalf("failed to init validator: %v", err)
	}
	return validator
}

// workflowDocument and workflowNode keep the production validator's dynamic
// JSON boundary visible while avoiding another copy of its wrapper shape in
// every rule example. Cases that exercise missing members keep raw maps.
func workflowDocument(nodes ...any) map[string]any {
	if nodes == nil {
		nodes = []any{}
	}
	return map[string]any{"nodes": nodes, "edges": []any{}}
}

func workflowDocumentWithEdges(edges []any, nodes ...any) map[string]any {
	return map[string]any{"nodes": nodes, "edges": edges}
}

func workflowNode(id, kind string, data map[string]any) map[string]any {
	return map[string]any{"id": id, "type": kind, "data": data}
}

func workflowNodeAt(id, kind string, data map[string]any, x, y int) map[string]any {
	node := workflowNode(id, kind, data)
	node["position"] = map[string]any{"x": x, "y": y}
	return node
}

func workflowFields(pairs ...any) map[string]any {
	if len(pairs)%2 != 0 {
		panic("workflowFields requires key/value pairs")
	}
	fields := make(map[string]any, len(pairs)/2)
	for i := 0; i < len(pairs); i += 2 {
		key, ok := pairs[i].(string)
		if !ok {
			panic("workflowFields keys must be strings")
		}
		fields[key] = pairs[i+1]
	}
	return fields
}

func validateWorkflow(t *testing.T, v *Validator, workflow map[string]any, options Options) *Result {
	t.Helper()
	result, err := v.Validate(context.Background(), workflow, options)
	if err != nil {
		t.Fatalf("validation returned error: %v", err)
	}
	return result
}

func validateNode(t *testing.T, v *Validator, id, kind string, data map[string]any) *Result {
	t.Helper()
	return validateWorkflow(t, v, workflowDocument(workflowNode(id, kind, data)), Options{})
}

type nodeValidationCase struct {
	name     string
	id       string
	kind     string
	data     map[string]any
	valid    bool
	errors   []string
	warnings []string
}

func assertNodeValidationCases(t *testing.T, v *Validator, id, kind string, cases []nodeValidationCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			caseID, caseKind := tc.id, tc.kind
			if caseID == "" {
				caseID = id
			}
			if caseKind == "" {
				caseKind = kind
			}
			data := tc.data
			if data == nil {
				data = workflowFields()
			}
			result := validateNode(t, v, caseID, caseKind, data)
			if result.Valid != tc.valid {
				t.Fatalf("valid=%v; want %v; errors=%+v", result.Valid, tc.valid, result.Errors)
			}
			for _, code := range tc.errors {
				assertIssue(t, result.Errors, code)
			}
			for _, code := range tc.warnings {
				if !assertWarning(result.Warnings, code) {
					t.Errorf("expected warning %s, got %+v", code, result.Warnings)
				}
			}
		})
	}
}

func TestValidatorValidWorkflow(t *testing.T) {
	v := newTestValidator(t)

	workflow := map[string]any{
		"metadata": map[string]any{
			"description": "simple happy path",
			"version":     1,
		},
		"nodes": []any{
			map[string]any{
				"id":       "navigate",
				"type":     "navigate",
				"position": map[string]any{"x": 0, "y": 0},
				"data":     workflowFields("destinationType", "url", "url", "https://example.com"),
			},
			map[string]any{
				"id":       "wait",
				"type":     "wait",
				"position": map[string]any{"x": 200, "y": 0},
				"data":     workflowFields("waitType", "duration", "durationMs", 500),
			},
		},
		"edges": []any{
			map[string]any{
				"id":     "edge-nav-wait",
				"source": "navigate",
				"target": "wait",
			},
		},
	}

	res := validateWorkflow(t, v, workflow, Options{})
	if !res.Valid {
		t.Fatalf("expected workflow to be valid, got %+v", res.Errors)
	}

	if res.Stats.NodeCount != 2 || res.Stats.EdgeCount != 1 {
		t.Fatalf("unexpected stats: %+v", res.Stats)
	}
}

func TestValidatorStrictModeDoesNotPromoteStylisticWarnings(t *testing.T) {
	// Strict mode is designed for schema/token-resolution problems only,
	// not stylistic lint warnings (e.g. missing labels, edge sparsity).
	// See shouldPromoteWarningInStrictMode() for the allowlist.
	v := newTestValidator(t)

	workflow := map[string]any{
		"metadata": map[string]any{},
		"nodes": []any{
			map[string]any{
				"id":       "wait",
				"type":     "wait",
				"position": map[string]any{"x": 0, "y": 0},
				"data":     workflowFields("waitType", "duration", "durationMs", 1000),
			},
			map[string]any{
				"id":       "second",
				"type":     "wait",
				"position": map[string]any{"x": 200, "y": 0},
				"data":     workflowFields("waitType", "duration", "durationMs", 500),
			},
		},
		"edges": []any{},
	}

	res := validateWorkflow(t, v, workflow, Options{Strict: true})

	// Workflow should have warnings (missing labels, no edges) but no errors
	if len(res.Warnings) == 0 {
		t.Fatal("expected warnings to be present")
	}

	// Strict mode should NOT promote stylistic warnings to errors
	if !res.Valid {
		t.Fatalf("expected workflow to be valid even in strict mode (stylistic warnings are not promoted), got errors: %+v",
			res.Errors)
	}

	// Verify no WF_STRICT_WARNING was generated
	for _, issue := range res.Errors {
		if issue.Code == "WF_STRICT_WARNING" {
			t.Fatalf("stylistic warnings should not be promoted in strict mode, but got: %+v", issue)
		}
	}
}

func TestValidatorDetectsSchemaErrors(t *testing.T) {
	v := newTestValidator(t)

	workflow := map[string]any{
		"metadata": map[string]any{
			"description": "missing nodes",
			"version":     1,
		},
		"nodes": []any{},
		"edges": []any{
			map[string]any{
				"id":     "dangling",
				"source": "nope",
				"target": "missing",
			},
		},
	}

	res := validateWorkflow(t, v, workflow, Options{})
	if res.Valid {
		t.Fatalf("expected invalid workflow to fail")
	}

	foundNodeError := false
	for _, issue := range res.Errors {
		if issue.Code == "WF_NODE_EMPTY" {
			foundNodeError = true
			break
		}
	}
	if !foundNodeError {
		t.Fatalf("expected WF_NODE_EMPTY error, got %+v", res.Errors)
	}
}

func TestValidatorEvaluateRequiresExpression(t *testing.T) {
	v := newTestValidator(t)

	workflow := workflowDocument(workflowNodeAt("eval", "evaluate", workflowFields(), 0, 0))

	res := validateWorkflow(t, v, workflow, Options{})
	if res.Valid {
		t.Fatalf("expected evaluate node without expression/script to fail")
	}
	found := false
	for _, issue := range res.Errors {
		if issue.Code == "WF_NODE_FIELD_ONE_OF" && issue.NodeID == "eval" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected WF_NODE_FIELD_ONE_OF error for evaluate node, got %+v", res.Errors)
	}
}

func TestValidatorScreenshotRequiresTarget(t *testing.T) {
	v := newTestValidator(t)

	workflow := workflowDocument(workflowNodeAt("shot", "screenshot", workflowFields("fullPage", false), 0, 0))

	res := validateWorkflow(t, v, workflow, Options{})
	if res.Valid {
		t.Fatalf("expected screenshot without selector/fullPage to fail")
	}
	found := false
	for _, issue := range res.Errors {
		if issue.Code == "WF_SCREENSHOT_TARGET_REQUIRED" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected WF_SCREENSHOT_TARGET_REQUIRED error, got %+v", res.Errors)
	}
}

func TestValidatorAllowsNodesWithoutPosition(t *testing.T) {
	v := newTestValidator(t)

	workflow := workflowDocumentWithEdges(
		[]any{map[string]any{"id": "edge-1", "source": "navigate", "target": "shot"}},
		workflowNode("navigate", "navigate", workflowFields(
			"destinationType", "scenario", "scenario", "browser-automation-studio", "scenarioPath", "/",
		)),
		workflowNode("shot", "screenshot", workflowFields("fullPage", true)),
	)

	res := validateWorkflow(t, v, workflow, Options{})
	if !res.Valid {
		t.Fatalf("expected workflow without explicit positions to validate; errors: %+v", res.Errors)
	}
}

func TestValidatorSubflowWithWorkflowID(t *testing.T) {
	v := newTestValidator(t)

	childID := uuid.New().String()
	workflow := workflowDocumentWithEdges(
		[]any{map[string]any{"id": "edge-1", "source": "call", "target": "done"}},
		workflowNodeAt("call", "subflow", workflowFields(
			"label", "Child flow", "workflowId", childID, "parameters", map[string]any{"foo": "bar"},
		), 0, 0),
		workflowNodeAt("done", "navigate", workflowFields(
			"label", "Next", "destinationType", "url", "url", "https://example.com", "waitForNavigation", true,
		), 100, 0),
	)

	res := validateWorkflow(t, v, workflow, Options{})
	if !res.Valid {
		t.Fatalf("expected subflow with workflowId to validate; errors: %+v", res.Errors)
	}
	if len(res.Warnings) != 0 {
		t.Fatalf("expected no warnings for subflow, got %+v", res.Warnings)
	}
}

func TestValidatorRejectsWorkflowCallType(t *testing.T) {
	v := newTestValidator(t)

	workflow := workflowDocument(map[string]any{
		"id":       "call",
		"type":     "workflowCall",
		"position": map[string]any{"x": 0, "y": 0},
	})

	res := validateWorkflow(t, v, workflow, Options{})
	if res.Valid {
		t.Fatalf("expected workflowCall to be rejected by schema; warnings=%+v", res.Warnings)
	}
}

func TestValidatorRejectsStoreAsField(t *testing.T) {
	v := newTestValidator(t)

	// Playbook using deprecated "storeAs" instead of "storeResult"
	workflow := workflowDocument(map[string]any{
		"id":   "evaluate-wrong",
		"type": "evaluate",
		"data": map[string]any{
			"expression": "document.title",
			"storeAs":    "pageTitle", // ❌ Wrong field name
		},
	})

	res := validateWorkflow(t, v, workflow, Options{})

	// Should be invalid due to storeAs field
	if res.Valid {
		t.Fatalf("expected validation to fail for evaluate node with 'storeAs' field")
	}

	// Check that error mentions storeAs
	foundStoreAsError := false
	for _, issue := range res.Errors {
		if issue.Code == "WF_SCHEMA_INVALID" {
			foundStoreAsError = true
			t.Logf("Schema validation error: %s", issue.Message)
		}
	}

	if !foundStoreAsError {
		t.Fatalf("expected schema error for 'storeAs' field, got errors: %+v", res.Errors)
	}
}

func TestValidatorAcceptsStoreResultField(t *testing.T) {
	v := newTestValidator(t)

	// Playbook using correct "storeResult" field
	workflow := workflowDocument(map[string]any{
		"id":   "evaluate-correct",
		"type": "evaluate",
		"data": map[string]any{
			"expression":  "document.title",
			"storeResult": "pageTitle", // ✅ Correct field name
		},
	})

	res := validateWorkflow(t, v, workflow, Options{})

	if !res.Valid {
		t.Fatalf("expected workflow with 'storeResult' to be valid, got errors: %+v", res.Errors)
	}
}

func assertIssue(t *testing.T, issues []Issue, code string) bool {
	t.Helper()
	for _, issue := range issues {
		if issue.Code == code {
			return true
		}
	}
	t.Fatalf("expected issue code %s, got %+v", code, issues)
	return false
}

func assertWarning(warnings []Issue, code string) bool {
	for _, warn := range warnings {
		if warn.Code == code {
			return true
		}
	}
	return false
}

// ============================================================================
// Node Type Validation Tests
// ============================================================================

func TestValidatorPointerNodesRequireSelector(t *testing.T) {
	assertNodeValidationCases(t, newTestValidator(t), "", "", []nodeValidationCase{
		{name: "click", id: "click-missing", kind: "click", errors: []string{"WF_NODE_FIELD_REQUIRED"}},
		{name: "hover", id: "hover-missing", kind: "hover", errors: []string{"WF_NODE_FIELD_REQUIRED"}},
		{name: "focus", id: "focus-missing", kind: "focus", errors: []string{"WF_NODE_FIELD_REQUIRED"}},
		{name: "blur", id: "blur-missing", kind: "blur", errors: []string{"WF_NODE_FIELD_REQUIRED"}},
	})
}

func TestValidatorDragDropValidation(t *testing.T) {
	v := newTestValidator(t)

	tests := []nodeValidationCase{
		{
			name: "missing both source options and target",
			errors: []string{
				"WF_NODE_FIELD_ONE_OF",
				"WF_NODE_FIELD_REQUIRED",
			},
		},
		{
			name: "has sourceSelector but missing target",
			data: map[string]any{
				"sourceSelector": "#drag-source",
			},
			errors: []string{"WF_NODE_FIELD_REQUIRED"},
		},
		{
			name: "has sourceCoordinates but missing target",
			data: map[string]any{
				"sourceCoordinates": map[string]any{"x": 100, "y": 100},
			},
			errors: []string{"WF_NODE_FIELD_REQUIRED"},
		},
		{
			name: "valid with sourceSelector and targetSelector",
			data: map[string]any{
				"sourceSelector": "#drag-source",
				"targetSelector": "#drop-target",
			},
			valid: true,
		},
	}
	assertNodeValidationCases(t, v, "drag", "dragDrop", tests)
}

func TestValidatorTypeNodeValidation(t *testing.T) {
	v := newTestValidator(t)

	tests := []nodeValidationCase{
		{
			name:   "missing selector and text",
			errors: []string{"WF_NODE_FIELD_REQUIRED"},
		},
		{
			name: "has selector but no text/value/variable",
			data: map[string]any{
				"selector": "#input",
			},
			errors: []string{"WF_TYPE_INPUT_REQUIRED"},
		},
		{
			name: "valid with selector and text",
			data: map[string]any{
				"selector": "#input",
				"text":     "hello world",
			},
			valid: true,
		},
		{
			name: "valid with selector and value",
			data: map[string]any{
				"selector": "#input",
				"value":    "some value",
			},
			valid: true,
		},
		{
			name: "valid with selector and variable",
			data: map[string]any{
				"selector": "#input",
				"variable": "myVar",
			},
			valid: true,
		},
	}
	assertNodeValidationCases(t, v, "type-node", "type", tests)
}

func TestValidatorKeyboardNodeValidation(t *testing.T) {
	v := newTestValidator(t)

	tests := []nodeValidationCase{
		{
			name:   "missing keys and sequence",
			errors: []string{"WF_KEYBOARD_INPUT_REQUIRED"},
		},
		{
			name: "removed key field",
			data: map[string]any{
				"key": "Enter",
			},
			errors: []string{"WF_KEYBOARD_KEY_FIELD_REMOVED"},
		},
		{
			name: "valid with keys array",
			data: map[string]any{
				"keys": []any{"Enter"},
			},
			valid: true,
		},
		{
			name: "valid with sequence",
			data: map[string]any{
				"sequence": "Hello",
			},
			valid: true,
		},
	}
	assertNodeValidationCases(t, v, "keyboard-node", "keyboard", tests)
}

func TestValidatorShortcutRequiresKeys(t *testing.T) {
	assertNodeValidationCases(t, newTestValidator(t), "shortcut-missing", "shortcut", []nodeValidationCase{
		{name: "missing keys", errors: []string{"WF_NODE_FIELD_REQUIRED"}},
	})
}

func TestValidatorSelectNodeValidation(t *testing.T) {
	v := newTestValidator(t)

	tests := []nodeValidationCase{
		{
			name:   "missing everything",
			errors: []string{"WF_NODE_FIELD_REQUIRED", "WF_NODE_FIELD_ONE_OF"},
		},
		{
			name: "has selector but missing option selection",
			data: map[string]any{
				"selector": "#dropdown",
			},
			errors: []string{"WF_NODE_FIELD_ONE_OF"},
		},
		{
			name: "valid with selector and optionText",
			data: map[string]any{
				"selector":   "#dropdown",
				"optionText": "Option 1",
			},
			valid: true,
		},
		{
			name: "valid with selector and optionValue",
			data: map[string]any{
				"selector":    "#dropdown",
				"optionValue": "opt1",
			},
			valid: true,
		},
		{
			name: "valid with selector and optionIndex",
			data: map[string]any{
				"selector":    "#dropdown",
				"optionIndex": "0",
			},
			valid: true,
		},
	}
	assertNodeValidationCases(t, v, "select-node", "select", tests)
}

func TestValidatorWaitNodeValidation(t *testing.T) {
	v := newTestValidator(t)

	tests := []nodeValidationCase{
		{
			name: "element wait missing selector",
			data: map[string]any{
				"waitType": "element",
			},
			errors: []string{"WF_WAIT_SELECTOR_REQUIRED"},
		},
		{
			name: "duration wait with zero duration",
			data: map[string]any{
				"waitType":   "duration",
				"durationMs": 0,
			},
			errors: []string{"WF_WAIT_DURATION_REQUIRED"},
		},
		{
			name: "duration wait with negative duration",
			data: map[string]any{
				"waitType":   "duration",
				"durationMs": -100,
			},
			errors: []string{"WF_WAIT_DURATION_REQUIRED"},
		},
		{
			name: "duration wait with excessive duration",
			data: map[string]any{
				"waitType":   "duration",
				"durationMs": 120000,
			},
			valid:    true,
			warnings: []string{"WF_WAIT_DURATION_LONG"},
		},
		{
			name: "unknown wait type",
			data: map[string]any{
				"waitType": "unknown-type",
			},
			// Schema validation rejects unknown wait types before lint warning
			errors: []string{"WF_SCHEMA_INVALID"},
		},
		{
			name: "valid element wait",
			data: map[string]any{
				"waitType": "element",
				"selector": "#loading-done",
			},
			valid: true,
		},
		{
			name: "valid duration wait",
			data: map[string]any{
				"waitType":   "duration",
				"durationMs": 1000,
			},
			valid: true,
		},
	}
	assertNodeValidationCases(t, v, "wait-node", "wait", tests)
}

func TestValidatorExtractRequiresSelector(t *testing.T) {
	assertNodeValidationCases(t, newTestValidator(t), "extract-missing", "extract", []nodeValidationCase{
		{name: "missing selector", errors: []string{"WF_NODE_FIELD_REQUIRED"}},
	})
}

func TestValidatorAssertNodeValidation(t *testing.T) {
	v := newTestValidator(t)

	tests := []nodeValidationCase{
		{
			name:   "missing everything",
			errors: []string{"WF_NODE_FIELD_REQUIRED"},
		},
		{
			name: "text_equals missing expectedValue",
			data: map[string]any{
				"selector":   "#element",
				"assertMode": "text_equals",
			},
			errors: []string{"WF_ASSERT_EXPECTED_VALUE"},
		},
		{
			name: "attribute_equals missing expectedValue and attributeName",
			data: map[string]any{
				"selector":   "#element",
				"assertMode": "attribute_equals",
			},
			errors: []string{"WF_ASSERT_EXPECTED_VALUE", "WF_ASSERT_ATTRIBUTE_NAME"},
		},
		{
			name: "attribute_contains missing attributeName",
			data: map[string]any{
				"selector":      "#element",
				"assertMode":    "attribute_contains",
				"expectedValue": "some-value",
			},
			errors: []string{"WF_ASSERT_ATTRIBUTE_NAME"},
		},
	}
	assertNodeValidationCases(t, v, "assert-node", "assert", tests)
}

func TestValidatorNavigateNodeValidation(t *testing.T) {
	v := newTestValidator(t)

	tests := []nodeValidationCase{
		{
			name: "url type missing url",
			data: map[string]any{
				"destinationType": "url",
			},
			errors: []string{"WF_NAVIGATE_URL_REQUIRED"},
		},
		{
			name: "scenario type missing scenario",
			data: map[string]any{
				"destinationType": "scenario",
			},
			errors: []string{"WF_NAVIGATE_SCENARIO_REQUIRED"},
		},
		{
			name: "scenario type missing scenarioPath",
			data: map[string]any{
				"destinationType": "scenario",
				"scenario":        "browser-automation-studio",
			},
			valid:    true,
			warnings: []string{"WF_NAVIGATE_SCENARIO_PATH"},
		},
		{
			name: "unknown destination type",
			data: map[string]any{
				"destinationType": "unknown",
			},
			// Schema validation rejects unknown destination types before lint warning
			errors: []string{"WF_SCHEMA_INVALID"},
		},
		{
			name: "valid url navigation",
			data: map[string]any{
				"destinationType": "url",
				"url":             "https://example.com",
			},
			valid: true,
		},
		{
			name: "valid scenario navigation",
			data: map[string]any{
				"destinationType": "scenario",
				"scenario":        "browser-automation-studio",
				"scenarioPath":    "/workflows",
			},
			valid: true,
		},
	}
	assertNodeValidationCases(t, v, "navigate-node", "navigate", tests)
}

func TestValidatorLoopRequiresLoopType(t *testing.T) {
	assertNodeValidationCases(t, newTestValidator(t), "loop-missing", "loop", []nodeValidationCase{
		{name: "missing loop type", errors: []string{"WF_NODE_FIELD_REQUIRED"}},
	})
}

func TestValidatorSubflowNodeValidation(t *testing.T) {
	v := newTestValidator(t)

	tests := []nodeValidationCase{
		{
			name:   "missing workflowId and workflowDefinition",
			errors: []string{"WF_SUBFLOW_TARGET"},
		},
		{
			name: "inline definition is rejected",
			data: map[string]any{
				"workflowDefinition": workflowDocument(),
			},
			errors: []string{"WF_SUBFLOW_TARGET"},
		},
		{
			name: "inline definition without edges is rejected",
			data: map[string]any{
				"workflowDefinition": map[string]any{
					"nodes": []any{
						map[string]any{"id": "n1", "type": "wait"},
					},
				},
			},
			errors: []string{"WF_SUBFLOW_TARGET"},
		},
	}
	assertNodeValidationCases(t, v, "subflow-node", "subflow", tests)
}

// ============================================================================
// Edge Validation Tests
// ============================================================================

func TestValidatorInvalidEdgeStructure(t *testing.T) {
	for _, tc := range []struct {
		name string
		edge map[string]any
		code string
	}{
		{
			name: "self reference", edge: map[string]any{"id": "self-edge", "source": "node", "target": "node"},
			code: "WF_EDGE_CYCLE_SELF",
		},
		{
			name: "unknown source", edge: map[string]any{"id": "bad-edge", "source": "missing", "target": "node"},
			code: "WF_EDGE_SOURCE_UNKNOWN",
		},
		{
			name: "unknown target", edge: map[string]any{"id": "bad-edge", "source": "node", "target": "missing"},
			code: "WF_EDGE_TARGET_UNKNOWN",
		},
		{name: "missing endpoints", edge: map[string]any{"id": "incomplete-edge"}, code: "WF_EDGE_ENDPOINT_MISSING"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := newTestValidator(t)
			workflow := workflowDocumentWithEdges(
				[]any{tc.edge},
				workflowNode("node", "wait", workflowFields("waitType", "duration", "durationMs", 1000)),
			)
			res := validateWorkflow(t, v, workflow, Options{})
			if res.Valid {
				t.Fatal("expected invalid edge structure to fail validation")
			}
			assertIssue(t, res.Errors, tc.code)
		})
	}
}

// ============================================================================
// Node Structural Tests
// ============================================================================

func TestValidatorInvalidNodeStructure(t *testing.T) {
	for _, tc := range []struct {
		name  string
		nodes []any
		code  string
	}{
		{name: "duplicate ID", nodes: []any{
			map[string]any{
				"id": "duplicate-id", "type": "wait", "data": workflowFields("waitType", "duration", "durationMs", 1000),
			},
			map[string]any{
				"id": "duplicate-id", "type": "wait", "data": workflowFields("waitType", "duration", "durationMs", 500),
			},
		}, code: "WF_NODE_ID_DUPLICATE"},
		{name: "missing ID", nodes: []any{
			map[string]any{"type": "wait", "data": workflowFields("waitType", "duration", "durationMs", 1000)},
		}, code: "WF_NODE_ID_MISSING"},
		{name: "missing type", nodes: []any{
			map[string]any{"id": "no-type", "data": workflowFields()},
		}, code: "WF_NODE_TYPE_MISSING"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := newTestValidator(t)
			res, err := v.Validate(context.Background(), map[string]any{"nodes": tc.nodes, "edges": []any{}}, Options{})
			if err != nil {
				t.Fatalf("validation returned error: %v", err)
			}
			if res.Valid {
				t.Fatal("expected invalid node structure to fail validation")
			}
			assertIssue(t, res.Errors, tc.code)
		})
	}
}

// ============================================================================
// Settings and Stats Tests
// ============================================================================

func TestValidatorViewportSizeWarning(t *testing.T) {
	v := newTestValidator(t)

	workflow := map[string]any{
		"nodes": []any{
			map[string]any{
				"id":   "node",
				"type": "wait",
				"data": workflowFields("waitType", "duration", "durationMs", 1000),
			},
		},
		"edges": []any{},
		"settings": map[string]any{
			"executionViewport": map[string]any{
				"width":  100,
				"height": 100,
			},
		},
	}

	res := validateWorkflow(t, v, workflow, Options{})
	if !assertWarning(res.Warnings, "WF_VIEWPORT_SMALL") {
		t.Fatalf("expected WF_VIEWPORT_SMALL warning, got %+v", res.Warnings)
	}
	if !res.Stats.HasExecutionViewport {
		t.Fatalf("expected HasExecutionViewport to be true")
	}
}

func TestValidatorEdgeSparsityWarning(t *testing.T) {
	v := newTestValidator(t)

	workflow := workflowDocument(
		workflowNode("node1", "wait", workflowFields("waitType", "duration", "durationMs", 1000)),
		workflowNode("node2", "wait", workflowFields("waitType", "duration", "durationMs", 1000)),
		workflowNode("node3", "wait", workflowFields("waitType", "duration", "durationMs", 1000)),
	)

	res := validateWorkflow(t, v, workflow, Options{})
	if !assertWarning(res.Warnings, "WF_EDGE_SPARSITY") {
		t.Fatalf("expected WF_EDGE_SPARSITY warning for 3 nodes with 0 edges, got %+v", res.Warnings)
	}
}

func TestValidatorStatsComputation(t *testing.T) {
	v := newTestValidator(t)

	workflow := map[string]any{
		"metadata": map[string]any{
			"description": "test workflow",
		},
		"nodes": []any{
			map[string]any{
				"id":   "click1",
				"type": "click",
				"data": workflowFields("selector", "#button1"),
			},
			map[string]any{
				"id":   "click2",
				"type": "click",
				"data": workflowFields("selector", "#button2"),
			},
			map[string]any{
				"id":   "click3",
				"type": "click",
				"data": workflowFields("selector", "#button1"), // duplicate selector
			},
			map[string]any{
				"id":   "wait1",
				"type": "wait",
				"data": workflowFields("waitType", "element", "selector", "#loaded"),
			},
		},
		"edges": []any{
			map[string]any{"id": "e1", "source": "click1", "target": "click2"},
			map[string]any{"id": "e2", "source": "click2", "target": "click3"},
			map[string]any{"id": "e3", "source": "click3", "target": "wait1"},
		},
	}

	res := validateWorkflow(t, v, workflow, Options{})

	if res.Stats.NodeCount != 4 {
		t.Errorf("expected NodeCount=4, got %d", res.Stats.NodeCount)
	}
	if res.Stats.EdgeCount != 3 {
		t.Errorf("expected EdgeCount=3, got %d", res.Stats.EdgeCount)
	}
	if res.Stats.SelectorCount != 4 {
		t.Errorf("expected SelectorCount=4 (including wait selector), got %d", res.Stats.SelectorCount)
	}
	if res.Stats.UniqueSelectorCount != 3 {
		t.Errorf("expected UniqueSelectorCount=3, got %d", res.Stats.UniqueSelectorCount)
	}
	if res.Stats.ElementWaitCount != 1 {
		t.Errorf("expected ElementWaitCount=1, got %d", res.Stats.ElementWaitCount)
	}
	if !res.Stats.HasMetadata {
		t.Error("expected HasMetadata=true")
	}
}

func TestValidatorSelectorDuplicatesWarning(t *testing.T) {
	v := newTestValidator(t)

	workflow := workflowDocumentWithEdges(
		[]any{map[string]any{"id": "e1", "source": "click1", "target": "click2"}},
		workflowNode("click1", "click", workflowFields("selector", "#same-selector")),
		workflowNode("click2", "click", workflowFields("selector", "#same-selector")),
	)

	res := validateWorkflow(t, v, workflow, Options{})
	if !assertWarning(res.Warnings, "WF_SELECTOR_DUPLICATES") {
		t.Fatalf("expected WF_SELECTOR_DUPLICATES warning, got %+v", res.Warnings)
	}
}

// ============================================================================
// Context Cancellation Test
// ============================================================================

func TestValidatorContextCancellation(t *testing.T) {
	v := newTestValidator(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Cancel immediately

	workflow := workflowDocument()

	_, err := v.Validate(ctx, workflow, Options{})
	if err == nil {
		t.Fatalf("expected error from cancelled context")
	}
	if err != context.Canceled {
		t.Fatalf("expected context.Canceled error, got %v", err)
	}
}

// ============================================================================
// Nil/Empty Input Tests
// ============================================================================

func TestValidatorNilDefinition(t *testing.T) {
	v := newTestValidator(t)

	res, err := v.Validate(context.Background(), nil, Options{})
	if err != nil {
		t.Fatalf("validation returned error: %v", err)
	}
	// nil definition should be treated as empty workflow
	if res.Valid {
		t.Fatalf("expected empty workflow to be invalid")
	}
}

// ============================================================================
// SortIssues Test
// ============================================================================

func TestSortIssues(t *testing.T) {
	issues := []Issue{
		{Severity: SeverityWarning, Code: "WF_B", NodeID: "n2", Message: "msg2"},
		{Severity: SeverityError, Code: "WF_A", NodeID: "n1", Message: "msg1"},
		{Severity: SeverityError, Code: "WF_A", NodeID: "n1", Message: "msg0"},
		{Severity: SeverityWarning, Code: "WF_A", NodeID: "n1", Message: "msg3"},
	}

	SortIssues(issues)

	// After sorting: errors before warnings, then by code, then by nodeID, then by message
	if issues[0].Severity != SeverityError || issues[0].Message != "msg0" {
		t.Errorf("expected first issue to be error with msg0, got %+v", issues[0])
	}
	if issues[1].Severity != SeverityError || issues[1].Message != "msg1" {
		t.Errorf("expected second issue to be error with msg1, got %+v", issues[1])
	}
	if issues[2].Severity != SeverityWarning || issues[2].Code != "WF_A" {
		t.Errorf("expected third issue to be warning WF_A, got %+v", issues[2])
	}
	if issues[3].Severity != SeverityWarning || issues[3].Code != "WF_B" {
		t.Errorf("expected fourth issue to be warning WF_B, got %+v", issues[3])
	}
}

// ============================================================================
// ValidateResolved Tests - Token resolution validation
// ============================================================================

func TestValidateResolvedCleanWorkflow(t *testing.T) {
	v := newTestValidator(t)

	// A fully resolved workflow should pass
	workflow := workflowDocumentWithEdges(
		[]any{map[string]any{"id": "e1", "source": "nav", "target": "click"}},
		workflowNode("nav", "navigate", workflowFields("destinationType", "url", "url", "https://example.com")),
		workflowNode("click", "click", workflowFields("selector", "#button")),
	)

	res, err := v.ValidateResolved(context.Background(), workflow, Options{})
	if err != nil {
		t.Fatalf("validation returned error: %v", err)
	}
	if !res.Valid {
		t.Fatalf("expected resolved workflow to be valid, got errors: %+v", res.Errors)
	}
}

func TestValidateResolvedUnresolvedFixture(t *testing.T) {
	v := newTestValidator(t)

	workflow := workflowDocument(workflowNode("subflow", "subflow", workflowFields("workflowId", "@fixture/login-flow")))

	res, err := v.ValidateResolved(context.Background(), workflow, Options{})
	if err != nil {
		t.Fatalf("validation returned error: %v", err)
	}
	if res.Valid {
		t.Fatalf("expected unresolved fixture to fail validation")
	}
	assertIssue(t, res.Errors, "WF_UNRESOLVED_FIXTURE")
}

// TestValidateResolvedSelectorTokensAllowed verifies that @selector/ tokens are NOT flagged
// as unresolved by ValidateResolved(), since they are resolved at compile time by BAS compiler.
// This allows test-genie to pass @selector/ tokens through to BAS for native resolution.
func TestValidateResolvedSelectorTokensAllowed(t *testing.T) {
	v := newTestValidator(t)

	workflow := workflowDocument(workflowNode("click", "click", workflowFields("selector", "@selector/button.submit")))

	res, err := v.ValidateResolved(context.Background(), workflow, Options{})
	if err != nil {
		t.Fatalf("validation returned error: %v", err)
	}
	// @selector/ tokens should NOT be flagged as errors - they're resolved at compile time
	if !res.Valid {
		t.Fatalf("expected @selector/ tokens to be allowed (resolved at compile time), but got errors: %+v", res.Errors)
	}
}

func TestValidateResolvedUnresolvedSeed(t *testing.T) {
	v := newTestValidator(t)

	workflow := workflowDocument(
		workflowNode("type", "type", workflowFields("selector", "#email", "text", "@seed/user.email")),
	)

	res, err := v.ValidateResolved(context.Background(), workflow, Options{})
	if err != nil {
		t.Fatalf("validation returned error: %v", err)
	}
	if res.Valid {
		t.Fatalf("expected unresolved seed to fail validation")
	}
	assertIssue(t, res.Errors, "WF_UNRESOLVED_SEED")
}

func TestValidateResolvedUnresolvedPlaceholder(t *testing.T) {
	v := newTestValidator(t)

	workflow := workflowDocument(
		workflowNode("nav", "navigate", workflowFields("destinationType", "url", "url", "${BASE_URL}/dashboard")),
	)

	res, err := v.ValidateResolved(context.Background(), workflow, Options{})
	if err != nil {
		t.Fatalf("validation returned error: %v", err)
	}
	if res.Valid {
		t.Fatalf("expected unresolved placeholder to fail validation")
	}
	assertIssue(t, res.Errors, "WF_UNRESOLVED_PLACEHOLDER")
}

func TestValidateResolvedUnresolvedTemplate(t *testing.T) {
	v := newTestValidator(t)

	workflow := workflowDocument(workflowNode("type", "type", workflowFields("selector", "#name", "text", "{{userName}}")))

	res, err := v.ValidateResolved(context.Background(), workflow, Options{})
	if err != nil {
		t.Fatalf("validation returned error: %v", err)
	}
	if res.Valid {
		t.Fatalf("expected unresolved template to fail validation")
	}
	assertIssue(t, res.Errors, "WF_UNRESOLVED_TEMPLATE")
}

func TestValidateResolvedScenarioDestination(t *testing.T) {
	v := newTestValidator(t)

	// Navigate with destinationType=scenario should flag unresolved scenario reference
	workflow := workflowDocument(
		workflowNode("nav", "navigate", workflowFields(
			"destinationType", "scenario", "scenario", "test-app", "scenarioPath", "/dashboard",
		)),
	)

	res, err := v.ValidateResolved(context.Background(), workflow, Options{})
	if err != nil {
		t.Fatalf("validation returned error: %v", err)
	}
	if res.Valid {
		t.Fatalf("expected unresolved scenario navigation to fail validation")
	}
	assertIssue(t, res.Errors, "WF_UNRESOLVED_SCENARIO_URL")
}

func TestValidateResolvedMultipleIssues(t *testing.T) {
	v := newTestValidator(t)

	workflow := workflowDocumentWithEdges(
		[]any{
			map[string]any{"id": "e1", "source": "nav", "target": "click"},
			map[string]any{"id": "e2", "source": "click", "target": "type"},
		},
		workflowNode("nav", "navigate", workflowFields("destinationType", "url", "url", "${BASE_URL}/page")),
		workflowNode("click", "click", workflowFields("selector", "@selector/button.main")),
		workflowNode("type", "type", workflowFields("selector", "#input", "text", "@seed/test.value")),
	)

	res, err := v.ValidateResolved(context.Background(), workflow, Options{})
	if err != nil {
		t.Fatalf("validation returned error: %v", err)
	}
	if res.Valid {
		t.Fatalf("expected multiple unresolved tokens to fail validation")
	}

	// Should have at least 2 errors (placeholder and seed - selector is allowed)
	// @selector/ tokens are NOT flagged as unresolved since they're resolved at compile time
	if len(res.Errors) < 2 {
		t.Errorf("expected at least 2 errors, got %d: %+v", len(res.Errors), res.Errors)
	}

	assertIssue(t, res.Errors, "WF_UNRESOLVED_PLACEHOLDER")
	// NOTE: @selector/ is intentionally NOT checked - it's resolved at compile time by BAS compiler
	assertIssue(t, res.Errors, "WF_UNRESOLVED_SEED")
}

// ============================================================================
// Execution Mode Tests
// ============================================================================

func TestValidatorExecutionModeValidation(t *testing.T) {
	tests := []struct {
		name        string
		mode        string
		wantMode    string
		wantWarning string
		wantError   string
	}{
		{name: "observer", mode: "observer", wantMode: "observer"},
		{name: "mutating", mode: "mutating", wantMode: "mutating"},
		{name: "destructive", mode: "destructive", wantMode: "destructive"},
		{name: "missing", wantWarning: "WF_EXECUTION_MODE_MISSING"},
		{name: "invalid", mode: "yolo", wantWarning: "WF_EXECUTION_MODE_MISSING", wantError: "WF_EXECUTION_MODE_INVALID"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v := newTestValidator(t)

			metadata := map[string]any{"description": "execution mode case"}
			if tc.mode != "" {
				metadata["execution_mode"] = tc.mode
			}
			workflow := map[string]any{
				"metadata": metadata,
				"nodes": []any{map[string]any{
					"id":   "nav",
					"type": "navigate",
					"data": workflowFields("destinationType", "url", "url", "https://example.com", "label", "Go to site"),
				}},
				"edges": []any{},
			}

			res := validateWorkflow(t, v, workflow, Options{})
			if got := res.Stats.HasExecutionMode; got != (tc.wantMode != "") {
				t.Errorf("HasExecutionMode = %v, want %v", got, tc.wantMode != "")
			}
			if tc.wantMode != "" && res.Stats.ExecutionMode != tc.wantMode {
				t.Errorf("ExecutionMode = %q, want %q", res.Stats.ExecutionMode, tc.wantMode)
			}
			if tc.wantWarning != "" {
				assertIssue(t, res.Warnings, tc.wantWarning)
			}
			if tc.wantWarning == "" {
				for _, issue := range res.Warnings {
					if issue.Code == "WF_EXECUTION_MODE_MISSING" {
						t.Errorf("unexpected %s warning", issue.Code)
					}
				}
			}
			if tc.wantError != "" {
				assertIssue(t, res.Errors, tc.wantError)
			} else {
				for _, issue := range res.Errors {
					if issue.Code == "WF_EXECUTION_MODE_INVALID" {
						t.Errorf("unexpected %s error", issue.Code)
					}
				}
			}
		})
	}
}
