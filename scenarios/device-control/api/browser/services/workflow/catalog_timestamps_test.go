package workflow

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/workflows"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"google.golang.org/protobuf/proto"
)

func TestCatalogTimestampsSurviveBareAndNestedWorkflowRoundTrips(t *testing.T) {
	const created = "2020-08-13T03:14:07.123456789Z"
	const updated = "2021-10-22T07:16:29.567Z"
	for _, tc := range []struct {
		name, created, updated, folder, envelope string
	}{
		{"bare-snake", "created_at", "updated_at", "folder_path", ""},
		{"bare-camel", "createdAt", "updatedAt", "folderPath", ""},
		{"summary", "created_at", "updated_at", "folder_path", "flow_definition"},
		{"nested-camel", "createdAt", "updatedAt", "folderPath", "definitionV2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			project := &database.ProjectIndex{ID: uuid.New(), FolderPath: t.TempDir()}
			id := uuid.NewString()
			source := map[string]any{
				"id": id, "name": "First run", "version": 3,
				tc.folder: "/checks", tc.created: created, tc.updated: updated,
			}
			graph := source
			if tc.envelope != "" {
				graph = map[string]any{}
				source[tc.envelope] = graph
			}
			graph["nodes"] = []any{map[string]any{
				"id": "open", "action": map[string]any{
					"type": "ACTION_TYPE_NAVIGATE", "navigate": map[string]any{"scenario": "@scenario/self"},
				},
			}}
			graph["settings"] = map[string]any{"executionViewport": map[string]any{"width": 960, "height": 720}}
			raw, err := json.Marshal(source)
			require.NoError(t, err)
			document, err := workflows.ResolveDocument(source)
			require.NoError(t, err)
			_, err = buildFlowDefinition(document)
			require.NoError(t, err)
			after, err := json.Marshal(source)
			require.NoError(t, err)
			require.Equal(t, raw, after, "decoding changed the source")
			path := filepath.Join(project.FolderPath, "source.workflow.json")
			require.NoError(t, os.WriteFile(path, raw, 0600))
			read := func() *basapi.WorkflowSummary {
				wf, err := ReadWorkflowSummaryFile(context.Background(), project, path)
				require.NoError(t, err)
				require.Equal(t, id, wf.GetId())
				require.Equal(t, "/checks", wf.GetFolderPath())
				require.Equal(t, int32(3), wf.GetVersion())
				require.Equal(t, created, wf.GetCreatedAt().AsTime().Format(time.RFC3339Nano))
				require.Equal(t, updated, wf.GetUpdatedAt().AsTime().Format(time.RFC3339Nano))
				require.Len(t, wf.GetFlowDefinition().GetNodes(), 1)
				return wf
			}
			first := read()
			require.NoError(t, WriteWorkflowInPlace(path, first))
			require.True(t, proto.Equal(first, read()))
		})
	}
}
