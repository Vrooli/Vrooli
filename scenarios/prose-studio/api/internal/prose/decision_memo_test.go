package prose

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
)

func decisionMemoSituation(t *testing.T, studio *Studio) Situation {
	t.Helper()
	list, err := studio.Situations(t.Context())
	require.NoError(t, err)
	for _, situation := range list {
		if situation.ID == "decision-memo" {
			return situation
		}
	}
	t.Fatal("decision-memo situation is not listed")
	return Situation{}
}

func TestDecisionMemoSituationCatalogAndGuidance(t *testing.T) {
	service, _ := newTestService(t)
	studio := NewStudio(service)
	memo := decisionMemoSituation(t, studio)
	require.Equal(t, "Decision memo", memo.Title)
	require.NoError(t, memo.validate())
	require.NotEmpty(t, memo.Instructions)
	require.NotEmpty(t, memo.Skills)
	require.Len(t, memo.Examples, 2)
	require.NotEqual(t, memo.Examples[0], memo.Examples[1])

	for _, required := range []string{
		"Lead with one specific recommendation",
		"explicit objective",
		"assumption",
		"strongest alternative",
		"measurable reversal condition",
		"next observable check",
		"Distinguish historical evidence from current facts",
		"units, denominators",
		"standalone [n] citations",
		"Never invent evidence, priorities, signoffs, approval authority, managers, owners, deadlines",
		"hedging recap",
		"reversible next step",
		"never answer them or reuse their names",
	} {
		require.Contains(t, memo.Instructions, required)
	}
	examples := strings.Join(memo.Examples, "\n")
	require.Contains(t, examples, "Aquila")
	require.Contains(t, examples, "manuscript revisions")
	require.NotContains(t, examples, "http://")
	require.NotContains(t, examples, "https://")
	require.NotRegexp(t, `\d`, examples, "example briefs must not carry invented figures")

	studio.skills = func(context.Context, []string) ([]string, error) { return nil, nil }
	r := Run{Request: Brief{Message: "Recommend whether to keep the cache or roll it back using supplied run receipts."}, Situation: &memo}
	require.NoError(t, studio.addGuidance(t.Context(), &r))
	instructions, input := r.briefPrompt()
	require.Contains(t, instructions, "Do not answer these examples or reuse their facts.")
	require.Contains(t, instructions, "Write a concise decision memo")
	require.NotContains(t, input, "Aquila")
	require.NotContains(t, input, "manuscript revisions")
}

func TestDecisionMemoExplicitChoiceAndRouting(t *testing.T) {
	service, _ := newTestService(t)
	studio := NewStudio(service)
	memo := decisionMemoSituation(t, studio)

	explicit := Run{Request: Brief{Situation: "decision-memo", Message: "Decide between two options using supplied evidence."}}
	require.NoError(t, studio.resolveWritingContext(t.Context(), explicit.Request, nil, &explicit))
	require.NotNil(t, explicit.Situation)
	require.Equal(t, memo.ID, explicit.Situation.ID)
	require.Equal(t, "decision-memo", canonicalDeskFormat("Decision memo"))

	list, err := studio.Situations(t.Context())
	require.NoError(t, err)
	for _, brief := range []string{
		"Write a decision memo reconciling the signed-out Aquila download prompt with the homepage's no-sign-up claim.",
		"Decide which of two manuscript revisions to accept when their source citations conflict.",
		"We need a decision between two options based on historical evidence.",
	} {
		rankSituations(list, brief)
		require.Equal(t, "decision-memo", list[0].ID, brief)
	}
	named := namedSituation(list, "Write a decision memo about the blocked release.")
	require.NotNil(t, named)
	require.Equal(t, "decision-memo", named.ID)

	service.gateway = unavailableRouter{inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_UNAVAILABLE}
	studio = NewStudio(service)
	r := Run{Request: Brief{Message: "Write a decision memo reconciling the signed-out Aquila download prompt with the homepage's no-sign-up claim."}}
	require.NoError(t, studio.route(t.Context(), &r))
	require.NotNil(t, r.Situation)
	require.Equal(t, "decision-memo", r.Situation.ID)
	require.Equal(t, "route by catalog name", r.Steps[0].Name)
}

func TestDecisionMemoAgentUsesDraftAndReviewWithoutEditorialPlan(t *testing.T) {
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

	require.Len(t, gateway.calls, 2, "decision memo agent mode should make only the draft and review calls")
	require.Len(t, r.Steps, 2)
	require.Equal(t, "draft", r.Steps[0].Name)
	require.Equal(t, "review", r.Steps[1].Name)
	draft, review := gateway.calls[0], gateway.calls[1]
	require.Contains(t, draft.Query, "Decision-memo arithmetic note")
	require.Contains(t, review.Query, "Decision-memo arithmetic note")
	require.Contains(t, review.Query, "\nCandidate:\n")
	require.Contains(t, review.Instruction, "Review and revise this candidate against the brief")
	require.NotEqual(t, draft.Instruction, review.Instruction)
	for _, call := range gateway.calls {
		require.NotContains(t, call.Query, "Generated editorial plan")
		require.NotContains(t, call.Query, "Decision notes for the supplied comparison.")
		require.NotContains(t, call.Instruction, "generated editorial plan is fallible")
	}
}

func TestAgentEditorialPlanStillRunsForOtherFormats(t *testing.T) {
	service, _ := newTestService(t)
	gateway := &decisionMemoCaptureGateway{}
	service.gateway = gateway
	studio := NewStudio(service)
	r := Run{
		Request: Brief{
			Message:   "Explain the supplied comparison for readers.",
			Context:   memoRateContext,
			Count:     1,
			Mode:      "agent",
			LocalOnly: true,
		},
		Situation: &Situation{ID: "research-essay", NamedDraft: true},
		Guidance:  []string{"Write a research essay."},
	}
	require.NoError(t, studio.compose(t.Context(), &r))

	require.GreaterOrEqual(t, len(gateway.calls), 2)
	require.GreaterOrEqual(t, len(r.Steps), 2)
	require.Equal(t, "plan", r.Steps[0].Name)
	require.Equal(t, "draft", r.Steps[1].Name)
	require.Contains(t, gateway.calls[1].Query, "Decision notes for the supplied comparison.")
	require.Contains(t, gateway.calls[1].Query, "Generated editorial plan")
}
