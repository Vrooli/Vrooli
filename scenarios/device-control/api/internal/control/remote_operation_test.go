package control

import (
	"context"
	"strings"
	"testing"
	"time"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

type capturingDispatch struct {
	got   FleetJob
	run   FleetRun
	err   error
	calls int
}

func (c *capturingDispatch) Dispatch(_ context.Context, job FleetJob) (FleetRun, error) {
	c.calls++
	c.got = job
	return c.run, c.err
}

// RemoteDeviceState routes a read to the node that hosts the device, under the
// lease Device Control holds, and decodes the node's JSON state. The device is
// named on the node by its cross-node identity (its serial).
func TestRemoteDeviceStateRoutesToHostNode(t *testing.T) {
	service := New(strategyregistry.New(fakes.New("phone-1", strategy.StatusAvailable, strategy.CapInput)))
	service.devices.UpsertIdentity(devicedomain.Record{ID: "phone-1", Kind: "desktop", HostNodeID: "mac-mini", Serial: "serial-1"})
	dispatcher := &capturingDispatch{run: FleetRun{ID: "run-1", NodeID: "mac-mini", ExitCode: 0, Output: `{"screen_state":"on","lock_state":"unlocked"}`}}
	service.SetFleetDispatch(dispatcher)
	service.SetBridgeDeviceLeases(&stubLeases{})

	lease, err := service.Acquire("phone-1", "owner", time.Minute)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	state, err := service.RemoteDeviceState(context.Background(), "phone-1", "owner", lease.LeaseToken)
	if err != nil {
		t.Fatalf("remote device state: %v", err)
	}
	if state.ScreenState != "on" || state.LockState != "unlocked" {
		t.Fatalf("state = %+v, want the node's decoded state", state)
	}
	if dispatcher.got.NodeID != "mac-mini" {
		t.Fatalf("node = %q, want the device's host node", dispatcher.got.NodeID)
	}
	if dispatcher.got.Verb != "device state" || len(dispatcher.got.Args) != 2 || dispatcher.got.Args[0] != "serial-1" || dispatcher.got.Args[1] != "--json" {
		t.Fatalf("job = %+v, want the serial-named JSON state read", dispatcher.got)
	}
	if dispatcher.got.DeviceID != "phone-1" || dispatcher.got.LeaseToken != lease.LeaseToken {
		t.Fatalf("device scope = %q/%q, want the local device id and lease token", dispatcher.got.DeviceID, dispatcher.got.LeaseToken)
	}
}

// A local device is read locally: RemoteDeviceState refuses it.
func TestRemoteDeviceStateRefusesLocalDevice(t *testing.T) {
	service := New(strategyregistry.New(fakes.New("phone-1", strategy.StatusAvailable, strategy.CapInput)))
	service.devices.UpsertIdentity(devicedomain.Record{ID: "phone-1", Kind: "physical", Serial: "serial-1"})
	if _, err := service.RemoteDeviceState(context.Background(), "phone-1", "owner", "token"); err == nil {
		t.Fatal("a device with no remote host node must not be read remotely")
	}
}

// Remote dispatch names the device by its cross-node serial or Bridge id. The
// node must resolve that identity to its local inventory id before leases,
// state reads or actuations touch the adapter.
func TestCrossNodeDeviceIdentityResolvesToLocalInventoryID(t *testing.T) {
	service, fake := newNativeWorkspaceFixture(t)
	service.devices.UpsertIdentity(devicedomain.Record{
		ID: "android-local-hash", Kind: "physical", StrategyID: "android-adb", Transport: "usb",
		Serial: "SERIAL1234", IdentityKey: "SERIAL1234",
		Status: strategy.StatusAvailable, Health: strategy.StatusAvailable,
		ObservedAt: time.Now().UTC(),
	})
	ctx := t.Context()
	if id, err := service.resolveDeviceID("SERIAL1234"); err != nil || id != "android-local-hash" {
		t.Fatalf("serial resolution = %q, %v; want local inventory id", id, err)
	}
	selected, err := service.resolveExactOrUniqueDevice(ctx, "SERIAL1234")
	if err != nil || selected.ID != "android-local-hash" {
		t.Fatalf("unique device selector by serial = %+v, %v", selected, err)
	}
	state, err := service.ReadDeviceState(ctx, "SERIAL1234")
	if err != nil || state.ScreenState != "on" || state.LockState != "unlocked" {
		t.Fatalf("state read by cross-node serial = %+v, %v", state, err)
	}
	if len(fake.Calls()) != 0 {
		t.Fatalf("state read applied input: %#v", fake.Calls())
	}

	bridgeService := New(strategyregistry.New(fakes.New("phone-1", strategy.StatusAvailable, strategy.CapInput)))
	bridgeService.devices.UpsertIdentity(devicedomain.Record{
		ID: "bridge-attached", Kind: "physical", BridgeID: "bridge-7", Serial: "SERIAL5678",
	})
	if id, err := bridgeService.resolveDeviceID("bridge-7"); err != nil || id != "bridge-attached" {
		t.Fatalf("bridge identity resolution = %q, %v; want local inventory id", id, err)
	}
}

func TestCrossNodeDeviceIdentityRefusesAmbiguousSerial(t *testing.T) {
	service := New(strategyregistry.New(fakes.New("phone-1", strategy.StatusAvailable, strategy.CapInput)))
	service.devices.UpsertIdentity(devicedomain.Record{ID: "device-a", Kind: "desktop", Serial: "duplicate"})
	service.devices.UpsertIdentity(devicedomain.Record{ID: "device-b", Kind: "desktop", Serial: "duplicate"})
	if _, err := service.resolveDeviceID("duplicate"); err == nil {
		t.Fatal("an ambiguous cross-node identity must not choose a device")
	}
}

func TestRemoteActuateDispatchesTypedCommandAndDecodesAudit(t *testing.T) {
	service := New(strategyregistry.New(fakes.New("phone-1", strategy.StatusAvailable, strategy.CapInput)))
	service.devices.UpsertIdentity(devicedomain.Record{
		ID: "remote-tv", Kind: "desktop", HostNodeID: "mac-mini", Serial: "serial-1",
		StrategyID: "phone-1", Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable,
		ObservedAt: time.Now().UTC(),
	})
	dispatcher := &capturingDispatch{run: FleetRun{
		ID: "run-1", NodeID: "mac-mini", ExitCode: 0,
		Output: `{"audit":{"id":"remote-audit","device_id":"node-device","transport":"cast","lease_id":"node-lease","verb":"direct-actuation","outcome":"success","actor":"owner"}}`,
	}}
	leases := &stubLeases{}
	service.SetFleetDispatch(dispatcher)
	service.SetBridgeDeviceLeases(leases)
	lease, err := service.Acquire("remote-tv", "owner", time.Minute)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	audit, err := service.ActuateDevice(t.Context(), "remote-tv", "owner", lease.LeaseToken,
		DirectActuation{Transport: "cast", Property: "volume", Value: 0.25})
	if err != nil {
		t.Fatalf("remote actuation: %v", err)
	}
	if dispatcher.calls != 1 || dispatcher.got.NodeID != "mac-mini" || dispatcher.got.Verb != "device actuate" ||
		dispatcher.got.DeviceID != "remote-tv" || dispatcher.got.LeaseToken != lease.LeaseToken || dispatcher.got.Actor != "owner" || dispatcher.got.Observation {
		t.Fatalf("dispatch job = %+v calls=%d", dispatcher.got, dispatcher.calls)
	}
	wantArgs := []string{
		"serial-1", "--property", "volume", "--value-json", "0.25", "--transport", "cast",
		"--actor", "owner", "--lease", lease.LeaseToken, "--json",
	}
	if strings.Join(dispatcher.got.Args, "\x00") != strings.Join(wantArgs, "\x00") {
		t.Fatalf("remote actuation args = %#v, want %#v", dispatcher.got.Args, wantArgs)
	}
	if audit.ID != "remote-audit" || audit.DeviceID != "remote-tv" || audit.Transport != "cast" || audit.Outcome != "success" {
		t.Fatalf("remote audit = %+v", audit)
	}
	if len(leases.held) != 1 || leases.held[0] != "remote-tv:"+lease.LeaseToken || len(leases.released) != 1 {
		t.Fatalf("bridge reach record = held %#v released %#v", leases.held, leases.released)
	}
}

func TestRemoteActuateValidatesBeforeDispatchAndSurfacesNodeFailure(t *testing.T) {
	service := New(strategyregistry.New(fakes.New("phone-1", strategy.StatusAvailable, strategy.CapInput)))
	service.devices.UpsertIdentity(devicedomain.Record{
		ID: "remote-tv", Kind: "desktop", HostNodeID: "mac-mini", Serial: "serial-1",
		StrategyID: "phone-1", Transport: "usb", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable,
		ObservedAt: time.Now().UTC(),
	})
	dispatcher := &capturingDispatch{run: FleetRun{ID: "run-1", NodeID: "mac-mini", ExitCode: 0, Output: `{"audit":{"id":"remote-audit"}}`}}
	leases := &stubLeases{}
	service.SetFleetDispatch(dispatcher)
	service.SetBridgeDeviceLeases(leases)
	lease, err := service.Acquire("remote-tv", "owner", time.Minute)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	if _, err := service.ActuateDevice(t.Context(), "remote-tv", "owner", lease.LeaseToken,
		DirectActuation{Key: "HOME", Media: "play"}); err == nil || !strings.Contains(err.Error(), "exactly one") {
		t.Fatalf("malformed remote actuation error = %v", err)
	}
	if dispatcher.calls != 0 {
		t.Fatalf("malformed remote actuation dispatched %d times", dispatcher.calls)
	}
	dispatcher.run = FleetRun{ID: "run-2", NodeID: "mac-mini", Status: "failed", ExitCode: 1, Output: "device is locked"}
	if _, err := service.ActuateDevice(t.Context(), "remote-tv", "owner", lease.LeaseToken, DirectActuation{Key: "HOME"}); err == nil || !strings.Contains(err.Error(), "device is locked") {
		t.Fatalf("node failure error = %v", err)
	}
	dispatcher.run = FleetRun{ID: "run-3", NodeID: "mac-mini", ExitCode: 0, Output: `{}`}
	if _, err := service.ActuateDevice(t.Context(), "remote-tv", "owner", lease.LeaseToken, DirectActuation{Key: "HOME"}); err == nil || !strings.Contains(err.Error(), "no audit receipt") {
		t.Fatalf("missing audit error = %v", err)
	}
}

// RemoteScreenshot dispatches the screenshot verb with its wake/home intent and
// returns the artifact bytes the node produced.
func TestRemoteScreenshotRoutesAndFetches(t *testing.T) {
	service := New(strategyregistry.New(fakes.New("phone-1", strategy.StatusAvailable, strategy.CapInput)))
	service.devices.UpsertIdentity(devicedomain.Record{ID: "phone-1", Kind: "desktop", HostNodeID: "mac-mini", Serial: "serial-1"})
	dispatcher := &capturingDispatch{run: FleetRun{ID: "run-1", NodeID: "mac-mini", ExitCode: 0, ArtifactRefs: []string{"bridge://run/run-1/screenshot.png"}}}
	service.SetFleetDispatch(dispatcher)
	service.SetBridgeDeviceLeases(&stubLeases{})
	artifacts := &stubArtifacts{art: FleetArtifact{RunID: "run-1", Name: "screenshot.png", MediaType: "image/png", Data: []byte("PNG")}}
	service.SetBridgeArtifacts(artifacts)

	lease, err := service.Acquire("phone-1", "owner", time.Minute)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	got, err := service.RemoteScreenshot(context.Background(), "phone-1", "owner", lease.LeaseToken, RemoteCaptureOptions{Home: true})
	if err != nil {
		t.Fatalf("remote screenshot: %v", err)
	}
	if string(got.Data) != "PNG" {
		t.Fatalf("artifact = %+v, want the node's bytes", got)
	}
	if dispatcher.got.Verb != "device screenshot" || len(dispatcher.got.Args) != 2 || dispatcher.got.Args[0] != "serial-1" || dispatcher.got.Args[1] != "--home" {
		t.Fatalf("job = %+v, want the serial-named screenshot with --home", dispatcher.got)
	}
	if !dispatcher.got.Observation {
		t.Fatal("a screenshot is a read; its job must accept an observation lease")
	}
	if artifacts.gotRun != "run-1" || artifacts.gotName != "screenshot.png" {
		t.Fatalf("fetch = %q/%q, want the produced artifact", artifacts.gotRun, artifacts.gotName)
	}
}

// Capture routes a screenshot for a device reachable only through a trusted node
// and persists the fetched bytes as local evidence, so the evidence-download
// surface serves them unchanged.
func TestCaptureRoutesRemoteScreenshot(t *testing.T) {
	service, err := NewWithDB(strategyregistry.New(fakes.New("phone-1", strategy.StatusAvailable, strategy.CapInput)), nil, evidenceRoots(t))
	if err != nil {
		t.Fatalf("service: %v", err)
	}
	service.devices.UpsertIdentity(devicedomain.Record{ID: "phone-1", Kind: "desktop", HostNodeID: "mac-mini", Serial: "serial-1"})
	dispatcher := &capturingDispatch{run: FleetRun{ID: "run-1", NodeID: "mac-mini", ExitCode: 0, ArtifactRefs: []string{"bridge://run/run-1/screenshot.png"}}}
	service.SetFleetDispatch(dispatcher)
	service.SetBridgeDeviceLeases(&stubLeases{})
	service.SetBridgeArtifacts(&stubArtifacts{art: FleetArtifact{RunID: "run-1", Name: "screenshot.png", MediaType: "image/png", Data: []byte("PNG")}})

	result, err := service.Capture(context.Background(), CaptureRequest{Device: "phone-1", Kind: "screenshot", Actor: "cli"})
	if err != nil {
		t.Fatalf("capture: %v", err)
	}
	if result.Disposition != "passed" || len(result.Evidence) != 1 {
		t.Fatalf("result = %+v, want a passed capture with one evidence reference", result)
	}
	if result.Evidence[0].Producer != "device-control@mac-mini" {
		t.Fatalf("producer = %q, want the remote provenance", result.Evidence[0].Producer)
	}
	if dispatcher.got.NodeID != "mac-mini" || dispatcher.got.Verb != "device screenshot" {
		t.Fatalf("job = %+v, want a screenshot dispatched to the host node", dispatcher.got)
	}
}

// deviceHostRoute distinguishes a remote host node from the local host.
func TestDeviceHostRouteLocalVsRemote(t *testing.T) {
	service := New(strategyregistry.New(fakes.New("phone-1", strategy.StatusAvailable, strategy.CapInput)))
	service.SetHostNodeID("this-host")
	service.devices.UpsertIdentity(devicedomain.Record{ID: "remote", Kind: "desktop", HostNodeID: "mac-mini", Serial: "s1"})
	service.devices.UpsertIdentity(devicedomain.Record{ID: "local", Kind: "physical", Serial: "s2"})
	service.devices.UpsertIdentity(devicedomain.Record{ID: "self", Kind: "physical", HostNodeID: "this-host", Serial: "s3"})

	if node, serial, remote := service.deviceHostRoute("remote"); !remote || node != "mac-mini" || serial != "s1" {
		t.Fatalf("remote = %q/%q/%v, want mac-mini/s1/true", node, serial, remote)
	}
	if _, _, remote := service.deviceHostRoute("local"); remote {
		t.Fatal("a device with no host node is local")
	}
	if _, _, remote := service.deviceHostRoute("self"); remote {
		t.Fatal("a device hosted on this host's own node id is local")
	}
}

// ReadDeviceState routes a state read to the host node for a routable remote
// device, so `device state` works unchanged without the caller holding a lease.
func TestReadDeviceStateRoutesToHostNode(t *testing.T) {
	service := New(strategyregistry.New(fakes.New("phone-1", strategy.StatusAvailable, strategy.CapInput)))
	service.devices.UpsertIdentity(devicedomain.Record{ID: "phone-1", Kind: "desktop", HostNodeID: "mac-mini", Serial: "serial-1"})
	dispatcher := &capturingDispatch{run: FleetRun{ID: "run-1", NodeID: "mac-mini", ExitCode: 0, Output: `{"screen_state":"on","lock_state":"unlocked"}`}}
	service.SetFleetDispatch(dispatcher)
	service.SetBridgeDeviceLeases(&stubLeases{})

	state, err := service.ReadDeviceState(context.Background(), "phone-1")
	if err != nil {
		t.Fatalf("read device state: %v", err)
	}
	if state.ScreenState != "on" || state.LockState != "unlocked" {
		t.Fatalf("state = %+v, want the node's decoded state", state)
	}
	if dispatcher.got.NodeID != "mac-mini" || dispatcher.got.Verb != "device state" {
		t.Fatalf("job = %+v, want a state read dispatched to the host node", dispatcher.got)
	}
	if !dispatcher.got.Observation {
		t.Fatal("a state read is a read; its job must accept an observation lease")
	}
}
