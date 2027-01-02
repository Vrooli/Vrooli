package replay

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	basevidence "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/evidence"
)

func TestArtifactCatalogProjectsSortedMetadataAndProtectsHAR(t *testing.T) {
	root := t.TempDir()
	executionID := uuid.New()
	for kind, files := range map[string]map[string]string{
		"videos": {"z.mp4": "video bytes", "a.mp4": "video bytes"},
		"traces": {"trace.zip": "trace bytes", "z-opaque": "plain artifact bytes"},
		"har":    {"capture.har": `{"log":{}}`},
	} {
		dir := filepath.Join(root, executionID.String(), "artifacts", kind)
		require.NoError(t, os.MkdirAll(dir, 0o755))
		for name, contents := range files {
			require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(contents), 0o600))
		}
	}
	catalog := NewArtifactCatalog(root)

	videos, err := catalog.List(context.Background(), executionID, "videos")
	require.NoError(t, err)
	require.Len(t, videos, 2)
	require.Equal(t, "a.mp4", videos[0].ArtifactID)
	require.Equal(t, "/api/v1/browser/recordings/assets/"+executionID.String()+"/artifacts/videos/a.mp4", videos[0].StorageURL)
	require.Equal(t, int64(len("video bytes")), videos[0].SizeBytes)
	require.NotEmpty(t, videos[0].Payload["sha256"])
	require.NotContains(t, videos[0].Payload, "path")

	traces, err := catalog.List(context.Background(), executionID, "traces")
	require.NoError(t, err)
	require.Len(t, traces, 2)
	require.Equal(t, "/api/v1/browser/recordings/assets/"+executionID.String()+"/artifacts/traces/trace.zip", traces[0].StorageURL)
	require.Equal(t, "text/plain; charset=utf-8", traces[1].ContentType, "unknown extensions use the storage owner's bounded sniff")

	har, err := catalog.List(context.Background(), executionID, "har")
	require.NoError(t, err)
	require.Len(t, har, 1)
	require.Empty(t, har[0].StorageURL)
	require.Equal(t, basevidence.AccessPolicy_ACCESS_POLICY_PROTECTED_STORAGE_ONLY.String(), har[0].Payload["access_policy"])
	require.NotEmpty(t, har[0].Payload["sha256"])

	_, err = catalog.List(context.Background(), executionID, "unknown")
	require.Error(t, err)
}
