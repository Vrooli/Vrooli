package portability_test

import (
	"bytes"
	"context"
	"io"
	"log"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/scheduletest"

	"personal-planner/internal/portability"
)

type transferRecoveryWorkspace struct{ db *database.RoutedDB }

func (w transferRecoveryWorkspace) WithExistingWorkspace(_ context.Context, _ string, use func(*database.RoutedDB) error) error {
	return use(w.db)
}

func (w transferRecoveryWorkspace) WithBackgroundWorkspace(ctx context.Context, owner string, use func(*database.RoutedDB) error) error {
	return w.WithExistingWorkspace(ctx, owner, use)
}

type transferRecoveryLog chan struct{}

func (l transferRecoveryLog) Write(data []byte) (int, error) {
	select {
	case l <- struct{}{}:
	default:
	}
	return len(data), nil
}

func waitForTransferError(t *testing.T, logged transferRecoveryLog) {
	t.Helper()
	select {
	case <-logged:
	case <-time.After(3 * time.Second):
		t.Fatal("portability worker did not report the injected database error")
	}
}

func TestExportRetainsArtifactWhenReadyWriteReportsAnError(t *testing.T) {
	for _, test := range []struct {
		name, statement, initialState string
	}{
		{
			name: "after publication",
			statement: `CREATE TRIGGER fault_ready AFTER UPDATE OF state ON workspace_export_jobs
				WHEN NEW.state='ready' BEGIN SELECT RAISE(FAIL, 'fixture returned an error after recording ready'); END`,
			initialState: "ready",
		},
		{
			name: "before publication",
			statement: `CREATE TRIGGER fault_ready BEFORE UPDATE OF state ON workspace_export_jobs
				WHEN NEW.state='ready' BEGIN SELECT RAISE(ABORT, 'fixture could not record ready'); END`,
			initialState: "running",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			verifyExportPublicationRecovery(t, test.statement, test.initialState)
		})
	}
}

func verifyExportPublicationRecovery(t *testing.T, fault, initialState string) {
	t.Helper()
	routing := databasetest.NewSQLite(t)
	routing.SetMaxOpenConns(1)
	logged := make(transferRecoveryLog, 1)
	clock := scheduletest.New(time.Time{})
	jobs, err := portability.NewTransferJobs(t.Context(), routing, transferRecoveryWorkspace{boundaryDB(t)}, t.TempDir(), clock, log.New(logged, "", 0))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, jobs.Close()) })
	owner := uuid.NewString()
	execute(t, routing, fault)
	key := uuid.NewString()
	job, err := jobs.Start(t.Context(), owner, "fixture-export-owner", key)
	require.NoError(t, err)
	waitForTransferError(t, logged)
	ready, err := jobs.Get(t.Context(), owner, job.ID)
	require.NoError(t, err)
	if initialState == "ready" {
		require.Equal(t, "ready", ready.State)
	} else {
		require.Contains(t, []string{"running", "queued"}, ready.State)
		_, _, err := jobs.Download(t.Context(), owner, job.ID)
		require.ErrorIs(t, err, portability.ErrExportNotReady)
		execute(t, routing, "DROP TRIGGER fault_ready")
		clock.Advance(time.Minute)
		require.EventuallyWithT(t, func(c *assert.CollectT) {
			current, err := jobs.Get(t.Context(), owner, job.ID)
			assert.NoError(c, err)
			assert.Equal(c, "ready", current.State)
		}, 3*time.Second, 10*time.Millisecond)
	}
	file, receipt, err := jobs.Download(t.Context(), owner, job.ID)
	require.NoError(t, err)
	defer file.Close()
	raw, err := io.ReadAll(file)
	require.NoError(t, err)
	require.EqualValues(t, len(raw), receipt.Bytes)
	require.Contains(t, string(raw), `"collections"`)
	replay, err := jobs.Start(t.Context(), owner, "fixture-export-owner", key)
	require.NoError(t, err)
	require.Equal(t, receipt, replay)
}

func TestCommittedRestoreRecoversRoutingReceiptWithoutRestart(t *testing.T) {
	for _, test := range []struct {
		name, statement string
		replay          bool
	}{
		{
			name: "before publication",
			statement: `CREATE TRIGGER fault_restored BEFORE UPDATE OF state ON workspace_import_jobs
				WHEN NEW.state='restored' BEGIN SELECT RAISE(ABORT, 'fixture could not record restored'); END`,
			replay: true,
		},
		{
			name: "after publication",
			statement: `CREATE TRIGGER fault_restored AFTER UPDATE OF state ON workspace_import_jobs
				WHEN NEW.state='restored' BEGIN SELECT RAISE(FAIL, 'fixture returned an error after recording restored'); END`,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			verifyRestorePublicationRecovery(t, test.statement, test.replay)
		})
	}
}

func verifyRestorePublicationRecovery(t *testing.T, fault string, replay bool) {
	t.Helper()
	routing := databasetest.NewSQLite(t)
	routing.SetMaxOpenConns(1)
	source, destination := boundaryDB(t), boundaryDB(t)
	execute(t, source, `INSERT INTO work_items(id,title,created_at,updated_at)
		VALUES ('fixture-item','Disposable backup record','2026-01-01T08:00:00Z','2026-01-01T08:00:00Z')`)
	clock := scheduletest.New(time.Time{})
	backup, err := portability.NewStore(source, clock).Export(t.Context(), "fixture-source")
	require.NoError(t, err)
	logged := make(transferRecoveryLog, 1)
	cache := t.TempDir()
	jobs, err := portability.NewTransferJobs(t.Context(), routing, transferRecoveryWorkspace{destination}, cache, clock, log.New(logged, "", 0))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, jobs.Close()) })
	owner, key := uuid.NewString(), uuid.NewString()
	job, err := jobs.StartImport(t.Context(), owner, "fixture-destination", key, bytes.NewReader(backup))
	require.NoError(t, err)
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		job, err = jobs.GetImport(t.Context(), owner, job.ID)
		assert.NoError(c, err)
		assert.Equal(c, "previewed", job.State)
	}, 3*time.Second, 10*time.Millisecond)
	require.NotNil(t, job.Preview)
	digest := job.Preview.Digest
	execute(t, routing, fault)
	_, err = jobs.ApplyImport(t.Context(), owner, job.ID, digest)
	require.NoError(t, err)
	waitForTransferError(t, logged)
	var count int
	require.NoError(t, destination.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM work_items WHERE id='fixture-item'").Scan(&count))
	require.Equal(t, 1, count)
	upload := filepath.Join(cache, "workspace-exports", job.ID+".upload")
	if replay {
		require.FileExists(t, upload, "an unpublished result must retain the reviewed backup for recovery")
		execute(t, routing, "DROP TRIGGER fault_restored")
		clock.Advance(time.Minute)
	}

	var recovered portability.RestoreJob
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		recovered, err = jobs.GetImport(t.Context(), owner, job.ID)
		assert.NoError(c, err)
		assert.Equal(c, "restored", recovered.State)
	}, 3*time.Second, 10*time.Millisecond)
	require.NotNil(t, recovered.Preview)
	require.Equal(t, replay, recovered.Preview.AlreadyRestored)
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		assert.NoFileExists(c, upload)
	}, time.Second, 10*time.Millisecond)
	replayed, err := jobs.ApplyImport(t.Context(), owner, job.ID, digest)
	require.NoError(t, err)
	require.Equal(t, recovered, replayed)
	require.NoError(t, destination.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM work_items").Scan(&count))
	require.Equal(t, 1, count)
}
