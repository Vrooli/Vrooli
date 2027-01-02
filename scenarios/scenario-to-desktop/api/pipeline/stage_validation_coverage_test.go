package pipeline

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"scenario-to-desktop-api/artifactcustody"
	"scenario-to-desktop-api/build"

	"github.com/stretchr/testify/require"
	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"github.com/vrooli/vrooli/packages/delivery-ramp-go/validationmatrix"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
)

type observedLaunch struct{}

func (observedLaunch) Execute(_ context.Context, request validationmatrix.CellRequest) validationmatrix.CellResult {
	var evidence []*domainv1.LayeredEvidence
	for _, kind := range []domainv1.LayeredEvidence_Kind{domainv1.LayeredEvidence_KIND_TARGET, domainv1.LayeredEvidence_KIND_MACHINE_ASSERTION, domainv1.LayeredEvidence_KIND_DESKTOP_RUNTIME} {
		evidence = append(evidence, &domainv1.LayeredEvidence{Kind: kind, EvidenceId: kind.String(), Uri: "mock://" + kind.String(), Sha256: request.ArtifactDigest, Redacted: true})
	}
	return validationmatrix.CellResult{Disposition: domainv1.ValidationDisposition_VALIDATION_DISPOSITION_PASS, Evidence: evidence}
}

func TestPipelineRequiresIndependentMatrixForEachArtifact(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux controller test")
	}
	dir := t.TempDir()
	local := filepath.Join(dir, "desktop.AppImage")
	windows := filepath.Join(dir, "desktop.exe")
	require.NoError(t, os.WriteFile(local, []byte("Linux fixture"), 0600))
	require.NoError(t, os.WriteFile(windows, []byte("Windows fixture"), 0600))
	input := &StageInput{PipelineID: "pipeline", Config: &PipelineConfig{ScenarioName: "demo", Platforms: []string{"linux", "win-x64"}}, BuildResult: &build.Status{PlatformResults: map[string]*build.PlatformResult{
		"linux": {Platform: "linux", Status: BuildStatusReady, Artifact: local},
	}}}
	store, err := validationmatrix.NewFileStore(t.TempDir())
	require.NoError(t, err)
	matrix := validationmatrix.NewService(store, validationmatrix.Executors{Local: observedLaunch{}, Bridge: observedLaunch{}})
	stage := NewSmokeTestStage(WithSmokeTestService(&mockSmokeTestService{}), WithValidationMatrix(matrix), WithValidationTargetDiscovery(validationTargetDiscoveryStub{targets: []deliveryramp.Target{{ID: "arm64", OS: "windows", Architecture: "arm64", Available: true}}}))
	_, err = stage.buildValidationSelection(context.Background(), input)
	require.ErrorContains(t, err, "missing required platform")
	input.BuildResult.PlatformResults["win-x64"] = &build.PlatformResult{Platform: "win-x64", Status: BuildStatusReady, Artifact: windows}
	result := stage.Execute(context.Background(), input)
	require.Equal(t, StatusFailed, result.Status)
	require.Len(t, store.List(), 2)
	raw, err := json.Marshal(result)
	require.NoError(t, err)
	var reconstructed StageResult
	require.NoError(t, json.Unmarshal(raw, &reconstructed))
	runs, ok := reconstructed.Details.([]*validationmatrix.MatrixRun)
	require.True(t, ok)
	require.Len(t, runs, 2)
	for i, run := range runs {
		require.Equal(t, input.PipelineID, run.PipelineID)
		require.Len(t, run.Matrix.Targets, 1)
		digest, err := artifactcustody.FileDigest([]string{local, windows}[i])
		require.NoError(t, err)
		require.Equal(t, digest, run.Matrix.GetArtifactDigest())
		require.Equal(t, i == 0, run.Gate.GetPassed())
	}
	target := runs[1].Matrix.Targets[0]
	require.False(t, target.GetAvailable())
	require.Equal(t, "windows", target.GetOs())
	require.Equal(t, "amd64", target.GetArchitecture())
	require.True(t, strings.Contains(target.GetReason(), "no capable target"))
	stage = NewSmokeTestStage(WithSmokeTestService(&mockSmokeTestService{}), WithValidationMatrix(matrix), WithValidationTargetDiscovery(validationTargetDiscoveryStub{targets: []deliveryramp.Target{{ID: "peer", OS: "windows", Architecture: "amd64", Available: true}}}))
	result = stage.Execute(context.Background(), input)
	require.Equal(t, StatusCompleted, result.Status)
	selected := result.Details.([]*validationmatrix.MatrixRun)[1]
	require.True(t, selected.Gate.GetPassed())
	require.Equal(t, "peer", selected.Matrix.Targets[0].GetTargetId())
}
