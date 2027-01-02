package strategy

import (
	"bytes"
	"testing"

	"audio-tools/internal/stt/chain"
	"github.com/stretchr/testify/require"
)

func TestDecoderPauseBoundaries(t *testing.T) {
	s := vadRunState{v: &VADSegmenter{SampleRate: 16000, DecodePauseMs: 800, SilenceRMS: 8}, frameBytes: 640, silenceFramesNeeded: 60, lastPauseCut: 1}
	s.start.Dictation = true
	gap := make([]byte, 1200*32)
	voice := bytes.Repeat([]byte{8, 0}, 320)
	for _, audio := range [][]byte{
		bytes.Join([][]byte{gap, voice, gap}, nil),
		bytes.Join([][]byte{voice, gap[:len(gap)-640], voice}, nil),
		bytes.Join([][]byte{voice, gap, voice[:639]}, nil),
	} {
		got, cuts := s.shortenPauses(audio)
		require.Empty(t, cuts)
		require.Equal(t, audio, got)
	}
	audio := bytes.Join([][]byte{gap, voice, gap, voice, gap}, nil)
	got, cuts := s.shortenPauses(audio)
	require.Len(t, cuts, 1)
	require.Equal(t, bytes.Join([][]byte{gap, voice, gap[:800*32], voice, gap}, nil), got)
	s.start.Dictation = false
	got, cuts = s.shortenPauses(audio)
	require.Empty(t, cuts)
	require.Equal(t, audio, got)
}

func TestDecoderPauseTimingEdges(t *testing.T) {
	cuts := []decoderSplice{{at: 1, removed: 2}}
	words := []sttchain.TimedWord{{Start: 0, End: 1}, {Start: 1, End: 2}}
	got := restoreWordClock(words, cuts)
	require.Equal(t, 1., got[0].End)
	require.Equal(t, 3., got[1].Start)
	require.Equal(t, 4., got[1].End)
	require.Equal(t, 1., words[1].Start)
	words[0].End = 1.1
	require.Nil(t, restoreWordClock(words, cuts))
}
