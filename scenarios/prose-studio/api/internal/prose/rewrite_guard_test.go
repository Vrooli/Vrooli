package prose

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const guardRateContext = "[1] The checkout service recovered 12% of interrupted orders. The billing service recovered 72% of pending charges. https://example.org"

func guardChecklistRun(context string) Run {
	return Run{
		Request:   Brief{Message: "Write the article.", Context: context},
		Situation: &Situation{ID: "technical-article"},
	}
}

func TestReviewGuardRejectsNumberedGroundingRegressionsWithGenericReceipts(t *testing.T) {
	cases := []struct {
		name        string
		r           Run
		candidate   string
		replacement string
		want        string
	}{
		{
			name:        "rate reversal in technical writing",
			r:           guardChecklistRun(guardRateContext),
			candidate:   "The checkout service recovered 12% of interrupted orders [1].",
			replacement: "The checkout service recovered 72% of interrupted orders [1].",
			want:        "grounding regression",
		},
		{
			name:        "unit conversion",
			r:           guardChecklistRun("[1] The browser request expires after 5 minutes."),
			candidate:   "The browser request expires after 5 minutes [1].",
			replacement: "The browser request expires after 5 hours [1].",
			want:        "grounding regression",
		},
		{
			name:        "subject swap",
			r:           guardChecklistRun("[1] East Team goes from 10% to 8%, while West Team goes from 14% to 12%."),
			candidate:   "East Team goes from 10% to 8%, while West Team goes from 14% to 12% [1].",
			replacement: "West Team goes from 10% to 8%, while East Team goes from 14% to 12% [1].",
			want:        "grounding regression",
		},
		{
			name:        "lost marker on retained claim",
			r:           guardChecklistRun(guardRateContext),
			candidate:   "The checkout service recovered 12% of interrupted orders [1].",
			replacement: "The checkout service recovered 12% of interrupted orders.",
			want:        "citation marker",
		},
		{
			name: "evidence citation reversal",
			r: Run{
				Request:   Brief{Message: "Write the article."},
				Situation: &Situation{ID: "technical-article"},
				Evidence: &ResearchEvidence{Citations: []ResearchCitation{{
					Excerpt: "The checkout service recovered 12% of interrupted orders.",
				}}},
			},
			candidate:   "The checkout service recovered 12% of interrupted orders [1].",
			replacement: "The checkout service recovered 72% of interrupted orders [1].",
			want:        "grounding regression",
		},
		{
			name:        "equal counts trading source",
			r:           guardChecklistRun("[1] Checkout recovered 12% of interrupted orders.\n[2] Billing recovered 72% of pending charges."),
			candidate:   "Checkout recovered 72% of interrupted orders [1].",
			replacement: "Billing recovered 12% of pending charges [2].",
			want:        "grounding regression",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.r.applyNonFictionReview(tc.candidate, tc.replacement)
			require.Equal(t, tc.candidate, got)
			require.NotNil(t, tc.r.LengthRepair)
			last := tc.r.LengthRepair.Events[len(tc.r.LengthRepair.Events)-1]
			require.Equal(t, "review", last.Kind)
			require.Equal(t, "rejected", last.Outcome)
			require.Contains(t, last.Reason, tc.want)
			require.NotContains(t, last.Reason, "72%")
			require.NotContains(t, last.Reason, "checkout")
			require.NotContains(t, last.Reason, "East Team")
		})
	}
}

func TestReviewGuardRejectsNewTechnicalAbsenceClaim(t *testing.T) {
	r := guardChecklistRun("A `checkpoint` means the limit was reached. Only `assembled` confirms a complete ordered snapshot.")
	candidate := "The system has returned an `assembled` status."
	replacement := candidate + " No `checkpoint` markers remain in the log."
	got := r.applyNonFictionReview(candidate, replacement)
	require.Equal(t, candidate, got)
	require.NotNil(t, r.LengthRepair)
	last := r.LengthRepair.Events[len(r.LengthRepair.Events)-1]
	require.Contains(t, last.Reason, "absence claim")
	require.NotContains(t, last.Reason, "checkpoint")
	require.NotContains(t, last.Reason, "assembled")
}

func TestReviewGuardNeverPrefersKnownRedactionOrLeak(t *testing.T) {
	r := guardChecklistRun(guardRateContext)
	clean := "The checkout service recovered 12% of interrupted orders [1]."
	leaked := clean + " [redacted]"
	got := r.applyNonFictionReview(clean, leaked)
	require.Equal(t, clean, got)
	require.Contains(t, r.LengthRepair.Events[len(r.LengthRepair.Events)-1].Reason, "redaction or placeholder leak")

	r = guardChecklistRun(guardRateContext)
	placeholder := clean + " {{TODO}}"
	got = r.applyNonFictionReview(clean, placeholder)
	require.Equal(t, clean, got)
	require.Contains(t, r.LengthRepair.Events[len(r.LengthRepair.Events)-1].Reason, "placeholder leak")

	r = guardChecklistRun(guardRateContext)
	replacement := "The checkout service recovered 12% of interrupted orders [1]."
	got = r.applyNonFictionReview(leaked, replacement)
	require.Equal(t, replacement, got)
}

func TestReviewGuardAcceptsSupportedEditsAndRemovals(t *testing.T) {
	r := guardChecklistRun(guardRateContext)
	candidate := "The checkout service recovered 12% of interrupted orders [1]."
	replacement := "The checkout service recovered 12% of interrupted orders [1], according to the report."
	require.Equal(t, replacement, r.applyNonFictionReview(candidate, replacement))

	r = guardChecklistRun("[1] Checkout recovered 12% of interrupted orders.\n[2] Billing recovered 72% of pending charges.")
	candidate = "Checkout recovered 12% of interrupted orders [1]."
	replacement = "Billing recovered 72% of pending charges [2]."
	require.Equal(t, replacement, r.applyNonFictionReview(candidate, replacement))

	r = guardChecklistRun(guardRateContext)
	duplicate := candidate + " " + candidate
	require.Equal(t, candidate, r.applyNonFictionReview(duplicate, candidate))

	r = guardChecklistRun(guardRateContext)
	unsupported := candidate + " A 2031 audit proved 99% of runs fail [1]."
	require.Equal(t, candidate, r.applyNonFictionReview(unsupported, candidate))
}

func TestReviewGuardAcceptsUncitedProseAndNonSourceMarkers(t *testing.T) {
	r := guardChecklistRun(guardRateContext)
	candidate := "Sales grew 40% last year."
	replacement := "Sales grew 45% last year."
	require.Equal(t, replacement, r.applyNonFictionReview(candidate, replacement))

	candidate = "The parser reads values[1] and returns 7."
	replacement = "The parser reads values[2] and returns 8."
	require.Equal(t, replacement, r.applyNonFictionReview(candidate, replacement))

	candidate = "See the [1](https://example.org) note about the 12% rate."
	replacement = "See the [1](https://example.org) entry about the 12% rate."
	require.Equal(t, replacement, r.applyNonFictionReview(candidate, replacement))
}

func TestReviewGuardRejectsNewUnknownCitationRefs(t *testing.T) {
	r := guardChecklistRun("[1] Workers receive the export within 5 minutes.")
	candidate := "Workers receive the export within 5 minutes [1]."
	replacement := "Workers receive the export within 5 minutes [9]."
	got := r.applyNonFictionReview(candidate, replacement)
	require.Equal(t, candidate, got)
	require.NotNil(t, r.LengthRepair)
	last := r.LengthRepair.Events[len(r.LengthRepair.Events)-1]
	require.Equal(t, "rejected", last.Outcome)
	require.Contains(t, last.Reason, "citation marker")
}

func TestReviewGuardCitationGroupingAndRange(t *testing.T) {
	twoSources := "[1] Workers receive the export within 5 minutes.\n[2] Workers receive the export within 5 minutes after approval."
	cases := []struct {
		name        string
		r           Run
		candidate   string
		replacement string
		accept      bool
		want        string
	}{
		{
			name:        "grouped citation preserved",
			r:           guardChecklistRun(twoSources),
			candidate:   "Workers receive the export within 5 minutes after approval [1, 2].",
			replacement: "Workers receive the export within 5 minutes after approval [1][2].",
			accept:      true,
		},
		{
			name:        "grouped citation changed outside range",
			r:           guardChecklistRun(twoSources),
			candidate:   "Workers receive the export within 5 minutes after approval [1, 2].",
			replacement: "Workers receive the export within 5 minutes after approval [1, 9].",
			want:        "citation marker",
		},
		{
			name:        "single citation changed outside range",
			r:           guardChecklistRun("[1] Workers receive the export within 5 minutes."),
			candidate:   "Workers receive the export within 5 minutes [1].",
			replacement: "Workers receive the export within 5 minutes [2].",
			want:        "citation marker",
		},
		{
			name:        "citation moved to correct source",
			r:           guardChecklistRun("[1] Billing recovered 72% of pending charges.\n[2] Checkout recovered 12% of interrupted orders."),
			candidate:   "Checkout recovered 12% of interrupted orders [1].",
			replacement: "Checkout recovered 12% of interrupted orders [2].",
			accept:      true,
		},
		{
			name:        "literal array and link numbers untouched",
			r:           guardChecklistRun(guardRateContext),
			candidate:   "The parser reads values[1] and See the [1](https://example.org) note about the 12% rate.",
			replacement: "The parser reads values[2] and See the [1](https://example.org) entry about the 12% rate.",
			accept:      true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.r.applyNonFictionReview(tc.candidate, tc.replacement)
			if tc.accept {
				require.Equal(t, tc.replacement, got)
				return
			}
			require.Equal(t, tc.candidate, got)
			require.NotNil(t, tc.r.LengthRepair)
			last := tc.r.LengthRepair.Events[len(tc.r.LengthRepair.Events)-1]
			require.Equal(t, "rejected", last.Outcome)
			require.Contains(t, last.Reason, tc.want)
		})
	}
}

func TestReviewGuardSkipsPassageAndFictionWork(t *testing.T) {
	candidate := "The checkout service recovered 12% of interrupted orders [1]."
	replacement := "The checkout service recovered 72% of interrupted orders [1]."
	r := guardChecklistRun(guardRateContext)
	passage := new(string)
	r.Request.Passage = passage
	require.Equal(t, replacement, r.applyNonFictionReview(candidate, replacement))

	r = Run{
		Request:   Brief{Message: "Write the chapter.", Context: guardRateContext},
		Situation: &Situation{ID: "novel-chapter"},
	}
	require.Equal(t, replacement, r.applyNonFictionReview(candidate, replacement))
}

func TestReviewGuardAcceptsSupportedTechnicalAbsence(t *testing.T) {
	r := guardChecklistRun("The operation completed with no checkpoint markers remaining.")
	candidate := "The operation completed."
	replacement := candidate + " No checkpoint markers remain."
	require.Equal(t, replacement, r.applyNonFictionReview(candidate, replacement))
}

type rewriteGuardGateway struct {
	replies []string
	calls   []GatewayRequest
}

func (g *rewriteGuardGateway) Generate(_ context.Context, q GatewayRequest) ([]GatewayCandidate, error) {
	g.calls = append(g.calls, q)
	text := ""
	if len(g.replies) > 0 {
		text, g.replies = g.replies[0], g.replies[1:]
	}
	if strings.Contains(q.SchemaJSON, "completeDraft") {
		text = `{"completeDraft":` + mustJSON(text) + `}`
	}
	return []GatewayCandidate{{Text: text, Model: "test", Provider: "test"}}, nil
}

func guardPaddedDraft(words int, claim string) string {
	head := strings.Repeat("context ", words-len(strings.Fields(claim)))
	return strings.TrimSpace(head + claim)
}

func TestLengthRepairGuardPreservesOriginalOnNewSourceConflict(t *testing.T) {
	service, _ := newTestService(t)
	cleanClaim := "The checkout service recovered 12% of interrupted orders [1]."
	badClaim := "The checkout service recovered 72% of interrupted orders [1]."
	g := &rewriteGuardGateway{replies: []string{
		guardPaddedDraft(550, badClaim),
		guardPaddedDraft(550, cleanClaim),
	}}
	service.gateway = g
	r := Run{
		Request:   Brief{Message: "Write 500 to 600 words.", Context: guardRateContext, LocalOnly: true},
		Situation: &Situation{ID: "research-essay"},
		Drafts:    []string{guardPaddedDraft(480, cleanClaim)},
	}
	require.NoError(t, NewStudio(service).checkLength(t.Context(), &r, writingPrompt{role: "write.default"}))
	require.Len(t, g.calls, 2)
	require.Contains(t, r.Drafts[0], cleanClaim)
	require.NotContains(t, r.Drafts[0], "72%")
	require.NotNil(t, r.LengthRepair)
	var rejected, accepted bool
	for _, event := range r.LengthRepair.Events {
		if event.Kind == "length" && event.Outcome == "rejected" && strings.Contains(event.Reason, "grounding regression") {
			rejected = true
			require.NotContains(t, event.Reason, "72%")
		}
		if event.Kind == "length" && event.Outcome == "accepted" {
			accepted = true
		}
	}
	require.True(t, rejected)
	require.True(t, accepted)
}

func TestCharacterRepairGuardRejectsLostMarkerAndRetries(t *testing.T) {
	service, _ := newTestService(t)
	g := &rewriteGuardGateway{replies: []string{
		"The checkout service recovered 12% of interrupted orders.",
		"The checkout service recovered 12% [1].",
	}}
	service.gateway = g
	r := Run{
		Request: Brief{
			Message:   "Write one compact social post, at most 80 characters.",
			Context:   "[1] The checkout service recovered 12% of interrupted orders.",
			LocalOnly: true,
		},
		Situation: &Situation{ID: "social-post", NamedDraft: true},
		Drafts:    []string{"The checkout service recovered 12% of interrupted orders [1] after the repair rollout finished."},
	}
	require.NoError(t, NewStudio(service).fitCharacterBounds(t.Context(), &r, writingPrompt{role: "write.default"}))
	require.Equal(t, "The checkout service recovered 12% [1].", r.Drafts[0])
	require.Len(t, g.calls, 2)
	require.NotNil(t, r.LengthRepair)
	require.Len(t, r.LengthRepair.Events, 2)
	require.Equal(t, "rejected", r.LengthRepair.Events[0].Outcome)
	require.Contains(t, r.LengthRepair.Events[0].Reason, "citation marker")
	require.Equal(t, "accepted", r.LengthRepair.Events[1].Outcome)
}

func TestTechnicalExpansionGuardRejectsNewSourceConflictAndRetries(t *testing.T) {
	service, _ := newTestService(t)
	source := "[1] The browser request expires after 5 minutes."
	body := "# Workflow\n\n" + strings.Repeat("existing context ", 60) +
		"The browser request expires after 5 minutes [1].\n\n## Conclusion\n\nEnd."
	detail := strings.Repeat("Explain the condition and next action for the reader. ", 8)
	bad := detail + " The browser request expires after 5 hours [1]."
	good := detail + " Keep the request timeout aligned with the supplied source."
	g := &rewriteGuardGateway{replies: []string{bad, good}}
	service.gateway = g
	r := Run{
		Request:   Brief{Message: "Write roughly 500 words.", Context: source, LocalOnly: true},
		Situation: &Situation{ID: "technical-article"},
		Drafts:    []string{body},
	}
	count := r.draftWordCount(body)
	got, ok, err := NewStudio(service).expandTechnicalArticle(t.Context(), &r, writingPrompt{role: "write.default"}, body, wordRange{450, 550}, count)
	require.NoError(t, err)
	require.True(t, ok)
	require.NotContains(t, got, "5 hours")
	require.Contains(t, got, "timeout aligned with the supplied source")
	require.Contains(t, got, strings.TrimSpace(detail))
	require.Len(t, g.calls, 2)
	require.Contains(t, g.calls[1].Instruction, "grounding regression")
	var rejected, accepted bool
	for _, event := range r.LengthRepair.Events {
		if event.Kind == "expand" && event.Outcome == "rejected" && strings.Contains(event.Reason, "grounding regression") {
			rejected = true
			require.NotContains(t, event.Reason, "5 hours")
		}
		if event.Kind == "expand" && event.Outcome == "accepted" {
			accepted = true
		}
	}
	require.True(t, rejected)
	require.True(t, accepted)
}
