package workflow

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	executionwriter "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/execution-writer"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/storage"
)

func TestWriteExportPlanDelegatesScreenshotFileEffectsToStorageOwner(t *testing.T) {
	ctx := context.Background()
	store := storage.NewMemoryStorage()
	executionID := uuid.New()
	want := []byte("screen capture payload")
	shot, err := store.StoreScreenshot(ctx, executionID, "step", want, "image/png")
	require.NoError(t, err)
	plan := &ExportPlan{Screenshots: []PlannedScreenshot{{
		ObjectName: shot.ObjectName, FallbackExt: "png", RelPathNoExt: filepath.Join("screenshots", "step-01-login"),
	}}}
	outDir := t.TempDir()
	require.NoError(t, WriteExportPlan(ctx, plan, outDir, store))
	got, err := os.ReadFile(filepath.Join(outDir, "screenshots", "step-01-login.png"))
	require.NoError(t, err)
	require.Equal(t, want, got)
	plan.Screenshots[0].ObjectName = "minio/" + shot.ObjectName
	require.ErrorIs(t, WriteExportPlan(ctx, plan, t.TempDir(), store), storage.ErrInvalidAsset)
}

// writePerfArtifacts seeds the driver-written perf files under the execution
// artifact root the exporter reads from.
func writePerfArtifacts(t *testing.T, root string, execID uuid.UUID, withVitals bool) {
	t.Helper()
	perfDir := filepath.Join(root, execID.String(), "artifacts", "performance")
	require.NoError(t, os.MkdirAll(perfDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(perfDir, "performance.json"), []byte(`{"traceEvents":[{"name":"RunTask"}]}`), 0o644))
	if withVitals {
		require.NoError(t, os.WriteFile(filepath.Join(perfDir, "performance.web-vitals.json"), []byte(`{"lcp":{"value":120}}`), 0o644))
	}
}

func TestExportPerformanceArtifacts_CopiesTraceAndVitals(t *testing.T) {
	root := t.TempDir()
	execID := uuid.New()
	writePerfArtifacts(t, root, execID, true)

	svc := &WorkflowService{recordings: executionwriter.NewStaticRoot(root)}
	outDir := t.TempDir()

	require.NoError(t, svc.exportPerformanceArtifacts(context.Background(), execID, outDir))

	// Files copied into the export folder.
	trace, err := os.ReadFile(filepath.Join(outDir, "performance", "performance.json"))
	require.NoError(t, err)
	require.Contains(t, string(trace), "RunTask")
	vitals, err := os.ReadFile(filepath.Join(outDir, "performance", "performance.web-vitals.json"))
	require.NoError(t, err)
	require.Contains(t, string(vitals), "lcp")

}

func TestExportPerformanceArtifacts_TraceOnly(t *testing.T) {
	root := t.TempDir()
	execID := uuid.New()
	writePerfArtifacts(t, root, execID, false)

	svc := &WorkflowService{recordings: executionwriter.NewStaticRoot(root)}
	outDir := t.TempDir()
	require.NoError(t, svc.exportPerformanceArtifacts(context.Background(), execID, outDir))

	_, err := os.Stat(filepath.Join(outDir, "performance", "performance.json"))
	require.NoError(t, err)
	_, err = os.Stat(filepath.Join(outDir, "performance", "performance.web-vitals.json"))
	require.True(t, os.IsNotExist(err))
}

func TestExportPerformanceArtifacts_NoPerfDirIsNoOp(t *testing.T) {
	root := t.TempDir()
	execID := uuid.New()
	svc := &WorkflowService{recordings: executionwriter.NewStaticRoot(root)}
	outDir := t.TempDir()

	// No perf files written → exporter must succeed and create nothing.
	require.NoError(t, svc.exportPerformanceArtifacts(context.Background(), execID, outDir))
	_, err := os.Stat(filepath.Join(outDir, "performance"))
	require.True(t, os.IsNotExist(err))
}

func TestExportPerformanceArtifacts_EmptyDataRootIsNoOp(t *testing.T) {
	svc := &WorkflowService{}
	require.NoError(t, svc.exportPerformanceArtifacts(context.Background(), uuid.New(), t.TempDir()))
}

func TestExportVideoArtifacts_CopiesRecordings(t *testing.T) {
	root := t.TempDir()
	execID := uuid.New()
	srcDir := filepath.Join(root, execID.String(), "artifacts", "videos")
	require.NoError(t, os.MkdirAll(srcDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(srcDir, "page-1.webm"), []byte("webm bytes"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(srcDir, "trace.zip"), []byte("ignore"), 0o644))
	outDir := t.TempDir()

	svc := &WorkflowService{recordings: executionwriter.NewStaticRoot(root)}
	require.NoError(t, svc.exportVideoArtifacts(context.Background(), execID, outDir))

	data, err := os.ReadFile(filepath.Join(outDir, "videos", "page-1.webm"))
	require.NoError(t, err)
	require.Equal(t, []byte("webm bytes"), data)
	_, err = os.Stat(filepath.Join(outDir, "videos", "trace.zip"))
	require.True(t, os.IsNotExist(err))
}

func TestExportVideoArtifacts_MissingRecordingsIsNoOp(t *testing.T) {
	execID := uuid.New()
	outDir := t.TempDir()
	svc := &WorkflowService{recordings: executionwriter.NewStaticRoot(t.TempDir())}
	require.NoError(t, svc.exportVideoArtifacts(context.Background(), execID, outDir))
	_, err := os.Stat(filepath.Join(outDir, "videos"))
	require.True(t, os.IsNotExist(err))
}
