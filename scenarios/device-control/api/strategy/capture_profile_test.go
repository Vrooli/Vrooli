package strategy_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func TestDefaultCaptureProfileFollowsRouteAndCapabilities(t *testing.T) {
	require.Equal(t, "h264-1080", strategy.PlanCaptureProfile(strategy.CaptureProfileRequest{Transport: "usb"}).Selected.ID)
	require.Equal(t, "h264-720", strategy.PlanCaptureProfile(strategy.CaptureProfileRequest{Transport: "wireless", TV: true}).Selected.ID)
	require.Equal(t, "framed-480", strategy.PlanCaptureProfile(strategy.CaptureProfileRequest{Transport: "wireless", TV: true, LowSDK: true}).Selected.ID)
	require.Equal(t, "framed-640", strategy.PlanCaptureProfile(strategy.CaptureProfileRequest{Transport: "wireless", LowSDK: true}).Selected.ID)
	require.Equal(t, "framed-720", strategy.PlanCaptureProfile(strategy.CaptureProfileRequest{Transport: "usb", LowSDK: true}).Selected.ID)
	require.Equal(t, "framed-720", strategy.PlanCaptureProfile(strategy.CaptureProfileRequest{Guest: true, Transport: "wireless"}).Selected.ID)
	require.Len(t, strategy.CaptureProfiles(), 5)
}

func TestPlanCaptureProfileRetainsHealthyProfileAndStepsDownOnPressure(t *testing.T) {
	healthy := strategy.PlanCaptureProfile(strategy.CaptureProfileRequest{Transport: "wireless", TV: true, LastProfile: "h264-1080"})
	require.Equal(t, "h264-1080", healthy.Selected.ID, "a healthy remembered profile survives")
	require.False(t, healthy.Degraded)

	failed := strategy.PlanCaptureProfile(strategy.CaptureProfileRequest{Transport: "wireless", TV: true, LastProfile: "h264-1080", RecentFailures: 1})
	require.Equal(t, "h264-720", failed.Selected.ID)
	require.True(t, failed.Degraded)
	require.Contains(t, failed.Reason, "stepped down")
	require.NotEmpty(t, failed.Fallbacks)

	slow := strategy.PlanCaptureProfile(strategy.CaptureProfileRequest{Transport: "usb", LastProfile: "h264-1080", ObservedFPS: 2})
	require.Equal(t, "h264-720", slow.Selected.ID)
	dropped := strategy.PlanCaptureProfile(strategy.CaptureProfileRequest{Transport: "usb", LastProfile: "h264-1080", ObservedDropped: 1})
	require.Equal(t, "h264-720", dropped.Selected.ID)
	limited := strategy.PlanCaptureProfile(strategy.CaptureProfileRequest{Transport: "usb", LastProfile: "framed-720", ObservedBytesPerSecond: 9 << 20})
	require.Equal(t, "framed-640", limited.Selected.ID)

	older := strategy.PlanCaptureProfile(strategy.CaptureProfileRequest{Transport: "usb", LowSDK: true})
	require.Equal(t, "framed-720", older.Selected.ID, "an older route defaults to framed capture")
	proven := strategy.PlanCaptureProfile(strategy.CaptureProfileRequest{Transport: "usb", LowSDK: true, LastProfile: "h264-720"})
	require.Equal(t, "h264-720", proven.Selected.ID, "a healthy proven fallback is retained instead of oscillating")
}
