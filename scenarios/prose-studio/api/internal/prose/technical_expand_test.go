package prose

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type expansionWriter struct {
	replies []string
	calls   []GatewayRequest
}

func (g *expansionWriter) Generate(_ context.Context, q GatewayRequest) ([]GatewayCandidate, error) {
	g.calls = append(g.calls, q)
	text := strings.Repeat("practical detail ", 40)
	if len(g.replies) > 0 {
		text = g.replies[0]
		g.replies = g.replies[1:]
	}
	return []GatewayCandidate{{Text: text}}, nil
}

func jsonDraft(text string) string {
	raw, _ := json.Marshal(map[string]string{"completeDraft": text})
	return string(raw)
}

func technicalArticleFixture(words int) string {
	return strings.Repeat("existing fact ", words) + "\n\n## Conclusion\n\n" + strings.Repeat("Keep the original key and plan. ", 20)
}

func TestTechnicalArticleExpansionInsertsBeforeConclusion(t *testing.T) {
	service, _ := newTestService(t)
	addition := strings.Repeat("practical detail ", 40)
	g := &expansionWriter{replies: []string{jsonDraft(addition)}}
	service.gateway = g
	s := NewStudio(service)
	body := technicalArticleFixture(140)
	r := Run{
		Request:   Brief{Message: "Write a practical technical article of roughly 500 words.", Context: "A timeout leaves the server request running. Use `prose-studio write manuscript --plan \"$PLAN\" --key \"$BOOK_KEY\"`.", LocalOnly: true},
		Situation: &Situation{ID: "technical-article", NamedDraft: true},
		Drafts:    []string{body},
	}
	prompt := writingPrompt{role: "write.default", input: "unverified plan must not become evidence"}
	require.NoError(t, s.checkLength(t.Context(), &r, prompt))
	expanded := r.Drafts[0]
	require.Equal(t, 1, strings.Count(expanded, "## Conclusion"))
	require.Contains(t, expanded, strings.TrimSpace(addition))
	require.Equal(t, body, strings.Replace(expanded, "\n\n"+strings.TrimSpace(addition), "", 1))
	require.Equal(t, 140, strings.Count(expanded, "existing fact"))
	require.Equal(t, 20, strings.Count(expanded, "Keep the original key and plan."))
	require.Len(t, g.calls, 1)
	q := g.calls[0]
	require.Equal(t, "local_only", q.Locality)
	require.Contains(t, q.Instruction, "missing practical explanation")
	require.Contains(t, q.Instruction, "Keep all surrounding commands")
	require.Contains(t, q.Instruction, "only the new passage")
	require.Contains(t, q.Query, "A timeout leaves the server request running.")
	require.NotContains(t, q.Query, "unverified plan")
	require.NotNil(t, r.LengthRepair)
	require.Contains(t, r.LengthRepair.Events, LengthRepairEvent{Kind: "expand", Outcome: "accepted", Words: len(strings.Fields(addition))})
}

func TestTechnicalExpansionValidationRejectsUnsafeOrFillerPassages(t *testing.T) {
	long := "Subtract the completed requests from the received requests during the same period to count the outstanding operations."
	body := "# Article\n\n" + strings.Repeat("existing explanation ", 60) + "\n\n" + long + "\n\n[1] Source note.\n\n## Conclusion\n\nEnd."
	source := body + " Use `prose-studio write` with --plan and [1] for 12 items."
	useful := "When a call times out, read `prose-studio write` and confirm [1] before retrying with the original key and plan. " + strings.Repeat("Check the saved revision before continuing. ", 6)
	cases := []struct {
		name     string
		addition string
		want     string
	}{
		{"empty", "  ", "empty"},
		{"fence", "```go\nx\n```\n" + useful, "fenced block"},
		{"heading", "## More\n" + useful, "heading"},
		{"list", "- point\n" + useful, "list"},
		{"filler", "It is important to note that " + useful, "filler"},
		{"repeat", long, "repeated existing prose"},
		{"link", useful + " https://example.org/x", "link"},
		{"citation", useful + " [9]", "unsupported citation"},
		{"code", useful + " `invented --flag`", "unsupported inline code"},
		{"flag", useful + " --force", "unsupported flag"},
		{"number", useful + " 99 items", "unsupported number"},
		{"false absence", useful + " No intermediate processing limits were reached during the execution.", "unsupported absence"},
		{"false checkpoint absence", useful + " No checkpoint states remain in the process sequence.", "unsupported absence"},
		{"absolute guarantee", useful + " Retrying always guarantees completion.", "unverified absolute"},
		{"unverified condition", useful + " Only if the status is assembled can you finish.", "unverified condition"},
		{"history distinction", useful + " A historical checkpoint does not preclude later assembly; only an assembled event confirms the final ordered snapshot.", ""},
		{"short", "Too brief.", "too short"},
		{"valid", useful, ""},
	}
	for _, tc := range cases {
		got := technicalExpansionProblem(body, tc.addition, source, 120)
		if tc.want == "" {
			require.Empty(t, got, tc.name)
		} else {
			require.Contains(t, got, tc.want, tc.name)
		}
	}
}

func TestTechnicalExpansionRetriesWithReasonAndKeepsBodyOnFailure(t *testing.T) {
	service, _ := newTestService(t)
	body := technicalArticleFixture(140)
	valid := strings.Repeat("practical detail ", 40)
	g := &expansionWriter{replies: []string{
		strings.Repeat("practical detail ", 20) + " No intermediate processing limits were reached during the execution. " + strings.Repeat("practical detail ", 20),
		"Distinguish a historical checkpoint from the final state. " + valid,
	}}
	service.gateway = g
	r := Run{Request: Brief{Message: "Write roughly 500 words.", LocalOnly: true}, Situation: &Situation{ID: "technical-article"}, Drafts: []string{body}}
	require.NoError(t, NewStudio(service).checkLength(t.Context(), &r, writingPrompt{role: "write.default"}))
	require.Len(t, g.calls, 2)
	require.Contains(t, g.calls[1].Instruction, "previous attempt was rejected because it asserted an unsupported absence")
	require.Contains(t, g.calls[1].Instruction, "Distinguish historical events from final state")
	require.NotContains(t, r.Drafts[0], "No intermediate processing limits were reached")
	require.Contains(t, r.Drafts[0], "Distinguish a historical checkpoint from the final state.")
	require.Contains(t, r.Drafts[0], strings.TrimSpace(valid))

	filler := "In summary, " + strings.Repeat("vague filler ", 60)
	failure := &expansionWriter{replies: []string{filler, filler, filler, filler}}
	service.gateway = failure
	short := "# Workflow\n\n" + strings.Repeat("saved revision ", 145) + "\n\n## Conclusion\n\nKeep the original key and plan."
	r = Run{Request: Brief{Message: "Write roughly 500 words.", LocalOnly: true}, Situation: &Situation{ID: "technical-article"}, Drafts: []string{short}}
	err := NewStudio(service).checkLength(t.Context(), &r, writingPrompt{role: "write.default"})
	require.ErrorContains(t, err, "received 300 words, requested 450–550")
	require.Equal(t, short, r.Drafts[0])
	require.Len(t, failure.calls, 4)
	rejected := false
	for _, event := range r.LengthRepair.Events {
		if event.Kind == "expand" && event.Outcome == "rejected" && strings.Contains(event.Reason, "generic filler") {
			rejected = true
		}
	}
	require.True(t, rejected)
}

func TestTechnicalExpansionPointIgnoresFencedHeadingsAndStaysLocal(t *testing.T) {
	body := strings.Repeat("context ", 80) + "\n```md\n## Summary\n```\n" + strings.Repeat("more ", 80) + "\n## Summary\n\nEnd."
	point, ok := technicalExpansionPoint(body)
	require.True(t, ok)
	require.Equal(t, strings.LastIndex(body, "## Summary"), point)
	_, ok = technicalExpansionPoint("text\n```go\ncode\n")
	require.False(t, ok)

	service, _ := newTestService(t)
	g := &expansionWriter{}
	service.gateway = g
	r := Run{Request: Brief{Message: "Write roughly 500 words."}, Situation: &Situation{ID: "technical-article"}}
	_, ok, err := NewStudio(service).expandTechnicalArticle(t.Context(), &r, writingPrompt{}, body, wordRange{450, 550}, 300)
	require.NoError(t, err)
	require.False(t, ok)
	require.Empty(t, g.calls)
}
