package exposure_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"
	"tunnel-manager/internal/exposure"
)

func TestActivityFollowsCommittedLeaseTransitions(t *testing.T) {
	ctx := context.Background()
	db := databasetest.NewSQLite(t)
	apply := func() {
		require.NoError(t, database.EnsureSchemas(ctx, db, database.SchemaProviderFunc(exposure.Schema)))
	}
	apply()
	repo := exposure.NewSQLiteRepository(db, schedule.System())
	deadline := time.Now().UTC().Add(time.Hour)
	original, err := repo.Create(ctx, exposure.Lease{Scenario: "notes", ExpiresAt: deadline})
	require.NoError(t, err)
	apply()
	updated := original
	updated.ExpiresAt = deadline.Add(time.Hour)
	_, err = repo.Save(ctx, updated, original)
	require.NoError(t, err)
	_, err = repo.Save(ctx, updated, original)
	require.Error(t, err)
	_, err = repo.Save(ctx, updated, updated)
	require.NoError(t, err)
	for _, status := range []exposure.LeaseStatus{exposure.LeaseClosing, exposure.LeaseExpired} {
		next := updated
		next.Status = status
		_, err = repo.Save(ctx, next, updated)
		require.NoError(t, err)
		updated = next
	}
	tx, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	_, err = exposure.NewSQLiteRepository(tx, schedule.System()).Create(ctx, exposure.Lease{Scenario: "rollback", ExpiresAt: deadline})
	require.NoError(t, err)
	require.NoError(t, tx.Rollback())
	changes, err := exposure.RecentActivity(ctx, db, 50)
	require.NoError(t, err)
	require.Len(t, changes, 4)
	require.Contains(t, changes[0].Change, "expired")
	require.Contains(t, changes[1].Change, "cleanup pending")
	require.Contains(t, changes[2].Change, "deadline changed")
	require.Contains(t, changes[3].Change, "grant created")
	for _, change := range changes {
		require.Equal(t, "notes", change.Scenario)
		require.False(t, change.At.IsZero())
	}
}

func TestActivityStartsAtUpgradeAndBoundsRetention(t *testing.T) {
	ctx := context.Background()
	db := databasetest.NewSQLite(t)
	_, err := db.ExecContext(ctx, `CREATE TABLE leases(id TEXT PRIMARY KEY,scenario TEXT,requested_by TEXT,created_at TEXT,expires_at TEXT,extended_count INTEGER,status TEXT);
 INSERT INTO leases VALUES('old','notes','','2025-01-01T00:00:00Z','2025-01-01T01:00:00Z',0,'expired')`)
	require.NoError(t, err)
	require.NoError(t, database.EnsureSchemas(ctx, db, database.SchemaProviderFunc(exposure.Schema)))
	events, err := exposure.RecentActivity(ctx, db, 50)
	require.NoError(t, err)
	require.Empty(t, events, "upgrading must not assign a new timestamp to historical writes")
	_, err = db.ExecContext(ctx, `WITH RECURSIVE seq(id) AS (SELECT 1 UNION ALL SELECT id+1 FROM seq WHERE id<1003)
 INSERT INTO leases SELECT id,'app-'||id,'','2025-01-01T00:00:00Z','9999-12-31T23:59:59.999999999Z',0,'active' FROM seq`)
	require.NoError(t, err)
	events, err = exposure.RecentActivity(ctx, db, 2000)
	require.NoError(t, err)
	require.Len(t, events, 1000)
	require.Equal(t, "app-1003", events[0].Scenario)
	require.Equal(t, "app-4", events[999].Scenario)
	require.Contains(t, events[0].Change, "Until stopped")
}
