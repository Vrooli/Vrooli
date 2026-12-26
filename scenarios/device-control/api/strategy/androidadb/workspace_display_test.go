package androidadb

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// workspaceDisplayTransaction builds the marker-delimited output the combined
// display probe transaction emits for the scripted runner.
func workspaceDisplayTransaction(tv bool, policy, window, power, engine string) []byte {
	values := map[string]string{"policy": policy, "window": window, "power": power, "engine": engine}
	var out strings.Builder
	for _, probe := range workspaceDisplayProbes(tv) {
		out.WriteString(probe.marker)
		out.WriteString("\n")
		if value := values[probe.name]; value != "" {
			out.WriteString(value)
			if !strings.HasSuffix(value, "\n") {
				out.WriteString("\n")
			}
		}
	}
	return []byte(out.String())
}

func workspaceDisplayCommand(serial string, tv bool) string {
	return "adb -s " + serial + " shell " + workspaceDisplayScript(tv)
}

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
	key := workspaceDisplayCommand("serial", false)
	runner := &scriptedRunner{responses: map[string][]byte{
		key: workspaceDisplayTransaction(false, policy, windows, power, ""),
	}}
	adapter := NewWithRunner(runner, "serial")
	display, err := adapter.ReadWorkspaceDisplay(t.Context())
	require.NoError(t, err)
	require.Equal(t, WorkspaceDisplay{Width: 2270, Height: 1080, Rotation: "1"}, display)
	require.Len(t, runner.calls, 1, "all text display probes share one bounded ADB shell transaction")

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
	runner.responses[key] = workspaceDisplayTransaction(false, strings.Replace(policy, "showing=false", "showing=true", 1), "", power, "")
	_, err = adapter.ReadWorkspaceDisplay(t.Context())
	require.ErrorIs(t, err, ErrWorkspaceDisplayUnready)
}

func TestWorkspaceDisplayProbeTransactionFailsClosedOnMissingSections(t *testing.T) {
	phone := workspaceDisplayScript(false)
	require.Contains(t, phone, workspaceDisplayMarkerPolicy)
	require.Contains(t, phone, workspaceDisplayMarkerWindow)
	require.Contains(t, phone, workspaceDisplayMarkerPower)
	require.Contains(t, phone, workspacePolicyProbe)
	require.Contains(t, phone, workspaceWindowProbe)
	require.Contains(t, phone, workspacePowerProbe)
	require.NotContains(t, phone, workspaceDisplayMarkerEngine)
	require.True(t, strings.HasSuffix(phone, "true"))
	tv := workspaceDisplayScript(true)
	require.Contains(t, tv, workspaceDisplayMarkerEngine)
	require.Contains(t, tv, workspaceTVDisplayPowerProbe)
	require.NotContains(t, tv, workspaceDisplayMarkerPower)
	require.True(t, strings.HasSuffix(tv, "true"))

	// CRLF from a PTY and noise before the first marker must not leak into a
	// section; a missing section stays absent rather than reusing prior bytes.
	output := "adbd banner\r\n" + workspaceDisplayMarkerPolicy + "\r\nshowing=false\r\n" +
		workspaceDisplayMarkerWindow + "\r\ncur=320x640\r\n" +
		workspaceDisplayMarkerEngine + "\r\nmScreenState=ON\r\n"
	parsed := parseWorkspaceDisplayProbes(output, true)
	require.Equal(t, "showing=false\n", parsed["policy"])
	require.Equal(t, "cur=320x640\n", parsed["window"])
	require.Equal(t, "mScreenState=ON\n", parsed["engine"])
	require.Empty(t, parsed["power"])

	// The same output parsed as a phone transaction has no engine marker, so
	// the trailing bytes belong to the phone's power section; callers only
	// parse output produced by the same tv flag, and an unrecognized marker
	// cannot silently populate a TV-only section.
	withoutPower := workspaceDisplayMarkerPolicy + "\nshowing=false\n" + workspaceDisplayMarkerWindow + "\ncur=320x640\n"
	malformed := parseWorkspaceDisplayProbes(withoutPower, false)
	require.Empty(t, malformed["power"])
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
