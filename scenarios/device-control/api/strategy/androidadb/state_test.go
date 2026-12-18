package androidadb

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func TestLockStateParsesVendorKeyguardFormats(t *testing.T) {
	tests := []struct {
		name   string
		output string
		want   string
	}{
		{name: "explicit legacy field", output: "mShowingLockscreen=true", want: "locked"},
		{name: "spaced explicit field", output: "isKeyguardShowing: false", want: "unlocked"},
		{name: "samsung showing state", output: "mShowingState=SHOWING", want: "locked"},
		{name: "samsung not showing state", output: "mShowingState: NOT_SHOWING", want: "unlocked"},
		{name: "delegate showing", output: "KeyguardDelegate: showing=false, occluded=false", want: "unlocked"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			require.Equal(t, test.want, lockState(test.output))
		})
	}
}

type blockedStateRunner struct{}

func (blockedStateRunner) Run(ctx context.Context, _ string, _ ...string) ([]byte, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestAndroidStateObservationHonorsDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()
	_, err := NewWithRunner(blockedStateRunner{}, "serial-1").ReadState(ctx)
	require.ErrorIs(t, err, context.DeadlineExceeded)
}

func TestReadAgentStateFieldsRunsOnlyRequestedADBProbe(t *testing.T) {
	runner := &scriptedRunner{responses: map[string][]byte{
		"adb -s serial-1 shell dumpsys activity activities": []byte("mResumedActivity: ActivityRecord{u0 com.example.reader/.MainActivity t42}"),
	}}
	state, err := NewWithRunner(runner, "serial-1").ReadAgentStateFields(context.Background(), []string{strategy.AgentStateFieldForegroundPackage})
	require.NoError(t, err)
	require.Equal(t, "com.example.reader", state.ForegroundPackage)
	runner.mu.Lock()
	calls := append([]string(nil), runner.calls...)
	runner.mu.Unlock()
	require.Equal(t, []string{"adb -s serial-1 shell dumpsys activity activities"}, calls, "an exact foreground assertion should not query power, display, dream, orientation or keyguard state")
}

func TestReadAgentStateFieldsEmptyRequestDoesNotTouchADB(t *testing.T) {
	runner := &scriptedRunner{}
	state, err := NewWithRunner(runner, "serial-1").ReadAgentStateFields(context.Background(), nil)
	require.NoError(t, err)
	require.Empty(t, state.Unavailable)
	runner.mu.Lock()
	defer runner.mu.Unlock()
	require.Empty(t, runner.calls)
}

func TestUnlockDisplayReadyUsesDefaultDisplayPolicyWithModernPowerDump(t *testing.T) {
	const modernPower = " mWakefulness=Awake\n mWakefulnessChanging=false\n mHalInteractiveModeEnabled=true\nDisplay Power: callbacks"
	const policyAwake = "      DisplayPolicy\n       mAwake=true mScreenOnEarly=true mScreenOnFully=true\n"
	const policyTurningOn = "      DisplayPolicy\n       mAwake=true mScreenOnEarly=true mScreenOnFully=false\n"
	for _, tc := range []struct {
		name, power, displays string
		want                  bool
	}{
		{"default display fully awake", modernPower, "  Display: mDisplayId=0 (organized)\n" + policyAwake + "  Display: mDisplayId=2\n" + policyTurningOn, true},
		{"only secondary display fully awake", modernPower, "  Display: mDisplayId=0\n" + policyTurningOn + "  Display: mDisplayId=2\n" + policyAwake, false},
		{"explicit power contradicts draw state", modernPower + "\nDisplay Power: state=OFF", "  Display: mDisplayId=0\n" + policyAwake, false},
		{"contradictory power readings", readyUnlockPower + "\nmWakefulness=Dozing", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := &scriptedRunner{responses: map[string][]byte{
				"adb -s serial-1 shell dumpsys power":           []byte(tc.power),
				"adb -s serial-1 shell dumpsys window displays": []byte(tc.displays),
			}}
			require.Equal(t, tc.want, NewWithRunner(runner, "serial-1").unlockDisplayReady(context.Background()))
		})
	}
}

func TestAndroidDisplayRotationUsesActualDefaultDisplay(t *testing.T) {
	for _, tc := range []struct{ name, displays, want string }{
		{"modern", "  Display: mDisplayId=0 (organized)\n  DisplayRotation\n    mRotation=ROTATION_270 mDeferredRotationPauseCount=0\n", "3"},
		{"numeric rotation", "  Display: mDisplayId=8\n    mRotation=0\n  Display: mDisplayId=0\n    mRotation=2\n    mCurrentRotation=ROTATION_0\n", "2"},
		{"Moto G7 Android 10", "  Display: mDisplayId=0\n    mCurrentRotation=ROTATION_0\n", "0"},
		{"secondary only", "  Display: mDisplayId=0\n  Display: mDisplayId=8\n    mRotation=0\n", ""},
		{"conflicting entries", "  Display: mDisplayId=0\n    mRotation=1\n    mRotation=2\n", ""},
		{"conflicting legacy entries", "  Display: mDisplayId=0\n    mCurrentRotation=ROTATION_0\n    mCurrentRotation=ROTATION_180\n", ""},
		{"unrecognized modern entry", "  Display: mDisplayId=0\n    mRotation=4\n    mCurrentRotation=ROTATION_0\n", ""},
		{"ambiguous default displays", "  Display: mDisplayId=0\n    mRotation=0\n  Display: mDisplayId=0\n    mRotation=2\n", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := &scriptedRunner{responses: map[string][]byte{
				"adb -s serial-1 shell dumpsys window displays": []byte(tc.displays),
			}}
			rotation, err := NewWithRunner(runner, "serial-1").ReadDisplayRotation(t.Context())
			require.Equal(t, tc.want, rotation)
			if tc.want == "" {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, []string{"adb -s serial-1 shell dumpsys window displays"}, runner.calls)
		})
	}
}

func TestReadStateParsesRecordedAndroidProbes(t *testing.T) {
	runner := &scriptedRunner{responses: map[string][]byte{
		"adb -s serial-1 shell getprop ro.build.version.sdk":               []byte("29"),
		"adb -s serial-1 shell getprop service.adb.tcp.port":               []byte("-1"),
		"adb -s serial-1 shell dumpsys activity activities":                []byte("mResumedActivity: ActivityRecord{u0 com.example.hello/.MainActivity t42}"),
		"adb -s serial-1 shell dumpsys power":                              []byte("mWakefulness=Awake\nDisplay Power: state=ON"),
		"adb -s serial-1 shell dumpsys window":                             []byte("mShowingLockscreen=false isStatusBarKeyguard=false\nInsetsSource: {mType=statusBars, mFrame=[0,0][1080,84], mVisible=true}\nInsetsSource: {mType=navigationBars, mFrame=[0,2328][1080,2400], mVisible=true}\nInsetsSource: {mType=ime, mFrame=[0,2400][1080,2400], mVisible=false}\nmDisplayCutout=null"),
		"adb -s serial-1 shell dumpsys dreams":                             []byte("mCurrentDreamToken=null"),
		"adb -s serial-1 shell dumpsys input":                              []byte("mCurrentRotation=3"),
		"adb -s serial-1 shell settings get system user_rotation":          []byte("3"),
		"adb -s serial-1 shell settings get system accelerometer_rotation": []byte("1"),
		"adb -s serial-1 shell dumpsys battery":                            []byte("level: 87\nAC powered: true"),
		"adb -s serial-1 shell dumpsys thermalservice":                     []byte("Thermal Status: nominal"),
		"adb -s serial-1 shell wm size":                                    []byte("Physical size: 1080x2400"),
		"adb -s serial-1 shell wm density":                                 []byte("Physical density: 420"),
	}}
	state, err := NewWithRunner(runner, "serial-1").ReadState(context.Background())
	require.NoError(t, err)
	require.Equal(t, "com.example.hello", state.ForegroundPackage)
	require.Equal(t, "on", state.ScreenState)
	require.Equal(t, "unlocked", state.LockState)
	require.Equal(t, "reverse-landscape", state.Orientation)
	require.NotNil(t, state.BatteryLevel)
	require.Equal(t, 87, *state.BatteryLevel)
	require.NotNil(t, state.Charging)
	require.True(t, *state.Charging)
	require.Equal(t, "nominal", state.ThermalStatus)
	require.Equal(t, 1080, state.DisplayWidth)
	require.Equal(t, 2400, state.DisplayHeight)
	require.Equal(t, 420, state.DisplayDensity)
	require.Empty(t, state.Unavailable)
}
