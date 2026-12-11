package control

import (
	"testing"
	"time"

	devicedomain "device-control/internal/devices"
	"device-control/internal/identity"
	"device-control/strategy"
	"device-control/strategy/fakes"
	strategyregistry "device-control/strategy/registry"
	"github.com/stretchr/testify/require"
)

func TestRetainedAVDIdentityDoesNotRouteLegacyPortLease(t *testing.T) {
	ctx := t.Context()
	fixture := fakes.New("android-adb", strategy.StatusAvailable, strategy.CapInput)
	registry := strategyregistry.New(fixture)
	service, db := testService(t)
	const legacyID = "android-dc9a3451691dacfc"
	const stableID = "emulator-avd-0123456789abcdef0123456789abcdef"
	const endpoint = "emulator-5610"
	// Migration starts with the exact persisted shape written by the port-only
	// version, including a held lease and an adb-serial claim.
	for _, record := range []devicedomain.Record{
		{ID: legacyID, Serial: endpoint, IdentityKey: endpoint, IdentityKind: string(identity.ADBSerial)},
		{ID: stableID, Serial: stableID, IdentityKey: stableID, IdentityKind: string(identity.AndroidAVD)},
	} {
		record.Kind, record.Endpoint, record.StrategyID, record.Transport = "emulator", endpoint, fixture.ID(), "usb"
		record.Status, record.Health = strategy.StatusAvailable, strategy.StatusAvailable
		record = service.devices.UpsertIdentity(record)
		require.NoError(t, service.persistObservedTransportProfiles(ctx, record))
		require.NoError(t, service.persistIdentityClaims(ctx, record))
	}
	now := time.Now().UTC()
	_, err := db.ExecContext(ctx, `INSERT INTO device_control_sessions (id, device_id, actor, state, lease_token, expires_at, created_at) VALUES (?, ?, 'legacy operator', 'held', 'legacy-token', ?, ?)`, "legacy-session", legacyID, now.Add(time.Minute).Format(time.RFC3339Nano), now.Format(time.RFC3339Nano))
	require.NoError(t, err)

	reloaded, err := NewWithDB(registry, db)
	require.NoError(t, err)
	legacy, err := reloaded.DescribeDevice(ctx, legacyID)
	require.NoError(t, err)
	require.Equal(t, "emulator", legacy.Kind)
	require.Equal(t, strategy.HealthUnreachable, legacy.Health)
	_, ok := reloaded.strategyForFlow(legacyID, "usb")
	require.False(t, ok, "a legacy held lease cannot route to the reused port")
	_, err = reloaded.ReleaseContext(ctx, "legacy-session")
	require.NoError(t, err)
	_, err = reloaded.AcquireContext(ctx, legacyID, "new operator", time.Minute)
	require.ErrorContains(t, err, "unknown device")

	current, err := reloaded.DescribeDevice(ctx, stableID)
	require.NoError(t, err)
	require.Equal(t, "emulator", current.Kind)
	require.Equal(t, strategy.HealthUnreachable, current.Health)
	require.Equal(t, stableID, current.IdentityKey)
	require.Len(t, current.Claims, 1)
	require.Equal(t, identity.AndroidAVD, current.Claims[0].Kind)
	_, ok = reloaded.strategyForFlow(stableID, "usb")
	require.True(t, ok)
	session, err := reloaded.AcquireContext(ctx, stableID, "new operator", time.Minute)
	require.NoError(t, err)
	require.Equal(t, stableID, session.DeviceID)
}
