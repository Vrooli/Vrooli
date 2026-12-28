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

func TestUnchangedPreviewSkipsOneIntervalWithinSegment(t *testing.T) {
	events := make(chan sttchain.StreamEvent, 8)
	state := vadRunState{ctx: t.Context(), v: &VADSegmenter{PreviewIntervalMs: 250}, events: events, previewIntervalBytes: 8000}
	tick := func(text string) bool {
		state.buf = append(state.buf, make([]byte, 8000)...)
		state.previewVoicedBytes += 8000
		if _, ready := state.nextPreviewWindow(); !ready {
			return false
		}
		state.previewCancel = func() {}
		state.acceptPreview(&sttchain.Result{Text: text})
		return true
	}
	require.True(t, tick("Tuesday"))
	require.True(t, tick(" Tuesday "))
	require.False(t, tick("unused"))
	require.True(t, tick("Thursday"))
	require.True(t, tick("Thursday!"))
	require.Len(t, events, 3)
	require.Equal(t, "Tuesday", (<-events).Partial.Text)
	require.Equal(t, "Thursday", (<-events).Partial.Text)
	require.Equal(t, "Thursday!", (<-events).Partial.Text)
	require.True(t, tick("Thursday!"))
	require.NoError(t, state.flushSegment(t.Context(), len(state.buf), continuousBoundary))
	require.True(t, tick("Thursday!"))
	require.Len(t, events, 1, "the next segment can begin with the same words")
}
