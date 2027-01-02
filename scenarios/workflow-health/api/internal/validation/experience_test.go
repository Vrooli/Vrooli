package validation

import (
	"testing"

	"github.com/vrooli/api-core/workflows"

	"github.com/stretchr/testify/require"
)

func TestExperienceCoverageFindingsProgressivelyEnforcesAdoptedRoutes(t *testing.T) {
	region := readinessRegion{ID: "result-list", Required: true}
	region.Binding.TestID = "result-list"
	profile := &readinessProfile{Pages: []readinessPage{{ID: "results", Routes: []string{"/results"}, Regions: []readinessRegion{region}}}}

	uncovered := &workflows.ScenarioWorkflowCatalog{Scenario: "demo", Assets: []workflows.WorkflowAsset{{ID: "case", Path: "bas/cases/results.json", Routes: []workflows.RouteRef{{Path: "/results"}}}}}
	findings := experienceCoverageFindings(uncovered, profile)
	require.Len(t, findings, 1)
	require.Equal(t, CodeExperienceBindingMissing, findings[0].Code)

	covered := &workflows.ScenarioWorkflowCatalog{Scenario: "demo", Assets: []workflows.WorkflowAsset{{ID: "case", Path: "bas/cases/results.json", Routes: []workflows.RouteRef{{Path: "/results"}}, Selectors: []workflows.SelectorRef{{Raw: "[data-testid=result-list]"}}}}}
	require.Empty(t, experienceCoverageFindings(covered, profile))

	undeclared := &workflows.ScenarioWorkflowCatalog{Scenario: "demo", Assets: []workflows.WorkflowAsset{{ID: "case", Path: "bas/cases/other.json", Routes: []workflows.RouteRef{{Path: "/other"}}}}}
	findings = experienceCoverageFindings(undeclared, profile)
	require.Len(t, findings, 1)
	require.Equal(t, CodeExperienceRouteMissing, findings[0].Code)
}

func TestExperienceCoverageFindingsMatchesParameterizedRoutesWithoutQuery(t *testing.T) {
	profile := &readinessProfile{Pages: []readinessPage{
		{ID: "asset", Routes: []string{"/assets/:id"}},
		{ID: "harness", Routes: []string{"/preview/:component/harness.html"}},
	}}
	catalog := &workflows.ScenarioWorkflowCatalog{Scenario: "demo", Assets: []workflows.WorkflowAsset{
		{ID: "asset", Path: "bas/cases/asset.json", Routes: []workflows.RouteRef{{Path: "/assets/component-42?tab=preview"}}},
		{ID: "harness", Path: "bas/cases/harness.json", Routes: []workflows.RouteRef{{Path: "/preview/react-component-library:Button/harness.html?example=primary"}}},
	}}

	require.Empty(t, experienceCoverageFindings(catalog, profile))
}

func TestExperienceCoverageDoesNotEnforceOtherScenarioRoutes(t *testing.T) {
	profile := &readinessProfile{Pages: []readinessPage{{Routes: []string{"/results"}}}}
	catalog := &workflows.ScenarioWorkflowCatalog{Scenario: "demo", Assets: []workflows.WorkflowAsset{{Routes: []workflows.RouteRef{{Scenario: "other", Path: "/missing"}}}}}
	require.Empty(t, experienceCoverageFindings(catalog, profile))
}

func TestExperienceCoverageRequiresAsyncLoadingAndTerminalStateEvidence(t *testing.T) {
	region := readinessRegion{ID: "results", Required: true}
	region.Binding.TestID = "results"
	region.Lifecycle.Kind = "async"
	region.Lifecycle.States = []string{"loading", "ready", "error"}
	profile := &readinessProfile{Pages: []readinessPage{{Routes: []string{"/results"}, Regions: []readinessRegion{region}}}}
	asset := workflows.WorkflowAsset{ID: "case", Path: "bas/cases/results.json", Routes: []workflows.RouteRef{{Path: "/results"}}, Selectors: []workflows.SelectorRef{{Raw: "[data-testid=results]"}, {Raw: "[data-experience-state=ready]"}}}
	findings := experienceCoverageFindings(&workflows.ScenarioWorkflowCatalog{Scenario: "demo", Assets: []workflows.WorkflowAsset{asset}}, profile)
	require.Len(t, findings, 1)
	require.Equal(t, CodeExperienceStateMissing, findings[0].Code)
	asset.Selectors = append(asset.Selectors, workflows.SelectorRef{Raw: "[data-experience-state=loading]"})
	require.Empty(t, experienceCoverageFindings(&workflows.ScenarioWorkflowCatalog{Scenario: "demo", Assets: []workflows.WorkflowAsset{asset}}, profile))
}

func TestExperienceCoverageResolvesRegisteredSelectorKeysForRegionAndLifecycle(t *testing.T) {
	region := readinessRegion{ID: "notes", Required: true}
	region.Binding.TestID = "notes-surface"
	region.Lifecycle.Kind = "async"
	region.Lifecycle.States = []string{"loading", "ready", "empty", "error"}
	profile := &readinessProfile{Pages: []readinessPage{{Routes: []string{"/notes"}, Regions: []readinessRegion{region}}}}
	asset := workflows.WorkflowAsset{
		ID:     "notes",
		Path:   "bas/cases/experience-spec/notes.json",
		Routes: []workflows.RouteRef{{Path: "/notes"}},
		Selectors: []workflows.SelectorRef{
			{Key: "notes.surface", Raw: "@selector/notes.surface"},
			{Key: "notes.loading", Raw: "@selector/notes.loading"},
			{Key: "notes.empty", Raw: "@selector/notes.empty"},
		},
	}
	require.Empty(t, experienceCoverageFindings(&workflows.ScenarioWorkflowCatalog{Scenario: "demo", Assets: []workflows.WorkflowAsset{asset}}, profile))
}

func TestExperienceCoverageAggregatesAsyncLifecycleAcrossRouteWorkflows(t *testing.T) {
	region := readinessRegion{ID: "results", Required: true}
	region.Binding.TestID = "results"
	region.Lifecycle.Kind = "async"
	region.Lifecycle.States = []string{"loading", "ready", "error"}
	profile := &readinessProfile{Pages: []readinessPage{{Routes: []string{"/results"}, Regions: []readinessRegion{region}}}}
	assets := []workflows.WorkflowAsset{
		{ID: "loading", Path: "bas/cases/results-loading.json", Routes: []workflows.RouteRef{{Path: "/results"}}, Selectors: []workflows.SelectorRef{{Raw: "[data-testid=results]"}, {Raw: "[data-experience-state=loading]"}}},
		{ID: "ready", Path: "bas/cases/results-ready.json", Routes: []workflows.RouteRef{{Path: "/results"}}, Selectors: []workflows.SelectorRef{{Raw: "[data-testid=results]"}, {Raw: "[data-experience-state=ready]"}}},
	}
	require.Empty(t, experienceCoverageFindings(&workflows.ScenarioWorkflowCatalog{Scenario: "demo", Assets: assets}, profile))
}

func TestExperienceCoverageAttributesLifecycleToItsOwnRegion(t *testing.T) {
	region := func(id string) readinessRegion {
		r := readinessRegion{ID: id, Required: true}
		r.Binding.TestID = id
		r.Lifecycle.Kind = "async"
		r.Lifecycle.States = []string{"loading", "ready"}
		return r
	}
	profile := &readinessProfile{Pages: []readinessPage{{Routes: []string{"/archive"}, Regions: []readinessRegion{region("archive"), region("messages")}}}}
	check := func(extra ...string) []Finding {
		asset := workflows.WorkflowAsset{ID: "archive", Routes: []workflows.RouteRef{{Path: "/archive"}}}
		for _, raw := range append([]string{`[data-testid="archive"][data-experience-state="loading"]`, `[data-testid=archive][data-experience-state=ready]`}, extra...) {
			asset.Selectors = append(asset.Selectors, workflows.SelectorRef{Raw: raw})
		}
		return experienceCoverageFindings(&workflows.ScenarioWorkflowCatalog{Assets: []workflows.WorkflowAsset{asset}}, profile)
	}
	for _, wrong := range []string{"[data-experience-state=ready]", "[data-testid=messages][data-experience-state=already]", "[data-testid=messages]:not([data-experience-state=ready])", "[data-testid=messages], [data-experience-state=ready]"} {
		findings := check("[data-testid=messages][data-experience-state=loading]", wrong)
		require.Len(t, findings, 1, wrong)
		require.Equal(t, CodeExperienceStateMissing, findings[0].Code)
	}
	require.Empty(t, check("[data-testid='messages'][data-experience-state=loading]", "[data-testid=messages] [data-experience-state='ready']"))
	findings := check("[data-testid=messages-preview]")
	require.Len(t, findings, 1)
	require.Equal(t, CodeExperienceBindingMissing, findings[0].Code)
}

func TestExperienceCoverageDoesNotBorrowBareStatesFromAnotherWorkflow(t *testing.T) {
	region := readinessRegion{ID: "messages", Required: true}
	region.Binding.Selector = "#conversation"
	region.Lifecycle.Kind = "async"
	region.Lifecycle.States = []string{"loading", "ready"}
	profile := &readinessProfile{Pages: []readinessPage{{Routes: []string{"/archive"}, Regions: []readinessRegion{region}}}}
	route := []workflows.RouteRef{{Path: "/archive"}}
	catalog := &workflows.ScenarioWorkflowCatalog{Assets: []workflows.WorkflowAsset{
		{ID: "reader", Routes: route, Selectors: []workflows.SelectorRef{{Raw: "#conversation[data-experience-state=loading]"}}},
		{ID: "other", Routes: route, Selectors: []workflows.SelectorRef{{Raw: "[data-experience-state=ready]"}}},
	}}
	findings := experienceCoverageFindings(catalog, profile)
	require.Len(t, findings, 1)
	require.Equal(t, CodeExperienceStateMissing, findings[0].Code)
	catalog.Assets[1].Selectors = []workflows.SelectorRef{{Key: "messages.ready"}}
	require.Empty(t, experienceCoverageFindings(catalog, profile))
}
