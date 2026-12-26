package control

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/targetmodel"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop/desktopv1connect"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/appdata"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktophelper"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/testutil"
)

type appDataWriterNative struct {
	proxyNative
	writes      atomic.Int32
	appID       string
	revision    string
	path        string
	statement   string
	statements  []string
	expected    *int64
	maxSnapshot int64
	leaseID     string
	progress    []appdata.WriteProgress
	writeResult sessions.DesktopAppDataWriteResult
	writeErr    error
}

func (n *appDataWriterNative) AppDataWrite(ctx context.Context, id, revision, relativePath string, spec appdata.WriteSpec, leaseID string) (sessions.DesktopAppDataWriteResult, error) {
	n.writes.Add(1)
	n.appID, n.revision, n.path, n.leaseID = id, revision, relativePath, leaseID
	n.statement, n.statements, n.expected, n.maxSnapshot = spec.Statement, append([]string(nil), spec.Statements...), spec.ExpectedChanges, spec.MaxSnapshotBytes
	for _, item := range n.progress {
		appdata.ReportWriteProgress(ctx, item)
	}
	return n.writeResult, n.writeErr
}

func startDesktopWriteOwner(t *testing.T) (desktopv1connect.DesktopOwnerServiceClient, *appDataWriterNative, context.Context) {
	t.Helper()
	svc, db := testService(t)
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	dir := testutil.SocketDir(t)
	require.NoError(t, os.Chmod(dir, 0o700))
	surface := targetmodel.SurfaceRef{Target: targetmodel.TargetRef{OwnerScenario: "vrooli-bridge", ResourceID: "host", HostNodeID: "host"}, OwnerScenario: "device-control", SurfaceID: "desktop"}
	config := desktophelper.Config{WaylandBackend: "gnome", StateDirectory: dir, GrantStatusFile: filepath.Join(dir, "grants.json")}
	registration := desktophelper.Registration{Surface: surface, SessionID: "login", HelperID: "helper", Epoch: 1}
	owner, err := NewLocalDesktopAdmission(svc, private, "fake", surface, func(context.Context) (desktophelper.Registration, error) {
		return registration, nil
	})
	require.NoError(t, err)
	owner.webIdentity = desktopIdentityFixture{}
	authority, err := sessions.NewSignedDesktopAuthority(public, func(_ context.Context, id string) (bool, error) {
		data, err := os.ReadFile(config.GrantStatusFile)
		if err != nil {
			return false, err
		}
		var state desktophelper.GrantStatus
		if err = json.Unmarshal(data, &state); err != nil {
			return false, err
		}
		if !time.Now().Before(state.ExpiresAt) {
			return false, nil
		}
		for _, active := range state.Active {
			if active == id {
				return true, nil
			}
		}
		return false, nil
	})
	require.NoError(t, err)
	repo, err := sessions.NewSQLiteDesktopRepository(context.Background(), db, "login")
	require.NoError(t, err)
	native := &appDataWriterNative{
		proxyNative: proxyNative{},
		writeResult: sessions.DesktopAppDataWriteResult{
			Path: "/home/owner/.config/app/databases/app.db", BackupPath: "/home/owner/.config/app/databases/app.db.dc-backup-test",
			RowsAffected: 1, BytesWritten: 4096, SnapshotBytes: 8192, BackupBytes: 8192,
			SnapshotSHA256: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824", BackupSHA256: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824", WrittenSHA256: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824",
			SnapshotChunks: 1, SnapshotLimitBytes: 33554432, WriteAuthority: appdata.WriteAuthorityOnDevice, Verified: true,
		},
	}
	controller, err := sessions.NewDesktopController(repo, authority, native, surface, "login", "helper")
	require.NoError(t, err)
	require.NoError(t, controller.ActivateHelper(context.Background(), "", 0))
	helper, err := sessions.NewDesktopUnixHelper(controller, authority)
	require.NoError(t, err)
	helperListener, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, "helper.sock"), Net: "unix"})
	require.NoError(t, err)
	ownerListener, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, "owner.sock"), Net: "unix"})
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	helperDone, ownerDone := make(chan error, 1), make(chan error, 1)
	go func() { helperDone <- helper.Serve(ctx, helperListener) }()
	go func() { ownerDone <- owner.serveDesktopOwner(ctx, ownerListener, config) }()
	t.Cleanup(func() {
		cancel()
		for _, done := range []chan error{ownerDone, helperDone} {
			select {
			case err := <-done:
				require.NoError(t, err)
			case <-time.After(5 * time.Second):
				t.Error("shutdown timed out")
			}
		}
	})
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", ownerListener.Addr().String())
	}}
	t.Cleanup(transport.CloseIdleConnections)
	client := desktopv1connect.NewDesktopOwnerServiceClient(&http.Client{Transport: transport, Timeout: 5 * time.Second}, "http://owner")
	return client, native, ctx
}

func (n *appDataWriterNative) AppDataExport(_ context.Context, id, revision, relativePath string, offset uint64, maxBytes int, leaseID string) (sessions.DesktopAppDataExportChunk, error) {
	data := []byte("tail")
	sum := sha256.Sum256(data)
	return sessions.DesktopAppDataExportChunk{
		Path: "/home/owner/.config/app/files/large.bin", Offset: offset, NextOffset: offset + uint64(len(data)),
		SizeBytes: offset + 10, Data: data, EOF: false, SHA256: hex.EncodeToString(sum[:]),
	}, nil
}

func TestDesktopOwnerAppDataWriteRequiresConfirmationAndControlAcrossHelper(t *testing.T) {
	client, native, ctx := startDesktopWriteOwner(t)
	surface := targetmodel.SurfaceRef{Target: targetmodel.TargetRef{OwnerScenario: "vrooli-bridge", ResourceID: "host", HostNodeID: "host"}, OwnerScenario: "device-control", SurfaceID: "desktop"}
	opened, err := client.Open(ctx, connect.NewRequest(&desktopv1.OwnerOpenRequest{
		Surface: surface.Proto(), TtlSeconds: 60, Control: true, RequestId: uuid.NewString(),
	}))
	require.NoError(t, err)
	session := opened.Msg.Session

	unconfirmed, err := client.AppDataWrite(ctx, connect.NewRequest(&desktopv1.OwnerAppDataWriteRequest{
		Session: session, ApplicationId: "opaque", ApplicationRevision: "catalog", Path: "databases/app.db",
		Statement: "UPDATE items SET name = 'written' WHERE id = 1", Confirmed: false,
	}))
	require.Nil(t, unconfirmed)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.Zero(t, native.writes.Load())

	invalid, err := client.AppDataWrite(ctx, connect.NewRequest(&desktopv1.OwnerAppDataWriteRequest{
		Session: session, ApplicationId: "opaque", ApplicationRevision: "catalog", Path: "databases/app.db",
		Statement: "SELECT * FROM items", Confirmed: true,
	}))
	require.Nil(t, invalid)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	require.Zero(t, native.writes.Load())

	expected := int64(1)
	written, err := client.AppDataWrite(ctx, connect.NewRequest(&desktopv1.OwnerAppDataWriteRequest{
		Session: session, ApplicationId: "opaque", ApplicationRevision: "catalog", Path: "databases/app.db",
		Statement: "UPDATE items SET name = 'written' WHERE id = 1", ExpectedChanges: &expected, Confirmed: true,
		MaxSnapshotBytes: 64 << 20,
	}))
	require.NoError(t, err)
	require.True(t, written.Msg.Verified)
	require.Equal(t, int64(1), written.Msg.RowsAffected)
	require.Equal(t, "applied", written.Msg.Receipt.Outcome)
	require.NotEmpty(t, written.Msg.Receipt.CommandId)
	require.Equal(t, int32(1), native.writes.Load())
	require.Equal(t, "opaque", native.appID)
	require.Equal(t, "catalog", native.revision)
	require.Equal(t, "databases/app.db", native.path)
	require.Equal(t, "UPDATE items SET name = 'written' WHERE id = 1", native.statement)
	require.NotNil(t, native.expected)
	require.Equal(t, int64(1), *native.expected)
	require.Equal(t, int64(64<<20), native.maxSnapshot)
	require.Equal(t, uint64(32<<20), written.Msg.SnapshotLimitBytes)
	require.Equal(t, uint64(8192), written.Msg.BackupBytes)
	require.Len(t, written.Msg.SnapshotSha256, 64)
	require.Len(t, written.Msg.BackupSha256, 64)
	require.Len(t, written.Msg.WrittenSha256, 64)
	require.Equal(t, uint32(1), written.Msg.SnapshotChunks)
	require.Equal(t, "on-device", written.Msg.WriteAuthority)
	require.NotEmpty(t, native.leaseID)

	migration, err := client.AppDataWrite(ctx, connect.NewRequest(&desktopv1.OwnerAppDataWriteRequest{
		Session: session, ApplicationId: "opaque", ApplicationRevision: "catalog", Path: "databases/app.db",
		Statements: []string{"CREATE TABLE audit (id INTEGER PRIMARY KEY)", "INSERT INTO audit (id) VALUES (1)"},
		Confirmed:  true,
	}))
	require.NoError(t, err)
	require.Equal(t, "applied", migration.Msg.Receipt.Outcome)
	require.Equal(t, []string{"CREATE TABLE audit (id INTEGER PRIMARY KEY)", "INSERT INTO audit (id) VALUES (1)"}, native.statements)

	exported, err := client.AppDataExport(ctx, connect.NewRequest(&desktopv1.OwnerAppDataExportRequest{
		Session: session, ApplicationId: "opaque", ApplicationRevision: "catalog", Path: "files/large.bin",
		Offset: 33 << 20, MaxBytes: 2 << 20,
	}))
	require.NoError(t, err)
	require.Equal(t, []byte("tail"), exported.Msg.Data)
	require.Equal(t, uint64(33<<20), exported.Msg.Offset)
	require.Equal(t, uint64(33<<20+4), exported.Msg.NextOffset)
	require.False(t, exported.Msg.Eof)
	require.Len(t, exported.Msg.Sha256, 64)

	native.writeErr = appdata.ErrWriteSnapshotTooLarge
	tooLarge, err := client.AppDataWrite(ctx, connect.NewRequest(&desktopv1.OwnerAppDataWriteRequest{
		Session: session, ApplicationId: "opaque", ApplicationRevision: "catalog", Path: "databases/app.db",
		Statement: "DELETE FROM items WHERE id = 1", Confirmed: true,
	}))
	require.Nil(t, tooLarge)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.Contains(t, err.Error(), "snapshot exceeds the allowed limit")

	native.writeErr = appdata.ErrUnexpectedChanges
	mismatch, err := client.AppDataWrite(ctx, connect.NewRequest(&desktopv1.OwnerAppDataWriteRequest{
		Session: session, ApplicationId: "opaque", ApplicationRevision: "catalog", Path: "databases/app.db",
		Statement: "DELETE FROM items WHERE id = 1", ExpectedChanges: &expected, Confirmed: true,
	}))
	require.Nil(t, mismatch)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.Contains(t, err.Error(), "unexpected number of rows")
}

func collectDesktopWriteStream(t *testing.T, client desktopv1connect.DesktopOwnerServiceClient, ctx context.Context, request *desktopv1.OwnerAppDataWriteRequest) ([]*desktopv1.AppDataWriteEvent, error) {
	t.Helper()
	stream, err := client.AppDataWriteStream(ctx, connect.NewRequest(request))
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	var events []*desktopv1.AppDataWriteEvent
	for stream.Receive() {
		events = append(events, stream.Msg())
	}
	return events, stream.Err()
}

func TestDesktopOwnerAppDataWriteStreamRelaysProgressAndResult(t *testing.T) {
	client, native, ctx := startDesktopWriteOwner(t)
	surface := targetmodel.SurfaceRef{Target: targetmodel.TargetRef{OwnerScenario: "vrooli-bridge", ResourceID: "host", HostNodeID: "host"}, OwnerScenario: "device-control", SurfaceID: "desktop"}
	opened, err := client.Open(ctx, connect.NewRequest(&desktopv1.OwnerOpenRequest{
		Surface: surface.Proto(), TtlSeconds: 60, Control: true, RequestId: uuid.NewString(),
	}))
	require.NoError(t, err)
	request := &desktopv1.OwnerAppDataWriteRequest{
		Session: opened.Msg.Session, ApplicationId: "opaque", ApplicationRevision: "catalog", Path: "databases/app.db",
		Statement: "UPDATE items SET name = 'streamed' WHERE id = 1", Confirmed: true,
	}
	native.progress = []appdata.WriteProgress{
		{Stage: "starting"},
		{Stage: "snapshot", BytesDone: 4 << 20, BytesTotal: 8 << 20, ChunksDone: 1},
		{Stage: "snapshot", BytesDone: 8 << 20, BytesTotal: 8 << 20, ChunksDone: 2},
		{Stage: "replace", BytesTotal: 8 << 20},
	}
	events, err := collectDesktopWriteStream(t, client, ctx, request)
	require.NoError(t, err)
	require.Len(t, events, 5)
	want := []appdata.WriteProgress{
		{Stage: "starting"},
		{Stage: "snapshot", BytesDone: 4 << 20, BytesTotal: 8 << 20, ChunksDone: 1},
		{Stage: "snapshot", BytesDone: 8 << 20, BytesTotal: 8 << 20, ChunksDone: 2},
		{Stage: "replace", BytesTotal: 8 << 20},
	}
	for i, expected := range want {
		progress := events[i].GetProgress()
		require.NotNil(t, progress)
		require.Equal(t, expected.Stage, progress.Stage)
		require.Equal(t, expected.BytesDone, progress.BytesDone)
		require.Equal(t, expected.BytesTotal, progress.BytesTotal)
		require.Equal(t, uint32(expected.ChunksDone), progress.ChunksDone)
	}
	result := events[4].GetResult()
	require.NotNil(t, result)
	require.True(t, result.Verified)
	require.Equal(t, int64(1), result.RowsAffected)
	require.Equal(t, "applied", result.Receipt.Outcome)
	require.Equal(t, int32(1), native.writes.Load())

	unconfirmed := *request
	unconfirmed.Confirmed = false
	events, err = collectDesktopWriteStream(t, client, ctx, &unconfirmed)
	require.Empty(t, events)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.Equal(t, int32(1), native.writes.Load())

	native.progress = []appdata.WriteProgress{{Stage: "starting"}, {Stage: "snapshot", BytesDone: 1, BytesTotal: 2, ChunksDone: 1}}
	native.writeErr = appdata.ErrUnexpectedChanges
	events, err = collectDesktopWriteStream(t, client, ctx, request)
	require.Len(t, events, 2)
	require.NotNil(t, events[0].GetProgress())
	require.NotNil(t, events[1].GetProgress())
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.Contains(t, err.Error(), "unexpected number of rows")
}

func TestDesktopOwnerAppDataWriteRefusesObservationOnlyLease(t *testing.T) {
	client, native, ctx := startDesktopWriteOwner(t)
	surface := targetmodel.SurfaceRef{Target: targetmodel.TargetRef{OwnerScenario: "vrooli-bridge", ResourceID: "host", HostNodeID: "host"}, OwnerScenario: "device-control", SurfaceID: "desktop"}
	observation, err := client.Open(ctx, connect.NewRequest(&desktopv1.OwnerOpenRequest{
		Surface: surface.Proto(), TtlSeconds: 60, Control: false, RequestId: uuid.NewString(),
	}))
	require.NoError(t, err)
	refused, err := client.AppDataWrite(ctx, connect.NewRequest(&desktopv1.OwnerAppDataWriteRequest{
		Session: observation.Msg.Session, ApplicationId: "opaque", ApplicationRevision: "catalog", Path: "databases/app.db",
		Statement: "DELETE FROM items", Confirmed: true,
	}))
	require.Nil(t, refused)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	require.Zero(t, native.writes.Load(), "observation-only lease cannot authorize a write")
}
