package androidadb

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func TestCaptureProfileMemoryAdaptsAndIsSharedAcrossScopes(t *testing.T) {
	base := NewWithConfig(Config{Serial: "tv-serial"})
	scoped := base.ForDevice("tv-serial").(*Adapter)
	require.Same(t, base.captureProfiles, scoped.captureProfiles, "measured capture state must cross adapter scopes")

	identity := scoped.semanticIdentityKey()
	request := strategy.CaptureProfileRequest{Transport: "wireless", TV: true, LowSDK: true}
	plan := scoped.captureProfiles.plan(identity, request)
	require.Equal(t, "framed-480", plan.Selected.ID)
	require.False(t, plan.Degraded)

	scoped.captureProfiles.record(identity, "framed-480", 0, 0, time.Second, 0, true)
	stepped := scoped.captureProfiles.plan(identity, request)
	require.Equal(t, "h264-720", stepped.Selected.ID)
	require.True(t, stepped.Degraded)

	scoped.captureProfiles.record(identity, "h264-720", 20, 2<<20, 2*time.Second, 0, false)
	healthy := scoped.captureProfiles.plan(identity, request)
	require.Equal(t, "h264-720", healthy.Selected.ID, "a healthy fallback is remembered")
	require.False(t, healthy.Degraded)

	_, reported := NewWithConfig(Config{Serial: "other-serial"}).CaptureProfileStatus()
	require.False(t, reported, "a device that has not captured reports absent instead of a guessed profile")
	measurement, reported := scoped.CaptureProfileStatus()
	require.True(t, reported)
	require.Equal(t, "h264-720", measurement.Profile)
	require.InDelta(t, 10, measurement.ObservedFPS, 1e-9)
	require.Equal(t, int64(1<<20), measurement.ObservedBytesPerSecond)
	require.Zero(t, measurement.RecentFailures)
	require.NotNil(t, measurement.MeasuredAt)
	require.False(t, measurement.MeasuredAt.IsZero())
}
