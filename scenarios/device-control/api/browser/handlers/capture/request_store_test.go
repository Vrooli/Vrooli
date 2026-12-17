package capture

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/require"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/filerouting"
	corestorage "github.com/vrooli/api-core/storage"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/storage"
	_ "modernc.org/sqlite"
)

const capTable = `CREATE TABLE capture_requests (request_token TEXT PRIMARY KEY, request_hash TEXT NOT NULL, request_json TEXT NOT NULL, execution_id TEXT NOT NULL UNIQUE, state TEXT NOT NULL, response_json TEXT NOT NULL DEFAULT '', error TEXT NOT NULL DEFAULT '', created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP, updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP)`

func TestSQLCaptureRequestStoreIdempotencyAndChangedRequestConflict(t *testing.T) {
	db, err := sqlx.Open("sqlite", ":memory:")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.Exec(capTable)
	require.NoError(t, err)
	store := NewSQLCaptureRequestStore(db)
	ctx := context.Background()
	input := CaptureRequestRecord{RequestToken: "rcl-state:one", RequestHash: "same", ExecutionID: "exec-1"}
	first, created, err := store.Create(ctx, input)
	require.NoError(t, err)
	require.True(t, created)
	require.Equal(t, "in_progress", first.State)

	replay, created, err := store.Create(ctx, CaptureRequestRecord{RequestToken: input.RequestToken, RequestHash: input.RequestHash, ExecutionID: "exec-retry"})
	require.NoError(t, err)
	require.False(t, created)
	require.Equal(t, input.ExecutionID, replay.ExecutionID)

	_, _, err = store.Create(ctx, CaptureRequestRecord{RequestToken: input.RequestToken, RequestHash: "changed", ExecutionID: "exec-other"})
	require.ErrorIs(t, err, ErrRequestTokenConflict)

	require.NoError(t, store.Complete(ctx, input.RequestToken, `{"executionId":"exec-1"}`))
	completed, err := store.Get(ctx, input.RequestToken)
	require.NoError(t, err)
	require.Equal(t, "completed", completed.State)
	require.Equal(t, `{"executionId":"exec-1"}`, completed.ResponseJSON)
}

func TestNormalizeRequestToken(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  string
		bad   bool
	}{
		{input: "  RCL.state:one  ", want: "RCL.state:one"},
		{input: "", bad: true},
		{input: "has space", bad: true},
		{input: "../unsafe", bad: true},
		{input: string(make([]byte, 129)), bad: true},
	} {
		got, err := NormalizeRequestToken(tc.input)
		if tc.bad {
			require.Error(t, err)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, tc.want, got)
	}
}

func TestSQLCaptureRequestStoreChangedInputReturnsSpecificConflict(t *testing.T) {
	db, err := sqlx.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	_, err = db.Exec(capTable)
	require.NoError(t, err)
	store := NewSQLCaptureRequestStore(db)
	_, _, err = store.Create(context.Background(), CaptureRequestRecord{RequestToken: "key", RequestHash: "one", ExecutionID: "id1"})
	require.NoError(t, err)
	_, _, err = store.Create(context.Background(), CaptureRequestRecord{RequestToken: "key", RequestHash: "two", ExecutionID: "id2"})
	require.True(t, errors.Is(err, ErrRequestTokenConflict))
}

func TestCaptureFilesAndRetriesUseOneLease(t *testing.T) {
	primary, leased := t.TempDir(), t.TempDir()
	base := context.Background()
	db, err := coredb.Open(base, coredb.Config{Driver: coredb.DriverSQLite, DSN: filepath.Join(primary, "ordinary.sqlite"), MaxOpenConns: 1, MaxIdleConns: 1})
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	_, err = db.ExecContext(base, capTable)
	require.NoError(t, err)
	db.SetTestPoolInitializer(func(ctx context.Context, test *sql.DB) error { _, err := test.ExecContext(ctx, capTable); return err })
	require.NoError(t, db.InstallTestPool(base, filepath.Join(leased, "test.sqlite"), "lease-marker", time.Minute))
	roots := filerouting.New(corestorage.Paths{DataDir: primary})
	require.NoError(t, roots.InstallTestRoots(corestorage.Paths{DataDir: leased}, "lease-marker", time.Minute))
	ctx, err := db.PinTestPool(coredb.WithTestModeRequest(base, "lease-marker", func(context.Context) bool { return true }), "lease-marker")
	require.NoError(t, err)
	ctx, err = roots.PinTestRoots(ctx, "lease-marker")
	require.NoError(t, err)
	store := NewSQLCaptureRequestStore(db)
	request := CaptureRequestRecord{RequestToken: "request-one", RequestHash: "request-hash", ExecutionID: uuid.NewString()}
	_, created, err := store.Create(ctx, request)
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, store.Complete(ctx, request.RequestToken, "{}"))
	var emptyRequest bool
	require.NoError(t, db.QueryRowContext(ctx, "SELECT request_json='{}' FROM capture_requests WHERE request_token=?", request.RequestToken).Scan(&emptyRequest))
	require.True(t, emptyRequest, "the idempotency record should not contain the browser input")
	_, err = store.Get(base, request.RequestToken)
	require.ErrorIs(t, err, sql.ErrNoRows)
	_, created, err = store.Create(base, request)
	require.NoError(t, err)
	require.True(t, created)
	svc := &service{deps: Deps{CapturesRoot: filepath.Join(primary, "captures"), FileRoutes: roots, Storage: storage.NewMemoryStorage()}}
	bound, err := svc.forLease(ctx, "bundle")
	require.NoError(t, err)
	require.Equal(t, filepath.Join(leased, "captures"), bound.deps.CapturesRoot)
	require.Equal(t, filepath.Join(primary, "captures"), svc.deps.CapturesRoot)
	for _, unsafe := range []string{primary, "../ordinary"} {
		if _, err := svc.forLease(ctx, unsafe); err == nil {
			t.Error("accepted an unbound capture directory")
		}
	}
	require.NoError(t, os.MkdirAll(bound.deps.CapturesRoot, 0700))
	require.NoError(t, os.Symlink(primary, filepath.Join(bound.deps.CapturesRoot, "alias")))
	_, err = svc.forLease(ctx, "alias/new")
	require.Error(t, err)
	require.NoError(t, roots.ClearTestRoots("lease-marker"))
	require.NoError(t, db.ClearTestPool("lease-marker"))
	_, err = svc.forLease(ctx, "bundle")
	require.Error(t, err)
	_, err = store.Get(ctx, request.RequestToken)
	require.Error(t, err)
	row, err := store.Get(base, request.RequestToken)
	require.NoError(t, err)
	require.Equal(t, "in_progress", row.State)
	require.NoDirExists(t, filepath.Join(primary, "captures"))
}
