package routing_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"search-hub/internal/routing"

	aisearch "github.com/vrooli/ai-go/search"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
)

type selectorLegStub struct {
	name      string
	available bool
	probes    int
}

func (s *selectorLegStub) Name() string                   { return s.name }
func (s *selectorLegStub) Available(context.Context) bool { s.probes++; return s.available }
func (s *selectorLegStub) Rerank(_ context.Context, _ string, candidates []aisearch.RerankCandidate) ([]aisearch.RerankScore, error) {
	if !s.available {
		return nil, fmt.Errorf("unavailable leg selected")
	}
	return []aisearch.RerankScore{{ID: candidates[0].ID, Score: 1}}, nil
}
func selectionChain(cross, llm bool) *routing.SharedReranker {
	return routing.NewSharedReranker(aisearch.NewRerankerChain(&selectorLegStub{name: "cross-encoder:test", available: cross}, &selectorLegStub{name: "llm:test", available: llm}))
}

func TestAutomaticSelectionUsesLLMLegWithoutDegrading(t *testing.T) {
	r := routing.NewRouter(routing.Deps{
		Lister: threeProviderLister(), Resolver: threeProviderResolver(), Doer: threeProviderDoer(),
		Reranker: selectionChain(false, true),
	})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "where is the CLI command component declared", Explain: true})
	require.NoError(t, err)
	require.Equal(t, "llm", resp.GetSelectorLeg())
	require.False(t, resp.GetDegraded(), "a named LLM selection leg is not degradation")
	require.Contains(t, resp.GetRoutingExplanation(), "cross-encoder provider pick unavailable; LLM provider pick selected the leading lexical candidate")
}

func TestAutomaticSelectionUsesCrossEncoderLeg(t *testing.T) {
	r := routing.NewRouter(routing.Deps{
		Lister: threeProviderLister(), Resolver: threeProviderResolver(), Doer: threeProviderDoer(),
		Reranker: selectionChain(true, true),
	})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "where is the CLI command component declared"})
	require.NoError(t, err)
	require.Equal(t, "cross_encoder", resp.GetSelectorLeg())
	require.False(t, resp.GetDegraded())
}

func TestAutomaticSelectionUsesLexicalLegOnlyWhenBothModelsFail(t *testing.T) {
	r := routing.NewRouter(routing.Deps{
		Lister: threeProviderLister(), Resolver: threeProviderResolver(), Doer: threeProviderDoer(),
		Reranker: selectionChain(false, false),
	})

	resp, err := r.Query(context.Background(), &routingv1.QueryRequest{Query: "where is the CLI command component declared", Explain: true})
	require.NoError(t, err)
	require.Equal(t, "lexical", resp.GetSelectorLeg())
	require.True(t, resp.GetDegraded())
	require.Contains(t, resp.GetRoutingExplanation(), "cross-encoder and configured reranker fallback unavailable (reranker chain unavailable); lexical provider pick selected (reranker_down)")
}

func TestProviderSelectionSharesAvailabilityAndReservesReplyTime(t *testing.T) {
	cross := &selectorLegStub{name: "cross-encoder:test", available: true}
	chain := routing.NewSharedReranker(aisearch.NewRerankerChain(cross))
	r := routing.NewRouter(routing.Deps{Lister: threeProviderLister(), Resolver: threeProviderResolver(), Doer: threeProviderDoer(), Reranker: chain})
	req := &routingv1.QueryRequest{Query: "where is the CLI command component declared"}
	short, cancel := context.WithTimeout(routing.WithRoutingEvaluation(t.Context()), 300*time.Millisecond)
	defer cancel()
	resp, err := r.Query(short, req)
	require.NoError(t, err)
	require.Equal(t, "lexical", resp.SelectorLeg)
	require.NotEmpty(t, resp.Groups)
	require.Zero(t, cross.probes)
	for range 2 {
		resp, err = r.Query(routing.WithRoutingEvaluation(t.Context()), req)
		require.NoError(t, err)
		require.Equal(t, "cross_encoder", resp.SelectorLeg)
		require.NotEmpty(t, resp.RoutingTrace.Candidates)
	}
	require.Equal(t, 1, cross.probes, "provider selection must reuse the shared chain availability decision")
}
