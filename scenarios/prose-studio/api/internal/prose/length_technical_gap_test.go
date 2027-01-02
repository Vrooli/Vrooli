package prose

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func technicalShortfallDraft(words int) string {
	return strings.Repeat("context ", words-3) + "\n\n## Conclusion\n\nEnd."
}

func TestTechnicalArticleExtraRepairCoversInitialLargeShortfalls(t *testing.T) {
	for _, words := range []int{371, 302} {
		service, _ := newTestService(t)
		filler := "In summary, " + strings.Repeat("vague filler ", 60)
		addition := strings.TrimSpace(strings.Repeat("practical detail ", (450-words+1)/2))
		g := &expansionWriter{replies: []string{filler, filler, filler, filler, jsonDraft(addition)}}
		service.gateway = g
		body := technicalShortfallDraft(words)
		require.Equal(t, words, len(strings.Fields(body)))
		r := Run{
			Request:   Brief{Message: "Write roughly 500 words.", LocalOnly: true},
			Situation: &Situation{ID: "technical-article"},
			Drafts:    []string{body},
		}
		require.NoError(t, NewStudio(service).checkLength(t.Context(), &r, writingPrompt{role: "write.default"}))
		got := r.Drafts[0]
		count := len(strings.Fields(got))
		require.GreaterOrEqual(t, count, 450)
		require.LessOrEqual(t, count, 550)
		require.Equal(t, 1, strings.Count(got, "## Conclusion"))
		require.Equal(t, words-3, strings.Count(got, "context"))
		require.Equal(t, 1, strings.Count(got, addition))
		require.NotContains(t, got, "vague filler")
		require.LessOrEqual(t, len(g.calls), 5)
		for _, call := range g.calls {
			require.Equal(t, "local_only", call.Locality)
		}
	}
}
