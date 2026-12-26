package routing

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
)

func TestCollapseDocumentHitsKeepsBestPassageAndReportsMergedCount(t *testing.T) {
	for _, documentType := range []string{"", "doc", "document"} {
		t.Run("type="+documentType, func(t *testing.T) {
			groups := []*routingv1.ProviderResultGroup{{
				ProviderId: "docs",
				Hits: []*routingv1.SearchHit{
					{Type: documentType, Id: "chunk-1", Path: "docs/flows.md", Snippet: "weaker passage", Score: 0.20},
					{Type: documentType, Id: "chunk-2", Path: "docs/flows.md", Snippet: "best passage", Score: 0.80},
					{Type: documentType, Id: "chunk-3", Path: "docs/other.md", Snippet: "other document", Score: 0.70},
				},
			}}

			// External fallback can run the collapse again on existing groups.
			for range 2 {
				got := collapseDocumentHits(groups)
				require.Len(t, got, 1)
				require.Len(t, got[0].GetHits(), 2)
				require.Equal(t, "best passage", got[0].GetHits()[0].GetSnippet())
				require.EqualValues(t, 2, got[0].GetHits()[0].GetMergedCount())
				require.EqualValues(t, 1, got[0].GetHits()[1].GetMergedCount())
			}
		})
	}
}

func TestCollapseDocumentHitsPreservesPaperRevisionsWithSameLocator(t *testing.T) {
	groups := []*routingv1.ProviderResultGroup{{
		ProviderId: "scholarly",
		Hits: []*routingv1.SearchHit{
			{Type: "paper", Id: "paper-v1", Path: "https://example.org/paper", Score: 0.7},
			{Type: "paper", Id: "paper-v2", Path: "https://example.org/paper", Score: 0.9},
		},
	}}

	hits := collapseDocumentHits(groups)[0].GetHits()
	require.Len(t, hits, 2)
	require.Equal(t, "paper-v1", hits[0].GetId())
	require.Equal(t, "paper-v2", hits[1].GetId())
}

func TestCollapseDocumentHitsDoesNotCrossProviderGroups(t *testing.T) {
	groups := []*routingv1.ProviderResultGroup{
		{ProviderId: "one", Hits: []*routingv1.SearchHit{{Id: "a", Path: "same.md", Score: 0.4}}},
		{ProviderId: "two", Hits: []*routingv1.SearchHit{{Id: "b", Path: "same.md", Score: 0.9}}},
	}

	got := collapseDocumentHits(groups)
	require.Len(t, got[0].GetHits(), 1)
	require.Len(t, got[1].GetHits(), 1)
	require.EqualValues(t, 1, got[0].GetHits()[0].GetMergedCount())
	require.EqualValues(t, 1, got[1].GetHits()[0].GetMergedCount())
}

func TestCategoryAloneNeverIdentifiesEvidence(t *testing.T) {
	for _, blank := range []string{"", "   "} {
		first := &routingv1.SearchHit{Type: "skill", Id: blank, Path: blank, Title: "first"}
		second := &routingv1.SearchHit{Type: "skill", Id: blank, Path: blank, Title: "second"}
		primary := []*routingv1.ProviderResultGroup{{ProviderId: "catalog", Hits: []*routingv1.SearchHit{first}}}
		extra := []*routingv1.ProviderResultGroup{{ProviderId: "catalog", Hits: []*routingv1.SearchHit{second}}}
		states := newQueryPartStates("compound", []string{"first", "second"}, nil)
		recordQueryPartHits(states[0], primary, routingv1.SearchHitReference_RETRIEVAL_SOURCE_USER_QUERY)
		recordQueryPartHits(states[1], extra, routingv1.SearchHitReference_RETRIEVAL_SOURCE_DERIVED_SEGMENT)
		groups := collapseDocumentHits(mergeIntentHits(primary, extra, 2))
		parts := queryPartEvidence(&routingv1.QueryResponse{Groups: groups}, states)
		require.Len(t, groups[0].Hits, 2)
		for i, part := range parts {
			require.Len(t, part.Evidence, 1)
			require.EqualValues(t, i, part.Evidence[0].GetHitIndex())
		}
	}
}

func BenchmarkCompoundEvidence(b *testing.B) {
	base := make([]*routingv1.SearchHit, 120)
	for i := range base {
		base[i] = &routingv1.SearchHit{Type: "doc", Id: fmt.Sprint(i), Path: fmt.Sprintf("guides/%d", i/3), Score: float64(i)}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		groups := []*routingv1.ProviderResultGroup{{ProviderId: "catalog", Hits: append([]*routingv1.SearchHit(nil), base...)}}
		states := newQueryPartStates("compound", []string{"first", "second", "third"}, nil)
		for _, state := range states {
			recordQueryPartHits(state, groups, routingv1.SearchHitReference_RETRIEVAL_SOURCE_USER_QUERY)
		}
		parts := queryPartEvidence(&routingv1.QueryResponse{Groups: collapseDocumentHits(groups)}, states)
		if len(parts[0].Evidence) != 40 {
			b.Fatal("lost references")
		}
		for _, hit := range base {
			hit.MergedCount = 0
		}
	}
}

func TestRerankCategoryAloneCannotSubstituteAnotherHit(t *testing.T) {
	a := &routingv1.SearchHit{Type: "skill", Title: "first"}
	b := &routingv1.SearchHit{Type: "skill", Title: "second"}
	candidates := []*routingv1.SearchHit{a, b}
	got, ok := reconcileRerankedCandidates(candidates, []*routingv1.SearchHit{b, a})
	require.True(t, ok)
	require.Same(t, b, got[0])
	_, ok = reconcileRerankedCandidates(candidates, []*routingv1.SearchHit{a, {Type: "skill", Title: "invented"}})
	require.False(t, ok)
}
