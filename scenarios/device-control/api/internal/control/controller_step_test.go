package control

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func TestControllerReplayRequiresProfileAndAlwaysReleases(t *testing.T) {
	profile := strategy.ControllerProfile{Buttons: []strategy.ControllerButtonProfile{{Name: "DPAD_UP", Aliases: []string{"UP"}}}, Axes: []strategy.ControllerAxisProfile{{Name: "left-x", Minimum: -1, Maximum: 1}}}
	svc, adapter, lease := profiledControllerService(t, profile)
	step := Step{ID: "press", Kind: "controller", Arguments: map[string]any{"duration_ms": 15, "buttons": []string{"UP"}, "axes": []strategy.ControllerAxis{{Name: "left-x", Value: .75}}}, TimeoutMS: 2_000}
	flow := Flow{ID: "test-hold", Steps: []Step{step}}
	run := func(flow Flow) RunResult {
		t.Helper()
		result, err := svc.RunWithLeaseConfirmed(t.Context(), flow, "pad", "owner", lease.LeaseToken, true)
		require.NoError(t, err)
		return result
	}
	// A stale inventory entry is insufficient if the live declaration
	// no longer publishes its controller profile.
	caps := adapter.Declaration.Capabilities
	published := caps[strategy.CapControllerState]
	unpublished := published
	unpublished.ControllerProfile = nil
	caps[strategy.CapControllerState] = unpublished
	require.Equal(t, "capability_gap", run(flow).Disposition)
	require.Empty(t, adapter.snapshot())
	caps[strategy.CapControllerState] = published
	check := flow
	check.SuppressActuation = true
	require.Equal(t, "passed", run(check).Disposition)
	require.Empty(t, adapter.snapshot())
	check.SuppressActuation = false
	check.RetryBudget = 1
	require.Equal(t, "capability_gap", run(check).Disposition)
	for _, args := range []map[string]any{{"duration_ms": 12000, "buttons": []string{"UP"}}, {"duration_ms": 10, "buttons": []string{"UP", "DPAD_UP"}}, {"duration_ms": 10, "buttons": []string{"DOWN"}}, {"duration_ms": 10, "axes": []map[string]any{{"name": "left-x"}}}, {"duration_ms": 10, "buttons": []string{"UP"}, "shell": "forbidden"}} {
		invalid := step
		invalid.Arguments = args
		require.Equal(t, "capability_gap", run(Flow{Steps: []Step{invalid}}).Disposition)
	}
	require.Empty(t, adapter.snapshot())
	result := run(flow)
	require.Equal(t, "passed", result.Disposition, "%+v", result)
	require.Len(t, result.Chapters, 1)
	require.Equal(t, 1, result.Chapters[0].Attempts)
	states := adapter.snapshot()
	require.Len(t, states, 2)
	require.Equal(t, []string{"DPAD_UP"}, states[0].Buttons)
	require.Equal(t, 0.75, states[0].Axes[0].Value)
	require.Empty(t, states[1])
}
