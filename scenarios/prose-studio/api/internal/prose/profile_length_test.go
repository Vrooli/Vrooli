package prose

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProfileOutputBudgetDoesNotBecomeWordTarget(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	_, err := s.CreateProfile(ctx, Profile{Key: "budget-only", Budget: Budget{MaxOutputTokens: 2048}})
	require.NoError(t, err)
	resolved, err := s.ResolveProfile(ctx, "budget-only")
	require.NoError(t, err)
	require.NotContains(t, resolved.InstructionText, "2048 words")
	require.NotContains(t, resolved.InstructionText, "do not answer with a short summary")
	require.Equal(t, 2048, effectiveOutputCap(resolved.Profile))

	_, err = s.CreateProfile(ctx, Profile{Key: "word-limits", Budget: Budget{MaxOutputTokens: 2048}, Constraints: Constraints{MinWords: 30, MaxWords: 80}})
	require.NoError(t, err)
	resolved, err = s.ResolveProfile(ctx, "word-limits")
	require.NoError(t, err)
	require.Contains(t, resolved.InstructionText, "at least 30 words and at most 80 words")
}
