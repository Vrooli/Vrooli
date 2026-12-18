package androidadb

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/identity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func TestAVDIdentityFollowsInstallationAndPinsControl(t *testing.T) {
	runner := &scriptedRunner{responses: map[string][]byte{}}
	adapter := NewWithRunner(runner, "")
	setAVD := func(endpoint, transport, path, installation string) {
		runner.responses["adb devices -l"] = []byte("List of devices attached\n" + endpoint + " device transport_id:" + transport + "\n")
		runner.responses["adb -s "+endpoint+" emu avd path"] = []byte(path + "\r\nOK\r\n")
		runner.responses["adb -t "+transport+" shell getprop ro.boot.qemu.avd_name; getprop ro.build.version.release; settings --user 0 get secure android_id"] = []byte("Pixel\n16\n" + installation + "\n")
	}
	setAVD("emulator-5554", "1", "/fixtures/Pixel.avd", "0123456789abcdef")
	devices, err := adapter.Enumerate(t.Context())
	require.NoError(t, err)
	first := requireSingleAVD(t, devices)
	require.Equal(t, "emulator-5554", first.Endpoint)
	require.Equal(t, "Pixel", first.Model)
	require.Equal(t, "16", first.OSVersion)
	scoped := adapter.ForDevice(first.Serial).(*Adapter)

	setAVD("emulator-5556", "2", "/fixtures/Pixel.avd", "0123456789abcdef")
	devices, err = adapter.Enumerate(t.Context())
	require.NoError(t, err)
	second := requireSingleAVD(t, devices)
	require.Equal(t, first.ID, second.ID)
	require.Equal(t, "emulator-5556", second.Endpoint)
	require.NoError(t, scoped.RestartDevice(t.Context()))
	require.Contains(t, runner.calls, "adb -t 2 reboot")

	setAVD("emulator-5556", "3", "/copy/Pixel.avd", "0123456789abcdef")
	devices, err = adapter.Enumerate(t.Context())
	require.NoError(t, err)
	require.NotEqual(t, first.ID, requireSingleAVD(t, devices).ID)
	require.ErrorContains(t, scoped.RestartDevice(t.Context()), "offline or unverified")
	require.NotContains(t, runner.calls, "adb -t 3 reboot")
	require.NotContains(t, runner.calls, "adb -s emulator-5556 reboot")

	setAVD("emulator-5556", "4", "/fixtures/Pixel.avd", "fedcba9876543210")
	devices, err = adapter.Enumerate(t.Context())
	require.NoError(t, err)
	require.NotEqual(t, first.ID, requireSingleAVD(t, devices).ID)
	require.ErrorContains(t, scoped.RestartDevice(t.Context()), "offline or unverified")

	setAVD("emulator-5554", "1", "/fixtures/Pixel.avd", "0123456789abcdef")
	setAVD("emulator-5556", "2", "/fixtures/Pixel.avd", "0123456789abcdef")
	runner.responses["adb devices -l"] = []byte("emulator-5554 device transport_id:1\nemulator-5556 device transport_id:2\n")
	devices, err = adapter.Enumerate(t.Context())
	require.NoError(t, err)
	require.Empty(t, devices)
	require.ErrorContains(t, scoped.RestartDevice(t.Context()), "matched multiple transports")

	setAVD("emulator-5556", "5", "/fixtures/Pixel.avd", "null")
	devices, err = adapter.Enumerate(t.Context())
	require.NoError(t, err)
	require.Empty(t, devices)
}

func requireSingleAVD(t *testing.T, devices []strategy.Device) strategy.Device {
	t.Helper()
	require.Len(t, devices, 1)
	device := devices[0]
	require.True(t, identity.IsAndroidAVD(device.ID))
	require.Equal(t, device.ID, device.Serial)
	require.Equal(t, string(identity.AndroidAVD), device.IdentityKind)
	return device
}

func TestPrivateGuestUsesOnlyItsFirstVerifiedTransport(t *testing.T) {
	const home = "/tmp/agent-avd-fixture"
	const id = "emulator-avd-0123456789abcdef0123456789abcdef"
	base := NewIsolatedGuest("40561", home, "emulator-5586")
	runner := base.runner.(commandRunner)
	guest := runner.guest
	pick := func(id string) (string, error) {
		return base.ForDevice(id).(*Adapter).runner.(avdRunner).transport(t.Context())
	}
	_, err := pick(id)
	require.Error(t, err)
	require.False(t, guest.bind("agent-avd-other", home+"/agent-avd-fixture.avd", id, "1"))
	require.False(t, guest.bind("agent-avd-fixture", "/tmp/other/agent-avd-fixture.avd", id, "1"))
	require.True(t, guest.bind("agent-avd-fixture", home+"/agent-avd-fixture.avd", id, "2"))
	require.False(t, guest.bind("agent-avd-fixture", home+"/agent-avd-fixture.avd", id, "3"))
	require.False(t, guest.bind("agent-avd-fixture", home+"/agent-avd-fixture.avd", id+"0", "2"))
	connection, err := pick(id)
	require.NoError(t, err)
	require.Equal(t, "2", connection)
	_, err = pick("emulator-avd-0123456789abcdef0123456789abcdee")
	require.Error(t, err)
	scoped, err := base.ForDevice(id).(*Adapter).ForWorkspaceOperation(t.Context())
	require.NoError(t, err)
	require.True(t, scoped.useFramedWorkspaceCapture(t.Context()))
	require.False(t, base.ForDevice(id).(*Adapter).useFramedWorkspaceCapture(t.Context()))
	configured := NewWithRunner(avdRunner{Runner: commandRunner{}, identity: id, pinnedTransport: "2"}, id)
	require.False(t, configured.useFramedWorkspaceCapture(t.Context()))
	cmd, err := scoped.runner.(avdRunner).stream(t.Context(), "adb", "-s", id, "exec-out", "screencap", "-p")
	require.NoError(t, err)
	require.Equal(t, home, cmd.Dir)
	// The binary is resolved through the host-tool resolver, so assert on the
	// basename and the transport flags rather than the literal "adb".
	require.Equal(t, "adb", filepath.Base(cmd.Args[0]))
	require.Equal(t, []string{"-H", "127.0.0.1", "-P", "40561", "-t", "2", "exec-out", "screencap", "-p"}, cmd.Args[1:])
}
