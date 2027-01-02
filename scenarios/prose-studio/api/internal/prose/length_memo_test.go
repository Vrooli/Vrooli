package prose

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDecisionMemoWordTargets(t *testing.T) {
	cases := []struct {
		message string
		want    wordRange
		ok      bool
	}{
		{"Write a decision memo of 600–800 words.", wordRange{600, 800}, true},
		{"Recommend one option in roughly 500 words.", wordRange{450, 550}, true},
		{"Write about 800 words recommending a path.", wordRange{720, 880}, true},
		{"Draft 500 words or so.", wordRange{450, 550}, true},
		{"Write a 500-word memo plus a 300 to 400 word note.", wordRange{}, false},
		{"Write roughly 50 words.", wordRange{}, false},
	}
	for _, tc := range cases {
		r := Run{Request: Brief{Message: tc.message}, Situation: &Situation{ID: "decision-memo"}}
		got, ok := r.lengthTarget()
		require.Equal(t, tc.ok, ok, tc.message)
		require.Equal(t, tc.want, got, tc.message)
	}
	scoped := Run{Request: Brief{Message: "Write 500 to 600 words.", Passage: new(string)}, Situation: &Situation{ID: "decision-memo"}}
	_, ok := scoped.lengthTarget()
	require.False(t, ok)
	timed := Run{Request: Brief{Message: "Write 500 to 600 words."}, Situation: &Situation{ID: "decision-memo"}, Timing: &NarrationTiming{Target: 500, Min: 450, Max: 550}}
	_, ok = timed.lengthTarget()
	require.False(t, ok)
}

func TestDecisionMemoLengthRepairIsBoundedAndMemoSpecific(t *testing.T) {
	service, _ := newTestService(t)
	g := &capturingLengthWriter{sizes: []int{420, 500}}
	service.gateway = g
	r := Run{
		Request:   Brief{Message: "Write a decision memo of roughly 500 words.", LocalOnly: true},
		Situation: &Situation{ID: "decision-memo"},
		Drafts:    []string{strings.Repeat("draft ", 217)},
	}
	require.NoError(t, NewStudio(service).checkLength(t.Context(), &r, writingPrompt{role: "write.default"}))
	require.Equal(t, 500, len(strings.Fields(r.Drafts[0])))
	require.Len(t, g.requests, 2)
	instruction := g.requests[0].Instruction
	require.Contains(t, instruction, "decision-relevant reasoning")
	require.NotContains(t, instruction, "Develop missing scene turns")
	require.NotContains(t, instruction, "thinnest sections")
	require.NotContains(t, instruction, "concrete details or worked examples")
}

func TestDecisionMemoRemoteSkipsRepairAndReportsMemoAdvice(t *testing.T) {
	service, _ := newTestService(t)
	g := &capturingLengthWriter{sizes: []int{500}}
	service.gateway = g
	r := Run{
		Request:   Brief{Message: "Write a decision memo of 500 to 600 words."},
		Situation: &Situation{ID: "decision-memo"},
		Drafts:    []string{strings.Repeat("draft ", 100)},
	}
	err := NewStudio(service).checkLength(t.Context(), &r, writingPrompt{})
	require.ErrorContains(t, err, "received 100 words, requested 500–600")
	require.ErrorContains(t, err, "decision-relevant detail")
	require.ErrorContains(t, err, "reversal condition")
	require.NotContains(t, err.Error(), "scenes")
	require.NotContains(t, err.Error(), "thinnest sections")
	require.Empty(t, g.requests)
}

func TestDecisionMemoOverlengthAdvicePreservesDecisionContract(t *testing.T) {
	service, _ := newTestService(t)
	g := &capturingLengthWriter{sizes: []int{700, 700}}
	service.gateway = g
	r := Run{
		Request:   Brief{Message: "Write a decision memo of 500 to 600 words.", LocalOnly: true},
		Situation: &Situation{ID: "decision-memo"},
		Drafts:    []string{strings.Repeat("draft ", 646)},
	}
	err := NewStudio(service).checkLength(t.Context(), &r, writingPrompt{})
	require.ErrorContains(t, err, "received 646 words, requested 500–600")
	require.ErrorContains(t, err, "reversal condition")
	require.NotContains(t, err.Error(), "scenes")
	require.NotContains(t, err.Error(), "thinnest sections")
	require.Len(t, g.requests, 2)
}

func TestDecisionMemoLengthRepairKeepsCitationGuard(t *testing.T) {
	service, _ := newTestService(t)
	cleanClaim := "The checkout service recovered 12% of interrupted orders [1]."
	badClaim := "The checkout service recovered 72% of interrupted orders [1]."
	g := &rewriteGuardGateway{replies: []string{
		guardPaddedDraft(550, badClaim),
		guardPaddedDraft(550, cleanClaim),
	}}
	service.gateway = g
	r := Run{
		Request:   Brief{Message: "Write a decision memo of 500 to 600 words.", Context: guardRateContext, LocalOnly: true},
		Situation: &Situation{ID: "decision-memo"},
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
		}
		if event.Kind == "length" && event.Outcome == "accepted" {
			accepted = true
		}
	}
	require.True(t, rejected)
	require.True(t, accepted)
}
