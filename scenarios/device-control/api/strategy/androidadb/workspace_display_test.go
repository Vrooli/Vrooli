package androidadb

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWorkspaceDisplayUsesDefaultWindowAndRefusesUnreadyScreens(t *testing.T) {
	const ready = `mWakefulness=Awake
mWakefulnessChanging=false
mHalInteractiveModeEnabled=true
mDisplayReady=true
Display Power: state=ON
VROOLI_WORKSPACE_DISPLAY
KeyguardServiceDelegate
  showing=false
VROOLI_WORKSPACE_DISPLAY
  Display: mDisplayId=1
    init=200x300 cur=200x300 app=200x300
    mRotation=0
  Display: mDisplayId=0
    init=1080x2270 cur=2270x1080 app=2270x1080
    mRotation=1
    mCurrentRotation=ROTATION_90
`
	display, err := parseWorkspaceDisplay(ready)
	require.NoError(t, err)
	require.Equal(t, WorkspaceDisplay{Width: 2270, Height: 1080, Rotation: "1"}, display)

	for name, change := range map[string][2]string{
		"dozing while power is on": {"mWakefulness=Awake", "mWakefulness=Dozing"},
		"turning on":               {"mWakefulnessChanging=false", "mWakefulnessChanging=true"},
		"noninteractive":           {"mHalInteractiveModeEnabled=true", "mHalInteractiveModeEnabled=false"},
		"display not ready":        {"mDisplayReady=true", "mDisplayReady=false"},
		"screen off":               {"Display Power: state=ON", "Display Power: state=OFF"},
		"keyguard showing":         {"showing=false", "showing=true"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := parseWorkspaceDisplay(strings.Replace(ready, change[0], change[1], 1))
			require.ErrorIs(t, err, ErrWorkspaceDisplayUnready)
		})
	}
	_, err = parseWorkspaceDisplay(strings.Replace(ready, "Display: mDisplayId=0", "Display: mDisplayId=2", 1))
	require.ErrorIs(t, err, ErrWorkspaceDisplayUnavailable)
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
