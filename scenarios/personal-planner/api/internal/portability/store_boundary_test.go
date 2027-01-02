package portability_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/storage"
	_ "modernc.org/sqlite"

	"personal-planner/internal/modules"
	"personal-planner/internal/portability"
)

func TestRestoreRejectsOutOfRangeAvailabilityPriority(t *testing.T) {
	source := boundaryDB(t)
	ctx := t.Context()
	execute(t, source, `INSERT INTO actor_availability_rules
		(owner_subject,id,weekday,start_minute,end_minute,timezone,priority,revision) VALUES ('source','rule',1,120,180,'UTC',?,1)`, int64(math.MaxInt32)+1)
	backup, err := portability.NewStore(source, schedule.System()).Export(ctx, "source")
	require.NoError(t, err)
	dst := boundaryDB(t)
	preview, err := portability.NewStore(dst, schedule.System()).Restore(ctx, "target", backup, "")
	require.ErrorContains(t, err, "actor_availability_rules record 1")
	require.False(t, preview.CanRestore)
}

func TestRestorePreservesBoundTextAndSignedPriority(t *testing.T) {
	source := boundaryDB(t)
	ctx := t.Context()
	const title = "Review O'Reilly's notes (SELECT 1);"
	const targetOwner = "target' OR 1=1 --"
	execute(t, source, `INSERT INTO work_items(id,title,created_at,updated_at) VALUES ('item',?,'2030-01-01T10:00:00Z','2030-01-01T10:00:00Z')`, title)
	execute(t, source, `INSERT INTO actor_availability_rules
		(owner_subject,id,weekday,start_minute,end_minute,timezone,priority,revision) VALUES
		('source','rule',1,120,180,'UTC',?,1),('other','private',1,120,180,'UTC',10,1)`, math.MinInt32)
	backup, err := portability.NewStore(source, schedule.System()).Export(ctx, "source")
	require.NoError(t, err)
	require.NotContains(t, string(backup), `"id":"private"`)

	dst := boundaryDB(t)
	restore := portability.NewStore(dst, schedule.System())
	var payload struct {
		Format      string                     `json:"format"`
		Version     int                        `json:"version"`
		Timezone    string                     `json:"timezone"`
		ExportedAt  string                     `json:"exported_at"`
		Collections map[string]json.RawMessage `json:"collections"`
	}
	require.NoError(t, json.Unmarshal(backup, &payload))
	payload.Collections["work_items); SELECT 1; --"] = payload.Collections["work_items"]
	bad, err := json.Marshal(payload)
	require.NoError(t, err)
	_, err = restore.Restore(ctx, targetOwner, bad, "")
	require.ErrorContains(t, err, "unsupported collections")
	preview, err := restore.Restore(ctx, targetOwner, backup, "")
	require.NoError(t, err)
	require.True(t, preview.CanRestore)
	_, err = restore.Restore(ctx, targetOwner, backup, preview.Digest)
	require.NoError(t, err)
	var actualTitle, owner string
	var priority int64
	require.NoError(t, dst.QueryRowContext(ctx, `SELECT title FROM work_items WHERE id='item'`).Scan(&actualTitle))
	require.Equal(t, title, actualTitle)
	require.NoError(t, dst.QueryRowContext(ctx, `SELECT owner_subject,priority FROM actor_availability_rules WHERE id='rule'`).Scan(&owner, &priority))
	require.Equal(t, targetOwner, owner)
	require.EqualValues(t, math.MinInt32, priority)
}

func TestRestoreRefusesExistingSharingAuthority(t *testing.T) {
	source, dst := boundaryDB(t), boundaryDB(t)
	ctx := t.Context()
	backup, err := portability.NewStore(source, schedule.System()).Export(ctx, "source")
	require.NoError(t, err)
	restore := portability.NewStore(dst, schedule.System())
	preview, err := restore.Restore(ctx, "target", backup, "")
	require.NoError(t, err)
	require.True(t, preview.CanRestore)

	// A lingering grant can outlive its old commitments. A restore of those
	// IDs must not make that recipient's old authority effective again.
	execute(t, dst, `INSERT INTO share_grants(id,owner_subject,recipient_code,expires_at,created_at,version,draft,preview_digest)
		VALUES ('fixture','target','recipient',2000000000,1500000000,1,'{}','digest')`)
	_, err = restore.Restore(ctx, "target", backup, preview.Digest)
	require.ErrorIs(t, err, portability.ErrDestination)
	preview, err = restore.Restore(ctx, "target", backup, "")
	require.NoError(t, err)
	require.False(t, preview.CanRestore)
	require.False(t, preview.AlreadyRestored)
}

func boundaryDB(t *testing.T) *database.RoutedDB {
	t.Helper()
	dsn, err := storage.SQLiteDSNAt(filepath.Join(t.TempDir(), "workspace.db"), storage.SQLiteTuning{})
	require.NoError(t, err)
	db, err := database.Open(t.Context(), database.Config{
		Driver: database.DriverSQLite, DSN: dsn, MaxOpenConns: 1, MaxIdleConns: 1,
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.NoError(t, database.EnsureSchemas(t.Context(), db.Primary(), modules.AllSchemas()...))
	return db
}

func execute(t *testing.T, db interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, query string, args ...any) {
	t.Helper()
	_, err := db.ExecContext(t.Context(), query, args...)
	require.NoError(t, err)
}
