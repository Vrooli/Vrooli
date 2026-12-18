package androidadb

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func TestAccessibilityStateIsExactReadOnlyConfigurationNotBindingProof(t *testing.T) {
	for _, tc := range []struct {
		name, master, list  string
		configured, enabled bool
	}{
		{"enabled", "1", "com.other/.Service:com.example/.HomeService", true, true},
		{"global-off", "0", "com.example/com.example.HomeService", true, false},
		{"prefix-collision", "1", "com.example/com.example.HomeServiceOther", false, false},
		{"none", "0", "null", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &scriptedRunner{responses: map[string][]byte{
				"adb -s tv shell am get-current-user":                                          []byte("10"),
				"adb -s tv shell settings --user 10 get secure accessibility_enabled":          []byte(tc.master),
				"adb -s tv shell settings --user 10 get secure enabled_accessibility_services": []byte(tc.list),
			}}
			result, err := NewWithRunner(r, "tv").AppLifecycle(context.Background(), strategy.AppLifecycleRequest{Operation: "accessibility-state", Package: "com.example", Value: ".HomeService"})
			require.NoError(t, err)
			require.Equal(t, tc.configured, *result.ServiceConfigured)
			require.Equal(t, tc.enabled, *result.ServiceEnabled)
			require.Equal(t, "10", result.AndroidUser)
			require.Contains(t, result.Reason, "runtime binding")
			for _, forbidden := range []string{" put ", "keyevent", "start", "screencap", "uiautomator", "getevent"} {
				require.NotContains(t, strings.Join(r.calls, "\n"), forbidden)
			}
			require.Nil(t, result.ServiceBound, "an absent runtime dump must preserve unknown binding")
			require.Empty(t, result.Diagnostic, "private dump and other service identities must not be returned")
		})
	}
}

func TestAccessibilityStateRejectsUnknownConfigurationAndUnsafeClass(t *testing.T) {
	r := &scriptedRunner{responses: map[string][]byte{"adb -s tv shell am get-current-user": []byte("0"), "adb -s tv shell settings --user 0 get secure accessibility_enabled": []byte("unknown")}}
	result, err := NewWithRunner(r, "tv").AppLifecycle(context.Background(), strategy.AppLifecycleRequest{Operation: "accessibility-state", Package: "com.example", Value: ".HomeService"})
	require.Error(t, err)
	require.Nil(t, result.ServiceEnabled)
	r.calls = nil
	_, err = NewWithRunner(r, "tv").AppLifecycle(context.Background(), strategy.AppLifecycleRequest{Operation: "accessibility-state", Package: "com.example", Value: ".HomeService;reboot"})
	require.Error(t, err)
	require.Empty(t, r.calls)
}

type accessibilitySettingsRunner struct {
	master string
	list   string
	calls  []string
}

func (r *accessibilitySettingsRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	call := strings.Join(append([]string{name}, args...), " ")
	r.calls = append(r.calls, call)
	for len(args) > 0 && args[0] != "shell" {
		args = args[1:]
	}
	if len(args) > 0 {
		args = args[1:]
	}
	switch strings.Join(args, " ") {
	case "am get-current-user":
		return []byte("0"), nil
	case "settings --user 0 get secure accessibility_enabled":
		return []byte(r.master), nil
	case "settings --user 0 get secure enabled_accessibility_services":
		return []byte(r.list), nil
	case "settings --user 0 put secure accessibility_enabled 1":
		r.master = "1"
		return nil, nil
	}
	if len(args) >= 7 && strings.Join(args[:6], " ") == "settings --user 0 put secure enabled_accessibility_services" {
		r.list = strings.Join(args[6:], " ")
		return nil, nil
	}
	return nil, nil
}

func TestAccessibilityEnablePreservesServicesAndReadsBack(t *testing.T) {
	runner := &accessibilitySettingsRunner{master: "0", list: "com.other/com.other.Service"}
	result, err := NewWithRunner(runner, "tv").AppLifecycle(context.Background(), strategy.AppLifecycleRequest{Operation: "accessibility-enable", Package: "com.vrooli.portal.tv.home", Value: "com.vrooli.portal.tv.HomeOverrideService"})
	require.NoError(t, err)
	require.Equal(t, strategy.StatusAvailable, result.Status)
	require.Equal(t, "accessibility_enabled", result.Outcome)
	require.Equal(t, "com.vrooli.portal.tv.home/com.vrooli.portal.tv.HomeOverrideService", result.ServiceComponent)
	require.True(t, *result.ServiceConfigured)
	require.True(t, *result.ServiceEnabled)
	require.Equal(t, "com.other/com.other.Service:com.vrooli.portal.tv.home/com.vrooli.portal.tv.HomeOverrideService", runner.list)
	require.Equal(t, "1", runner.master)
	require.Contains(t, strings.Join(runner.calls, "\n"), "settings --user 0 put secure enabled_accessibility_services com.other/com.other.Service:com.vrooli.portal.tv.home/com.vrooli.portal.tv.HomeOverrideService")
}

func TestAccessibilityEnableRejectsUnsafeComponentBeforeChangingSettings(t *testing.T) {
	runner := &accessibilitySettingsRunner{master: "0", list: "null"}
	_, err := NewWithRunner(runner, "tv").AppLifecycle(context.Background(), strategy.AppLifecycleRequest{Operation: "accessibility-enable", Package: "com.example", Value: ".Service;reboot"})
	require.Error(t, err)
	require.Empty(t, runner.calls)
	require.NotContains(t, strings.Join(runner.calls, "\n"), " put ")
}
