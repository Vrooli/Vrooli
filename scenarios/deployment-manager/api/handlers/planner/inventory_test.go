package planner

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestInventoryOnlySuggestsReachableAppTargets(t *testing.T) {
	now := time.Now()
	raw := []byte(`{"id":"d1","model":"Pixel","strategy_id":"android-adb","kind":"emulator","status":"available","capabilities":[{"name":"app-lifecycle","status":"available"}]}`)
	var source observation
	require.NoError(t, json.Unmarshal(raw, &source))
	source.Observed = now
	device, ok := source.device(now)
	require.True(t, ok)
	require.Equal(t, Device{ID: "d1", Platform: "android", Name: "Pixel", Kind: "emulator", Status: "available"}, device)
	for _, tt := range []struct {
		change func(*observation)
		status string
	}{
		{func(o *observation) { o.Health = "degraded" }, "degraded"},
		{func(o *observation) { o.Status = "busy" }, "busy"},
		{func(o *observation) { o.Observed = now.Add(-time.Hour) }, "stale"},
		{func(o *observation) { o.Class = "tv" }, "unsupported"},
		{func(o *observation) { o.Capabilities = nil }, "unverified"},
	} {
		row := source
		tt.change(&row)
		view, ok := row.device(now)
		require.True(t, ok)
		require.Equal(t, tt.status, view.Status)
	}
	source.Strategy = ""
	source.Onboarding = "ios-simulator"
	simulator, ok := source.device(now)
	require.True(t, ok)
	require.Equal(t, "ios", simulator.Platform)
	source.Onboarding = "google-tv"
	_, ok = source.device(now)
	require.False(t, ok)
}

func TestSelectionRechecksCoverageAgainstCurrentInventory(t *testing.T) {
	devices := []Device{{ID: "d1", Platform: "android", Status: "available"}, {ID: "d2", Platform: "android", Status: "busy"}}
	platforms := []string{"windows", "android"}
	selected := map[string][]string{"android": {"d1"}}
	gaps, err := validate(platforms, selected, devices)
	require.NoError(t, err)
	require.Equal(t, []string{"windows"}, gaps)
	gaps, err = validate(platforms, nil, nil)
	require.NoError(t, err)
	require.Equal(t, platforms, gaps)
	_, err = validate(platforms, selected, nil)
	require.Error(t, err, "a disappeared device requires review")
	for _, bad := range []map[string][]string{
		{"android": {"d2"}}, {"android": {"d1", "d1"}}, {"windows": {"d1"}}, {"ios": {"d1"}},
	} {
		_, err = validate(platforms, bad, devices)
		require.Error(t, err)
	}
	for _, bad := range [][]string{nil, {"linux", "linux"}, {"unknown"}} {
		_, err = validate(bad, nil, nil)
		require.Error(t, err)
	}
}

func TestAutomaticChecksRequireLocalAndroidAVDIdentity(t *testing.T) {
	now := time.Now()
	id := "emulator-avd-0123456789abcdef0123456789abcdef"
	source := observation{ID: id, Serial: id, Kind: "emulator", Strategy: "android-adb", Transport: "usb", TransportKind: "adb", Status: "available", Observed: now, Capabilities: []capability{{"app-lifecycle", "available"}, {"input", "available"}, {"native-recording", "available"}}}
	d, ok := source.device(now)
	require.True(t, ok && d.Automatic)
	for _, change := range []func(*observation){
		func(o *observation) { o.ID = "emulator-5554" },
		func(o *observation) { o.Serial = "another" },
		func(o *observation) { o.Kind = "physical" },
		func(o *observation) { o.Capabilities = o.Capabilities[:2] },
		func(o *observation) { o.Status = "busy" },
		func(o *observation) { o.Host = "remote" },
		func(o *observation) { o.Transport = "bridge" },
		func(o *observation) { o.Observed = now.Add(-time.Hour) },
	} {
		candidate := source
		change(&candidate)
		d, _ = candidate.device(now)
		require.False(t, d.Automatic)
	}
}
