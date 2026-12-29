package captures

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEvidenceSummaryRequiresRetainedSessionAndProjectsOnlyMetadata(t *testing.T) {
	service, _ := newTestService(t)
	const scenario = "my-app"
	const session = "private-session"
	raw := seedCapture(t, service, scenario, session)
	for _, row := range []struct {
		scenario, session, id string
		kind                  CaptureType
	}{
		{scenario, "different-session", raw.ID, CaptureScreenshot},
		{"different-app", session, raw.ID, CaptureScreenshot},
		{scenario, session, raw.ID, CaptureRecording},
		{scenario, session, "", CaptureScreenshot},
	} {
		_, err := service.SaveEvidenceSummary(row.scenario, row.session, row.id, row.kind)
		require.Error(t, err)
	}
	receipt, err := service.SaveEvidenceSummary(scenario, session, raw.ID, CaptureScreenshot)
	require.NoError(t, err)
	require.NotEqual(t, raw.Checksum, receipt.Checksum)
	dir, err := service.capturesDir()
	require.NoError(t, err)
	data, err := os.ReadFile(filepath.Join(dir, receipt.Filename))
	require.NoError(t, err)
	var summary map[string]any
	require.NoError(t, json.Unmarshal(data, &summary))
	require.Len(t, summary, 5)
	require.Equal(t, raw.ID, summary["capture_id"])
	require.Equal(t, raw.Checksum, summary["checksum"])
	require.NotContains(t, string(data), "PNG fake data")
	require.NotContains(t, string(data), session)
	require.NotContains(t, string(data), raw.Filename)
	require.NoError(t, os.WriteFile(filepath.Join(dir, raw.Filename), []byte("PNG bogusdata"), 0600))
	_, err = service.SaveEvidenceSummary(scenario, session, raw.ID, CaptureScreenshot)
	require.ErrorContains(t, err, "checksum")
}

func TestSaveCaptureCopyKeepsSourceAndStoresPrivateBytes(t *testing.T) {
	service, _ := newTestService(t)
	source := filepath.Join(t.TempDir(), "source.mp4")
	if err := os.WriteFile(source, []byte("synthetic video bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	capture, err := service.SaveCaptureCopy("my-app", CaptureRecording, "windows-evidence:run-1", source, 640, 360, 1000)
	require.NoError(t, err)
	require.Equal(t, CaptureRecording, capture.Type)
	require.FileExists(t, source)
	storedPath, err := service.CaptureFilePath("my-app", capture.ID)
	require.NoError(t, err)
	info, err := os.Stat(storedPath)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	data, err := os.ReadFile(storedPath)
	require.NoError(t, err)
	require.Equal(t, []byte("synthetic video bytes"), data)
}
