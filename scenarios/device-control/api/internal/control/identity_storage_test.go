package control

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	devices "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/identity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

func storageFixture(t *testing.T) (*Service, *sql.DB) {
	t.Helper()
	svc, db := testService(t)
	for _, id := range []string{"screen", "remote", "speaker"} {
		svc.devices.UpsertIdentity(devices.Record{ID: id, Kind: "physical", StrategyID: "fake", Transport: "lan", Endpoint: id, IdentityKind: string(identity.CastID), IdentityKey: id, Claims: []identity.IdentityClaim{{Kind: identity.CastID, Value: id, StrategyID: "fake", Evidence: "observed"}}, Health: strategy.StatusAvailable, Status: strategy.StatusAvailable})
	}
	return svc, db
}

func countRows(t *testing.T, db *sql.DB, query string) int {
	t.Helper()
	var n int
	require.NoError(t, db.QueryRowContext(t.Context(), query).Scan(&n))
	return n
}

func TestSplitRestoresEveryMemberAndSelectedRoute(t *testing.T) {
	for _, restart := range []bool{false, true} {
		name := "live"
		if restart {
			name = "reopened"
		}
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			svc, db := storageFixture(t)
			require.NoError(t, svc.persistInventory(ctx, &transportState{DeviceID: "remote", Transport: "lan", StrategyID: "fake", Endpoint: "remote", UpdatedAt: time.Now().UTC()}))
			for _, id := range []string{"remote", "speaker"} {
				_, err := svc.MergeDevices(ctx, "screen", id, "cast-id=screen")
				require.NoError(t, err)
			}
			if restart {
				var err error
				svc, err = NewWithDB(registry.New(), db)
				require.NoError(t, err)
				_, found := svc.devices.Get("remote")
				require.False(t, found, "merged hardware must not be separately addressable")
			}
			recovered, err := svc.SplitDevice(ctx, "screen")
			require.NoError(t, err)
			require.Len(t, recovered, 3)
			require.Equal(t, "remote", svc.transportStates["remote"].Endpoint)
			reopened, err := NewWithDB(registry.New(), db)
			require.NoError(t, err)
			require.Equal(t, "remote", reopened.transportStates["remote"].Endpoint)
			require.Len(t, reopened.devices.List(), 3)
			for _, id := range []string{"screen", "remote", "speaker"} {
				record, found := reopened.devices.Get(id)
				require.True(t, found)
				require.Len(t, record.Claims, 1)
				require.Equal(t, id, record.Claims[0].Value)
			}
		})
	}
}

func TestIdentitySplitAndMergeRefusePartialStorage(t *testing.T) {
	ctx := t.Context()
	svc, db := storageFixture(t)
	_, err := db.ExecContext(ctx, `CREATE TRIGGER reject_profile BEFORE INSERT ON device_control_transport_profiles
 BEGIN SELECT RAISE(ABORT,'full disk');END`)
	require.NoError(t, err)
	_, err = svc.MergeDevices(ctx, "screen", "remote", "cast-id=screen")
	require.Error(t, err)
	_, ok := svc.devices.Get("remote")
	require.True(t, ok)
	require.Zero(t, countRows(t, db, "SELECT count(*) FROM device_control_identity_merges"))
	_, err = db.ExecContext(ctx, "DROP TRIGGER reject_profile")
	require.NoError(t, err)
	_, err = svc.MergeDevices(ctx, "screen", "remote", "cast-id=screen")
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `CREATE TRIGGER reject_split BEFORE INSERT ON device_control_identity_claims
 WHEN NEW.device_id='remote' BEGIN SELECT RAISE(ABORT,'full disk');END`)
	require.NoError(t, err)
	_, err = svc.SplitDevice(ctx, "screen")
	require.Error(t, err)
	require.Equal(t, 1, countRows(t, db, "SELECT count(*) FROM device_control_identity_merges"))
	_, ok = svc.devices.Get("remote")
	require.False(t, ok)
	_, err = db.ExecContext(ctx, "DROP TRIGGER reject_split")
	require.NoError(t, err)
	_, err = svc.SplitDevice(ctx, "screen")
	require.NoError(t, err)
}

func TestIdentityChangeCannotExpandAnActiveLease(t *testing.T) {
	svc, _ := storageFixture(t)
	ctx := t.Context()
	lease, err := svc.AcquireContext(ctx, "screen", "operator", time.Minute)
	require.NoError(t, err)
	_, err = svc.MergeDevices(ctx, "screen", "remote", "cast-id=screen")
	require.ErrorIs(t, err, ErrDeviceTargetBusy)
	_, err = svc.ReleaseContext(ctx, lease.ID)
	require.NoError(t, err)
	_, err = svc.MergeDevices(ctx, "screen", "remote", "cast-id=screen")
	require.NoError(t, err)
}

func TestSelectedTransportMigrationIsAtomicAndRepeatable(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	ctx := context.Background()
	_, err = db.Exec(`CREATE TABLE device_control_transports(device_id TEXT PRIMARY KEY,serial TEXT,strategy_id TEXT,transport TEXT,endpoint TEXT,updated_at TEXT);
 INSERT INTO device_control_transports VALUES ('phone','serial','android-adb','wireless','example','2026-01-02T11:00:00Z');
 CREATE TABLE device_control_transport_profiles(device_id TEXT,serial TEXT,strategy_id TEXT,transport TEXT,endpoint TEXT,updated_at TEXT,PRIMARY KEY(device_id,strategy_id,transport));
 CREATE TRIGGER reject_selection BEFORE INSERT ON device_control_transport_profiles BEGIN SELECT RAISE(IGNORE);END`)
	require.NoError(t, err)
	require.ErrorContains(t, PrepareDatabase(ctx, db), "could not be preserved")
	require.Equal(t, 1, countRows(t, db, "SELECT count(*) FROM device_control_transports"))
	_, err = db.Exec("DROP TRIGGER reject_selection")
	require.NoError(t, err)
	require.NoError(t, PrepareDatabase(ctx, db))
	require.NoError(t, PrepareDatabase(ctx, db))
	require.Equal(t, 1, countRows(t, db, "SELECT count(*) FROM device_control_transport_profiles WHERE selected AND endpoint='example'"))
	require.Zero(t, countRows(t, db, "SELECT count(*) FROM sqlite_schema WHERE name='device_control_transports'"))
}

func TestForgetDeviceFailureRetainsSelectionAndIdleAuthority(t *testing.T) {
	svc, db := storageFixture(t)
	ctx := t.Context()
	route := transportState{DeviceID: "screen", Transport: "lan", StrategyID: "fake", Endpoint: "screen", UpdatedAt: time.Now().UTC()}
	require.NoError(t, svc.persistInventory(ctx, &route))
	svc.transportStates["screen"] = route
	original := svc.deviceTargetTurnLocked("screen").idleControlID("viewer")
	_, err := db.ExecContext(ctx, `CREATE TRIGGER fail_forget BEFORE DELETE ON device_control_transport_profiles BEGIN SELECT RAISE(ABORT,'failed disk'); END`)
	require.NoError(t, err)
	removed, err := svc.ForgetDevice(ctx, "screen")
	require.Error(t, err)
	require.False(t, removed)
	require.Equal(t, original, svc.deviceTargetTurnLocked("screen").idleControlID("viewer"))
	_, found := svc.devices.Get("screen")
	require.True(t, found)
	require.Equal(t, route, svc.transportStates["screen"])
	_, err = db.ExecContext(ctx, "DROP TRIGGER fail_forget")
	require.NoError(t, err)
	removed, err = svc.ForgetDevice(ctx, "screen")
	require.NoError(t, err)
	require.True(t, removed)
	require.NotEqual(t, original, svc.deviceTargetTurnLocked("screen").idleControlID("viewer"))
	require.Zero(t, countRows(t, db, "SELECT count(*) FROM device_control_transport_profiles WHERE device_id='screen'"))
}

func TestIdentityReservationExcludesOnlyAffectedDevices(t *testing.T) {
	svc, _ := storageFixture(t)
	finish, err := svc.beginIdentityChange("screen", "remote")
	require.NoError(t, err)
	ctx := t.Context()
	_, err = svc.AcquireContext(ctx, "screen", "human", time.Minute)
	require.ErrorIs(t, err, ErrDeviceTargetBusy)
	_, err = svc.acquireSession(ctx, "remote", "viewer", time.Minute, true)
	require.ErrorIs(t, err, ErrDeviceTargetBusy)
	_, err = svc.AcquireContext(ctx, "speaker", "human", time.Minute)
	require.NoError(t, err)
	finish(false)
	_, err = svc.AcquireContext(ctx, "screen", "human", time.Minute)
	require.NoError(t, err)
}
