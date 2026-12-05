//go:build audio_lab

package corpus_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"audio-tools/internal/corpus"
	"audio-tools/internal/corpus/corpustest"
)

func TestAssessQualityCohortRejectsLocalCleanOnlyCorpus(t *testing.T) {
	got := corpus.AssessQualityCohort([]corpus.Clip{{
		ID: "local-1", ReferenceText: "hello world", CorpusRevision: "local", LicenseReference: "fixture",
		SpeakerPseudonym: "speaker-1", Split: corpus.SplitDev, NoiseCondition: corpus.NoiseClean, ContentSHA256: "hash-1",
	}}, "voice-pilot-en-v1")
	require.False(t, got.Eligible)
	require.Contains(t, got.Reasons, "requires at least 60 clips, got 1")
	require.Contains(t, got.Reasons, "clip \"local-1\" has a missing or mismatched corpus revision")
	require.Contains(t, got.Reasons, "clip \"local-1\" is not in the held-out split")
}

func TestAssessQualityCohortAcceptsCompleteRecipe(t *testing.T) {
	clips := make([]corpus.Clip, 0, corpus.RequiredQualityClips*3)
	accents := []string{"uk", "us", "south_african"}
	for i := 0; i < corpus.RequiredQualityClips; i++ {
		sourceID := fmt.Sprintf("source-%d", i)
		accent := accents[i%len(accents)]
		speaker := fmt.Sprintf("%s-speaker-%d", accent, (i/len(accents))%corpus.RequiredAccentSpeakers)
		for _, condition := range []struct {
			name string
			snr  float64
		}{{"clean", 0}, {"noisy-20", 20}, {"noisy-10", 10}} {
			noise := corpus.NoiseClean
			if condition.snr > 0 {
				noise = corpus.NoiseNoisy
			}
			text := strings.Repeat("one two three four five six seven eight nine ten ", 10)
			clips = append(clips, corpus.Clip{
				ID: fmt.Sprintf("%s-%s", sourceID, condition.name), ReferenceText: text, SourceID: sourceID, AccentGroup: accent,
				CorpusRevision: "voice-pilot-en-v1", LicenseReference: "license-1", SpeakerPseudonym: speaker,
				Split: corpus.SplitHeldOut, NoiseCondition: noise, SNRDB: condition.snr, ContentSHA256: fmt.Sprintf("hash-%s-%s", sourceID, condition.name),
				ReferenceReview: &corpus.ReferenceReview{Reviewer: "auditor@example.test", Protocol: "listen-and-correct-v1", ReviewedAt: "2026-06-29T12:00:00Z", ReferenceSHA256: corpus.ReferenceDigest(text)},
			})
		}
	}
	untrusted := corpus.AssessQualityCohort(clips, "voice-pilot-en-v1")
	require.False(t, untrusted.Eligible)
	require.Len(t, untrusted.Reasons, len(clips))
	require.Contains(t, untrusted.Reasons, `clip "source-0-clean" reference review is invalid: no verified human review from the corpus owner`)

	clips = corpustest.ReviewedClips(t, clips)
	got := corpus.AssessQualityCohort(clips, "voice-pilot-en-v1")
	require.True(t, got.Eligible, "reasons: %v", got.Reasons)
	require.Equal(t, corpus.RequiredQualityClips, got.ClipCount)
	require.Equal(t, corpus.RequiredQualitySpeakers, got.SpeakerCount)
	require.Equal(t, corpus.RequiredQualityClips, got.CleanCount)
	require.Equal(t, corpus.RequiredQualityClips, got.Noisy20dBCount)
	require.Equal(t, corpus.RequiredQualityClips, got.Noisy10dBCount)

	t.Run("same transcript under a different clip", func(t *testing.T) {
		mutated := append([]corpus.Clip(nil), clips...)
		mutated[0].ReferenceReview = mutated[1].ReferenceReview
		replayed := corpus.AssessQualityCohort(mutated, "voice-pilot-en-v1")
		require.False(t, replayed.Eligible)
		require.Contains(t, replayed.Reasons, `clip "source-0-clean" reference review is invalid: review is stale for the exact clip and provenance`)
	})
	t.Run("different license provenance", func(t *testing.T) {
		mutated := append([]corpus.Clip(nil), clips...)
		mutated[0].LicenseReference = "replacement-license"
		replayed := corpus.AssessQualityCohort(mutated, "voice-pilot-en-v1")
		require.False(t, replayed.Eligible)
		require.Contains(t, replayed.Reasons, `clip "source-0-clean" reference review is invalid: review is stale for the exact clip and provenance`)
	})
	t.Run("different grading tag", func(t *testing.T) {
		mutated := append([]corpus.Clip(nil), clips...)
		mutated[0].Tags = []string{"accent_reclassified"}
		replayed := corpus.AssessQualityCohort(mutated, "voice-pilot-en-v1")
		require.False(t, replayed.Eligible)
		require.Contains(t, replayed.Reasons, `clip "source-0-clean" reference review is invalid: review is stale for the exact clip and provenance`)
	})
}

func TestAssessQualityCohortRejectsUnpairedAndUnderrepresentedAccentConditions(t *testing.T) {
	clips := make([]corpus.Clip, 0, corpus.RequiredQualityClips*3)
	accents := []string{"uk", "us", "south_african"}
	for i := 0; i < corpus.RequiredQualityClips; i++ {
		accent := accents[i%len(accents)]
		for _, snr := range []float64{0, 20, 10} {
			condition := corpus.NoiseClean
			if snr > 0 {
				condition = corpus.NoiseNoisy
			}
			clips = append(clips, corpus.Clip{
				ID: fmt.Sprintf("clip-%d-%g", i, snr), SourceID: fmt.Sprintf("source-%d", i),
				ReferenceText: "short reference", CorpusRevision: "voice-pilot-en-v1", LicenseReference: "license",
				SpeakerPseudonym: fmt.Sprintf("speaker-%d", i%corpus.RequiredQualitySpeakers), AccentGroup: accent,
				Split: corpus.SplitHeldOut, NoiseCondition: condition, SNRDB: snr, ContentSHA256: fmt.Sprintf("hash-%d-%g", i, snr),
			})
		}
	}
	clips = clips[:len(clips)-1]
	clips[1].SpeakerPseudonym = "speaker-mismatch"
	got := corpus.AssessQualityCohort(clips, "voice-pilot-en-v1")
	require.False(t, got.Eligible)
	require.Contains(t, got.Reasons, `accent "south_african" condition "noisy_10db" requires at least 20 clips, got 19`)
	require.Contains(t, got.Reasons, `source "source-59" requires exactly one 10 dB noisy clip, got 0`)
	require.Contains(t, got.Reasons, `source "source-0" has inconsistent transcript, speaker, or accent metadata across conditions`)
	require.Contains(t, got.Reasons, `accent "south_african" requires at least 500 clean reference words, got 40`)
}

func TestAssessQualityCohortRejectsUnreviewedImportedReferences(t *testing.T) {
	got := corpus.AssessQualityCohort([]corpus.Clip{{ID: "imported", ReferenceText: "silently supplied labels", CorpusRevision: "voice-pilot-en-v1", Split: corpus.SplitHeldOut}}, "voice-pilot-en-v1")
	require.False(t, got.Eligible)
	require.Contains(t, got.Reasons, `clip "imported" has no human-reviewed reference`)
}

func TestReferenceReviewMustBindTranscriptRevision(t *testing.T) {
	review := &corpus.ReferenceReview{Reviewer: "auditor", Protocol: "listen-v1", ReviewedAt: "2026-06-29T12:00:00Z", ReferenceSHA256: corpus.ReferenceDigest("reviewed transcript")}
	require.NoError(t, review.Validate("reviewed transcript"))
	require.Error(t, review.Validate("edited transcript"))
}
