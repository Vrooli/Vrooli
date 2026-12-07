package desktopvideo

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVP8EncoderReusesProcessAndReopensForResize(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg unavailable")
	}
	var encoder VP8Encoder
	defer encoder.Close()
	frame := make([]byte, 64*48*4)
	first, err := encoder.EncodeRGBA(context.Background(), 64, 48, frame)
	require.NoError(t, err)
	require.NotEmpty(t, first)
	require.Zero(t, first[0]&1, "each frame must be independently decodable")
	process := encoder.cmd.Process.Pid
	second, err := encoder.EncodeRGBA(context.Background(), 64, 48, frame)
	require.NoError(t, err)
	require.NotEmpty(t, second)
	require.Zero(t, second[0]&1)
	require.Equal(t, process, encoder.cmd.Process.Pid)
	resized, err := encoder.EncodeRGBA(context.Background(), 80, 48, make([]byte, 80*48*4))
	require.NoError(t, err)
	require.NotEmpty(t, resized)
	require.NotEqual(t, process, encoder.cmd.Process.Pid)
	encoder.Reset()
	require.Nil(t, encoder.cmd)
	_, err = encoder.EncodeRGBA(context.Background(), 64, 48, frame)
	require.NoError(t, err)
	require.NoError(t, encoder.Close())
	_, err = encoder.EncodeRGBA(context.Background(), 64, 48, frame)
	require.ErrorIs(t, err, ErrEncode)
}

func TestVP8EncoderRejectsInvalidOrCanceledFrames(t *testing.T) {
	var encoder VP8Encoder
	defer encoder.Close()
	_, err := encoder.EncodeRGBA(context.Background(), 64, 48, []byte{1})
	require.ErrorIs(t, err, ErrEncode)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = encoder.EncodeRGBA(ctx, 64, 48, make([]byte, 64*48*4))
	require.True(t, errors.Is(err, ErrEncode) || errors.Is(err, context.Canceled))
	require.Nil(t, encoder.cmd)
}

func TestVP8EncoderFramesDecodeIndependently(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg unavailable")
	}
	var encoder VP8Encoder
	defer encoder.Close()
	for _, color := range []byte{0, 255} {
		frame := bytes.Repeat([]byte{color, color, color, 255}, 64*48)
		payload, err := encoder.EncodeRGBA(context.Background(), 64, 48, frame)
		require.NoError(t, err)
		var container bytes.Buffer
		header := make([]byte, 32)
		copy(header, "DKIF")
		binary.LittleEndian.PutUint16(header[6:8], 32)
		copy(header[8:12], "VP80")
		binary.LittleEndian.PutUint16(header[12:14], 64)
		binary.LittleEndian.PutUint16(header[14:16], 48)
		binary.LittleEndian.PutUint32(header[16:20], 30)
		binary.LittleEndian.PutUint32(header[20:24], 1)
		binary.LittleEndian.PutUint32(header[24:28], 1)
		container.Write(header)
		var packet [12]byte
		binary.LittleEndian.PutUint32(packet[:4], uint32(len(payload)))
		container.Write(packet[:])
		container.Write(payload)
		cmd := exec.Command("ffmpeg", "-v", "error", "-f", "ivf", "-i", "pipe:0", "-frames:v", "1", "-f", "rawvideo", "-pix_fmt", "gray", "pipe:1")
		cmd.Stdin = &container
		decoded, err := cmd.Output()
		require.NoError(t, err)
		require.Len(t, decoded, 64*48)
		if color == 0 {
			require.Less(t, int(decoded[0]), 24)
		} else {
			require.Greater(t, int(decoded[0]), 230)
		}
	}
}
