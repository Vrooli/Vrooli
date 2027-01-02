package prose

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestShowcaseArchive(t *testing.T) {
	ctx := context.Background()
	service, _ := newTestService(t)
	studio := NewStudio(service)
	add := func(text, note string, score int) string {
		r, err := studio.Submit(ctx, Brief{Draft: text, Situation: "email", Showcase: true}, true)
		require.NoError(t, err)
		require.NoError(t, studio.Rate(ctx, Rating{Run: r.ID, Version: 1, Score: score, Note: note}))
		return r.ID
	}
	old := add("Use a consistent SQLite online backup before rehearsal.", "Specify where the backup lives.", 2)
	current := add("Repeat the command with the original plan and key.", "Keep the original key in the first line.", 4)
	private, err := studio.Submit(ctx, Brief{Draft: "Private review"}, true)
	require.NoError(t, err)
	visible := func() *Collection {
		collections, err := studio.Showcase(ctx)
		require.NoError(t, err)
		for _, c := range collections {
			if c.Situation == "email" {
				return c
			}
		}
		t.Fatal("missing email collection")
		return nil
	}
	original := visible()
	before, err := studio.Run(ctx, old)
	require.NoError(t, err)
	for _, bad := range []string{private.ID, "missing"} {
		require.Error(t, studio.SetShowcaseArchived(ctx, []string{old, bad}, true))
		require.Equal(t, original, visible(), "archive must be atomic")
	}
	for range 2 {
		require.NoError(t, studio.SetShowcaseArchived(ctx, []string{old}, true))
	}
	c := visible()
	require.Len(t, c.Examples, 1)
	require.Equal(t, current, c.Examples[0].Run)
	require.Equal(t, 1, c.Rated)
	require.Equal(t, 4., c.Mean)
	feedback, err := studio.localFeedback(ctx, "email")
	require.NoError(t, err)
	require.NotContains(t, feedback, "backup")
	require.Contains(t, feedback, "original key")
	after, err := studio.Run(ctx, old)
	require.NoError(t, err)
	require.Equal(t, before, after)
	require.NoError(t, studio.SetShowcaseArchived(ctx, []string{current, old}, true))
	require.Empty(t, visible().Examples)
	feedback, err = studio.localFeedback(ctx, "email")
	require.NoError(t, err)
	require.Empty(t, feedback)
	for range 2 {
		require.NoError(t, studio.SetShowcaseArchived(ctx, []string{current, old}, false))
	}
	require.Equal(t, original, visible())
	feedback, err = studio.localFeedback(ctx, "email")
	require.NoError(t, err)
	require.Contains(t, feedback, "backup")
}
