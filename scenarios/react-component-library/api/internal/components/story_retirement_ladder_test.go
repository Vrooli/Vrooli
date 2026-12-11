package components_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"react-component-library/internal/components"
)

func storyContractJSON(stories, retired string) string {
	return `{"schemaVersion":5,"kind":"component","args":{"fields":[]},"environment":{"fixtures":[]}` + retired + `,"stories":[` + stories + `]}`
}

const (
	keptStoryJSON        = `{"id":"default","name":"Default","role":"anatomy","args":{},"expect":[{"kind":"visible"}]}`
	interactiveStoryJSON = `{"id":"opens","name":"Opens","args":{},"interactions":[{"kind":"click","target":{"role":"button","name":"Open"}}]}`
)

// Publication refuses a release that silently loses a story that tested
// something, and accepts it once the loss is recorded in `retired`.
func TestDraftCheckRefusesUnexplainedLossOfTestedStories(t *testing.T) {
	_, root, svc, authoring := panelAssets(t)
	ctx := context.Background()
	released := filepath.Join(root, "components", "Panel", "versions", "1.0.0")
	require.NoError(t, os.WriteFile(filepath.Join(released, "story.json"), []byte(storyContractJSON(keptStoryJSON+","+interactiveStoryJSON, "")), 0o600))
	_, err := authoring.BeginComponentVersion(ctx, components.BeginComponentVersionInput{Component: "react-component-library:Panel", Bump: "patch"})
	require.NoError(t, err)
	draft := "1.0.1-draft.1"

	stage := func() components.ComponentVersionCheck {
		t.Helper()
		checked, err := authoring.CheckComponentVersion(ctx, "react-component-library:Panel", draft)
		require.NoError(t, err)
		return checkByStage(t, checked.Checks, "story-retirement")
	}
	require.Equal(t, "passed", stage().Verdict, "an unchanged contract loses nothing")

	_, err = svc.UpdateContentAt(ctx, "react-component-library:Panel", "story.json", components.WriteContentInput{Body: storyContractJSON(keptStoryJSON, "")})
	require.NoError(t, err)
	lost := stage()
	require.Equal(t, "failed", lost.Verdict)
	require.Contains(t, lost.Message, "opens (tested interactions)")
	require.Contains(t, lost.Remediation, "retired")
	_, err = authoring.PublishComponentVersion(ctx, components.PublishComponentVersionInput{Component: "react-component-library:Panel"})
	var failed components.ErrVersionCheckFailed
	require.ErrorAs(t, err, &failed, "publication must refuse the unexplained removal")

	retired := `,"retired":[{"id":"opens","reason":"the Open button moved into the dialog component","replacedBy":"default"}]`
	_, err = svc.UpdateContentAt(ctx, "react-component-library:Panel", "story.json", components.WriteContentInput{Body: storyContractJSON(keptStoryJSON, retired)})
	require.NoError(t, err)
	require.Equal(t, "passed", stage().Verdict, "a recorded retirement explains the removal")
	_, err = authoring.PublishComponentVersion(ctx, components.PublishComponentVersionInput{Component: "react-component-library:Panel"})
	require.NoError(t, err)
}
