package registry

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/environment"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidtvremote"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/homeassistant"

	"github.com/stretchr/testify/require"
)

func TestDefaultWithEnvironmentResolvesConfiguredNetworkStrategies(t *testing.T) {
	registry := DefaultWithEnvironment(environment.MapReader{
		"DEVICE_CONTROL_ANDROID_TV_REMOTE_ENDPOINT": "192.0.2.10:6466",
		"DEVICE_CONTROL_ANDROID_TV_REMOTE_IDENTITY": "tv-serial",
		"DEVICE_CONTROL_ANDROID_TV_REMOTE_NAME":     "Living Room TV",
		"DEVICE_CONTROL_GOOGLE_CAST_ENDPOINT":       "192.0.2.11:8009",
		"DEVICE_CONTROL_GOOGLE_CAST_IDENTITY":       "cast-identity",
		"DEVICE_CONTROL_GOOGLE_CAST_NAME":           "Cast TV",
		"HOME_ASSISTANT_URL":                        "http://ha.example:8123",
		"HOME_ASSISTANT_TOKEN":                      "fixture-token",
	})

	remote, ok := registry.Get("android-tv-remote")
	require.True(t, ok)
	remoteDevices, err := remote.(interface {
		Enumerate(context.Context) ([]strategy.Device, error)
	}).Enumerate(context.Background())
	require.NoError(t, err)
	require.Len(t, remoteDevices, 1)
	require.Equal(t, "192.0.2.10:6466", remoteDevices[0].Endpoint)
	require.Equal(t, "Living Room TV", remoteDevices[0].Name)

	cast, ok := registry.Get("google-cast")
	require.True(t, ok)
	castDevices, err := cast.(interface {
		Enumerate(context.Context) ([]strategy.Device, error)
	}).Enumerate(context.Background())
	require.NoError(t, err)
	require.Len(t, castDevices, 1)
	require.Equal(t, "192.0.2.11:8009", castDevices[0].Endpoint)
	require.Equal(t, "Cast TV", castDevices[0].Name)

	ha, ok := registry.Get("home-assistant-rest")
	require.True(t, ok)
	declaration, err := ha.(*homeassistant.Strategy).Describe(context.Background())
	require.NoError(t, err)
	require.Equal(t, strategy.StatusAvailable, declaration.Status)

	_, ok = remote.(*androidtvremote.Strategy)
	require.True(t, ok)
}

type concurrentProbe struct {
	id     string
	ready  chan struct{}
	blocks bool
}

type panicProbe struct{}

func (panicProbe) ID() string                                             { return "panic" }
func (panicProbe) Describe(context.Context) (strategy.Declaration, error) { panic("probe failed") }

func TestListIsolatesPanickingStrategy(t *testing.T) {
	ready := make(chan struct{})
	results := New(panicProbe{}, &concurrentProbe{id: "healthy", ready: ready}).List(context.Background())
	require.Len(t, results, 2)
	require.Equal(t, "healthy", results[0].StrategyID)
	require.Equal(t, strategy.StatusAvailable, results[0].Status)
	require.Equal(t, "panic", results[1].StrategyID)
	require.Equal(t, strategy.StatusUnavailable, results[1].Status)
}

func TestListDoesNotStartProbesAfterCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	results := New(panicProbe{}).List(ctx)
	require.Len(t, results, 1)
	require.Equal(t, strategy.StatusUnavailable, results[0].Status)
	require.Contains(t, results[0].NextActions, "context canceled")
}

func (p *concurrentProbe) ID() string { return p.id }
func (p *concurrentProbe) Describe(ctx context.Context) (strategy.Declaration, error) {
	if p.blocks {
		select {
		case <-p.ready:
		case <-ctx.Done():
			return strategy.Declaration{}, ctx.Err()
		}
	} else {
		close(p.ready)
	}
	return strategy.Declaration{StrategyID: p.id, Status: strategy.StatusAvailable}, nil
}

func TestListProbesStrategiesIndependentlyAndKeepsOrder(t *testing.T) {
	ready := make(chan struct{})
	registry := New(&concurrentProbe{id: "a-slow", ready: ready, blocks: true}, &concurrentProbe{id: "z-fast", ready: ready})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	results := registry.List(ctx)
	require.Len(t, results, 2)
	require.Equal(t, "a-slow", results[0].StrategyID)
	require.Equal(t, "z-fast", results[1].StrategyID)
	require.Equal(t, strategy.StatusAvailable, results[0].Status)
	require.Equal(t, strategy.StatusAvailable, results[1].Status)
}

type blockingEnumerator struct {
	id, serial string
	ready      chan struct{}
	signal     bool
}

func (b *blockingEnumerator) ID() string { return b.id }
func (b *blockingEnumerator) Describe(context.Context) (strategy.Declaration, error) {
	return strategy.Declaration{StrategyID: b.id, Status: strategy.StatusAvailable, Capabilities: map[string]strategy.Capability{}}, nil
}
func (b *blockingEnumerator) Enumerate(ctx context.Context) ([]strategy.Device, error) {
	if b.signal {
		close(b.ready)
	} else {
		select {
		case <-b.ready:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return []strategy.Device{{ID: b.id + "-device", Serial: b.serial, StrategyID: b.id, Transport: "stub", Health: strategy.StatusAvailable}}, nil
}

// Independent transports enumerate concurrently, so a slow transport does not
// block a fast one, and the published device order stays deterministic by ID.
func TestListDevicesEnumeratesTransportsIndependentlyAndKeepsOrder(t *testing.T) {
	ready := make(chan struct{})
	registry := New(
		&blockingEnumerator{id: "a-slow", serial: "s1", ready: ready},
		&blockingEnumerator{id: "z-fast", serial: "s2", ready: ready, signal: true},
	)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	devices := registry.ListDevices(ctx)
	require.Len(t, devices, 2)
	require.Equal(t, "a-slow", devices[0].Declaration.StrategyID)
	require.Equal(t, "z-fast", devices[1].Declaration.StrategyID)
}

type fixtureHub struct {
	serial string
}

func (h *fixtureHub) ID() string { return "fixture-hub" }

func (h *fixtureHub) Describe(context.Context) (strategy.Declaration, error) {
	capabilities := map[string]strategy.Capability{}
	for _, name := range []string{strategy.CapInput, strategy.CapScreenshot, strategy.CapProperty, strategy.CapSensor, strategy.CapMedia} {
		capabilities[name] = strategy.Capability{Name: name, Status: strategy.StatusUnavailable, Reason: "fixture hub target does not expose this modality"}
	}
	switch h.serial {
	case "light-1":
		capabilities[strategy.CapProperty] = strategy.Capability{Name: strategy.CapProperty, Status: strategy.StatusAvailable, StateClass: strategy.StateBearing}
	case "tv-1":
		capabilities[strategy.CapInput] = strategy.Capability{Name: strategy.CapInput, Status: strategy.StatusAvailable, StateClass: strategy.EventBearing}
		capabilities[strategy.CapMedia] = strategy.Capability{Name: strategy.CapMedia, Status: strategy.StatusAvailable, StateClass: strategy.EventBearing}
	case "sensor-1":
		capabilities[strategy.CapSensor] = strategy.Capability{Name: strategy.CapSensor, Status: strategy.StatusAvailable, StateClass: strategy.StateBearing}
	}
	return strategy.Declaration{StrategyID: h.ID(), DeviceID: h.serial, Transport: "fixture", Description: "fixture hub target", Status: strategy.StatusAvailable, Capabilities: capabilities}, nil
}

func (h *fixtureHub) Enumerate(context.Context) ([]strategy.Device, error) {
	return []strategy.Device{
		{ID: "fixture-light", Serial: "light-1", Name: "Kitchen light", StrategyID: h.ID(), Transport: "hub", Health: strategy.StatusAvailable},
		{ID: "fixture-tv", Serial: "tv-1", Name: "Living room TV", StrategyID: h.ID(), Transport: "hub", Health: strategy.StatusAvailable},
		{ID: "fixture-sensor", Serial: "sensor-1", Name: "Temperature sensor", StrategyID: h.ID(), Transport: "hub", Health: strategy.StatusAvailable},
	}, nil
}

func (h *fixtureHub) ForDevice(serial string) strategy.Strategy { return &fixtureHub{serial: serial} }

func TestListDevicesReportsPerTargetCapabilityProfiles(t *testing.T) {
	devices := New(&fixtureHub{}).ListDevices(context.Background())
	require.Len(t, devices, 3)
	profiles := map[string][]string{}
	for _, item := range devices {
		available := make([]string, 0)
		for name, capability := range item.Declaration.Capabilities {
			if capability.Status == strategy.StatusAvailable {
				available = append(available, name)
			}
		}
		profiles[item.Device.Serial] = available
	}
	require.ElementsMatch(t, []string{strategy.CapProperty}, profiles["light-1"])
	require.ElementsMatch(t, []string{strategy.CapInput, strategy.CapMedia}, profiles["tv-1"])
	require.ElementsMatch(t, []string{strategy.CapSensor}, profiles["sensor-1"])
}

func TestAndroidADBConfigPrefersPrivateServerUnlessOperatorOverrides(t *testing.T) {
	defaults := androidADBConfig(environment.MapReader{})
	require.True(t, defaults.PrivateADBServer)
	require.False(t, defaults.RequireDefaultServer)
	require.Equal(t, filepath.Join(mustHome(t), ".vrooli", "device-control", "adb"), defaults.ADBUserHome)
	require.Empty(t, defaults.ADBServerPort)

	configured := androidADBConfig(environment.MapReader{
		"DEVICE_CONTROL_ADB_SERVER_PORT": "5099",
		"DEVICE_CONTROL_ADB_HOME":        "/tmp/device-control-adb",
	})
	require.True(t, configured.PrivateADBServer)
	require.Equal(t, "5099", configured.ADBServerPort)
	require.Equal(t, "/tmp/device-control-adb", configured.ADBUserHome)

	shared := androidADBConfig(environment.MapReader{"DEVICE_CONTROL_ADB_SERVER_MODE": "shared"})
	require.False(t, shared.PrivateADBServer)
	require.False(t, shared.RequireDefaultServer)

	override := androidADBConfig(environment.MapReader{"ANDROID_ADB_SERVER_PORT": "5037"})
	require.True(t, override.RequireDefaultServer)
	require.False(t, override.PrivateADBServer)
}

func mustHome(t *testing.T) string {
	t.Helper()
	home, err := os.UserHomeDir()
	require.NoError(t, err)
	return home
}
