package workflow

import (
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
)

func TestHydrateProjectUsesCatalogIdentityAndTime(t *testing.T) {
	now := time.Now().UTC()
	project := &database.ProjectIndex{ID: uuid.New(), Name: "Indexed name", FolderPath: t.TempDir(), CreatedAt: now.Add(-time.Hour), UpdatedAt: now}
	service := &WorkflowService{}
	for _, description := range []string{"", "An authored description"} {
		if description != "" {
			stale := *project
			stale.ID = uuid.New()
			stale.Name = "Old name"
			require.NoError(t, persistProjectProto(&stale, description))
		}
		pb, err := service.HydrateProject(t.Context(), project)
		require.NoError(t, err)
		require.Equal(t, project.ID.String(), pb.Id)
		require.Equal(t, project.Name, pb.Name)
		require.Equal(t, project.FolderPath, pb.FolderPath)
		require.Equal(t, description, pb.Description)
		require.Equal(t, project.CreatedAt, pb.CreatedAt.AsTime())
		require.Equal(t, project.UpdatedAt, pb.UpdatedAt.AsTime())
	}
	path := projectMetadataPath(project.FolderPath)
	require.NoError(t, os.Remove(path))
	require.NoError(t, os.Symlink(path+"-outside", path))
	require.NoError(t, os.WriteFile(path+"-outside", []byte(`{"description":"other file"}`), 0600))
	_, err := service.HydrateProject(t.Context(), project)
	require.Error(t, err)
}
