package surfaces

import (
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/recordings"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/iossimctl"
)

// Exercise simctl's real argument construction through an isolated substitute.
// No simulator, installed Xcode tool, or actual device is accessed.
func TestIOSSimulatorViewerPinsBootedSelectionAndRestrictsInput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture")
	}
	host := strategy.HostOS
	strategy.HostOS = "darwin"
	t.Cleanup(func() { strategy.HostOS = host })
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("SIM_FIXTURE", dir)
	frame, err := fakes.New("fixture", strategy.StatusAvailable, strategy.CapScreenshot).Observe(t.Context())
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "fixture.png"), frame.Bytes, 0600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "xcrun"), []byte(`#!/bin/sh
set -eu
if [ "$*" = "simctl list devices available --json" ]; then
  if [ -f "$SIM_FIXTURE/gone" ]; then
    echo '{"devices":{"iOS 18.0":[{"udid":"other","state":"Booted"}]}}'
  else
    echo '{"devices":{"iOS 18.0":[{"udid":"other","state":"Booted"},{"udid":"selected","state":"Booted","name":"Phone fixture"}]}}'
  fi
elif [ "$1 $2 $3 $4" = "simctl io selected screenshot" ]; then
  /bin/cp "$SIM_FIXTURE/fixture.png" "$5"
elif [ "$1 $2 $3" = "simctl openurl selected" ]; then
  printf '%s\n' "$4" >> "$SIM_FIXTURE/navigated"
else
  exit 2
fi
`), 0700))
	adapter := iossimctl.NewWithUDID("selected")
	_, err = adapter.ForDevice("other").(strategy.Observer).Observe(t.Context())
	require.Error(t, err)
	f := newAdapterFixture(t, adapter)
	inventory := decodeResponse[struct {
		Surfaces []Surface `json:"surfaces"`
	}](t, f.call("alice", "", "", "", 200))
	require.Len(t, inventory.Surfaces, 1)
	target := inventory.Surfaces[0]
	require.Equal(t, "Phone fixture", target.Name)
	require.Equal(t, "emulator", target.Kind)
	require.Equal(t, "ios-simulator", target.DeviceClass)
	require.Equal(t, "ios-simulator", target.Device.OnboardingKind)
	require.ElementsMatch(t, []string{"frame", "input", "navigate", "record"}, target.Capabilities)
	p := "/" + target.ID
	screen := f.call("alice", p+"/frame", "", "", 200)
	require.Equal(t, "2", screen.Header().Get("X-Surface-Frame-Width"))
	_, err = png.Decode(screen.Body)
	require.NoError(t, err)
	lease := decodeResponse[Surface](t, f.call("alice", p+"/claim", "", "{}", 200)).LeaseID
	require.NotEmpty(t, lease)
	const page = `{"url":"https://example.test/path?secret=fixture"}`
	f.call("alice", p+"/input", lease, touch, 409)
	f.call("bob", p+"/navigate", lease, page, 409)
	f.call("alice", p+"/navigate", lease, `{"url":"file:///private"}`, 400)
	f.call("alice", p+"/navigate", lease, `{"operation":"back"}`, 409)
	f.call("alice", p+"/recording/start", lease, "{}", 200)
	f.call("alice", p+"/navigate", lease, page, 200)
	saved := decodeResponse[recordings.Snapshot](t, f.call("alice", p+"/recording/stop", lease, "{}", 200))
	require.Len(t, saved.Events, 1)
	require.Equal(t, "https://example.test/path", saved.Events[0].URL)
	require.True(t, saved.Events[0].Redacted)
	replay := control.Flow{Steps: []control.Step{{ID: "web", Kind: "navigate", Target: "https://example.test/public"}}}
	declaration, err := adapter.Describe(t.Context())
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"observe", "wait", "navigate", "screenshot", "assert-frame-different"}, strategy.ExecutableStepKinds(adapter, declaration))
	for _, kind := range []string{"swipe", "key", "tap", "text", "screen", "semantic-target"} {
		report := f.native.Validate(t.Context(), control.Flow{Steps: []control.Step{{ID: "wrong", Kind: kind}}}, target.ID)
		require.False(t, report.Runnable, kind)
	}
	require.True(t, f.native.Validate(t.Context(), replay, target.ID).Runnable)
	_, err = f.native.RunWithLeaseConfirmed(t.Context(), replay, target.ID, "workbench:alice", "", true)
	require.Error(t, err, "the live lease protects the selected simulator")
	f.call("alice", p+"/release", lease, "{}", 204)
	result, err := f.native.RunWithLeaseConfirmed(t.Context(), replay, target.ID, "workbench:alice", "", true)
	require.NoError(t, err)
	require.Equal(t, "passed", result.Disposition, "%+v", result.Chapters)
	// The simulator can compare two observations without acquiring touch or
	// keyboard support. This fixture returns the same pixels on both reads.
	compare := control.Flow{Steps: []control.Step{
		{ID: "before", Kind: "observe"},
		{ID: "after", Kind: "observe"},
		{ID: "changed", Kind: "assert-frame-different"},
	}}
	require.True(t, f.native.Validate(t.Context(), compare, target.ID).Runnable)
	result, err = f.native.RunWithLeaseConfirmed(t.Context(), compare, target.ID, "workbench:alice", "", true)
	require.NoError(t, err)
	require.Equal(t, "failed", result.Disposition)
	require.NotEmpty(t, result.Chapters)
	require.Contains(t, result.Chapters[len(result.Chapters)-1].Message, "identical")
	lease = decodeResponse[Surface](t, f.call("alice", p+"/claim", "", "{}", 200)).LeaseID
	require.NoError(t, os.WriteFile(filepath.Join(dir, "gone"), nil, 0600))
	f.call("alice", p+"/navigate", lease, page, 503)
	f.call("alice", p+"/frame", "", "", 503)
	f.call("alice", p+"/release", lease, "{}", 204)
	f.call("alice", p+"/navigate", lease, page, 409)
	got, err := os.ReadFile(filepath.Join(dir, "navigated"))
	require.NoError(t, err)
	require.Equal(t, "https://example.test/path?secret=fixture\nhttps://example.test/public\n", string(got))
}
