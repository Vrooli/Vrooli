package control

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func TestDeviceSurfaceIncludesServerOwnedRoutePlans(t *testing.T) {
	service := newSurfaceService(t)
	surface, err := service.DeviceSurface(context.Background(), "surface-device", false)
	require.NoError(t, err)
	require.NotEmpty(t, surface.RoutePlans)

	byOperation := map[string]strategy.RoutePlan{}
	for _, plan := range surface.RoutePlans {
		byOperation[plan.Operation] = plan
	}
	require.Equal(t, "usb", byOperation[strategy.RouteOpFrame].Selected)
	require.Equal(t, "usb", byOperation[strategy.RouteOpKey].Selected)
	require.Contains(t, byOperation[strategy.RouteOpFrame].Candidates[0].Basis, "")
	require.Equal(t, strategy.RouteAvailable, byOperation[strategy.RouteOpFrame].Candidates[0].Status)
}

func TestPlanDeviceRouteResolvesExactArgumentsAndPin(t *testing.T) {
	service := newSurfaceService(t)
	plan, err := service.PlanDeviceRoute(context.Background(), "surface-device", strategy.RouteRequest{Operation: strategy.RouteOpKey, Key: "KEYCODE_TAB", Transport: "usb"})
	require.NoError(t, err)
	require.Equal(t, "usb", plan.Selected)
	require.Len(t, plan.Candidates, 1)

	_, err = service.PlanDeviceRoute(context.Background(), "surface-device", strategy.RouteRequest{Operation: "nope"})
	require.Error(t, err)
	_, err = service.PlanDeviceRoute(context.Background(), "missing", strategy.RouteRequest{Operation: strategy.RouteOpFrame})
	require.Error(t, err)
}

func TestCaptureFailureGuidanceUsesFailureCodeNotProse(t *testing.T) {
	device := Device{ID: "tv-1"}
	require.Equal(t, []string{"UNLOCK-HINT"}, captureFailureNextActions(device, []Chapter{{FailureCode: strategy.FailureDeviceLocked, Message: "anything"}}, "UNLOCK-HINT"))
	require.Equal(t, []string{"device-control device screenshot tv-1  (wakes the screen first)"}, captureFailureNextActions(device, []Chapter{{FailureCode: strategy.FailureScreenOff}}, ""))
	require.Empty(t, captureFailureNextActions(device, []Chapter{{Message: `lock state is "locked"`, FailureClass: "app-state"}}, "UNLOCK-HINT"), "prose alone must not drive recovery")
}
