package control

import (
	"database/sql"
	"os"
	"sort"
	"testing"
	"time"

	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"

	"github.com/stretchr/testify/require"
)

// Proves presence on the equipment attached to this host. Point
// DEVICE_CONTROL_PRESENCE_PROOF_DB at a copy of a Device Control database
// (never the served file). The proof restores that inventory with the real
// adapters, runs one sweep and reports each surface before and after. Devices
// named in DEVICE_CONTROL_PRESENCE_PROOF_EXPECT (comma-free, one ID) must return.
func TestPresenceProofOnAttachedEquipment(t *testing.T) { // [REQ:DVC-P0-033]
	path := os.Getenv("DEVICE_CONTROL_PRESENCE_PROOF_DB")
	if path == "" {
		t.Skip("set DEVICE_CONTROL_PRESENCE_PROOF_DB to a copy of a Device Control database")
	}
	db, err := sql.Open("sqlite", "file:"+path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	service, err := NewWithDB(strategyregistry.DefaultWithEnvironment(nil), db, evidenceRoots(t))
	require.NoError(t, err)
	t.Cleanup(func() { _ = service.QuiesceObservers(t.Context()) })

	report := func(stage string) map[string]string {
		surfaces, _ := service.NativeSurfaces(t.Context(), "proof")
		sort.Slice(surfaces, func(i, j int) bool { return surfaces[i].ID < surfaces[j].ID })
		seen := map[string]string{}
		for _, surface := range surfaces {
			seen[surface.ID] = surface.Availability
			t.Logf("%s: %-12s %-8s %s (%s)", stage, surface.Name, surface.Availability, surface.ID, surface.Device.HealthReason)
		}
		return seen
	}
	before := report("restored")
	started := time.Now()
	service.restorePresence(t.Context(), DefaultPresence, map[string]presenceRetry{}, started)
	after := report("after one sweep")
	t.Logf("sweep took %s, %d surfaces listed of %d retained rows", time.Since(started).Round(time.Millisecond), len(after), len(service.devices.List()))
	if expect := os.Getenv("DEVICE_CONTROL_PRESENCE_PROOF_EXPECT"); expect != "" {
		require.Equal(t, "offline", before[expect], "the expected device was restored as already present")
		require.Equal(t, "ready", after[expect])
	}
}
