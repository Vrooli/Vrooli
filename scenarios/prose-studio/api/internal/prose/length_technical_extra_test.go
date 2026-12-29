package prose

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func nearTargetTechnicalArticle() string {
	return strings.Repeat("context ", 413) + "\n\n## Conclusion\n\nEnd."
}

func TestTechnicalArticleExtraRepairProgressesAcrossTwoPasses(t *testing.T) {
	service, _ := newTestService(t)
	filler := "In summary, " + strings.Repeat("vague filler ", 60)
	g := &expansionWriter{replies: []string{
		filler, filler, filler, filler,
		strings.Repeat("practical detail ", 14),
		strings.Repeat("careful guidance ", 15),
	}}
	service.gateway = g
	body := nearTargetTechnicalArticle()
	r := Run{
		Request:   Brief{Message: "Write roughly 500 words.", LocalOnly: true},
		Situation: &Situation{ID: "technical-article"},
		Drafts:    []string{body},
	}
	require.NoError(t, NewStudio(service).checkLength(t.Context(), &r, writingPrompt{role: "write.default"}))
	require.Len(t, g.calls, 6)
	for _, call := range g.calls {
		require.Equal(t, "local_only", call.Locality)
	}
	got := r.Drafts[0]
	require.Equal(t, 474, len(strings.Fields(got)))
	require.Equal(t, 1, strings.Count(got, "## Conclusion"))
	first := strings.TrimSpace(strings.Repeat("practical detail ", 14))
	second := strings.TrimSpace(strings.Repeat("careful guidance ", 15))
	require.Contains(t, got, first)
	require.Contains(t, got, second)
	require.Equal(t, 413, strings.Count(got, "context"))
	restored := strings.Replace(got, "\n\n"+first, "", 1)
	restored = strings.Replace(restored, "\n\n"+second, "", 1)
	require.Equal(t, body, restored)
}

func TestTechnicalArticleExtraRepairStopsOnStallAndGivesSectionAdvice(t *testing.T) {
	service, _ := newTestService(t)
	filler := "In summary, " + strings.Repeat("vague filler ", 60)
	g := &expansionWriter{replies: []string{filler, filler, filler, filler, filler, filler}}
	service.gateway = g
	body := nearTargetTechnicalArticle()
	r := Run{
		Request:   Brief{Message: "Write roughly 500 words.", LocalOnly: true},
		Situation: &Situation{ID: "technical-article"},
		Drafts:    []string{body},
	}
	err := NewStudio(service).checkLength(t.Context(), &r, writingPrompt{role: "write.default"})
	require.ErrorContains(t, err, "received 416 words, requested 450–550")
	require.ErrorContains(t, err, "sections")
	require.NotContains(t, err.Error(), "smaller scenes")
	require.Equal(t, body, r.Drafts[0])
	require.Len(t, g.calls, 6)
	seenStall := false
	for _, event := range r.LengthRepair.Events {
		if event.Kind == "length" && event.Outcome == "rejected" && event.Reason == "no local progress" {
			seenStall = true
		}
	}
	require.True(t, seenStall)
}

func TestTechnicalArticleExtraRepairSkipsWideGapAndRemoteRoutes(t *testing.T) {
	service, _ := newTestService(t)
	filler := "In summary, " + strings.Repeat("vague filler ", 60)
	g := &expansionWriter{replies: []string{filler, filler, filler, filler, filler, filler}}
	service.gateway = g
	wide := Run{
		Request:   Brief{Message: "Write roughly 500 words.", LocalOnly: true},
		Situation: &Situation{ID: "technical-article"},
		Drafts:    []string{strings.Repeat("context ", 297) + "\n\n## Conclusion\n\nEnd."},
	}
	require.ErrorContains(t, NewStudio(service).checkLength(t.Context(), &wide, writingPrompt{role: "write.default"}), "received 300 words, requested 450–550")
	require.Len(t, g.calls, 4)

	remote := &expansionWriter{}
	service.gateway = remote
	body := nearTargetTechnicalArticle()
	r := Run{
		Request:   Brief{Message: "Write roughly 500 words."},
		Situation: &Situation{ID: "technical-article"},
		Drafts:    []string{body},
	}
	require.ErrorContains(t, NewStudio(service).checkLength(t.Context(), &r, writingPrompt{role: "write.default"}), "sections")
	require.Empty(t, remote.calls)
}
