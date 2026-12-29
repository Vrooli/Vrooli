package main

import (
	"context"
	"testing"
	"time"

	"data-backup-manager/internal/audits"
	auditsmocks "data-backup-manager/internal/audits/mocks"
	"data-backup-manager/internal/destinationreadiness"
	"data-backup-manager/internal/destinations"
	destinationmocks "data-backup-manager/internal/destinations/mocks"
	"data-backup-manager/internal/kept"
	"data-backup-manager/internal/plans"
	planmocks "data-backup-manager/internal/plans/mocks"
	restoresmocks "data-backup-manager/internal/restores/mocks"
	"data-backup-manager/internal/runs"
	runmocks "data-backup-manager/internal/runs/mocks"
	"data-backup-manager/internal/scheduler"

	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/scheduletest"
)

type readingRestores struct {
	restoresmocks.FakeService
	from string
}

func (r *readingRestores) Reading(_ context.Context, destinationID string) (bool, error) {
	return destinationID == r.from, nil
}

func TestDrillsSeeEverythingThatUsesADestination(t *testing.T) {
	db := databasetest.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(t.Context(), db, apidb.SchemaProviderFunc(kept.Schema)))
	insert := func(id, destination string, state kept.State) {
		t.Helper()
		_, err := db.ExecContext(t.Context(), `INSERT INTO kept_copies (id, idempotency_key, name, folder, days, state, destination_id, created_at)
			VALUES (?, ?, 'n', '/f', 30, ?, ?, '2026-01-01T00:00:00Z')`, id, id, state, destination)
		require.NoError(t, err)
	}
	insert("copying", "kept-copying", kept.Checking)
	insert("resting", "idle", kept.Kept)
	insert("read", "kept-reading", kept.Kept)
	_, err := db.ExecContext(t.Context(), `INSERT INTO kept_restores (id, idempotency_key, copy_id, target, state, created_at)
		VALUES ('r', 'r', 'read', '/to', ?, '2026-01-01T00:00:00Z')`, kept.Working)
	require.NoError(t, err)

	clock := scheduletest.New(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	planSvc := &planmocks.FakeService{ListOut: []plans.Plan{
		{ID: "running", Enabled: true, DestinationIDs: []string{"running-there"}},
		{ID: "due", Enabled: true, DestinationIDs: []string{"due-there"}},
		{ID: "later", Enabled: true, DestinationIDs: []string{"idle"}},
	}}
	repo := &runmocks.FakeRepository{}
	_, err = repo.CreateRun(t.Context(), runs.Run{ID: "run", PlanID: "running", Status: runs.RunSnapshotting})
	require.NoError(t, err)
	registered := &destinationmocks.FakeService{}
	for _, id := range []string{"running-there", "due-there", "restoring", "kept-copying", "kept-reading", "audited", "idle"} {
		registered.ListOut = append(registered.ListOut, destinations.Destination{ID: id})
	}
	registered.ListOut = append(registered.ListOut, destinations.Destination{ID: "same-disk"})
	registered.ListOut[0].DeviceIdentity = &destinationreadiness.DeviceIdentity{Serial: "usb"}
	registered.ListOut[7].DeviceIdentity = registered.ListOut[0].DeviceIdentity
	traffic := destinationTraffic{
		destinations: registered,
		history:      backupHistory{plans: planSvc, repo: repo},
		scheduler: scheduler.New(clock, fixedPlans{
			{ID: "due", Schedule: "1h", Enabled: true, LastRunAt: clock.Now().Add(-2 * time.Hour)},
			{ID: "later", Schedule: "1h", Enabled: true, LastRunAt: clock.Now()},
		}, nil),
		restores: &readingRestores{from: "restoring"},
		kept:     kept.NewService(kept.Deps{DB: db}),
		audits: &auditsmocks.FakeService{ListOut: []audits.Audit{
			{DestinationID: "audited", Status: audits.AuditRunning}, {DestinationID: "idle", Status: audits.AuditCompleted},
		}},
	}
	for destination, busy := range map[string]bool{
		"running-there": true, "due-there": true, "restoring": true, "kept-copying": true, "kept-reading": true, "audited": true, "idle": false,
		"same-disk": true, // On the disk that a backup writes to.
	} {
		why, err := traffic.InUse(t.Context(), destination)
		require.NoError(t, err)
		require.Equal(t, busy, why != "", "%s: %q", destination, why)
	}

	// Tests of backups wait for a store that is due to be cleaned up.
	traffic.upkeep = &destinations.Upkeep{Destinations: registered}
	why, err := traffic.InUse(t.Context(), "idle")
	require.NoError(t, err)
	require.NotEmpty(t, why)
}

type fixedPlans []scheduler.DuePlan

func (p fixedPlans) SchedulablePlans(context.Context) ([]scheduler.DuePlan, error) { return p, nil }
