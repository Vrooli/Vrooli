package control

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/identity"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/androidadb"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"

	"github.com/stretchr/testify/require"
)

// scriptedADBRunner is a deterministic androidadb.Runner. Scripted commands
// return their canned output; any other command returns empty output with no
// error, so capability probes for unscripted verbs resolve to unavailable
// without failing the onboarding path.
type scriptedADBRunner struct {
	mu        sync.Mutex // Screenshot and inventory commands can arrive together.
	responses map[string][]byte
	calls     []string
}

type networkTVCastFixture struct{ *fakes.Strategy }

func (f networkTVCastFixture) Enumerate(context.Context) ([]strategy.Device, error) {
	return []strategy.Device{{
		ID: "cast-tv", IdentityKey: "fixture-cast", IdentityKind: string(identity.CastID),
		Endpoint: "192.0.2.12:8009", Model: "SmartTV 4K", StrategyID: f.ID(), Transport: "cast", Health: strategy.StatusAvailable,
		ObservedAt: time.Now().UTC(),
	}}, nil
}

func TestWorkspaceObservesComposedNetworkTVAfterInventoryRefresh(t *testing.T) {
	const endpoint = "192.0.2.12:5555"
	const serial = "fixture-tv-serial"
	const adbDevice = "adb -s " + endpoint
	var frame bytes.Buffer
	require.NoError(t, png.Encode(&frame, image.NewRGBA(image.Rect(0, 0, 8, 8))))
	runner := &scriptedADBRunner{responses: map[string][]byte{
		"adb connect " + endpoint:                []byte("connected to " + endpoint),
		"adb devices -l":                         []byte("List of devices attached\n" + endpoint + "\tdevice model:SmartTV_4K\n"),
		adbDevice + " shell getprop ro.serialno": []byte(serial + "\n"),
		adbDevice + " exec-out screencap -p":     append([]byte("Vendor frame preamble\n"), frame.Bytes()...),
		adbDevice + " shell dumpsys power":       []byte("Display Power: state=ON"),
		adbDevice + " shell dumpsys window":      []byte("KeyguardServiceDelegate\n  showing=false"),
		adbDevice + " shell input --help":        []byte("Usage: input"),
	}}
	for _, promoted := range []bool{false, true} {
		name := "discovered endpoint"
		if promoted {
			name = "saved endpoint"
		}
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			cast := networkTVCastFixture{fakes.New("google-cast", strategy.StatusAvailable)}
			svc := New(strategyregistry.New(androidadb.NewWithRunner(runner, ""), cast))
			t.Cleanup(func() { _ = svc.QuiesceObservers(context.Background()) })
			claim, err := identity.NewClaim(string(identity.ADBSerial), serial, "android-adb", "owner-asserted")
			require.NoError(t, err)
			castClaim, err := identity.NewClaim(string(identity.CastID), "fixture-cast", cast.ID(), "observed")
			require.NoError(t, err)
			now := time.Now().UTC()
			svc.devices.UpsertIdentity(devicedomain.Record{
				ID: "cast-tv", Claims: []identity.IdentityClaim{claim, castClaim}, Kind: "physical", Serial: "cast-serial",
				StrategyID: cast.ID(), Transport: "cast", Model: "SmartTV 4K",
				Health: strategy.StatusAvailable, Status: strategy.StatusAvailable, ObservedAt: now,
			})
			if promoted {
				svc.transportStates["cast-tv"] = transportState{
					DeviceID: "cast-tv", Serial: serial, StrategyID: "android-adb",
					Transport: "wireless", Endpoint: endpoint, UpdatedAt: now,
				}
			}
			onboarded, err := svc.OnboardNetworkADB(ctx, endpoint)
			require.NoError(t, err)
			require.Equal(t, "cast-tv", onboarded.ID, "the verified ADB serial should resolve to the existing canonical TV")
			attached, err := svc.AttachNetworkTransport(ctx, onboarded.ID, "cast-tv")
			require.NoError(t, err, "same-identity onboarding must report its coalesced ADB route as attached")
			require.True(t, attached.Confirmed)
			require.Equal(t, "cast-tv", attached.CanonicalID)
			targets := svc.ListDeviceTargets(ctx, "owner")
			device, err := svc.DescribeDevice(ctx, "cast-tv")
			require.NoError(t, err)
			require.Equal(t, strategy.StatusAvailable, device.Health)
			require.Len(t, device.Transports, 2)
			if promoted {
				require.Equal(t, "android-adb", device.StrategyID)
				require.Equal(t, "wireless", device.Transport)
				require.Equal(t, endpoint, device.Endpoint)
			}
			require.Len(t, targets, 1)
			require.Equal(t, "cast-tv", targets[0].ID)
			target, err := svc.GetDeviceTarget(ctx, "cast-tv", "owner")
			require.NoError(t, err)
			require.Equal(t, "ready", target.Availability)
			require.True(t, target.CanObserve)
			require.True(t, target.CanControl)
			capture, err := svc.ObserveDeviceTarget(ctx, "cast-tv")
			require.NoError(t, err)
			require.Equal(t, 8, capture.Width)
			require.Equal(t, 8, capture.Height)
		})
	}
}

func TestWorkspaceReadsStandbyWithoutScreenshotAndReconnectsOfflineADB(t *testing.T) {
	const endpoint = "192.0.2.12:5555"
	const serial = "fixture-tv-serial"
	var connected atomic.Bool
	var awake atomic.Bool
	var acceptReconnect atomic.Bool
	var captures atomic.Int32
	var frame bytes.Buffer
	require.NoError(t, png.Encode(&frame, image.NewRGBA(image.Rect(0, 0, 8, 8))))
	acceptReconnect.Store(true)
	runner := androidADBRunnerFunc(func(_ context.Context, name string, args ...string) ([]byte, error) {
		switch strings.Join(append([]string{name}, args...), " ") {
		case "adb devices -l":
			deviceStatus := "offline"
			if connected.Load() {
				deviceStatus = "device"
			}
			return []byte("List of devices attached\n" + endpoint + "\t" + deviceStatus + " model:SmartTV_4K\n"), nil
		case "adb connect " + endpoint:
			if !acceptReconnect.Load() {
				return nil, errors.New("test endpoint unreachable")
			}
			connected.Store(true)
			return []byte("connected to " + endpoint), nil
		case "adb -s " + endpoint + " shell getprop ro.serialno":
			return []byte(serial), nil
		case "adb -s " + endpoint + " shell dumpsys power":
			if awake.Load() {
				return []byte("mWakefulness=Awake\nDisplay Power: state=ON"), nil
			}
			return []byte("mWakefulness=Asleep\nDisplay Power: state=OFF"), nil
		case "adb -s " + endpoint + " shell dumpsys window":
			return []byte("KeyguardServiceDelegate\n  showing=false"), nil
		case "adb -s " + endpoint + " exec-out screencap -p":
			captures.Add(1)
			if awake.Load() {
				return frame.Bytes(), nil
			}
			return nil, errors.New("screen is in standby")
		}
		return nil, nil
	})
	ctx := t.Context()
	svc := New(strategyregistry.New(androidadb.NewWithRunner(runner, "")))
	t.Cleanup(func() { _ = svc.QuiesceObservers(context.Background()) })
	id := "cast-tv"
	now := time.Now().UTC()
	svc.devices.UpsertIdentity(devicedomain.Record{ID: id, Serial: serial, StrategyID: "android-adb", Transport: "wireless", Kind: "physical", ObservedAt: now})
	svc.transportStates[id] = transportState{DeviceID: id, Serial: serial, StrategyID: "android-adb", Transport: "wireless", Endpoint: endpoint, UpdatedAt: now}
	targets := svc.ListDeviceTargets(ctx, "owner")
	require.Len(t, targets, 1)
	require.Equal(t, "ready", targets[0].Availability)
	record, found := svc.devices.Get(id)
	require.True(t, found)
	require.Len(t, record.Transports, 1)
	require.Equal(t, strategy.StatusUnverified, record.Transports[0].Capabilities[strategy.CapScreenshot].Status)
	require.Equal(t, strategy.StatusAvailable, record.Transports[0].Capabilities[strategy.CapNativeRecording].Status)
	target, err := svc.GetDeviceTarget(ctx, id, "owner")
	require.NoError(t, err)
	require.Equal(t, "ready", target.Availability)
	require.Equal(t, "off", target.ScreenState)
	require.Equal(t, "unlocked", target.LockState)
	require.False(t, target.CanObserve)
	require.False(t, target.CanControl)

	awake.Store(true)
	target, err = svc.GetDeviceTarget(ctx, id, "owner")
	require.NoError(t, err)
	require.Equal(t, "on", target.ScreenState)
	require.True(t, target.CanObserve, "wake must recover preview without waiting for inventory")
	_, err = svc.ReconnectDevice(ctx, id)
	require.NoError(t, err)
	require.Zero(t, captures.Load(), "explicit reconnect must verify identity without taking a screenshot")
	require.Zero(t, captures.Load(), "discovery and the wake probe must leave screen contents private")
	capture, err := svc.ObserveDeviceTarget(ctx, id)
	require.NoError(t, err)
	require.EqualValues(t, 1, captures.Load())
	require.Equal(t, 8, capture.Width)
	require.Equal(t, 8, capture.Height)

	acceptReconnect.Store(false)
	connected.Store(false)
	targets = svc.ListDeviceTargets(ctx, "owner")
	require.Len(t, targets, 1)
	require.Equal(t, "offline", targets[0].Availability)
	target, err = svc.GetDeviceTarget(ctx, id, "owner")
	require.NoError(t, err)
	require.Equal(t, "offline", target.Availability)
	require.Empty(t, target.ScreenState)
	require.False(t, target.CanObserve)
	_, err = svc.ObserveDeviceTarget(ctx, id)
	require.ErrorIs(t, err, ErrDeviceTargetUnavailable)
	require.EqualValues(t, 1, captures.Load())
}

type androidADBRunnerFunc func(context.Context, string, ...string) ([]byte, error)

func (f androidADBRunnerFunc) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return f(ctx, name, args...)
}

func TestTVRestoreIgnoresLegacyCastWirelessProfile(t *testing.T) {
	_, db := testService(t)
	for _, profile := range []struct{ name, endpoint string }{{"cast", "192.0.2.12:8009"}, {"wireless", "192.0.2.12:8009"}} {
		_, err := db.ExecContext(t.Context(), `INSERT INTO device_control_transport_profiles
			(device_id, serial, strategy_id, transport, endpoint, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			"cast-tv", "fixture-cast", "google-cast", profile.name, profile.endpoint, time.Now().Format(time.RFC3339Nano))
		require.NoError(t, err)
	}
	restored, err := NewWithDB(strategyregistry.New(), db)
	require.NoError(t, err)
	device, err := restored.DescribeDevice(t.Context(), "cast-tv")
	require.NoError(t, err)
	require.Len(t, device.Transports, 1)
	require.Equal(t, "cast", device.Transports[0].Name)
}

func (r *scriptedADBRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	key := strings.Join(append([]string{name}, args...), " ")
	r.mu.Lock()
	r.calls = append(r.calls, key)
	r.mu.Unlock()
	if out, ok := r.responses[key]; ok {
		return out, nil
	}
	return []byte{}, nil
}

func TestAndroidTVNetworkADBOnboardingAndApplicationLifecycle(t *testing.T) { // [REQ:DVC-P0-011]
	var frame bytes.Buffer
	require.NoError(t, png.Encode(&frame, image.NewRGBA(image.Rect(0, 0, 8, 8))))
	// A firmware log preamble precedes the PNG, mirroring the live SmartTV.
	screencap := append([]byte("Init wrapper sys mutex successful\n"), frame.Bytes()...)

	endpoint := "192.0.2.15:5555"
	runner := &scriptedADBRunner{responses: map[string][]byte{
		"adb connect 192.0.2.15:5555":                                        []byte("connected to 192.0.2.15:5555"),
		"adb devices -l":                                                     []byte("List of devices attached\n192.0.2.15:5555\tdevice model:SmartTV_4K\n"),
		"adb -s 192.0.2.15:5555 shell getprop ro.serialno":                   []byte("TV-fixture-1\n"),
		"adb -s 192.0.2.15:5555 shell getprop ro.build.version.release":      []byte("12\n"),
		"adb -s 192.0.2.15:5555 exec-out screencap -p":                       screencap,
		"adb -s 192.0.2.15:5555 shell input --help":                          []byte("usage: input"),
		"adb -s 192.0.2.15:5555 shell pm list packages":                      []byte("package:org.smarttube.stable\n"),
		"adb -s 192.0.2.15:5555 shell pm list packages org.smarttube.stable": []byte("package:org.smarttube.stable\n"),
		"adb -s 192.0.2.15:5555 shell dumpsys package org.smarttube.stable":  []byte("versionName=32.47"),
		"adb -s 192.0.2.15:5555 shell pm list packages com.example.absent":   []byte(""),
	}}

	svc := New(strategyregistry.New(androidadb.NewWithRunner(runner, "")))

	// Onboarding derives identity from the hardware serial, publishes
	// app-lifecycle, and leaves pixels private until explicitly requested.
	device, err := svc.OnboardNetworkADB(context.Background(), endpoint)
	require.NoError(t, err)
	require.Equal(t, "TV-fixture-1", device.Serial)
	require.Equal(t, endpoint, device.Endpoint)
	require.Equal(t, "wireless", device.Transport)
	require.NotContains(t, device.ID, endpoint)
	attached, err := svc.AttachNetworkTransport(context.Background(), device.ID, device.ID)
	require.NoError(t, err, "a verified endpoint coalesced under its existing serial identity is already attached")
	require.True(t, attached.Confirmed)
	require.Equal(t, device.ID, attached.CanonicalID)
	require.Equal(t, "adb-serial=TV-fixture-1", attached.Claim)
	caps := map[string]string{}
	for _, c := range device.Capabilities {
		caps[c.Name] = c.Status
	}
	require.Equal(t, "available", caps["app-lifecycle"], "network TV must publish app-lifecycle")
	require.Equal(t, strategy.StatusUnverified, caps["screenshot"], "onboarding does not read the private display")

	// An unselected transport routes to the endpoint-bound strategy, never the
	// ambient base adapter.
	routed, ok := svc.strategyForFlow(device.ID, "")
	require.True(t, ok)
	require.NotNil(t, routed)
	observer, ok := routed.(strategy.Observer)
	require.True(t, ok)
	captured, err := observer.Observe(t.Context())
	require.NoError(t, err)
	require.Equal(t, 8, captured.Width, "an explicit capture still decodes the log-prefixed frame")

	// package-state is verified against the live device, under a lease.
	session, err := svc.Acquire(device.ID, "test", time.Minute)
	require.NoError(t, err)

	present, err := svc.ExecuteAppLifecycle(context.Background(), device.ID, AppLifecycleOperation{
		Actor:               "test",
		LeaseToken:          session.LeaseToken,
		AppLifecycleRequest: strategy.AppLifecycleRequest{Operation: "package-state", Package: "org.smarttube.stable"},
	})
	require.NoError(t, err)
	require.True(t, present.Result.Installed)
	require.Equal(t, "32.47", present.Result.Version)
	require.NotEmpty(t, present.CommandID)
	require.Equal(t, "success", present.Audit.Outcome)
	require.Equal(t, "wireless", present.Audit.Transport, "audit must record the endpoint-bound transport, not empty")

	absent, err := svc.ExecuteAppLifecycle(context.Background(), device.ID, AppLifecycleOperation{
		Actor:               "test",
		LeaseToken:          session.LeaseToken,
		AppLifecycleRequest: strategy.AppLifecycleRequest{Operation: "package-state", Package: "com.example.absent"},
	})
	require.NoError(t, err)
	require.False(t, absent.Result.Installed)
}
