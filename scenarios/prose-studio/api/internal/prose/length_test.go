package prose

import (
	"context"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

func TestWordRangeScope(t *testing.T) {
	r := Run{Request: Brief{Message: "Write a 900–1,200-word article."}, Situation: &Situation{ID: "technical-article"}}
	target, ok := r.lengthTarget()
	require.True(t, ok)
	require.Equal(t, wordRange{900, 1200}, target)
	r.Request.Passage = new(string)
	_, ok = r.lengthTarget()
	require.False(t, ok)
	r.Request.Passage = nil
	r.Request.Message = "Write a 500-600 word discussion plus a 300 to 400 word reply."
	_, ok = r.lengthTarget()
	require.False(t, ok)
}

type lengthWriter struct{ sizes []int }

func (g *lengthWriter) Generate(_ context.Context, q GatewayRequest) ([]GatewayCandidate, error) {
	n := g.sizes[0]
	g.sizes = g.sizes[1:]
	return []GatewayCandidate{{Text: strings.Repeat("word ", n), Model: "local"}}, nil
}

func TestRepairBoundedAndHonest(t *testing.T) {
	service, _ := newTestService(t)
	g := &lengthWriter{sizes: []int{420, 550}}
	service.gateway = g
	s := NewStudio(service)
	r := Run{Request: Brief{Message: "Write 500 to 600 words."}, Situation: &Situation{ID: "research-essay"}, Drafts: []string{"too short"}}
	require.ErrorContains(t, s.checkLength(t.Context(), &r, writingPrompt{}), "received 2 words")
	require.Len(t, g.sizes, 2)
	r.Request.LocalOnly = true
	require.NoError(t, s.checkLength(t.Context(), &r, writingPrompt{}))
	require.Len(t, strings.Fields(r.Drafts[0]), 550)
	g.sizes = []int{450, 740}
	r.Drafts = []string{"try again"}
	require.ErrorContains(t, s.checkLength(t.Context(), &r, writingPrompt{}), "received 450 words")
	require.Len(t, strings.Fields(r.Drafts[0]), 450)
}

func TestManuscriptDelimiterIsNotReaderText(t *testing.T) {
	r := Run{Request: Brief{Message: "Use literal delimiter [[END 3]]."}}
	require.Equal(t, 2, r.draftWordCount("Last page.\n[[END 3]]"))
	require.Equal(t, 4, r.draftWordCount("Last page.\n[[END 4]]"))
}
