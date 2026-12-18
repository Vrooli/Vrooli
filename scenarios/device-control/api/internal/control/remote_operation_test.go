package control

import (
	"context"
	"testing"
	"time"

	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

type capturingDispatch struct {
	got FleetJob
	run FleetRun
	err error
}

func (c *capturingDispatch) Dispatch(_ context.Context, job FleetJob) (FleetRun, error) {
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
