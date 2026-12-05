package androidadb

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWorkspaceDisplayUsesDefaultWindowAndRefusesUnreadyScreens(t *testing.T) {
	const power = `mWakefulness=Awake
mWakefulnessChanging=false
mHalInteractiveModeEnabled=true
mDisplayReady=true
Display Power: state=ON`
	const policy = "KeyguardServiceDelegate\n  showing=false\n"
	const windows = `
  Display: mDisplayId=1
    init=200x300 cur=200x300 app=200x300
    mRotation=0
  Display: mDisplayId=0
    init=1080x2270 cur=2270x1080 app=2270x1080
    mRotation=1
    mCurrentRotation=ROTATION_90
`
	runner := &scriptedRunner{responses: map[string][]byte{
		"adb -s serial shell " + workspacePowerProbe:  []byte(power),
		"adb -s serial shell " + workspacePolicyProbe: []byte(policy),
		"adb -s serial shell " + workspaceWindowProbe: []byte(windows),
	}}
	adapter := NewWithRunner(runner, "serial")
	display, err := adapter.ReadWorkspaceDisplay(t.Context())
	require.NoError(t, err)
	require.Equal(t, WorkspaceDisplay{Width: 2270, Height: 1080, Rotation: "1"}, display)

	for name, change := range map[string][2]string{
		"dozing while power is on": {"mWakefulness=Awake", "mWakefulness=Dozing"},
		"turning on":               {"mWakefulnessChanging=false", "mWakefulnessChanging=true"},
		"noninteractive":           {"mHalInteractiveModeEnabled=true", "mHalInteractiveModeEnabled=false"},
		"display not ready":        {"mDisplayReady=true", "mDisplayReady=false"},
		"screen off":               {"Display Power: state=ON", "Display Power: state=OFF"},
	} {
		t.Run(name, func(t *testing.T) {
			err := workspaceScreenReady(workspacePowerReady(strings.Replace(power, change[0], change[1], 1)), policy)
			require.ErrorIs(t, err, ErrWorkspaceDisplayUnready)
		})
	}
	_, err = parseWorkspaceDisplayGeometry(strings.Replace(windows, "Display: mDisplayId=0", "Display: mDisplayId=2", 1))
	require.ErrorIs(t, err, ErrWorkspaceDisplayUnavailable)

	// Even if the display geometry is missing, explicit keyguard evidence
	// must keep the compatibility path from approaching a locked screen.
	runner.responses["adb -s serial shell "+workspacePolicyProbe] = []byte(strings.Replace(policy, "showing=false", "showing=true", 1))
	runner.responses["adb -s serial shell "+workspaceWindowProbe] = nil
	_, err = adapter.ReadWorkspaceDisplay(t.Context())
	require.ErrorIs(t, err, ErrWorkspaceDisplayUnready)
}

func TestWorkspaceDisplayAllowsInteractiveAndroidTVAmbientMode(t *testing.T) {
	const power = `mWakefulness=Dreaming
mWakefulnessChanging=false
mHalInteractiveModeEnabled=true
mDisplayReady=true
Display Power: state=ON`
	const unlocked = "KeyguardServiceDelegate\n  showing=false\n"
	require.NoError(t, workspaceScreenReady(workspacePowerReady(power), unlocked))
	for _, field := range strings.Split(power, "\n")[1:] {
		t.Run(field, func(t *testing.T) {
			require.ErrorIs(t, workspaceScreenReady(workspacePowerReady(strings.Replace(power, field, "", 1)), unlocked), ErrWorkspaceDisplayUnready)
		})
	}
	require.ErrorIs(t, workspaceScreenReady(workspacePowerReady(power), "KeyguardServiceDelegate\n  showing=true\n"), ErrWorkspaceDisplayUnready)
}

func TestWorkspaceLiveProjectionCropsPaddingAndKeepsLogicalScreen(t *testing.T) {
	for _, test := range []struct{ displayWidth, displayHeight, videoWidth, videoHeight, contentWidth, contentHeight int }{
		{320, 640, 320, 640, 320, 640},
		{640, 320, 640, 320, 640, 320},
		{1080, 2270, 514, 1080, 513, 1080},
		{2270, 1080, 1080, 514, 1080, 513},
	} {
		display := WorkspaceDisplay{Width: test.displayWidth, Height: test.displayHeight}
		width, height := workspaceLiveSize(display)
		require.Equal(t, test.videoWidth, width)
		require.Equal(t, test.videoHeight, height)
		width, height = workspaceLiveContentSize(width, height, display)
		require.Equal(t, test.contentWidth, width)
		require.Equal(t, test.contentHeight, height)
	}
}
