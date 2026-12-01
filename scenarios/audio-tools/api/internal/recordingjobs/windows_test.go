package recordingjobs

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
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

func TestIndexedRecordingWindowsRespectSourceExtentAndTerminalClock(t *testing.T) {
	t.Parallel()
	engine := audioformat.New()
	source := []byte{1, 0, 2, 0, 3, 0}
	failVisit := func(Window) error {
		t.Fatal("unexpected decode window")
		return nil
	}
	for _, tc := range []struct {
		name      string
		size      int64
		resume    int64
		wantError error
	}{
		{"empty source", 0, 0, ErrEmptyRecording},
		{"odd source", 5, 2, ErrInvalidPCM},
		{"beyond end", 6, 4, ErrCheckpointOffset},
		{"recording limit includes skipped prefix", (maxRecordingSamples + 1) * sampleBytes, maxRecordingSamples, ErrRecordingLength},
		{"terminal checkpoint", 6, 3, nil},
		{"unexpected source EOF", 8, 2, io.ErrUnexpectedEOF},
	} {
		t.Run(tc.name, func(t *testing.T) {
			section := io.NewSectionReader(bytes.NewReader(source), 0, tc.size)
			require.ErrorIs(t, DecodeIndexedPCMWindows(t.Context(), engine, section, tc.resume, failVisit), tc.wantError)
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	section := io.NewSectionReader(bytes.NewReader(source), 0, int64(len(source)))
	require.ErrorIs(t, DecodeIndexedPCMWindows(ctx, engine, section, 3, failVisit), context.Canceled)
}
