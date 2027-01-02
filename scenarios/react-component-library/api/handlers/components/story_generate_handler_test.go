package components

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	componentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/components"
	domain "react-component-library/internal/components"
)

type storyGenerateService struct {
	domain.Service
	component domain.Component
	updated   domain.Content
	path      string
	input     domain.WriteContentInput
}

func (s *storyGenerateService) Get(context.Context, string) (domain.Component, error) {
	return s.component, nil
}

func (s *storyGenerateService) UpdateContentAt(_ context.Context, id, path string, input domain.WriteContentInput) (domain.Content, error) {
	s.path, s.input = path, input
	return domain.Content{Body: input.Body, SourcePath: s.updated.SourcePath}, nil
}

func TestGenerateComponentStoriesWritesCompilerDerivedContractToDraft(t *testing.T) {
	root := t.TempDir()
	versionDir := filepath.Join(root, "components", "Panel", "versions", "1.0.1-draft.1")
	require.NoError(t, os.MkdirAll(versionDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(versionDir, "Panel.tsx"), []byte(`export function Panel({ tone = "calm" }: { tone?: "calm" | "bold" }) { return <div data-tone={tone}>Panel</div>; }`), 0o600))
	manifest := `{"libraryId":"lib:Panel","entry":"Panel.tsx"}`
	require.NoError(t, os.WriteFile(filepath.Join(root, "components", "Panel", "component.json"), []byte(manifest), 0o600))
	service := &storyGenerateService{
		component: domain.Component{ID: "panel-id", LibraryID: "lib:Panel", Slug: "Panel", DisplayName: "Panel", DraftVersion: "1.0.1-draft.1", ManifestPath: "components/Panel/component.json"},
		updated:   domain.Content{Body: "generated story", SourcePath: "components/Panel/versions/1.0.1-draft.1/story.json"},
	}
	handler := NewAuthoringConnectHandler(AuthoringDeps{Service: service, SourceRoot: root})
	response, err := handler.GenerateComponentStories(context.Background(), connect.NewRequest(&componentsv1.GenerateComponentStoriesRequest{ComponentId: "panel-id"}))
	require.NoError(t, err)
	require.Equal(t, "lib:Panel", response.Msg.ComponentId)
	require.Equal(t, "1.0.1-draft.1", response.Msg.Version)
	require.Equal(t, "story.json", service.path)
	require.Contains(t, service.input.Body, `"role": "anatomy"`)
	require.Contains(t, service.input.Body, `"id": "tone-bold"`)
	require.Contains(t, response.Msg.StoryJson, `"role": "anatomy"`)
	require.Equal(t, 2, int(response.Msg.StoryCount))
}
