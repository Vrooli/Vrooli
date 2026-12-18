package androidadb

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSelectedADBInventorySkipsUnrelatedHardwareBeforeAnyProbe(t *testing.T) {
	runner := &scriptedRunner{responses: map[string][]byte{
		"adb devices -l": []byte("List of devices attached\nother-device device model:Private\n192.0.2.7:5555 device model:Other\nselected device model:Approved\n"),
		"adb -s selected shell getprop ro.build.version.release": []byte("16"),
	}}
	adapter := newAdapter(runner, "").ForInventoryEndpoint("selected", "selected")
	devices, err := adapter.Enumerate(t.Context())
	require.NoError(t, err)
	require.Len(t, devices, 1)
	require.Equal(t, "selected", devices[0].Serial)
	require.Equal(t, "16", devices[0].OSVersion)
	require.NotContains(t, strings.Join(runner.calls, " "), "other-device")
	require.NotContains(t, strings.Join(runner.calls, " "), "192.0.2.7")
}

func TestSelectedADBInventoryVerifiesIdentityBeforeProbingReusedAddress(t *testing.T) {
	runner := &scriptedRunner{responses: map[string][]byte{
		"adb devices -l": []byte("List of devices attached\n192.0.2.7:5555 device model:Different\n"),
		"adb -s 192.0.2.7:5555 shell getprop ro.serialno": []byte("different-serial"),
	}}
	base := newAdapter(runner, "")
	_, err := base.DescribeInventory(t.Context())
	require.NoError(t, err)
	adapter := base.ForInventoryEndpoint("192.0.2.7:5555", "saved-serial")
	_, err = adapter.DescribeInventory(t.Context())
	require.NoError(t, err)
	require.Empty(t, runner.calls)
	devices, err := adapter.Enumerate(t.Context())
	require.NoError(t, err)
	require.Empty(t, devices)
	require.Equal(t, []string{"adb devices -l", "adb -s 192.0.2.7:5555 shell getprop ro.serialno"}, runner.calls)
}
