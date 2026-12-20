package inference

import (
	"context"
	"errors"

	"source-ledger/internal/vector"

	aisearch "github.com/vrooli/ai-go/search"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
)

// FileEmbedder admits only typed, local gateway results for the file recipe.
// The role name alone is mutable and cannot identify a persisted vector.
type FileEmbedder struct {
	client *GatewayClient
	id     string
	input  aisearch.EmbeddingRecipeInput
}

func NewFileEmbedder(client *GatewayClient) (*FileEmbedder, error) {
	if client == nil || client.batch == nil {
		return nil, errors.New("file embeddings require the typed gateway client")
	}
	recipe, err := vector.FileRecipe(queryPrefix, documentPrefix, embeddingInputRunes)
	if err != nil {
		return nil, err
	}
	input, err := recipe.Input()
	if err != nil {
		return nil, err
	}
	return &FileEmbedder{client: client, id: recipe.ID(), input: input}, nil
}

func (e *FileEmbedder) RecipeID() string { return e.id }

func (e *FileEmbedder) validate(resp *inferencev1.EmbedResponse) error {
	if resp.GetProvider() != "ollama" || resp.GetModel() != e.input.ModelID || resp.GetArtifactSha256() != e.input.ArtifactSHA256 || int(resp.GetDimension()) != e.input.Dimensions || resp.GetNormalization() != e.input.Normalization {
		return vector.ErrRecipeMismatch
	}
	for _, v := range resp.GetVectors() {
		if len(v.GetValues()) != e.input.Dimensions {
			return vector.ErrRecipeMismatch
		}
	}
	return nil
}

func (e *FileEmbedder) EmbedQueryFast(ctx context.Context, text string) ([]float64, error) {
	out, err := e.client.embedBatch(ctx, EmbeddingQuery, []string{text}, false, e)
	if err != nil {
		return nil, err
	}
	return out[0], nil
}

func (e *FileEmbedder) EmbedDocumentsWhenIdle(ctx context.Context, texts []string) ([][]float64, error) {
	return e.client.embedBatch(ctx, EmbeddingDocument, texts, true, e)
}
