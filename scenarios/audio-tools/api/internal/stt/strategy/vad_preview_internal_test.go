package strategy

import (
	"testing"

	"audio-tools/internal/stt/chain"
	"github.com/stretchr/testify/require"
)

func TestEmptyPreviewRespectsVoicedInterval(t *testing.T) {
	state := vadRunState{ctx: t.Context(), v: &VADSegmenter{PreviewIntervalMs: 250}, previewIntervalBytes: 8000}
	var attempts int
	for range 20 {
		state.buf = append(state.buf, make([]byte, 1600)...)
		state.previewVoicedBytes += 1600
		if _, ready := state.nextPreviewWindow(); ready {
			attempts++
			state.previewCancel = func() {}
			state.acceptPreview(&sttchain.Result{})
		}
	}
	require.Equal(t, 4, attempts, "an empty response must not turn 50ms packets into provider calls")
}
