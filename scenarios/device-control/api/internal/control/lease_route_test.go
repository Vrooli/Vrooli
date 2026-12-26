package control

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

func TestDeviceTargetLeaseFollowsExactDatabaseRoute(t *testing.T) {
	const leaseID = "native-route"
	ctx := t.Context()
	database, err := coredb.Open(ctx, coredb.Config{Driver: coredb.DriverSQLite, DSN: filepath.Join(t.TempDir(), "primary.db"), MaxOpenConns: 1, MaxIdleConns: 1})
	require.NoError(t, err)
	t.Cleanup(func() { _ = database.Close() })
	dbPath := func() string { return filepath.Join(t.TempDir(), "routed.db") }
	fixture := &nativeWorkspaceFixture{Strategy: fakes.New("android-adb", strategy.StatusAvailable, strategy.CapInput, strategy.CapScreenshot)}
	svc, err := NewWithDB(strategyregistry.New(fixture), database)
	require.NoError(t, err)
	t.Cleanup(func() { _ = svc.QuiesceObservers(context.Background()) })
	database.SetTestPoolInitializer(func(ctx context.Context, pool *sql.DB) error { return PrepareDatabase(ctx, pool) })
	require.NoError(t, database.InstallTestPool(ctx, dbPath(), leaseID, time.Minute))
	pinned, err := database.PinTestPool(ctx, leaseID)
	require.NoError(t, err)
	binding := targetRun("local-owner")
	require.Len(t, svc.ListDeviceTargets(ctx, binding.Owner), 1)
	held, err := svc.ClaimDeviceTarget(pinned, binding.TargetID, binding.Owner, "")
	require.NoError(t, err)
	t.Run("primary cannot inspect or renew the controller", func(t *testing.T) {
		view, err := svc.GetDeviceTarget(ctx, binding.TargetID, binding.Owner)
		require.NoError(t, err)
		require.Empty(t, view.ControlID)
		require.Nil(t, view.LeaseExpires)
		_, err = svc.ClaimDeviceTarget(ctx, binding.TargetID, binding.Owner, held.LeaseToken)
		require.ErrorIs(t, err, ErrDeviceTargetLease)
	})
	agent, err := svc.ShareDeviceTarget(pinned, binding, held.LeaseToken, held.ControlID)
	require.NoError(t, err)
	_, live, err := svc.DeviceTargetAgentSession(pinned, binding.TargetID)
	require.NoError(t, err)
	activity, err := svc.SubscribeDeviceTargetActivity(pinned, binding.TargetID, binding.Owner, func(context.Context, DeviceTargetRunBinding) (bool, error) { return true, nil })
	require.NoError(t, err)
	defer activity.Close()
	deny := func(t *testing.T, other context.Context) {
		t.Helper()
		require.Empty(t, svc.ListLiveSessionsContext(other))
		_, _, err := svc.DeviceTargetAgentSession(other, binding.TargetID)
		require.ErrorIs(t, err, ErrDeviceTargetLease)
		_, err = svc.SubscribeDeviceTargetActivity(other, binding.TargetID, binding.Owner, func(context.Context, DeviceTargetRunBinding) (bool, error) {
			t.Fatal("foreign database route reached run authority")
			return false, nil
		})
		require.ErrorIs(t, err, ErrDeviceTargetLease)
		_, finish, err := svc.registerSessionOperation(other, live, binding.TargetID, time.Second)
		if finish != nil {
			finish()
		}
		require.Error(t, err)
		err = svc.WithDeviceTargetAgent(other, binding, agent.ControlID, func(context.Context) error { t.Fatal("foreign route dispatched"); return nil })
		require.ErrorIs(t, err, ErrDeviceTargetLease)
		require.ErrorIs(t, svc.RevokeDeviceTargetAgent(other, binding, agent.ControlID), ErrDeviceTargetLease)
	}
	t.Run("primary cannot use a delegated turn", func(t *testing.T) { deny(t, ctx) })
	require.Len(t, svc.ListLiveSessionsContext(pinned), 1)
	active, finish, err := svc.registerSessionOperation(pinned, live, binding.TargetID, time.Minute)
	require.NoError(t, err)
	defer finish()
	require.NoError(t, database.ClearTestPool(leaseID))
	require.NoError(t, database.InstallTestPool(ctx, dbPath(), leaseID, time.Minute))
	replacement, err := database.PinTestPool(ctx, leaseID)
	require.NoError(t, err)
	t.Run("a closed pool cannot be resurrected", func(t *testing.T) { deny(t, pinned) })
	t.Run("a new pool cannot inherit the same name", func(t *testing.T) { deny(t, replacement) })

	// Replacing a pool cannot leave a physical button held. A fresh claim
	// first cancels the obsolete operation and waits for its cleanup.
	_, err = svc.ClaimDeviceTarget(replacement, binding.TargetID, binding.Owner, "")
	require.ErrorIs(t, err, ErrDeviceTargetBusy)
	require.ErrorIs(t, active.Err(), context.Canceled)
	requireClosedActivity(t, activity)
	finish()
	next, err := svc.ClaimDeviceTarget(replacement, binding.TargetID, binding.Owner, "")
	require.NoError(t, err)
	require.NotEqual(t, next.ControlID, agent.ControlID)
	require.NoError(t, svc.ReleaseDeviceTarget(replacement, binding.TargetID, binding.Owner, next.LeaseToken))
	require.Empty(t, svc.ListLiveSessionsContext(replacement))
}
