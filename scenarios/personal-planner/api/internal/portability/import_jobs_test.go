package portability

import (
	"context"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/scheduletest"
)

type blockedRestoreWorkspace struct {
	entered chan string
	exited  chan error
}

func (w blockedRestoreWorkspace) WithExistingWorkspace(context.Context, string, func(*database.RoutedDB) error) error {
	return errors.New("restore fixture cannot read another workspace")
}

func (w blockedRestoreWorkspace) WithBackgroundWorkspace(ctx context.Context, owner string, _ func(*database.RoutedDB) error) error {
	w.entered <- owner
	<-ctx.Done()
	w.exited <- ctx.Err()
	return ctx.Err()
}

func TestImportJobsActiveCancellationRestartAndExpiry(t *testing.T) {
	db := databasetest.NewSQLite(t)
	db.SetMaxOpenConns(1)
	cache := t.TempDir()
	clock := scheduletest.New(time.Time{})
	logger := log.New(io.Discard, "", 0)
	initial := blockedRestoreWorkspace{make(chan string, 2), make(chan error, 2)}
	manager, err := NewTransferJobs(t.Context(), db, initial, cache, clock, logger)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, manager.Close()) })
	owner, command := uuid.NewString(), uuid.NewString()
	job, err := manager.StartImport(t.Context(), owner, "disposable-restore-owner", command, strings.NewReader("synthetic upload"))
	require.NoError(t, err)
	assertRestoreEntered(t, initial, owner)
	upload := filepath.Join(cache, "workspace-exports", importFile(job.ID))
	require.FileExists(t, upload)

	require.NoError(t, manager.Close())
	require.FileExists(t, upload, "interrupted validation retains the durable upload")
	orphan := filepath.Join(cache, "workspace-exports", importFile(uuid.NewString()))
	partial := filepath.Join(cache, "workspace-exports", importFile(uuid.NewString())+".partial")
	require.NoError(t, os.WriteFile(orphan, []byte("orphan"), 0600))
	require.NoError(t, os.WriteFile(partial, []byte("partial"), 0600))

	resumed := blockedRestoreWorkspace{make(chan string, 2), make(chan error, 2)}
	restarted, err := NewTransferJobs(t.Context(), db, resumed, cache, clock, logger)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, restarted.Close()) })
	assertRestoreEntered(t, resumed, owner)
	require.NoFileExists(t, orphan)
	require.NoFileExists(t, partial)
	replay, err := restarted.StartImport(t.Context(), owner, "disposable-restore-owner", command, strings.NewReader("ignored retry body"))
	require.NoError(t, err)
	require.Equal(t, job.ID, replay.ID)
	require.Equal(t, "validating", replay.State)

	canceled, err := restarted.CancelImport(t.Context(), owner, job.ID)
	require.NoError(t, err)
	require.Equal(t, "canceled", canceled.State)
	select {
	case got := <-resumed.exited:
		require.ErrorIs(t, got, context.Canceled)
	case <-time.After(3 * time.Second):
		t.Fatal("validation did not observe cancellation")
	}
	require.NoFileExists(t, upload)

	expiredID := uuid.NewString()
	_, err = db.ExecContext(t.Context(), `INSERT INTO workspace_import_jobs(id,owner_key,owner_subject,command_key,state,bytes,created_at,expires_at)
		VALUES(?,?,?,?,'previewed',0,?,?)`, expiredID, owner, "disposable-restore-owner", uuid.NewString(), clock.Now().Unix(), clock.Now().Unix())
	require.NoError(t, err)
	expiredUpload := filepath.Join(cache, "workspace-exports", importFile(expiredID))
	require.NoError(t, os.WriteFile(expiredUpload, nil, 0600))
	require.NoError(t, restarted.pruneImports(t.Context()))
	require.NoFileExists(t, expiredUpload)
	_, err = restarted.GetImport(t.Context(), owner, expiredID)
	require.ErrorIs(t, err, ErrImportMissing)
}

func assertRestoreEntered(t *testing.T, workspace blockedRestoreWorkspace, owner string) {
	t.Helper()
	select {
	case got := <-workspace.entered:
		require.Equal(t, owner, got)
	case <-time.After(3 * time.Second):
		t.Fatal("restore worker did not select the private owner workspace")
	}
}

type interruptibleUpload struct {
	ctx     context.Context
	entered chan struct{}
}

func (u interruptibleUpload) Read([]byte) (int, error) {
	close(u.entered)
	<-u.ctx.Done()
	return 0, u.ctx.Err()
}

func TestImportJobsInterruptedUploadLeavesNoArtifactOrJob(t *testing.T) {
	db := databasetest.NewSQLite(t)
	db.SetMaxOpenConns(1)
	cache := t.TempDir()
	worker := blockedRestoreWorkspace{make(chan string, 1), make(chan error, 1)}
	manager, err := NewTransferJobs(t.Context(), db, worker, cache, scheduletest.New(time.Time{}), log.New(io.Discard, "", 0))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, manager.Close()) })
	owner := uuid.NewString()
	ctx, abort := context.WithCancel(t.Context())
	defer abort()
	upload := interruptibleUpload{ctx, make(chan struct{})}
	result := make(chan error, 1)
	go func() {
		_, err := manager.StartImport(ctx, owner, "disposable-upload-owner", uuid.NewString(),
			io.MultiReader(strings.NewReader("synthetic section"), upload))
		result <- err
	}()
	select {
	case <-upload.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("upload did not begin staging")
	}
	abort()
	select {
	case err := <-result:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(3 * time.Second):
		t.Fatal("upload did not stop")
	}
	_, err = manager.LatestImport(t.Context(), owner)
	require.ErrorIs(t, err, ErrImportMissing)
	entries, err := os.ReadDir(filepath.Join(cache, "workspace-exports"))
	require.NoError(t, err)
	require.Empty(t, entries)
}
