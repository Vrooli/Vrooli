package androidadb

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWorkspaceTVDisplayUsesFastGuardWithTextFallback(t *testing.T) {
	const (
		prefix      = "adb -s tv shell "
		protoProbe  = prefix + "-T dumpsys power --proto"
		powerProbe  = prefix + workspacePowerProbe
		policyProbe = prefix + workspacePolicyProbe
		engineProbe = prefix + workspaceTVDisplayPowerProbe
		unlocked    = "KeyguardServiceDelegate\n  showing=false\n"
	)
	const textPower = `mWakefulness=Dreaming
mWakefulnessChanging=false
mHalInteractiveModeEnabled=true
mDisplayReady=true
Display Power: state=ON`
	const displayPower = `  mScreenState=ON
  mScreenReady=true
  mScreenUpdatePending=false
  mActualState=ON
  mStateChangeInProgress=false`
	// PowerManagerServiceDumpProto Dreaming, interactive HAL, display ready.
	// ProtoOutputStream omits the false wakefulness-changing field.
	ready := []byte{0x18, 2, 0x78, 1, 0xa0, 0x02, 1}
	for _, test := range []struct {
		name, engine, policy string
		power                []byte
		fallback             bool
		want                 error
	}{
		{name: "ready Dreaming", power: ready, engine: displayPower, policy: unlocked},
		{name: "Dozing with display on", power: []byte{0x18, 3, 0x78, 1, 0xa0, 0x02, 1}, engine: displayPower, policy: unlocked, want: ErrWorkspaceDisplayUnready},
		{name: "wakefulness changing", power: append(append([]byte(nil), ready...), 0x20, 1), engine: displayPower, policy: unlocked, want: ErrWorkspaceDisplayUnready},
		{name: "panel still off", power: ready, engine: strings.Replace(displayPower, "mActualState=ON", "mActualState=OFF", 1), policy: unlocked, want: ErrWorkspaceDisplayUnready},
		{name: "panel transition", power: ready, engine: strings.Replace(displayPower, "mStateChangeInProgress=false", "mStateChangeInProgress=true", 1), policy: unlocked, want: ErrWorkspaceDisplayUnready},
		{name: "keyguard locked", power: ready, engine: displayPower, policy: "KeyguardServiceDelegate\n  showing=true\n", want: ErrWorkspaceDisplayUnready},
		{name: "unknown keyguard", power: ready, engine: displayPower, want: ErrWorkspaceDisplayUnavailable},
		{name: "protobuf missing readiness", power: ready[:4], engine: displayPower, policy: unlocked, fallback: true},
		{name: "protobuf malformed", power: []byte("unsupported"), engine: displayPower, policy: unlocked, fallback: true},
		{name: "unrecognized display dump", power: ready, engine: "vendor display data", policy: unlocked, fallback: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			runner := &scriptedRunner{responses: map[string][]byte{
				protoProbe:                    test.power,
				engineProbe:                   []byte(test.engine),
				policyProbe:                   []byte(test.policy),
				powerProbe:                    []byte(textPower),
				prefix + workspaceWindowProbe: []byte("  Display: mDisplayId=0\n    cur=1920x1080\n    mRotation=0\n"),
			}}
			display, err := NewWithRunner(runner, "tv").ReadWorkspaceTVDisplay(t.Context())
			require.ErrorIs(t, err, test.want)
			if test.want == nil {
				require.Equal(t, WorkspaceDisplay{Width: 1920, Height: 1080, Rotation: "0"}, display)
			}
			if test.fallback {
				require.Equal(t, 1, countCalls(runner, powerProbe))
			} else {
				require.Zero(t, countCalls(runner, powerProbe))
			}
		})
	}
}
