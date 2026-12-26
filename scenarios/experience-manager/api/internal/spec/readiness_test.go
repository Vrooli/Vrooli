package spec

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"experience-manager/internal/testutil"
	"github.com/stretchr/testify/require"
)

func TestBuildReadinessProfileIsDeterministicAndUsesRegionBindings(t *testing.T) {
	spec := &ScenarioSpec{Index: IndexDocument{Scenario: "demo"}, Pages: map[string]PageDocument{
		"home": {
			Page:         PageIdentity{ID: "home", Routes: []string{"/", "/home"}},
			FloorOptOuts: []FloorOptOut{{Floor: "tap-target-size", Reason: "embedded controls use native sizing"}},
			Regions: []ExperienceRegion{
				{ID: "optional-help", Required: false, Component: ComponentReference{Local: "help"}, Lifecycle: RegionLifecycle{Kind: "static", States: []string{"static"}}},
				{ID: "results", Required: true, Component: ComponentReference{Local: "results"}, Lifecycle: RegionLifecycle{Kind: "async", States: []string{"ready", "loading", "error"}}},
			},
			Bindings: Bindings{Regions: map[string]Binding{"results": {TestID: "results-surface", Note: "rendered after search"}, "optional-help": {Selector: "#help"}}},
		},
	}}
	profile, err := BuildReadinessProfile(spec)
	require.NoError(t, err)
	require.Equal(t, "experience-readiness-profile/v1", profile.Version)
	require.Equal(t, []string{"/", "/home"}, profile.Pages[0].Routes)
	require.Equal(t, []string{"tap-target-size"}, profile.Pages[0].GeometryOptOuts)
	require.Equal(t, "optional-help", profile.Pages[0].Regions[0].ID)
	require.False(t, profile.Pages[0].Regions[0].Required)
	require.Equal(t, "results-surface", profile.Pages[0].Regions[1].Binding.TestID)
	require.Equal(t, "rendered after search", profile.Pages[0].Regions[1].Binding.Note)
	require.JSONEq(t, `{"local":"results","library":null}`, string(profile.Pages[0].Regions[1].Component))
	require.Equal(t, []string{"error", "loading", "ready"}, profile.Pages[0].Regions[1].Lifecycle.States)

	encoded, err := json.Marshal(profile)
	require.NoError(t, err)
	require.Contains(t, string(encoded), `"binding":{"testid":"results-surface","selector":"","note":"rendered after search"}`)
	require.NotContains(t, string(encoded), `"runtimeRoutes"`)
}

func TestBuildReadinessProfileProjectsStateSetupRoutesForRuntimeConsumers(t *testing.T) {
	spec := &ScenarioSpec{
		Index: IndexDocument{Scenario: "demo"},
		Pages: map[string]PageDocument{
			"asset": {
				Page:   PageIdentity{ID: "asset", Routes: []string{"/assets/:id"}},
				States: []State{{ID: "ready", Setup: Setup{Route: "/assets/Button", Query: map[string]string{"tab": "preview"}}}},
			},
		},
	}
	profile, err := BuildReadinessProfile(spec)
	require.NoError(t, err)
	require.Equal(t, []string{"/assets/Button?tab=preview"}, profile.Pages[0].RuntimeRoutes)
}

func TestBuildReadinessProfileKeepsDraftRoutesAndExcludesDeprecatedPages(t *testing.T) {
	spec := &ScenarioSpec{
		Index: IndexDocument{Scenario: "nutrition-planner", Pages: []DocumentRef{
			{ID: "today", Status: "draft"},
			{ID: "dashboard", Status: "deprecated"},
			{ID: "settings", Status: "active"},
		}},
		Pages: map[string]PageDocument{
			"today":     {Page: PageIdentity{ID: "today", Routes: []string{"/today"}}, States: []State{{ID: "empty", Setup: Setup{Route: "/today", Query: map[string]string{"fixture": "empty"}}}}},
			"dashboard": {Page: PageIdentity{ID: "dashboard", Routes: []string{"/dashboard"}}},
			"settings":  {Page: PageIdentity{ID: "settings", Routes: []string{"/settings"}}, States: []State{{ID: "ready", Setup: Setup{Route: "/settings"}}}},
		},
	}
	profile, err := BuildReadinessProfile(spec)
	require.NoError(t, err)
	require.Len(t, profile.Pages, 2)
	require.Equal(t, "settings", profile.Pages[0].ID)
	require.Equal(t, []string{"/settings"}, profile.Pages[0].Routes)
	require.Equal(t, []string{"/settings"}, profile.Pages[0].RuntimeRoutes)
	require.Equal(t, "today", profile.Pages[1].ID)
	require.Equal(t, []string{"/today"}, profile.Pages[1].Routes)
	require.Empty(t, profile.Pages[1].RuntimeRoutes, "fixture setup must not enter generic route census")
	for _, page := range profile.Pages {
		require.NotEqual(t, "dashboard", page.ID)
		for _, route := range page.RuntimeRoutes {
			require.NotContains(t, route, "fixture=")
		}
	}
}

func TestRuntimeRouteOmitsSyntheticFixtureSetup(t *testing.T) {
	require.Empty(t, runtimeRoute(Setup{Route: "/today", Query: map[string]string{"fixture": "empty"}}))
	require.Equal(t, "/today?view=week", runtimeRoute(Setup{Route: "/today", Query: map[string]string{"view": "week"}}))
}

func TestNutritionPlannerProfileKeepsRealRoutesAndOmitsSyntheticAndRetiredURLs(t *testing.T) {
	scenarioDir := filepath.Join(testutil.RepoRoot(t), "scenarios", "nutrition-planner")
	profile, err := ReadinessProfileForScenario(scenarioDir)
	require.NoError(t, err)

	var routes []string
	for _, page := range profile.Pages {
		routes = append(routes, page.Routes...)
		routes = append(routes, page.RuntimeRoutes...)
		for _, route := range page.RuntimeRoutes {
			require.NotContains(t, route, "fixture=")
		}
		require.NotEqual(t, "dashboard", page.ID)
	}
	for _, route := range []string{"/today", "/week", "/meals", "/groceries", "/kitchen", "/nutrition", "/setup", "/settings", "/transfer"} {
		require.Contains(t, routes, route, "expected real route %s in nutrition readiness profile", route)
	}
	require.NotContains(t, routes, "/dashboard")
	require.NotContains(t, routes, "/data")
}
