package prose

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReviseReusesSelectedSnapshotLocally(t *testing.T) {
	s, b := setupApplication(t)
	ctx := t.Context()
	g := &storyGateway{}
	s.service.gateway = g
	s.skills = func(context.Context, []string) ([]string, error) { return []string{"original guidance"}, nil }
	b.Count, b.Mode, b.LocalOnly, b.Research = 2, "agent", false, true
	b.ResearchQuery = "public question"
	b.BrowserSources = []BrowserSource{{URL: "https://example.org/extra", RetrievedAt: "2026-01-02T00:00:00Z", Excerpt: "Supplied observation"}}
	s.research = func(context.Context, string, []string) (*ResearchEvidence, error) {
		return &ResearchEvidence{Citations: []ResearchCitation{{URL: "https://example.org/main", ReceiptID: "pin"}}}, nil
	}
	start, err := s.Submit(ctx, b, false)
	require.NoError(t, err)
	require.NoError(t, s.next(ctx))
	start, err = s.Run(ctx, start.ID)
	require.NoError(t, err)
	require.Equal(t, "done", start.Status, start.Error)
	require.Len(t, start.Sources, 2)
	s.research = nil
	s.skills = nil
	_, err = s.service.db.Exec("DELETE FROM job_facts")
	require.NoError(t, err)
	g.calls = nil
	child, err := s.Submit(ctx, Brief{RevisionOf: start.ID, Version: 2, Message: "Tighten the close", Mode: "completion"}, false)
	require.NoError(t, err)
	require.NoError(t, s.next(ctx))
	child, err = s.Run(ctx, child.ID)
	require.NoError(t, err)
	require.Equal(t, "done", child.Status, child.Error)
	require.Len(t, g.calls, 1)
	call := g.calls[0]
	require.Equal(t, "local_only", call.Locality)
	require.Contains(t, call.Query, "Risk first")
	require.Contains(t, call.Query, "Tighten the close")
	require.Contains(t, call.Query, "12 checkout flows")
	require.Contains(t, call.Instruction, "original guidance")
	require.NotContains(t, call.Instruction, "Outcome first")
	require.False(t, child.Request.Research)
	require.Empty(t, child.Request.ResearchQuery)
	require.Equal(t, start.Material, child.Material)
	require.Equal(t, start.Evidence, child.Evidence)
	require.Equal(t, start.Sources, child.Sources)
	require.Len(t, child.Drafts, 1)
	edited, err := s.Submit(ctx, Brief{RevisionOf: child.ID, Draft: "I tested 12 checkout flows using keyboard navigation."}, true)
	require.NoError(t, err)
	require.Equal(t, "done", edited.Status)
	require.Equal(t, start.Evidence, edited.Evidence)
	require.Equal(t, b.Message, edited.OriginalBrief)
	require.NotEmpty(t, edited.Claims[0])
	original, err := s.Run(ctx, start.ID)
	require.NoError(t, err)
	require.Equal(t, start, original)
	for _, bad := range []Brief{{RevisionOf: start.ID, Message: "go", Version: 3}, {RevisionOf: start.ID, Message: "go", Research: true}, {RevisionOf: start.ID, Message: "go", Voice: "new"}, {RevisionOf: start.ID, Message: "go", FactIDs: []string{"new"}}, {RevisionOf: start.ID, Message: "go", Preview: true}, {RevisionOf: start.ID}, {Version: 2, Message: "go"}} {
		_, err = s.Submit(ctx, bad, false)
		require.Error(t, err)
	}
}

func TestManualRevisionKeepsOriginalVoice(t *testing.T) {
	service, _ := newTestService(t)
	ctx := t.Context()
	g := &storyGateway{}
	service.gateway = g
	s := NewStudio(service)
	s.skills = func(context.Context, []string) ([]string, error) { return nil, nil }
	_, err := service.CreateStyle(ctx, Style{Key: "personal", Exemplars: []string{"Early sample"}})
	require.NoError(t, err)
	parent, err := s.Submit(ctx, Brief{Situation: "email", Draft: "old", Voice: "personal"}, true)
	require.NoError(t, err)
	_, err = service.CreateStyle(ctx, Style{Key: "personal", Exemplars: []string{"Newer sample"}})
	require.NoError(t, err)
	child, err := s.Submit(ctx, Brief{RevisionOf: parent.ID, Message: "Rewrite", Draft: "edited"}, false)
	require.NoError(t, err)
	require.NoError(t, s.next(ctx))
	require.Equal(t, parent.VoiceVersions, child.VoiceVersions)
	require.Contains(t, g.calls[0].Query, "Early sample")
	require.Contains(t, g.calls[0].Query, "edited")
	require.NotContains(t, g.calls[0].Query, "Newer sample")
}

func TestHistorySummaryOmitsPrivatePayloadAndBoundsUnicodeBrief(t *testing.T) {
	ctx := t.Context()
	service, _ := newTestService(t)
	s := NewStudio(service)
	brief := strings.Repeat("書", 120)
	for i := 0; i < 101; i++ {
		_, err := s.Submit(ctx, Brief{Message: brief + "private ending", Draft: strings.Repeat("private draft ", 400), Context: "confidential notes", LocalOnly: true}, true)
		require.NoError(t, err)
	}
	compact, err := s.History(ctx)
	require.NoError(t, err)
	full, err := s.Runs(ctx)
	require.NoError(t, err)
	require.Len(t, compact, 100)
	for i, row := range compact {
		require.Equal(t, full[i].ID, row.ID)
		require.Equal(t, brief, row.Request.Message)
		require.True(t, row.Request.LocalOnly)
		require.Equal(t, 1, row.Request.Count)
	}
	summary, err := json.Marshal(compact)
	require.NoError(t, err)
	detailed, err := json.Marshal(full)
	require.NoError(t, err)
	t.Logf("100 manual drafts: full %d bytes, summaries %d bytes", len(detailed), len(summary))
	require.NotContains(t, string(summary), "private")
	require.NotContains(t, string(summary), "confidential")
}

func TestPassageEditKeepsRestOfDraftOutsideGeneration(t *testing.T) {
	ctx := t.Context()
	svc, _ := newTestService(t)
	g := &storyGateway{}
	svc.gateway = g
	s := NewStudio(svc)
	s.skills = func(context.Context, []string) ([]string, error) { return []string{"guidance"}, nil }
	const source = "Private first page\n[[page-break]]\n# Work\n| **Filler words** | [Work](https://example.org/private) |"
	original, err := s.Submit(ctx, Brief{Situation: "resume", Message: "Improve my résumé", Draft: source}, true)
	require.NoError(t, err)
	for _, bad := range []string{"", "missing", "Work", "ivate", "**Filler words**", "example.org", "page-break", "Filler words** |", "first page\n"} {
		_, err := s.Submit(ctx, Brief{RevisionOf: original.ID, Passage: &bad, Message: "tighten"}, false)
		require.Error(t, err, bad)
	}
	phrase := "Filler words"
	result, err := s.Submit(ctx, Brief{RevisionOf: original.ID, Passage: &phrase, Message: "tighten", Mode: "agent", Count: 2}, false)
	require.NoError(t, err)
	require.NoError(t, s.next(ctx))
	result, err = s.Run(ctx, result.ID)
	require.NoError(t, err)
	require.Equal(t, "done", result.Status, result.Error)
	require.Equal(t, []string{strings.Replace(source, phrase, "Outcome first", 1), strings.Replace(source, phrase, "Risk first", 1)}, result.Drafts)
	require.Len(t, g.calls, 3)
	for _, call := range g.calls {
		require.Equal(t, "local_only", call.Locality)
		require.Contains(t, call.Query, phrase)
		require.NotContains(t, call.Query, "Private first")
		require.NotContains(t, call.Query, "example.org")
	}
	child, err := s.Submit(ctx, Brief{RevisionOf: result.ID, Message: "next"}, false)
	require.NoError(t, err)
	require.Nil(t, child.Request.Passage)
}
