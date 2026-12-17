package androidadb

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func TestRecordedGestureUsesLiveFrameAndRejectsChangeBeforeInput(t *testing.T) {
	const policy = "KeyguardServiceDelegate\n  showing=false\n"
	const windows = "Display: mDisplayId=0\n  init=320x640 cur=320x640 app=320x640\n  mRotation=0\n"
	const power = "mWakefulness=Awake\nmWakefulnessChanging=false\nmHalInteractiveModeEnabled=true\nmDisplayReady=true\nDisplay Power: state=ON"
	for _, tc := range []struct {
		name    string
		gesture strategy.PointerEvent
		command string
	}{
		{"tap", strategy.PointerEvent{Kind: "tap", X: .25, Y: .5, Normalized: true, Width: 320, Height: 640}, "adb -s serial shell input tap 80 320"},
		{"swipe", strategy.PointerEvent{Kind: "swipe", X: .5, Y: .75, Button: "0.5,0.25", DurationMS: 725, Normalized: true, Width: 320, Height: 640}, "adb -s serial shell input swipe 160 480 160 160 725"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const windowKey = "adb -s serial shell " + workspaceWindowProbe
			const policyKey = "adb -s serial shell " + workspacePolicyProbe
			runner := &scriptedRunner{responses: map[string][]byte{
				"adb -s serial shell " + workspacePowerProbe: []byte(power),
				policyKey: []byte(policy), windowKey: []byte(windows),
			}}
			adapter := NewWithRunner(runner, "serial")
			event := strategy.Actuation{Pointer: &tc.gesture}
			require.NoError(t, adapter.Actuate(t.Context(), event))
			require.Equal(t, tc.command, runner.calls[len(runner.calls)-1])
			require.NotContains(t, runner.calls, "adb -s serial shell wm size")
			runner.calls = nil
			for _, geometry := range []string{"640x320", "321x640", "320x639"} {
				runner.responses[windowKey] = []byte(strings.Replace(windows, "cur=320x640", "cur="+geometry, 1))
				require.ErrorIs(t, adapter.Actuate(t.Context(), event), strategy.ErrInputFrame)
			}
			runner.responses[windowKey] = nil
			require.ErrorIs(t, adapter.Actuate(t.Context(), event), ErrWorkspaceDisplayUnavailable)
			runner.responses[windowKey] = []byte(windows)
			runner.responses[policyKey] = []byte(strings.Replace(policy, "showing=false", "showing=true", 1))
			require.ErrorIs(t, adapter.Actuate(t.Context(), event), ErrWorkspaceDisplayUnready)
			require.NotContains(t, strings.Join(runner.calls, "\n"), "shell input", "no input after a stale, unreadable or locked frame")
		})
	}
}
