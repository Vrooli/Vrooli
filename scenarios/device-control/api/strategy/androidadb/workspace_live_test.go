package androidadb

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOlderSelectedAndroidRoutesUseFramedWorkspaceCapture(t *testing.T) {
	for _, test := range []struct {
		name, serial, endpoint, sdk string
		want                        bool
	}{
		{name: "older USB", serial: "phone", sdk: "29\n", want: true},
		{name: "older wireless", serial: "phone", endpoint: "192.0.2.1:5555", sdk: "29\n", want: true},
		{name: "Android 11 TV", serial: "tv", endpoint: "192.0.2.1:5555", sdk: "30\n", want: true},
		{name: "modern wireless", serial: "phone", endpoint: "192.0.2.1:5555", sdk: "31\n"},
		{name: "modern USB", serial: "phone", sdk: "35\n"},
		{name: "unknown SDK", serial: "phone", sdk: "unavailable"},
	} {
		t.Run(test.name, func(t *testing.T) {
			selector := test.serial
			if test.endpoint != "" {
				selector = test.endpoint
			}
			runner := &scriptedRunner{responses: map[string][]byte{
				"adb -s " + selector + " shell getprop ro.build.version.sdk": []byte(test.sdk),
			}}
			adapter := NewWithRunner(runner, test.serial)
			if test.endpoint != "" {
				adapter = adapter.RestoreWireless(test.endpoint).(*Adapter)
			}
			require.Equal(t, test.want, adapter.useFramedWorkspaceCapture(context.Background()))
		})
	}
}

func TestReadWorkspaceRGBFrameStopsAtExplicitFrameBoundary(t *testing.T) {
	const width, height = 3, 2
	pixels := bytes.Repeat([]byte{100, 111, 122}, width*height)
	var packets bytes.Buffer
	packet := append(binary.LittleEndian.AppendUint32(nil, uint32(len(pixels)+16)),
		[]byte{width, 0, 0, 0, height, 0, 0, 0, width * 3, 0, 0, 0, 3, 0, 0, 0}...)
	packet = append(packet, pixels...)
	packets.Write(packet)
	packets.Write(packet)

	frame := make([]byte, len(pixels))
	require.NoError(t, readWorkspaceRGBFrame(&packets, width, height, frame))
	require.Equal(t, pixels, frame)
	require.Equal(t, len(packet), packets.Len())

	prefixed := io.MultiReader(strings.NewReader("Init wrapper sys mutex successful. Pid:5981\n"), bytes.NewReader(packet))
	output, err := workspaceRecorderOutput(prefixed)
	require.NoError(t, err)
	require.NoError(t, readWorkspaceRGBFrame(output, width, height, frame))
	require.Equal(t, pixels, frame)

	for _, field := range []int{0, 4, 8, 12, 16} {
		bad := bytes.Clone(packet)
		bad[field]++
		require.ErrorIs(t, readWorkspaceRGBFrame(bytes.NewReader(bad), width, height, frame), ErrWorkspaceLiveCaptureUnavailable)
	}
	require.ErrorIs(t, readWorkspaceRGBFrame(bytes.NewReader(packet[:len(packet)-1]), width, height, frame), ErrWorkspaceLiveCaptureUnavailable)
}

func TestWorkspaceRecorderOutputPreservesAnnexBPayload(t *testing.T) {
	payload := []byte{0, 0, 0, 1, 0x67, 0x42}
	for _, preamble := range []string{"", "Init wrapper sys mutex successful. Pid:5981\r\n"} {
		output, err := workspaceRecorderOutput(io.MultiReader(strings.NewReader(preamble), bytes.NewReader(payload)))
		require.NoError(t, err)
		data, err := io.ReadAll(output)
		require.NoError(t, err)
		require.Equal(t, payload, data)
	}
	for _, preamble := range []string{"Invalid recorder output\n", workspaceRecorderVendorPrefix + strings.Repeat("1", 80) + "\n"} {
		_, err := workspaceRecorderOutput(strings.NewReader(preamble))
		require.ErrorIs(t, err, ErrWorkspaceLiveCaptureUnavailable)
	}
}
