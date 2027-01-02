package ingress_test

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"audio-tools/internal/stt/chain"
	"audio-tools/internal/stt/ingress"
	"audio-tools/testsupport/stt/ingress/mocks"
)

func TestDefaultExtractionWindowMeetsSpeakerVerificationMinimum(t *testing.T) {
	// Canonical PCM is 32,000 bytes per second. The speaker resource rejects
	// streaming windows shorter than its 1 s minimum; the default includes
	// 500 ms of headroom for pauses inside the window.
	require.Equal(t, 48_000, ingress.DefaultExtractionWindowBytes)
}

func TestExtractionEnhancerUsesVerificationSizedWindows(t *testing.T) {
	ext := &mocks.FakeTargetExtractor{}
	enh := ingress.ExtractionEnhancer{Extractor: ext}

	pcm := bytes.Repeat([]byte{1, 0}, ingress.DefaultExtractionWindowBytes)
	out, cleanup, err := enh.Process(context.Background(), feed(pcm))
	require.NoError(t, err)
	defer cleanup()
	drain(t, out)

	require.Equal(t, [][]byte{
		pcm[:ingress.DefaultExtractionWindowBytes],
		pcm[ingress.DefaultExtractionWindowBytes:],
	}, ext.Windows)
}

// TestExtractionEnhancer_WindowsAndPassesThroughCleaned proves the enhancer
// chops the stream into fixed windows, runs each through the extractor, flushes
// a short final tail on close, and forwards the cleaned PCM.
func TestExtractionEnhancer_WindowsAndPassesThroughCleaned(t *testing.T) {
	ext := &mocks.FakeTargetExtractor{} // identity transform
	enh := ingress.ExtractionEnhancer{Extractor: ext, WindowBytes: 4}

	in := feed([]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10})
	out, cleanup, err := enh.Process(context.Background(), in)
	require.NoError(t, err)
	defer cleanup()

	got := drain(t, out)
	require.Equal(t, []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}, bytes.Join(got, nil), "identity extractor reconstructs the stream")

	// 2 full 4-byte windows + a 2-byte tail flushed on close.
	require.Equal(t, [][]byte{{1, 2, 3, 4}, {5, 6, 7, 8}, {9, 10}}, ext.Windows)
}

// TestExtractionEnhancer_CleanedAudioReplacesInput proves the cleaned PCM the
// extractor returns is what flows downstream — extraction substitutes audio
// before recognition (the whole point of an ingress stage vs the egress gate).
func TestExtractionEnhancer_CleanedAudioReplacesInput(t *testing.T) {
	ext := &mocks.FakeTargetExtractor{Transform: func(pcm []byte) []byte {
		// Return a distinct, same-length "isolated" signal.
		cleaned := make([]byte, len(pcm))
		for i := range cleaned {
			cleaned[i] = 0xAA
		}
		return cleaned
	}}
	enh := ingress.ExtractionEnhancer{Extractor: ext, WindowBytes: 4}

	out, cleanup, err := enh.Process(context.Background(), feed([]byte{1, 2, 3, 4}))
	require.NoError(t, err)
	defer cleanup()

	got := bytes.Join(drain(t, out), nil)
	require.Equal(t, []byte{0xAA, 0xAA, 0xAA, 0xAA}, got, "downstream sees the cleaned audio, not the original mixture")
}

// TestExtractionEnhancer_ErrorDegradesToPassthrough proves a per-window
// extractor failure does not drop the utterance — the original window passes
// through unmodified so recognition still happens (degraded, not lost).
func TestExtractionEnhancer_ErrorDegradesToPassthrough(t *testing.T) {
	ext := &mocks.FakeTargetExtractor{Err: errors.New("resource down")}
	enh := ingress.ExtractionEnhancer{Extractor: ext, WindowBytes: 4}

	out, cleanup, err := enh.Process(context.Background(), feed([]byte{1, 2, 3, 4, 5, 6, 7, 8}))
	require.NoError(t, err)
	defer cleanup()

	require.Equal(t, []byte{1, 2, 3, 4, 5, 6, 7, 8}, bytes.Join(drain(t, out), nil), "failed extraction passes the original audio through")
}

// TestExtractionEnhancer_CtxCancelClosesOutput proves cancellation tears down
// the pump and closes the output channel (no goroutine leak).
func TestExtractionEnhancer_CtxCancelClosesOutput(t *testing.T) {
	ext := &mocks.FakeTargetExtractor{}
	enh := ingress.ExtractionEnhancer{Extractor: ext, WindowBytes: 4}

	ctx, cancel := context.WithCancel(context.Background())
	in := make(chan sttchain.AudioChunk) // never closes
	out, cleanup, err := enh.Process(ctx, in)
	require.NoError(t, err)
	defer cleanup()

	cancel()
	// Output channel must close once the context is cancelled.
	for range out { //nolint:revive // draining until close
	}
}

func TestExtractionSkipsOnlyDigitalSilence(t *testing.T) {
	ext := &mocks.FakeTargetExtractor{Err: errors.New("no speaker match")}
	enh := ingress.ExtractionEnhancer{Extractor: ext, WindowBytes: 4}
	out, cleanup, err := enh.Process(t.Context(), feed([]byte{0, 0, 0, 0, 0, 0, 1, 0, 0, 0}))
	require.NoError(t, err)
	defer cleanup()
	var pcm []byte
	var degraded []bool
	for chunk := range out {
		pcm = append(pcm, chunk.Audio...)
		degraded = append(degraded, chunk.ExtractionFailed)
	}
	require.Equal(t, []byte{0, 0, 0, 0, 0, 0, 1, 0, 0, 0}, pcm)
	require.Equal(t, [][]byte{{0, 0, 1, 0}}, ext.Windows)
	require.Equal(t, []bool{false, true, false}, degraded)
}

type deadlineProbe struct{ calls int }

func (p *deadlineProbe) Extract(ctx context.Context, pcm []byte) ([]byte, error) {
	p.calls++
	<-ctx.Done()
	return pcm, nil // Even a correctly sized late response is unusable.
}

func TestSegmentExtractionBudgetIsLocalToOneTurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		probe := &deadlineProbe{}
		separate := ingress.NewSegmentExtraction(probe)
		pcm := []byte{1, 2}
		start := time.Now()
		_, failed := separate(t.Context(), []byte{0, 0})
		require.False(t, failed)
		for range 2 {
			out, failed := separate(t.Context(), pcm)
			require.True(t, failed)
			require.Equal(t, pcm, out)
		}
		require.Equal(t, 1, probe.calls)
		require.Equal(t, 6*time.Second, time.Since(start))
		start = time.Now()
		_, failed = ingress.ExtractPCM(t.Context(), probe, pcm)
		require.True(t, failed)
		require.Equal(t, 2, probe.calls)
		require.Equal(t, 500*time.Millisecond, time.Since(start))
	})
}
