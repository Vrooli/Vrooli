package routing

import (
	"context"
	"math"
	"sort"

	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
)

// Reranker fuses the per-provider candidate shortlist into one comparable,
// cross-provider ranked list. It is the merge step the plan (§4) calls out as
// the answer to "raw provider scores aren't comparable": rather than falsely
// interleaving heterogeneous per-provider scores, the reranker re-scores every
// candidate against the query on one scale so they can be ordered together.
//
// The production chain tries a cross-encoder then a local Gateway judge.
type Reranker interface {
	// Rerank scores each candidate against query and returns them as one
	// unified list ordered most-relevant first, with each hit's RerankScore
	// set. An error means the reranker could not produce an ordering (model
	// down, unparseable output); the router treats that as graceful degradation
	// — it keeps the honest by-provider grouping and flags the response degraded
	// rather than failing the query (plan §Phase 6: mandatory degradation).
	Rerank(ctx context.Context, query string, candidates []*routingv1.SearchHit) ([]*routingv1.SearchHit, error)
	// Available reports whether the backing model is reachable. The hot query
	// path does not call this (it relies on Rerank's error for degradation); it
	// exists for the Phase 7 Status surface.
	Available(ctx context.Context) bool
}

// fuseGroups flattens the by-provider grouping into one candidate shortlist for
// the reranker. Degraded groups carry no hits, so they contribute nothing; the
// order here is irrelevant because the reranker reorders by relevance.
func fuseGroups(groups []*routingv1.ProviderResultGroup, count int) []*routingv1.SearchHit {
	out := make([]*routingv1.SearchHit, 0, count)
	for _, g := range groups {
		out = append(out, g.GetHits()...)
	}
	return out
}

// reconcileRerankedCandidates accepts only a complete permutation of the
// supplied candidate identities. It returns the router's original hit objects
// in reranker order, copying back only the rerank score, so a successful but
// malformed reranker cannot invent hits or silently hide one owner's evidence.
func reconcileRerankedCandidates(candidates, ranked []*routingv1.SearchHit) ([]*routingv1.SearchHit, bool) {
	if len(ranked) != len(candidates) {
		return nil, false
	}
	available := make(map[providerHitKey][]*routingv1.SearchHit, len(candidates))
	for _, candidate := range candidates {
		if candidate == nil {
			return nil, false
		}
		key := providerHitKey{candidate.GetProviderId(), passageKey(candidate)}
		available[key] = append(available[key], candidate)
	}
	ordered := make([]*routingv1.SearchHit, 0, len(candidates))
	scores := make([]float64, 0, len(candidates))
	for _, result := range ranked {
		key := providerHitKey{result.GetProviderId(), passageKey(result)}
		score := result.GetRerankScore()
		if result == nil || len(available[key]) == 0 || math.IsNaN(score) || math.IsInf(score, 0) || score < 0 || score > 1 {
			return nil, false
		}
		candidate := available[key][0]
		available[key] = available[key][1:]
		ordered = append(ordered, candidate)
		scores = append(scores, score)
	}
	// Commit scores only after the entire result has passed validation. An
	// invalid late candidate must not leave earlier candidates half-reranked in
	// the by-provider fallback groups.
	for i, candidate := range ordered {
		candidate.RerankScore = scores[i]
	}
	return ordered, true
}

// applyRerank assigns the model's per-candidate scores (indexed positionally,
// already normalized to [0,1]) onto a copy of the candidate slice and returns
// it sorted most-relevant first. The underlying SearchHit pointers are shared
// with the groups, so a hit's RerankScore is visible in both the unified list
// and its provenance group — one fact, two views.
//
// Sort key: rerank_score desc, then the original per-provider normalized Score
// desc as a tie-breaker. The secondary key matters because a small LLM-as-
// reranker often hedges, scoring many homogeneous candidates identically (e.g.
// every "restart"-ish command at 5/10); without it those ties would resolve to
// arbitrary fan-out order, throwing away the providers' own retrieval signal.
// Breaking ties by the original score keeps the order sensible even when the
// reranker is uninformative. The final stable sort makes output deterministic.
func applyRerank(candidates []*routingv1.SearchHit, scores []float64) []*routingv1.SearchHit {
	ranked := make([]*routingv1.SearchHit, len(candidates))
	copy(ranked, candidates)
	for i, h := range ranked {
		if i < len(scores) {
			h.RerankScore = scores[i]
		}
	}
	sortRerankedHits(ranked)
	return ranked
}

func sortRerankedHits(ranked []*routingv1.SearchHit) {
	sort.SliceStable(ranked, func(i, j int) bool {
		ri, rj := ranked[i].GetRerankScore(), ranked[j].GetRerankScore()
		if ri != rj {
			return ri > rj
		}
		return ranked[i].GetScore() > ranked[j].GetScore()
	})
}
