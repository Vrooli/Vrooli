package workflows

import (
	"strings"
	"testing"
)

func TestNormalizeModeAcceptsProtoJSONEnumNames(t *testing.T) {
	for input, want := range map[string]string{
		"EXECUTION_MODE_OBSERVER":    "observer",
		"EXECUTION_MODE_MUTATING":    "mutating",
		"EXECUTION_MODE_DESTRUCTIVE": "destructive",
	} {
		if got := normalizeMode(input); got != want {
			t.Errorf("normalizeMode(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestDecodeDefinitionAcceptsCanonicalWorkflow(t *testing.T) {
	definition, err := DecodeDefinition(map[string]any{
		"metadata": map[string]any{
			"name":           "smoke",
			"description":    "Smoke workflow.",
			"execution_mode": "observer",
		},
		"nodes": []any{},
		"edges": []any{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := definition.GetMetadata().GetName(); got != "smoke" {
		t.Fatalf("got %v, want %v", got, "smoke")
	}
}

func TestDecodeDefinitionAcceptsTypedSubflowFixtureArguments(t *testing.T) {
	// This contract is argument type preservation, independent of the node count
	// of a consumer workflow.
	definition, err := DecodeDefinitionJSON([]byte(`{"nodes":[{"id":"fixture-seed-state","action":{"type":"ACTION_TYPE_SUBFLOW","subflow":{"workflow_path":"actions/load-seed-state.json","args":{"projectId":"${@params/projectId}","enabled":true,"attempt":2}}}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(definition.GetNodes()) != 1 {
		t.Fatalf("expected 1 node, got %d", len(definition.GetNodes()))
	}
	subflow := definition.GetNodes()[0].GetAction().GetSubflow()
	if got := subflow.GetWorkflowPath(); got != "actions/load-seed-state.json" {
		t.Fatalf("got %v, want %v", got, "actions/load-seed-state.json")
	}
	if got := subflow.GetArgs()["projectId"].GetStringValue(); got != "${@params/projectId}" {
		t.Fatalf("got %v, want %v", got, "${@params/projectId}")
	}
	if !subflow.GetArgs()["enabled"].GetBoolValue() {
		t.Fatal("boolean argument lost")
	}
	if got := subflow.GetArgs()["attempt"].GetIntValue(); got != int64(2) {
		t.Fatalf("got %v, want %v", got, int64(2))
	}
}

func TestDecodeDefinitionRejectsUnknownMetadataField(t *testing.T) {
	_, err := DecodeDefinition(map[string]any{
		"metadata": map[string]any{
			"name":         "invalid",
			"requirements": []string{"REQ-1"},
		},
	})
	if err == nil || !strings.Contains(err.Error(), "unknown field \"requirements\"") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDecodeDefinitionAcceptsPersistedEnvelope(t *testing.T) {
	definition, err := DecodeDefinition(map[string]any{
		"id":          "workflow-1",
		"project_id":  "project-1",
		"folder_path": "cases",
		"created_at":  "2026-07-23T12:00:00Z",
		"metadata": map[string]any{
			"name": "catalog name", "execution_mode": "observer",
		},
		"flow_definition": map[string]any{
			"metadata": map[string]any{
				"name": "nested workflow", "description": "A valid V2 workflow.", "execution_mode": "observer",
			},
			"nodes": []any{}, "edges": []any{},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := definition.GetMetadata().GetName(); got != "nested workflow" {
		t.Fatalf("got %v, want %v", got, "nested workflow")
	}
}

func TestDecodeDefinitionRejectsUnknownFieldInsidePersistedEnvelope(t *testing.T) {
	_, err := DecodeDefinition(map[string]any{
		"created_at": "2026-07-23T12:00:00Z",
		"flow_definition": map[string]any{
			"metadata":            map[string]any{"name": "invalid"},
			"unknown_graph_field": true,
		},
	})
	if err == nil || !strings.Contains(err.Error(), "unknown field \"unknown_graph_field\"") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestResolveDocumentRejectsInvalidEnvelopeBoundary(t *testing.T) {
	_, err := ResolveDocument(map[string]any{"flow_definition": "not an object"})
	if err == nil || !strings.Contains(err.Error(), "flow_definition") {
		t.Fatalf("unexpected error: %v", err)
	}

	_, err = ResolveDocument(map[string]any{
		"metadata":        map[string]any{"execution_mode": "observer"},
		"flow_definition": map[string]any{"metadata": map[string]any{"execution_mode": "mutating"}},
	})
	if err == nil || !strings.Contains(err.Error(), "conflicts") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestEnvelopeCarriesExecutionMetadataIntoDecodedGraph(t *testing.T) {
	raw := []byte(`{"metadata":{"name":"catalog","executionMode":"mutating","labels":{"requires_confirmation":"true","routed_isolation":"true"}},"flow_definition":{"metadata":{"name":"authored","labels":{"seed":"sample"}},"nodes":[]}}`)
	def, err := DecodeDefinitionJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	m := def.GetMetadata()
	if m.GetExecutionMode().String() != "EXECUTION_MODE_MUTATING" || m.GetName() != "authored" || m.GetLabels()["seed"] != "sample" || m.GetLabels()["requires_confirmation"] != "true" || m.GetLabels()["routed_isolation"] != "true" {
		t.Fatalf("wrong execution metadata: %v", m)
	}
}

func TestEnvelopeRefusesAmbiguousSafetyDeclarations(t *testing.T) {
	for _, doc := range []string{
		`{"metadata":{"execution_mode":"observer","executionMode":"mutating"},"flow_definition":{"nodes":[]}}`,
		`{"metadata":{"execution_mode":"observer"},"flow_definition":{"metadata":{"execution_mode":2}}}`,
		`{"metadata":{"executionMode":3},"flow_definition":{"metadata":{"execution_mode":"observer"}}}`,
		`{"metadata":{"reset":"none"},"flow_definition":{"metadata":{"labels":{"reset":"full"}}}}`,
		`{"metadata":{"labels":{"requires_confirmation":false}},"flow_definition":{"nodes":[]}}`,
	} {
		if _, err := DecodeDefinitionJSON([]byte(doc)); err == nil {
			t.Fatalf("admitted ambiguous safety: %s", doc)
		}
	}
}
