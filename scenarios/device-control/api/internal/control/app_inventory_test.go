package control

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

// appFixture declares application inventory plus a state reader.
type appFixture struct {
	*fakes.Strategy
	inventory strategy.AppInventory
}

func (f *appFixture) Enumerate(context.Context) ([]strategy.Device, error) {
	return []strategy.Device{{
		ID: "app-device", Name: "App Device", StrategyID: f.ID(), Transport: "usb",
		Health: strategy.StatusAvailable, ObservedAt: time.Now().UTC(), IdentityKey: "app-device-identity",
		Transports: []strategy.DeviceTransport{{StrategyID: f.ID(), Name: "usb", Health: strategy.StatusAvailable}},
	}}, nil
}

func (f *appFixture) InspectAppInventory(context.Context) (strategy.AppInventory, error) {
	return f.inventory, nil
}

func (f *appFixture) ReadState(context.Context) (strategy.DeviceState, error) {
	return strategy.DeviceState{ForegroundPackage: "com.example.app"}, nil
}

func TestAppInventorySortsFocusFirstAndMarksForeground(t *testing.T) {
	fixture := &appFixture{
		Strategy: fakes.New("app-fixture", strategy.StatusAvailable),
		inventory: strategy.AppInventory{
			ObservedAt: time.Now().UTC(),
			Apps: []strategy.AppStorage{
				{Package: "com.android.settings", System: true, DataDir: "/data/data/com.android.settings"},
				{Package: "com.example.other"},
				{Package: "com.example.app"},
			},
		},
	}
	service := New(strategyregistry.New(fixture))
	require.NotEmpty(t, service.Devices(context.Background()))

	view, err := service.AppInventory(context.Background(), "app-device")
	require.NoError(t, err)
	require.Equal(t, "app-device", view.DeviceID)
	require.Equal(t, "com.example.app", view.ForegroundPackage)
	require.Len(t, view.Apps, 3)
	// The foreground application sorts first; the platform application sorts last.
	require.Equal(t, "com.example.app", view.Apps[0].Package)
	require.Equal(t, "com.example.other", view.Apps[1].Package)
	require.True(t, view.Apps[2].System)
	require.Equal(t, "com.android.settings", view.Apps[2].Package)
}

func TestAppInventoryRejectsADeviceWithoutAnInspector(t *testing.T) {
	service := New(strategyregistry.New(&applessFixture{Strategy: fakes.New("no-apps", strategy.StatusAvailable)}))
	require.NotEmpty(t, service.Devices(context.Background()))
	_, err := service.AppInventory(context.Background(), "appless-device")
	require.Error(t, err)
}

type applessFixture struct{ *fakes.Strategy }

func (f *applessFixture) Enumerate(context.Context) ([]strategy.Device, error) {
	return []strategy.Device{{
		ID: "appless-device", Name: "Appless Device", StrategyID: f.ID(), Transport: "usb",
		Health: strategy.StatusAvailable, ObservedAt: time.Now().UTC(), IdentityKey: "appless-identity",
		Transports: []strategy.DeviceTransport{{StrategyID: f.ID(), Name: "usb", Health: strategy.StatusAvailable}},
	}}, nil
}

func TestSortAppsByFocusOrdersForegroundThenThirdPartyThenSystem(t *testing.T) {
	apps := []strategy.AppStorage{
		{Package: "z.system", System: true},
		{Package: "b.third"},
		{Package: "a.focus"},
		{Package: "a.system", System: true},
		{Package: "a.third"},
	}
	sortAppsByFocus(apps, "a.focus")
	require.Equal(t, []string{"a.focus", "a.third", "b.third", "a.system", "z.system"}, []string{apps[0].Package, apps[1].Package, apps[2].Package, apps[3].Package, apps[4].Package})
}
