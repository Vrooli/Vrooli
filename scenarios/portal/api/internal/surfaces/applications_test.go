package surfaces

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	cliv1 "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1"
	portalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/surfaces"
)

func scenarioListFixture(items ...*cliv1.Scenario) func(context.Context) (*cliv1.ScenarioListResponse, error) {
	return func(context.Context) (*cliv1.ScenarioListResponse, error) {
		return &cliv1.ScenarioListResponse{Success: true, Scenarios: items}, nil
	}
}

func TestApplicationsResolveOnlyExistingRunningIdentities(t *testing.T) {
	resolutions := 0
	apps := &Applications{ListScenarios: scenarioListFixture(
		&cliv1.Scenario{Name: "nutrition-planner", Status: "running", Description: "Meals"},
		&cliv1.Scenario{Name: "portal", Status: "available"},
		&cliv1.Scenario{Name: "../escape", Status: "running"},
	), ResolvePort: func(_ context.Context, name, key string) (int, error) {
		resolutions++
		if name == "nutrition-planner@shadow" {
			return 22001, nil
		}
		require.Equal(t, "nutrition-planner@live", name)
		require.Equal(t, "UI_PORT", key)
		return 22000, nil
	}}
	list, err := apps.List(context.Background())
	require.NoError(t, err)
	require.Len(t, list, 2)
	require.Equal(t, portalv1.ApplicationState_APPLICATION_STATE_ASLEEP, list[1].State)
	for _, name := range []string{"portal", "unknown", "../escape"} {
		_, err := apps.ResolveRoute(context.Background(), name, "192.168.1.173:16000", "live", false)
		require.Error(t, err)
	}
	require.Zero(t, resolutions, "stopped and unknown apps must not trigger discovery or startup")
	route, err := apps.ResolveRoute(context.Background(), "nutrition-planner", "192.168.1.173:16000", "live", false)
	require.NoError(t, err)
	require.Equal(t, "http://192.168.1.173:22000", route.URL)
	require.True(t, route.ShadowAvailable)
}

func TestApplicationsGatewayRequiresKnownRunningTargetAndOwnerPorts(t *testing.T) {
	calls := 0
	apps := &Applications{ListScenarios: scenarioListFixture(
		&cliv1.Scenario{Name: "nutrition-planner", Status: "running"},
		&cliv1.Scenario{Name: "portal", Status: "running"},
		&cliv1.Scenario{Name: "stopped", Status: "available"},
	), ResolvePort: func(_ context.Context, name, key string) (int, error) {
		calls++
		require.Equal(t, "nutrition-planner@live", name)
		if key == "UI_PORT" {
			return 20002, nil
		}
		return 17000, nil
	}}
	for _, name := range []string{"portal", "../escape", "unknown", "stopped"} {
		_, _, err := apps.ResolveGateway(context.Background(), name)
		require.Error(t, err)
	}
	require.Zero(t, calls)
	app, path, err := apps.ResolveGateway(context.Background(), "nutrition-planner")
	require.NoError(t, err)
	require.Equal(t, "nutrition-planner", app.Scenario)
	require.Equal(t, "/apps/nutrition-planner/proxy/", path)
	target, err := apps.ProxyTarget(context.Background(), "nutrition-planner")
	require.NoError(t, err)
	require.Equal(t, map[string]int{"UI_PORT": 20002, "API_PORT": 17000}, target["port_mappings"])
	require.Equal(t, 2, calls)
}

func TestLifecycleOnlyRunsExplicitKnownApplications(t *testing.T) {
	var actions []string
	apps := &Applications{
		ListScenarios: scenarioListFixture(
			&cliv1.Scenario{Name: "example", Status: "running"},
			&cliv1.Scenario{Name: "portal", Status: "running"},
		),
		RunLifecycle: func(_ context.Context, name, action string) error {
			actions = append(actions, name+":"+action)
			return nil
		},
	}
	for _, request := range [][2]string{{"../escape", "start"}, {"unknown", "start"}, {"portal", "stop"}, {"example", "delete"}} {
		_, err := apps.Act(context.Background(), request[0], request[1], "")
		require.Error(t, err)
	}
	require.Empty(t, actions)
	app, err := apps.Act(context.Background(), "example", "restart", "")
	require.NoError(t, err)
	require.True(t, app.Running())
	require.Equal(t, []string{"example:restart"}, actions)
}
