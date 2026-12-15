package prose

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVoiceUsesPinnedLocalSamples(t *testing.T) {
	service, _ := newTestService(t)
	g := &storyGateway{}
	service.gateway = g
	s := NewStudio(service)
	ctx := t.Context()
	s.skills = func(context.Context, []string) ([]string, error) { return nil, nil }
	create := func(style Style) { _, err := service.CreateStyle(ctx, style); require.NoError(t, err) }
	create(Style{Key: "base", Exemplars: []string{"Private sample for voice only."}})
	create(Style{Key: "buyer", Parent: "base", Directives: []string{"Keep it conversational"}, AntiPatterns: []string{"New chapter"}})
	b := Brief{Voice: "buyer", Message: "Write a thank you email", Count: 1}
	r, err := s.Submit(ctx, b, false)
	require.NoError(t, err)
	require.True(t, r.Request.LocalOnly)
	create(Style{Key: "base", Exemplars: []string{"Unselected newer text"}})
	create(Style{Key: "buyer", Directives: []string{"Use the new version"}})
	require.NoError(t, s.next(ctx))
	saved, err := s.Run(ctx, r.ID)
	require.NoError(t, err)
	require.Equal(t, "done", saved.Status, saved.Error)
	require.Equal(t, []VoiceVersion{{"buyer", 1}, {"base", 1}}, saved.VoiceVersions)
	require.Len(t, g.calls, 2)
	for _, call := range g.calls {
		require.Equal(t, "local_only", call.Locality)
	}
	require.NotContains(t, g.calls[0].Query, "Private sample")
	require.Contains(t, g.calls[1].Query, "Private sample")
	require.Contains(t, g.calls[1].Query, "Keep it conversational")
	require.NotContains(t, g.calls[1].Query, "Unselected newer text")
	require.NotContains(t, g.calls[1].Query, "Use the new version")
	payload, err := json.Marshal(saved)
	require.NoError(t, err)
	require.NotContains(t, string(payload), "Private sample")
	list, err := s.Voices(ctx)
	require.NoError(t, err)
	require.Equal(t, []VoiceVersion{{"base", 2}, {"buyer", 2}}, list)
	b.Research = true
	_, err = s.Submit(ctx, b, false)
	require.ErrorContains(t, err, "web research")
	b.Research = false
	b.Voice = "nonexistent"
	_, err = s.Submit(ctx, b, false)
	require.ErrorContains(t, err, "unavailable")
}

// Use synthetic exemplars in an isolated database. The sign-off comes only
// from the pinned directive, while all scheduling facts must come from the brief.
func TestLiveLocalVoice(t *testing.T) {
	if os.Getenv("PROSE_STUDIO_VOICE_TEST") != "1" {
		t.Skip("opt-in local voice test")
	}
	ctx := t.Context()
	service, _ := newTestService(t)
	service.gateway = HTTPGateway{BaseURL: os.Getenv("AI_GATEWAY_URL")}
	studio := NewStudio(service)
	_, err := service.CreateStyle(ctx, Style{Key: "synthetic", Directives: []string{"End the email with the exact sign-off 'All the best, Rowan'. Keep the body to two short sentences."}, Exemplars: []string{"Mira, the violet pencils arrived Tuesday. Can you check the order?"}})
	require.NoError(t, err)
	run, err := studio.Submit(ctx, Brief{Voice: "synthetic", Message: "Write a short email to Sam confirming our Thursday design review. Ask for the revised mockup.", Count: 1}, false)
	require.NoError(t, err)
	require.True(t, run.Request.LocalOnly)
	require.NoError(t, studio.next(ctx))
	result, err := studio.Run(ctx, run.ID)
	require.NoError(t, err)
	require.Equal(t, "done", result.Status, result.Error)
	require.Len(t, result.Drafts, 1)
	t.Log(result.Model, result.Drafts[0])
	draft := strings.ToLower(strings.Join(strings.Fields(result.Drafts[0]), " "))
	for _, want := range []string{"sam", "thursday", "all the best, rowan"} {
		require.Contains(t, draft, want)
	}
	for _, avoid := range []string{"mira", "violet", "pencil", "tuesday"} {
		require.NotContains(t, draft, avoid)
	}
}
