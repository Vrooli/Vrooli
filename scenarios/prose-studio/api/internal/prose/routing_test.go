package prose

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
)

type unavailableRouter struct {
	code inferencev1.InferenceErrorCode
}

func (g unavailableRouter) Generate(context.Context, GatewayRequest) ([]GatewayCandidate, error) {
	return nil, &gatewayInferenceError{code: g.code, message: "unavailable"}
}

func TestUnavailableRouterNamedFormat(t *testing.T) {
	service, _ := newTestService(t)
	service.gateway = unavailableRouter{inferencev1.InferenceErrorCode_INFERENCE_ERROR_CODE_UNAVAILABLE}
	s := NewStudio(service)
	r := Run{Request: Brief{Message: "An educational video about prime numbers"}}
	require.NoError(t, s.route(t.Context(), &r))
	require.Equal(t, "educational-video", r.Situation.ID)
	require.Equal(t, "route by catalog name", r.Steps[0].Name)
	for _, brief := range []string{"Send an email with the proposal", "Summarize this", "Do not mention emails"} {
		r = Run{Request: Brief{Message: brief}}
		require.ErrorContains(t, s.route(t.Context(), &r), "--situation")
		require.Nil(t, r.Situation)
	}
	service.gateway = unavailableRouter{}
	r = Run{Request: Brief{Message: "Write an email"}}
	require.Error(t, s.route(t.Context(), &r))
	require.Nil(t, r.Situation)
}

func TestAudienceFormats(t *testing.T) {
	service, _ := newTestService(t)
	list, err := NewStudio(service).Situations(t.Context())
	require.NoError(t, err)
	for brief, id := range map[string]string{
		"An X post for my readers":         "social-post",
		"A directory page for golf ranges": "directory-page",
		"Three viral hooks for Instagram":  "hooks",
		"UGC for a kitchen timer":          "ai-ugc",
		"A 20 second launch video":         "launch-video",
	} {
		rankSituations(list, brief)
		require.Equal(t, id, list[0].ID, brief)
		require.NotEmpty(t, list[0].Sources)
		// Timed shot lists must not trigger the narration-only prompt.
		require.Nil(t, narrationTiming("20 seconds", list[0].WordsPerMinute))
	}
}

func TestHookGuidanceIsScoped(t *testing.T) {
	body, err := skillExcerpt("prose-studio", "### Choose the next step\nCLI\n### Opening and payoff\nProof\n### Other\nTools")
	require.NoError(t, err)
	require.Contains(t, body, "Proof")
	require.NotContains(t, body, "CLI")
	require.NotContains(t, body, "Tools")
}

func TestSocialPostSupportsExpansion(t *testing.T) {
	service, _ := newTestService(t)
	list, err := NewStudio(service).Situations(t.Context())
	require.NoError(t, err)
	rankSituations(list, "Write one long X post with an example after the opening")
	require.Equal(t, "social-post", list[0].ID)
	require.Contains(t, list[0].Instructions, "expand")
	require.NotContains(t, list[0].Instructions, "280")
}
