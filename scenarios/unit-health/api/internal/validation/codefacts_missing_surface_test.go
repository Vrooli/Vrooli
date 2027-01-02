package validation

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	factsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/code-facts/v1/facts"
	factsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/code-facts/v1/facts/facts_v1connect"
	"unit-health/internal/discovery"
)

type staticCodeFactsResolver struct{ url string }

func (r staticCodeFactsResolver) ResolveScenarioURLDefault(context.Context, string) (string, error) {
	return r.url, nil
}

type missingSurfaceCodeFacts struct {
	factsconnect.UnimplementedCodeFactsServiceHandler
	report *factsv1.CodeFactsReport
}

func (s missingSurfaceCodeFacts) DescribeCodeFacts(context.Context, *connect.Request[factsv1.DescribeCodeFactsRequest]) (*connect.Response[factsv1.CodeFactsReport], error) {
	return connect.NewResponse(s.report), nil
}

type fixedDiscoveryLocator struct{ root string }

func (l fixedDiscoveryLocator) Locate(_ context.Context, scenario, _ string) (string, string, string, error) {
	return scenario, "scenario", l.root, nil
}

func TestCodeFactsMissingSurfaceDoesNotBecomePlannedWorkspaceOrFinding(t *testing.T) {
	root := t.TempDir()
	apiRoot := filepath.Join(root, "api")
	if err := os.MkdirAll(apiRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(apiRoot, "package.json"), []byte(`{"devDependencies":{"jest":"1"}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	service := missingSurfaceCodeFacts{report: &factsv1.CodeFactsReport{
		Target: &factsv1.TargetContext{Scenario: "demo", RootPath: root},
		Surfaces: []*factsv1.Surface{
			{Id: "api", Kind: factsv1.SurfaceKind_SURFACE_KIND_API, Path: apiRoot, Status: factsv1.SurfaceStatus_SURFACE_STATUS_KNOWN},
			{Id: "ui", Kind: factsv1.SurfaceKind_SURFACE_KIND_UI, Path: filepath.Join(root, "ui"), Status: factsv1.SurfaceStatus_SURFACE_STATUS_MISSING},
		},
		ParseUnits: []*factsv1.ParseUnit{{Language: "javascript", RootPath: apiRoot}},
	}}
	path, handler := factsconnect.NewCodeFactsServiceHandler(service)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	defer server.Close()

	client := discovery.CodeFactsClient{
		Resolver:   staticCodeFactsResolver{url: server.URL},
		HTTPClient: server.Client(),
		Locator:    fixedDiscoveryLocator{root: root},
	}
	inventory, err := client.Discover(context.Background(), "demo", "scenario", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if inventory.DegradedReason != "" {
		t.Fatalf("discovery unexpectedly degraded: %s", inventory.DegradedReason)
	}
	if len(inventory.Surfaces) != 2 {
		t.Fatalf("Code Facts surfaces were not preserved: %+v", inventory.Surfaces)
	}

	surfaces, workspaces, _, findings := buildPlan("demo", inventory, inventory, "fixed-time")
	if len(surfaces) != 1 || surfaces[0].ID != "api" {
		t.Fatalf("planned surfaces = %+v, want only api", surfaces)
	}
	if len(workspaces) != 1 || workspaces[0].ID != "api" {
		t.Fatalf("planned workspaces = %+v, want only api", workspaces)
	}
	for _, finding := range findings {
		if finding.SurfaceID == "ui" || finding.WorkspaceID == "ui" {
			t.Fatalf("missing UI produced a finding: %+v", finding)
		}
	}
}
