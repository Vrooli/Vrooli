package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	facts "github.com/vrooli/vrooli/packages/proto/gen/go/code-facts/v1/facts"
	debt "tidiness-manager/internal/discovery"
)

func TestRecommendationGoalAndAnalysisSelectors(t *testing.T) {
	root := t.TempDir()
	scenarioRoot := filepath.Join(root, "scenarios", "demo")
	if err := os.MkdirAll(filepath.Join(scenarioRoot, "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scenarioRoot, "api", "main.go"), []byte("package api\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	locator := &ScenarioLocator{repoRoot: root, scenariosDir: filepath.Join(root, "scenarios")}
	srv := &Server{
		scenarioLocator: locator,
		scanCoordinator: &ScanCoordinator{scenarios: locator},
		reductionFacts: reductionSourceFunc(func(context.Context, *connect.Request[facts.DescribeCodeFactsRequest]) (*connect.Response[facts.CodeFactsReport], error) {
			return connect.NewResponse(&facts.CodeFactsReport{
				Target:   &facts.TargetContext{RootPath: scenarioRoot, Requested: &facts.CodeTarget{Scenario: "demo"}},
				Cache:    &facts.CacheMetadata{SourceHash: "source", ConfigHash: "config"},
				Warnings: []*facts.Warning{{Code: "typescript-code-graph.type_check_failure", Message: "one target file did not type check"}},
			}), nil
		}),
		auditorFindings: auditorFindingsFunc(func(context.Context, string) ([]debt.AuditorFinding, error) {
			return []debt.AuditorFinding{{RuleID: "rule-a", FilePath: "api/main.go", LineNumber: 1, Recommendation: "Fix policy"}}, nil
		}),
	}
	request := httptest.NewRequest("GET", "/agent/refactor-recommendations?scenario=demo&goal=policy-compliance&analysis=policy", nil)
	response := httptest.NewRecorder()
	srv.handleRefactorRecommendations(response, request)
	if response.Code != 200 {
		t.Fatalf("status %d: %s", response.Code, response.Body.String())
	}
	var payload struct {
		Goal            string             `json:"goal"`
		Analysis        string             `json:"analysis"`
		Count           int                `json:"count"`
		Recommendations []debt.Opportunity `json:"recommendations"`
		Detectors       []debt.Detector    `json:"detectors"`
		NextAction      string             `json:"next_action"`
		SafeOrder       []string           `json:"safe_order"`
		Prerequisites   []string           `json:"prerequisites"`
		Providers       map[string]string  `json:"provider_status"`
		Validation      string             `json:"validation"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	selectedResponseBytes := response.Body.Len()
	if payload.Goal != "policy-compliance" || payload.Analysis != "policy" || payload.Count != 1 || len(payload.Recommendations) != 1 || payload.Recommendations[0].DetectorID != "standards.scenario-auditor" {
		t.Fatalf("selectors did not constrain the response: %+v", payload)
	}
	if payload.Providers["code-facts"] != "not-consulted-by-this-route" {
		t.Fatalf("policy-only route reported unconsulted Code Facts as current: %+v", payload.Providers)
	}
	if len(payload.Detectors) != 1 || payload.Detectors[0].ID != "standards.scenario-auditor" {
		t.Fatalf("selector response repeated unrelated detector evidence: %+v", payload.Detectors)
	}

	request = httptest.NewRequest("GET", "/agent/refactor-recommendations?scenario=demo&goal=all&analysis=all", nil)
	response = httptest.NewRecorder()
	srv.handleRefactorRecommendations(response, request)
	var allPayload struct {
		Count     int             `json:"count"`
		Detectors []debt.Detector `json:"detectors"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &allPayload); err != nil {
		t.Fatal(err)
	}
	if response.Code != 200 || allPayload.Count != payload.Count || len(allPayload.Detectors) != len(debt.Default().Describe()) {
		t.Fatalf("default all/all route changed behavior: status=%d recommendations=%d (selected=%d) detectors=%d want=%d", response.Code, allPayload.Count, payload.Count, len(allPayload.Detectors), len(debt.Default().Describe()))
	}
	if selectedResponseBytes >= response.Body.Len() {
		t.Fatalf("narrow goal/analysis response did not reduce repeated detector payload: selected=%d all=%d", selectedResponseBytes, response.Body.Len())
	}
	t.Logf("serialized selected response: %d bytes; all/all response: %d bytes", selectedResponseBytes, response.Body.Len())
	if payload.NextAction != "Fix policy" || len(payload.SafeOrder) != 4 || len(payload.Prerequisites) != 4 || payload.Prerequisites[3] != "Workflow and owner guidance: scenarios/research-desk/skills/adaptive-research/SKILL.md; scenarios/tidiness-manager/docs/reference/cli-commands.md#recommend-refactors; scenarios/test-genie/docs/reference/cli-commands.md#execute-and-wait." || payload.Providers["code-facts"] != "not-consulted-by-this-route" || payload.Providers["scenario-auditor"] != "current" || payload.Providers["cartographer"] != "not-consulted-by-this-route" || payload.Providers["test-genie"] != "not-consulted-by-this-route" || payload.Validation != "test-genie execute demo --preset quick; inspect the completed run and retain failed, skipped and unavailable phases." {
		t.Fatalf("route omitted action, evidence scope or validation guidance: %+v", payload)
	}

	srv.auditorFindings = auditorFindingsFunc(func(context.Context, string) ([]debt.AuditorFinding, error) {
		return []debt.AuditorFinding{{RuleID: "stale-rule", FilePath: "api/main.go", LineNumber: 999, Recommendation: "This stale finding must be rejected."}}, nil
	})
	request = httptest.NewRequest("GET", "/agent/refactor-recommendations?scenario=demo&goal=policy-compliance&analysis=policy", nil)
	response = httptest.NewRecorder()
	srv.handleRefactorRecommendations(response, request)
	var stalePayload struct {
		Count     int               `json:"count"`
		Detectors []debt.Detector   `json:"detectors"`
		Warnings  []string          `json:"warnings"`
		Providers map[string]string `json:"provider_status"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &stalePayload); err != nil {
		t.Fatal(err)
	}
	if response.Code != 200 || stalePayload.Count != 0 || stalePayload.Providers["scenario-auditor"] != "degraded" || len(stalePayload.Warnings) == 0 || len(stalePayload.Detectors) != 1 || stalePayload.Detectors[0].ID != "standards.scenario-auditor" {
		t.Fatalf("stale Auditor evidence was hidden or treated as current: status=%d payload=%+v", response.Code, stalePayload)
	}
}

func TestRecommendationSelectorsScopeProviderCalls(t *testing.T) {
	root := t.TempDir()
	scenarioRoot := filepath.Join(root, "scenarios", "demo")
	if err := os.MkdirAll(filepath.Join(scenarioRoot, "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scenarioRoot, "api", "main.go"), []byte("package api\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	locator := &ScenarioLocator{repoRoot: root, scenariosDir: filepath.Join(root, "scenarios")}
	factsCalls, auditorCalls := 0, 0
	srv := &Server{scenarioLocator: locator, scanCoordinator: &ScanCoordinator{scenarios: locator},
		reductionFacts: reductionSourceFunc(func(context.Context, *connect.Request[facts.DescribeCodeFactsRequest]) (*connect.Response[facts.CodeFactsReport], error) {
			factsCalls++
			return connect.NewResponse(&facts.CodeFactsReport{Target: &facts.TargetContext{RootPath: scenarioRoot, Requested: &facts.CodeTarget{Scenario: "demo"}}, Cache: &facts.CacheMetadata{SourceHash: "source", ConfigHash: "config"}}), nil
		}),
		auditorFindings: auditorFindingsFunc(func(context.Context, string) ([]debt.AuditorFinding, error) { auditorCalls++; return nil, nil }),
	}
	call := func(query string) {
		t.Helper()
		response := httptest.NewRecorder()
		srv.handleRefactorRecommendations(response, httptest.NewRequest("GET", "/agent/refactor-recommendations?scenario=demo&"+query, nil))
		if response.Code != 200 {
			t.Fatalf("%s: status=%d body=%s", query, response.Code, response.Body.String())
		}
	}
	call("goal=reduce-duplication&analysis=structural")
	if factsCalls != 1 || auditorCalls != 0 {
		t.Fatalf("structural-only provider calls: Code Facts=%d Auditor=%d; want 1,0", factsCalls, auditorCalls)
	}
	call("goal=reduce-duplication&analysis=all")
	if factsCalls != 2 || auditorCalls != 0 {
		t.Fatalf("structural goal provider calls: Code Facts=%d Auditor=%d; want 2,0", factsCalls, auditorCalls)
	}
	call("goal=policy-compliance&analysis=policy")
	if factsCalls != 2 || auditorCalls != 1 {
		t.Fatalf("policy-only provider calls: Code Facts=%d Auditor=%d; want unchanged,1", factsCalls, auditorCalls)
	}
	call("goal=all&analysis=all")
	if factsCalls != 3 || auditorCalls != 2 {
		t.Fatalf("all/all provider calls: Code Facts=%d Auditor=%d; want 3,2", factsCalls, auditorCalls)
	}
	call("goal=reduce-complexity&analysis=policy")
	call("goal=policy-compliance&analysis=structural")
	if factsCalls != 3 || auditorCalls != 2 {
		t.Fatalf("empty selector intersections triggered providers: Code Facts=%d Auditor=%d", factsCalls, auditorCalls)
	}
}
