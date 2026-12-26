package control

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"

	"connectrpc.com/connect"
	devicesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/devices"
	devicesv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/devices/devices_v1connect"
)

// planRunClient mounts the Connect surface over the same fixture the REST tests
// use, so the program-runtime binding runs through the identical route selector.
func planRunClient(t *testing.T) devicesv1connect.DeviceServiceClient {
	t.Helper()
	service := internal.New(strategyregistry.New(&planHandlerFixture{Strategy: fakes.New("plan-fixture", strategy.StatusAvailable, strategy.CapScreenshot, strategy.CapInput, strategy.CapSemanticTree, strategy.CapAppLifecycle)}))
	require.NotEmpty(t, service.Devices(context.Background()))
	router := mux.NewRouter()
	registerConnectServices(router, &handler{service: service})
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return devicesv1connect.NewDeviceServiceClient(server.Client(), server.URL)
}

// PlanDevice is the program-runtime binding of the cheap-route query: it returns
// the deterministic route and its free cost without inference.
func TestConnectPlanDeviceReturnsTheCheapRoute(t *testing.T) {
	client := planRunClient(t)
	response, err := client.PlanDevice(context.Background(), connect.NewRequest(&devicesv1.PlanDeviceRequest{Device: "plan-device", Goal: "press down"}))
	require.NoError(t, err)
	plan := response.Msg
	require.True(t, plan.GetDeterministic())
	require.Equal(t, "key", plan.GetRoute().GetStepKind())
	require.Equal(t, "DPAD_DOWN", plan.GetRoute().GetValue().GetStringValue())
	require.Equal(t, "free", plan.GetCost().GetClass())
	require.Zero(t, plan.GetCost().GetInferenceCalls())
}

// RunDevice executes the deterministic route in one call and reports the run.
func TestConnectRunDeviceExecutesTheCheapRoute(t *testing.T) {
	client := planRunClient(t)
	response, err := client.RunDevice(context.Background(), connect.NewRequest(&devicesv1.RunDeviceRequest{Device: "plan-device", Goal: "press down", Actor: "test", DryRun: true}))
	require.NoError(t, err)
	require.True(t, response.Msg.GetExecuted())
	require.Equal(t, "key", response.Msg.GetPlan().GetRoute().GetStepKind())
	require.NotNil(t, response.Msg.GetRun(), "a dispatched route carries the flow-owner run receipt")
}

// A goal with no deterministic route is reported, not executed and not an error.
func TestConnectRunDeviceReportsTheObservationItNeeds(t *testing.T) {
	client := planRunClient(t)
	response, err := client.RunDevice(context.Background(), connect.NewRequest(&devicesv1.RunDeviceRequest{Device: "plan-device", Goal: "open Settings", Actor: "test"}))
	require.NoError(t, err)
	require.False(t, response.Msg.GetExecuted())
	require.Nil(t, response.Msg.GetRun())
	require.Contains(t, response.Msg.GetPlan().GetNeedsObservation(), strategy.ModalitySemantics)
	require.NotEmpty(t, response.Msg.GetReason())
}

// SurfaceDevice is the program-runtime form of the one-read capability plane.
func TestConnectSurfaceDeviceReturnsTheCapabilityPlane(t *testing.T) {
	client := planRunClient(t)
	response, err := client.SurfaceDevice(context.Background(), connect.NewRequest(&devicesv1.SurfaceDeviceRequest{Device: "plan-device"}))
	require.NoError(t, err)
	encoded, err := json.Marshal(response.Msg.GetSurface().AsMap())
	require.NoError(t, err)
	require.Contains(t, string(encoded), "plan-device")
	require.Contains(t, string(encoded), "executable_steps")
	require.Contains(t, string(encoded), "observations")
}

// An empty goal is an invalid argument, not a silently empty plan.
func TestConnectRunDeviceRejectsMissingGoal(t *testing.T) {
	client := planRunClient(t)
	_, err := client.RunDevice(context.Background(), connect.NewRequest(&devicesv1.RunDeviceRequest{Device: "plan-device", Actor: "test"}))
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}
