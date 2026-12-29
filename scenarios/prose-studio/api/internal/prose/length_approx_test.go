package prose

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestApproximateWordCountTargets(t *testing.T) {
	cases := []struct {
		message string
		want    wordRange
		ok      bool
	}{
		{"Write a practical technical article of roughly 500 words for developers.", wordRange{450, 550}, true},
		{"Write about 800 words.", wordRange{720, 880}, true},
		{"Write an approximately 1,000-word article.", wordRange{900, 1100}, true},
		{"Draft 500 words or so.", wordRange{450, 550}, true},
		{"Draft ~400 words.", wordRange{360, 440}, true},
		{"Write roughly 500 words and about 200 words of notes.", wordRange{}, false},
		{"Write roughly 20 words.", wordRange{}, false},
		{"Write a 900–1,200-word article.", wordRange{900, 1200}, true},
		{"Write roughly 900-1200 words.", wordRange{900, 1200}, true},
	}
	for _, tc := range cases {
		r := Run{Request: Brief{Message: tc.message}, Situation: &Situation{ID: "technical-article"}}
		got, ok := r.lengthTarget()
		require.Equal(t, tc.ok, ok, tc.message)
		require.Equal(t, tc.want, got, tc.message)
	}
	other := Run{Request: Brief{Message: "Write roughly 500 words."}, Situation: &Situation{ID: "social-post"}}
	_, ok := other.lengthTarget()
	require.False(t, ok)
	scoped := Run{Request: Brief{Message: "Write roughly 500 words.", Passage: new(string)}, Situation: &Situation{ID: "technical-article"}}
	_, ok = scoped.lengthTarget()
	require.False(t, ok)
}

type capturingLengthWriter struct {
	sizes    []int
	requests []GatewayRequest
}

func (g *capturingLengthWriter) Generate(_ context.Context, q GatewayRequest) ([]GatewayCandidate, error) {
	g.requests = append(g.requests, q)
	n := g.sizes[0]
	g.sizes = g.sizes[1:]
	return []GatewayCandidate{{Text: strings.Repeat("word ", n), Model: "local"}}, nil
}

func TestApproximateLengthRepairIsBoundedAndTechnical(t *testing.T) {
	service, _ := newTestService(t)
	g := &capturingLengthWriter{sizes: []int{300, 500}}
	service.gateway = g
	s := NewStudio(service)
	r := Run{
		Request:   Brief{Message: "Write a practical technical article of roughly 500 words.", LocalOnly: true},
		Situation: &Situation{ID: "technical-article"},
		Drafts:    []string{strings.Repeat("draft ", 217)},
	}
	require.NoError(t, s.checkLength(t.Context(), &r, writingPrompt{}))
	require.Equal(t, 500, len(strings.Fields(r.Drafts[0])))
	require.Len(t, g.requests, 2)
	require.Contains(t, g.requests[0].Instruction, "Start with the concrete failure")
	require.Contains(t, g.requests[0].Instruction, "Reproduce supplied commands and flags exactly")
	require.NotNil(t, r.LengthRepair)
	require.Len(t, r.LengthRepair.Events, 2)
	require.Equal(t, "accepted", r.LengthRepair.Events[1].Outcome)
}

func TestApproximateLengthRepairStopsAfterTwoAttempts(t *testing.T) {
	service, _ := newTestService(t)
	g := &capturingLengthWriter{sizes: []int{300, 310}}
	service.gateway = g
	s := NewStudio(service)
	r := Run{
		Request:   Brief{Message: "Write a practical technical article of roughly 500 words.", LocalOnly: true},
		Situation: &Situation{ID: "technical-article"},
		Drafts:    []string{strings.Repeat("draft ", 217)},
	}
	err := s.checkLength(t.Context(), &r, writingPrompt{})
	require.ErrorContains(t, err, "received 310 words, requested 450–550")
	require.Len(t, g.requests, 2)
	require.Equal(t, 310, len(strings.Fields(r.Drafts[0])))
}

func TestApproximateLengthNotRepairedWhenRemote(t *testing.T) {
	service, _ := newTestService(t)
	g := &capturingLengthWriter{sizes: []int{500}}
	service.gateway = g
	s := NewStudio(service)
	r := Run{
		Request:   Brief{Message: "Write a practical technical article of roughly 500 words."},
		Situation: &Situation{ID: "technical-article"},
		Drafts:    []string{strings.Repeat("draft ", 217)},
	}
	err := s.checkLength(t.Context(), &r, writingPrompt{})
	require.ErrorContains(t, err, "received 217 words, requested 450–550")
	require.Empty(t, g.requests)
}

func TestTechnicalArticleGuidanceRejectsGenericPreamble(t *testing.T) {
	var article Situation
	err := loadLibrarySituations(func(b []byte) error {
		var v Situation
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		if v.ID == "technical-article" {
			article = v
		}
		return nil
	})
	require.NoError(t, err)
	require.Contains(t, article.Instructions, "Never open with a generic preamble")
	require.Contains(t, article.Instructions, "reproduce it and its flags exactly")
}
