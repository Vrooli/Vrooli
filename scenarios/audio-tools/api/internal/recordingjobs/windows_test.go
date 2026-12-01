package recordingjobs

import (
	"bytes"
	"context"
	"encoding/binary"
	"testing"

	"audio-tools/internal/audioformat"
	"github.com/stretchr/testify/require"
)

func TestCheckpointWindowsCoverEverySampleAndNeverForceACut(t *testing.T) {
	engine := audioformat.New()
	const recordingSamples = 82 * sampleRate
	pcm := make([]byte, recordingSamples*sampleBytes)
	for position := 0; position < len(pcm); position += sampleBytes {
		binary.LittleEndian.PutUint16(pcm[position:], 1000)
	}
	ctx := context.Background()
	visit := func(Window) error {
		t.Error("continuous audio was cut without a quiet boundary")
		return nil
	}
	err := DecodeWindows(ctx, engine, audioformat.CodecPCMS16LE, bytes.NewReader(pcm), visit)
	require.ErrorIs(t, err, ErrNoQuietBoundary)
	clear(pcm[59*sampleRate*sampleBytes : 61*sampleRate*sampleBytes])
	var output []byte
	var ends []int64
	err = DecodeWindows(ctx, engine, audioformat.CodecPCMS16LE, bytes.NewReader(pcm), func(window Window) error {
		require.EqualValues(t, len(output)/sampleBytes, window.StartSample)
		ends = append(ends, window.EndSample)
		output = append(output, window.Audio...)
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, []int64{60 * sampleRate, recordingSamples}, ends)
	require.Equal(t, pcm, output)
	err = DecodeWindows(ctx, engine, audioformat.CodecPCMS16LE, bytes.NewReader([]byte{1}), visit)
	require.ErrorIs(t, err, ErrInvalidPCM)
}
