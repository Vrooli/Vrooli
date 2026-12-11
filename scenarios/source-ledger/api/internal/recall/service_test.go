package recall

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type source []Node

func (s source) Nodes(context.Context) ([]Node, error) { return s, nil }

// The fake mirrors the real query's contract: wake sees pinned and frontier
// nodes only, and never receives vectors.
func (s source) AmbientNodes(context.Context, int) ([]Node, error) {
	out := make([]Node, 0, len(s))
	for _, n := range s {
		if !n.Pinned && !n.Frontier {
			continue
		}
		n.Vectors = nil
		out = append(out, n)
	}
	return out, nil
}

type embedder struct{ v []float64 }

func (e embedder) EmbedQuery(context.Context, string) ([]float64, error) { return e.v, nil }
func TestRecallKeepsAbsorbedLeafAndCollapsesDescendants(t *testing.T) { // [REQ:VMEM-P0-001] [REQ:VMEM-P0-003] [REQ:VMEM-P0-004]
	now := time.Now()
	svc := NewService(source{{ID: "summary", Text: "weak summary", Vectors: [][]float64{{.1, 1}}, Depth: 1}, {ID: "leaf", ParentID: "summary", EntryID: "leaf", Text: "exact leaf", Vectors: [][]float64{{1, 0}}, CreatedAt: now}}, embedder{[]float64{1, 0}}, Config{})
	recalled, err := svc.Recall(context.Background(), "exact", 10)
	hits := recalled.Hits
	require.NoError(t, err)
	require.Len(t, hits, 1)
	require.Equal(t, "leaf", hits[0].Node.ID)
}

func TestWakePinsFirstAndSubjectsPinsToWholeViewBudget(t *testing.T) { // [REQ:VMEM-P0-006] [REQ:VMEM-P0-008]
	now := time.Now()
	svc := NewService(source{{ID: "p1", Pinned: true, Text: "one\ntwo", CreatedAt: now}, {ID: "p2", Pinned: true, Text: "three\nfour", CreatedAt: now}, {ID: "frontier", Frontier: true, Text: "later", CreatedAt: now}}, embedder{}, Config{WakeBudget: 3})
	wake, err := svc.Wake(context.Background(), 0)
	require.NoError(t, err)
	require.True(t, wake.Overflow)
	require.Len(t, wake.Hits, 2)
	require.Equal(t, "p1", wake.Hits[0].Node.ID)
	require.Equal(t, 3, wake.LinesUsed)
	require.Equal(t, 1, wake.Refused)
}

func TestRecallCollapsesDescendantsWhenAncestorWins(t *testing.T) {
	svc := NewService(source{{ID: "summary", Text: "summary", Vectors: [][]float64{{1, 0}}, Depth: 1}, {ID: "leaf", ParentID: "summary", Text: "leaf", Vectors: [][]float64{{.8, 0}}}}, embedder{[]float64{1, 0}}, Config{})
	recalled, err := svc.Recall(context.Background(), "summary", 10)
	hits := recalled.Hits
	require.NoError(t, err)
	require.Len(t, hits, 1)
	require.Equal(t, "summary", hits[0].Node.ID)
	require.Equal(t, []Node{{ID: "leaf", ParentID: "summary", Text: "leaf", Vectors: [][]float64{{.8, 0}}}}, hits[0].Descendants)
}

func TestWakeBudgetStableAcrossCorpusSize(t *testing.T) {
	now := time.Now()
	small := make(source, 100)
	large := make(source, 1000)
	for i := range large {
		n := Node{ID: string(rune(i + 1)), Frontier: true, Text: "one line", CreatedAt: now.Add(time.Duration(i) * time.Second)}
		large[i] = n
		if i < len(small) {
			small[i] = n
		}
	}
	for _, nodes := range []source{small, large} {
		wake, err := NewService(nodes, embedder{}, Config{WakeBudget: 20}).Wake(context.Background(), 0)
		require.NoError(t, err)
		require.Len(t, wake.Hits, 20)
	}
}

// The declared unit of a facet's resident budget is entries. Measuring it in
// lines made every facet whose newest memory was longer than its ceiling emit
// nothing at all, so ambient recall collapsed to whichever facet happened to
// hold short entries.
func TestFacetResidentBudgetCountsEntriesNotLines(t *testing.T) { // [REQ:VMEM-P0-005] [REQ:VMEM-P0-008]
	now := time.Now()
	nodes := source{
		{ID: "rule-1", FacetID: "standing-rule", Frontier: true, Text: "a rule\nwith\nmany\nlines\nindeed", CreatedAt: now},
		{ID: "rule-2", FacetID: "standing-rule", Frontier: true, Text: "another rule\nalso\nlong", CreatedAt: now.Add(-time.Minute)},
		{ID: "note-1", FacetID: "gotcha", Frontier: true, Text: "a gotcha\nspanning\nfour\nlines", CreatedAt: now},
	}
	svc := NewService(nodes, embedder{}, Config{WakeBudget: 100, MaxEntryLines: 2, FacetBudgets: map[string]int{"standing-rule": 2, "gotcha": 1}})
	wake, err := svc.Wake(context.Background(), 0)
	require.NoError(t, err)
	require.False(t, wake.Overflow)

	byFacet := map[string]int{}
	for _, h := range wake.Hits {
		byFacet[h.Node.FacetID]++
	}
	require.Equal(t, 2, byFacet["standing-rule"], "a facet fills to its entry ceiling regardless of how long its entries are")
	require.Equal(t, 1, byFacet["gotcha"])
}

func TestWakeExcerptsLongEntriesAndMarksTheTruncation(t *testing.T) { // [REQ:VMEM-P0-008]
	now := time.Now()
	svc := NewService(source{{ID: "long", FacetID: "episode", Frontier: true, Text: "headline\ndetail\ndropped\nalso dropped", CreatedAt: now}}, embedder{}, Config{WakeBudget: 100, MaxEntryLines: 2, FacetBudgets: map[string]int{"episode": 4}})
	wake, err := svc.Wake(context.Background(), 0)
	require.NoError(t, err)
	require.Len(t, wake.Hits, 1)
	require.Equal(t, "headline\ndetail "+truncationMarker, wake.Hits[0].Node.Text)
	require.Equal(t, 2, lines(wake.Hits[0].Node.Text), "an excerpt costs at most MaxEntryLines against the wake budget")
}

func TestWakeCharacterCeilingTruncatesSingleLineEntries(t *testing.T) {
	now := time.Now()
	svc := NewService(source{{ID: "long", Frontier: true, Text: "0123456789abcdef", CreatedAt: now}}, embedder{}, Config{
		WakeBudget: 10, WakeBudgetChars: 10, MaxEntryLines: 2, MaxEntryChars: 6,
	})
	wake, err := svc.Wake(context.Background(), 0)
	require.NoError(t, err)
	require.Len(t, wake.Hits, 1)
	require.Equal(t, "0123 "+truncationMarker, wake.Hits[0].Node.Text)
	require.LessOrEqual(t, wake.CharsUsed, 10)
	require.LessOrEqual(t, chars(wake.Hits[0].Node.Text), 6)
}

func TestWakeExcerptsStructuredContentWithoutChangingRecall(t *testing.T) { // [REQ:VMEM-P0-008]
	content := "Continue the retained boundary; do not repeat accepted checks.\n" + strings.Repeat("界", 220)
	raw, err := json.Marshal(map[string]any{
		"at": "2026-09-27T00:00:00Z", "caller": strings.Repeat("metadata", 40),
		"content": content, "id": "retained-note", "topic": "delivery/current",
	})
	require.NoError(t, err)
	nodes := source{{ID: "retained-note", Text: string(raw), Frontier: true, Vectors: [][]float64{{1, 0}}}}
	svc := NewService(nodes, embedder{[]float64{1, 0}}, Config{WakeBudget: 128, WakeBudgetChars: 12000, MaxEntryLines: 2, MaxEntryChars: 200})
	wake, err := svc.Wake(context.Background(), 0)
	require.NoError(t, err)
	require.Len(t, wake.Hits, 1)
	require.True(t, strings.HasPrefix(wake.Hits[0].Node.Text, "Continue the retained boundary;"))
	require.Contains(t, wake.Hits[0].Node.Text, truncationMarker)
	require.LessOrEqual(t, chars(wake.Hits[0].Node.Text), 200)
	require.LessOrEqual(t, lines(wake.Hits[0].Node.Text), 2)
	require.Equal(t, chars(wake.Hits[0].Node.Text), wake.CharsUsed)
	recalled, err := svc.Recall(context.Background(), "retained boundary", 1)
	hits := recalled.Hits
	require.NoError(t, err)
	require.Len(t, hits, 1)
	require.Equal(t, string(raw), hits[0].Node.Text)
	require.Equal(t, string(raw), nodes[0].Text)
}

func TestWakeStructuredExcerptPreservesUnrecognizedInput(t *testing.T) {
	for _, input := range []string{
		`{"content":42,"id":"number"}`, `{"content":"","id":"empty"}`,
		`{"content":"  ","id":"blank"}`, `{"body":"unrecognized"}`,
		`{"content":"incomplete"`, `[{"content":"array"}]`, "ordinary prose",
	} {
		t.Run(input, func(t *testing.T) { require.Equal(t, input, excerptText(input, 2, 200)) })
	}
	require.Equal(t, "useful prose", excerptText(`{"id":"note","content":"useful prose"}`, 2, 200))
}

func TestWakeWholeViewCharacterCeilingRefusesLaterEntries(t *testing.T) {
	now := time.Now()
	svc := NewService(source{
		{ID: "new", Frontier: true, Text: "1234567890", CreatedAt: now},
		{ID: "old", Frontier: true, Text: "abcdefghij", CreatedAt: now.Add(-time.Minute)},
	}, embedder{}, Config{WakeBudget: 20, WakeBudgetChars: 10, MaxEntryLines: 2, MaxEntryChars: 10})
	wake, err := svc.Wake(context.Background(), 0)
	require.NoError(t, err)
	require.Len(t, wake.Hits, 1)
	require.True(t, wake.Overflow)
	require.Equal(t, 1, wake.Refused)
	require.Equal(t, 10, wake.CharsUsed)
}

func TestWorkRecordExcerptsIdentifyTheirSubjectWithinMaxEntryLines(t *testing.T) { // [REQ:VMEM-P0-008]
	now := time.Now()
	nodes := source{
		{ID: "one", FacetID: "episode", Frontier: true, Text: "Work record from swarm-manager (same-scenario)\nTrigger: first subject\nApproach: implemented", CreatedAt: now},
		{ID: "two", FacetID: "episode", Frontier: true, Text: "Work record from swarm-manager (same-scenario)\nTrigger: second subject\nApproach: implemented", CreatedAt: now.Add(-time.Minute)},
	}
	wake, err := NewService(nodes, embedder{}, Config{WakeBudget: 20, MaxEntryLines: 2, FacetBudgets: map[string]int{"episode": 2}}).Wake(context.Background(), 0)
	require.NoError(t, err)
	require.Len(t, wake.Hits, 2)
	require.NotEqual(t, wake.Hits[0].Node.Text, wake.Hits[1].Node.Text)
}

func TestWakeHonorsCallerLineBudget(t *testing.T) {
	now := time.Now()
	nodes := source{
		{ID: "one", Frontier: true, Text: "one", CreatedAt: now},
		{ID: "two", Frontier: true, Text: "two", CreatedAt: now.Add(-time.Minute)},
	}
	wake, err := NewService(nodes, embedder{}, Config{WakeBudget: 20}).Wake(context.Background(), 1)
	require.NoError(t, err)
	require.Len(t, wake.Hits, 1)
	require.Equal(t, 1, lines(wake.Hits[0].Node.Text))
}

// One oversized memory must not cost its facet the rest of its residency.
func TestWakeSkipsAnOversizedEntryInsteadOfAbandoningTheFacet(t *testing.T) { // [REQ:VMEM-P0-008]
	now := time.Now()
	nodes := source{
		{ID: "huge", FacetID: "episode", Frontier: true, Text: "aaa\nbbb", CreatedAt: now},
		{ID: "small", FacetID: "episode", Frontier: true, Text: "fits", CreatedAt: now.Add(-time.Minute)},
	}
	// Budget 1 admits the one-line entry only; the two-line excerpt must be
	// skipped rather than ending the facet's turn.
	svc := NewService(nodes, embedder{}, Config{WakeBudget: 1, MaxEntryLines: 2, FacetBudgets: map[string]int{"episode": 4}})
	wake, err := svc.Wake(context.Background(), 0)
	require.NoError(t, err)
	require.Len(t, wake.Hits, 1)
	require.Equal(t, "small", wake.Hits[0].Node.ID)
}

// Every facet with a declared residency must be reachable within the default
// budget, or the last facets in sort order silently never appear.
func TestDefaultWakeBudgetSatisfiesEveryDeclaredResidency(t *testing.T) { // [REQ:VMEM-P0-008]
	now := time.Now()
	budgets := map[string]int{"standing-rule": 8, "environment-fact": 4, "gotcha": 4, "episode": 12, "thread": 4, "entity-record": 4}
	var nodes source
	total := 0
	for facet, ceiling := range budgets {
		for i := 0; i < ceiling; i++ {
			nodes = append(nodes, Node{ID: facet + string(rune('a'+i)), FacetID: facet, Frontier: true, Text: "first line\nsecond line\nthird line", CreatedAt: now.Add(-time.Duration(i) * time.Minute)})
			total++
		}
	}
	svc := NewService(nodes, embedder{}, Config{FacetBudgets: budgets})
	wake, err := svc.Wake(context.Background(), 0)
	require.NoError(t, err)
	require.Len(t, wake.Hits, total, "the default wake budget must hold every declared residency at DefaultMaxEntryLines apiece")
}

func TestWakeShapeOmitsRehearsalAndRepresentsResidentFacets(t *testing.T) {
	now := time.Now()
	budgets := map[string]int{"standing-lesson": 2, "decision": 2, "episode": 2, "handoff": 1, "thread": 1, "rehearsal": 0}
	nodes := source{
		{ID: "lesson", FacetID: "standing-lesson", Frontier: true, Text: "lesson", CreatedAt: now},
		{ID: "decision", FacetID: "decision", Frontier: true, Text: "decision", CreatedAt: now},
		{ID: "episode", FacetID: "episode", Frontier: true, Text: "episode", CreatedAt: now},
		{ID: "handoff", FacetID: "handoff", Frontier: true, Text: "handoff", CreatedAt: now},
		{ID: "thread", FacetID: "thread", Frontier: true, Text: "thread", CreatedAt: now},
		{ID: "rehearsal", FacetID: "rehearsal", Frontier: true, Text: "rehearsal", CreatedAt: now},
	}
	wake, err := NewService(nodes, embedder{}, Config{WakeBudget: 20, FacetBudgets: budgets}).Wake(context.Background(), 0)
	require.NoError(t, err)
	counts := map[string]int{}
	for _, hit := range wake.Hits {
		counts[hit.Node.FacetID]++
	}
	require.Zero(t, counts["rehearsal"], "rehearsal artifacts must not enter ambient wake")
	for facet, budget := range budgets {
		if facet == "rehearsal" || budget == 0 {
			continue
		}
		require.GreaterOrEqual(t, counts[facet], 1, "every resident facet must be represented")
		require.LessOrEqual(t, counts[facet], budget, "wake must not exceed facet residency")
	}
}

// Imported memory files open with YAML frontmatter. Rendering that verbatim
// spent an entry's whole excerpt on a delimiter and a slug.
func TestExcerptLeadsWithFrontmatterDescriptionNotTheDelimiter(t *testing.T) { // [REQ:VMEM-P0-008]
	body := "---\nname: never-git-stash-in-vrooli\ndescription: a failed stash push let a trailing pop target an unrelated stash\nmetadata:\n  type: feedback\n---\n\nUse baselines or a worktree instead.\nMore detail here."
	got := excerptText(body, 2)
	require.Equal(t, "a failed stash push let a trailing pop target an unrelated stash\nUse baselines or a worktree instead. "+truncationMarker, got)
}

func TestExcerptFallsBackToNameWhenNoDescription(t *testing.T) {
	require.Equal(t, "some-slug\nprose", excerptText("---\nname: some-slug\n---\nprose", 2))
}

func TestExcerptLeavesNonFrontmatterTextAlone(t *testing.T) {
	require.Equal(t, "plain memory", excerptText("plain memory", 2))
	require.Equal(t, "--- not frontmatter", excerptText("--- not frontmatter", 2))
}

// A query that matches a memory's entities framing must surface it even when the
// topic framing is unrelated. Scoring only the first space made two thirds of the
// embedding corpus dead weight.
func TestRecallScoresAcrossEveryFacetSpace(t *testing.T) { // [REQ:VMEM-P1-005] [REQ:VMEM-P0-003]
	nodes := source{
		{ID: "topic-match", Text: "topic match", Vectors: [][]float64{{.6, .8}}},
		{ID: "entities-match", Text: "entities match", Vectors: [][]float64{{0, 1}, {1, 0}}},
	}
	recalled, err := NewService(nodes, embedder{[]float64{1, 0}}, Config{}).Recall(context.Background(), "q", 10)
	hits := recalled.Hits
	require.NoError(t, err)
	require.Equal(t, "entities-match", hits[0].Node.ID,
		"a perfect match in a secondary space must outrank a partial match in the primary space")
}

// Wake can never emit more than a facet's residency, so the query must not
// carry the rest of the frontier's bodies into memory to reach that answer.
func TestPerFacetLimitIsTheLargestDeclaredResidency(t *testing.T) { // [REQ:VMEM-P0-008]
	svc := NewService(source{}, embedder{}, Config{FacetBudgets: map[string]int{"episode": 12, "gotcha": 4}})
	require.Equal(t, 12, svc.perFacetLimit())

	// With no declared residencies wake walks one recency list, so the line
	// budget is the only bound that can apply.
	require.Equal(t, 40, NewService(source{}, embedder{}, Config{WakeBudget: 40}).perFacetLimit())
}

type downEmbedder struct{}

func (downEmbedder) EmbedQuery(context.Context, string) ([]float64, error) {
	return nil, errors.New("ai-gateway rejected embedding.default route")
}

// The journal must stay searchable when the embedding route is down: recall
// answers lexically and says so instead of failing (it returned HTTP 500 for
// every query on 2026-11-14, which held Search Hub's circuit open).
func TestRecallFallsBackToLexicalWhenEmbeddingIsDown(t *testing.T) {
	nodes := source{
		{ID: "a", EntryID: "a", Text: "validated the breaker recovery probe"},
		{ID: "b", EntryID: "b", Text: "unrelated grocery list"},
		{ID: "c", EntryID: "c", Text: "breaker opened"},
	}
	recalled, err := NewService(nodes, downEmbedder{}, Config{}).Recall(context.Background(), "breaker recovery", 10)
	require.NoError(t, err)
	require.True(t, recalled.Lexical)
	require.Contains(t, recalled.Reason, "semantic scoring unavailable")
	require.Len(t, recalled.Hits, 2, "nodes sharing no query term are not hits")
	require.Equal(t, "a", recalled.Hits[0].Node.EntryID)
	require.Less(t, recalled.Hits[0].Score, 1.0)
}

func TestRecallModerateSemanticMatchDoesNotOverrideFocusedEvidence(t *testing.T) {
	nodes := source{
		{ID: "unrelated", Text: "General progress and recovery discussion", Vectors: [][]float64{{.67, math.Sqrt(1 - .67*.67)}}},
		{ID: "focused", Text: "Lifecycle dependency takeover\n\nPrevious process was still running."},
	}
	svc := NewService(nodes, embedder{[]float64{1, 0}}, Config{})
	result, err := svc.Recall(t.Context(), "What happened during lifecycle dependency takeover?", 5)
	require.NoError(t, err)
	require.Len(t, result.Hits, 2, "semantic-only evidence stays inspectable")
	require.Equal(t, "focused", result.Hits[0].Node.ID)
	require.Less(t, result.Hits[1].Score, 0.6, "a moderate cosine similarity alone is weak evidence")
}
