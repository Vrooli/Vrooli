package androidadb

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func TestScreenControlUsesExplicitAndroidKeys(t *testing.T) {
	runner := &scriptedRunner{}
	adapter := NewWithRunner(runner, "serial")
	require.NoError(t, adapter.SetScreenState(context.Background(), "on"))
	require.NoError(t, adapter.SetScreenState(context.Background(), "off"))
	require.Error(t, adapter.SetScreenState(context.Background(), "toggle"))
	require.NoError(t, adapter.DismissKeyguard(context.Background()))
	require.NoError(t, adapter.GoHome(context.Background()))
	require.Equal(t, []string{"adb -s serial shell input keyevent KEYCODE_WAKEUP", "adb -s serial shell input keyevent KEYCODE_SLEEP", "adb -s serial shell wm dismiss-keyguard", "adb -s serial shell input keyevent KEYCODE_HOME"}, runner.calls)
}

func TestActuateTapTextAndLifecycleUseADBVerbs(t *testing.T) { // [REQ:DVC-P0-011]
	runner := &scriptedRunner{responses: map[string][]byte{}}
	adapter := NewWithRunner(runner, "serial-1")
	require.NoError(t, adapter.Actuate(context.Background(), strategy.Actuation{Pointer: &strategy.PointerEvent{X: 12, Y: 34}}))
	require.NoError(t, adapter.Actuate(context.Background(), strategy.Actuation{Text: "hello world"}))
	require.NoError(t, adapter.Actuate(context.Background(), strategy.Actuation{Action: "stop", Package: "com.example.app"}))
	require.Contains(t, runner.calls[0], "shell input tap 12 34")
	require.Contains(t, runner.calls[1], "shell input text hello%sworld")
	require.Contains(t, runner.calls[2], "shell am force-stop com.example.app")
}

func TestSettingsOpenAllowsOnlyExplicitWifiNetworkDisplayAndAccessibilityIntents(t *testing.T) {
	runner := &scriptedRunner{}
	adapter := NewWithRunner(runner, "serial-1")
	for _, route := range []string{"wifi", "network", "display", "accessibility", "sound", "battery", "storage", "apps", "security", "location", "about"} {
		require.NoError(t, adapter.Actuate(context.Background(), strategy.Actuation{Action: "settings-open", Value: route}))
	}
	require.Equal(t, []string{
		"adb -s serial-1 shell am start -a android.settings.WIFI_SETTINGS",
		"adb -s serial-1 shell am start -a android.settings.WIFI_SETTINGS",
		"adb -s serial-1 shell am start -a android.settings.DISPLAY_SETTINGS",
		"adb -s serial-1 shell am start -a android.settings.ACCESSIBILITY_SETTINGS",
		"adb -s serial-1 shell am start -a android.settings.SOUND_SETTINGS",
		"adb -s serial-1 shell am start -a android.settings.BATTERY_SAVER_SETTINGS",
		"adb -s serial-1 shell am start -a android.settings.INTERNAL_STORAGE_SETTINGS",
		"adb -s serial-1 shell am start -a android.settings.APPLICATION_SETTINGS",
		"adb -s serial-1 shell am start -a android.settings.SECURITY_SETTINGS",
		"adb -s serial-1 shell am start -a android.settings.LOCATION_SOURCE_SETTINGS",
		"adb -s serial-1 shell am start -a android.settings.DEVICE_INFO_SETTINGS",
	}, runner.calls)
	require.Error(t, adapter.Actuate(context.Background(), strategy.Actuation{Action: "settings-open", Value: "accounts"}))
	require.Len(t, runner.calls, 11, "unsupported settings routes must not reach ADB")
}

func TestADBActuatesNativePixelSwipeAndAndroidNavigationKeys(t *testing.T) {
	runner := &scriptedRunner{}
	adapter := NewWithRunner(runner, "serial")
	require.NoError(t, adapter.Actuate(t.Context(), strategy.Actuation{
		Pointer: &strategy.PointerEvent{Kind: "swipe", X: 16, Y: 45, Button: "16,10", DurationMS: 180},
	}))
	for _, key := range []string{"KEYCODE_BACK", "KEYCODE_HOME"} {
		require.NoError(t, adapter.Actuate(t.Context(), strategy.Actuation{Key: &strategy.KeyEvent{Kind: "press", Key: key}}))
	}
	require.Equal(t, []string{
		"adb -s serial shell input swipe 16 45 16 10 180",
		"adb -s serial shell input keyevent KEYCODE_BACK",
		"adb -s serial shell input keyevent KEYCODE_HOME",
	}, runner.calls)
}

func TestADBNormalizedSwipeUsesOneEffectiveDisplaySize(t *testing.T) {
	const sizeCommand = "adb -s serial shell wm size"
	runner := &scriptedRunner{responses: map[string][]byte{
		sizeCommand: []byte("Physical size: 1080x2270\nOverride size: 720x1513\n"),
	}}
	adapter := NewWithRunner(runner, "serial")
	require.NoError(t, adapter.Actuate(t.Context(), strategy.Actuation{
		Pointer: &strategy.PointerEvent{Kind: "swipe", X: .5, Y: .25, Button: "1,1", Normalized: true},
	}))
	require.NoError(t, adapter.Actuate(t.Context(), strategy.Actuation{Action: "scroll-to"}))
	require.NoError(t, adapter.Actuate(t.Context(), strategy.Actuation{Action: "scroll-to", Direction: "up"}))
	require.Equal(t, []string{
		sizeCommand,
		"adb -s serial shell input swipe 360 378 719 1512 300",
		sizeCommand,
		"adb -s serial shell input swipe 360 1210 360 302 400",
		sizeCommand,
		"adb -s serial shell input swipe 360 302 360 1210 400",
	}, runner.calls)
	require.ErrorContains(t, adapter.Actuate(t.Context(), strategy.Actuation{Action: "scroll-to", Direction: "left"}), "scroll direction must be up or down")
	require.Len(t, runner.calls, 6, "invalid direction must fail before device I/O")

	runner.calls = nil
	err := adapter.Actuate(t.Context(), strategy.Actuation{
		Pointer: &strategy.PointerEvent{Kind: "swipe", X: .5, Y: .25, Button: "NaN,1", Normalized: true},
	})
	require.ErrorContains(t, err, "normalized pointer coordinates")
	require.Equal(t, []string{sizeCommand}, runner.calls)
}

func TestActuateScreenrecordRequiresAndFillsOutputSink(t *testing.T) {
	runner := &processRunner{scriptedRunner: &scriptedRunner{responses: map[string][]byte{
		"adb -s serial-1 shell settings get global stay_on_while_plugged_in": []byte("2\n"),
		"adb -s serial-1 shell settings get system screen_off_timeout":       []byte("60000\n"),
		"adb -s serial-1 shell dumpsys deviceidle":                           []byte("mDeepEnabled=true\nmLightEnabled=true\n"),
	}}, process: &scriptedProcess{}}
	adapter := NewWithRunner(runner, "serial-1")
	handle, err := adapter.StartRecording(context.Background(), strategy.ClaimAnimation)
	require.NoError(t, err)
	runner.responses["adb -s serial-1 shell ps -A -o PID,ARGS"] = []byte("123 screenrecord --bit-rate 1000000 /data/local/tmp/" + handle.ID + ".mp4\n456 screenrecord /sdcard/other.mp4\n")
	runner.responses["adb -s serial-1 exec-out cat /data/local/tmp/"+handle.ID+".mp4"] = []byte("ftyp-video")
	runner.responses["adb -s serial-1 shell ls /data/local/tmp/"+handle.ID+".mp4"] = []byte(handle.ID)
	artifact, err := adapter.StopRecording(context.Background(), handle)
	require.NoError(t, err)
	require.Equal(t, []byte("ftyp-video"), artifact.Bytes)
	require.Equal(t, strategy.ClaimAnimation, artifact.ClaimClass)
	require.True(t, runner.process.signaled)
	require.Contains(t, strings.Join(runner.calls, "\n"), "shell kill -INT 123")
	require.NotContains(t, strings.Join(runner.calls, "\n"), "pkill")
	require.Contains(t, strings.Join(runner.calls, "\n"), "shell svc power stayon true")
	require.Contains(t, strings.Join(runner.calls, "\n"), "shell settings put global stay_on_while_plugged_in 2")
	require.NotContains(t, strings.Join(runner.calls, "\n"), "shell input keyevent 224")
	require.Contains(t, strings.Join(runner.calls, "\n"), "shell settings put system screen_off_timeout 1800000")
	require.Contains(t, strings.Join(runner.calls, "\n"), "shell settings put system screen_off_timeout 60000")
	require.Contains(t, strings.Join(runner.calls, "\n"), "shell dumpsys deviceidle disable")
	require.Contains(t, strings.Join(runner.calls, "\n"), "shell dumpsys deviceidle enable")
}

func TestActuateConformanceControlsUseBoundedAndroidVerbs(t *testing.T) {
	runner := &scriptedRunner{responses: map[string][]byte{
		"adb -s serial-1 shell settings get system user_rotation":          []byte("null"),
		"adb -s serial-1 shell settings get system accelerometer_rotation": []byte("1"),
	}}
	adapter := NewWithRunner(runner, "serial-1")
	require.NoError(t, adapter.Actuate(context.Background(), strategy.Actuation{Action: "rotate", Value: "landscape"}))
	require.NoError(t, adapter.Actuate(context.Background(), strategy.Actuation{Action: "network", Value: "offline"}))
	require.NoError(t, adapter.Actuate(context.Background(), strategy.Actuation{Action: "network", Value: "online"}))
	require.NoError(t, adapter.Actuate(context.Background(), strategy.Actuation{Action: "deep-link", Value: "hello-mobile://home", Package: "com.example.hello"}))
	require.NoError(t, adapter.Actuate(context.Background(), strategy.Actuation{Action: "share", Value: "Hello Mobile share probe", Package: "com.example.hello"}))
	require.Contains(t, strings.Join(runner.calls, "\n"), "settings put system user_rotation 1")
	require.Contains(t, strings.Join(runner.calls, "\n"), "svc wifi disable")
	require.Contains(t, strings.Join(runner.calls, "\n"), "svc data enable")
	require.Contains(t, strings.Join(runner.calls, "\n"), "am start -a android.intent.action.VIEW -d hello-mobile://home -p com.example.hello")
	require.Contains(t, strings.Join(runner.calls, "\n"), "am start -a android.intent.action.SEND -c android.intent.category.DEFAULT -t text/plain -p com.example.hello --es android.intent.extra.TEXT 'Hello Mobile share probe'")
}

func TestRotationRestorationPreservesAbsentSettings(t *testing.T) {
	runner := &scriptedRunner{responses: map[string][]byte{
		"adb -s serial-1 shell settings get system user_rotation":          []byte("null"),
		"adb -s serial-1 shell settings get system accelerometer_rotation": []byte("1"),
		"adb -s serial-1 shell dumpsys input":                              []byte("mCurrentRotation=0"),
	}}
	adapter := NewWithRunner(runner, "serial-1")
	state, err := adapter.ReadState(context.Background())
	require.NoError(t, err)
	require.NoError(t, adapter.RestoreState(context.Background(), state))
	require.Contains(t, runner.calls, "adb -s serial-1 shell settings delete system user_rotation")
	require.Contains(t, runner.calls, "adb -s serial-1 shell settings put system accelerometer_rotation 1")
	require.NotContains(t, runner.calls, "adb -s serial-1 shell settings put system user_rotation 0")
}

func TestKeyguardCleanupDoesNotWriteRotation(t *testing.T) {
	runner := &scriptedRunner{responses: map[string][]byte{}}
	require.NoError(t, NewWithRunner(runner, "serial-1").RestoreState(context.Background(), strategy.DeviceState{}))
	require.Empty(t, runner.calls)
}

func TestRotateRefusesUnknownRecoverySettings(t *testing.T) {
	runner := &scriptedRunner{responses: map[string][]byte{}}
	err := NewWithRunner(runner, "serial-1").Actuate(context.Background(), strategy.Actuation{Action: "rotate", Value: "landscape"})
	require.ErrorContains(t, err, "exact raw settings")
	require.NotContains(t, strings.Join(runner.calls, "\n"), "settings put")
}

func TestActuateObservationClipboardAndLogcatVerbsUseExactADBArguments(t *testing.T) {
	var validFrame bytes.Buffer
	require.NoError(t, png.Encode(&validFrame, image.NewRGBA(image.Rect(0, 0, 4, 4))))
	runner := &scriptedRunner{responses: map[string][]byte{
		"adb -s serial-1 exec-out screencap -p":                 validFrame.Bytes(),
		"adb -s serial-1 shell cmd clipboard get":               []byte("copied text\n"),
		"adb -s serial-1 logcat -d -v epoch":                    []byte("08-15 12:00:00.000  1  1 I App: ready\n"),
		"adb -s serial-1 shell date +%s.%N":                     []byte("1755259200.125000000\n"),
		"adb -s serial-1 shell cmd clipboard set 'copied text'": []byte(""),
	}}
	adapter := NewWithRunner(runner, "serial-1")
	var screenshot, clipboard, logs, clock []byte
	require.NoError(t, adapter.Actuate(context.Background(), strategy.Actuation{Action: "screenshot", Output: &screenshot}))
	require.NoError(t, adapter.Actuate(context.Background(), strategy.Actuation{Action: "clipboard-write", Value: "copied text"}))
	require.NoError(t, adapter.Actuate(context.Background(), strategy.Actuation{Action: "clipboard-read", Output: &clipboard}))
	require.NoError(t, adapter.Actuate(context.Background(), strategy.Actuation{Action: "logcat-start"}))
	require.NoError(t, adapter.Actuate(context.Background(), strategy.Actuation{Action: "logcat-stop", Output: &logs}))
	require.NoError(t, adapter.Actuate(context.Background(), strategy.Actuation{Action: "clock-sample", Output: &clock}))
	require.Equal(t, validFrame.Bytes(), screenshot)
	require.Equal(t, []byte("copied text\n"), clipboard)
	require.Contains(t, string(logs), "App: ready")
	require.Contains(t, string(clock), "1755259200.125000000")
	calls := strings.Join(runner.calls, "\n")
	require.Contains(t, calls, "exec-out screencap -p")
	require.Contains(t, calls, "shell cmd clipboard set 'copied text'")
	require.Contains(t, calls, "shell cmd clipboard get")
	require.Contains(t, calls, "logcat -c")
	require.Contains(t, calls, "logcat -d -v epoch")
	require.Contains(t, calls, "shell date +%s.%N")
}

func TestPointerRejectsUnknownGestureBeforeRunner(t *testing.T) {
	runner := &scriptedRunner{}
	adapter := NewWithRunner(runner, "fixture")
	for _, kind := range []string{"pinch", "zoom", "arbitrary"} {
		err := adapter.Actuate(context.Background(), strategy.Actuation{Pointer: &strategy.PointerEvent{Kind: kind, Normalized: true}})
		require.Error(t, err)
	}
	for _, event := range []strategy.Actuation{
		{Action: "pinch"},
		{Key: &strategy.KeyEvent{Key: "HOME BACK"}},
		{Action: "swipe", Value: "1,2,x,4"},
		{Action: "stop", Package: "invalid package name"},
		{Action: "grant-permission", Package: "com.example.fixture", Permission: "unscoped permission"},
	} {
		require.Error(t, adapter.Actuate(context.Background(), event))
	}
	require.Empty(t, runner.calls)
}

func TestNetworkControlInvertsAirplaneModeAndStopsOnFailure(t *testing.T) {
	for _, test := range []struct{ target, radio, airplane string }{
		{"online", "enable", "disable"}, {"offline", "disable", "enable"},
	} {
		for _, failed := range []string{"wifi", "data"} {
			t.Run(test.target+"-"+failed, func(t *testing.T) {
				primary := "adb -s fixture shell svc " + failed + " " + test.radio
				fallback := "adb -s fixture shell cmd connectivity airplane-mode " + test.airplane
				runner := &scriptedRunner{errors: map[string]error{primary: errors.New("unavailable on fixture")}}
				adapter := NewWithRunner(runner, "fixture")
				event := strategy.Actuation{Action: "network", Value: test.target}
				require.NoError(t, adapter.Actuate(context.Background(), event))
				want := []string{primary, fallback}
				if failed == "data" {
					want = append([]string{"adb -s fixture shell svc wifi " + test.radio}, want...)
				}
				require.Equal(t, want, runner.calls)
				runner.errors[fallback] = errors.New("connectivity unavailable")
				runner.calls = nil
				require.Error(t, adapter.Actuate(context.Background(), event))
				require.Equal(t, want, runner.calls)
			})
		}
	}
}
