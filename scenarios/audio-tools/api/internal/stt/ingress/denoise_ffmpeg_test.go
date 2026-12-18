package ingress_test

import (
	"context"
	"encoding/binary"
	"testing"
	"time"

	"audio-tools/internal/ai/sttchain"
	"audio-tools/internal/audioformat"
	"audio-tools/internal/stt/ingress"

	"github.com/stretchr/testify/require"
)

func TestDefaultDenoisePreservesCoordinatesAndDrainsTail(t *testing.T) {
	engine := audioformat.New()
	if !engine.HasFfmpeg() {
		t.Skip("FFmpeg is required for the denoise timeline check")
	}
	const samples = 16_037 // Exercise EOF between afftdn's analysis-frame boundaries.
	const chunkBytes = 1600
	markers := []int{2_000, 8_000, samples - 120}
	pcm := make([]byte, samples*2)
	for _, offset := range markers {
		binary.LittleEndian.PutUint16(pcm[offset*2:], 20_000)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	in := make(chan sttchain.AudioChunk, (len(pcm)+chunkBytes-1)/chunkBytes)
	out, cleanup, err := (ingress.DenoiseEnhancer{Runner: engine}).Process(ctx, in)
	require.NoError(t, err)
	defer cleanup()
	filtered := make([]byte, 0, len(pcm))
	// Deliver only 100 ms and leave stdin open. Format probing previously
	// withheld all output until roughly two seconds of input or EOF.
	in <- sttchain.AudioChunk{Audio: pcm[:chunkBytes]}
	in <- sttchain.AudioChunk{Audio: pcm[chunkBytes : 2*chunkBytes]}
	select {
	case first := <-out:
		require.NotEmpty(t, first.Audio)
		filtered = append(filtered, first.Audio...)
	case <-ctx.Done():
		t.Fatal("denoise withheld all output until more input or EOF")
	}
	for start := 2 * chunkBytes; start < len(pcm); start += chunkBytes {
		in <- sttchain.AudioChunk{Audio: pcm[start:min(start+chunkBytes, len(pcm))]}
	}
	close(in)
	for chunk := range out {
		filtered = append(filtered, chunk.Audio...)
	}
	require.NoError(t, ctx.Err())
	require.Len(t, filtered, len(pcm))
	var peaks []int
	for offset := 0; offset < samples; offset++ {
		value := int16(binary.LittleEndian.Uint16(filtered[offset*2:]))
		if value > 1000 || value < -1000 {
			peaks = append(peaks, offset)
		}
	}
	require.Equal(t, markers, peaks)
}
