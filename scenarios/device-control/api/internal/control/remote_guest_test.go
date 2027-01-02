package control

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/platform-go/substrate"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

func remoteGuestDescriptionFixture() []byte {
	observed := time.Now().UTC()
	device := Device{
		ID: "node-guest", Name: "Temporary Android", Kind: "emulator", Serial: "GUEST123",
		StrategyID: "android-adb", Transport: "usb", TransportKind: strategy.TransportKindADB,
		Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, ObservedAt: observed,
		Transports: []strategy.DeviceTransport{{
			StrategyID: "android-adb", Name: "usb", TransportKind: strategy.TransportKindADB,
			Health: strategy.StatusAvailable, ObservedAt: &observed, LiveCapture: []string{"frame-stream", "h264-stream"},
			Capabilities: map[string]strategy.Capability{
				strategy.CapScreenshot: {Name: strategy.CapScreenshot, Status: strategy.StatusAvailable},
				strategy.CapInput:      {Name: strategy.CapInput, Status: strategy.StatusAvailable, InputSteps: []string{"key", "text", "tap", "swipe"}},
			},
		}},
	}
	data, _ := json.Marshal(map[string]any{"device": device})
	return data
}

func TestRemoteGuestPlacementLaneOpensClaimsInputsAndCloses(t *testing.T) {
	service := New(strategyregistry.New(fakes.New("android-adb", strategy.StatusAvailable, strategy.CapScreenshot, strategy.CapInput)))
	dispatcher := &scriptedDispatch{}
	leases := &mediaLeases{}
	artifacts := &stubArtifacts{}
	service.SetFleetDispatch(dispatcher)
	service.SetBridgeDeviceLeases(leases)
	service.SetBridgeArtifacts(artifacts)
	bundle := flowResultBundle(t, RunResult{RunID: "node-flow", Disposition: "passed", Binding: RunBinding{DeviceID: "node-guest", Transport: "usb", LeaseID: "node-lease"}})
	var openReach, openToken string
	var closeReach, closeToken string
	dispatcher.run = func(job FleetJob) FleetRun {
		joined := strings.Join(job.Args, " ")
		switch job.Verb {
		case "guest open":
			openReach, openToken = job.Args[0], ""
			for index := 0; index+1 < len(job.Args); index++ {
				if job.Args[index] == "--lease" {
					openToken = job.Args[index+1]
				}
			}
			raw, _ := json.Marshal(map[string]any{"reach_id": openReach, "guest_id": "node-guest", "serial": "GUEST123", "name": "Temporary Android"})
			return FleetRun{ID: "open", NodeID: job.NodeID, ExitCode: 0, Output: string(raw)}
		case "device describe":
			return FleetRun{ID: "describe", NodeID: job.NodeID, ExitCode: 0, Output: string(remoteGuestDescriptionFixture())}
		case "device state":
			return FleetRun{ID: "state", NodeID: job.NodeID, ExitCode: 0, Output: `{"screen_state":"on","lock_state":"unlocked"}`}
		case "flow run":
			if !strings.Contains(joined, "--device GUEST123") {
				return FleetRun{ID: "flow-bad", NodeID: job.NodeID, ExitCode: 1, Output: "missing cross-node guest serial: " + joined}
			}
			artifacts.art = FleetArtifact{RunID: "node-flow", Name: "flow-bundle.tar.gz", MediaType: "application/gzip", Data: bundle}
			return FleetRun{ID: "node-flow", NodeID: job.NodeID, ExitCode: 0, ArtifactRefs: []string{"bridge://run/node-flow/flow-bundle.tar.gz"}}
		case "guest close":
			closeReach = job.Args[0]
			for index := 0; index+1 < len(job.Args); index++ {
				if job.Args[index] == "--lease" {
					closeToken = job.Args[index+1]
				}
			}
			return FleetRun{ID: "close", NodeID: job.NodeID, ExitCode: 0, Output: `{"closed":true}`}
		default:
			return FleetRun{ID: "bad", NodeID: job.NodeID, ExitCode: 1, Output: "unexpected verb " + job.Verb + " " + joined}
		}
	}
	guest, err := service.startRemoteIsolatedAndroid(t.Context(), "mac-mini", "alice")
	if err != nil {
		t.Fatalf("start remote guest: %v", err)
	}
	if guest.Target.ID == "" || guest.Target.Kind != "emulator" || guest.Target.Name != "Temporary Android" || !guest.Target.CanObserve || !guest.Target.CanControl {
		t.Fatalf("remote guest target = %+v", guest.Target)
	}
	if openReach == "" || openToken == "" || guest.Target.ID != openReach {
		t.Fatalf("open reach=%q token=%q target=%q", openReach, openToken, guest.Target.ID)
	}
	record, found := guest.Service.devices.Get(guest.Target.ID)
	if !found || record.HostNodeID != "mac-mini" || record.Serial != "GUEST123" || record.BridgeID != "" || record.Kind != "emulator" {
		t.Fatalf("synthetic guest record = %+v found=%v", record, found)
	}
	if surface, err := guest.Service.NativeSurface(t.Context(), guest.Target.ID, "alice"); err != nil || !surface.Android || !surface.CanControl || !surface.CanObserve {
		t.Fatalf("remote guest native surface = %+v, %v", surface, err)
	}
	claim, err := guest.Service.ClaimNativeSurface(t.Context(), guest.Target.ID, "alice", "")
	if err != nil || claim.LeaseToken == "" || claim.ControlID == "" {
		t.Fatalf("claim remote guest = %+v, %v", claim, err)
	}
	x, y := 2, 3
	if err := guest.Service.InputDeviceTarget(t.Context(), guest.Target.ID, "alice", claim.LeaseToken, DeviceTargetInput{Kind: "tap", X: &x, Y: &y, Width: 4, Height: 4}); err != nil {
		t.Fatalf("input remote guest: %v", err)
	}
	if err := guest.Service.ReleaseDeviceTarget(t.Context(), guest.Target.ID, "alice", claim.LeaseToken); err != nil {
		t.Fatalf("release remote guest: %v", err)
	}
	if err := guest.Close(); err != nil {
		t.Fatalf("close remote guest: %v", err)
	}
	if closeReach != openReach || closeToken != openToken {
		t.Fatalf("close reach/token = %q/%q, want opened %q/%q", closeReach, closeToken, openReach, openToken)
	}
	if _, found := guest.Service.devices.Get(guest.Target.ID); found {
		t.Fatal("closed remote guest record remained in synthetic inventory")
	}
	// Verify the open and close reach holds were released and the flow job
	// stayed device-scoped to the remote guest reach.
	flowJobs := 0
	for _, call := range dispatcher.calls {
		switch call.Verb {
		case "flow run":
			flowJobs++
			if call.DeviceID != openReach || call.LeaseToken != claim.LeaseToken || call.WorkspaceOwner != "alice" {
				t.Fatalf("guest flow job = %+v", call)
			}
		case "guest open", "guest close":
			if call.DeviceID != openReach || call.LeaseToken != openToken {
				t.Fatalf("guest lifecycle job = %+v", call)
			}
		}
	}
	if flowJobs != 1 {
		t.Fatalf("guest flow jobs = %d, want one tap", flowJobs)
	}
}

func TestStartGuestUsesPlacementRemoteCandidateThroughBridge(t *testing.T) {
	service := New(strategyregistry.New(fakes.New("android-adb", strategy.StatusAvailable, strategy.CapScreenshot, strategy.CapInput)))
	dispatcher := &scriptedDispatch{}
	leases := &mediaLeases{}
	service.SetFleetDispatch(dispatcher)
	service.SetBridgeDeviceLeases(leases)
	service.SetBridgeArtifacts(&stubArtifacts{})
	service.guestPlacementOverride = func(context.Context) substrate.Verdict {
		return substrate.Verdict{Status: substrate.StatusRemote, Candidates: []substrate.Candidate{{NodeID: "mac-mini", Substrate: substrate.MacOSHVF, Transport: "bridge"}}}
	}
	dispatcher.run = func(job FleetJob) FleetRun {
		switch job.Verb {
		case "guest open":
			raw, _ := json.Marshal(map[string]any{"reach_id": job.Args[0], "guest_id": "node-guest", "serial": "GUEST123", "name": "Temporary Android"})
			return FleetRun{ID: "open", NodeID: job.NodeID, ExitCode: 0, Output: string(raw)}
		case "guest close":
			return FleetRun{ID: "close", NodeID: job.NodeID, ExitCode: 0, Output: `{"closed":true}`}
		case "device describe":
			return FleetRun{ID: "describe", NodeID: job.NodeID, ExitCode: 0, Output: string(remoteGuestDescriptionFixture())}
		case "device state":
			return FleetRun{ID: "state", NodeID: job.NodeID, ExitCode: 0, Output: `{"screen_state":"on","lock_state":"unlocked"}`}
		default:
			return FleetRun{ID: "bad", NodeID: job.NodeID, ExitCode: 1, Output: "unexpected verb " + job.Verb}
		}
	}
	guest, err := service.StartGuest(t.Context(), "alice")
	if err != nil {
		t.Fatalf("StartGuest: %v", err)
	}
	if guest == nil || guest.Service == nil || guest.Target.Kind != "emulator" || !guest.Target.CanControl {
		t.Fatalf("guest = %+v", guest)
	}
	if err := guest.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}

func TestRemoteGuestLivenessClosesSyntheticTargetWhenNodeReportsLoss(t *testing.T) {
	service := New(strategyregistry.New(fakes.New("android-adb", strategy.StatusAvailable, strategy.CapScreenshot, strategy.CapInput)))
	service.remoteGuestPollInterval = 10 * time.Millisecond
	dispatcher := &scriptedDispatch{}
	leases := &mediaLeases{}
	service.SetFleetDispatch(dispatcher)
	service.SetBridgeDeviceLeases(leases)
	service.SetBridgeArtifacts(&stubArtifacts{})
	var alive atomic.Bool
	alive.Store(true)
	var openReach, openToken string
	statusCalls := atomic.Int32{}
	dispatcher.run = func(job FleetJob) FleetRun {
		switch job.Verb {
		case "guest open":
			openReach, openToken = job.Args[0], ""
			for index := 0; index+1 < len(job.Args); index++ {
				if job.Args[index] == "--lease" {
					openToken = job.Args[index+1]
				}
			}
			raw, _ := json.Marshal(map[string]any{"reach_id": openReach, "guest_id": "node-guest", "serial": "GUEST123", "name": "Temporary Android"})
			return FleetRun{ID: "open", NodeID: job.NodeID, ExitCode: 0, Output: string(raw)}
		case "guest status":
			statusCalls.Add(1)
			if job.DeviceID != openReach || job.LeaseToken != openToken || !job.Observation || job.NodeID != "mac-mini" {
				return FleetRun{ID: "status-bad", NodeID: job.NodeID, ExitCode: 1, Output: "guest status lost reach or node scope"}
			}
			raw, _ := json.Marshal(map[string]any{"alive": alive.Load(), "reach_id": openReach, "guest_id": "node-guest", "serial": "GUEST123"})
			return FleetRun{ID: "status", NodeID: job.NodeID, ExitCode: 0, Output: string(raw)}
		case "guest close":
			return FleetRun{ID: "close", NodeID: job.NodeID, ExitCode: 0, Output: `{"closed":true}`}
		case "device describe":
			return FleetRun{ID: "describe", NodeID: job.NodeID, ExitCode: 0, Output: string(remoteGuestDescriptionFixture())}
		case "device state":
			return FleetRun{ID: "state", NodeID: job.NodeID, ExitCode: 0, Output: `{"screen_state":"on","lock_state":"unlocked"}`}
		default:
			return FleetRun{ID: "bad", NodeID: job.NodeID, ExitCode: 1, Output: "unexpected verb " + job.Verb}
		}
	}
	guest, err := service.startRemoteIsolatedAndroid(t.Context(), "mac-mini", "alice")
	if err != nil {
		t.Fatalf("start remote guest: %v", err)
	}
	reach := guest.Target.ID
	deadline := time.Now().Add(time.Second)
	for statusCalls.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if statusCalls.Load() == 0 {
		t.Fatal("control plane never polled remote guest status")
	}
	select {
	case <-guest.Done:
		t.Fatal("alive remote guest was closed by liveness polling")
	default:
	}
	if _, found := guest.Service.devices.Get(reach); !found {
		t.Fatal("alive remote guest record disappeared")
	}
	alive.Store(false)
	select {
	case <-guest.Done:
	case <-time.After(2 * time.Second):
		t.Fatal("remote guest closure was not observed after node reported loss")
	}
	if _, found := guest.Service.devices.Get(reach); found {
		t.Fatal("synthetic remote guest record remained after liveness loss")
	}
	if err := guest.Close(); err != nil {
		t.Fatalf("close after loss: %v", err)
	}
}

func TestRemoteGuestLivenessClosesAfterRepeatedUnreachableStatusProbes(t *testing.T) {
	service := New(strategyregistry.New(fakes.New("android-adb", strategy.StatusAvailable, strategy.CapScreenshot, strategy.CapInput)))
	service.remoteGuestPollInterval = 10 * time.Millisecond
	dispatcher := &scriptedDispatch{}
	service.SetFleetDispatch(dispatcher)
	service.SetBridgeDeviceLeases(&mediaLeases{})
	service.SetBridgeArtifacts(&stubArtifacts{})
	var statusCalls atomic.Int32
	dispatcher.run = func(job FleetJob) FleetRun {
		switch job.Verb {
		case "guest open":
			raw, _ := json.Marshal(map[string]any{"reach_id": job.Args[0], "guest_id": "node-guest", "serial": "GUEST123", "name": "Temporary Android"})
			return FleetRun{ID: "open", NodeID: job.NodeID, ExitCode: 0, Output: string(raw)}
		case "guest status":
			statusCalls.Add(1)
			return FleetRun{ID: "status-error", NodeID: job.NodeID, ExitCode: 1, Output: "node unreachable"}
		case "guest close":
			return FleetRun{ID: "close", NodeID: job.NodeID, ExitCode: 0, Output: `{"closed":true}`}
		case "device describe":
			return FleetRun{ID: "describe", NodeID: job.NodeID, ExitCode: 0, Output: string(remoteGuestDescriptionFixture())}
		case "device state":
			return FleetRun{ID: "state", NodeID: job.NodeID, ExitCode: 0, Output: `{"screen_state":"on","lock_state":"unlocked"}`}
		default:
			return FleetRun{ID: "bad", NodeID: job.NodeID, ExitCode: 1, Output: "unexpected verb " + job.Verb}
		}
	}
	guest, err := service.startRemoteIsolatedAndroid(t.Context(), "mac-mini", "alice")
	if err != nil {
		t.Fatalf("start remote guest: %v", err)
	}
	select {
	case <-guest.Done:
	case <-time.After(2 * time.Second):
		t.Fatalf("unreachable remote guest did not close; status calls=%d", statusCalls.Load())
	}
	if statusCalls.Load() < remoteGuestStatusFailures {
		t.Fatalf("status calls = %d, want at least %d", statusCalls.Load(), remoteGuestStatusFailures)
	}
}
