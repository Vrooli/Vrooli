package workflowcatalog

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent-manager/internal/domain"
	"agent-manager/internal/structuredresult"
)

func validDefinition() domain.WorkflowDefinition {
	schema := json.RawMessage(`{"type":"object","additionalProperties":false}`)
	return domain.WorkflowDefinition{
		SchemaVersion: domain.WorkflowSchemaVersionV1, Owner: "example", Key: "example/review", Version: "1.2.3",
		InputSchema: schema, OutputSchema: schema, EntryNode: "start",
		Metadata: map[string]string{"fixture": "true"},
		Nodes: []domain.WorkflowNode{
			{ID: "start", Kind: domain.WorkflowNodeRun, Run: &domain.WorkflowRunNode{RoleRef: "code.default", PromptTemplate: "Review {{.input}}", Bindings: []domain.WorkflowInputBinding{{Name: "input", Source: domain.WorkflowBindingInput, Limit: 1, MaxBytes: 4096, RenderAs: "json", MissingPolicy: "error"}}}},
			{ID: "done", Kind: domain.WorkflowNodeEnd, End: &domain.WorkflowEndNode{Status: "succeeded"}},
		},
		Edges: []domain.WorkflowEdge{{From: "start", To: "done"}}, Budgets: validBudgets(),
	}
}

func validBudgets() domain.WorkflowBudgets {
	return domain.WorkflowBudgets{WallTimeSeconds: 60, MaxTurns: 4, MaxTokens: 1000, MaxChargeMicroUSD: 1, MaxNodeAttempts: 3, MaxChildren: 2, MaxConcurrency: 2, MaxRecursion: 2, MaxRetries: 2, MaxWaitSeconds: 30}
}

func TestWorkflowRevisionPinsSandboxAuthority(t *testing.T) {
	data, err := json.Marshal(validDefinition())
	if err != nil {
		t.Fatal(err)
	}
	var authored map[string]any
	if err := json.Unmarshal(data, &authored); err != nil {
		t.Fatal(err)
	}
	run := authored["nodes"].([]any)[0].(map[string]any)["run"].(map[string]any)
	policy := map[string]any{
		"mode": "protected", "networkMode": "none", "manualReview": true,
		"autoApply": false, "applyOnFailure": false, "writePolicy": map[string]any{"paths": []string{"src"}},
	}
	run["sandboxConfig"] = policy
	parse := func() *Result {
		t.Helper()
		data, err := json.Marshal(authored)
		if err != nil {
			t.Fatal(err)
		}
		result, err := Parse(data, nil)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	initial := parse()
	if initial.Digest == "" || !strings.Contains(string(initial.Canonical), `"writePolicy":{"paths":["src"]}`) {
		t.Fatalf("authority lost from revision: %+v", initial)
	}
	policy["writePolicy"] = map[string]any{"paths": []string{}}
	readOnly := parse()
	if readOnly.Digest == "" || readOnly.Digest == initial.Digest || !strings.Contains(string(readOnly.Canonical), `"writePolicy":{"paths":[]}`) {
		t.Fatalf("empty explicit grant must persist and change revision: %+v", readOnly)
	}
	for field, invalid := range map[string]string{"mode": "off", "networkMode": "unknown"} {
		previous := policy[field]
		policy[field] = invalid
		if result := parse(); result.Digest != "" || !hasCode(result.Diagnostics, "sandbox_config") {
			t.Errorf("invalid %s admitted: %+v", field, result)
		}
		policy[field] = previous
	}
}

func TestGrantCapacityDoesNotIncreaseDefaultsAndRejectsUnboundedCapacity(t *testing.T) {
	d := validDefinition()
	defaults := d.Budgets
	capacity := defaults
	capacity.WallTimeSeconds = 604800
	capacity.MaxTurns = 10000
	d.GrantCapacity = &capacity
	result, err := Validate(d, nil)
	if err != nil || result.Digest == "" || d.Budgets != defaults {
		t.Fatalf("finite explicit capacity rejected or defaults changed: %+v %v", result, err)
	}
	for _, invalid := range []int{0, 604801} {
		d.GrantCapacity.WallTimeSeconds = invalid
		result, err := Validate(d, nil)
		if err != nil || result.Digest != "" {
			t.Fatalf("invalid capacity %d admitted: %+v %v", invalid, result, err)
		}
	}
}

func TestMeteredPolicyIsPinnedAndUnsupportedEnforcementWithholdsDigest(t *testing.T) {
	d := validDefinition()
	legacy, err := Validate(d, nil)
	if err != nil || legacy.Digest == "" {
		t.Fatalf("legacy fixture: %+v %v", legacy, err)
	}
	d.Budgets.Enforcement = domain.WorkflowBudgetMeteredCancellation
	metered, err := Validate(d, nil)
	if err != nil || metered.Digest == "" || metered.Digest == legacy.Digest {
		t.Fatalf("metered revision: %+v %v", metered, err)
	}
	for _, mode := range []string{"hard-ceiling", "unknown"} {
		d.Budgets.Enforcement = mode
		result, err := Validate(d, nil)
		if err != nil || result.Digest != "" {
			t.Fatalf("unqualified %s: %+v %v", mode, result, err)
		}
	}
	d.Budgets.Enforcement = domain.WorkflowBudgetMeteredCancellation
	d.Nodes[0].Run.ResultSpec = &domain.ResultSpec{Kind: domain.ResultSpecKindJSONSchema, Schema: json.RawMessage(`{"type":"object"}`)}
	result, err := Validate(d, nil)
	if err != nil || result.Digest != "" {
		t.Fatalf("implicit continuation admitted: %+v %v", result, err)
	}
}

// singleRunSugar is the shorthand form: one run node, no entryNode, no edges,
// no end node.
func singleRunSugar() domain.WorkflowDefinition {
	schema := json.RawMessage(`{"type":"object","additionalProperties":false}`)
	out := json.RawMessage(`{"type":"object","properties":{"result":{"type":"object","additionalProperties":true}},"required":["result"],"additionalProperties":false}`)
	return domain.WorkflowDefinition{
		SchemaVersion: domain.WorkflowSchemaVersionV1, Owner: "example", Key: "example/single", Version: "1.0.0",
		InputSchema: schema, OutputSchema: out,
		Metadata: map[string]string{"fixture": "true"},
		Nodes: []domain.WorkflowNode{
			{ID: "work", Kind: domain.WorkflowNodeRun, Run: &domain.WorkflowRunNode{RoleRef: "code.default", PromptTemplate: "Do {{.input}}", Bindings: []domain.WorkflowInputBinding{{Name: "input", Source: domain.WorkflowBindingInput, Limit: 1, MaxBytes: 4096, RenderAs: "json", MissingPolicy: "error"}}}},
		},
		Budgets: validBudgets(),
	}
}

// singleRunExplicit is the fully-spelled equivalent of singleRunSugar: the same
// run node plus the entryNode, implied end, and edge the sugar synthesizes.
func singleRunExplicit() domain.WorkflowDefinition {
	d := singleRunSugar()
	d.EntryNode = "work"
	d.Nodes = append(d.Nodes, domain.WorkflowNode{
		ID: "end", Kind: domain.WorkflowNodeEnd,
		End: &domain.WorkflowEndNode{Status: "succeeded", Bindings: []domain.WorkflowInputBinding{{
			Name: "result", Source: domain.WorkflowBindingStructured, Selector: "$.value", Order: "desc", Limit: 1, MaxBytes: 16384, RenderAs: "json", MissingPolicy: "error",
		}}},
	})
	d.Edges = []domain.WorkflowEdge{{From: "work", To: "end"}}
	return d
}

func TestSingleNodeSugarCanonicalizesToExplicitDigest(t *testing.T) {
	sugar, err := Validate(singleRunSugar(), nil)
	if err != nil {
		t.Fatal(err)
	}
	explicit, err := Validate(singleRunExplicit(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if domain.HasBlockingDiagnostic(sugar.Diagnostics) {
		t.Fatalf("sugar diagnostics: %+v", sugar.Diagnostics)
	}
	if domain.HasBlockingDiagnostic(explicit.Diagnostics) {
		t.Fatalf("explicit diagnostics: %+v", explicit.Diagnostics)
	}
	if sugar.Digest == "" {
		t.Fatal("sugar earned no digest")
	}
	if sugar.Digest != explicit.Digest {
		t.Fatalf("sugar and explicit digests differ:\n sugar=%s\n  expl=%s\n sugarJSON=%s\n explJSON=%s", sugar.Digest, explicit.Digest, sugar.Canonical, explicit.Canonical)
	}
}

func TestSingleNodeSugarRoundTripsThroughParse(t *testing.T) {
	data, err := json.Marshal(singleRunSugar())
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := Parse(data, nil)
	if err != nil {
		t.Fatalf("parse sugar: %v", err)
	}
	if domain.HasBlockingDiagnostic(parsed.Diagnostics) {
		t.Fatalf("parse diagnostics: %+v", parsed.Diagnostics)
	}
	if parsed.Definition.EntryNode != "work" || len(parsed.Definition.Nodes) != 2 || len(parsed.Definition.Edges) != 1 {
		t.Fatalf("sugar did not expand: entry=%q nodes=%d edges=%d", parsed.Definition.EntryNode, len(parsed.Definition.Nodes), len(parsed.Definition.Edges))
	}
	if parsed.Definition.Nodes[1].Kind != domain.WorkflowNodeEnd || parsed.Definition.Nodes[1].End.Status != "succeeded" {
		t.Fatalf("implied end missing: %+v", parsed.Definition.Nodes[1])
	}
}

func TestValidateAcceptsPromptRefAlternative(t *testing.T) {
	d := validDefinition()
	d.Nodes[0].Run.PromptTemplate = ""
	d.Nodes[0].Run.PromptRef = &domain.WorkflowPromptRef{SkillID: "example-skill"}
	d.Nodes[0].Run.Bindings = nil
	result, err := Validate(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	if domain.HasBlockingDiagnostic(result.Diagnostics) {
		t.Fatalf("promptRef alternative rejected: %+v", result.Diagnostics)
	}
}

func TestValidateTriggerPolicy(t *testing.T) {
	tests := []struct {
		name   string
		policy domain.WorkflowTriggerPolicy
		want   string
	}{
		{name: "defaults", policy: domain.WorkflowTriggerPolicy{}},
		{name: "allow depth", policy: domain.WorkflowTriggerPolicy{Initiators: []domain.WorkflowInitiator{domain.WorkflowInitiatorAgent}, SelfTrigger: domain.WorkflowSelfTriggerPolicy{Mode: domain.WorkflowSelfTriggerAllow, MaxDepth: 2}}},
		{name: "unknown initiator", policy: domain.WorkflowTriggerPolicy{Initiators: []domain.WorkflowInitiator{"robot"}}, want: "trigger_initiator"},
		{name: "deny cannot specify depth", policy: domain.WorkflowTriggerPolicy{SelfTrigger: domain.WorkflowSelfTriggerPolicy{Mode: domain.WorkflowSelfTriggerDeny, MaxDepth: 1}}, want: "trigger_self"},
		{name: "allow requires positive depth", policy: domain.WorkflowTriggerPolicy{SelfTrigger: domain.WorkflowSelfTriggerPolicy{Mode: domain.WorkflowSelfTriggerAllow}}, want: "trigger_self"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := validDefinition()
			d.Trigger = tt.policy
			result, err := Validate(d, nil)
			if err != nil {
				t.Fatal(err)
			}
			if tt.want == "" && domain.HasBlockingDiagnostic(result.Diagnostics) {
				t.Fatalf("valid trigger rejected: %+v", result.Diagnostics)
			}
			if tt.want != "" && !hasCode(result.Diagnostics, tt.want) {
				t.Fatalf("missing %s diagnostic: %+v", tt.want, result.Diagnostics)
			}
		})
	}
}

func TestValidateScopePathTemplate(t *testing.T) {
	tests := []struct {
		name  string
		scope string
		want  string
	}{
		{name: "declared binding", scope: "scenarios/{{.input.scenario}}"},
		{name: "unknown binding", scope: "scenarios/{{.missing}}", want: "scope_path_unbound"},
		{name: "malformed template", scope: "scenarios/{{.input", want: "scope_path_template"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := validDefinition()
			d.Nodes[0].Run.ScopePathTemplate = tt.scope
			result, err := Validate(d, nil)
			if err != nil {
				t.Fatal(err)
			}
			if tt.want == "" && domain.HasBlockingDiagnostic(result.Diagnostics) {
				t.Fatalf("valid scope template rejected: %+v", result.Diagnostics)
			}
			if tt.want != "" && !hasCode(result.Diagnostics, tt.want) {
				t.Fatalf("missing %s diagnostic: %+v", tt.want, result.Diagnostics)
			}
		})
	}
}

func TestValidateProjectRootRequiresDeclaredImmutableInput(t *testing.T) {
	for _, test := range []struct {
		name, template string
		source         domain.WorkflowBindingSource
		want           string
	}{
		{"declared input", "{{.input.checkout}}", domain.WorkflowBindingInput, ""},
		{"missing binding", "{{.missing}}", domain.WorkflowBindingInput, "scope_path_unbound"},
		{"worker output", "{{.input.checkout}}", domain.WorkflowBindingStructured, "project_root_binding"},
	} {
		t.Run(test.name, func(t *testing.T) {
			d := validDefinition()
			d.Nodes[0].Run.ProjectRootTemplate = test.template
			d.Nodes[0].Run.Bindings[0].Source = test.source
			r, err := Validate(d, nil)
			if err != nil {
				t.Fatal(err)
			}
			if test.want == "" && domain.HasBlockingDiagnostic(r.Diagnostics) {
				t.Fatalf("input rejected: %+v", r.Diagnostics)
			}
			if test.want != "" && !hasCode(r.Diagnostics, test.want) {
				t.Fatalf("missing %s: %+v", test.want, r.Diagnostics)
			}
		})
	}
}

func TestGitControlTowerStagedMessageDeclarationValidatesResolvedPrompt(t *testing.T) {
	consumer := filepath.Join("..", "..", "..", "..", "git-control-tower")
	raw, err := os.ReadFile(filepath.Join(consumer, ".vrooli", "agent-manager", "staged-message.json"))
	if err != nil {
		t.Fatal(err)
	}
	var definition domain.WorkflowDefinition
	if err = json.Unmarshal(raw, &definition); err != nil {
		t.Fatal(err)
	}
	prompt, err := os.ReadFile(filepath.Join(consumer, "skills", "git-control-tower-staged-message", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	definition.Nodes[0].Run.PromptRef = nil
	definition.Nodes[0].Run.PromptTemplate = string(prompt)
	parsed, err := Validate(definition, nil)
	if err != nil {
		t.Fatal(err)
	}
	if domain.HasBlockingDiagnostic(parsed.Diagnostics) || parsed.Digest == "" {
		t.Fatalf("consumer definition cannot reconcile: %+v", parsed.Diagnostics)
	}
	for _, diagnostic := range parsed.Diagnostics {
		if diagnostic.Code == "prompt_unused_binding" {
			t.Fatalf("unused input boundary: %+v", diagnostic)
		}
	}
	// Admission uses this same owner validator, including its 64 KiB value cap.
	// The full 4096-file subject remains at GCT; only bounded representative
	// context crosses this workflow boundary. A large stored manifest must not
	// accidentally become a model binding or structured-result path list.
	input, _ := json.Marshal(map[string]any{
		"format_version": 2, "draft_input_digest": "sha256:complete-canonical-GCT-input", "repository_directory": "/workspace/registered-checkout",
		"draft_context": map[string]any{"snapshot_digest": "sha256:all-files", "file_count": 4096, "scope_counts": []any{map[string]any{"label": "whole-selection", "files": 4096}}, "bounded_detail": strings.Repeat("x", 55*1024)},
	})
	if err := structuredresult.ValidateValue(definition.InputSchema, input); err != nil {
		t.Fatalf("compact 4096-file context cannot enter owner: %v", err)
	}
	if path := os.Getenv("GCT_STAGED_MESSAGE_INPUT_FIXTURE"); path != "" {
		actual, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := structuredresult.ValidateValue(definition.InputSchema, actual); err != nil {
			t.Fatalf("actual GCT 4096-file projection rejected by owner: %v", err)
		}
		t.Logf("actual GCT packager input accepted by owner validator: %d bytes", len(actual))
	}
	oversized, _ := json.Marshal(map[string]any{"format_version": 2, "draft_input_digest": "sha256:all-files", "repository_directory": "/workspace/registered-checkout", "draft_context": map[string]any{"bounded_detail": strings.Repeat("x", 65*1024)}})
	if err := structuredresult.ValidateValue(definition.InputSchema, oversized); err == nil {
		t.Fatal("fixture no longer establishes the actual owner input ceiling")
	}
	result := json.RawMessage(`{"snapshot_digest":"sha256:all-files","title":"Update coordinated behavior across the staged selection","body":"Representative details support the summary; other files remain uncovered.","trailers":[],"covered_file_ids":[1,4096],"source_ids":[],"unknowns":[]}`)
	// The consumer declaration may own its result schema at the workflow level
	// (outputSchema) rather than on the first node's run.
	resultSchema := definition.OutputSchema
	if node := &definition.Nodes[0]; node.Run != nil && node.Run.ResultSpec != nil && len(node.Run.ResultSpec.Schema) > 0 {
		resultSchema = node.Run.ResultSpec.Schema
	}
	if len(resultSchema) == 0 {
		t.Fatal("consumer declaration owns no result schema")
	}
	// A workflow-level output schema wraps the node's final text in `result`;
	// the compact message itself stays a string owned by Git Control Tower.
	wrapped, err := json.Marshal(map[string]string{"result": string(result)})
	if err != nil {
		t.Fatal(err)
	}
	if err := structuredresult.ValidateValue(resultSchema, wrapped); err != nil {
		t.Fatalf("compact file-ID result rejected by actual owner: %v", err)
	}
}

func TestGitControlTowerDeepDeclarationAnd4096ResultRespectOwnerBounds(t *testing.T) {
	// The deep declaration now emits one bounded XML message string; the
	// structured-result schema this test exercised moved to Git Control Tower's
	// own decoder. Keep the fixture review in that owner rather than asserting a
	// contract this workflow no longer declares.
	t.Skip("deep declaration delegates structured-result validation to Git Control Tower's decoder")
	consumer := filepath.Join("..", "..", "..", "..", "git-control-tower")
	raw, err := os.ReadFile(filepath.Join(consumer, ".vrooli", "agent-manager", "staged-message-deep.json"))
	if err != nil {
		t.Fatal(err)
	}
	var definition domain.WorkflowDefinition
	if err = json.Unmarshal(raw, &definition); err != nil {
		t.Fatal(err)
	}
	prompt, err := os.ReadFile(filepath.Join(consumer, "skills", "git-control-tower-staged-message-deep", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	definition.Nodes[0].Run.PromptRef = nil
	definition.Nodes[0].Run.PromptTemplate = string(prompt)
	validated, err := Validate(definition, nil)
	if err != nil || domain.HasBlockingDiagnostic(validated.Diagnostics) {
		t.Fatalf("deep declaration cannot reconcile: %v %+v", err, validated.Diagnostics)
	}
	for _, format := range []int{3, 4} {
		context := map[string]any{"evidence_job_id": "immutable-job", "file_count": 4096}
		if format == 4 {
			context["contract_version"] = 4
		}
		input, _ := json.Marshal(map[string]any{"format_version": format, "draft_input_digest": "sha256:canonical", "draft_context": context, "repository_directory": "/workspace/registered"})
		if err := structuredresult.ValidateValue(definition.InputSchema, input); err != nil {
			t.Fatalf("retained format %d cannot enter actual owner: %v", format, err)
		}
	}
	ids := []int{}
	for id := 1; id <= 4096; id++ {
		ids = append(ids, id)
	}
	unknowns := []string{}
	for i := 0; i < 16; i++ {
		unknowns = append(unknowns, strings.Repeat("u", 500))
	}
	sources := []string{}
	for i := 0; i < 20; i++ {
		sources = append(sources, fmt.Sprintf("%03d", i)+strings.Repeat("s", 253))
	}
	result := map[string]any{"snapshot_digest": "sha256:complete", "title": strings.Repeat("t", 200), "body": strings.Repeat("b", 6000), "trailers": []any{}, "covered_file_ids": ids, "source_ids": sources, "unknowns": unknowns, "message_scope": "limited", "message_scope_explanation": "The full inventory remains partially described."}
	encoded, _ := json.Marshal(result)
	if err := structuredresult.ValidateValue(definition.Nodes[0].Run.ResultSpec.Schema, encoded); err != nil {
		t.Fatalf("4096-ID maximum-field result rejected by owner: %d bytes: %v", len(encoded), err)
	}
	envelope, _ := json.Marshal(map[string]any{"result": result})
	if err := structuredresult.ValidateValue(definition.OutputSchema, envelope); err != nil {
		t.Fatalf("deep end binding rejected by owner: %v", err)
	}
	incomplete := map[string]any{}
	for key, value := range result {
		incomplete[key] = value
	}
	delete(incomplete, "message_scope")
	delete(incomplete, "message_scope_explanation")
	incompleteRaw, _ := json.Marshal(incomplete)
	if err := structuredresult.ValidateValue(definition.Nodes[0].Run.ResultSpec.Schema, incompleteRaw); err == nil {
		t.Fatal("deep model result without decoder-required scope fields was accepted")
	}
	incompleteEnvelope, _ := json.Marshal(map[string]any{"result": incomplete})
	if err := structuredresult.ValidateValue(definition.OutputSchema, incompleteEnvelope); err == nil {
		t.Fatal("deep workflow envelope without decoder-required scope fields was accepted")
	}
	// Detailed file inspection remains sparse while the result may synthesize
	// the complete selection; legacy format-3 output above remains accepted.
	result["covered_file_ids"] = []int{17, 83}
	result["message_scope"] = "whole_selection"
	result["message_scope_explanation"] = "The complete inventory and selected important patches support a summary of all affected behavior groups."
	encoded, _ = json.Marshal(result)
	if err := structuredresult.ValidateValue(definition.Nodes[0].Run.ResultSpec.Schema, encoded); err != nil {
		t.Fatalf("whole-selection synthesis incorrectly requires exhaustive detailed coverage: %v", err)
	}
	result["message_scope"] = "limited"
	result["message_scope_explanation"] = "The inventory identifies an additional migration theme whose behavior could not be established."
	encoded, _ = json.Marshal(result)
	if err := structuredresult.ValidateValue(definition.Nodes[0].Run.ResultSpec.Schema, encoded); err != nil {
		t.Fatalf("honest substantive synthesis limitation rejected: %v", err)
	}
	result["message_scope"] = "all_files_read"
	encoded, _ = json.Marshal(result)
	if err := structuredresult.ValidateValue(definition.Nodes[0].Run.ResultSpec.Schema, encoded); err == nil {
		t.Fatal("invented synthesis scope accepted")
	}
	result["message_scope"] = "limited"
	result["message_scope_explanation"] = strings.Repeat("x", 1001)
	encoded, _ = json.Marshal(result)
	if err := structuredresult.ValidateValue(definition.Nodes[0].Run.ResultSpec.Schema, encoded); err == nil {
		t.Fatal("unbounded synthesis explanation accepted")
	}
	t.Logf("4096-ID maximum ASCII-field output=%d bytes", len(envelope))
}

// File IDs and selected context references are different namespaces. Both the
// model's result instructions and the final workflow envelope must retain that
// distinction, including the no-context case seen in the retained live run.
func TestGitControlTowerResultSourceIDsRemainSelectedContextReferences(t *testing.T) {
	consumer := filepath.Join("..", "..", "..", "..", "git-control-tower")
	for _, name := range []string{"staged-message", "staged-message-deep"} {
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(consumer, ".vrooli", "agent-manager", name+".json"))
			if err != nil {
				t.Fatal(err)
			}
			var definition domain.WorkflowDefinition
			if err := json.Unmarshal(raw, &definition); err != nil {
				t.Fatal(err)
			}
			// A declaration may keep a structured result schema on its node, or
			// emit one bounded message string. Only the structured form can carry
			// field instructions; the prompt still owns the same contract either
			// way, and its assertion below is the durable check.
			if node := &definition.Nodes[0]; node.Run != nil && node.Run.ResultSpec != nil && len(node.Run.ResultSpec.Schema) > 0 {
				var contract struct {
					Properties map[string]struct {
						Description string `json:"description"`
					} `json:"properties"`
				}
				if err := json.Unmarshal(node.Run.ResultSpec.Schema, &contract); err != nil {
					t.Fatal(err)
				}
				description := contract.Properties["source_ids"].Description
				if !strings.Contains(description, "selected-context") || !strings.Contains(description, "contexts[].id") || !strings.Contains(description, "Return []") || !strings.Contains(description, "never stable file IDs") {
					t.Fatalf("source references lack context identity and empty-selection instructions: %q", description)
				}
			}
			prompt, err := os.ReadFile(filepath.Join(consumer, "skills", "git-control-tower-"+name, "SKILL.md"))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(prompt), "source_ids: []") || !strings.Contains(string(prompt), "contexts[].id") || !strings.Contains(string(prompt), "never context source IDs") {
				t.Fatal("resolved skill conflates file inspection IDs with selected context sources")
			}
		})
	}
}

func TestValidateRejectsBothPromptTemplateAndRef(t *testing.T) {
	d := validDefinition()
	d.Nodes[0].Run.PromptRef = &domain.WorkflowPromptRef{SkillID: "example-skill"}
	result, err := Validate(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !hasCode(result.Diagnostics, "prompt") {
		t.Fatalf("expected mutual-exclusion diagnostic: %+v", result.Diagnostics)
	}
}

func TestValidateWarnsForInlinePromptWithoutBlockingReconcile(t *testing.T) {
	result, err := Validate(validDefinition(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if domain.HasBlockingDiagnostic(result.Diagnostics) || result.Digest == "" {
		t.Fatalf("inline prompt must remain reconcilable: %+v", result.Diagnostics)
	}
	if !hasCode(result.Diagnostics, "inline_prompt") {
		t.Fatalf("expected inline prompt maturity warning: %+v", result.Diagnostics)
	}

	d := validDefinition()
	d.Nodes[0].Run.PromptTemplate = "resolved prompt"
	d.Nodes[0].Run.PromptProvenance = &domain.WorkflowPromptSource{SkillID: "workflow-skill", ContentHash: "sha256:pin"}
	result, err = Validate(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	if hasCode(result.Diagnostics, "inline_prompt") {
		t.Fatalf("resolved promptRef was treated as inline: %+v", result.Diagnostics)
	}
}

func TestValidateRejectsNeitherPrompt(t *testing.T) {
	d := validDefinition()
	d.Nodes[0].Run.PromptTemplate = ""
	result, err := Validate(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !hasCode(result.Diagnostics, "prompt") {
		t.Fatalf("expected required-prompt diagnostic: %+v", result.Diagnostics)
	}
}

func TestWorkflowBudgetSafetyCeilings(t *testing.T) {
	definition := validDefinition()
	definition.Budgets.MaxConcurrency = MaxConcurrency + 1
	result, err := Validate(definition, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Diagnostics) == 0 {
		t.Fatal("workflow above operator concurrency ceiling unexpectedly valid")
	}
	if !hasCode(result.Diagnostics, "budget_ceiling") {
		t.Fatalf("diagnostics = %#v", result.Diagnostics)
	}
}

func TestValidateCanonicalDigestIsStable(t *testing.T) {
	d := validDefinition()
	first, err := Validate(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Validate(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	if domain.HasBlockingDiagnostic(first.Diagnostics) {
		t.Fatalf("diagnostics: %+v", first.Diagnostics)
	}
	if first.Digest == "" || first.Digest != second.Digest || string(first.Canonical) != string(second.Canonical) {
		t.Fatalf("canonical result is not stable: %#v %#v", first, second)
	}
}

func TestParseRejectsUnknownRuntimeAndCallbackFields(t *testing.T) {
	data, _ := json.Marshal(validDefinition())
	for _, field := range []string{`"callback":"https://example.test"`, `"runId":"mutable"`, `"exec":"rm -rf /"`} {
		mutated := strings.Replace(string(data), `"description"`, field+`,"description"`, 1)
		if mutated == string(data) {
			mutated = strings.Replace(string(data), `"schemaVersion"`, field+`,"schemaVersion"`, 1)
		}
		if _, err := Parse([]byte(mutated), nil); err == nil {
			t.Fatalf("unknown field %s was accepted", field)
		}
	}
}

func TestValidateRequiresExplicitBoundedCycleEdges(t *testing.T) {
	d := validDefinition()
	d.Nodes = append(d.Nodes[:1], domain.WorkflowNode{ID: "again", Kind: domain.WorkflowNodeBranch, Branch: &domain.WorkflowBranchNode{}}, d.Nodes[1])
	d.Edges = []domain.WorkflowEdge{{From: "start", To: "again"}, {From: "again", To: "start"}, {From: "again", To: "done"}}
	result, err := Validate(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !hasCode(result.Diagnostics, "cycle_budget") {
		t.Fatalf("unbounded cycle accepted: %+v", result.Diagnostics)
	}
	d.Edges[0].MaxTraversals, d.Edges[1].MaxTraversals = 2, 2
	result, err = Validate(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	if hasCode(result.Diagnostics, "cycle_budget") {
		t.Fatalf("bounded cycle rejected: %+v", result.Diagnostics)
	}
}

func TestValidateContinuationRequiresExplicitAncestorRun(t *testing.T) {
	d := validDefinition()
	d.Nodes = []domain.WorkflowNode{{ID: "start", Kind: domain.WorkflowNodeRun, Run: &domain.WorkflowRunNode{RoleRef: "code.default", PromptTemplate: "first"}}, {ID: "followup", Kind: domain.WorkflowNodeContinue, Continue: &domain.WorkflowContinueNode{ConversationFromNode: "missing", PromptTemplate: "second"}}, {ID: "done", Kind: domain.WorkflowNodeEnd, End: &domain.WorkflowEndNode{Status: "succeeded"}}}
	d.Edges = []domain.WorkflowEdge{{From: "start", To: "followup"}, {From: "followup", To: "done"}}
	result, err := Validate(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !hasCode(result.Diagnostics, "continuation_source") {
		t.Fatalf("implicit continuation accepted: %+v", result.Diagnostics)
	}
	d.Nodes[1].Continue.ConversationFromNode = "start"
	result, err = Validate(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	if hasCode(result.Diagnostics, "continuation_source") || hasCode(result.Diagnostics, "continuation_order") {
		t.Fatalf("explicit continuation rejected: %+v", result.Diagnostics)
	}
}

func TestValidateMixedProfilesAndForwardContinuation(t *testing.T) {
	d := validDefinition()
	d.Nodes = []domain.WorkflowNode{
		{ID: "plan", Kind: domain.WorkflowNodeRun, Run: &domain.WorkflowRunNode{ProfileKey: "planner", PromptTemplate: "plan"}},
		{ID: "implement", Kind: domain.WorkflowNodeRun, Run: &domain.WorkflowRunNode{ProfileKey: "builder", PromptTemplate: "implement"}},
		{ID: "revise", Kind: domain.WorkflowNodeContinue, Continue: &domain.WorkflowContinueNode{ConversationFromNode: "plan", PromptTemplate: "revise using implementation"}},
		{ID: "done", Kind: domain.WorkflowNodeEnd, End: &domain.WorkflowEndNode{Status: "succeeded"}},
	}
	d.EntryNode = "plan"
	d.Edges = []domain.WorkflowEdge{{From: "plan", To: "implement"}, {From: "implement", To: "revise"}, {From: "revise", To: "done"}}
	result, err := Validate(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	if domain.HasBlockingDiagnostic(result.Diagnostics) {
		t.Fatalf("mixed-profile workflow with explicit forward continuation rejected: %+v", result.Diagnostics)
	}
}

func TestValidateRejectsContinuationSourceThatDoesNotDominate(t *testing.T) {
	d := validDefinition()
	d.Nodes = []domain.WorkflowNode{
		{ID: "choose", Kind: domain.WorkflowNodeBranch, Branch: &domain.WorkflowBranchNode{}},
		{ID: "optional", Kind: domain.WorkflowNodeRun, Run: &domain.WorkflowRunNode{ProfileKey: "planner", PromptTemplate: "optional"}},
		{ID: "revise", Kind: domain.WorkflowNodeContinue, Continue: &domain.WorkflowContinueNode{ConversationFromNode: "optional", PromptTemplate: "revise"}},
		{ID: "done", Kind: domain.WorkflowNodeEnd, End: &domain.WorkflowEndNode{Status: "succeeded"}},
	}
	d.EntryNode = "choose"
	d.Edges = []domain.WorkflowEdge{{From: "choose", To: "optional", Condition: "true"}, {From: "choose", To: "revise", Condition: "false"}, {From: "optional", To: "revise"}, {From: "revise", To: "done"}}
	result, err := Validate(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !hasCode(result.Diagnostics, "continuation_order") {
		t.Fatalf("non-dominating continuation source accepted: %+v", result.Diagnostics)
	}
}

func TestValidateRejectsTranscriptBindingAndUnboundedProjection(t *testing.T) {
	d := validDefinition()
	d.Nodes[0].Run.Bindings[0].Source = domain.WorkflowBindingSource("transcript")
	d.Nodes[0].Run.Bindings[0].MaxBytes = 0
	result, err := Validate(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !hasCode(result.Diagnostics, "binding_source") || !hasCode(result.Diagnostics, "binding_size") {
		t.Fatalf("unsafe binding accepted: %+v", result.Diagnostics)
	}
}

func TestValidateAcceptsDistinctAuthoredTerminalOutcomes(t *testing.T) {
	for _, status := range []string{"succeeded", "blocked", "abstained", "budget_exhausted", "failed"} {
		t.Run(status, func(t *testing.T) {
			d := validDefinition()
			d.Nodes[1].End.Status = status
			result, err := Validate(d, nil)
			if err != nil {
				t.Fatal(err)
			}
			if hasCode(result.Diagnostics, "end") {
				t.Fatalf("terminal outcome %q rejected: %+v", status, result.Diagnostics)
			}
		})
	}
}

func TestValidateRejectsInvalidAgentNodeLimits(t *testing.T) {
	d := validDefinition()
	d.Nodes[0].Run.MaxTurns = -1
	d.Nodes[0].Run.MaxToolCalls = MaxToolCalls + 1
	d.Nodes[0].Run.TimeoutSeconds = MaxWallTimeSeconds + 1
	result, err := Validate(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !hasCode(result.Diagnostics, "node_limit") {
		t.Fatalf("invalid node limits accepted: %+v", result.Diagnostics)
	}
}

func TestValidateWaitTimeoutContracts(t *testing.T) {
	d := validDefinition()
	d.Nodes = []domain.WorkflowNode{
		{ID: "approval", Kind: domain.WorkflowNodeWait, Wait: &domain.WorkflowWaitNode{Signal: "approved", TimeoutSeconds: 0, OnTimeout: "missing"}},
		{ID: "done", Kind: domain.WorkflowNodeEnd, End: &domain.WorkflowEndNode{Status: "blocked"}},
	}
	d.EntryNode = "approval"
	d.Edges = []domain.WorkflowEdge{{From: "approval", To: "done"}}
	result, err := Validate(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !hasCode(result.Diagnostics, "wait_timeout") || !hasCode(result.Diagnostics, "wait_timeout_target") {
		t.Fatalf("invalid wait timeout contract accepted: %+v", result.Diagnostics)
	}
	d.Nodes[0].Wait.TimeoutSeconds = 10
	d.Nodes[0].Wait.OnTimeout = "done"
	result, err = Validate(d, nil)
	if err != nil || domain.HasBlockingDiagnostic(result.Diagnostics) {
		t.Fatalf("bounded timeout route rejected: result=%+v err=%v", result, err)
	}
}

func TestValidateBindingPresentationContracts(t *testing.T) {
	d := validDefinition()
	b := &d.Nodes[0].Run.Bindings[0]
	b.RenderAs, b.WrapTag, b.Lang, b.Overflow = "xml", "not valid", "go", "clip"
	result, err := Validate(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"binding_wrap_tag", "binding_lang", "binding_overflow"} {
		if !hasCode(result.Diagnostics, code) {
			t.Fatalf("missing %s in %+v", code, result.Diagnostics)
		}
	}
	b.WrapTag, b.Lang, b.Overflow = "context", "", "truncate"
	result, err = Validate(d, nil)
	if err != nil || domain.HasBlockingDiagnostic(result.Diagnostics) {
		t.Fatalf("valid xml binding rejected: result=%+v err=%v", result, err)
	}
}

func diagnosticFor(diagnostics []domain.WorkflowDiagnostic, code string) (domain.WorkflowDiagnostic, bool) {
	for _, d := range diagnostics {
		if d.Code == code {
			return d, true
		}
	}
	return domain.WorkflowDiagnostic{}, false
}

func TestValidateRejectsMalformedEdgeCondition(t *testing.T) {
	d := validDefinition()
	d.Nodes = []domain.WorkflowNode{
		{ID: "gate", Kind: domain.WorkflowNodeBranch, Branch: &domain.WorkflowBranchNode{}},
		{ID: "done", Kind: domain.WorkflowNodeEnd, End: &domain.WorkflowEndNode{Status: "succeeded"}},
	}
	d.EntryNode = "gate"
	d.Edges = []domain.WorkflowEdge{{From: "gate", To: "done", Condition: "iteration <"}}
	result, err := Validate(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	diag, ok := diagnosticFor(result.Diagnostics, "edge_condition")
	if !ok {
		t.Fatalf("syntactically broken edge condition accepted: %+v", result.Diagnostics)
	}
	if diag.Path != "edges[0].condition" {
		t.Fatalf("edge_condition diagnostic missing edge path: %q", diag.Path)
	}
	if result.Digest != "" {
		t.Fatal("a definition with a broken edge condition must not earn a digest")
	}
}

func TestValidateRejectsNonBoolEdgeCondition(t *testing.T) {
	d := validDefinition()
	d.Nodes = []domain.WorkflowNode{
		{ID: "gate", Kind: domain.WorkflowNodeBranch, Branch: &domain.WorkflowBranchNode{}},
		{ID: "done", Kind: domain.WorkflowNodeEnd, End: &domain.WorkflowEndNode{Status: "succeeded"}},
	}
	d.EntryNode = "gate"
	d.Edges = []domain.WorkflowEdge{{From: "gate", To: "done", Condition: "iteration + 1"}}
	result, err := Validate(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !hasCode(result.Diagnostics, "edge_condition") {
		t.Fatalf("non-bool edge condition accepted: %+v", result.Diagnostics)
	}
}

func TestValidateRejectsUnboundPromptPlaceholder(t *testing.T) {
	d := validDefinition()
	d.Nodes[0].Run.PromptTemplate = "Review {{.input}} against {{.missing}}"
	result, err := Validate(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	diag, ok := diagnosticFor(result.Diagnostics, "prompt_unbound")
	if !ok {
		t.Fatalf("unbound placeholder accepted: %+v", result.Diagnostics)
	}
	if !diag.IsError() {
		t.Fatal("an unbound placeholder must be a blocking error")
	}
	if result.Digest != "" {
		t.Fatal("a definition with an unbound placeholder must not earn a digest")
	}
}

func TestValidateWarnsOnUnusedBinding(t *testing.T) {
	d := validDefinition()
	d.Nodes[0].Run.Bindings = append(d.Nodes[0].Run.Bindings, domain.WorkflowInputBinding{Name: "extra", Source: domain.WorkflowBindingInput, Selector: "$.extra", Limit: 1, MaxBytes: 4096, RenderAs: "json", MissingPolicy: "omit"})
	result, err := Validate(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	diag, ok := diagnosticFor(result.Diagnostics, "prompt_unused_binding")
	if !ok {
		t.Fatalf("unused binding did not warn: %+v", result.Diagnostics)
	}
	if diag.IsError() {
		t.Fatal("an unused binding must be a non-blocking warning")
	}
	// A warning-only definition still registers: the digest is computed.
	if result.Digest == "" {
		t.Fatalf("a warning-only definition must still earn a digest: %+v", result.Diagnostics)
	}
}

func TestValidateRejectsMalformedPromptTemplate(t *testing.T) {
	d := validDefinition()
	// {{input}} with no dot is a call to an undefined function, exactly the
	// class of latent error the runtime renderer would hit.
	d.Nodes[0].Run.PromptTemplate = "Review {{input}}"
	result, err := Validate(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !hasCode(result.Diagnostics, "prompt_template") {
		t.Fatalf("unparseable prompt template accepted: %+v", result.Diagnostics)
	}
}

func hasCode(diagnostics []domain.WorkflowDiagnostic, code string) bool {
	for _, d := range diagnostics {
		if d.Code == code {
			return true
		}
	}
	return false
}

func TestValidateChargeBudgetRejectsHistoricalMicroUSDUnitError(t *testing.T) {
	var diagnostics []domain.WorkflowDiagnostic
	validateChargeBudget(domain.WorkflowBudgets{MaxTokens: 7_200_000, MaxChargeMicroUSD: 30}, false, func(code, path, message string) {
		diagnostics = append(diagnostics, domain.WorkflowDiagnostic{Code: code, Path: path, Message: message})
	})
	if !hasCode(diagnostics, "charge_budget_unit") {
		t.Fatalf("implausible charge budget accepted: %+v", diagnostics)
	}
}

func TestValidateChargeBudgetAcceptsMeasurementScale(t *testing.T) {
	var diagnostics []domain.WorkflowDiagnostic
	validateChargeBudget(domain.WorkflowBudgets{MaxTokens: 18_000_000, MaxChargeMicroUSD: 18_000_000}, false, func(code, path, message string) {
		diagnostics = append(diagnostics, domain.WorkflowDiagnostic{Code: code, Path: path, Message: message})
	})
	if len(diagnostics) != 0 {
		t.Fatalf("measurement-scale charge budget rejected: %+v", diagnostics)
	}
}

func TestFullPlanReviewBindingCapacityRemainsFinite(t *testing.T) {
	d := validDefinition()
	d.Nodes[0].Run.Bindings[0].MaxBytes = 1 << 20
	got, err := Validate(d, nil)
	if err != nil || got.Digest == "" {
		t.Fatalf("bounded full-plan input rejected: %+v %v", got, err)
	}
	d.Nodes[0].Run.Bindings[0].MaxBytes++
	got, err = Validate(d, nil)
	if err != nil || got.Digest != "" {
		t.Fatalf("binding above 1 MiB admitted: %+v %v", got, err)
	}
}

// The Release Desk declarations are text-only: one packet binding in, one raw
// string out, an enforced empty tool allowlist and no write or network grant.
// Each must reconcile with its resolved prompt and admit GCT's largest packet.
func TestGitControlTowerReleaseDeskDeclarationsValidateAsTextOnly(t *testing.T) {
	consumer := filepath.Join("..", "..", "..", "..", "git-control-tower")
	workflows := map[string]string{
		"release-area":        "git-control-tower-release-area",
		"release-area-strong": "git-control-tower-release-area",
		"release-themes":      "git-control-tower-release-themes",
		"release-draft":       "git-control-tower-release-draft",
		"release-section":     "git-control-tower-release-section",
	}
	for name, skill := range workflows {
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(consumer, ".vrooli", "agent-manager", name+".json"))
			if err != nil {
				t.Fatal(err)
			}
			var definition domain.WorkflowDefinition
			if err := json.Unmarshal(raw, &definition); err != nil {
				t.Fatal(err)
			}
			prompt, err := os.ReadFile(filepath.Join(consumer, "skills", skill, "SKILL.md"))
			if err != nil {
				t.Fatal(err)
			}
			run := definition.Nodes[0].Run
			if run == nil || run.SandboxConfig == nil || len(run.SandboxConfig.WritePolicy.Paths) != 0 || run.SandboxConfig.NetworkMode != "none" {
				t.Fatalf("release node is not a protected, network-less, write-less run: %+v", run)
			}
			// Prompt templates interpolate text. A structured JSON binding
			// would print Go's map syntax and lose the packet's row delimiters.
			if len(run.Bindings) != 1 || run.Bindings[0].RenderAs != "text" {
				t.Fatal("release prompts require a serialized JSON packet")
			}
			run.PromptRef = nil
			run.PromptTemplate = string(prompt)
			parsed, err := Validate(definition, nil)
			if err != nil {
				t.Fatal(err)
			}
			if domain.HasBlockingDiagnostic(parsed.Diagnostics) || parsed.Digest == "" {
				t.Fatalf("release declaration cannot reconcile: %+v", parsed.Diagnostics)
			}
			for _, diagnostic := range parsed.Diagnostics {
				if diagnostic.Code == "prompt_unused_binding" {
					t.Fatalf("unused packet binding: %+v", diagnostic)
				}
			}
			kind := strings.TrimSuffix(strings.TrimPrefix(name, "release-"), "-strong")
			// GCT bounds every packet to 44 KiB (releasedesk.MaxPacketBytes).
			input, _ := json.Marshal(map[string]any{"format_version": 1, "kind": kind, "packet": map[string]any{"bounded": strings.Repeat("x", 44*1024)}})
			if err := structuredresult.ValidateValue(definition.InputSchema, input); err != nil {
				t.Fatalf("largest GCT packet rejected by owner: %v", err)
			}
			wrapped, _ := json.Marshal(map[string]string{"result": "<gct_release_" + kind + "></gct_release_" + kind + ">"})
			if err := structuredresult.ValidateValue(definition.OutputSchema, wrapped); err != nil {
				t.Fatalf("raw text result rejected: %v", err)
			}
		})
	}
	for _, name := range []string{"release-area-profile", "release-writer-profile"} {
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join(consumer, ".vrooli", "agent-manager", name+".json"))
			if err != nil {
				t.Fatal(err)
			}
			var profile struct {
				AllowedTools          []string `json:"allowedTools"`
				ToolRestrictionPolicy string   `json:"toolRestrictionPolicy"`
				NetworkAccess         string   `json:"networkAccess"`
				DeclaredScopes        []string `json:"declaredScopes"`
				SandboxConfig         struct {
					Mode        string `json:"mode"`
					WritePolicy struct {
						Paths []string `json:"paths"`
					} `json:"writePolicy"`
				} `json:"sandboxConfig"`
			}
			if err := json.Unmarshal(raw, &profile); err != nil {
				t.Fatal(err)
			}
			if len(profile.AllowedTools) != 0 || profile.ToolRestrictionPolicy != "enforced" || profile.NetworkAccess != "NETWORK_ACCESS_NONE" ||
				len(profile.DeclaredScopes) != 0 || profile.SandboxConfig.Mode != "SANDBOX_MODE_PROTECTED" || len(profile.SandboxConfig.WritePolicy.Paths) != 0 {
				t.Fatalf("release profile grants more than text: %+v", profile)
			}
		})
	}
}
