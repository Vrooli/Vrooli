package validate

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"

	"github.com/vrooli/cli-core/cliapp"
	cliapptest "github.com/vrooli/cli-core/cliapptest"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/unit-health/v1/validation"
)

type validationClient struct {
	response *validationv1.ValidateScenarioResponse
	request  *validationv1.ValidateScenarioRequest
}

func (c *validationClient) ValidateScenario(_ context.Context, request *connect.Request[validationv1.ValidateScenarioRequest]) (*connect.Response[validationv1.ValidateScenarioResponse], error) {
	c.request = request.Msg
	return connect.NewResponse(c.response), nil
}

func (validationClient) RunCalibration(context.Context, *connect.Request[validationv1.RunCalibrationRequest]) (*connect.Response[validationv1.RunCalibrationResponse], error) {
	return nil, nil
}

func (validationClient) ReadTestBody(context.Context, *connect.Request[validationv1.ReadTestBodyRequest]) (*connect.Response[validationv1.ReadTestBodyResponse], error) {
	return nil, nil
}

func (validationClient) RunMutationPilot(context.Context, *connect.Request[validationv1.RunMutationPilotRequest]) (*connect.Response[validationv1.RunMutationPilotResponse], error) {
	return nil, nil
}

// [REQ:UH-CORE-005]
func TestValidationHandlerRendersRichHumanReport(t *testing.T) {
	h := newHandlers(nil)
	h.client = &validationClient{response: &validationv1.ValidateScenarioResponse{
		Scenario: "demo", Status: "passed", Counts: &validationv1.ValidationCounts{Warnings: 1, Workspaces: 1}, Maturity: &validationv1.MaturitySummary{Label: "L3"},
		Findings:           []*validationv1.ValidationFinding{{Severity: "warning", Code: "RULE", FilePath: "a.go", Message: "finding", Evidence: "evidence", Expected: "expected", Observed: "observed", WhyItMatters: "why", Remediation: "fix", SourceCommand: "go test"}},
		SuppressedFindings: []*validationv1.ValidationFinding{{Code: "OLD", Severity: "info"}}, Workspaces: []*validationv1.TestWorkspace{{Id: "api", Language: "go", CanonicalFramework: "go test", Status: "ready", DegradedReason: "none"}},
		EvidenceStages:   &validationv1.EvidenceStages{Configured: "observed", Analyzed: "partial", Executed: "passed", Reviewed: "not_supplied"},
		Plan:             &validationv1.ExecutionPlan{Commands: []*validationv1.PlannedCommand{{Name: "test", Command: "go test ./...", WorkingDirectory: "api", TimeoutSeconds: 30}}, Notes: "plan note"},
		ProjectionChecks: []*validationv1.ProjectionCheck{{Status: "pass", WorkspaceId: "api", Key: "coverage", Owner: "policy", FilePath: "testing.json", PolicyValue: "75", NativeValue: "75", Remediation: "none"}},
		CommandResults:   []*validationv1.CommandResult{{Name: "test", Status: "passed", ExitCode: 0, DurationMs: 4}}, Coverage: []*validationv1.CoverageTarget{{SurfaceId: "api", Language: "go", CoveredLines: 8, TotalLines: 10, Threshold: 75}}, Diagnostics: []*validationv1.Diagnostic{{Kind: "runtime", Message: "stable", WorkspaceId: "api", Evidence: "none"}}, NextSteps: []string{"keep going"},
	}}
	schema := cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "scenario"}}, Flags: []cliapp.Flag{{Name: "path"}, {Name: "workspace"}, {Name: "execution", Bool: true}, {Name: "fast-test-only", Bool: true}, {Name: "reviewed-cohort"}, {Name: "reviewed-source-identity"}, {Name: "reviewed-observation-count"}}}
	ctx, out := cliapptest.NewCapturedRunContext(nil, schema, cliapptest.TestRunContextOptions{Positionals: map[string]string{"scenario": "demo"}})
	if err := h.validateScenario(ctx); err != nil {
		t.Fatal(err)
	}
	if out.Len() == 0 {
		t.Fatal("validation handler rendered no output")
	}
}

func TestValidationHandlerAssociatesRecommendedSkillsWithFindingAndPreservesJSON(t *testing.T) {
	response := &validationv1.ValidateScenarioResponse{
		Scenario: "demo",
		Status:   "failed",
		Counts:   &validationv1.ValidationCounts{Errors: 1, Warnings: 2},
		Findings: []*validationv1.ValidationFinding{
			{Severity: "warning", Code: "MISSING_INJECTABLE_SEAM", FilePath: "api/service.go", Message: "Production code calls a hard-wired clock.", Remediation: "Introduce the missing seam."},
			{Severity: "error", Code: "TEST_DEPENDENCY_MISSING", Message: "Required test dependency is not ready.", Remediation: "Inspect dependency readiness before changing test dependencies."},
			// A real Unit Health finding from Test Genie run
			// 20261121-022642-84a71f2c; it recommends the generic test skill.
			{Severity: "warning", Code: "LOW_COVERAGE", FilePath: "cli/domains/fix/register.go", Message: "File coverage 16.7% is below the 75.0% policy target.", Remediation: "Add tests exercising the uncovered branches of this file."},
		},
		Assessment: &commonv1.MaturityAssessment{
			Scenario: "demo",
			Provider: "unit-health",
			Phase:    "unit",
			Local:    &commonv1.LocalMaturityAssessment{CurrentLevel: "L2"},
			Findings: []*commonv1.AssessmentFinding{
				{Code: "MISSING_INJECTABLE_SEAM", Title: "An ambient dependency has no seam", Maturity: &commonv1.FindingMaturity{
					LocalLevel: "L2", Dimension: "tests", RecommendedSkillIds: []string{"unit-testing-architecture-steer", "architecture-lenses"},
				}},
				{Code: "TEST_DEPENDENCY_MISSING", Title: "Required test dependency is not ready", Maturity: &commonv1.FindingMaturity{
					LocalLevel: "L0", Dimension: "tests", RecommendedSkillIds: []string{"test", "unit-health"},
				}},
				{Code: "LOW_COVERAGE", Title: "Coverage below policy target", Maturity: &commonv1.FindingMaturity{
					LocalLevel: "L1", Dimension: "tests", RecommendedSkillIds: []string{"test"},
				}},
			},
			RecommendedSkillIds: []string{"architecture-lenses", "test", "unit-health", "unit-testing-architecture-steer"},
		},
	}

	schema := cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "scenario"}}, Flags: []cliapp.Flag{{Name: "path"}, {Name: "workspace"}, {Name: "execution", Bool: true}, {Name: "fast-test-only", Bool: true}, {Name: "reviewed-cohort"}, {Name: "reviewed-source-identity"}, {Name: "reviewed-observation-count"}}}
	h := newHandlers(nil)
	h.client = &validationClient{response: response}
	humanCtx, humanOut := cliapptest.NewCapturedRunContext(nil, schema, cliapptest.TestRunContextOptions{Positionals: map[string]string{"scenario": "demo"}})
	if err := h.validateScenario(humanCtx); err == nil {
		t.Fatal("failed validation did not return an error")
	}
	humanText := humanOut.String()
	seamStart := strings.Index(humanText, "[warning] MISSING_INJECTABLE_SEAM")
	dependencyStart := strings.Index(humanText, "[error] TEST_DEPENDENCY_MISSING")
	if seamStart < 0 || dependencyStart <= seamStart {
		t.Fatalf("real finding rows are missing or unordered: %s", humanText)
	}
	seamRow := humanText[seamStart:dependencyStart]
	dependencyRow := humanText[dependencyStart:]
	for _, skill := range []string{"unit-testing-architecture-steer", "architecture-lenses"} {
		if !strings.Contains(seamRow, "recommended skill: "+skill+" · read: prompt-manager skill read "+skill) {
			t.Errorf("human report did not associate %s with the seam finding: %s", skill, seamRow)
		}
	}
	for _, skill := range []string{"test", "unit-health"} {
		if !strings.Contains(dependencyRow, "recommended skill: "+skill+" · read: prompt-manager skill read "+skill) {
			t.Errorf("human report did not associate %s with the dependency finding: %s", skill, dependencyRow)
		}
	}
	coverageStart := strings.Index(dependencyRow, "[warning] LOW_COVERAGE")
	if coverageStart < 0 {
		t.Fatalf("current real low-coverage row is missing: %s", dependencyRow)
	}
	coverageRow := dependencyRow[coverageStart:]
	if !strings.Contains(coverageRow, "recommended skill: test · read: prompt-manager skill read test") {
		t.Errorf("human report did not associate the real LOW_COVERAGE finding with test: %s", coverageRow)
	}
	if strings.Contains(coverageRow, "recommended skill: unit-health") {
		t.Errorf("dependency-specific skill leaked onto LOW_COVERAGE: %s", coverageRow)
	}
	if strings.Contains(seamRow, "recommended skill: unit-health") || strings.Contains(dependencyRow, "recommended skill: architecture-lenses") {
		t.Fatalf("recommendations were assigned to the wrong finding: %s", humanText)
	}

	jsonCtx, jsonOut := cliapptest.NewCapturedRunContext(nil, schema, cliapptest.TestRunContextOptions{Positionals: map[string]string{"scenario": "demo"}, JSON: true})
	if err := h.validateScenario(jsonCtx); err == nil {
		t.Fatal("failed JSON validation did not return an error")
	}
	if !strings.Contains(jsonOut.String(), `"recommended_skill_ids"`) || !strings.Contains(jsonOut.String(), "architecture-lenses") || !strings.Contains(jsonOut.String(), "unit-health") || !strings.Contains(jsonOut.String(), "LOW_COVERAGE") {
		t.Fatalf("JSON response lost the original per-finding recommendation data: %s", jsonOut.String())
	}
}

func TestValidationHandlerReportsFailedStatusAndNilResponse(t *testing.T) {
	h := newHandlers(nil)
	h.client = &validationClient{response: &validationv1.ValidateScenarioResponse{Scenario: "demo", Status: "failed", Counts: &validationv1.ValidationCounts{Errors: 1}}}
	schema := cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "scenario"}}, Flags: []cliapp.Flag{{Name: "path"}, {Name: "workspace"}, {Name: "execution", Bool: true}, {Name: "fast-test-only", Bool: true}, {Name: "reviewed-cohort"}, {Name: "reviewed-source-identity"}, {Name: "reviewed-observation-count"}}}
	ctx, _ := cliapptest.NewCapturedRunContext(nil, schema, cliapptest.TestRunContextOptions{Positionals: map[string]string{"scenario": "demo"}})
	if err := h.validateScenario(ctx); err == nil {
		t.Fatal("failed validation returned nil")
	}
	h.client = &validationClient{}
	if err := h.validateScenario(ctx); err == nil {
		t.Fatal("nil response accepted")
	}
}

func TestValidationHandlerDisablesCacheForExecutedReads(t *testing.T) {
	client := &validationClient{response: &validationv1.ValidateScenarioResponse{Scenario: "demo", Status: "passed", Counts: &validationv1.ValidationCounts{}}}
	h := newHandlers(nil)
	h.client = client
	schema := cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "scenario"}}, Flags: []cliapp.Flag{{Name: "path"}, {Name: "workspace"}, {Name: "execution", Bool: true}, {Name: "fast-test-only", Bool: true}, {Name: "reviewed-cohort"}, {Name: "reviewed-source-identity"}, {Name: "reviewed-observation-count"}}}
	ctx, _ := cliapptest.NewCapturedRunContext(nil, schema, cliapptest.TestRunContextOptions{Positionals: map[string]string{"scenario": "demo"}, BoolFlags: map[string]bool{"execution": true}})
	if err := h.validateScenario(ctx); err != nil {
		t.Fatal(err)
	}
	if client.request == nil || client.request.GetUseCache() {
		t.Fatalf("executed request reused cache: %+v", client.request)
	}
}

func TestValidationRenderingHelpersCoverEmptyAndRichBranches(t *testing.T) {
	if len(workspaceLines(nil)) != 0 || len(planLines(nil)) != 0 || len(projectionLines(nil)) != 0 || len(coverageLines(nil)) != 0 || len(diagnosticLines(nil)) != 0 {
		t.Fatal("empty helper inputs should remain empty")
	}
	_ = executionLines(nil)
	_ = executionLines([]*validationv1.CommandResult{{Name: "x", Status: "failed", ExitCode: 1, FailureClass: "timeout", DurationMs: 3}})
}
