package storage

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/filerouting"
	corestorage "github.com/vrooli/api-core/storage"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/paths"
)

func TestFileStorageRejectsPrivateObjectsAndAliases(t *testing.T) {
	root := t.TempDir()
	store, err := NewFileStorage(root, nil)
	require.NoError(t, err)
	ctx := context.Background()
	id := uuid.NewString()
	private := []string{"execution.proto.json", "result.json", "checkpoint.json", "timeline.proto.json", "artifacts/har/raw.har", "artifacts/performance/raw.json", "artifacts/traces/trace.zip"}
	for _, name := range private {
		key := id + "/" + name
		dst := filepath.Join(root, key)
		require.NoError(t, os.MkdirAll(filepath.Dir(dst), 0700))
		require.NoError(t, os.WriteFile(dst, []byte("simulated private fixture"), 0600))
		if obj, _, err := store.GetArtifact(ctx, key); err == nil {
			obj.Close()
			t.Errorf("private %s exposed as artifact", name)
		}
		if obj, _, err := store.GetScreenshot(ctx, key); err == nil {
			obj.Close()
			t.Errorf("private %s exposed as image", name)
		}
	}
	raw := filepath.Join(root, id, "execution.proto.json")
	screenshots := filepath.Join(root, id, "artifacts", "screenshots")
	require.NoError(t, os.MkdirAll(screenshots, 0700))
	require.NoError(t, os.Symlink(raw, filepath.Join(screenshots, "alias.png")))
	if obj, _, err := store.GetScreenshot(ctx, id+"/artifacts/screenshots/alias.png"); err == nil {
		obj.Close()
		t.Error("private file exposed via screenshot alias")
	}
	other := uuid.NewString()
	require.NoError(t, os.Symlink(filepath.Join(root, id), filepath.Join(root, other)))
	require.NoError(t, os.WriteFile(filepath.Join(screenshots, "ok.png"), mustPNG(t), 0600))
	if obj, _, err := store.GetScreenshot(ctx, other+"/artifacts/screenshots/ok.png"); err == nil {
		obj.Close()
		t.Error("recording directory alias escaped its execution")
	}
	for _, key := range []string{id + "/artifacts/console/action.json", id + "/artifacts/network/action.json", id + "/artifacts/har/" + uuid.NewString() + ".sanitized.har", id + "/artifacts/dom/action.html"} {
		_, err := store.StoreArtifact(ctx, key, []byte("{}"), "application/json")
		require.NoError(t, err)
		obj, _, err := store.GetArtifact(ctx, key)
		require.NoError(t, err)
		obj.Close()
		if file, _, err := store.GetScreenshot(ctx, key); err == nil {
			file.Close()
			t.Errorf("non-image %s served as screenshot", key)
		}
	}
}

func TestExecutionObjectsRespectRoute(t *testing.T) {
	primary, leased := t.TempDir(), t.TempDir()
	roots := filerouting.New(corestorage.Paths{DataDir: primary})
	require.NoError(t, roots.InstallTestRoots(corestorage.Paths{DataDir: leased}, "live", time.Minute))
	provider := paths.BrowserRoots{Routes: roots}
	ctx, err := roots.PinTestRoots(coredb.WithTestModeRequest(context.Background(), "live", func(context.Context) bool { return true }), "live")
	require.NoError(t, err)
	remote := NewMemoryStorage()
	ordinary, err := ExecutionObjects(context.Background(), remote, provider)
	require.NoError(t, err)
	require.Same(t, remote, ordinary)
	lease, err := ExecutionObjects(ctx, remote, provider)
	require.NoError(t, err)
	id := uuid.New()
	shot, err := lease.StoreScreenshot(ctx, id, "save", mustPNG(t), "image/png")
	require.NoError(t, err)
	require.FileExists(t, filepath.Join(leased, "recordings", shot.ObjectName))
	_, _, err = remote.GetScreenshot(context.Background(), shot.ObjectName)
	require.Error(t, err)
	require.NoDirExists(t, filepath.Join(primary, "recordings"))
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = ExecutionObjects(cancelled, remote, provider)
	require.ErrorIs(t, err, context.Canceled)
	reader, _, err := lease.GetScreenshot(ctx, shot.ObjectName)
	require.NoError(t, err)
	defer reader.Close()
	require.NoError(t, roots.ClearTestRoots("live"))
	_, err = reader.Read(make([]byte, 1))
	require.Error(t, err)
	_, err = ExecutionObjects(ctx, remote, provider)
	require.Error(t, err)
	if obj, _, err := lease.GetScreenshot(ctx, shot.ObjectName); err == nil {
		obj.Close()
		t.Error("retained handle continued reading after lease ended")
	}
	if _, err := lease.StoreScreenshot(ctx, id, "after", mustPNG(t), "image/png"); err == nil {
		t.Error("retained handle continued writing after lease ended")
	}
}
