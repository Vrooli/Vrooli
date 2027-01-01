package facts

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	apidb "github.com/vrooli/api-core/database"

	"github.com/vrooli/api-core/gograph"
	factsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/code-facts/v1/facts"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite"
)

func TestGoExtractionProfileUsesCheapestCompatibleProfile(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		families []factsv1.FactFamily
		want     gograph.ExtractionProfile
	}{
		{name: "imports", families: []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_IMPORTS}, want: gograph.ExtractionProfileStructural},
		{name: "symbols", families: []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_SYMBOLS}, want: gograph.ExtractionProfileStructural},
		{name: "proto adoption", families: []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_PROTO_ADOPTION}, want: gograph.ExtractionProfileStructural},
		{name: "references", families: []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_REFERENCES}, want: gograph.ExtractionProfileSemantic},
		{name: "calls", families: []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_CALLS}, want: gograph.ExtractionProfileSemantic},
		{name: "endpoint proofs", families: []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_ENDPOINT_PROOFS}, want: gograph.ExtractionProfileSemantic},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := goExtractionProfile(tc.families); got != tc.want {
				t.Fatalf("goExtractionProfile(%v) = %s, want %s", tc.families, got, tc.want)
			}
		})
	}
}

func TestTypeScriptGraphCacheProfileVersionsBodyIdentityAndJavaScriptSupport(t *testing.T) {
	t.Parallel()
	for _, language := range []string{"typescript", "javascript"} {
		tsProvider := &tsGraphProvider{language: language}
		profile := providerExtractionProfile(tsProvider, []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_SYMBOLS})
		if profile != "typescript-owned-source-body-identity-js-v1" {
			t.Errorf("%s graph cache profile = %q, want a versioned body-identity/JS profile", language, profile)
		}
		unit := &factsv1.ParseUnit{Id: language + ":/repo/ui", Language: language, RootPath: "/repo/ui", ConfigPath: "/repo/ui/tsconfig.json"}
		cacheProvider := fakeProvider{language: language, analyzer: tsProviderScenario}
		current := graphCachePlan(&factsv1.TargetContext{RootPath: "/repo"}, unit, cacheProvider, profile, "source", "config")
		stale := graphCachePlan(&factsv1.TargetContext{RootPath: "/repo"}, unit, cacheProvider, "default", "source", "config")
		if current.Key == stale.Key || current.LogicalKey == stale.LogicalKey {
			t.Errorf("%s provider change reused the stale graph cache key", language)
		}
	}
}

func TestGraphCacheKeyIncludesExtractionProfile(t *testing.T) {
	t.Parallel()
	target := &factsv1.TargetContext{RootPath: "/repo"}
	unit := &factsv1.ParseUnit{Id: "go:/repo/api", Language: "go", RootPath: "/repo/api"}
	provider := fakeProvider{language: "go", analyzer: "go-code-graph"}
	structural := graphCachePlan(target, unit, provider, "structural", "source", "config")
	semantic := graphCachePlan(target, unit, provider, "semantic", "source", "config")
	if structural.Key == semantic.Key {
		t.Fatal("structural and semantic graph extractions shared a cache key")
	}
	if structural.LogicalKey == semantic.LogicalKey {
		t.Fatal("structural and semantic graph extractions shared a logical cache key")
	}
}

func TestDescribeDiscoversGenericGoModule(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/generic\n\ngo 1.25\n")
	writeFile(t, filepath.Join(root, "main.go"), "package main\n")

	report, err := NewService().Describe(context.Background(), &factsv1.DescribeCodeFactsRequest{
		Target:  &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_PATH, Path: root},
		Include: []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_SURFACES, factsv1.FactFamily_FACT_FAMILY_PARSE_UNITS},
	})
	if err != nil {
		t.Fatalf("Describe() error = %v", err)
	}
	if report.GetTarget().GetScenarioAware() {
		t.Fatal("generic module should not be scenario-aware")
	}
	requireSurface(t, report.GetSurfaces(), "target", factsv1.SurfaceStatus_SURFACE_STATUS_KNOWN)
	requireParseUnit(t, report.GetParseUnits(), "go", factsv1.EvidenceStatus_EVIDENCE_STATUS_PROVEN)
}

func TestDescribeDiscoversGenericTypeScriptProject(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "package.json"), `{"scripts":{"build":"tsc"}}`)
	writeFile(t, filepath.Join(root, "tsconfig.json"), `{"compilerOptions":{"strict":true}}`)
	writeFile(t, filepath.Join(root, "src", "index.ts"), "export const value = 1;\n")

	report, err := NewService().Describe(context.Background(), &factsv1.DescribeCodeFactsRequest{
		Target:  &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_PROJECT, Path: root},
		Include: []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_PARSE_UNITS},
	})
	if err != nil {
		t.Fatalf("Describe() error = %v", err)
	}
	requireParseUnit(t, report.GetParseUnits(), "typescript", factsv1.EvidenceStatus_EVIDENCE_STATUS_PROVEN)
}

func TestDescribeScenarioDiscoversSurfacesAndParseUnits(t *testing.T) {
	repo, scenarioRoot := writeScenarioFixture(t, "demo")

	report, err := NewService().Describe(context.Background(), &factsv1.DescribeCodeFactsRequest{
		Target: &factsv1.CodeTarget{
			Kind:     factsv1.TargetKind_TARGET_KIND_SCENARIO,
			Scenario: "demo",
			RepoRoot: repo,
		},
		Include: []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_SURFACES, factsv1.FactFamily_FACT_FAMILY_PARSE_UNITS},
	})
	if err != nil {
		t.Fatalf("Describe() error = %v", err)
	}
	if !report.GetTarget().GetScenarioAware() || report.GetTarget().GetScenario() != "demo" {
		t.Fatalf("target context = %#v, want scenario-aware demo", report.GetTarget())
	}
	if report.GetTarget().GetRootPath() != scenarioRoot {
		t.Fatalf("root path = %q, want %q", report.GetTarget().GetRootPath(), scenarioRoot)
	}
	requireSurface(t, report.GetSurfaces(), "api", factsv1.SurfaceStatus_SURFACE_STATUS_KNOWN)
	requireSurface(t, report.GetSurfaces(), "cli", factsv1.SurfaceStatus_SURFACE_STATUS_KNOWN)
	requireSurface(t, report.GetSurfaces(), "runtime", factsv1.SurfaceStatus_SURFACE_STATUS_KNOWN)
	requireSurface(t, report.GetSurfaces(), "ui", factsv1.SurfaceStatus_SURFACE_STATUS_KNOWN)
	requireSurfaceKind(t, report.GetSurfaces(), "runtime", factsv1.SurfaceKind_SURFACE_KIND_RUNTIME)
	requireParseUnit(t, report.GetParseUnits(), "go", factsv1.EvidenceStatus_EVIDENCE_STATUS_PROVEN)
	requireParseUnit(t, report.GetParseUnits(), "typescript", factsv1.EvidenceStatus_EVIDENCE_STATUS_PROVEN)
}

func TestDescribeFleetImportsUsesExplicitSubset(t *testing.T) {
	repo, _ := writeScenarioFixture(t, "alpha")
	writeScenarioFixtureInRepo(t, repo, "beta")
	provider := fakeProvider{
		language: "go",
		analyzer: "go-code-graph",
		result: &factsv1.LanguageGraph{Graph: &commonv1.CodeGraph{Nodes: []*commonv1.CodeGraphNode{
			protoImportNode("main.go", "github.com/vrooli/vrooli/packages/proto/gen/go/proto-health/v1/validation"),
		}}},
	}

	report, err := NewService(WithBroker(NewBroker(provider))).DescribeFleetImports(context.Background(), &factsv1.DescribeFleetImportsRequest{
		Scenarios:      []string{"alpha", "beta", "alpha", ""},
		RepoRoot:       repo,
		LanguageFilter: []string{"go"},
	})
	if err != nil {
		t.Fatalf("DescribeFleetImports() error = %v", err)
	}
	if len(report.GetResults()) != 2 {
		t.Fatalf("results len = %d, want 2", len(report.GetResults()))
	}
	if report.GetResults()[0].GetScenario() != "alpha" || report.GetResults()[1].GetScenario() != "beta" {
		t.Fatalf("scenarios = %q, %q", report.GetResults()[0].GetScenario(), report.GetResults()[1].GetScenario())
	}
	for _, result := range report.GetResults() {
		if result.GetError() != "" {
			t.Fatalf("unexpected per-scenario error for %s: %s", result.GetScenario(), result.GetError())
		}
		requireFactFamily(t, result.GetReport().GetFacts(), factsv1.FactFamily_FACT_FAMILY_IMPORTS)
	}
}

func TestFleetIgnoresFencedEvidenceModulesButDirectDiscoveryRetainsThem(t *testing.T) {
	repo, root := writeScenarioFixture(t, "alpha")
	writeFile(t, filepath.Join(root, "docs", "go.mod"), "module github.com/vrooli/vrooli/scenarios/alpha/docs-evidence\n")
	writeFile(t, filepath.Join(root, "docs", "archive", "api", "go.mod"), "module example.org/archived\n")
	writeFile(t, filepath.Join(root, "tools", "docs", "go.mod"), "module example.org/product-docs\n")
	provider := &countingProvider{fakeProvider: fakeProvider{language: "go", analyzer: "go-code-graph"}}
	svc := NewService(WithBroker(NewBroker(provider)))
	report, err := svc.DescribeFleetImports(t.Context(), &factsv1.DescribeFleetImportsRequest{
		RepoRoot: repo, LanguageFilter: []string{"go"}, UseCache: true,
	})
	if err != nil || len(report.GetResults()) != 1 || report.Results[0].Error != "" {
		t.Fatalf("fleet response %v, error %v", report, err)
	}
	if provider.calls != 4 {
		t.Fatalf("expected api, cli, runtime and product docs, got %d extractions", provider.calls)
	}
	direct, err := svc.Describe(t.Context(), &factsv1.DescribeCodeFactsRequest{
		Target: &factsv1.CodeTarget{
			Kind: factsv1.TargetKind_TARGET_KIND_SCENARIO, RepoRoot: repo, Scenario: "alpha", LanguageFilter: []string{"go"},
		},
		Include: []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_PARSE_UNITS},
	})
	if err != nil || len(direct.GetParseUnits()) != 6 {
		t.Fatalf("direct describe should retain both archived modules, got %v, error %v", direct, err)
	}
}

func TestFleetScansParentAndNestedGoModulesSeparately(t *testing.T) {
	repo := t.TempDir()
	root := filepath.Join(repo, "scenarios", "alpha")
	writeFile(t, filepath.Join(root, ".vrooli", "service.json"), "{}")
	writeFile(t, filepath.Join(root, "go.mod"), "module example.org/alpha\n\ngo 1.25\n")
	writeFile(t, filepath.Join(root, "alpha.go"), "package alpha\nimport _ \"net/http\"\n")
	writeFile(t, filepath.Join(root, "cli", "go.mod"), "module example.org/alpha/cli\n\ngo 1.25\n")
	writeFile(t, filepath.Join(root, "cli", "cli.go"), "package cli\nimport _ \"encoding/json\"\n")
	svc := NewService(WithBroker(NewBroker(NewGoGraphProvider())))
	report, err := svc.DescribeFleetImports(t.Context(), &factsv1.DescribeFleetImportsRequest{
		RepoRoot: repo, LanguageFilter: []string{"go"},
	})
	if err != nil || len(report.GetResults()) != 1 || report.Results[0].Error != "" {
		t.Fatalf("fleet response %v, error %v", report, err)
	}
	seen := map[string]bool{}
	for _, fact := range report.Results[0].Report.GetFacts() {
		seen[fact.GetAttributes()["import_path"]] = true
	}
	if !seen["net/http"] || !seen["encoding/json"] {
		t.Fatalf("missing imports from parent or child module, saw %v", seen)
	}
}

func TestDescribeFleetImportsListsAllAndAppliesLimit(t *testing.T) {
	repo, _ := writeScenarioFixture(t, "alpha")
	// A temporary worktree can contain a valid service manifest. It must
	// neither masquerade as a fleet member nor consume a result slot.
	writeScenarioFixtureInRepo(t, repo, ".alpha-worktree")
	writeScenarioFixtureInRepo(t, repo, "beta")
	writeScenarioFixtureInRepo(t, repo, "gamma")

	report, err := NewService().DescribeFleetImports(context.Background(), &factsv1.DescribeFleetImportsRequest{
		RepoRoot: repo,
		Limit:    2,
	})
	if err != nil {
		t.Fatalf("DescribeFleetImports() error = %v", err)
	}
	if len(report.GetResults()) != 2 {
		t.Fatalf("results len = %d, want 2", len(report.GetResults()))
	}
	if report.GetResults()[0].GetScenario() != "alpha" || report.GetResults()[1].GetScenario() != "beta" {
		t.Fatalf("scenarios = %q, %q", report.GetResults()[0].GetScenario(), report.GetResults()[1].GetScenario())
	}
}

func TestDescribeFleetImportsReusesCache(t *testing.T) {
	repo, _ := writeScenarioFixture(t, "alpha")
	provider := &countingProvider{fakeProvider: fakeProvider{
		language: "go",
		analyzer: "go-code-graph",
		result:   &factsv1.LanguageGraph{Graph: &commonv1.CodeGraph{}},
	}}
	svc := NewService(WithBroker(NewBroker(provider)))
	req := &factsv1.DescribeFleetImportsRequest{
		Scenarios:      []string{"alpha"},
		RepoRoot:       repo,
		LanguageFilter: []string{"go"},
		UseCache:       true,
	}

	if _, err := svc.DescribeFleetImports(context.Background(), req); err != nil {
		t.Fatalf("first DescribeFleetImports() error = %v", err)
	}
	firstCalls := provider.calls
	if firstCalls == 0 {
		t.Fatal("provider was not called on first request")
	}
	if _, err := svc.DescribeFleetImports(context.Background(), req); err != nil {
		t.Fatalf("second DescribeFleetImports() error = %v", err)
	}
	if provider.calls != firstCalls {
		t.Fatalf("provider calls = %d after cache hit, want %d", provider.calls, firstCalls)
	}
}

func TestDescribeFleetImportsIsolatesPerScenarioErrors(t *testing.T) {
	repo, _ := writeScenarioFixture(t, "ok")

	report, err := NewService().DescribeFleetImports(context.Background(), &factsv1.DescribeFleetImportsRequest{
		Scenarios: []string{"ok", "missing"},
		RepoRoot:  repo,
	})
	if err != nil {
		t.Fatalf("DescribeFleetImports() error = %v", err)
	}
	if len(report.GetResults()) != 2 {
		t.Fatalf("results len = %d, want 2", len(report.GetResults()))
	}
	if report.GetResults()[0].GetError() != "" {
		t.Fatalf("ok error = %q", report.GetResults()[0].GetError())
	}
	if report.GetResults()[1].GetScenario() != "missing" || report.GetResults()[1].GetError() == "" {
		t.Fatalf("missing result = %#v, want per-scenario error", report.GetResults()[1])
	}
}

func TestDescribeFleetImportsRejectsInvalidLimit(t *testing.T) {
	_, err := NewService().DescribeFleetImports(context.Background(), &factsv1.DescribeFleetImportsRequest{Limit: 501})
	if err == nil || !strings.Contains(err.Error(), "limit must be between 0 and 500") {
		t.Fatalf("error = %v, want invalid limit", err)
	}
}

func TestSearchFailsClosedWithoutIndexedBackend(t *testing.T) {
	t.Parallel()
	_, err := NewService().Search(context.Background(), &factsv1.SearchRequest{Query: "provider demotion"})
	if err == nil || !strings.Contains(err.Error(), "indexed search backend") {
		t.Fatalf("Search() error = %v, want missing indexed backend", err)
	}
}

func TestDescribeScenarioReportsUnknownSidecarUnsupported(t *testing.T) {
	repo, _ := writeScenarioFixture(t, "sidecar-demo")
	writeFile(t, filepath.Join(repo, "scenarios", "sidecar-demo", "sidecar", "README.md"), "# custom runtime\n")

	report, err := NewService().Describe(context.Background(), &factsv1.DescribeCodeFactsRequest{
		Target: &factsv1.CodeTarget{
			Kind:     factsv1.TargetKind_TARGET_KIND_SCENARIO,
			Scenario: "sidecar-demo",
			RepoRoot: repo,
		},
		Include: []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_SURFACES},
	})
	if err != nil {
		t.Fatalf("Describe() error = %v", err)
	}
	requireSurface(t, report.GetSurfaces(), "sidecar", factsv1.SurfaceStatus_SURFACE_STATUS_UNSUPPORTED)
}

func TestDescribeFileDomainFamilyWithoutProviderReportsUnsupported(t *testing.T) {
	repo, _ := writeScenarioFixture(t, "domain-demo")

	report, err := NewService().Describe(context.Background(), &factsv1.DescribeCodeFactsRequest{
		Target: &factsv1.CodeTarget{
			Kind:     factsv1.TargetKind_TARGET_KIND_SCENARIO,
			Scenario: "domain-demo",
			RepoRoot: repo,
		},
		Include: []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_FILE_DOMAIN},
	})
	if err != nil {
		t.Fatalf("Describe() error = %v", err)
	}
	requireFactFamily(t, report.GetFacts(), factsv1.FactFamily_FACT_FAMILY_FILE_DOMAIN)
	if len(report.GetWarnings()) != 1 || !strings.Contains(report.GetWarnings()[0].GetMessage(), "architecture-cartographer") {
		t.Fatalf("expected architecture-cartographer unsupported warning, got %+v", report.GetWarnings())
	}
}

func TestDescribeFileDomainFamilyUsesProvider(t *testing.T) {
	repo, _ := writeScenarioFixture(t, "domain-demo")
	provider := fakeFileDomainProvider{
		facts: []*factsv1.GenericFact{{
			Id:      "architecture-cartographer:file_domain:api_internal_orders_service.go",
			Family:  factsv1.FactFamily_FACT_FAMILY_FILE_DOMAIN,
			Kind:    "file_domain",
			Subject: "api/internal/orders/service.go",
			Attributes: map[string]string{
				"top_domain":           "orders",
				"tier":                 "auto_place",
				"authority_confidence": "high",
			},
			Evidence: []*factsv1.Evidence{{
				Status:     factsv1.EvidenceStatus_EVIDENCE_STATUS_PROVEN,
				Confidence: 0.97,
				Analyzer:   "architecture-cartographer.signals",
			}},
		}},
		evidence: []*factsv1.Evidence{{
			Status:     factsv1.EvidenceStatus_EVIDENCE_STATUS_PROVEN,
			Confidence: 1,
			Analyzer:   "architecture-cartographer",
		}},
	}

	report, err := NewService(WithFileDomainProvider(provider)).Describe(context.Background(), &factsv1.DescribeCodeFactsRequest{
		Target: &factsv1.CodeTarget{
			Kind:     factsv1.TargetKind_TARGET_KIND_SCENARIO,
			Scenario: "domain-demo",
			RepoRoot: repo,
		},
		Include: []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_FILE_DOMAIN},
	})
	if err != nil {
		t.Fatalf("Describe() error = %v", err)
	}
	if len(report.GetWarnings()) != 0 {
		t.Fatalf("warnings = %#v, want none", report.GetWarnings())
	}
	if len(report.GetFacts()) != 1 {
		t.Fatalf("facts len = %d, want 1", len(report.GetFacts()))
	}
	fact := report.GetFacts()[0]
	if fact.GetKind() != "file_domain" || fact.GetAttributes()["top_domain"] != "orders" || fact.GetAttributes()["authority_confidence"] != "high" {
		t.Fatalf("file_domain fact = %#v", fact)
	}
	if len(report.GetEvidence()) != 1 || report.GetEvidence()[0].GetAnalyzer() != "architecture-cartographer" {
		t.Fatalf("evidence = %#v, want cartographer evidence", report.GetEvidence())
	}
}

func TestNormalizeFamiliesAllIncludesFileMetrics(t *testing.T) {
	got := normalizeFamilies([]factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_ALL})
	for _, family := range got {
		if family == factsv1.FactFamily_FACT_FAMILY_FILE_METRICS {
			return
		}
	}
	t.Fatalf("FACT_FAMILY_ALL did not include FILE_METRICS: %+v", got)
}

func TestDescribeFileMetricsDelegatesToCatalogProvider(t *testing.T) {
	repo, _ := writeScenarioFixture(t, "file-metrics")
	want := &factsv1.GenericFact{Id: "file-metrics:main", Family: factsv1.FactFamily_FACT_FAMILY_FILE_METRICS, Attributes: map[string]string{"file_path": "api/main.go", "line_count": "3"}}
	provider := fakeFileMetricsProvider{facts: []*factsv1.GenericFact{want}}
	service := NewService(WithFileMetricsProvider(provider))
	report, err := service.Describe(context.Background(), &factsv1.DescribeCodeFactsRequest{
		Target:  &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_SCENARIO, Scenario: "file-metrics", RepoRoot: repo},
		Include: []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_FILE_METRICS},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.GetFacts()) != 1 || report.GetFacts()[0].GetAttributes()["line_count"] != "3" {
		t.Fatalf("file metrics facts = %#v", report.GetFacts())
	}
}

func TestDescribePathInsideScenarioSurface(t *testing.T) {
	repo, scenarioRoot := writeScenarioFixture(t, "nested")
	targetPath := filepath.Join(scenarioRoot, "api", "internal", "thing")
	if err := os.MkdirAll(targetPath, 0o755); err != nil {
		t.Fatalf("mkdir target: %v", err)
	}

	report, err := NewService().Describe(context.Background(), &factsv1.DescribeCodeFactsRequest{
		Target: &factsv1.CodeTarget{
			Kind:     factsv1.TargetKind_TARGET_KIND_PATH,
			Path:     targetPath,
			RepoRoot: repo,
		},
		Include: []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_PARSE_UNITS},
	})
	if err != nil {
		t.Fatalf("Describe() error = %v", err)
	}
	if report.GetTarget().GetScenario() != "nested" {
		t.Fatalf("scenario = %q, want nested", report.GetTarget().GetScenario())
	}
	requireParseUnit(t, report.GetParseUnits(), "go", factsv1.EvidenceStatus_EVIDENCE_STATUS_PROVEN)
}

func TestDescribeAndListSurfacesAgreeAcrossScenarioShapes(t *testing.T) {
	for _, name := range []string{"api-only", "cli-only", "ui-only"} {
		t.Run(name, func(t *testing.T) {
			repo, _ := writeScenarioFixture(t, name)
			target := &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_SCENARIO, Scenario: name, RepoRoot: repo}
			described, err := NewService().Describe(context.Background(), &factsv1.DescribeCodeFactsRequest{
				Target: target, Include: []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_SURFACES},
			})
			if err != nil {
				t.Fatal(err)
			}
			listed, err := NewService().Surfaces(context.Background(), &factsv1.ListSurfacesRequest{Target: target})
			if err != nil {
				t.Fatal(err)
			}
			if got, want := surfaceIDs(described.GetSurfaces()), surfaceIDs(listed.GetSurfaces()); !reflect.DeepEqual(got, want) {
				t.Fatalf("Describe surfaces = %v, ListSurfaces = %v", got, want)
			}
		})
	}
}

func surfaceIDs(surfaces []*factsv1.Surface) []string {
	ids := make([]string, 0, len(surfaces))
	for _, surface := range surfaces {
		ids = append(ids, surface.GetId())
	}
	sort.Strings(ids)
	return ids
}

func TestDescribeNormalizesGoProviderFacts(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/generic\n\ngo 1.25\n")
	provider := fakeProvider{
		language: "go",
		analyzer: "go-code-graph",
		result: &factsv1.LanguageGraph{Graph: &commonv1.CodeGraph{Nodes: []*commonv1.CodeGraphNode{
			{
				Id:   "go_import_spec:main.go:fmt",
				Name: "fmt",
				Path: "main.go",
				Attributes: map[string]string{
					"kind":        "go_import_spec",
					"import_path": `"fmt"`,
					"start_line":  "3",
				},
			},
			{
				Id:   "go_call:main.go:fmt.Println",
				Name: "fmt.Println",
				Path: "main.go",
				Attributes: map[string]string{
					"kind":   "go_call",
					"callee": "fmt.Println",
				},
			},
		}}},
	}

	report, err := NewService(WithBroker(NewBroker(provider))).Describe(context.Background(), &factsv1.DescribeCodeFactsRequest{
		Target:  &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_PATH, Path: root},
		Include: []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_IMPORTS},
	})
	if err != nil {
		t.Fatalf("Describe() error = %v", err)
	}
	if len(report.GetFacts()) != 1 {
		t.Fatalf("facts = %d, want 1 import fact: %#v", len(report.GetFacts()), report.GetFacts())
	}
	fact := report.GetFacts()[0]
	if fact.GetFamily() != factsv1.FactFamily_FACT_FAMILY_IMPORTS || fact.GetSubject() != `"fmt"` {
		t.Fatalf("fact = %#v, want fmt import", fact)
	}
	if fact.GetAttributes()["import_path"] != `"fmt"` || fact.GetEvidence()[0].GetRange().GetStartLine() != 3 {
		t.Fatalf("fact attributes/evidence not preserved: %#v", fact)
	}
}

func TestDescribeMapsGoRouteRegistrationFactsToCalls(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/routes\n\ngo 1.25\n")
	provider := fakeProvider{
		language: "go",
		analyzer: "go-code-graph",
		result: &factsv1.LanguageGraph{Graph: &commonv1.CodeGraph{Nodes: []*commonv1.CodeGraphNode{
			{
				Id:   "go_route_registration:routes.go:1",
				Name: "POST /upload",
				Path: "routes.go",
				Attributes: map[string]string{
					"kind":             "GO_NODE_KIND_ROUTE_REGISTRATION",
					"route_path":       "/upload",
					"http_method":      "POST",
					"router_framework": "gorilla/mux",
				},
			},
		}}},
	}

	report, err := NewService(WithBroker(NewBroker(provider))).Describe(context.Background(), &factsv1.DescribeCodeFactsRequest{
		Target:  &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_PATH, Path: root},
		Include: []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_CALLS},
	})
	if err != nil {
		t.Fatalf("Describe() error = %v", err)
	}
	if len(report.GetFacts()) != 1 {
		t.Fatalf("facts = %d, want 1 route call fact: %#v", len(report.GetFacts()), report.GetFacts())
	}
	fact := report.GetFacts()[0]
	if fact.GetFamily() != factsv1.FactFamily_FACT_FAMILY_CALLS || fact.GetSubject() != "/upload" {
		t.Fatalf("fact = %#v, want route mapped to calls with route_path subject", fact)
	}
	if fact.GetKind() != "go_route_registration" {
		t.Fatalf("kind = %q, want go_route_registration", fact.GetKind())
	}
}

func TestDescribeNormalizesTypeScriptProviderFacts(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "package.json"), `{"scripts":{"build":"tsc"}}`)
	writeFile(t, filepath.Join(root, "tsconfig.json"), `{"compilerOptions":{"strict":true}}`)
	provider := fakeProvider{
		language: "typescript",
		analyzer: "typescript-code-graph",
		result: &factsv1.LanguageGraph{Graph: &commonv1.CodeGraph{Nodes: []*commonv1.CodeGraphNode{
			{
				Id:   "ts_import_binding:src/widget.tsx:1:1:Client",
				Name: "Client",
				Path: "src/widget.tsx",
				Attributes: map[string]string{
					"kind":          "TS_NODE_KIND_IMPORT_BINDING",
					"source_module": "./gen/client",
					"import_kind":   "namespace",
				},
			},
			{
				Id:   "ts_call:src/widget.tsx:4:3:createConnectClient",
				Name: "createConnectClient",
				Path: "src/widget.tsx",
				Attributes: map[string]string{
					"kind":                  "TS_NODE_KIND_CALL",
					"callee":                "createConnectClient",
					"enclosing_declaration": "UsageCard",
				},
			},
		}}},
	}

	report, err := NewService(WithBroker(NewBroker(provider))).Describe(context.Background(), &factsv1.DescribeCodeFactsRequest{
		Target:  &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_PROJECT, Path: root},
		Include: []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_CALLS},
	})
	if err != nil {
		t.Fatalf("Describe() error = %v", err)
	}
	if len(report.GetFacts()) != 1 {
		t.Fatalf("facts = %d, want 1 call fact: %#v", len(report.GetFacts()), report.GetFacts())
	}
	if got := report.GetFacts()[0].GetAttributes()["enclosing_declaration"]; got != "UsageCard" {
		t.Fatalf("enclosing_declaration = %q, want UsageCard", got)
	}
}

func TestProtoAdoptionRecognizesGeneratedProtoTypeScriptAlias(t *testing.T) {
	repo, _ := writeScenarioFixture(t, "proto-health")
	provider := fakeProvider{
		language: "typescript",
		analyzer: "typescript-code-graph",
		result: &factsv1.LanguageGraph{Graph: &commonv1.CodeGraph{Nodes: []*commonv1.CodeGraphNode{
			{
				Id:   "ts_import_binding:src/api/health.ts:1:1:ResponseSchema",
				Name: "ResponseSchema",
				Path: "src/api/health.ts",
				Attributes: map[string]string{
					"kind":          "ts_import_binding",
					"source_module": "@vrooli/proto-types/proto-health/v1/health/health_pb",
					"import_kind":   "named",
				},
			},
		}}},
	}

	report, err := NewService(WithBroker(NewBroker(provider))).ProtoAdoption(context.Background(), &factsv1.CheckProtoAdoptionRequest{
		Target:   &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_SCENARIO, Scenario: "proto-health", RepoRoot: repo},
		Surfaces: []string{"ui"},
	})
	if err != nil {
		t.Fatalf("ProtoAdoption() error = %v", err)
	}
	requireProofFact(t, report.GetFacts(), "ui", factsv1.EvidenceStatus_EVIDENCE_STATUS_PROVEN)
}

func TestProtoAdoptionMarksSurfaceUnknownWhenAnalyzerUnavailable(t *testing.T) {
	repo, _ := writeScenarioFixture(t, "proto-health")
	provider := fakeProvider{
		language: "typescript",
		analyzer: "typescript-code-graph",
		err:      ProviderUnavailableError{Analyzer: "typescript-code-graph", Err: errors.New("sidecar unavailable")},
	}

	report, err := NewService(WithBroker(NewBroker(provider))).ProtoAdoption(context.Background(), &factsv1.CheckProtoAdoptionRequest{
		Target:   &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_SCENARIO, Scenario: "proto-health", RepoRoot: repo},
		Surfaces: []string{"ui"},
	})
	if err != nil {
		t.Fatalf("ProtoAdoption() error = %v", err)
	}
	requireProofFact(t, report.GetFacts(), "ui", factsv1.EvidenceStatus_EVIDENCE_STATUS_UNKNOWN)
	if len(report.GetWarnings()) == 0 || report.GetWarnings()[0].GetStatus() != factsv1.EvidenceStatus_EVIDENCE_STATUS_UNKNOWN {
		t.Fatalf("warnings = %#v, want unknown analyzer warning", report.GetWarnings())
	}
}

func TestProtoAdoptionScopesGeneratedImportsToSurfaceParseUnit(t *testing.T) {
	repo, scenarioRoot := writeScenarioFixture(t, "proto-health")
	provider := unitProvider{
		language: "go",
		analyzer: "go-code-graph",
		extract: func(unit *factsv1.ParseUnit) *factsv1.LanguageGraph {
			if unit.GetRootPath() != filepath.Join(scenarioRoot, "cli") {
				return &factsv1.LanguageGraph{Graph: &commonv1.CodeGraph{}}
			}
			return &factsv1.LanguageGraph{Graph: &commonv1.CodeGraph{Nodes: []*commonv1.CodeGraphNode{
				protoImportNode("domains/describe/handlers.go", "github.com/vrooli/vrooli/packages/proto/gen/go/proto-health/v1/validation"),
			}}}
		},
	}

	report, err := NewService(WithBroker(NewBroker(provider))).ProtoAdoption(context.Background(), &factsv1.CheckProtoAdoptionRequest{
		Target:   &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_SCENARIO, Scenario: "proto-health", RepoRoot: repo},
		Surfaces: []string{"api", "cli"},
	})
	if err != nil {
		t.Fatalf("ProtoAdoption() error = %v", err)
	}
	requireProofFact(t, report.GetFacts(), "api", factsv1.EvidenceStatus_EVIDENCE_STATUS_MISSING)
	requireProofFact(t, report.GetFacts(), "cli", factsv1.EvidenceStatus_EVIDENCE_STATUS_PROVEN)
}

func TestDescribeProviderUnavailableIsTypedWarning(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/generic\n\ngo 1.25\n")
	provider := fakeProvider{
		language: "go",
		analyzer: "go-code-graph",
		err:      ProviderUnavailableError{Analyzer: "go-code-graph", Err: errors.New("connection refused")},
	}

	report, err := NewService(WithBroker(NewBroker(provider))).Describe(context.Background(), &factsv1.DescribeCodeFactsRequest{
		Target:  &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_PATH, Path: root},
		Include: []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_IMPORTS},
	})
	if err != nil {
		t.Fatalf("Describe() error = %v", err)
	}
	if len(report.GetWarnings()) == 0 || report.GetWarnings()[0].GetStatus() != factsv1.EvidenceStatus_EVIDENCE_STATUS_UNKNOWN {
		t.Fatalf("warnings = %#v, want unknown provider warning", report.GetWarnings())
	}
}

func TestDescribeProviderUnavailableStrictReturnsError(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/generic\n\ngo 1.25\n")
	provider := fakeProvider{
		language: "go",
		analyzer: "go-code-graph",
		err:      ProviderUnavailableError{Analyzer: "go-code-graph", Err: errors.New("connection refused")},
	}

	_, err := NewService(WithBroker(NewBroker(provider))).Describe(context.Background(), &factsv1.DescribeCodeFactsRequest{
		Target:  &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_PATH, Path: root, Strict: true},
		Include: []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_IMPORTS},
	})
	if err == nil {
		t.Fatal("Describe() error = nil, want strict provider error")
	}
}

func TestClassifyProviderErrorMapsUnimplementedToUnsupported(t *testing.T) {
	err := classifyProviderError("typescript-code-graph", connect.NewError(connect.CodeUnimplemented, errors.New("workspace_unsupported")))
	var unsupported ProviderUnsupportedError
	if !errors.As(err, &unsupported) {
		t.Fatalf("classified error = %T %[1]v, want ProviderUnsupportedError", err)
	}
}

func TestDescribeProviderUnsupportedIsTypedWarning(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "tsconfig.json"), `{"compilerOptions":{"strict":true}}`)
	provider := fakeProvider{
		language: "typescript",
		analyzer: "typescript-code-graph",
		err:      ProviderUnsupportedError{Analyzer: "typescript-code-graph", Err: errors.New("workspace_unsupported")},
	}

	report, err := NewService(WithBroker(NewBroker(provider))).Describe(context.Background(), &factsv1.DescribeCodeFactsRequest{
		Target:  &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_PROJECT, Path: root},
		Include: []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_IMPORTS},
	})
	if err != nil {
		t.Fatalf("Describe() error = %v", err)
	}
	if len(report.GetWarnings()) == 0 || report.GetWarnings()[0].GetStatus() != factsv1.EvidenceStatus_EVIDENCE_STATUS_UNSUPPORTED {
		t.Fatalf("warnings = %#v, want unsupported provider warning", report.GetWarnings())
	}
}

func TestDescribeProviderUnsupportedStrictReturnsError(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "tsconfig.json"), `{"compilerOptions":{"strict":true}}`)
	provider := fakeProvider{
		language: "typescript",
		analyzer: "typescript-code-graph",
		err:      ProviderUnsupportedError{Analyzer: "typescript-code-graph", Err: errors.New("workspace_unsupported")},
	}

	_, err := NewService(WithBroker(NewBroker(provider))).Describe(context.Background(), &factsv1.DescribeCodeFactsRequest{
		Target:  &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_PROJECT, Path: root, Strict: true},
		Include: []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_IMPORTS},
	})
	if err == nil {
		t.Fatal("Describe() error = nil, want strict provider error")
	}
}

func TestDescribeHonorsLanguageFilter(t *testing.T) {
	repo, _ := writeScenarioFixture(t, "proto-health")
	goProvider := &countingProvider{fakeProvider: fakeProvider{language: "go", analyzer: "go-code-graph"}}
	tsProvider := &countingProvider{fakeProvider: fakeProvider{language: "typescript", analyzer: "typescript-code-graph"}}

	_, err := NewService(WithBroker(NewBroker(goProvider, tsProvider))).Describe(context.Background(), &factsv1.DescribeCodeFactsRequest{
		Target:  &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_SCENARIO, Scenario: "proto-health", RepoRoot: repo, LanguageFilter: []string{"go"}},
		Include: []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_IMPORTS},
	})
	if err != nil {
		t.Fatalf("Describe() error = %v", err)
	}
	if goProvider.calls != 3 {
		t.Fatalf("go provider calls = %d, want 3", goProvider.calls)
	}
	if tsProvider.calls != 0 {
		t.Fatalf("typescript provider calls = %d, want 0", tsProvider.calls)
	}
}

func TestDescribeCachesRepeatedSelectiveFactRequest(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/generic\n\ngo 1.25\n")
	writeFile(t, filepath.Join(root, "main.go"), "package main\n\nimport \"fmt\"\n")
	provider := &countingProvider{fakeProvider: fakeProvider{
		language: "go",
		analyzer: "go-code-graph",
		result: &factsv1.LanguageGraph{GraphHash: "graph-one", Graph: &commonv1.CodeGraph{Nodes: []*commonv1.CodeGraphNode{
			{
				Id:   "go_import_spec:main.go:fmt",
				Name: "fmt",
				Path: "main.go",
				Attributes: map[string]string{
					"kind":        "GO_NODE_KIND_IMPORT_SPEC",
					"import_path": `"fmt"`,
				},
			},
		}}},
	}}
	svc := NewService(WithBroker(NewBroker(provider)))
	req := &factsv1.DescribeCodeFactsRequest{
		Target:   &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_PATH, Path: root},
		Include:  []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_IMPORTS},
		UseCache: true,
	}

	first, err := svc.Describe(context.Background(), req)
	if err != nil {
		t.Fatalf("first Describe() error = %v", err)
	}
	second, err := svc.Describe(context.Background(), req)
	if err != nil {
		t.Fatalf("second Describe() error = %v", err)
	}
	if provider.calls != 1 {
		t.Fatalf("provider calls = %d, want 1", provider.calls)
	}
	if first.GetCache().GetHit() {
		t.Fatalf("first cache hit = true, want miss")
	}
	if !second.GetCache().GetHit() || second.GetCache().GetState() != "hit" {
		t.Fatalf("second cache metadata = %#v, want hit", second.GetCache())
	}
	status, err := svc.CacheStatus(context.Background(), &factsv1.GetCacheStatusRequest{Target: req.GetTarget()})
	if err != nil {
		t.Fatalf("CacheStatus() error = %v", err)
	}
	if status.GetEntries() != 2 {
		t.Fatalf("cache entries = %d, want graph + report entries", status.GetEntries())
	}
}

func TestDescribeCacheInvalidatesWhenSourceChanges(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/generic\n\ngo 1.25\n")
	sourcePath := filepath.Join(root, "main.go")
	writeFile(t, sourcePath, "package main\n\nimport \"fmt\"\n")
	provider := &countingProvider{fakeProvider: fakeProvider{
		language: "go",
		analyzer: "go-code-graph",
		result: &factsv1.LanguageGraph{GraphHash: "graph-one", Graph: &commonv1.CodeGraph{Nodes: []*commonv1.CodeGraphNode{
			{
				Id:   "go_import_spec:main.go:fmt",
				Name: "fmt",
				Path: "main.go",
				Attributes: map[string]string{
					"kind":        "GO_NODE_KIND_IMPORT_SPEC",
					"import_path": `"fmt"`,
				},
			},
		}}},
	}}
	svc := NewService(WithBroker(NewBroker(provider)))
	req := &factsv1.DescribeCodeFactsRequest{
		Target:   &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_PATH, Path: root},
		Include:  []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_IMPORTS},
		UseCache: true,
	}

	if _, err := svc.Describe(context.Background(), req); err != nil {
		t.Fatalf("first Describe() error = %v", err)
	}
	writeFile(t, sourcePath, "package main\n\nimport \"os\"\n")
	second, err := svc.Describe(context.Background(), req)
	if err != nil {
		t.Fatalf("second Describe() error = %v", err)
	}
	if provider.calls != 2 {
		t.Fatalf("provider calls = %d, want 2 after source hash changed", provider.calls)
	}
	if second.GetCache().GetHit() || second.GetCache().GetState() != "miss" {
		t.Fatalf("second cache metadata = %#v, want miss after source change", second.GetCache())
	}
}

func TestSourceFingerprintIgnoresMTimeOnlyChurn(t *testing.T) {
	root := t.TempDir()
	sourcePath := filepath.Join(root, "main.go")
	writeFile(t, sourcePath, "package main\n")
	first := fileStatSignature(root, []string{sourcePath})
	nextTime := time.Now().Add(2 * time.Hour)
	if err := os.Chtimes(sourcePath, nextTime, nextTime); err != nil {
		t.Fatalf("touch source: %v", err)
	}
	second := fileStatSignature(root, []string{sourcePath})
	if second != first {
		t.Fatalf("signature changed after mtime-only touch: %s != %s", second, first)
	}
}

func TestSourceFingerprintChangesWhenContentChanges(t *testing.T) {
	root := t.TempDir()
	sourcePath := filepath.Join(root, "main.go")
	writeFile(t, sourcePath, "package main\n")
	first := fileStatSignature(root, []string{sourcePath})
	writeFile(t, sourcePath, "package main\n\nfunc main() {}\n")
	second := fileStatSignature(root, []string{sourcePath})
	if second == first {
		t.Fatalf("signature did not change after content edit: %s", second)
	}
}

func TestSourceFingerprintStatTierSkipsContentReadsWhenUnchanged(t *testing.T) {
	sourceFileHashMemo = newFileHashMemo(sourceFileHashMemoCapacity)
	sourceSignatureMemo = newFileHashMemo(sourceSignatureMemoCapacity)
	root := t.TempDir()
	paths := make([]string, 0, 20)
	for i := 0; i < 20; i++ {
		path := filepath.Join(root, fmt.Sprintf("file_%02d.go", i))
		writeFile(t, path, fmt.Sprintf("package demo\n\nfunc F%d() {}\n", i))
		paths = append(paths, path)
	}
	before := sourceFileReads.Load()
	first := fileStatSignature(root, paths)
	if reads := sourceFileReads.Load() - before; reads != int64(len(paths)) {
		t.Fatalf("cold signature read %d files, want %d", reads, len(paths))
	}

	// Unchanged stat state: no file may be opened.
	before = sourceFileReads.Load()
	second := fileStatSignature(root, paths)
	if second != first {
		t.Fatalf("stat-tier signature %s differs from cold signature %s", second, first)
	}
	if reads := sourceFileReads.Load() - before; reads != 0 {
		t.Fatalf("unchanged file set read %d files, want 0", reads)
	}

	// A content change with a new mtime must miss both tiers, read only the
	// changed file, and produce a different signature.
	changed := paths[3]
	writeFile(t, changed, "package demo\n\nfunc Changed() {}\n")
	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(changed, future, future); err != nil {
		t.Fatal(err)
	}
	before = sourceFileReads.Load()
	third := fileStatSignature(root, paths)
	if third == first {
		t.Fatalf("signature did not change after content edit: %s", third)
	}
	if reads := sourceFileReads.Load() - before; reads != 1 {
		t.Fatalf("edited file set read %d files, want 1", reads)
	}

	// An mtime-only touch misses the stat tier but must re-read only that file
	// and land on the previous signature, preserving the mtime-churn contract.
	later := time.Now().Add(2 * time.Hour)
	if err := os.Chtimes(changed, later, later); err != nil {
		t.Fatal(err)
	}
	before = sourceFileReads.Load()
	fourth := fileStatSignature(root, paths)
	if fourth != third {
		t.Fatalf("signature changed after mtime-only touch: %s != %s", fourth, third)
	}
	if reads := sourceFileReads.Load() - before; reads != 1 {
		t.Fatalf("touched file set read %d files, want 1", reads)
	}

	// Removing a file changes the stat digest and the signature.
	if err := os.Remove(paths[7]); err != nil {
		t.Fatal(err)
	}
	fifth := fileStatSignature(root, paths)
	if fifth == fourth {
		t.Fatalf("signature did not change after file removal: %s", fifth)
	}

	// The stat tier must answer without the per-file memo: a fleet pass that
	// evicted every per-file entry still costs zero reads for unchanged sets.
	sourceFileHashMemo = newFileHashMemo(sourceFileHashMemoCapacity)
	before = sourceFileReads.Load()
	if sixth := fileStatSignature(root, paths); sixth != fifth {
		t.Fatalf("stat-tier signature %s differs after per-file memo eviction: %s", sixth, fifth)
	}
	if reads := sourceFileReads.Load() - before; reads != 0 {
		t.Fatalf("unchanged file set read %d files after memo eviction, want 0", reads)
	}
}

func TestCacheSupersedeOnPutMemory(t *testing.T) {
	exerciseCacheSupersedeOnPut(t, NewMemoryCacheRepository())
}

func TestCacheSupersedeOnPutSQLite(t *testing.T) {
	db := openCacheTestDB(t)
	exerciseCacheSupersedeOnPut(t, NewSQLiteCacheRepository(db))
}

func TestCacheDistinctLogicalIdentitiesCoexistMemory(t *testing.T) {
	exerciseCacheDistinctLogicalIdentitiesCoexist(t, NewMemoryCacheRepository())
}

func TestCacheDistinctLogicalIdentitiesCoexistSQLite(t *testing.T) {
	db := openCacheTestDB(t)
	exerciseCacheDistinctLogicalIdentitiesCoexist(t, NewSQLiteCacheRepository(db))
}

func TestMigrateCacheSchemaIsIdempotentOnPopulatedLegacyTable(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	_, err = db.ExecContext(ctx, `
CREATE TABLE code_facts_cache_entries (
  cache_key TEXT PRIMARY KEY,
  scope TEXT NOT NULL,
  target_root TEXT NOT NULL,
  analyzer TEXT NOT NULL,
  provider TEXT NOT NULL,
  provider_version TEXT NOT NULL,
  schema_version TEXT NOT NULL,
  graph_hash TEXT NOT NULL,
  source_hash TEXT NOT NULL,
  config_hash TEXT NOT NULL,
  family_key TEXT NOT NULL,
  payload_json TEXT NOT NULL,
  warnings_json TEXT NOT NULL DEFAULT '[]',
  extraction_ms INTEGER NOT NULL DEFAULT 0,
  created_at_unix INTEGER NOT NULL,
  last_used_at_unix INTEGER NOT NULL,
  hit_count INTEGER NOT NULL DEFAULT 0
)`)
	if err != nil {
		t.Fatalf("create legacy cache table: %v", err)
	}
	_, err = db.ExecContext(ctx, `
INSERT INTO code_facts_cache_entries (
  cache_key, scope, target_root, analyzer, provider, provider_version, schema_version,
  graph_hash, source_hash, config_hash, family_key, payload_json, warnings_json,
  extraction_ms, created_at_unix, last_used_at_unix, hit_count
) VALUES ('legacy-key', 'graph', '/target', 'analyzer', 'provider', 'provider:v1', ?,
  'graph', 'source', 'config', 'go', '{"nodes":[]}', '[]', 7, 1, 1, 0)`, cacheSchemaVersion)
	if err != nil {
		t.Fatalf("seed legacy cache table: %v", err)
	}
	if err := MigrateCacheSchema(ctx, db); err != nil {
		t.Fatalf("first migration: %v", err)
	}
	if err := MigrateCacheSchema(ctx, db); err != nil {
		t.Fatalf("second migration: %v", err)
	}
	if err := apidb.EnsureSchemas(ctx, db, apidb.SchemaProviderFunc(CacheSchema)); err != nil {
		t.Fatalf("EnsureSchemas after migration: %v", err)
	}
	var logicalKey string
	var payloadBytes int64
	if err := db.QueryRowContext(ctx, `SELECT logical_key, payload_bytes FROM code_facts_cache_entries WHERE cache_key = 'legacy-key'`).Scan(&logicalKey, &payloadBytes); err != nil {
		t.Fatalf("read migrated cache row: %v", err)
	}
	if logicalKey != "legacy-key" {
		t.Fatalf("logical_key = %q, want legacy-key", logicalKey)
	}
	if payloadBytes != int64(len(`{"nodes":[]}`)) {
		t.Fatalf("payload_bytes = %d, want %d", payloadBytes, len(`{"nodes":[]}`))
	}
}

func TestCacheBudgetEvictsLRUAndRefreshChangesOrderMemory(t *testing.T) {
	exerciseCacheBudgetEvictsLRUAndRefreshChangesOrder(t, func(maxBytes int64) CacheRepository {
		return NewMemoryCacheRepository(maxBytes)
	})
}

func TestCacheBudgetEvictsLRUAndRefreshChangesOrderSQLite(t *testing.T) {
	db := openCacheTestDB(t)
	exerciseCacheBudgetEvictsLRUAndRefreshChangesOrder(t, func(maxBytes int64) CacheRepository {
		return NewSQLiteCacheRepository(db, maxBytes)
	})
}

func TestCacheSweepDropsStaleSchemaAndEnforcesBudgetMemory(t *testing.T) {
	repo := NewMemoryCacheRepository(0)
	exerciseCacheSweepDropsStaleSchemaAndEnforcesBudget(t, repo, func(maxBytes int64) CacheRepository {
		mem := repo.(*memoryCacheRepository)
		mem.maxBytes = maxBytes
		return repo
	})
}

func TestCacheSweepDropsStaleSchemaAndEnforcesBudgetSQLite(t *testing.T) {
	db := openCacheTestDB(t)
	repo := NewSQLiteCacheRepository(db, 0)
	exerciseCacheSweepDropsStaleSchemaAndEnforcesBudget(t, repo, func(maxBytes int64) CacheRepository {
		return NewSQLiteCacheRepository(db, maxBytes)
	})
}

func TestCachePayloadRoundTripMemory(t *testing.T) {
	exerciseCachePayloadRoundTrip(t, NewMemoryCacheRepository())
}

func TestCachePayloadRoundTripSQLite(t *testing.T) {
	db := openCacheTestDB(t)
	exerciseCachePayloadRoundTrip(t, NewSQLiteCacheRepository(db, 0))
}

func TestSQLiteCacheStatusDoesNotMaterializePayloads(t *testing.T) {
	t.Parallel()
	db := openCacheTestDB(t)
	repo := NewSQLiteCacheRepository(db, 0)
	ctx := context.Background()
	entry := cacheTestEntry("metadata-only-status", "metadata-only-status", "source")
	entry.TargetRoot = "/metadata-only"
	if err := repo.PutGraph(ctx, entry, cacheTestGraph("metadata-only-status")); err != nil {
		t.Fatalf("PutGraph: %v", err)
	}
	entries, err := repo.Status(ctx, entry.TargetRoot, entry.Key)
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("Status entries = %d, want 1", len(entries))
	}
	got := entries[0]
	if got.PayloadBytes == 0 || got.Codec != cacheCodecGzipProto {
		t.Fatalf("metadata missing payload size/codec: %#v", got)
	}
	if got.PayloadJSON != "" || got.WarningsJSON != "" {
		t.Fatalf("status materialized cache bodies: payload=%d warnings=%d", len(got.PayloadJSON), len(got.WarningsJSON))
	}
}

func TestCacheStatusReportsBudgetTotalsAndScopes(t *testing.T) {
	repo := NewMemoryCacheRepository(4096)
	ctx := context.Background()
	targetRoot := t.TempDir()
	graphEntry := cacheTestEntry("status-graph", "status-graph", "source")
	graphEntry.TargetRoot = targetRoot
	reportEntry := cacheTestEntry("status-report", "status-report", "source")
	reportEntry.TargetRoot = targetRoot
	reportEntry.FamilyKey = "FACT_FAMILY_IMPORTS"
	if err := repo.PutGraph(ctx, graphEntry, cacheTestGraph("status-graph")); err != nil {
		t.Fatalf("PutGraph: %v", err)
	}
	if err := repo.PutReport(ctx, reportEntry, &factsv1.CodeFactsReport{
		Target: &factsv1.TargetContext{RootPath: targetRoot},
		Facts:  []*factsv1.GenericFact{{Family: factsv1.FactFamily_FACT_FAMILY_IMPORTS, Subject: "fmt"}},
	}); err != nil {
		t.Fatalf("PutReport: %v", err)
	}
	svc := NewService(WithCacheRepository(repo))
	status, err := svc.CacheStatus(ctx, &factsv1.GetCacheStatusRequest{Target: &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_PATH, Path: targetRoot}})
	if err != nil {
		t.Fatalf("CacheStatus: %v", err)
	}
	if status.GetEntries() != 2 || status.GetTotalRows() != 2 {
		t.Fatalf("entries=%d total_rows=%d, want 2/2", status.GetEntries(), status.GetTotalRows())
	}
	if status.GetBudgetBytes() != 4096 {
		t.Fatalf("budget bytes = %d, want 4096", status.GetBudgetBytes())
	}
	if status.GetTotalPayloadBytes() == 0 || status.GetUtilization() <= 0 {
		t.Fatalf("payload bytes=%d utilization=%f, want positive", status.GetTotalPayloadBytes(), status.GetUtilization())
	}
	if len(status.GetScopes()) != 2 {
		t.Fatalf("scopes = %d, want graph and report", len(status.GetScopes()))
	}
}

func TestClearCacheAllDryRunAndDelete(t *testing.T) {
	repo := NewMemoryCacheRepository()
	ctx := context.Background()
	targetRoot := t.TempDir()
	first := cacheTestEntry("clear-a", "clear-a", "source")
	first.TargetRoot = targetRoot
	if err := repo.PutGraph(ctx, first, cacheTestGraph("clear-a")); err != nil {
		t.Fatalf("PutGraph(a): %v", err)
	}
	second := cacheTestEntry("clear-b", "clear-b", "source")
	second.TargetRoot = t.TempDir()
	if err := repo.PutGraph(ctx, second, cacheTestGraph("clear-b")); err != nil {
		t.Fatalf("PutGraph(b): %v", err)
	}
	svc := NewService(WithCacheRepository(repo))
	dryRun, err := svc.ClearCache(ctx, &factsv1.ClearCacheRequest{All: true, DryRun: true})
	if err != nil {
		t.Fatalf("ClearCache(all dry-run): %v", err)
	}
	if dryRun.GetMatchedEntries() != 2 || dryRun.GetClearedEntries() != 0 {
		t.Fatalf("dry-run = %#v, want 2 matched and 0 cleared", dryRun)
	}
	status, err := svc.CacheStatus(ctx, &factsv1.GetCacheStatusRequest{Target: &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_PATH, Path: targetRoot}})
	if err != nil {
		t.Fatalf("CacheStatus after dry-run: %v", err)
	}
	if status.GetTotalRows() != 2 {
		t.Fatalf("total rows after dry-run = %d, want 2", status.GetTotalRows())
	}
	cleared, err := svc.ClearCache(ctx, &factsv1.ClearCacheRequest{All: true})
	if err != nil {
		t.Fatalf("ClearCache(all): %v", err)
	}
	if cleared.GetMatchedEntries() != 2 || cleared.GetClearedEntries() != 2 {
		t.Fatalf("cleared = %#v, want 2 matched and 2 cleared", cleared)
	}
	status, err = svc.CacheStatus(ctx, &factsv1.GetCacheStatusRequest{Target: &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_PATH, Path: targetRoot}})
	if err != nil {
		t.Fatalf("CacheStatus after clear: %v", err)
	}
	if status.GetTotalRows() != 0 {
		t.Fatalf("total rows after clear = %d, want 0", status.GetTotalRows())
	}
}

func TestSQLiteCacheCompressesGraphPayload(t *testing.T) {
	db := openCacheTestDB(t)
	repo := NewSQLiteCacheRepository(db, 0)
	graph := largeCacheTestGraph(2000)
	rawPayload, _, err := marshalGraphResult(graph)
	if err != nil {
		t.Fatalf("marshal raw graph: %v", err)
	}
	entry := cacheTestEntry("compressed-key", "compressed-unit", "source")
	if err := repo.PutGraph(context.Background(), entry, graph); err != nil {
		t.Fatalf("PutGraph: %v", err)
	}
	entries, err := repo.Status(context.Background(), "/target", "")
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(entries))
	}
	if entries[0].Codec != cacheCodecGzipProto {
		t.Fatalf("codec = %q, want gzip+proto", entries[0].Codec)
	}
	if entries[0].PayloadBytes >= int64(len(rawPayload))/3 {
		t.Fatalf("compressed payload bytes = %d, raw bytes = %d, want at least 3x reduction", entries[0].PayloadBytes, len(rawPayload))
	}
}

func TestSQLiteCacheHitDoesNotRewriteStorage(t *testing.T) {
	db := openCacheTestDB(t)
	repo := NewSQLiteCacheRepository(db, 0)
	entry := cacheTestEntry("read-only-hit", "read-only-hit", "source")
	if err := repo.PutGraph(context.Background(), entry, cacheTestGraph("read-only-hit")); err != nil {
		t.Fatalf("PutGraph: %v", err)
	}
	var before int64
	if err := db.QueryRow(`SELECT total_changes()`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, err := repo.GetGraph(context.Background(), entry.Key); err != nil || !ok {
		t.Fatalf("GetGraph ok=%v err=%v", ok, err)
	}
	var after int64
	if err := db.QueryRow(`SELECT total_changes()`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatalf("cache hit changed SQLite rows: before=%d after=%d", before, after)
	}
}

func TestSQLiteCacheCleanupIsTTLandBatchBounded(t *testing.T) {
	db := openCacheTestDB(t)
	repo := NewSQLiteCacheRepository(db, 0)
	for index := 0; index < cacheCleanupBatch+5; index++ {
		key := fmt.Sprintf("expired-%03d", index)
		entry := cacheTestEntry(key, key, key)
		entry.CreatedAtUnix = time.Now().Add(-DefaultCacheTTL - time.Hour).Unix()
		if err := repo.PutGraph(context.Background(), entry, cacheTestGraph(key)); err != nil {
			t.Fatalf("PutGraph(%d): %v", index, err)
		}
	}
	sweep, err := repo.Sweep(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if sweep.ExpiredRows != cacheCleanupBatch {
		t.Fatalf("expired rows = %d, want bounded batch %d", sweep.ExpiredRows, cacheCleanupBatch)
	}
	stats, err := repo.Stats(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stats.TotalRows != 5 {
		t.Fatalf("remaining rows = %d, want 5", stats.TotalRows)
	}
}

func TestSQLiteReportCacheReadsOnlyRequestedNormalizedFactRows(t *testing.T) {
	db := openCacheTestDB(t)
	repo := NewSQLiteCacheRepository(db, 0)
	entry := cacheTestEntry("paged-report", "paged-report", "source")
	report := &factsv1.CodeFactsReport{TotalFacts: 5}
	for index := 0; index < 5; index++ {
		report.Facts = append(report.Facts, &factsv1.GenericFact{Id: fmt.Sprintf("fact-%d", index), Subject: fmt.Sprintf("subject-%d", index)})
	}
	if err := repo.PutReport(context.Background(), entry, report); err != nil {
		t.Fatal(err)
	}
	page, _, ok, err := repo.GetReportPage(context.Background(), entry.Key, 2, 2)
	if err != nil || !ok {
		t.Fatalf("GetReportPage ok=%v err=%v", ok, err)
	}
	if len(page.GetFacts()) != 2 || page.GetFacts()[0].GetId() != "fact-2" || page.GetFacts()[1].GetId() != "fact-3" {
		t.Fatalf("bounded normalized page = %+v", page.GetFacts())
	}
	var rows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM code_facts_cache_report_facts WHERE cache_key=?`, entry.Key).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 5 {
		t.Fatalf("normalized fact rows = %d, want 5", rows)
	}
}

func TestClearCacheDryRunDoesNotDeleteEntries(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/generic\n\ngo 1.25\n")
	writeFile(t, filepath.Join(root, "main.go"), "package main\n")
	provider := &countingProvider{fakeProvider: fakeProvider{
		language: "go",
		analyzer: "go-code-graph",
		result:   &factsv1.LanguageGraph{GraphHash: "graph-one", Graph: &commonv1.CodeGraph{}},
	}}
	svc := NewService(WithBroker(NewBroker(provider)))
	target := &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_PATH, Path: root}
	if _, err := svc.Describe(context.Background(), &factsv1.DescribeCodeFactsRequest{
		Target: target, Include: []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_IMPORTS}, UseCache: true,
	}); err != nil {
		t.Fatalf("Describe() error = %v", err)
	}

	dryRun, err := svc.ClearCache(context.Background(), &factsv1.ClearCacheRequest{Target: target, DryRun: true})
	if err != nil {
		t.Fatalf("ClearCache(dry-run) error = %v", err)
	}
	if dryRun.GetMatchedEntries() == 0 || dryRun.GetClearedEntries() != 0 {
		t.Fatalf("dry-run response = %#v, want matched without clear", dryRun)
	}
	status, err := svc.CacheStatus(context.Background(), &factsv1.GetCacheStatusRequest{Target: target})
	if err != nil {
		t.Fatalf("CacheStatus() error = %v", err)
	}
	if status.GetEntries() != dryRun.GetMatchedEntries() {
		t.Fatalf("entries after dry-run = %d, want %d", status.GetEntries(), dryRun.GetMatchedEntries())
	}
}

func TestDescribeJavaScriptPackageRoutesToGraphProvider(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "package.json"), `{"scripts":{"build":"node index.js"}}`)
	writeFile(t, filepath.Join(root, "index.js"), "console.log('hi')\n")
	provider := &countingProvider{fakeProvider: fakeProvider{language: "javascript", analyzer: "typescript-code-graph", result: &factsv1.LanguageGraph{Graph: &commonv1.CodeGraph{}}}}

	report, err := NewService(WithBroker(NewBroker(provider))).Describe(context.Background(), &factsv1.DescribeCodeFactsRequest{
		Target:  &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_PATH, Path: root},
		Include: []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_IMPORTS, factsv1.FactFamily_FACT_FAMILY_PARSE_UNITS},
	})
	if err != nil {
		t.Fatalf("Describe() error = %v", err)
	}
	if provider.calls != 1 {
		t.Fatalf("provider calls = %d, want one JavaScript graph call", provider.calls)
	}
	if len(report.GetParseUnits()) != 1 || report.GetParseUnits()[0].GetLanguage() != "javascript" {
		t.Fatalf("parse units = %#v, want a JavaScript package unit", report.GetParseUnits())
	}
	if len(report.GetWarnings()) != 0 {
		t.Fatalf("warnings = %#v, want supported JavaScript analysis", report.GetWarnings())
	}
}

func TestProtoAdoptionProvesGeneratedImportsBySurface(t *testing.T) {
	repo, _ := writeScenarioFixture(t, "proto-health")
	provider := unitProvider{language: "go", analyzer: "go-code-graph", extract: func(unit *factsv1.ParseUnit) *factsv1.LanguageGraph {
		nodes := []*commonv1.CodeGraphNode{}
		if filepath.Base(unit.GetRootPath()) == "api" {
			nodes = append(nodes, protoImportNode("api/handlers/health/handler.go", "github.com/vrooli/vrooli/packages/proto/gen/go/proto-health/v1/health"))
		}
		if filepath.Base(unit.GetRootPath()) == "cli" {
			nodes = append(nodes, protoImportNode("cli/domains/validation/handlers.go", "github.com/vrooli/vrooli/packages/proto/gen/go/proto-health/v1/validation"))
		}
		return &factsv1.LanguageGraph{GraphHash: unit.GetId(), Graph: &commonv1.CodeGraph{Nodes: nodes}}
	}}

	report, err := NewService(WithBroker(NewBroker(provider))).ProtoAdoption(context.Background(), &factsv1.CheckProtoAdoptionRequest{
		Target:   &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_SCENARIO, Scenario: "proto-health", RepoRoot: repo},
		Surfaces: []string{"api", "cli"},
	})
	if err != nil {
		t.Fatalf("ProtoAdoption() error = %v", err)
	}
	requireProofFact(t, report.GetFacts(), "api", factsv1.EvidenceStatus_EVIDENCE_STATUS_PROVEN)
	requireProofFact(t, report.GetFacts(), "cli", factsv1.EvidenceStatus_EVIDENCE_STATUS_PROVEN)
}

func TestProtoAdoptionReportsMissingGeneratedImport(t *testing.T) {
	repo, _ := writeScenarioFixture(t, "demo")

	report, err := NewService(WithBroker(NewBroker(fakeProvider{language: "go", analyzer: "go-code-graph"}))).ProtoAdoption(context.Background(), &factsv1.CheckProtoAdoptionRequest{
		Target:   &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_SCENARIO, Scenario: "demo", RepoRoot: repo},
		Surfaces: []string{"api"},
	})
	if err != nil {
		t.Fatalf("ProtoAdoption() error = %v", err)
	}
	requireProofFact(t, report.GetFacts(), "api", factsv1.EvidenceStatus_EVIDENCE_STATUS_MISSING)
}

func TestEndpointProofProvesRESTExceptionPayload(t *testing.T) {
	repo, scenarioRoot := writeScenarioFixture(t, "proto-health")
	writeFile(t, filepath.Join(scenarioRoot, ".vrooli", "endpoints.json"), `{"endpoints":[{
  "id":"notes_attach",
  "path":"/api/v1/notes/{id}/attachments",
  "method":"POST",
  "category":"notes",
  "rest_exception":{
    "reason":"multipart_upload",
    "proto_payloads":{
      "request":{"transport":"multipart/form-data","conformance":"transport_only"},
      "response":{"proto_full_name":"vrooli.proto_health.v1.notes.UploadAttachmentResponse","transport":"json","conformance":"protojson"},
      "error":{"proto_full_name":"vrooli.proto_health.v1.shared.ErrorEnvelope","transport":"json","conformance":"protojson"}
    }
  }
}]}`)
	provider := fakeProvider{
		language: "go",
		analyzer: "go-code-graph",
		result: &factsv1.LanguageGraph{GraphHash: "endpoint-proof", Graph: &commonv1.CodeGraph{Nodes: []*commonv1.CodeGraphNode{
			{
				Id:   "route",
				Name: "Methods",
				Path: "api/handlers/notes/attachments_handler.go",
				Attributes: map[string]string{
					"kind":             "GO_NODE_KIND_ROUTE_REGISTRATION",
					"callee":           "r.HandleFunc(...).Methods",
					"route_path":       "/api/v1/notes/{id}/attachments",
					"http_method":      "POST",
					"handler_expr":     "h.handleUpload",
					"enclosing_symbol": "Module",
				},
			},
			{
				Id:   "response",
				Name: "httpx.WriteProto",
				Path: "api/handlers/notes/attachments_handler.go",
				Attributes: map[string]string{
					"kind":             "GO_NODE_KIND_CALL",
					"callee":           "httpx.WriteProto",
					"argument_types":   "net/http.ResponseWriter, int, *github.com/vrooli/vrooli/packages/proto/gen/go/proto-health/v1/notes.UploadAttachmentResponse",
					"enclosing_symbol": "*attachmentsHandler.handleUpload",
				},
			},
			{
				Id:   "error",
				Name: "httpx.WriteError",
				Path: "api/handlers/notes/attachments_handler.go",
				Attributes: map[string]string{
					"kind":             "GO_NODE_KIND_CALL",
					"callee":           "httpx.WriteError",
					"argument_types":   "net/http.ResponseWriter, int, string, string",
					"enclosing_symbol": "*attachmentsHandler.handleUpload",
				},
			},
			{
				Id:   "error-helper",
				Name: "protojson.Marshal",
				Path: "api/internal/httpx/errors.go",
				Attributes: map[string]string{
					"kind":             "GO_NODE_KIND_CALL",
					"callee":           "protojson.Marshal",
					"argument_types":   "*github.com/vrooli/vrooli/packages/proto/gen/go/proto-health/v1/shared.ErrorEnvelope",
					"enclosing_symbol": "WriteError",
				},
			},
		}}},
	}

	report, err := NewService(WithBroker(NewBroker(provider))).EndpointProof(context.Background(), &factsv1.CheckEndpointProofRequest{
		Target:      &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_SCENARIO, Scenario: "proto-health", RepoRoot: repo},
		EndpointIds: []string{"notes_attach"},
	})
	if err != nil {
		t.Fatalf("EndpointProof() error = %v", err)
	}
	requireProofFact(t, report.GetFacts(), "notes_attach", factsv1.EvidenceStatus_EVIDENCE_STATUS_PROVEN)
}

func TestEndpointProofDoesNotBorrowPayloadFromDifferentHandler(t *testing.T) {
	repo, scenarioRoot := writeScenarioFixture(t, "proto-health")
	writeFile(t, filepath.Join(scenarioRoot, ".vrooli", "endpoints.json"), `{"endpoints":[{
  "id":"health",
  "path":"/health",
  "method":"GET",
  "rest_exception":{
    "reason":"ops_probe",
    "proto_payloads":{
      "request":{"transport":"none","conformance":"none"},
      "response":{"proto_full_name":"vrooli.proto_health.v1.health.Response","transport":"json","conformance":"protojson"},
      "error":{"proto_full_name":"vrooli.proto_health.v1.shared.ErrorEnvelope","transport":"json","conformance":"protojson"}
    }
  }
}]}`)
	provider := fakeProvider{
		language: "go",
		analyzer: "go-code-graph",
		result: &factsv1.LanguageGraph{GraphHash: "endpoint-proof", Graph: &commonv1.CodeGraph{Nodes: []*commonv1.CodeGraphNode{
			{
				Id:   "health-route",
				Name: "GET /health",
				Path: "api/handlers/health/module.go",
				Attributes: map[string]string{
					"kind":             "GO_NODE_KIND_ROUTE_REGISTRATION",
					"route_path":       "/health",
					"http_method":      "GET",
					"handler_expr":     "h",
					"enclosing_symbol": "Module",
				},
			},
			{
				Id:   "notes-response",
				Name: "httpx.WriteProto",
				Path: "api/handlers/notes/attachments_handler.go",
				Attributes: map[string]string{
					"kind":             "GO_NODE_KIND_CALL",
					"callee":           "httpx.WriteProto",
					"argument_types":   "net/http.ResponseWriter, int, *github.com/vrooli/vrooli/packages/proto/gen/go/proto-health/v1/health.Response",
					"enclosing_symbol": "*attachmentsHandler.handleUpload",
				},
			},
			{
				Id:   "notes-error",
				Name: "httpx.WriteError",
				Path: "api/handlers/notes/attachments_handler.go",
				Attributes: map[string]string{
					"kind":             "GO_NODE_KIND_CALL",
					"callee":           "httpx.WriteError",
					"argument_types":   "net/http.ResponseWriter, int, string, string",
					"enclosing_symbol": "*attachmentsHandler.handleUpload",
				},
			},
			{
				Id:   "error-helper",
				Name: "protojson.Marshal",
				Path: "api/internal/httpx/errors.go",
				Attributes: map[string]string{
					"kind":             "GO_NODE_KIND_CALL",
					"callee":           "protojson.Marshal",
					"argument_types":   "*github.com/vrooli/vrooli/packages/proto/gen/go/proto-health/v1/shared.ErrorEnvelope",
					"enclosing_symbol": "WriteError",
				},
			},
		}}},
	}

	report, err := NewService(WithBroker(NewBroker(provider))).EndpointProof(context.Background(), &factsv1.CheckEndpointProofRequest{
		Target:      &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_SCENARIO, Scenario: "proto-health", RepoRoot: repo},
		EndpointIds: []string{"health"},
	})
	if err != nil {
		t.Fatalf("EndpointProof() error = %v", err)
	}
	requireProofFact(t, report.GetFacts(), "health", factsv1.EvidenceStatus_EVIDENCE_STATUS_UNKNOWN)
}

func TestEndpointProofCorrelatesHandlerFactoryClosure(t *testing.T) {
	repo, scenarioRoot := writeScenarioFixture(t, "proto-health")
	writeFile(t, filepath.Join(scenarioRoot, ".vrooli", "endpoints.json"), `{"endpoints":[{
  "id":"health",
  "path":"/health",
  "method":"GET",
  "rest_exception":{
    "reason":"ops_probe",
    "proto_payloads":{
      "request":{"transport":"none","conformance":"none"},
      "response":{"proto_full_name":"vrooli.proto_health.v1.health.Response","transport":"json","conformance":"protojson"},
      "error":{"transport":"json","conformance":"external_shape"}
    }
  }
}]}`)
	provider := fakeProvider{
		language: "go",
		analyzer: "go-code-graph",
		result: &factsv1.LanguageGraph{GraphHash: "endpoint-proof", Graph: &commonv1.CodeGraph{Nodes: []*commonv1.CodeGraphNode{
			{
				Id:   "factory",
				Name: "NewHandler",
				Path: "api/handlers/health/module.go",
				Attributes: map[string]string{
					"kind":             "GO_NODE_KIND_CALL",
					"callee":           "NewHandler",
					"file_id":          "file:handlers/health/module.go",
					"enclosing_symbol": "Module",
					"start_line":       "19",
				},
			},
			{
				Id:   "health-route",
				Name: "GET /health",
				Path: "api/handlers/health/module.go",
				Attributes: map[string]string{
					"kind":             "GO_NODE_KIND_ROUTE_REGISTRATION",
					"route_path":       "/health",
					"http_method":      "GET",
					"handler_expr":     "h",
					"handler_symbol":   "go_var:package:proto-health/handlers/health:h",
					"file_id":          "file:handlers/health/module.go",
					"enclosing_symbol": "Module",
					"start_line":       "23",
				},
			},
			{
				Id:   "response",
				Name: "httpx.WriteProto",
				Path: "api/handlers/health/handler.go",
				Attributes: map[string]string{
					"kind":             "GO_NODE_KIND_CALL",
					"callee":           "httpx.WriteProto",
					"argument_types":   "net/http.ResponseWriter, int, *github.com/vrooli/vrooli/packages/proto/gen/go/proto-health/v1/health.Response",
					"enclosing_symbol": "NewHandler",
				},
			},
		}}},
	}

	report, err := NewService(WithBroker(NewBroker(provider))).EndpointProof(context.Background(), &factsv1.CheckEndpointProofRequest{
		Target:      &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_SCENARIO, Scenario: "proto-health", RepoRoot: repo},
		EndpointIds: []string{"health"},
	})
	if err != nil {
		t.Fatalf("EndpointProof() error = %v", err)
	}
	requireProofFact(t, report.GetFacts(), "health", factsv1.EvidenceStatus_EVIDENCE_STATUS_PROVEN)
}

func TestEndpointProofAnalyzesTypeScriptProviderByDefault(t *testing.T) {
	repo, scenarioRoot := writeScenarioFixture(t, "proto-health")
	writeFile(t, filepath.Join(scenarioRoot, ".vrooli", "endpoints.json"), endpointProofFixtureJSON())
	goProvider := fakeProvider{
		language: "go",
		analyzer: "go-code-graph",
		result:   endpointProofGraphResult(),
	}
	tsProvider := &countingProvider{fakeProvider: fakeProvider{
		language: "typescript",
		analyzer: "typescript-code-graph",
		err:      ProviderUnsupportedError{Analyzer: "typescript-code-graph", Err: errors.New("workspace_unsupported")},
	}}

	report, err := NewService(WithBroker(NewBroker(goProvider, tsProvider))).EndpointProof(context.Background(), &factsv1.CheckEndpointProofRequest{
		Target:      &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_SCENARIO, Scenario: "proto-health", RepoRoot: repo},
		EndpointIds: []string{"notes_attach"},
	})
	if err != nil {
		t.Fatalf("EndpointProof() error = %v", err)
	}
	if tsProvider.calls != 1 {
		t.Fatalf("typescript provider calls = %d, want 1", tsProvider.calls)
	}
	requireProofFact(t, report.GetFacts(), "notes_attach", factsv1.EvidenceStatus_EVIDENCE_STATUS_PROVEN)
}

func TestDescribeEndpointProofAnalyzesTypeScriptProviderByDefault(t *testing.T) {
	repo, scenarioRoot := writeScenarioFixture(t, "proto-health")
	writeFile(t, filepath.Join(scenarioRoot, ".vrooli", "endpoints.json"), endpointProofFixtureJSON())
	goProvider := fakeProvider{
		language: "go",
		analyzer: "go-code-graph",
		result:   endpointProofGraphResult(),
	}
	tsProvider := &countingProvider{fakeProvider: fakeProvider{
		language: "typescript",
		analyzer: "typescript-code-graph",
		err:      ProviderUnsupportedError{Analyzer: "typescript-code-graph", Err: errors.New("workspace_unsupported")},
	}}

	report, err := NewService(WithBroker(NewBroker(goProvider, tsProvider))).Describe(context.Background(), &factsv1.DescribeCodeFactsRequest{
		Target:      &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_SCENARIO, Scenario: "proto-health", RepoRoot: repo},
		Include:     []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_ENDPOINT_PROOFS},
		EndpointIds: []string{"notes_attach"},
	})
	if err != nil {
		t.Fatalf("Describe() error = %v", err)
	}
	if tsProvider.calls != 1 {
		t.Fatalf("typescript provider calls = %d, want 1", tsProvider.calls)
	}
	requireProofFact(t, report.GetFacts(), "notes_attach", factsv1.EvidenceStatus_EVIDENCE_STATUS_PROVEN)
}

func TestEndpointProofProvesTypeScriptExpressResponse(t *testing.T) {
	repo, scenarioRoot := writeScenarioFixture(t, "proto-health")
	writeFile(t, filepath.Join(scenarioRoot, ".vrooli", "endpoints.json"), `{"endpoints":[{
  "id":"health",
  "path":"/health",
  "method":"GET",
  "rest_exception":{
    "reason":"ops_probe",
    "proto_payloads":{
      "request":{"transport":"none","conformance":"none"},
      "response":{"proto_full_name":"vrooli.proto_health.v1.health.Response","transport":"json","conformance":"protojson"},
      "error":{"transport":"json","conformance":"external_shape"}
    }
  }
}]}`)
	provider := fakeProvider{
		language: "typescript",
		analyzer: "typescript-code-graph",
		result:   tsExpressGraphResult("res.json", "@vrooli/proto-types/proto-health/v1/health.Response"),
	}

	report, err := NewService(WithBroker(NewBroker(provider))).EndpointProof(context.Background(), &factsv1.CheckEndpointProofRequest{
		Target:      &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_SCENARIO, Scenario: "proto-health", RepoRoot: repo},
		EndpointIds: []string{"health"},
	})
	if err != nil {
		t.Fatalf("EndpointProof() error = %v", err)
	}
	requireProofFact(t, report.GetFacts(), "health", factsv1.EvidenceStatus_EVIDENCE_STATUS_PROVEN)
}

func TestEndpointProofUsesProvenTypeScriptWhenGoImplementationUnknown(t *testing.T) {
	repo, scenarioRoot := writeScenarioFixture(t, "proto-health")
	writeFile(t, filepath.Join(scenarioRoot, ".vrooli", "endpoints.json"), `{"endpoints":[{
  "id":"health",
  "path":"/health",
  "method":"GET",
  "rest_exception":{
    "reason":"ops_probe",
    "proto_payloads":{
      "request":{"transport":"none","conformance":"none"},
      "response":{"proto_full_name":"vrooli.proto_health.v1.health.Response","transport":"json","conformance":"protojson"},
      "error":{"transport":"json","conformance":"external_shape"}
    }
  }
}]}`)
	goProvider := fakeProvider{
		language: "go",
		analyzer: "go-code-graph",
		result: &factsv1.LanguageGraph{GraphHash: "go-mismatch", Graph: &commonv1.CodeGraph{Nodes: []*commonv1.CodeGraphNode{
			{
				Id:   "wrong-route",
				Name: "POST /health",
				Path: "api/server.go",
				Attributes: map[string]string{
					"kind":        "GO_NODE_KIND_ROUTE_REGISTRATION",
					"route_path":  "/health",
					"http_method": "POST",
				},
			},
		}}},
	}
	tsProvider := fakeProvider{
		language: "typescript",
		analyzer: "typescript-code-graph",
		result:   tsExpressGraphResult("res.json", "@vrooli/proto-types/proto-health/v1/health.Response"),
	}

	report, err := NewService(WithBroker(NewBroker(goProvider, tsProvider))).EndpointProof(context.Background(), &factsv1.CheckEndpointProofRequest{
		Target:      &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_SCENARIO, Scenario: "proto-health", RepoRoot: repo},
		EndpointIds: []string{"health"},
	})
	if err != nil {
		t.Fatalf("EndpointProof() error = %v", err)
	}
	requireProofFact(t, report.GetFacts(), "health", factsv1.EvidenceStatus_EVIDENCE_STATUS_PROVEN)
}

func TestEndpointProofContradictsTypeScriptExpressWrongResponse(t *testing.T) {
	repo, scenarioRoot := writeScenarioFixture(t, "proto-health")
	writeFile(t, filepath.Join(scenarioRoot, ".vrooli", "endpoints.json"), `{"endpoints":[{
  "id":"health",
  "path":"/health",
  "method":"GET",
  "rest_exception":{
    "reason":"ops_probe",
    "proto_payloads":{
      "request":{"transport":"none","conformance":"none"},
      "response":{"proto_full_name":"vrooli.proto_health.v1.health.Response","transport":"json","conformance":"protojson"},
      "error":{"transport":"json","conformance":"external_shape"}
    }
  }
}]}`)
	provider := fakeProvider{
		language: "typescript",
		analyzer: "typescript-code-graph",
		result:   tsExpressGraphResult("res.json", "@vrooli/proto-types/proto-health/v1/notes.UploadAttachmentResponse"),
	}

	report, err := NewService(WithBroker(NewBroker(provider))).EndpointProof(context.Background(), &factsv1.CheckEndpointProofRequest{
		Target:      &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_SCENARIO, Scenario: "proto-health", RepoRoot: repo},
		EndpointIds: []string{"health"},
	})
	if err != nil {
		t.Fatalf("EndpointProof() error = %v", err)
	}
	requireProofFact(t, report.GetFacts(), "health", factsv1.EvidenceStatus_EVIDENCE_STATUS_CONTRADICTED)
}

func TestEndpointProofTypeScriptExpressMissingPayload(t *testing.T) {
	repo, scenarioRoot := writeScenarioFixture(t, "proto-health")
	writeFile(t, filepath.Join(scenarioRoot, ".vrooli", "endpoints.json"), `{"endpoints":[{
  "id":"health",
  "path":"/health",
  "method":"GET",
  "rest_exception":{
    "reason":"ops_probe",
    "proto_payloads":{
      "request":{"transport":"none","conformance":"none"},
      "response":{"proto_full_name":"vrooli.proto_health.v1.health.Response","transport":"json","conformance":"protojson"},
      "error":{"transport":"json","conformance":"external_shape"}
    }
  }
}]}`)
	provider := fakeProvider{
		language: "typescript",
		analyzer: "typescript-code-graph",
		result: &factsv1.LanguageGraph{GraphHash: "ts-express", Graph: &commonv1.CodeGraph{Nodes: []*commonv1.CodeGraphNode{
			tsExpressRouteNode(),
			{
				Id:   "response",
				Name: "res.status",
				Path: "api/server.ts",
				Attributes: map[string]string{
					"kind":                  "TS_NODE_KIND_CALL",
					"callee":                "res.status",
					"argument_summary":      "number",
					"enclosing_declaration": "healthHandler",
				},
			},
		}}},
	}

	report, err := NewService(WithBroker(NewBroker(provider))).EndpointProof(context.Background(), &factsv1.CheckEndpointProofRequest{
		Target:      &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_SCENARIO, Scenario: "proto-health", RepoRoot: repo},
		EndpointIds: []string{"health"},
	})
	if err != nil {
		t.Fatalf("EndpointProof() error = %v", err)
	}
	requireProofFact(t, report.GetFacts(), "health", factsv1.EvidenceStatus_EVIDENCE_STATUS_MISSING)
}

func TestEndpointProofTypeScriptExpressImportOnlyUnknown(t *testing.T) {
	repo, scenarioRoot := writeScenarioFixture(t, "proto-health")
	writeFile(t, filepath.Join(scenarioRoot, ".vrooli", "endpoints.json"), `{"endpoints":[{
  "id":"health",
  "path":"/health",
  "method":"GET",
  "rest_exception":{
    "reason":"ops_probe",
    "proto_payloads":{
      "request":{"transport":"none","conformance":"none"},
      "response":{"proto_full_name":"vrooli.proto_health.v1.health.Response","transport":"json","conformance":"protojson"},
      "error":{"transport":"json","conformance":"external_shape"}
    }
  }
}]}`)
	provider := fakeProvider{
		language: "typescript",
		analyzer: "typescript-code-graph",
		result: &factsv1.LanguageGraph{GraphHash: "ts-express", Graph: &commonv1.CodeGraph{Nodes: []*commonv1.CodeGraphNode{
			tsExpressRouteNode(),
			tsImportNode("@vrooli/proto-types/proto-health/v1/health"),
		}}},
	}

	report, err := NewService(WithBroker(NewBroker(provider))).EndpointProof(context.Background(), &factsv1.CheckEndpointProofRequest{
		Target:      &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_SCENARIO, Scenario: "proto-health", RepoRoot: repo},
		EndpointIds: []string{"health"},
	})
	if err != nil {
		t.Fatalf("EndpointProof() error = %v", err)
	}
	requireProofFact(t, report.GetFacts(), "health", factsv1.EvidenceStatus_EVIDENCE_STATUS_UNKNOWN)
}

func TestEndpointProofWarnsForUnsupportedTypeScriptFramework(t *testing.T) {
	repo, scenarioRoot := writeScenarioFixture(t, "proto-health")
	writeFile(t, filepath.Join(scenarioRoot, ".vrooli", "endpoints.json"), `{"endpoints":[{
  "id":"health",
  "path":"/health",
  "method":"GET",
  "rest_exception":{
    "reason":"ops_probe",
    "proto_payloads":{
      "request":{"transport":"none","conformance":"none"},
      "response":{"proto_full_name":"vrooli.proto_health.v1.health.Response","transport":"json","conformance":"protojson"},
      "error":{"transport":"json","conformance":"external_shape"}
    }
  }
}]}`)
	provider := fakeProvider{
		language: "typescript",
		analyzer: "typescript-code-graph",
		result: &factsv1.LanguageGraph{GraphHash: "ts-fastify", Graph: &commonv1.CodeGraph{Nodes: []*commonv1.CodeGraphNode{
			{
				Id:   "route",
				Name: "GET /health",
				Path: "api/server.ts",
				Attributes: map[string]string{
					"kind":             "TS_NODE_KIND_ROUTE_REGISTRATION",
					"router_framework": "fastify",
					"route_path":       "/health",
					"http_method":      "GET",
					"handler_expr":     "healthHandler",
				},
			},
		}}},
	}

	report, err := NewService(WithBroker(NewBroker(provider))).EndpointProof(context.Background(), &factsv1.CheckEndpointProofRequest{
		Target:      &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_SCENARIO, Scenario: "proto-health", RepoRoot: repo},
		EndpointIds: []string{"health"},
	})
	if err != nil {
		t.Fatalf("EndpointProof() error = %v", err)
	}
	requireProofFact(t, report.GetFacts(), "health", factsv1.EvidenceStatus_EVIDENCE_STATUS_UNKNOWN)
	for _, warning := range report.GetWarnings() {
		if warning.GetCode() == "code-facts.endpoint_proof.framework_unsupported" && warning.GetStatus() == factsv1.EvidenceStatus_EVIDENCE_STATUS_UNSUPPORTED {
			return
		}
	}
	t.Fatalf("warnings = %#v, want framework_unsupported unsupported warning", report.GetWarnings())
}

func TestEndpointProofLeavesMismatchedRouteUnknown(t *testing.T) {
	repo, scenarioRoot := writeScenarioFixture(t, "proto-health")
	writeFile(t, filepath.Join(scenarioRoot, ".vrooli", "endpoints.json"), `{"endpoints":[{
  "id":"notes_attach",
  "path":"/api/v1/notes/{id}/attachments",
  "method":"POST",
  "rest_exception":{
    "reason":"multipart_upload",
    "proto_payloads":{
      "request":{"transport":"multipart/form-data","conformance":"transport_only"},
      "response":{"proto_full_name":"vrooli.proto_health.v1.notes.UploadAttachmentResponse","transport":"json","conformance":"protojson"},
      "error":{"proto_full_name":"vrooli.proto_health.v1.shared.ErrorEnvelope","transport":"json","conformance":"protojson"}
    }
  }
}]}`)
	provider := fakeProvider{
		language: "go",
		analyzer: "go-code-graph",
		result: &factsv1.LanguageGraph{GraphHash: "endpoint-proof", Graph: &commonv1.CodeGraph{Nodes: []*commonv1.CodeGraphNode{
			{
				Id:   "route",
				Name: "GET /api/v1/notes/{id}/attachments",
				Path: "api/handlers/notes/attachments_handler.go",
				Attributes: map[string]string{
					"kind":        "GO_NODE_KIND_ROUTE_REGISTRATION",
					"route_path":  "/api/v1/notes/{id}/attachments",
					"http_method": "GET",
				},
			},
			{
				Id:   "response",
				Name: "httpx.WriteProto",
				Path: "api/handlers/notes/attachments_handler.go",
				Attributes: map[string]string{
					"kind":           "GO_NODE_KIND_CALL",
					"callee":         "httpx.WriteProto",
					"argument_types": "net/http.ResponseWriter, int, *github.com/vrooli/vrooli/packages/proto/gen/go/proto-health/v1/notes.UploadAttachmentResponse",
				},
			},
			{
				Id:   "error",
				Name: "httpx.WriteError",
				Path: "api/handlers/notes/attachments_handler.go",
				Attributes: map[string]string{
					"kind":           "GO_NODE_KIND_CALL",
					"callee":         "httpx.WriteError",
					"argument_types": "net/http.ResponseWriter, int, github.com/vrooli/vrooli/packages/proto/gen/go/proto-health/v1/shared.ErrorEnvelope",
				},
			},
		}}},
	}

	report, err := NewService(WithBroker(NewBroker(provider))).EndpointProof(context.Background(), &factsv1.CheckEndpointProofRequest{
		Target:      &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_SCENARIO, Scenario: "proto-health", RepoRoot: repo},
		EndpointIds: []string{"notes_attach"},
	})
	if err != nil {
		t.Fatalf("EndpointProof() error = %v", err)
	}
	requireProofFact(t, report.GetFacts(), "notes_attach", factsv1.EvidenceStatus_EVIDENCE_STATUS_UNKNOWN)
}

func TestEndpointProofContradictsWrongResponseType(t *testing.T) {
	repo, scenarioRoot := writeScenarioFixture(t, "proto-health")
	writeFile(t, filepath.Join(scenarioRoot, ".vrooli", "endpoints.json"), `{"endpoints":[{
  "id":"notes_attach",
  "path":"/api/v1/notes/{id}/attachments",
  "method":"POST",
  "rest_exception":{
    "reason":"multipart_upload",
    "proto_payloads":{
      "request":{"transport":"multipart/form-data","conformance":"transport_only"},
      "response":{"proto_full_name":"vrooli.proto_health.v1.notes.UploadAttachmentResponse","transport":"json","conformance":"protojson"},
      "error":{"proto_full_name":"vrooli.proto_health.v1.shared.ErrorEnvelope","transport":"json","conformance":"protojson"}
    }
  }
}]}`)
	provider := fakeProvider{
		language: "go",
		analyzer: "go-code-graph",
		result: &factsv1.LanguageGraph{GraphHash: "endpoint-proof", Graph: &commonv1.CodeGraph{Nodes: []*commonv1.CodeGraphNode{
			{
				Id:   "route",
				Name: "Methods",
				Path: "api/handlers/notes/attachments_handler.go",
				Attributes: map[string]string{
					"kind":             "GO_NODE_KIND_ROUTE_REGISTRATION",
					"callee":           "r.HandleFunc(...).Methods",
					"route_path":       "/api/v1/notes/{id}/attachments",
					"http_method":      "POST",
					"handler_expr":     "h.handleUpload",
					"enclosing_symbol": "Module",
				},
			},
			{
				Id:   "response",
				Name: "httpx.WriteProto",
				Path: "api/handlers/notes/attachments_handler.go",
				Attributes: map[string]string{
					"kind":             "GO_NODE_KIND_CALL",
					"callee":           "httpx.WriteProto",
					"argument_types":   "net/http.ResponseWriter, int, *github.com/vrooli/vrooli/packages/proto/gen/go/proto-health/v1/notes.Note",
					"enclosing_symbol": "handleUpload",
				},
			},
		}}},
	}

	report, err := NewService(WithBroker(NewBroker(provider))).EndpointProof(context.Background(), &factsv1.CheckEndpointProofRequest{
		Target:      &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_SCENARIO, Scenario: "proto-health", RepoRoot: repo},
		EndpointIds: []string{"notes_attach"},
	})
	if err != nil {
		t.Fatalf("EndpointProof() error = %v", err)
	}
	requireProofFact(t, report.GetFacts(), "notes_attach", factsv1.EvidenceStatus_EVIDENCE_STATUS_CONTRADICTED)
}

func endpointProofFixtureJSON() string {
	return `{"endpoints":[{
  "id":"notes_attach",
  "path":"/api/v1/notes/{id}/attachments",
  "method":"POST",
  "category":"notes",
  "rest_exception":{
    "reason":"multipart_upload",
    "proto_payloads":{
      "request":{"transport":"multipart/form-data","conformance":"transport_only"},
      "response":{"proto_full_name":"vrooli.proto_health.v1.notes.UploadAttachmentResponse","transport":"json","conformance":"protojson"},
      "error":{"proto_full_name":"vrooli.proto_health.v1.shared.ErrorEnvelope","transport":"json","conformance":"protojson"}
    }
  }
}]}`
}

func endpointProofGraphResult() *factsv1.LanguageGraph {
	return &factsv1.LanguageGraph{GraphHash: "endpoint-proof", Graph: &commonv1.CodeGraph{Nodes: []*commonv1.CodeGraphNode{
		{
			Id:   "route",
			Name: "Methods",
			Path: "api/handlers/notes/attachments_handler.go",
			Attributes: map[string]string{
				"kind":             "GO_NODE_KIND_ROUTE_REGISTRATION",
				"callee":           "r.HandleFunc(...).Methods",
				"route_path":       "/api/v1/notes/{id}/attachments",
				"http_method":      "POST",
				"handler_expr":     "h.handleUpload",
				"enclosing_symbol": "Module",
			},
		},
		{
			Id:   "response",
			Name: "httpx.WriteProto",
			Path: "api/handlers/notes/attachments_handler.go",
			Attributes: map[string]string{
				"kind":             "GO_NODE_KIND_CALL",
				"callee":           "httpx.WriteProto",
				"argument_types":   "net/http.ResponseWriter, int, *github.com/vrooli/vrooli/packages/proto/gen/go/proto-health/v1/notes.UploadAttachmentResponse",
				"enclosing_symbol": "*attachmentsHandler.handleUpload",
			},
		},
		{
			Id:   "error",
			Name: "httpx.WriteError",
			Path: "api/handlers/notes/attachments_handler.go",
			Attributes: map[string]string{
				"kind":             "GO_NODE_KIND_CALL",
				"callee":           "httpx.WriteError",
				"argument_types":   "net/http.ResponseWriter, int, string, string",
				"enclosing_symbol": "*attachmentsHandler.handleUpload",
			},
		},
		{
			Id:   "error-helper",
			Name: "protojson.Marshal",
			Path: "api/internal/httpx/errors.go",
			Attributes: map[string]string{
				"kind":             "GO_NODE_KIND_CALL",
				"callee":           "protojson.Marshal",
				"argument_types":   "*github.com/vrooli/vrooli/packages/proto/gen/go/proto-health/v1/shared.ErrorEnvelope",
				"enclosing_symbol": "WriteError",
			},
		},
	}}}
}

func tsExpressGraphResult(responseCallee, responseType string) *factsv1.LanguageGraph {
	return &factsv1.LanguageGraph{GraphHash: "ts-express", Graph: &commonv1.CodeGraph{Nodes: []*commonv1.CodeGraphNode{
		tsExpressRouteNode(),
		tsImportNode("@vrooli/proto-types/proto-health/v1/health"),
		{
			Id:   "response",
			Name: responseCallee,
			Path: "api/server.ts",
			Attributes: map[string]string{
				"kind":                  "TS_NODE_KIND_CALL",
				"callee":                responseCallee,
				"argument_summary":      responseType,
				"enclosing_declaration": "healthHandler",
			},
		},
	}}}
}

func tsExpressRouteNode() *commonv1.CodeGraphNode {
	return &commonv1.CodeGraphNode{
		Id:   "route",
		Name: "GET /health",
		Path: "api/server.ts",
		Attributes: map[string]string{
			"kind":              "TS_NODE_KIND_ROUTE_REGISTRATION",
			"router_framework":  "express",
			"route_path":        "/health",
			"route_path_status": "proven",
			"http_method":       "GET",
			"handler_expr":      "healthHandler",
			"handler_symbol":    "healthHandler",
		},
	}
}

func tsImportNode(sourceModule string) *commonv1.CodeGraphNode {
	return &commonv1.CodeGraphNode{
		Id:   "import:" + sourceModule,
		Name: "Response",
		Path: "api/server.ts",
		Attributes: map[string]string{
			"kind":          "TS_NODE_KIND_IMPORT_BINDING",
			"source_module": sourceModule,
			"local_name":    "Response",
		},
	}
}

func writeScenarioFixture(t *testing.T, name string) (repo string, scenarioRoot string) {
	t.Helper()
	repo = t.TempDir()
	scenarioRoot = writeScenarioFixtureInRepo(t, repo, name)
	return repo, scenarioRoot
}

func writeScenarioFixtureInRepo(t *testing.T, repo string, name string) string {
	t.Helper()
	scenarioRoot := filepath.Join(repo, "scenarios", name)
	writeFile(t, filepath.Join(scenarioRoot, ".vrooli", "service.json"), `{
  "cli": {"enabled": true, "adapter": {"kind": "go_module", "module_dir": "cli"}}
}`)
	writeFile(t, filepath.Join(scenarioRoot, ".vrooli", "endpoints.json"), `{"endpoints":[]}`)
	writeFile(t, filepath.Join(scenarioRoot, "api", "go.mod"), "module demo/api\n\ngo 1.25\n")
	writeFile(t, filepath.Join(scenarioRoot, "cli", "go.mod"), "module demo/cli\n\ngo 1.25\n")
	writeFile(t, filepath.Join(scenarioRoot, "cli", "manifest.json"), `{"groups":[]}`)
	writeFile(t, filepath.Join(scenarioRoot, "runtime", "go.mod"), "module demo/runtime\n\ngo 1.25\n")
	writeFile(t, filepath.Join(scenarioRoot, "ui", "package.json"), `{"scripts":{"build":"vite"}}`)
	writeFile(t, filepath.Join(scenarioRoot, "ui", "tsconfig.json"), `{"compilerOptions":{"jsx":"react-jsx"}}`)
	return scenarioRoot
}

func protoImportNode(path, importPath string) *commonv1.CodeGraphNode {
	return &commonv1.CodeGraphNode{
		Id:   "import:" + path + ":" + importPath,
		Name: filepath.Base(importPath),
		Path: path,
		Attributes: map[string]string{
			"kind":        "GO_NODE_KIND_IMPORT_SPEC",
			"import_path": importPath,
		},
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func requireSurface(t *testing.T, surfaces []*factsv1.Surface, id string, status factsv1.SurfaceStatus) {
	t.Helper()
	for _, surface := range surfaces {
		if surface.GetId() == id {
			if surface.GetStatus() != status {
				t.Fatalf("surface %s status = %s, want %s", id, surface.GetStatus(), status)
			}
			return
		}
	}
	t.Fatalf("surface %s not found in %#v", id, surfaces)
}

func requireSurfaceKind(t *testing.T, surfaces []*factsv1.Surface, id string, kind factsv1.SurfaceKind) {
	t.Helper()
	for _, surface := range surfaces {
		if surface.GetId() == id {
			if surface.GetKind() != kind {
				t.Fatalf("surface %s kind = %s, want %s", id, surface.GetKind(), kind)
			}
			return
		}
	}
	t.Fatalf("surface %s not found in %#v", id, surfaces)
}

func requireParseUnit(t *testing.T, units []*factsv1.ParseUnit, language string, status factsv1.EvidenceStatus) {
	t.Helper()
	for _, unit := range units {
		if unit.GetLanguage() == language {
			if unit.GetStatus() != status {
				t.Fatalf("parse unit %s status = %s, want %s", language, unit.GetStatus(), status)
			}
			return
		}
	}
	t.Fatalf("parse unit %s not found in %#v", language, units)
}

func requireFactFamily(t *testing.T, facts []*factsv1.GenericFact, family factsv1.FactFamily) {
	t.Helper()
	for _, fact := range facts {
		if fact.GetFamily() == family {
			return
		}
	}
	t.Fatalf("fact family %s not found in %#v", family, facts)
}

func requireProofFact(t *testing.T, facts []*factsv1.GenericFact, subject string, status factsv1.EvidenceStatus) {
	t.Helper()
	for _, fact := range facts {
		if fact.GetSubject() != subject {
			continue
		}
		if len(fact.GetEvidence()) == 0 {
			t.Fatalf("proof fact %s has no evidence", subject)
		}
		if got := fact.GetEvidence()[0].GetStatus(); got != status {
			t.Fatalf("proof fact %s status = %s, want %s; fact=%#v", subject, got, status, fact)
		}
		return
	}
	t.Fatalf("proof fact %s not found in %#v", subject, facts)
}

type fakeProvider struct {
	language string
	analyzer string
	result   *factsv1.LanguageGraph
	err      error
}

func (f fakeProvider) Language() string     { return f.language }
func (f fakeProvider) AnalyzerName() string { return f.analyzer }

func (f fakeProvider) ExtractForFamilies(context.Context, *factsv1.ParseUnit, []factsv1.FactFamily) (*factsv1.LanguageGraph, error) {
	if f.err != nil {
		return nil, f.err
	}
	if f.result != nil {
		return f.result, nil
	}
	return &factsv1.LanguageGraph{Graph: &commonv1.CodeGraph{}}, nil
}

type countingProvider struct {
	fakeProvider
	calls int
}

type fakeFileDomainProvider struct {
	facts    []*factsv1.GenericFact
	evidence []*factsv1.Evidence
	warnings []*factsv1.Warning
	err      error
}

type fakeFileMetricsProvider struct {
	facts    []*factsv1.GenericFact
	evidence []*factsv1.Evidence
	warnings []*factsv1.Warning
	err      error
}

func (f fakeFileMetricsProvider) DescribeFileMetrics(context.Context, *factsv1.TargetContext) ([]*factsv1.GenericFact, []*factsv1.Evidence, []*factsv1.Warning, error) {
	return f.facts, f.evidence, f.warnings, f.err
}

func (f fakeFileDomainProvider) DescribeFileDomains(context.Context, *factsv1.TargetContext) ([]*factsv1.GenericFact, []*factsv1.Evidence, []*factsv1.Warning, error) {
	return f.facts, f.evidence, f.warnings, f.err
}

func (f *countingProvider) ExtractForFamilies(ctx context.Context, unit *factsv1.ParseUnit, families []factsv1.FactFamily) (*factsv1.LanguageGraph, error) {
	f.calls++
	return f.fakeProvider.ExtractForFamilies(ctx, unit, families)
}

type unitProvider struct {
	language string
	analyzer string
	extract  func(*factsv1.ParseUnit) *factsv1.LanguageGraph
}

func (f unitProvider) Language() string     { return f.language }
func (f unitProvider) AnalyzerName() string { return f.analyzer }

func (f unitProvider) ExtractForFamilies(_ context.Context, unit *factsv1.ParseUnit, _ []factsv1.FactFamily) (*factsv1.LanguageGraph, error) {
	return f.extract(unit), nil
}

func openCacheTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.ExecContext(context.Background(), CacheSchema()); err != nil {
		t.Fatalf("apply cache schema: %v", err)
	}
	return db
}

func exerciseCacheSupersedeOnPut(t *testing.T, repo CacheRepository) {
	t.Helper()
	ctx := context.Background()
	first := cacheTestEntry("first-key", "unit-one", "source-one")
	second := cacheTestEntry("second-key", "unit-one", "source-two")
	if err := repo.PutGraph(ctx, first, cacheTestGraph("graph-one")); err != nil {
		t.Fatalf("PutGraph(first): %v", err)
	}
	if err := repo.PutGraph(ctx, second, cacheTestGraph("graph-two")); err != nil {
		t.Fatalf("PutGraph(second): %v", err)
	}
	entries, err := repo.Status(ctx, "/target", "")
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(entries))
	}
	if entries[0].Key != second.Key {
		t.Fatalf("remaining key = %q, want %q", entries[0].Key, second.Key)
	}
	if _, _, ok, err := repo.GetGraph(ctx, first.Key); err != nil || ok {
		t.Fatalf("GetGraph(first) ok=%v err=%v, want miss", ok, err)
	}
	got, entry, ok, err := repo.GetGraph(ctx, second.Key)
	if err != nil || !ok {
		t.Fatalf("GetGraph(second) ok=%v err=%v, want hit", ok, err)
	}
	if got.Graph == nil || entry.SourceHash != "source-two" {
		t.Fatalf("new cache entry = graph nil? %v source %q, want graph payload/source-two", got.Graph == nil, entry.SourceHash)
	}
}

func exerciseCacheDistinctLogicalIdentitiesCoexist(t *testing.T, repo CacheRepository) {
	t.Helper()
	ctx := context.Background()
	first := cacheTestEntry("unit-one-key", "unit-one", "source-one")
	second := cacheTestEntry("unit-two-key", "unit-two", "source-two")
	if err := repo.PutGraph(ctx, first, cacheTestGraph("graph-one")); err != nil {
		t.Fatalf("PutGraph(first): %v", err)
	}
	if err := repo.PutGraph(ctx, second, cacheTestGraph("graph-two")); err != nil {
		t.Fatalf("PutGraph(second): %v", err)
	}
	entries, err := repo.Status(ctx, "/target", "")
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(entries))
	}
}

func exerciseCacheBudgetEvictsLRUAndRefreshChangesOrder(t *testing.T, newRepo func(maxBytes int64) CacheRepository) {
	t.Helper()
	ctx := context.Background()
	graphA := cacheTestGraph("graph-a")
	graphB := cacheTestGraph("graph-b")
	graphC := cacheTestGraph("graph-c")
	entryA := cacheTestEntry("key-a", "unit-a", "source-a")
	entryA.CreatedAtUnix = 1
	entryB := cacheTestEntry("key-b", "unit-b", "source-b")
	entryB.CreatedAtUnix = 2
	entryC := cacheTestEntry("key-c", "unit-c", "source-c")
	entryC.CreatedAtUnix = 3
	probe := newRepo(0)
	for _, item := range []struct {
		entry cacheEntry
		graph *factsv1.LanguageGraph
	}{{entryA, graphA}, {entryB, graphB}, {entryC, graphC}} {
		if err := probe.PutGraph(ctx, item.entry, item.graph); err != nil {
			t.Fatalf("probe PutGraph: %v", err)
		}
	}
	probeStats, err := probe.Stats(ctx)
	if err != nil {
		t.Fatalf("probe Stats: %v", err)
	}
	if _, _, err := probe.Clear(ctx, "", false); err != nil {
		t.Fatalf("probe Clear: %v", err)
	}
	budget := probeStats.TotalPayloadBytes - 1
	repo := newRepo(budget)
	if err := repo.PutGraph(ctx, entryA, graphA); err != nil {
		t.Fatalf("PutGraph(a): %v", err)
	}
	if err := repo.PutGraph(ctx, entryB, graphB); err != nil {
		t.Fatalf("PutGraph(b): %v", err)
	}
	if _, _, ok, err := repo.GetGraph(ctx, entryA.Key); err != nil || !ok {
		t.Fatalf("GetGraph(a) ok=%v err=%v, want refresh hit", ok, err)
	}
	if err := repo.PutGraph(ctx, entryC, graphC); err != nil {
		t.Fatalf("PutGraph(c): %v", err)
	}
	if _, _, ok, err := repo.GetGraph(ctx, entryA.Key); err != nil || ok {
		t.Fatalf("GetGraph(a) ok=%v err=%v, want immutable-hit-policy miss", ok, err)
	}
	if _, _, ok, err := repo.GetGraph(ctx, entryB.Key); err != nil || !ok {
		t.Fatalf("GetGraph(b after eviction) ok=%v err=%v, want hit", ok, err)
	}
	if _, _, ok, err := repo.GetGraph(ctx, entryC.Key); err != nil || !ok {
		t.Fatalf("GetGraph(c after eviction) ok=%v err=%v, want hit", ok, err)
	}
	entries, err := repo.Status(ctx, "/target", "")
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if totalCachePayloadBytes(entries) > budget {
		t.Fatalf("payload bytes = %d, want <= %d", totalCachePayloadBytes(entries), budget)
	}
}

func exerciseCacheSweepDropsStaleSchemaAndEnforcesBudget(t *testing.T, repo CacheRepository, withBudget func(maxBytes int64) CacheRepository) {
	t.Helper()
	ctx := context.Background()
	graphA := cacheTestGraph("sweep-a")
	graphB := cacheTestGraph("sweep-b")
	graphC := cacheTestGraph("sweep-c")
	now := time.Now().Unix()
	sizeB := graphPayloadBytes(t, graphB)
	sizeC := graphPayloadBytes(t, graphC)
	entryA := cacheTestEntry("sweep-a", "sweep-a", "source-a")
	entryA.CreatedAtUnix = now - 3
	entryA.SchemaVersion = "old-schema"
	entryB := cacheTestEntry("sweep-b", "sweep-b", "source-b")
	entryB.CreatedAtUnix = now - 2
	entryC := cacheTestEntry("sweep-c", "sweep-c", "source-c")
	entryC.CreatedAtUnix = now - 1
	if err := repo.PutGraph(ctx, entryA, graphA); err != nil {
		t.Fatalf("PutGraph(stale): %v", err)
	}
	if err := repo.PutGraph(ctx, entryB, graphB); err != nil {
		t.Fatalf("PutGraph(b): %v", err)
	}
	if err := repo.PutGraph(ctx, entryC, graphC); err != nil {
		t.Fatalf("PutGraph(c): %v", err)
	}
	repo = withBudget(sizeB + sizeC - 1)
	sweep, err := repo.Sweep(ctx)
	if err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	if sweep.StaleRows != 1 {
		t.Fatalf("stale rows = %d, want 1", sweep.StaleRows)
	}
	if sweep.EvictedRows != 1 {
		t.Fatalf("evicted rows = %d, want 1", sweep.EvictedRows)
	}
	if _, _, ok, err := repo.GetGraph(ctx, entryA.Key); err != nil || ok {
		t.Fatalf("GetGraph(stale) ok=%v err=%v, want miss", ok, err)
	}
	if _, _, ok, err := repo.GetGraph(ctx, entryB.Key); err != nil || ok {
		t.Fatalf("GetGraph(lru) ok=%v err=%v, want miss", ok, err)
	}
	if _, _, ok, err := repo.GetGraph(ctx, entryC.Key); err != nil || !ok {
		t.Fatalf("GetGraph(protected survivor) ok=%v err=%v, want hit", ok, err)
	}
}

func exerciseCachePayloadRoundTrip(t *testing.T, repo CacheRepository) {
	t.Helper()
	ctx := context.Background()
	graph := cacheTestGraph("round-trip-graph")
	graph.Warnings = []*commonv1.CodeGraphWarning{{Message: "warning"}}
	graphEntry := cacheTestEntry("round-trip-graph-key", "round-trip-graph", "source")
	graphEntry.GraphHash = graph.GraphHash
	if err := repo.PutGraph(ctx, graphEntry, graph); err != nil {
		t.Fatalf("PutGraph: %v", err)
	}
	gotGraph, _, ok, err := repo.GetGraph(ctx, graphEntry.Key)
	if err != nil || !ok {
		t.Fatalf("GetGraph ok=%v err=%v, want hit", ok, err)
	}
	if gotGraph.GraphHash != graph.GraphHash || len(gotGraph.Warnings) != 1 || gotGraph.Warnings[0].GetMessage() != "warning" {
		t.Fatalf("graph round trip = hash %q warnings %#v, want hash %q warning", gotGraph.GraphHash, gotGraph.Warnings, graph.GraphHash)
	}
	report := &factsv1.CodeFactsReport{
		Target: &factsv1.TargetContext{RootPath: "/target"},
		Facts: []*factsv1.GenericFact{{
			Family:  factsv1.FactFamily_FACT_FAMILY_IMPORTS,
			Subject: "fmt",
		}},
	}
	reportEntry := cacheTestEntry("round-trip-report-key", "round-trip-report", "source")
	reportEntry.FamilyKey = "FACT_FAMILY_IMPORTS"
	if err := repo.PutReport(ctx, reportEntry, report); err != nil {
		t.Fatalf("PutReport: %v", err)
	}
	gotReport, _, ok, err := repo.GetReport(ctx, reportEntry.Key)
	if err != nil || !ok {
		t.Fatalf("GetReport ok=%v err=%v, want hit", ok, err)
	}
	if gotReport.GetTarget().GetRootPath() != "/target" || len(gotReport.GetFacts()) != 1 || gotReport.GetFacts()[0].GetSubject() != "fmt" {
		t.Fatalf("report round trip = %#v, want target/fact preserved", gotReport)
	}
}

func cacheTestEntry(key string, identity string, sourceHash string) cacheEntry {
	return cacheEntry{
		Key:           key,
		TargetRoot:    "/target",
		Analyzer:      cacheAnalyzerVersion,
		Provider:      "go-code-graph",
		ProviderVer:   "go-code-graph:phase8",
		SchemaVersion: cacheSchemaVersion,
		GraphHash:     "graph",
		SourceHash:    sourceHash,
		ConfigHash:    "config",
		FamilyKey:     "go",
		Identity:      identity,
	}
}

func cacheTestGraph(hash string) *factsv1.LanguageGraph {
	return &factsv1.LanguageGraph{
		GraphHash: hash,
		Graph: &commonv1.CodeGraph{
			Nodes: []*commonv1.CodeGraphNode{{Id: hash, Name: hash}},
		},
	}
}

func largeCacheTestGraph(nodes int) *factsv1.LanguageGraph {
	graph := &commonv1.CodeGraph{Nodes: make([]*commonv1.CodeGraphNode, 0, nodes)}
	for i := 0; i < nodes; i++ {
		id := fmt.Sprintf("node-%04d", i)
		graph.Nodes = append(graph.Nodes, &commonv1.CodeGraphNode{
			Id:   id,
			Name: "repeated-symbol-name",
			Path: "internal/repeated/file.go",
			Attributes: map[string]string{
				"kind":        "GO_NODE_KIND_IDENTIFIER",
				"description": "this repeated payload is intentionally compressible",
			},
		})
	}
	return &factsv1.LanguageGraph{GraphHash: "large-graph", Graph: graph}
}

func graphPayloadBytes(t *testing.T, graph *factsv1.LanguageGraph) int64 {
	t.Helper()
	payload, _, err := marshalGraphResult(graph)
	if err != nil {
		t.Fatalf("marshal graph payload: %v", err)
	}
	return int64(len(payload))
}

func totalCachePayloadBytes(entries []cacheEntry) int64 {
	var total int64
	for _, entry := range entries {
		total += entry.PayloadBytes
	}
	return total
}

func BenchmarkSourceFingerprint(b *testing.B) {
	root := b.TempDir()
	paths := make([]string, 0, 250)
	for i := 0; i < 250; i++ {
		path := filepath.Join(root, fmt.Sprintf("file_%03d.go", i))
		if err := os.WriteFile(path, []byte("package bench\n\nfunc F() string { return \"stable\" }\n"), 0o644); err != nil {
			b.Fatalf("write fixture: %v", err)
		}
		paths = append(paths, path)
	}
	b.Run("cold", func(b *testing.B) {
		sourceFileHashMemo = newFileHashMemo(sourceFileHashMemoCapacity)
		sourceSignatureMemo = newFileHashMemo(sourceSignatureMemoCapacity)
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			_ = fileStatSignature(root, paths)
		}
	})
	b.Run("warm", func(b *testing.B) {
		sourceFileHashMemo = newFileHashMemo(sourceFileHashMemoCapacity)
		sourceSignatureMemo = newFileHashMemo(sourceSignatureMemoCapacity)
		_ = fileStatSignature(root, paths)
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			_ = fileStatSignature(root, paths)
		}
	})
}

func TestDescribeRetainsAllSurfacesWhileDerivedCacheWriterIsBusy(t *testing.T) {
	repo, _ := writeScenarioFixture(t, "cache-contention")
	db, _ := openContendedCache(t)
	report, err := NewService(WithCacheRepository(NewSQLiteCacheRepository(db))).Describe(context.Background(), &factsv1.DescribeCodeFactsRequest{Target: &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_SCENARIO, Scenario: "cache-contention", RepoRoot: repo}, Include: []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_SURFACES}, UseCache: true})
	if err != nil {
		t.Fatalf("fresh inventory must survive a contended derived cache write: %v", err)
	}
	requireSurface(t, report.GetSurfaces(), "api", factsv1.SurfaceStatus_SURFACE_STATUS_KNOWN)
	requireSurface(t, report.GetSurfaces(), "runtime", factsv1.SurfaceStatus_SURFACE_STATUS_KNOWN)
	if report.GetCache().GetState() != "write_failed" {
		t.Fatalf("cache state=%q, want explicit write_failed", report.GetCache().GetState())
	}
	if len(report.GetWarnings()) == 0 {
		t.Fatal("cache failure must remain visible")
	}
}

type cacheHitGraphObserver struct {
	CacheRepository
	lastHit *factsv1.LanguageGraph
}

func (c *cacheHitGraphObserver) GetGraph(ctx context.Context, key string) (*factsv1.LanguageGraph, *cacheEntry, bool, error) {
	graph, entry, ok, err := c.CacheRepository.GetGraph(ctx, key)
	if ok {
		c.lastHit = graph
	}
	return graph, entry, ok, err
}

func TestDescribeGraphCacheHitUsesOwnedResultWithoutCloning(t *testing.T) {
	ctx := context.Background()
	_, root := writeScenarioFixture(t, "graph-cache-hit-owner")
	writeFile(t, filepath.Join(root, "api", "main.go"), "package main\n")
	provider := &countingProvider{fakeProvider: fakeProvider{
		language: "go", analyzer: "go-code-graph", result: cacheTestGraph("cache-hit-owner"),
	}}
	cache := &cacheHitGraphObserver{CacheRepository: NewMemoryCacheRepository()}
	svc := NewService(WithBroker(NewBroker(provider)), WithCacheRepository(cache))
	request := &factsv1.DescribeCodeFactsRequest{
		Target:        &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_PATH, Path: filepath.Join(root, "api")},
		Include:       []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_UNSPECIFIED},
		IncludeGraphs: true,
		UseCache:      true,
	}

	first, err := svc.Describe(ctx, request)
	if err != nil || len(first.GetGraphs()) != 1 {
		t.Fatalf("initial graph extraction: graphs=%d err=%v", len(first.GetGraphs()), err)
	}
	if first.GetGraphs()[0] == provider.result {
		t.Fatal("graph-flight result was shared with the response instead of cloned")
	}
	first.GetGraphs()[0].GetGraph().GetNodes()[0].Path = "caller-mutation"

	second, err := svc.Describe(ctx, request)
	if err != nil || len(second.GetGraphs()) != 1 {
		t.Fatalf("cached graph read: graphs=%d err=%v", len(second.GetGraphs()), err)
	}
	graph := second.GetGraphs()[0]
	if provider.calls != 1 || graph != cache.lastHit {
		t.Fatalf("provider calls=%d, response graph equals owned cache result=%v; want one extraction and direct cache result", provider.calls, graph == cache.lastHit)
	}
	if graph.GetGraph().GetNodes()[0].GetPath() != "" || graph.GetParseUnit().GetRootPath() != filepath.Join(root, "api") || graph.GetCache().GetState() != "hit" {
		t.Fatalf("cached graph lost its payload or request metadata: %v", graph)
	}
}

func TestDescribeRetainsExtractedGraphWhileDerivedCacheWriterIsBusy(t *testing.T) {
	ctx := context.Background()
	repo, root := writeScenarioFixture(t, "graph-contention")
	writeFile(t, filepath.Join(root, "api", "main.go"), "package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(42) }\n")
	db, locker := openContendedCache(t)
	provider := &countingProvider{fakeProvider: fakeProvider{language: "go", analyzer: "go-code-graph", result: cacheTestGraph("fresh-graph")}}
	svc := NewService(WithBroker(NewBroker(provider)), WithCacheRepository(NewSQLiteCacheRepository(db)))
	req := &factsv1.DescribeCodeFactsRequest{
		Target:        &factsv1.CodeTarget{Kind: factsv1.TargetKind_TARGET_KIND_SCENARIO, Scenario: "graph-contention", RepoRoot: repo, LanguageFilter: []string{"go"}},
		Include:       []factsv1.FactFamily{factsv1.FactFamily_FACT_FAMILY_PARSE_UNITS},
		IncludeGraphs: true,
		UseCache:      true,
	}
	report, err := svc.Describe(ctx, req)
	if err != nil {
		t.Fatalf("fresh graph must survive a contended derived cache write: %v", err)
	}
	assertGraphs := func(report *factsv1.CodeFactsReport, state string) {
		t.Helper()
		if len(report.GetGraphs()) != 3 {
			t.Fatalf("want all three Go graphs, got %d", len(report.GetGraphs()))
		}
		for _, graph := range report.GetGraphs() {
			if !proto.Equal(graph.GetGraph(), provider.result.GetGraph()) || graph.GetCache().GetState() != state {
				t.Fatalf("want complete graph for %s with cache state %q, got %s", graph.GetParseUnit().GetRootPath(), state, graph.GetCache().GetState())
			}
		}
	}
	assertGraphs(report, "write_failed")
	if len(report.GetWarnings()) != 3 {
		t.Fatalf("want one persistence warning per graph, got %v", report.GetWarnings())
	}
	for _, warning := range report.GetWarnings() {
		if warning.GetCode() != "graph_cache_write_failed" || warning.GetStatus() != factsv1.EvidenceStatus_EVIDENCE_STATUS_PROVEN {
			t.Fatalf("want persistence warning without missing source evidence, got %v", warning)
		}
	}

	if _, err := locker.ExecContext(ctx, "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"miss", "hit"} {
		report, err := svc.Describe(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		assertGraphs(report, state)
		if len(report.GetWarnings()) != 0 {
			t.Fatalf("unexpected warnings with cache state %q: %v", state, report.GetWarnings())
		}
	}
	if provider.calls != 6 {
		t.Fatalf("provider calls = %d, want one extraction per unit under lock and one after release", provider.calls)
	}
}

func openContendedCache(t *testing.T) (*sql.DB, *sql.Conn) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "cache.db")+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(1)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(2)
	if _, err := db.ExecContext(context.Background(), CacheSchema()); err != nil {
		t.Fatal(err)
	}
	if err := MigrateCacheSchema(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	locker, err := db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { locker.Close() })
	if _, err = locker.ExecContext(context.Background(), "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { locker.ExecContext(context.Background(), "ROLLBACK") })
	return db, locker
}
