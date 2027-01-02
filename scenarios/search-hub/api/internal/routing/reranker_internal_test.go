package routing

import (
	"testing"

	"github.com/stretchr/testify/require"

	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
)

func TestApplyRerank_SortsDescendingStable(t *testing.T) {
	candidates := []*routingv1.SearchHit{
		{Id: "a"}, {Id: "b"}, {Id: "c"}, {Id: "d"},
	}
	// b and d tie at 0.5 — stable sort keeps their input order (b before d).
	ranked := applyRerank(candidates, []float64{0.1, 0.5, 0.9, 0.5})
	require.Equal(t, []string{"c", "b", "d", "a"}, ids(ranked))
	require.InDelta(t, 0.9, ranked[0].GetRerankScore(), 1e-9, "rerank_score is set on each hit")
}

func TestApplyRerank_BreaksTiesByOriginalScore(t *testing.T) {
	// A flat reranker scores every candidate 5/10 (→ 0.5). The tie-break must
	// fall back to the original per-provider score so the providers' retrieval
	// signal is preserved instead of arbitrary fan-out order.
	candidates := []*routingv1.SearchHit{
		{Id: "low", Score: 0.30},
		{Id: "high", Score: 0.90},
		{Id: "mid", Score: 0.60},
	}
	ranked := applyRerank(candidates, []float64{0.5, 0.5, 0.5})
	require.Equal(t, []string{"high", "mid", "low"}, ids(ranked),
		"equal rerank scores break ties by original score, descending")
}

func TestFuseGroups_FlattensAllHits(t *testing.T) {
	groups := []*routingv1.ProviderResultGroup{
		{ProviderId: "p1", Hits: []*routingv1.SearchHit{{Id: "a"}, {Id: "b"}}},
		{ProviderId: "p2", Degraded: true}, // no hits ⇒ contributes nothing
		{ProviderId: "p3", Hits: []*routingv1.SearchHit{{Id: "c"}}},
	}
	require.Equal(t, []string{"a", "b", "c"}, ids(fuseGroups(groups, 3)))
}

func ids(hits []*routingv1.SearchHit) []string {
	out := make([]string, len(hits))
	for i, h := range hits {
		out[i] = h.GetId()
	}
	return out
}
