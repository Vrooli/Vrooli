package sttchain

import (
	"testing"

	voice "audio-tools/internal/stt/pipeline"
	"github.com/stretchr/testify/require"
)

func TestWhisperAlignmentUsesTranscriptWordBoundaries(t *testing.T) {
	result := voice.TranscriptionResult{Text: "Use TypeScript 5.4.", DecodedDurationSeconds: 3, Words: []voice.TimedWord{
		{Word: " Use", Start: 0, End: .2, Prob: .9},
		{Word: " Type", Start: .2, End: .5, Prob: .8},
		{Word: "Script", Start: .5, End: 1, Prob: .7},
		{Word: " 5", Start: 1, End: 1.2, Prob: .9},
		{Word: ".", Start: 1.2, End: 1.3, Prob: .8},
		{Word: "4", Start: 1.3, End: 1.5, Prob: .9},
		{Word: ".", Start: 1.5, End: 1.5, Prob: .9},
	}}
	words, partial := validWhisperWordGeometry(result)
	require.False(t, partial)
	require.Equal(t, []TimedWord{
		{Word: " Use", Start: 0, End: .2, Prob: .9},
		{Word: " TypeScript", Start: .2, End: 1, Prob: .7},
		{Word: " 5.4.", Start: 1, End: 1.5, Prob: .8},
	}, words)
	// An invalid fragment must invalidate its whole word, leaving later
	// independent words available for diagnostics.
	result.Words[1].End = 9
	words, partial = validWhisperWordGeometry(result)
	require.True(t, partial)
	require.Len(t, words, 2)
	require.Equal(t, " 5.4.", words[1].Word)
}

func TestWhisperAlignmentRejectsUnmatchedFragments(t *testing.T) {
	for _, text := range []string{"One", "One other", "One two three", "Onetwo"} {
		result := voice.TranscriptionResult{Text: text, DecodedDurationSeconds: 2, Words: []voice.TimedWord{
			{Word: " One", Start: 0, End: .2}, {Word: " two", Start: .2, End: .5},
		}}
		_, partial := validWhisperWordGeometry(result)
		require.True(t, partial, text)
	}
}
