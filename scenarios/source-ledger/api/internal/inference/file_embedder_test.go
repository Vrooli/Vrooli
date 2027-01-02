package inference

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	inferenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference/inference_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"

	"source-ledger/internal/vector"
)

type fileGateway struct {
	inferenceconnect.InferenceServiceClient
	response *inferencev1.EmbedResponse
	last     *inferencev1.EmbedRequest
}

func (g *fileGateway) Embed(_ context.Context, req *connect.Request[inferencev1.EmbedRequest]) (*connect.Response[inferencev1.EmbedResponse], error) {
	g.last = req.Msg
	return connect.NewResponse(g.response), nil
}
func TestFileEmbeddingsRequireVerifiedArtifactOnBothTasks(t *testing.T) {
	ctx := t.Context()
	gateway := &fileGateway{}
	client := NewGatewayClient(&outcomeRouting{}).WithBatchEmbedding(gateway)
	file, err := NewFileEmbedder(client)
	require.NoError(t, err)
	require.Regexp(t, "^sha256:[a-f0-9]{64}$", file.RecipeID())
	t.Logf("file recipe %s", file.RecipeID())
	matching := func() *inferencev1.EmbedResponse {
		values := make([]float64, 768)
		values[0] = 1
		return &inferencev1.EmbedResponse{Provider: "ollama", Model: "nomic-embed-text:latest", ArtifactSha256: "0a109f422b47e3a30ba2b10eca18548e944e8a23073ee3f3e947efcf3c45e59f", Dimension: 768, Normalization: "l2", Vectors: []*inferencev1.EmbeddingVector{{Values: values}}}
	}
	gateway.response = matching()
	doc, err := file.EmbedDocumentsWhenIdle(ctx, []string{"  decision  "})
	require.NoError(t, err)
	require.Len(t, doc, 1)
	require.Equal(t, []string{"search_document: decision"}, gateway.last.Texts)
	require.Equal(t, "source_ledger.research_files", gateway.last.PrivacyProvenance)
	require.Equal(t, sharedv1.Profile_PROFILE_LOCAL_ONLY, gateway.last.Profile)
	gateway.response.ArtifactSha256 = strings.Repeat("b", 64)
	_, err = file.EmbedDocumentsWhenIdle(ctx, []string{"decision"})
	require.ErrorIs(t, err, vector.ErrRecipeMismatch)
	gateway.response = matching()
	query, err := file.EmbedQueryFast(ctx, "decision")
	require.NoError(t, err)
	require.Equal(t, doc[0], query)
	require.Equal(t, []string{"search_query: decision"}, gateway.last.Texts)
	for name, mutate := range map[string]func(*inferencev1.EmbedResponse){
		"missing":      func(r *inferencev1.EmbedResponse) { r.ArtifactSha256 = "" },
		"same-width":   func(r *inferencev1.EmbedResponse) { r.ArtifactSha256 = strings.Repeat("a", 64) },
		"model":        func(r *inferencev1.EmbedResponse) { r.Model = "other" },
		"scale":        func(r *inferencev1.EmbedResponse) { r.Normalization = "none" },
		"provider":     func(r *inferencev1.EmbedResponse) { r.Provider = "other" },
		"dimension":    func(r *inferencev1.EmbedResponse) { r.Dimension = 512 },
		"short-vector": func(r *inferencev1.EmbedResponse) { r.Vectors[0].Values = r.Vectors[0].Values[:1] },
	} {
		t.Run(name, func(t *testing.T) {
			gateway.response = matching()
			mutate(gateway.response)
			v, err := file.EmbedQueryFast(ctx, "sensitive fixture")
			require.ErrorIs(t, err, vector.ErrRecipeMismatch)
			require.NotContains(t, err.Error(), "sensitive fixture")
			require.Nil(t, v)
		})
	}
}
