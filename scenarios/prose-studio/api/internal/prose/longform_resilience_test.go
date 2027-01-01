package prose

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/textmetrics"
	_ "modernc.org/sqlite"
)

type embeddingFixtureGateway struct {
	*fakeGateway
	dimension int
	embedErr  error
	requests  []EmbeddingRequest
}

func (g *embeddingFixtureGateway) Embed(_ context.Context, req EmbeddingRequest) (EmbeddingResponse, error) {
	g.requests = append(g.requests, req)
	if g.embedErr != nil {
		return EmbeddingResponse{}, g.embedErr
	}
	out := EmbeddingResponse{Dimension: g.dimension}
	for i := range req.Texts {
		vector := make([]float64, g.dimension)
		for j := range vector {
			vector[j] = float64((i + j) % 7)
		}
		out.Vectors = append(out.Vectors, vector)
	}
	return out, nil
}

func newEmbeddingService(t *testing.T, dimension int, embedErr error) (*Service, *embeddingFixtureGateway) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:prose-embedding-test?mode=memory&cache=shared")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, EnsureSchema(db))
	gateway := &embeddingFixtureGateway{fakeGateway: &fakeGateway{}, dimension: dimension, embedErr: embedErr}
	return NewWithGateway(db, gateway), gateway
}

func TestSemanticDocumentCoherence(t *testing.T) {
	t.Run("semantic repetition is measured over embeddings beside lexical [REQ:PS-P0-036]", func(t *testing.T) {
		s, gateway := newEmbeddingService(t, minimumEmbeddingDimension, nil)
		ctx := context.Background()
		_, err := s.CreateProfile(ctx, Profile{Key: "semantic-036", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128}, Composition: CompositionPolicy{SectionCount: 3}, Coherence: CoherenceThresholds{MaxSemanticSectionRepetition: 0.5}})
		require.NoError(t, err)
		doc, err := s.CreateDocument(ctx, Document{Title: "Semantic document", ProfileKey: "semantic-036"}, nil)
		require.NoError(t, err)
		require.NotEmpty(t, gateway.requests)

		texts := committedSectionTextsForTest(t, s, doc)
		vectors := make([][]float64, len(texts))
		for i := range texts {
			vectors[i] = make([]float64, gateway.dimension)
			for j := range vectors[i] {
				vectors[i][j] = float64((i + j) % 7)
			}
		}
		_, expected, err := textmetrics.AnalyzeSetSemantic(texts, vectors)
		require.NoError(t, err)
		coherence := doc.Coherence.(map[string]any)
		require.Equal(t, true, coherence["semantic_measured"])
		require.InDelta(t, expected.MeanSimilarity, coherence["semantic_section_repetition"], 1e-9)
		require.Contains(t, coherence["semantic_basis"], "semantic cosine similarity")
		require.Contains(t, coherence["basis"], "CrossSectionRepetition")
		verdict := coherence["verdict"].(map[string]any)
		require.Equal(t, expected.MeanSimilarity <= 0.5, verdict["semantic_section_repetition"])
	})

	t.Run("missing embedding surface is unavailable not a pass [REQ:PS-P0-036]", func(t *testing.T) {
		s, _ := newTestService(t)
		ctx := context.Background()
		_, err := s.CreateProfile(ctx, Profile{Key: "semantic-036-none", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128}, Composition: CompositionPolicy{SectionCount: 3}, Coherence: CoherenceThresholds{MaxSemanticSectionRepetition: 0.5}})
		require.NoError(t, err)
		doc, err := s.CreateDocument(ctx, Document{Title: "No embedder", ProfileKey: "semantic-036-none"}, nil)
		require.NoError(t, err)
		assertSemanticUnavailable(t, doc)
	})

	t.Run("unreachable embedding tier is unavailable not a pass [REQ:PS-P0-036]", func(t *testing.T) {
		s, _ := newEmbeddingService(t, minimumEmbeddingDimension, errors.New("embedding service offline"))
		ctx := context.Background()
		_, err := s.CreateProfile(ctx, Profile{Key: "semantic-036-down", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128}, Composition: CompositionPolicy{SectionCount: 3}, Coherence: CoherenceThresholds{MaxSemanticSectionRepetition: 0.5}})
		require.NoError(t, err)
		doc, err := s.CreateDocument(ctx, Document{Title: "Downtier embedder", ProfileKey: "semantic-036-down"}, nil)
		require.NoError(t, err)
		assertSemanticUnavailable(t, doc)
	})
}

func assertSemanticUnavailable(t *testing.T, doc Document) {
	t.Helper()
	coherence := doc.Coherence.(map[string]any)
	require.Equal(t, false, coherence["semantic_measured"])
	require.Contains(t, coherence["semantic_unavailable"], "embedding_unavailable")
	require.NotContains(t, coherence, "semantic_section_repetition", "an unavailable measurement must not be published as a number")
	verdict := coherence["verdict"].(map[string]any)
	require.Equal(t, false, verdict["semantic_section_repetition"], "an unavailable required measurement is not a pass")
	require.Equal(t, false, verdict["coherent"])
}

type provenanceFixtureGateway struct {
	inner *fakeGateway
	calls []GatewayRequest
}

func (g *provenanceFixtureGateway) Generate(ctx context.Context, req GatewayRequest) ([]GatewayCandidate, error) {
	g.calls = append(g.calls, req)
	if strings.HasPrefix(req.Query, "Create a concise ordered outline") {
		return []GatewayCandidate{{Text: makeOutlineJSON(3), Provider: "outline-provider", Model: "outline-model", InputTokens: 11, OutputTokens: 7, CostMicros: 100}}, nil
	}
	candidates, err := g.inner.Generate(ctx, req)
	if err != nil {
		return nil, err
	}
	provider, model := "section-provider", "section-model"
	if len(req.Negative.Rejected) > 0 {
		provider, model = "repair-provider", "repair-model"
	}
	for i := range candidates {
		candidates[i].Provider, candidates[i].Model = provider, model
		candidates[i].InputTokens, candidates[i].OutputTokens, candidates[i].CostMicros = 20, 10, 50
	}
	return candidates, nil
}

func TestWholeDocumentProvenance(t *testing.T) {
	t.Run("assembled document reports outline section and repair requests [REQ:PS-P0-037]", func(t *testing.T) {
		db, err := sql.Open("sqlite", "file:prose-provenance-test?mode=memory&cache=shared")
		require.NoError(t, err)
		db.SetMaxOpenConns(1)
		t.Cleanup(func() { _ = db.Close() })
		require.NoError(t, EnsureSchema(db))
		gateway := &provenanceFixtureGateway{inner: &fakeGateway{}}
		s := NewWithGateway(db, gateway)
		ctx := context.Background()
		_, err = s.CreateProfile(ctx, Profile{
			Key: "provenance-037", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128},
			Composition: CompositionPolicy{SectionCount: 3, MaxRepairRounds: 1},
			Coherence:   CoherenceThresholds{MaxCrossSectionRepetition: 0.01},
		})
		require.NoError(t, err)
		doc, err := s.CreateDocument(ctx, Document{Title: "Costed requests", ProfileKey: "provenance-037"}, nil)
		require.NoError(t, err)
		requireProvenanceCalls(t, gateway.calls)

		require.Equal(t, 3, doc.Provenance.SectionCount)
		require.Equal(t, int64(700), doc.Provenance.TotalCostMicros)
		require.Equal(t, 251, doc.Provenance.InputTokens)
		require.Equal(t, 127, doc.Provenance.OutputTokens)
		require.Equal(t, []string{"outline-provider", "section-provider", "repair-provider"}, doc.Provenance.Providers)
		require.Equal(t, []string{"outline-model", "section-model", "repair-model"}, doc.Provenance.Models)
	})
}

func requireProvenanceCalls(t *testing.T, calls []GatewayRequest) {
	t.Helper()
	outline, sections, repairs := 0, 0, 0
	for _, call := range calls {
		switch {
		case strings.HasPrefix(call.Query, "Create a concise ordered outline"):
			outline++
		case isSectionCall(call) && len(call.Negative.Rejected) > 0:
			repairs++
		case isSectionCall(call):
			sections++
		}
	}
	require.Equal(t, 1, outline)
	require.Equal(t, 3, sections)
	require.Equal(t, 1, repairs)
}

func TestLongFormProviderResilience(t *testing.T) {
	t.Run("transient response is re-asked within declared attempts [REQ:PS-P0-038]", func(t *testing.T) {
		failed := false
		s, gateway := newFlakyService(t, func(_ int, req GatewayRequest) error {
			if isSectionCall(req) && !failed {
				failed = true
				return fmt.Errorf("%w: candidate carries no text", ErrMalformedCandidateSet)
			}
			return nil
		})
		ctx := context.Background()
		_, err := s.CreateProfile(ctx, Profile{Key: "resilient-038", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128}, Composition: CompositionPolicy{SectionCount: 3, GatewayAttempts: 3}})
		require.NoError(t, err)
		doc, err := s.CreateDocument(ctx, Document{Title: "Survives one bad response", ProfileKey: "resilient-038"}, nil)
		require.NoError(t, err)
		require.True(t, failed)
		require.Len(t, doc.SectionIDs, 3)
		require.Equal(t, 4, countSectionCalls(gateway.seen), "one retry for the failed step plus one call for each of three sections")
	})

	t.Run("declared attempt budget is not exceeded [REQ:PS-P0-038]", func(t *testing.T) {
		s, gateway := newFlakyService(t, func(_ int, req GatewayRequest) error {
			if isSectionCall(req) {
				return errors.New("provider value failed local validation")
			}
			return nil
		})
		ctx := context.Background()
		_, err := s.CreateProfile(ctx, Profile{Key: "exhausted-038", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128}, Composition: CompositionPolicy{SectionCount: 3, GatewayAttempts: 2}})
		require.NoError(t, err)
		_, err = s.CreateDocument(ctx, Document{Title: "Bounded attempts", ProfileKey: "exhausted-038"}, nil)
		require.ErrorContains(t, err, "failed after 2 attempts")
		require.Equal(t, 2, countSectionCalls(gateway.seen))
	})

	t.Run("caller-side defect is not re-asked [REQ:PS-P0-038]", func(t *testing.T) {
		s, gateway := newFlakyService(t, func(_ int, req GatewayRequest) error {
			if isSectionCall(req) {
				return fmt.Errorf("gateway refused: %w", ErrContextInfeasible)
			}
			return nil
		})
		ctx := context.Background()
		_, err := s.CreateProfile(ctx, Profile{Key: "defect-038", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128}, Composition: CompositionPolicy{SectionCount: 3, GatewayAttempts: 3}})
		require.NoError(t, err)
		_, err = s.CreateDocument(ctx, Document{Title: "Caller defect", ProfileKey: "defect-038"}, nil)
		require.ErrorIs(t, err, ErrContextInfeasible)
		require.Equal(t, 1, countSectionCalls(gateway.seen), "a deterministic caller-side defect yields the same answer on every retry")
	})

	t.Run("undecodable envelope falls to a direct draw on final attempt [REQ:PS-P0-038]", func(t *testing.T) {
		s, gateway := newFlakyService(t, func(_ int, req GatewayRequest) error {
			if isSectionCall(req) && req.Strategy == samplerVSStandard {
				return fmt.Errorf("%w: malformed verbalized entry", ErrMalformedCandidateSet)
			}
			return nil
		})
		ctx := context.Background()
		_, err := s.CreateProfile(ctx, Profile{Key: "envelope-038", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128}, Composition: CompositionPolicy{SectionCount: 3, GatewayAttempts: 3, SectionSamplerKind: samplerVSStandard, SectionCandidates: 5}})
		require.NoError(t, err)
		doc, err := s.CreateDocument(ctx, Document{Title: "Direct fallback", ProfileKey: "envelope-038"}, nil)
		require.NoError(t, err)
		require.Len(t, doc.SectionIDs, 3)
		var sectionCalls []GatewayRequest
		for _, call := range gateway.seen {
			if isSectionCall(call) {
				sectionCalls = append(sectionCalls, call)
			}
		}
		require.Len(t, sectionCalls, 9)
		for i := 0; i < len(sectionCalls); i += 3 {
			require.Equal(t, samplerVSStandard, sectionCalls[i].Strategy)
			require.Equal(t, samplerVSStandard, sectionCalls[i+1].Strategy)
			require.Equal(t, samplerDirect, sectionCalls[i+2].Strategy, "the final attempt must drop the undecodable envelope")
		}
	})
}

func TestLongFormSummariserDegradation(t *testing.T) {
	t.Run("failed summariser degrades to recorded deterministic excerpt [REQ:PS-P0-038]", func(t *testing.T) {
		s, gateway := newFlakyService(t, func(_ int, req GatewayRequest) error {
			if req.Role == "summarize.faithful" {
				return errors.New("summariser unreachable")
			}
			return nil
		})
		ctx := context.Background()
		_, err := s.CreateProfile(ctx, Profile{
			Key: "degrade-038", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128},
			ContextPolicy: ContextPolicy{FullTextTokenBudget: 1, SummarizeBeyond: 1},
			Composition:   CompositionPolicy{SectionCount: 3},
		})
		require.NoError(t, err)
		doc, err := s.CreateDocument(ctx, Document{Title: "Degraded summary", ProfileKey: "degrade-038"}, nil)
		require.NoError(t, err)
		require.Equal(t, "assembled", doc.Status)
		require.Len(t, doc.SectionIDs, 3)
		require.NotEmpty(t, summaryRequestsForFlaky(gateway.seen))

		var last Section
		require.NoError(t, s.loadJSON(ctx, "prose_sections", doc.SectionIDs[2], &last))
		require.NotEmpty(t, last.Context.DegradedSummaryRefs)
		require.Equal(t, last.Context.SummarizedSectionRefs, last.Context.DegradedSummaryRefs)
		for _, id := range last.Context.SummarizedSectionRefs {
			var section Section
			require.NoError(t, s.loadJSON(ctx, "prose_sections", id, &section))
			var candidate Candidate
			require.NoError(t, s.loadJSON(ctx, "prose_candidates", section.CommittedCandidateID, &candidate))
			require.Equal(t, deterministicExcerpt(candidate.Text), last.Context.SectionSummaries[id])
		}
	})
}

func countSectionCalls(calls []GatewayRequest) int {
	count := 0
	for _, call := range calls {
		if isSectionCall(call) {
			count++
		}
	}
	return count
}

func summaryRequestsForFlaky(calls []GatewayRequest) []GatewayRequest {
	var out []GatewayRequest
	for _, call := range calls {
		if call.Role == "summarize.faithful" {
			out = append(out, call)
		}
	}
	return out
}
