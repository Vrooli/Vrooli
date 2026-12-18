package executionwriter

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/filerouting"
	corestorage "github.com/vrooli/api-core/storage"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/paths"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/storage"
)

func TestWriterRoutesBrowserObjects(t *testing.T) {
	primary, leased := t.TempDir(), t.TempDir()
	roots := filerouting.New(corestorage.Paths{DataDir: primary})
	require.NoError(t, roots.InstallTestRoots(corestorage.Paths{DataDir: leased}, "lease-test", time.Minute))
	ctx, err := roots.PinTestRoots(coredb.WithTestModeRequest(context.Background(), "lease-test", func(context.Context) bool { return true }), "lease-test")
	require.NoError(t, err)
	ordinary := storage.NewMemoryStorage()
	writer := NewFileWriter(nil, ordinary, nil, paths.BrowserRoots{Routes: roots})
	id := uuid.New()
	plan := contracts.ExecutionPlan{ExecutionID: id, WorkflowID: uuid.New()}
	var encoded bytes.Buffer
	require.NoError(t, png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 12, 10))))
	outcome := contracts.StepOutcome{StepIndex: 1, NodeID: "first", Screenshot: &contracts.Screenshot{Data: encoded.Bytes()}}
	shot, _, err := writer.persistScreenshot(ctx, plan, id, &outcome)
	require.NoError(t, err)
	require.FileExists(t, filepath.Join(leased, "recordings", shot.ObjectName))
	_, _, err = ordinary.GetScreenshot(context.Background(), shot.ObjectName)
	require.Error(t, err)
	_, err = writer.persistTelemetryArtifact(ctx, id, "network", "action", ".json", "application/json", []byte("{}"))
	require.NoError(t, err)
	key := id.String() + "/artifacts/network/action.json"
	require.FileExists(t, filepath.Join(leased, "recordings", key))
	_, _, err = ordinary.GetArtifact(context.Background(), key)
	require.Error(t, err)
	require.NoError(t, roots.ClearTestRoots("lease-test"))
	_, _, err = writer.persistScreenshot(ctx, plan, id, &outcome)
	require.Error(t, err)
	require.NoDirExists(t, filepath.Join(primary, "recordings"))
}
