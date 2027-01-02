package validator

import (
	"bytes"
	"encoding/json"
	jsonschema "github.com/santhosh-tekuri/jsonschema/v5"
	"strings"
	"testing"
)

// Compile the same public schema returned by the schema service. It describes
// editor metadata independently of execution-time V2 validation.
func TestPublishedSchemaCompiles(t *testing.T) {
	provider, err := NewSchemaProvider()
	if err != nil {
		t.Fatal(err)
	}
	data, err := provider.GetFullSchema()
	if err != nil {
		t.Fatal(err)
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("workflow.schema.json", bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	if _, err := compiler.Compile("workflow.schema.json"); err != nil {
		t.Fatal(err)
	}
}

// TestSchemaProviderCreation verifies that the schema provider can be created.
func TestSchemaProviderCreation(t *testing.T) {
	provider, err := NewSchemaProvider()
	if err != nil {
		t.Fatalf("failed to create schema provider: %v", err)
	}

	schema, err := provider.GetFullSchema()
	if err != nil {
		t.Fatalf("failed to get full schema: %v", err)
	}

	if len(schema) == 0 {
		t.Error("schema is empty")
	}
}

// TestSchemaProviderFiltering verifies that schema filtering works correctly.
func TestSchemaProviderFiltering(t *testing.T) {
	provider, err := NewSchemaProvider()
	if err != nil {
		t.Fatalf("failed to create schema provider: %v", err)
	}

	// Filter to just navigate and click
	filtered, err := provider.GetFilteredSchema([]string{"navigate", "click"})
	if err != nil {
		t.Fatalf("failed to get filtered schema: %v", err)
	}

	var schema map[string]any
	if err := json.Unmarshal(filtered, &schema); err != nil {
		t.Fatalf("failed to parse filtered schema: %v", err)
	}

	definitions, ok := schema["definitions"].(map[string]any)
	if !ok {
		t.Fatal("filtered schema missing definitions")
	}

	// Should have navigateNodeData and clickNodeData
	if _, ok := definitions["navigateNodeData"]; !ok {
		t.Error("filtered schema missing navigateNodeData")
	}
	if _, ok := definitions["clickNodeData"]; !ok {
		t.Error("filtered schema missing clickNodeData")
	}

	// Should NOT have assertNodeData (not requested)
	if _, ok := definitions["assertNodeData"]; ok {
		t.Error("filtered schema should not contain assertNodeData")
	}

	// Should still have base definitions
	for _, baseDef := range []string{"position", "edge", "commonNodeFields", "resilience"} {
		if _, ok := definitions[baseDef]; !ok {
			t.Errorf("filtered schema missing base definition: %s", baseDef)
		}
	}
}

// TestGetAvailableNodeTypes verifies that the available node types list is accurate.
func TestGetAvailableNodeTypes(t *testing.T) {
	nodeTypes := GetAvailableNodeTypes()

	// Should contain all major node types
	expected := []string{"navigate", "click", "type", "assert", "wait", "screenshot", "evaluate"}
	for _, nt := range expected {
		found := false
		for _, actual := range nodeTypes {
			if actual == nt {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("missing expected node type: %s", nt)
		}
	}
}

// TestSchemaHasValidJSON verifies the embedded schema is valid JSON.
func TestSchemaHasValidJSON(t *testing.T) {
	if len(workflowSchemaBytes) == 0 {
		t.Fatal("workflow schema bytes are empty")
	}

	var schema map[string]any
	if err := json.Unmarshal(workflowSchemaBytes, &schema); err != nil {
		t.Fatalf("workflow schema is not valid JSON: %v", err)
	}

	// Verify essential top-level properties
	required := []string{"$schema", "type", "required", "properties", "definitions"}
	for _, prop := range required {
		if _, ok := schema[prop]; !ok {
			t.Errorf("schema missing required property: %s", prop)
		}
	}
}

// TestSchemaNodeDefinitionsHaveData verifies node definitions reference data correctly.
func TestSchemaNodeDefinitionsHaveData(t *testing.T) {
	var schema map[string]any
	if err := json.Unmarshal(workflowSchemaBytes, &schema); err != nil {
		t.Fatalf("failed to parse schema: %v", err)
	}

	definitions := schema["definitions"].(map[string]any)
	nodeDef := definitions["node"].(map[string]any)

	// Verify node has required fields
	required, ok := nodeDef["required"].([]any)
	if !ok {
		t.Fatal("node definition missing required array")
	}

	requiredFields := make(map[string]bool)
	for _, r := range required {
		if s, ok := r.(string); ok {
			requiredFields[s] = true
		}
	}

	for _, field := range []string{"id", "type", "data"} {
		if !requiredFields[field] {
			t.Errorf("node definition should require %s", field)
		}
	}
}

// TestSchemaAllOfConditionsAreValid verifies allOf conditions in node definition.
func TestSchemaAllOfConditionsAreValid(t *testing.T) {
	var schema map[string]any
	if err := json.Unmarshal(workflowSchemaBytes, &schema); err != nil {
		t.Fatalf("failed to parse schema: %v", err)
	}

	definitions := schema["definitions"].(map[string]any)
	nodeDef := definitions["node"].(map[string]any)

	allOf, ok := nodeDef["allOf"].([]any)
	if !ok {
		t.Skip("node definition has no allOf conditions")
	}

	seenTypes := make(map[string]bool)
	for i, cond := range allOf {
		condMap, ok := cond.(map[string]any)
		if !ok {
			t.Errorf("allOf[%d] is not an object", i)
			continue
		}

		ifClause, hasIf := condMap["if"].(map[string]any)
		thenClause, hasThen := condMap["then"].(map[string]any)

		if !hasIf || !hasThen {
			continue // Skip non-conditional entries
		}

		props, ok := ifClause["properties"].(map[string]any)
		if !ok {
			continue
		}

		typeClause, ok := props["type"].(map[string]any)
		if !ok {
			continue
		}

		constVal, ok := typeClause["const"].(string)
		if !ok {
			continue
		}

		if seenTypes[constVal] {
			t.Errorf("duplicate allOf condition for type %q", constVal)
		}
		seenTypes[constVal] = true

		// Verify then clause references a definition
		thenProps, ok := thenClause["properties"].(map[string]any)
		if !ok {
			t.Errorf("allOf condition for %q has no then.properties", constVal)
			continue
		}

		dataRef, ok := thenProps["data"].(map[string]any)
		if !ok {
			t.Errorf("allOf condition for %q has no data property", constVal)
			continue
		}

		ref, ok := dataRef["$ref"].(string)
		if !ok {
			t.Errorf("allOf condition for %q has no $ref for data", constVal)
			continue
		}

		// Verify the referenced definition exists
		expectedDef := strings.TrimPrefix(ref, "#/definitions/")
		if _, exists := definitions[expectedDef]; !exists {
			t.Errorf("allOf condition for %q references non-existent definition: %s", constVal, expectedDef)
		}
	}
}
