package prose

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func technicalChecklistDraft(words int) string {
	head := "# Workflow\n\n"
	tail := "\n\n**Implementation Checklist**\n\n* Verify the saved revision.\n"
	remaining := words - len(strings.Fields(head+tail))
	body := strings.Repeat("existing fact ", remaining/2)
	if remaining%2 == 1 {
		body += "fact "
	}
	return head + strings.TrimSpace(body) + tail
}

func TestTechnicalExpansionPointIncludesBoldClosingHeading(t *testing.T) {
	body := technicalChecklistDraft(416)
	require.Equal(t, 416, len(strings.Fields(body)))
	point, ok := technicalExpansionPoint(body)
	require.True(t, ok)
	require.Equal(t, strings.LastIndex(body, "**Implementation Checklist**"), point)

	fence := "```md\n## Summary\nkeep this exact\n```"
	withFence := "# Workflow\n\n" + strings.Repeat("existing fact ", 120) + "\n\n" + fence + "\n\n" + strings.Repeat("more fact ", 80) + "\n\n**Implementation Checklist**\n\n* Verify it.\n"
	point, ok = technicalExpansionPoint(withFence)
	require.True(t, ok)
	require.Equal(t, strings.LastIndex(withFence, "**Implementation Checklist**"), point)

	service, _ := newTestService(t)
	addition := strings.Repeat("practical detail ", 40)
	g := &expansionWriter{replies: []string{jsonDraft(addition)}}
	service.gateway = g
	r := Run{
		Request:   Brief{Message: "Write a practical technical article of roughly 500 words.", LocalOnly: true},
		Situation: &Situation{ID: "technical-article", NamedDraft: true},
		Drafts:    []string{withFence},
	}
	require.NoError(t, NewStudio(service).checkLength(t.Context(), &r, writingPrompt{role: "write.default"}))
	require.Equal(t, 1, strings.Count(r.Drafts[0], fence))
	require.Equal(t, withFence, strings.Replace(r.Drafts[0], "\n\n"+strings.TrimSpace(addition), "", 1))
}

func TestTechnicalShortfallAddsBoundedSectionRepairOnProgress(t *testing.T) {
	service, _ := newTestService(t)
	body := technicalChecklistDraft(416)
	first := strings.Repeat("practical detail explains condition consequence next action for the reader ", 3)
	second := strings.Repeat("checkpoint confirms saved progress before continuing the operation safely ", 3)
	filler := "In summary, " + strings.Repeat("vague filler ", 30)
	g := &expansionWriter{replies: []string{jsonDraft(first), jsonDraft(filler), jsonDraft(filler), jsonDraft(second)}}
	service.gateway = g
	r := Run{Request: Brief{Message: "Write roughly 500 words.", LocalOnly: true}, Situation: &Situation{ID: "technical-article", NamedDraft: true}, Drafts: []string{body}}
	require.NoError(t, NewStudio(service).checkLength(t.Context(), &r, writingPrompt{role: "write.default"}))
	expanded := r.Drafts[0]
	require.LessOrEqual(t, 450, len(strings.Fields(expanded)))
	require.LessOrEqual(t, len(strings.Fields(expanded)), 550)
	require.Equal(t, 1, strings.Count(expanded, strings.TrimSpace(first)))
	require.Equal(t, 1, strings.Count(expanded, strings.TrimSpace(second)))
	require.Len(t, g.calls, 4)
	for _, q := range g.calls {
		require.Equal(t, "local_only", q.Locality)
	}
}

func TestTechnicalShortfallStopsWithoutProgressAndPreservesClosest(t *testing.T) {
	service, _ := newTestService(t)
	body := technicalChecklistDraft(416)
	filler := "In summary, " + strings.Repeat("vague filler ", 30)
	g := &expansionWriter{replies: []string{
		jsonDraft(filler), jsonDraft(filler),
		jsonDraft(filler), jsonDraft(filler),
		jsonDraft(filler), jsonDraft(filler),
	}}
	service.gateway = g
	r := Run{Request: Brief{Message: "Write roughly 500 words.", LocalOnly: true}, Situation: &Situation{ID: "technical-article", NamedDraft: true}, Drafts: []string{body}}
	err := NewStudio(service).checkLength(t.Context(), &r, writingPrompt{role: "write.default"})
	require.ErrorContains(t, err, "received 416 words, requested 450–550")
	require.NotContains(t, err.Error(), "scenes")
	require.Contains(t, err.Error(), "thinnest sections")
	require.Equal(t, body, r.Drafts[0])
	require.Len(t, g.calls, 6)
}

func TestOtherFormsKeepTwoLengthAttempts(t *testing.T) {
	service, _ := newTestService(t)
	g := &lengthWriter{sizes: []int{480, 480}}
	service.gateway = g
	r := Run{
		Request:   Brief{Message: "Write 500 to 600 words.", LocalOnly: true},
		Situation: &Situation{ID: "research-essay"},
		Drafts:    []string{strings.Repeat("initial ", 446)},
	}
	err := NewStudio(service).checkLength(t.Context(), &r, writingPrompt{})
	require.ErrorContains(t, err, "received 480 words, requested 500–600")
	require.NotContains(t, err.Error(), "scenes")
	require.Contains(t, err.Error(), "thinnest sections")
	require.Len(t, strings.Fields(r.Drafts[0]), 480)
	require.Empty(t, g.sizes)
}

func TestArticleFailureCopyKeepsNovelScenesGuidance(t *testing.T) {
	service, _ := newTestService(t)
	g := &lengthWriter{sizes: []int{600, 600}}
	service.gateway = g
	r := Run{
		Request:   Brief{Message: "Write 900 to 1200 words.", LocalOnly: true},
		Situation: &Situation{ID: "novel-chapter"},
		Drafts:    []string{strings.Repeat("scene ", 700)},
	}
	err := NewStudio(service).checkLength(t.Context(), &r, writingPrompt{})
	require.ErrorContains(t, err, "Split the work into smaller scenes or sections")
}
