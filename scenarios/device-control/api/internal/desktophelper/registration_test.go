package desktophelper

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/api-core/targetmodel"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"
)

func TestReadRegistrationUsesCurrentEpochAndRefusesStoppedGeneration(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux bootstrap")
	}
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0700))
	surface := targetmodel.SurfaceRef{Target: targetmodel.TargetRef{OwnerScenario: "vrooli-bridge", ResourceID: "host", HostNodeID: "host"}, OwnerScenario: "device-control", SurfaceID: "desktop"}
	config := Config{Version: 1, Surface: surface, SessionID: "os-session", StateDirectory: dir, XAuthorityFile: filepath.Join(dir, "authority"), GrantStatusFile: filepath.Join(dir, "grants"), PublicKey: base64.StdEncoding.EncodeToString(make([]byte, 32))}
	data, err := json.Marshal(config)
	require.NoError(t, err)
	path := filepath.Join(dir, "config.json")
	require.NoError(t, os.WriteFile(path, data, 0600))
	require.NoError(t, writeRegistration(dir, Registration{Surface: surface, SessionID: config.SessionID, HelperID: "helper", Epoch: 1, SocketPath: filepath.Join(dir, "helper.sock")}))
	databasePath := filepath.Join(dir, "sessions.sqlite")
	db, err := sql.Open("sqlite", databasePath)
	require.NoError(t, err)
	defer db.Close()
	ctx := context.Background()
	repo, err := sessions.NewSQLiteDesktopRepository(ctx, db, config.SessionID)
	require.NoError(t, err)
	require.NoError(t, os.Chmod(databasePath, 0600))
	require.NoError(t, repo.Update(ctx, func(s *sessions.DesktopState) error { s.HelperID = "helper"; s.Epoch = 9; return nil }))
	registration, err := ReadRegistration(ctx, path)
	require.NoError(t, err)
	require.Equal(t, uint64(9), registration.Epoch, "startup epoch must not be reused")
	t.Run("read during active capture", func(t *testing.T) {
		// An in-flight helper operation holds the writer. Inventory and handoff
		// can read the last committed epoch without competing for that lock.
		tx, err := db.BeginTx(ctx, nil)
		require.NoError(t, err)
		defer tx.Rollback()
		_, err = tx.ExecContext(ctx, `UPDATE device_control_desktop_sessions SET state='{}' WHERE destination=?`, config.SessionID)
		require.NoError(t, err)
		read, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		defer cancel()
		got, err := ReadRegistration(read, path)
		require.NoError(t, err)
		require.Equal(t, registration, got)
	})
	for _, change := range []func(*sessions.DesktopState){
		func(s *sessions.DesktopState) { s.Halted = true },
		func(s *sessions.DesktopState) { s.Halted = false; s.CleanupPending = true },
		func(s *sessions.DesktopState) { s.CleanupPending = false; s.HelperID = "replacement" },
	} {
		require.NoError(t, repo.Update(ctx, func(s *sessions.DesktopState) error { change(s); return nil }))
		_, err = ReadRegistration(ctx, path)
		require.ErrorIs(t, err, ErrBootstrap)
	}
	require.NoError(t, os.Chmod(databasePath, 0644))
	_, err = ReadRegistration(ctx, path)
	require.ErrorIs(t, err, ErrBootstrap)
}

func TestLifecycleReceiptRoundTripsShutdownPendingState(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0700))
	surface := targetmodel.SurfaceRef{Target: targetmodel.TargetRef{OwnerScenario: "vrooli-bridge", ResourceID: "host", HostNodeID: "host"}, OwnerScenario: "device-control", SurfaceID: "desktop"}
	config := Config{Version: 1, Surface: surface, SessionID: "os-session", StateDirectory: dir, XAuthorityFile: filepath.Join(dir, "authority"), GrantStatusFile: filepath.Join(dir, "grants"), PublicKey: base64.StdEncoding.EncodeToString(make([]byte, 32))}
	data, err := json.Marshal(config)
	require.NoError(t, err)
	configPath := filepath.Join(dir, "config.json")
	require.NoError(t, os.WriteFile(configPath, data, 0600))
	require.NoError(t, writeRegistration(dir, Registration{Surface: surface, SessionID: config.SessionID, HelperID: "helper-generation-2", Epoch: 2, SocketPath: filepath.Join(dir, "helper.sock")}))
	receipt := LifecycleReceipt{HelperID: "helper-generation-2", Epoch: 2, SessionID: config.SessionID, Surface: surface, Status: sessions.HelperLifecycleStopping, ActiveRequests: 1, ErrorCode: "rpc_drain_timeout", ObservedAt: time.Now().UTC()}
	require.NoError(t, WriteLifecycleReceipt(dir, receipt))

	got, err := ReadLifecycleReceipt(context.Background(), configPath)
	require.NoError(t, err)
	require.Equal(t, receipt, got)
	receipt.Status = sessions.HelperLifecycleControllerCleanupCompleted
	receipt.ActiveRequests = 0
	receipt.ErrorCode = ""
	receipt.ObservedAt = time.Now().UTC()
	require.NoError(t, WriteLifecycleReceipt(dir, receipt))
	got, err = ReadLifecycleReceipt(context.Background(), configPath)
	require.NoError(t, err)
	require.Equal(t, receipt, got)

	receipt.Status = sessions.HelperLifecycleStatus("done")
	require.ErrorIs(t, WriteLifecycleReceipt(dir, receipt), ErrBootstrap, "unknown states must not be treated as terminal receipts")
}

func TestDesktopWriterCommitsWhileRegistrationReads(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "sessions.sqlite")
	writer, err := openSessionWriter(ctx, path)
	require.NoError(t, err)
	defer writer.Close()
	repo, err := sessions.NewSQLiteDesktopRepository(ctx, writer, "desktop")
	require.NoError(t, err)
	require.NoError(t, repo.Update(ctx, func(s *sessions.DesktopState) error {
		s.HelperID, s.Epoch = "helper", 1
		return nil
	}))
	dsn, err := storage.SQLiteLiveReadOnlyDSNAt(path)
	require.NoError(t, err)
	reader, err := sql.Open("sqlite", dsn)
	require.NoError(t, err)
	defer reader.Close()
	// A read transaction deliberately spans the helper's write. The old
	// journal failed the commit even though the effect had already run.
	snapshot, err := reader.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer snapshot.Rollback()
	before, err := sessions.ReadDesktopEpoch(ctx, snapshot, "desktop", "helper")
	require.NoError(t, err)
	require.Equal(t, uint64(1), before)
	effects := 0
	receipt := sessions.DesktopReceipt{CommandID: "click", Digest: "fixture", Outcome: "applied"}
	require.NoError(t, repo.Update(ctx, func(s *sessions.DesktopState) error {
		effects++
		s.Receipts = map[string]sessions.DesktopReceipt{receipt.CommandID: receipt}
		s.Epoch++
		return nil
	}))
	require.Equal(t, 1, effects)
	require.NoError(t, snapshot.Rollback())
	after, err := sessions.ReadDesktopEpoch(ctx, reader, "desktop", "helper")
	require.NoError(t, err)
	require.Equal(t, uint64(2), after)
	require.NoError(t, repo.Update(ctx, func(s *sessions.DesktopState) error {
		require.Equal(t, receipt, s.Receipts["click"])
		return nil
	}))
}
