package control

import (
	"context"
	"testing"

	"device-control/strategy/androidtvremote"
	"device-control/strategy/registry"

	"github.com/stretchr/testify/require"
)

func TestDiscoverLANPreservesRemoteIdentityKind(t *testing.T) {
	remote := androidtvremote.New(androidtvremote.WithDevices(androidtvremote.Device{
		Serial: "tv-instance.local", Name: "Living room", Endpoint: "192.0.2.40:6466",
	}))
	svc := New(registry.New(remote))

	services, err := svc.DiscoverLAN(context.Background())
	require.NoError(t, err)
	require.Len(t, services, 1)
	require.Equal(t, "android-tv:tv-instance.local", services[0].ID)
	require.Empty(t, services[0].IdentityKey)
	require.Empty(t, services[0].IdentityKind, "an instance selector without a Bluetooth MAC is not a durable hardware claim")

	record, err := svc.materializePairingDiscovery(context.Background(), services[0].ID)
	require.NoError(t, err)
	require.Empty(t, record.IdentityKind)
	require.Empty(t, record.Claims, "pairing discovery must not persist a Bluetooth-MAC claim from an instance selector")
}
