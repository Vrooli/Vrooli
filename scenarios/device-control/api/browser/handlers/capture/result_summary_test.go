package capture

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	capturev1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/capture"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/storage"
)

func TestWriteCaptureArtifactSummaryPersistsPrimaryArtifact(t *testing.T) {
	dir := t.TempDir()
	resultPath := filepath.Join(dir, "result.json")
	if err := os.WriteFile(resultPath, []byte(`{"status":"completed"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	artifacts := []*capturev1.CaptureArtifact{
		{Type: capturev1.CaptureType_CAPTURE_TYPE_SCREENSHOT, Path: "/shots/first.png"},
		{Type: capturev1.CaptureType_CAPTURE_TYPE_SCREENSHOT, Path: "/shots/final.png", Primary: true},
	}
	if err := writeCaptureArtifactSummary(dir, artifacts); err != nil {
		t.Fatal(err)
	}
	var result struct {
		Primary   string `json:"primary_artifact_path"`
		Artifacts []struct {
			Primary bool `json:"primary"`
		} `json:"capture_artifacts"`
	}
	raw, err := os.ReadFile(resultPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	if result.Primary != "/shots/final.png" || len(result.Artifacts) != 2 || !result.Artifacts[1].Primary {
		t.Fatalf("result = %+v", result)
	}
}

func TestCapturePublicationPreservesPriorReceiptsOnFailure(t *testing.T) {
	dir := t.TempDir()
	result := filepath.Join(dir, "result.json")
	require.NoError(t, os.WriteFile(result, []byte("{}"), 0600))
	path := filepath.Join(dir, "first.png")
	require.NoError(t, os.WriteFile(path, []byte("first"), 0600))
	svc := service{deps: Deps{Storage: storage.NewMemoryStorage()}}
	artifacts := []*capturev1.CaptureArtifact{{Path: path}, {Path: filepath.Join(dir, "absent.png")}}
	err := svc.publishCaptureArtifacts(t.Context(), captureExecution{uuid: uuid.New(), outDir: dir}, artifacts)
	require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
	url := artifacts[0].GetMetadata()["view_url"]
	require.NotEmpty(t, url)
	require.Empty(t, artifacts[1].GetMetadata()["view_url"])
	data, err := os.ReadFile(result)
	require.NoError(t, err)
	require.Contains(t, string(data), url)
}
