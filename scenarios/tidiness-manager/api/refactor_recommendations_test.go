package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	facts "github.com/vrooli/vrooli/packages/proto/gen/go/code-facts/v1/facts"
	debt "tidiness-manager/internal/discovery"
)

type reductionSourceFunc func(context.Context, *connect.Request[facts.DescribeCodeFactsRequest]) (*connect.Response[facts.CodeFactsReport], error)

type auditorFindingsFunc func(context.Context, string) ([]debt.AuditorFinding, error)

func TestCurrentCodeFactsRequestsGraphWithoutNormalizedFamilies(t *testing.T) {
	called := false
	client := reductionSourceFunc(func(_ context.Context, request *connect.Request[facts.DescribeCodeFactsRequest]) (*connect.Response[facts.CodeFactsReport], error) {
		called = true
		if got := request.Header().Get("X-Request-ID"); got == "" {
			t.Fatal("Code Facts request is missing its correlation ID")
		}
		if got := request.Msg.GetInclude(); len(got) != 1 || got[0] != facts.FactFamily_FACT_FAMILY_UNSPECIFIED {
			t.Fatalf("requested families = %v, want only the unspecified sentinel", got)
		}
		if !request.Msg.GetIncludeGraphs() || !request.Msg.GetUseCache() {
			t.Fatalf("graph/cache options = graphs:%t cache:%t, want both enabled", request.Msg.GetIncludeGraphs(), request.Msg.GetUseCache())
		}
		return connect.NewResponse(&facts.CodeFactsReport{Graphs: []*facts.LanguageGraph{{GraphHash: "graph"}}}), nil
	})
	target := &facts.CodeTarget{Kind: facts.TargetKind_TARGET_KIND_SCENARIO, Scenario: "demo"}
	report, err := currentCodeFacts(context.Background(), client, target)
	if err != nil {
		t.Fatal(err)
	}
	if !called || len(report.GetGraphs()) != 1 || report.GetGraphs()[0].GetGraphHash() != "graph" {
		t.Fatalf("graph-only response = called:%t report:%+v", called, report)
	}
}

func (f auditorFindingsFunc) ListStandardsFindings(ctx context.Context, scenario string) ([]debt.AuditorFinding, error) {
	return f(ctx, scenario)
}

func (f reductionSourceFunc) DescribeCodeFacts(ctx context.Context, request *connect.Request[facts.DescribeCodeFactsRequest]) (*connect.Response[facts.CodeFactsReport], error) {
	return f(ctx, request)
}

func TestReductionRecommendationsRequireCurrentSharedEvidence(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv := &Server{scenarioLocator: &ScenarioLocator{repoRoot: "/repo"}}
	calls := 0
	srv.reductionFacts = reductionSourceFunc(func(received context.Context, request *connect.Request[facts.DescribeCodeFactsRequest]) (*connect.Response[facts.CodeFactsReport], error) {
		calls++
		if received != ctx || len(request.Msg.GetInclude()) != 1 || request.Msg.GetInclude()[0] != facts.FactFamily_FACT_FAMILY_UNSPECIFIED || !request.Msg.GetIncludeGraphs() || !request.Msg.GetUseCache() || request.Msg.GetTarget().GetScenario() != "demo" {
			t.Fatalf("shared source scope lost: %v", request.Msg)
		}
		return nil, errors.New("source unavailable")
	})
	if _, err := srv.recommendReductions(ctx, "demo", 5, 0); err == nil || calls != 1 {
		t.Fatalf("unavailable evidence converted to recommendations: %v calls=%d", err, calls)
	}
	// No database or campaign manager is needed: recommendations are current
	// source facts, and fetching them cannot create a visited-tracker campaign.
	srv.reductionFacts = reductionSourceFunc(func(context.Context, *connect.Request[facts.DescribeCodeFactsRequest]) (*connect.Response[facts.CodeFactsReport], error) {
		return connect.NewResponse(&facts.CodeFactsReport{Cache: &facts.CacheMetadata{SourceHash: "fresh"}}), nil
	})
	srv.auditorFindings = auditorFindingsFunc(func(received context.Context, scenario string) ([]debt.AuditorFinding, error) {
		if received != ctx || scenario != "demo" {
			t.Fatalf("auditor source scope lost: %s", scenario)
		}
		return []debt.AuditorFinding{{RuleID: "rule-a", Severity: "medium", FilePath: "api/a.go", Recommendation: "Fix the rule."}}, nil
	})
	report, err := srv.recommendReductions(ctx, "demo", 5, 0)
	if err != nil || report.SourceHash != "fresh" || report.Count != 1 || report.Recommendations[0].PolicyRuleID != "rule-a" {
		t.Fatalf("auditor recommendation integration: %+v %v", report, err)
	}
}

func TestScenarioAuditorAdapterReadsCachedPolicyFindings(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/standards/violations" || r.URL.Query().Get("scenario") != "demo & tools" {
			t.Fatalf("wrong Auditor request: %s", r.URL.String())
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"violations":[{"rule_id":"r-1","severity":"high","title":"Policy title","description":"Policy reason","file_path":"api/a.go","line_number":8,"recommendation":"Fix it","standard":"Vrooli","source":"scenario-auditor"}]}`))
	}))
	defer server.Close()

	findings, err := (scenarioAuditorHTTP{baseURL: server.URL, client: server.Client()}).ListStandardsFindings(context.Background(), "demo & tools")
	if err != nil || len(findings) != 1 {
		t.Fatalf("load Auditor findings: %+v %v", findings, err)
	}
	finding := findings[0]
	if finding.RuleID != "r-1" || finding.Severity != "high" || finding.Standard != "Vrooli" || finding.Recommendation != "Fix it" || finding.Source != "scenario-auditor" {
		t.Fatalf("Auditor policy semantics were lost: %+v", finding)
	}
}

func TestScenarioAuditorAdapterMapsPublicTypeFieldToPolicyRule(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"violations":[{"id":"finding-1","type":"application_logging","severity":"medium","title":"Unstructured Logging in API","file_path":"api/main.go","line_number":42,"recommendation":"Use structured logging","standard":"logging-v1","source":"scenario-auditor","discovered_at":"2026-11-10T18:00:00Z"}]}`))
	}))
	defer server.Close()

	findings, err := (scenarioAuditorHTTP{baseURL: server.URL, client: server.Client()}).ListStandardsFindings(context.Background(), "demo")
	if err != nil || len(findings) != 1 {
		t.Fatalf("load public Auditor violation: %+v %v", findings, err)
	}
	root := t.TempDir()
	apiDir := filepath.Join(root, "api")
	if err := os.MkdirAll(apiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(apiDir, "main.go"), []byte(strings.Repeat("line\n", 42)), 0o600); err != nil {
		t.Fatal(err)
	}
	registry := debt.New()
	result := registry.Recommend(&facts.CodeFactsReport{Target: &facts.TargetContext{RootPath: root, Requested: &facts.CodeTarget{Scenario: "demo"}}}, findings, 10, 0)
	if result.Count != 1 || result.Recommendations[0].PolicyRuleID != "application_logging" || result.Recommendations[0].PolicyStandard != "logging-v1" || result.Recommendations[0].PolicyFindingID != "finding-1" || result.Recommendations[0].PolicyObservedAt != "2026-11-10T18:00:00Z" || result.Recommendations[0].Calibration.Precision != nil {
		t.Fatalf("public Auditor violation lost its policy identity or was miscalibrated: %+v", result)
	}
}
