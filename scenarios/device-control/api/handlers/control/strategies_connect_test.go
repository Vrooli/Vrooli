package control

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/hosttools"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"

	"connectrpc.com/connect"
	strategiesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/strategies"
	strategiesv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/strategies/strategies_v1connect"
)

// The two declared catalogs are Program Runtime reads, so a program can
// enumerate what device-control can do and observe without a device.
func TestConnectListsTheDeclaredCatalogs(t *testing.T) {
	service := internal.New(strategyregistry.New())
	router := mux.NewRouter()
	registerConnectServices(router, &handler{service: service})
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	client := strategiesv1connect.NewStrategyServiceClient(server.Client(), server.URL)

	operations, err := client.ListOperations(context.Background(), connect.NewRequest(&strategiesv1.ListOperationsRequest{}))
	require.NoError(t, err)
	require.NotEmpty(t, operations.Msg.GetOperations())
	kinds := map[string]bool{}
	for _, operation := range operations.Msg.GetOperations() {
		if kind, ok := operation.AsMap()["kind"].(string); ok {
			kinds[kind] = true
		}
	}
	for _, kind := range []string{"semantic-target", "key", "launch", "media-volume"} {
		require.True(t, kinds[kind], kind)
	}

	observations, err := client.ListObservations(context.Background(), connect.NewRequest(&strategiesv1.ListObservationsRequest{}))
	require.NoError(t, err)
	require.NotEmpty(t, observations.Msg.GetObservations())
	modalities := map[string]bool{}
	for _, observation := range observations.Msg.GetObservations() {
		if modality, ok := observation.AsMap()["modality"].(string); ok {
			modalities[modality] = true
		}
	}
	for _, modality := range []string{"state", "semantics", "screenshot", "console", "network", "property"} {
		require.True(t, modalities[modality], modality)
	}
}

func TestConnectComponentsActionsAndLifecycleOutcome(t *testing.T) {
	t.Setenv(hosttools.EnvComponentDir, t.TempDir())
	t.Cleanup(hosttools.Invalidate)
	service := internal.New(strategyregistry.New())
	router := mux.NewRouter()
	registerConnectServices(router, &handler{service: service})
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	client := strategiesv1connect.NewStrategyServiceClient(server.Client(), server.URL)

	components, err := client.ListComponents(context.Background(), connect.NewRequest(&strategiesv1.ListComponentsRequest{}))
	require.NoError(t, err)
	require.NotEmpty(t, components.Msg.GetComponents())
	require.NotEmpty(t, components.Msg.GetActions())
	names := map[string]bool{}
	for _, component := range components.Msg.GetComponents() {
		if name, ok := component.AsMap()["name"].(string); ok {
			names[name] = true
		}
	}
	for _, name := range []string{strategy.ComponentADB, strategy.ComponentFFmpeg, strategy.ComponentFFprobe} {
		require.True(t, names[name], name)
	}

	actions, err := client.ListActions(context.Background(), connect.NewRequest(&strategiesv1.ListActionsRequest{}))
	require.NoError(t, err)
	ids := map[string]bool{}
	for _, action := range actions.Msg.GetActions() {
		if id, ok := action.AsMap()["id"].(string); ok {
			ids[id] = true
		}
	}
	for _, id := range []string{strategy.ActionInstallAndroidSDK, strategy.ActionVerifyADB, strategy.ActionInstallFFmpeg} {
		require.True(t, ids[id], id)
	}

	guided, err := client.RunComponentAction(context.Background(), connect.NewRequest(&strategiesv1.RunComponentActionRequest{
		Component: strategy.ComponentFFmpeg, Action: strategy.ActionInstallFFmpeg,
	}))
	require.NoError(t, err)
	outcome := guided.Msg.GetOutcome().AsMap()
	require.Equal(t, strategy.ComponentFFmpeg, outcome["component"])
	require.Equal(t, strategy.ActionInstallFFmpeg, outcome["action_id"])
	require.Equal(t, "guided", outcome["status"])
	require.NotEmpty(t, outcome["next_action"])
	require.NotNil(t, outcome["readiness"])

	_, err = client.RunComponentAction(context.Background(), connect.NewRequest(&strategiesv1.RunComponentActionRequest{
		Component: "missing", Action: strategy.ActionVerifyADB,
	}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = client.RunComponentAction(context.Background(), connect.NewRequest(&strategiesv1.RunComponentActionRequest{
		Component: strategy.ComponentADB, Action: strategy.ActionPairAndroidTVRemote,
	}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}
