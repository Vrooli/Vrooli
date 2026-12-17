package control

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// [REQ:DVC-P2-001] Exercise the actual adapter with an in-memory ADB
// transport. The approval binds the idle epoch and an independent lease.
func TestReviewedLeaseRejectsStaleTurnsAndOmitsReplayCache(t *testing.T) {
	ctx := t.Context()
	runner := newAndroidADBRouteRunner()
	service, _ := androidADBRouteService(t, runner)
	original, err := service.NativeSurface(ctx, "target", "sam")
	require.NoError(t, err)
	require.True(t, original.CanControl)
	require.NotEmpty(t, original.ControlID)
	_, err = service.AcquireReviewLease(ctx, "target", "alex", original.ControlID, time.Minute)
	require.ErrorIs(t, err, ErrDeviceTargetLease)
	prior, err := service.AcquireContext(ctx, "target", "human", time.Minute)
	require.NoError(t, err)
	_, err = service.ReleaseContext(ctx, prior.ID)
	require.NoError(t, err)
	_, err = service.AcquireReviewLease(ctx, "target", "sam", original.ControlID, time.Minute)
	require.ErrorIs(t, err, ErrDeviceTargetLease)
	target, err := service.NativeSurface(ctx, "target", "sam")
	require.NoError(t, err)
	lease, err := service.AcquireReviewLease(ctx, "target", "sam", target.ControlID, time.Minute)
	require.NoError(t, err)
	flow := Flow{Name: "Home", Transport: "usb", RequireUnlocked: true, RedactSensitiveContent: true, Steps: []Step{
		{ID: "home", Kind: "key", Target: "KEYCODE_HOME"},
		{ID: "verify", Kind: "assert-foreground", Target: "com.example.home"},
	}}
	_, err = service.RunReviewedWithLease(ctx, flow, "target", "alex", lease.LeaseToken)
	require.ErrorIs(t, err, ErrDeviceTargetLease)
	_, err = service.RunReviewedWithLease(ctx, flow, "target", "sam", "")
	require.ErrorIs(t, err, ErrDeviceTargetLease)
	require.Zero(t, runner.commandCount("input keyevent"))
	result, err := service.RunReviewedWithLease(ctx, flow, "target", "sam", lease.LeaseToken)
	require.NoError(t, err)
	require.Equal(t, "passed", result.Disposition, "%+v", result)
	require.Equal(t, lease.ID, result.Binding.LeaseID)
	require.Len(t, result.Chapters, 2)
	require.Equal(t, 1, runner.commandCount("input keyevent KEYCODE_HOME"))
	require.NotContains(t, service.flowRuns, result.RunID)
	require.NotContains(t, service.runs, result.RunID)
	_, err = service.ReleaseContext(ctx, lease.ID)
	require.NoError(t, err)
	_, err = service.RunReviewedWithLease(ctx, flow, "target", "sam", lease.LeaseToken)
	require.ErrorIs(t, err, ErrDeviceTargetLease)
	require.Equal(t, 1, runner.commandCount("input keyevent KEYCODE_HOME"))
	retained, err := service.RunWithLeaseConfirmed(ctx, flow, "target", "sam", "", true)
	require.NoError(t, err)
	require.Contains(t, service.flowRuns, retained.RunID)
	require.Contains(t, service.runs, retained.RunID)
}
