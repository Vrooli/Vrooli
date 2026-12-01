package main

import (
	"path/filepath"
	"testing"

	aisearch "github.com/vrooli/ai-go/search"
	searchregister "github.com/vrooli/searchregister-go"
)

func searchJSONForTest(t *testing.T) string {
	t.Helper()
	// Go tests execute in the owning package directory. Compiler -trimpath
	// rewrites runtime source filenames, so they are not filesystem locators.
	return filepath.Join("..", ".vrooli", "search.json")
}

func TestSearchJSONMapsWorkflowProviders(t *testing.T) {
	const workflowSearchPath = "/vrooli.workflow_health.v1.workflows.WorkflowSearchService/SearchWorkflows"
	wantProviders := map[string]struct{ resultType, endpointPath string }{
		"workflow-health.workflows":      {"workflow.flow", workflowSearchPath},
		"workflow-health.tests":          {"workflow.test", workflowSearchPath},
		"workflow-health.fragments":      {"workflow.fragment", workflowSearchPath},
		"workflow-health.test-setup":     {"test.setup", "/vrooli.workflow_health.v1.workflows.WorkflowSearchService/SearchTestSetup"},
		"workflow-health.phase-evidence": {"validation_phase", "/api/v1/search/scenario-phase-evidence"},
	}
	file, err := aisearch.LoadSearchFile(searchJSONForTest(t))
	if err != nil {
		t.Fatalf("load .vrooli/search.json: %v", err)
	}
	if len(file.Providers) != len(wantProviders) {
		t.Fatalf("want %d workflow providers, got %d", len(wantProviders), len(file.Providers))
	}

	descriptors, err := searchregister.Descriptors(file)
	if err != nil {
		t.Fatalf("map search.json to registry descriptors: %v", err)
	}
	if len(descriptors) != len(wantProviders) {
		t.Fatalf("want %d descriptors, got %d", len(wantProviders), len(descriptors))
	}

	for _, descriptor := range descriptors {
		want, ok := wantProviders[descriptor.GetProviderId()]
		if !ok {
			t.Fatalf("unexpected provider_id %q", descriptor.GetProviderId())
		}
		if got := descriptor.GetProviderGroup(); got != "workflow-health" {
			t.Errorf("%s provider_group = %q, want workflow-health", descriptor.GetProviderId(), got)
		}
		if got := descriptor.GetType(); got != want.resultType {
			t.Errorf("%s type = %q, want %q", descriptor.GetProviderId(), got, want.resultType)
		}
		if got := descriptor.GetEndpoint().GetHttpJson().GetScenarioId(); got != "workflow-health" {
			t.Errorf("%s endpoint scenario_id = %q, want workflow-health", descriptor.GetProviderId(), got)
		}
		if got := descriptor.GetEndpoint().GetHttpJson().GetPath(); got != want.endpointPath {
			t.Errorf("%s endpoint path = %q, want %q", descriptor.GetProviderId(), got, want.endpointPath)
		}
		mapping := descriptor.GetResultMapping()
		if mapping == nil {
			t.Fatalf("%s result_mapping must be present", descriptor.GetProviderId())
		}
		if got := mapping.GetIdField(); got != "id" {
			t.Errorf("%s id_field = %q, want id", descriptor.GetProviderId(), got)
		}
		if got := mapping.GetPathField(); got != "path" {
			t.Errorf("%s path_field = %q, want path", descriptor.GetProviderId(), got)
		}
	}
}
