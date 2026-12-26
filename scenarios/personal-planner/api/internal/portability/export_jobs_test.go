package portability

import (
	"context"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/scheduletest"
)

type blockedExportReader struct {
	entered     chan string
	interrupted chan struct{}
}

func (r blockedExportReader) WithExistingWorkspace(ctx context.Context, owner string, _ func(*database.RoutedDB) error) error {
	r.entered <- owner
	<-ctx.Done()
	close(r.interrupted)
	return ctx.Err()
}

func (r blockedExportReader) WithBackgroundWorkspace(context.Context, string, func(*database.RoutedDB) error) error {
	return errors.New("export fixture cannot write a workspace")
}

func TestExportJobsCancelsActiveAndQueuedArtifacts(t *testing.T) {
	db := databasetest.NewSQLite(t)
	db.SetMaxOpenConns(1)
	cache := t.TempDir()
	clock := scheduletest.New(time.Time{})
	worker := blockedExportReader{make(chan string, 1), make(chan struct{})}
	service, err := NewTransferJobs(t.Context(), db, worker, cache, clock, log.New(io.Discard, "", 0))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, service.Close()) })
	owner, other := uuid.NewString(), uuid.NewString()
	key := uuid.NewString()
	running, err := service.Start(t.Context(), owner, "synthetic-subject", key)
	require.NoError(t, err)
	select {
	case entered := <-worker.entered:
		require.Equal(t, owner, entered)
	case <-time.After(3 * time.Second):
		t.Fatal("export worker did not enter the selected workspace")
	}
	partial := filepath.Join(cache, "workspace-exports", partialFile(running.ID))
	require.FileExists(t, partial)
	replayed, err := service.Start(t.Context(), owner, "synthetic-subject", key)
	require.NoError(t, err)
	require.Equal(t, running.ID, replayed.ID)
	require.Equal(t, "running", replayed.State)
	queued, err := service.Start(t.Context(), other, "synthetic-second-subject", uuid.NewString())
	require.NoError(t, err)
	require.Equal(t, "queued", queued.State)
	_, err = service.Cancel(t.Context(), other, running.ID)
	require.ErrorIs(t, err, ErrExportMissing)
	canceled, err := service.Cancel(t.Context(), other, queued.ID)
	require.NoError(t, err)
	require.Equal(t, "canceled", canceled.State)

	canceled, err = service.Cancel(t.Context(), owner, running.ID)
	require.NoError(t, err)
	require.Equal(t, "canceled", canceled.State)
	select {
	case <-worker.interrupted:
	case <-time.After(3 * time.Second):
		t.Fatal("cancel did not interrupt the workspace reader")
	}
	require.Eventually(t, func() bool {
		_, err := os.Stat(partial)
		return errors.Is(err, os.ErrNotExist)
	}, 3*time.Second, 5*time.Millisecond)
	_, _, err = service.Download(t.Context(), owner, running.ID)
	require.ErrorIs(t, err, ErrExportNotReady)
}

func TestExportJobsRestartRequeuesAndCleansStagedAndExpiredFiles(t *testing.T) {
	db := databasetest.NewSQLite(t)
	db.SetMaxOpenConns(1)
	cache := t.TempDir()
	clock := scheduletest.New(time.Time{})
	logger := log.New(io.Discard, "", 0)
	first := blockedExportReader{make(chan string, 1), make(chan struct{})}
	service, err := NewTransferJobs(t.Context(), db, first, cache, clock, logger)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, service.Close()) })
	owner, command := uuid.NewString(), uuid.NewString()
	job, err := service.Start(t.Context(), owner, "synthetic-restart-subject", command)
	require.NoError(t, err)
	select {
	case <-first.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("initial export did not start")
	}
	require.NoError(t, service.Close())
	running, err := service.Get(t.Context(), owner, job.ID)
	require.NoError(t, err)
	require.Equal(t, "running", running.State)
	// Reproduce files that an abrupt process stop could leave around.
	directory := filepath.Join(cache, "workspace-exports")
	oldPartial := filepath.Join(directory, partialFile(job.ID))
	orphan := filepath.Join(directory, jobFile(uuid.NewString()))
	expiredID := uuid.NewString()
	expired := filepath.Join(directory, jobFile(expiredID))
	for _, path := range []string{oldPartial, orphan, expired} {
		require.NoError(t, os.WriteFile(path, []byte("synthetic artifact"), 0600))
	}
	_, err = db.ExecContext(t.Context(), `INSERT INTO workspace_export_jobs(id,owner_key,command_key,state,created_at,expires_at)
		VALUES(?,?,?,'ready',?,?)`, expiredID, owner, uuid.NewString(), clock.Now().Add(-jobLifetime).Unix(), clock.Now().Unix())
	require.NoError(t, err)

	second := blockedExportReader{make(chan string, 1), make(chan struct{})}
	restarted, err := NewTransferJobs(t.Context(), db, second, cache, clock, logger)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, restarted.Close()) })
	select {
	case partition := <-second.entered:
		require.Equal(t, owner, partition)
	case <-time.After(3 * time.Second):
		t.Fatal("pending export did not resume")
	}
	_, err = restarted.Get(t.Context(), owner, expiredID)
	require.ErrorIs(t, err, ErrExportMissing)
	require.NoFileExists(t, orphan)
	require.NoFileExists(t, expired)
	got, err := restarted.Start(t.Context(), owner, "synthetic-restart-subject", command)
	require.NoError(t, err)
	require.Equal(t, job.ID, got.ID)
	require.Equal(t, "running", got.State)
	data, err := os.ReadFile(oldPartial)
	require.NoError(t, err)
	require.Empty(t, data, "restarted preparation must replace old staged bytes")
	_, err = restarted.Cancel(t.Context(), owner, job.ID)
	require.NoError(t, err)
}
