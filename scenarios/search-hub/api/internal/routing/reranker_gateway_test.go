package routing

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	aisearch "github.com/vrooli/ai-go/search"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	inferenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference/inference_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
)

type rerankGatewayStub struct {
	inferenceconnect.UnimplementedInferenceServiceHandler
	request     *inferencev1.RunRequest
	unvalidated bool
}

func (g *rerankGatewayStub) Run(_ context.Context, request *connect.Request[inferencev1.RunRequest]) (*connect.Response[inferencev1.RunResponse], error) {
	g.request = request.Msg
	value := `{"scores":[0.2,0.9]}`
	return connect.NewResponse(&inferencev1.RunResponse{ValueJson: value, Validated: !g.unvalidated}), nil
}

func TestGatewayLLMRerankerCarriesLocalConfidentialContract(t *testing.T) {
	stub := &rerankGatewayStub{}
	path, handler := inferenceconnect.NewInferenceServiceHandler(stub)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	resolve := func(context.Context) (string, error) { return server.URL, nil }
	reranker := newGatewayLLMReranker(resolve, server.Client())
	scores, err := reranker.Rerank(context.Background(), "restart a scenario", []aisearch.RerankCandidate{
		{ID: "first", Text: "Restart help"},
		{ID: "second", Text: "scenario restart"},
	})
	require.NoError(t, err)
	require.Len(t, scores, 2)
	require.Equal(t, "first", scores[0].ID)
	require.Greater(t, scores[1].Score, scores[0].Score)
	require.Equal(t, "judge.default", stub.request.GetRole())
	require.Equal(t, sharedv1.Profile_PROFILE_LOCAL_ONLY, stub.request.GetProfile())
	require.Equal(t, sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL, stub.request.GetPrivacyClass())
	require.Equal(t, searchHubRerankPrivacySource, stub.request.GetPrivacyProvenance())
	require.Contains(t, stub.request.GetSchemaJson(), `"minItems":2,"maxItems":2`)
	require.Equal(t, int32(0), stub.request.GetMaxOutputTokens(), "Gateway role policy owns the output cap")
	require.Contains(t, stub.request.GetSource(), "restart a scenario")
	require.Contains(t, stub.request.GetSource(), "scenario restart")
	stub.unvalidated = true
	_, err = reranker.Rerank(t.Context(), "q", []aisearch.RerankCandidate{{ID: "a"}, {ID: "b"}})
	require.ErrorContains(t, err, "unvalidated")
}

func TestGatewayJudgeRejectsMalformedScoreVectors(t *testing.T) {
	for _, raw := range []string{`{"scores":[0.1]}`, `{"scores":[1,0,1]}`, `{"scores":[0.1,null]}`, `{"scores":[2,9]}`, `{"scores":[-1,0]}`, `{"scores":["0",1]}`} {
		g := gatewayJudge{run: func(context.Context, *inferencev1.RunRequest) (string, error) { return raw, nil }}
		got, err := g.Rerank(t.Context(), "q", []aisearch.RerankCandidate{{ID: "a"}, {ID: "b"}})
		require.ErrorIs(t, err, errInvalidRerankScores, raw)
		require.Empty(t, got)
	}
}
