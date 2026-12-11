package preview

import (
	"testing"

	"github.com/stretchr/testify/require"

	"react-component-library/internal/components"
)

// The contract's option aliases are tried once per run, on the anatomy story.
func TestOptionAliasesRideOnTheAnatomyStoryOnly(t *testing.T) {
	contract := &components.StoryContract{
		Stories: []components.StoryDefinition{{ID: "boundary", Role: "boundary"}, {ID: "default", Role: "anatomy"}, {ID: "other", Role: "axis"}},
		Aliases: []components.StoryAlias{{Prop: "tone", Options: []string{"primary", "quiet"}, SameAs: "default", Reason: "the component draws these the same way"}},
	}
	require.Equal(t, "default", aliasProbeStory(contract))
	require.JSONEq(t, `[{"prop":"tone","options":["primary","quiet"],"sameAs":"default"}]`, aliasClaimsJSON(contract, "default"))
	require.Equal(t, "[]", aliasClaimsJSON(contract, "boundary"), "no other story tries the claims")
	require.Equal(t, "[]", aliasClaimsJSON(contract, "other"))

	contract.Stories = []components.StoryDefinition{{ID: "first", Role: "boundary"}, {ID: "second", Role: "axis"}}
	require.Equal(t, "first", aliasProbeStory(contract), "without an anatomy story the first one carries them")
	require.Equal(t, "[]", aliasClaimsJSON(&components.StoryContract{Stories: contract.Stories}, "first"), "a contract with no aliases has none to try")
	require.Equal(t, "[]", aliasClaimsJSON(nil, "first"))
	require.Empty(t, aliasProbeStory(&components.StoryContract{}))
}
