package review

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v5"
)

func TestReviewWorkflowSchemasEnforceEvidenceGaps(t *testing.T) {
	for _, tc := range []struct {
		name  string
		path  string
		valid map[string]any
		bad   map[string]any
	}{
		{
			name:  "independent review",
			path:  filepath.Join("..", "..", "..", ".vrooli", "agent-manager", "independent-review.json"),
			valid: independentReviewResult("capture action unavailable"),
			bad:   independentReviewResult(""),
		},
		{
			name:  "milestone review",
			path:  filepath.Join("..", "..", "..", ".vrooli", "agent-manager", "milestone-review.json"),
			valid: milestoneReviewResult("capture action unavailable"),
			bad:   milestoneReviewResult(""),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			schema := compileWorkflowOutputSchema(t, tc.path)
			if err := schema.Validate(tc.valid); err != nil {
				t.Fatalf("valid output rejected: %v", err)
			}
			if err := schema.Validate(tc.bad); err == nil {
				t.Fatal("unavailable evidence without attempted_producer was accepted")
			}
		})
	}
}

func TestIndependentReviewSchemaRequiresUnavailableEvidenceDetails(t *testing.T) {
	schema := compileWorkflowOutputSchema(t, filepath.Join("..", "..", "..", ".vrooli", "agent-manager", "independent-review.json"))
	for _, field := range []string{"attempted_producer", "unavailable_reason"} {
		for _, value := range []any{nil, "", "   "} {
			t.Run(fmt.Sprintf("%s/%v", field, value), func(t *testing.T) {
				result := independentReviewResult("test-genie")
				evidence := result["result"].(map[string]any)["handoff"].(map[string]any)["evidence"].([]any)[0].(map[string]any)
				if value == nil {
					delete(evidence, field)
				} else {
					evidence[field] = value
				}
				if err := schema.Validate(result); err == nil {
					t.Fatal("unavailable evidence lacking usable producer/reason passed the workflow schema")
				}
			})
		}
	}
}

func TestIndependentReviewSchemaRequiresOutcomeVerdictConsistency(t *testing.T) {
	schema := compileWorkflowOutputSchema(t, filepath.Join("..", "..", "..", ".vrooli", "agent-manager", "independent-review.json"))
	for _, tc := range []struct {
		outcome string
		verdict string
	}{
		{outcome: "accepted", verdict: "ready"},
		{outcome: "accepted", verdict: "ready_with_notes"},
		{outcome: "changes-requested", verdict: "needs_work"},
		{outcome: "inconclusive", verdict: "not_assessable"},
	} {
		t.Run(tc.outcome+"/"+tc.verdict, func(t *testing.T) {
			result := independentReviewResult("test-genie")
			body := result["result"].(map[string]any)
			body["outcome"] = tc.outcome
			body["handoff"].(map[string]any)["verdict"] = tc.verdict
			if err := schema.Validate(result); err != nil {
				t.Fatalf("matching output rejected: %v", err)
			}
		})
	}

	for _, outcome := range []string{"accepted", "changes-requested", "inconclusive"} {
		for _, verdict := range []string{"ready", "ready_with_notes", "needs_work", "not_assessable"} {
			if testReviewOutcomeMatchesVerdict(outcome, verdict) {
				continue
			}
			t.Run(outcome+"/"+verdict, func(t *testing.T) {
				result := independentReviewResult("test-genie")
				body := result["result"].(map[string]any)
				body["outcome"] = outcome
				body["handoff"].(map[string]any)["verdict"] = verdict
				if err := schema.Validate(result); err == nil {
					t.Fatal("contradictory outcome and verdict were accepted")
				}
			})
		}
	}
}

func TestIndependentReviewRunResultSchemaRequiresOutcomeVerdictConsistency(t *testing.T) {
	path := filepath.Join("..", "..", "..", ".vrooli", "agent-manager", "independent-review.json")
	schema := compileWorkflowRunResultSchema(t, path)
	for _, outcome := range []string{"accepted", "changes-requested", "inconclusive"} {
		for _, verdict := range []string{"ready", "ready_with_notes", "needs_work", "not_assessable"} {
			if testReviewOutcomeMatchesVerdict(outcome, verdict) {
				continue
			}
			t.Run(outcome+"/"+verdict, func(t *testing.T) {
				wrapped := independentReviewResult("test-genie")
				result := wrapped["result"].(map[string]any)
				result["outcome"] = outcome
				result["handoff"].(map[string]any)["verdict"] = verdict
				if err := schema.Validate(result); err == nil {
					t.Fatal("agent run result schema accepted contradictory outcome and verdict")
				}
			})
		}
	}
}

func compileWorkflowRunResultSchema(t *testing.T, path string) *jsonschema.Schema {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		Nodes []struct {
			Run *struct {
				ResultSpec struct {
					Schema json.RawMessage `json:"schema"`
				} `json:"resultSpec"`
			} `json:"run"`
		} `json:"nodes"`
	}
	if err := json.Unmarshal(raw, &workflow); err != nil {
		t.Fatal(err)
	}
	if len(workflow.Nodes) != 1 || workflow.Nodes[0].Run == nil {
		t.Fatal("independent review workflow must contain one run node")
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("memory://workflow-run-result.json", bytes.NewReader(workflow.Nodes[0].Run.ResultSpec.Schema)); err != nil {
		t.Fatal(err)
	}
	schema, err := compiler.Compile("memory://workflow-run-result.json")
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func compileWorkflowOutputSchema(t *testing.T, path string) *jsonschema.Schema {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		OutputSchema json.RawMessage `json:"outputSchema"`
	}
	if err := json.Unmarshal(raw, &workflow); err != nil {
		t.Fatal(err)
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("memory://workflow-output.json", bytes.NewReader(workflow.OutputSchema)); err != nil {
		t.Fatal(err)
	}
	schema, err := compiler.Compile("memory://workflow-output.json")
	if err != nil {
		t.Fatal(err)
	}
	return schema
}

func unavailableEvidence(reason string) map[string]any {
	return map[string]any{
		"id": "evidence-1", "criterion_id": "criterion-1", "type": "cli_output", "title": "capture unavailable", "description": "The registered producer could not run.", "producer": "swarm-review", "trust": "reported", "settlement": "unavailable", "unavailable_reason": "producer unavailable", "attempted_producer": reason,
	}
}

func independentReviewResult(attemptedProducer string) map[string]any {
	return map[string]any{"result": map[string]any{"outcome": "accepted", "handoff": map[string]any{
		"verdict": "ready", "agent_assessment": "Evidence is complete.", "evidence": []any{unavailableEvidence(attemptedProducer)}, "criterion_verdicts": []any{map[string]any{"criterion_id": "criterion-1", "settlement": "unavailable", "evidence_ids": []any{"evidence-1"}}}, "improvement_suggestions": []any{}, "regression_introduced": false, "notes": []any{}, "summary": "Review complete.", "disposition": map[string]any{"kind": "attention", "rationale": "Capture is unavailable.", "confidence": "low"},
	}}}
}

func milestoneReviewResult(attemptedProducer string) map[string]any {
	return map[string]any{"result": map[string]any{
		"verdict": "partial", "assessment": "Capture is unavailable.", "evidence": []any{unavailableEvidence(attemptedProducer)}, "criterion_verdicts": []any{map[string]any{"criterion": "criterion-1", "verdict": "unavailable", "evidence": []any{"evidence-1"}}}, "proposals": []any{},
	}}
}
