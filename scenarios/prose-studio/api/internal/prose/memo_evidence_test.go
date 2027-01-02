package prose

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const memoRateContext = "[1] Team A goes from 20% to 10%, while Team B goes from 15% to 12%. https://example.org/rates"

type decisionMemoCaptureGateway struct {
	calls []GatewayRequest
}

func (g *decisionMemoCaptureGateway) Generate(_ context.Context, q GatewayRequest) ([]GatewayCandidate, error) {
	g.calls = append(g.calls, q)
	text := "Decision notes for the supplied comparison."
	if strings.Contains(q.SchemaJSON, "completeDraft") {
		text = `{"completeDraft":"Recommend Team B because its percentage finishes higher [1]."}`
	}
	return []GatewayCandidate{{Text: text, Model: "fixture", Provider: "fixture"}}, nil
}

func TestDecisionMemoArithmeticNoteScopedToMemoWithNumberedComparisons(t *testing.T) {
	for _, id := range []string{"", "technical-article", "research-essay", "social-post", "novel-chapter"} {
		var situation *Situation
		if id != "" {
			situation = &Situation{ID: id}
		}
		r := Run{Request: Brief{Context: memoRateContext}, Situation: situation}
		_, input := r.groundPrompt("instructions", "request")
		require.Equal(t, "request", input, id)
		require.NotContains(t, input, "Decision-memo arithmetic note", id)
	}

	memo := Run{Request: Brief{Context: memoRateContext}, Situation: &Situation{ID: "decision-memo"}}
	_, input := memo.groundPrompt("instructions", "request https://example.org/rates")
	require.Contains(t, input, "Decision-memo arithmetic note")
	require.Contains(t, input, "arithmetic derived only from the numbered supplied data")
	require.Contains(t, input, "not an independent source, permission or approval")
	require.Contains(t, input, "never quote, echo or mention this note as meta-commentary")
	require.Contains(t, input, "percentage ranking reverses")
	require.Greater(t, strings.Index(input, "Decision-memo arithmetic note"), strings.Index(input, "https://example.org/rates"))

	plain := Run{Request: Brief{Context: "Team A goes from 20% to 10%, while Team B goes from 15% to 12%."}, Situation: &Situation{ID: "decision-memo"}}
	_, input = plain.groundPrompt("instructions", "request")
	require.Equal(t, "request", input, "unnumbered data must not produce an arithmetic note")
}

func TestDecisionMemoArithmeticNoteFollowsSuppliedEvidence(t *testing.T) {
	r := Run{
		Request:   Brief{Context: memoRateContext},
		Situation: &Situation{ID: "decision-memo"},
		Evidence:  &ResearchEvidence{Summary: "Earlier supplied summary."},
	}
	_, input := r.groundPrompt("instructions", "request")
	require.Contains(t, input, "Earlier supplied summary.")
	require.Greater(t, strings.Index(input, "Decision-memo arithmetic note"), strings.Index(input, "Earlier supplied summary."))
}

func TestDecisionMemoArithmeticNoteReachesGenerationAndReview(t *testing.T) {
	service, _ := newTestService(t)
	gateway := &decisionMemoCaptureGateway{}
	service.gateway = gateway
	studio := NewStudio(service)
	memo := decisionMemoSituation(t, studio)
	r := Run{
		Request: Brief{
			Message:   "Recommend which team to keep on the pilot using the supplied comparison.",
			Context:   memoRateContext,
			Count:     1,
			Mode:      "agent",
			LocalOnly: true,
		},
		Situation: &memo,
		Guidance:  []string{memo.Instructions},
	}
	require.NoError(t, studio.compose(t.Context(), &r))

	var draft, review bool
	for _, call := range gateway.calls {
		if !strings.Contains(call.Query, "Decision-memo arithmetic note") {
			continue
		}
		require.Contains(t, call.Query, "percentage ranking reverses")
		require.Contains(t, call.Query, "not an independent source, permission or approval")
		require.Greater(t, strings.Index(call.Query, "Decision-memo arithmetic note"), strings.Index(call.Query, "https://example.org/rates"))
		if strings.Contains(call.SchemaJSON, "completeDraft") && strings.Contains(call.Query, "\nCandidate:\n") {
			review = true
		} else if strings.Contains(call.SchemaJSON, "completeDraft") {
			draft = true
		}
	}
	require.True(t, draft, "generation input must include the arithmetic note")
	require.True(t, review, "review input must include the arithmetic note")
}

func TestDecisionMemoRateNotesAreBounded(t *testing.T) {
	raw := []string{"", strings.Repeat("x", maxDecisionMemoNoteChars+1)}
	for i := 0; i < maxDecisionMemoRateNotes+3; i++ {
		raw = append(raw, fmt.Sprintf("Source [1]: bounded note %d", i))
	}
	notes := decisionMemoRateNotes(raw)
	require.Len(t, notes, maxDecisionMemoRateNotes)
	for _, note := range notes {
		require.LessOrEqual(t, len(note), maxDecisionMemoNoteChars)
	}
}

func TestDecisionMemoGuidancePrioritizesVerifiedBlockersAndArithmetic(t *testing.T) {
	service, _ := newTestService(t)
	memo := decisionMemoSituation(t, NewStudio(service))
	for _, want := range []string{
		"Put verified prerequisites, missing approvals or demonstrated factual regressions before soft objectives.",
		"A high metric alone cannot authorize rollout",
		"strongest competing evidence quantitatively",
		"Distinguish required approvals from future testing",
		"when supplied numbers reverse an ordering",
		"fresh discriminating check",
		"preserve historical scope",
		"attach individual standalone [n] citations directly beside each supported observation",
		"imaginary priorities or unsupported impact",
	} {
		require.Contains(t, memo.Instructions, want)
	}
	require.NotRegexp(t, `\d`, memo.Instructions, "guidance must stay general rather than embedding concrete figures")
	require.NotContains(t, memo.Instructions, "Aquila")
}
