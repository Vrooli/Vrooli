package components

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGenerateStoryContractAddsCoverageAndPreservesArgOnlyStories(t *testing.T) {
	surface := PropSurface{Status: PropSurfaceResolved, Fields: []PropField{
		{Path: "tone", Kind: StoryFieldEnum, Options: []string{"default", "primary", "danger"}, Default: "default"},
		{Path: "label", Kind: StoryFieldText, Renderable: true},
		{Path: "items", Kind: StoryFieldArray, Renderable: true, Usage: []string{PropUsageChild}, Item: &PropItem{Kind: StoryFieldText}},
	}}
	raw := []byte(`{"schemaVersion":5,"kind":"component","environment":{"fixtures":[]},"stories":[{"id":"default","name":"Default","args":{"tone":"default","label":"Save changes","items":[]}},{"id":"legacy-primary","name":"Primary","args":{"tone":"primary"}}]}`)
	generated, err := GenerateStoryContractFromSurface(raw, surface, "Button")
	require.NoError(t, err)
	contract, diagnostics := ParseStoryContract(generated)
	require.Empty(t, StoryContractErrors(diagnostics))
	require.NotNil(t, contract)
	require.Equal(t, 1, countStory(contract, "anatomy"))
	require.Equal(t, 1, countStory(contract, "tone-danger"))
	require.Equal(t, 1, countStory(contract, "label-empty"))
	require.Equal(t, 1, countStory(contract, "label-overflow"))
	require.Equal(t, 1, countStory(contract, "items-one"))
	require.Equal(t, 1, countStory(contract, "items-many"))
	gaps, err := StoryCoverageGaps(contract, surface, nil, "")
	require.NoError(t, err)
	require.Empty(t, gaps)

	var legacyArgs map[string]json.RawMessage
	for _, story := range contract.Stories {
		if story.ID == "legacy-primary" {
			require.NoError(t, json.Unmarshal(story.Args, &legacyArgs))
		}
	}
	require.JSONEq(t, `"primary"`, string(legacyArgs["tone"]))

	again, err := GenerateStoryContractFromSurface(generated, surface, "Button")
	require.NoError(t, err)
	require.Equal(t, string(generated), string(again), "generation is deterministic and idempotent")
}

func TestInitializeScaffoldUsesGeneratedAnatomy(t *testing.T) {
	root := t.TempDir()
	store := NewFSContentStore(root)
	_, sourcePath, err := store.InitializeComponent(context.Background(), InitializeComponentInput{
		LibraryID: "react-component-library:Panel", Slug: "Panel", DisplayName: "Panel",
		InitialVersion: "1.0.0", FileName: "Panel.tsx",
		InitialSource:    `export default function Panel({ label }: { label?: string }) { return <div>{label}</div>; }`,
		ScaffoldExamples: true,
	})
	require.NoError(t, err)
	raw, err := os.ReadFile(filepath.Join(root, filepath.Dir(filepath.FromSlash(sourcePath)), "story.json"))
	require.NoError(t, err)
	contract, diagnostics := ParseStoryContract(raw)
	require.Empty(t, StoryContractErrors(diagnostics))
	require.NotNil(t, contract)
	require.Equal(t, "anatomy", contract.Stories[0].ID)
	require.Equal(t, "anatomy", contract.Stories[0].Role)
}

func countStory(contract *StoryContract, id string) int {
	count := 0
	for _, story := range contract.Stories {
		if story.ID == id {
			count++
		}
	}
	return count
}
