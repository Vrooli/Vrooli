package prose

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"prose-studio/internal/jobs"
)

func shortReviewWords(n int) string {
	return strings.TrimSpace(strings.Repeat("concrete ", n))
}

func TestReviewDoesNotShortenAlreadyShortTechnicalArticleWithoutFidelityGain(t *testing.T) {
	r := Run{
		Request:   Brief{Message: "Write roughly 500 words."},
		Situation: &Situation{ID: "technical-article"},
	}
	candidate := shortReviewWords(295)
	replacement := shortReviewWords(214)

	got := r.applyNonFictionReview(candidate, replacement)
	require.Equal(t, candidate, got)
	require.NotNil(t, r.LengthRepair)
	require.NotEmpty(t, r.LengthRepair.Events)
	last := r.LengthRepair.Events[len(r.LengthRepair.Events)-1]
	require.Equal(t, "review", last.Kind)
	require.Equal(t, "rejected", last.Outcome)
	require.Equal(t, 214, last.Words)
	require.Contains(t, last.Reason, "shortened an already short draft")
	require.Contains(t, last.Reason, "requested 450–550")
}

func TestReviewAcceptsLongerShortResultAsLengthProgress(t *testing.T) {
	r := Run{
		Request:   Brief{Message: "Write roughly 500 words."},
		Situation: &Situation{ID: "technical-article"},
	}
	candidate := shortReviewWords(295)
	replacement := shortReviewWords(320)

	got := r.applyNonFictionReview(candidate, replacement)
	require.Equal(t, replacement, got)
	require.Empty(t, r.LengthRepair)
}

func TestReviewAcceptsShorterRevisionRestoringRequiredLiteral(t *testing.T) {
	literal := `prose-studio write manuscript --plan "$PLAN"`
	r := Run{
		Request:   Brief{Message: "Write roughly 500 words.", Context: "Run `" + literal + "` first."},
		Situation: &Situation{ID: "technical-article"},
	}
	candidate := shortReviewWords(295)
	replacement := shortReviewWords(205) + " " + literal

	got := r.applyNonFictionReview(candidate, replacement)
	require.Equal(t, replacement, got)
	require.Empty(t, r.LengthRepair)
}

func TestReviewAcceptsShorterRevisionRemovingInventedQuantity(t *testing.T) {
	r := Run{
		Request:   Brief{Message: "Write roughly 500 words."},
		Situation: &Situation{ID: "technical-article"},
		Material: &jobs.WritingMaterial{Facts: []jobs.Fact{{
			ID: "fact-1", Label: "Work", Content: "I tested 12 checkout flows.",
		}}},
	}
	candidate := shortReviewWords(290) + " I tested 18 checkout flows."
	replacement := shortReviewWords(214)

	got := r.applyNonFictionReview(candidate, replacement)
	require.Equal(t, replacement, got)
	require.Empty(t, r.LengthRepair)
}

func TestReviewAcceptsShorterRevisionRemovingRedaction(t *testing.T) {
	r := Run{
		Request:   Brief{Message: "Write roughly 500 words."},
		Situation: &Situation{ID: "technical-article"},
	}
	candidate := shortReviewWords(294) + " [redacted]"
	replacement := shortReviewWords(214)

	got := r.applyNonFictionReview(candidate, replacement)
	require.Equal(t, replacement, got)
	require.Empty(t, r.LengthRepair)
}

func TestReviewAcceptsShorterRevisionRemovingUnsupportedClaim(t *testing.T) {
	r := Run{
		Request:   Brief{Message: "Write roughly 500 words."},
		Situation: &Situation{ID: "technical-article"},
		Evidence: &ResearchEvidence{Citations: []ResearchCitation{{
			Excerpt: "An accepted event reports the saved revision, including on replay.",
		}}},
	}
	candidate := shortReviewWords(288) + " A 2026 study proves 99 percent of runs fail."
	replacement := shortReviewWords(214)

	got := r.applyNonFictionReview(candidate, replacement)
	require.Equal(t, replacement, got)
	require.Empty(t, r.LengthRepair)
}
