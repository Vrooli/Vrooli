//go:build audio_lab

package eval

import (
	"testing"

	"audio-tools/internal/ai/sttchain"
	"github.com/stretchr/testify/require"
)

func TestScoreWordDiarizationCountsOverlappingWordsIndependently(t *testing.T) {
	reference := []TimedWord{
		{Word: "hello", Start: 0, End: .6, SpeakerID: "alice"},
		{Word: "world", Start: .4, End: 1, SpeakerID: "bob"},
	}
	hypothesis := []sttchain.TimedWord{
		{Word: "world", Start: .4, End: 1},
		{Word: "hello", Start: 0, End: .6},
	}
	turns := []DiarizationTurn{
		{SpeakerID: "speaker_1", Start: 0, End: .7},
		{SpeakerID: "speaker_2", Start: .3, End: 1},
	}

	score, err := ScoreWordDiarization(reference, hypothesis, turns)
	require.NoError(t, err)
	require.Equal(t, 2, score.ReferenceWords)
	require.Equal(t, 2, score.MatchedWords)
	require.Equal(t, 0, score.Errors)
	require.Zero(t, score.ErrorRate)
	require.Equal(t, 1.0, score.Coverage)
}

func TestScoreWordDiarizationTreatsMissingSpeakerAsError(t *testing.T) {
	reference := []TimedWord{
		{Word: "hello", Start: 0, End: .4, SpeakerID: "alice"},
		{Word: "again", Start: .5, End: .9, SpeakerID: "bob"},
	}
	hypothesis := []sttchain.TimedWord{
		{Word: "hello", Start: 0, End: .4},
		{Word: "again", Start: .5, End: .9},
	}

	score, err := ScoreWordDiarization(reference, hypothesis, nil)
	require.NoError(t, err)
	require.Equal(t, 2, score.ReferenceWords)
	require.Zero(t, score.MatchedWords)
	require.Equal(t, 2, score.Errors)
	require.Equal(t, 1.0, score.ErrorRate)
	require.Zero(t, score.Coverage)
}

func TestScoreWordDiarizationCountsDeletedAttributedWord(t *testing.T) {
	score, err := ScoreWordDiarization(
		[]TimedWord{{Word: "hello", SpeakerID: "alice"}, {Word: "there", SpeakerID: "alice"}},
		[]sttchain.TimedWord{{Word: "hello", Start: 0, End: .3}},
		[]DiarizationTurn{{SpeakerID: "speaker_1", Start: 0, End: .5}},
	)
	require.NoError(t, err)
	require.Equal(t, 2, score.ReferenceWords)
	require.Equal(t, 1, score.MatchedWords)
	require.Equal(t, 1, score.Errors)
	require.Equal(t, .5, score.ErrorRate)
}
