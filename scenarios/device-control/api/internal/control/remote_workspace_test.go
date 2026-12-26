package control

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
	"github.com/vrooli/vrooli/scenarios/device-control/flowbundle"
)

type scriptedDispatch struct {
	calls []FleetJob
	run   func(FleetJob) FleetRun
}

func (d *scriptedDispatch) Dispatch(_ context.Context, job FleetJob) (FleetRun, error) {
	d.calls = append(d.calls, job)
	if d.run != nil {
		return d.run(job), nil
	}
	return FleetRun{}, nil
}

func flowResultBundle(t *testing.T, result RunResult) []byte {
	t.Helper()
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var bundle bytes.Buffer
	if err := flowbundle.WriteFiles(&bundle, encoded, nil); err != nil {
		t.Fatal(err)
	}
	return bundle.Bytes()
}

func remoteDeviceDescriptionFixture() []byte {
	observed := time.Now().UTC()
	device := Device{
		ID: "node-remote", Name: "Remote TV", Kind: "physical", DeviceClass: "tv",
		StrategyID: "phone-1", Transport: "remote", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable,
		ObservedAt: observed,
		Transports: []strategy.DeviceTransport{{
			StrategyID: "android-adb", Name: "remote", TransportKind: "adb", DeviceClass: "tv",
			Health: strategy.StatusAvailable, Endpoint: "192.0.2.10:5555", ObservedAt: &observed,
			Operations: []string{"play", "pause"},
			Capabilities: map[string]strategy.Capability{
				strategy.CapScreenshot: {Name: strategy.CapScreenshot, Status: strategy.StatusAvailable},
				strategy.CapInput:      {Name: strategy.CapInput, Status: strategy.StatusAvailable, InputSteps: []string{"key", "text", "tap", "swipe"}},
				strategy.CapMedia:      {Name: strategy.CapMedia, Status: strategy.StatusAvailable},
				strategy.CapControllerState: {Name: strategy.CapControllerState, Status: strategy.StatusAvailable, ControllerProfile: &strategy.ControllerProfile{
					Buttons:             []strategy.ControllerButtonProfile{{Name: "DPAD_DOWN"}},
					SimultaneousButtons: true,
				}},
				strategy.CapProperty: {Name: strategy.CapProperty, Status: strategy.StatusAvailable},
			},
			Properties: []strategy.PropertyDescriptor{{Name: "volume", ValueType: "number", Writable: true}},
		}},
	}
	data, _ := json.Marshal(map[string]any{"device": device})
	return data
}

func newRemoteWorkspaceService(t *testing.T, bundle []byte) (*Service, *scriptedDispatch, any) {
	t.Helper()
	attached := &attachedFixture{device: AttachedDevice{ID: "bridge-remote", Name: "Remote TV", HostNodeID: "mac-mini", Kind: "android", Transport: "remote", Serial: "serial-1", TrustState: "trusted", Reachability: "reachable"}}
	service, err := NewWithDBAndAttached(strategyregistry.New(fakes.New("phone-1", strategy.StatusAvailable, strategy.CapInput, strategy.CapMedia, strategy.CapProperty, strategy.CapControllerState)), nil, attached, evidenceRoots(t))
	if err != nil {
		t.Fatal(err)
	}
	service.devices.UpsertIdentity(devicedomain.Record{
		ID: "remote-tv", Name: "Remote TV", Kind: "physical", DeviceClass: "tv", HostNodeID: "mac-mini",
		Serial: "serial-1", BridgeID: "bridge-remote", BridgeKind: "android", StrategyID: "phone-1",
		Transport: "remote", Status: strategy.StatusAvailable, Health: strategy.StatusAvailable, ObservedAt: time.Now().UTC(),
	})
	dispatch := &scriptedDispatch{}
	dispatch.run = func(job FleetJob) FleetRun {
		switch job.Verb {
		case "device describe":
			return FleetRun{ID: "describe-1", NodeID: job.NodeID, ExitCode: 0, Output: string(remoteDeviceDescriptionFixture())}
		case "device state":
			return FleetRun{ID: "state-1", NodeID: job.NodeID, ExitCode: 0, Output: `{"screen_state":"on","lock_state":"unlocked"}`}
		case "flow run":
			return FleetRun{ID: "flow-1", NodeID: job.NodeID, ExitCode: 0, ArtifactRefs: []string{"bridge://run/flow-1/flow-bundle.tar.gz"}}
		default:
			return FleetRun{ID: "other", NodeID: job.NodeID, ExitCode: 1, Output: "unexpected verb"}
		}
	}
	service.SetFleetDispatch(dispatch)
	service.SetBridgeDeviceLeases(&stubLeases{})
	service.SetBridgeArtifacts(&stubArtifacts{art: FleetArtifact{RunID: "flow-1", Name: "flow-bundle.tar.gz", MediaType: "application/gzip", Data: bundle}})
	return service, dispatch, nil
}

func TestRemoteNativeSurfaceProjectionAndWorkspaceInputLane(t *testing.T) {
	service, dispatch, _ := newRemoteWorkspaceService(t, flowResultBundle(t, RunResult{RunID: "node-run", Disposition: "passed", Binding: RunBinding{DeviceID: "node-remote", Transport: "remote", LeaseID: "node-lease"}}))
	ctx := t.Context()
	surface, err := service.NativeSurface(ctx, "remote-tv", "alice")
	if err != nil {
		t.Fatal(err)
	}
	if !surface.CanControl || !surface.CanObserve || !surface.Handoff || surface.Availability != "ready" || surface.Android {
		t.Fatalf("remote surface = %+v", surface)
	}
	if !slices.Contains(surface.Actions, "key") || !slices.Contains(surface.Actions, "tap") || !slices.Contains(surface.Actions, "controller") ||
		!slices.Contains(surface.Actions, "frame") || !slices.Contains(surface.Actions, "frame-stream") {
		t.Fatalf("remote actions = %v", surface.Actions)
	}
	if got := surface.Transports[strategy.CapInput]; len(got) != 1 || got[0] != "remote" {
		t.Fatalf("remote input transports = %v", got)
	}
	claim, err := service.ClaimNativeSurface(ctx, "remote-tv", "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	if claim.ControlID == "" || claim.LeaseToken == "" {
		t.Fatalf("claim = %+v", claim)
	}
	x, y := 10, 20
	if err := service.InputDeviceTarget(ctx, "remote-tv", "alice", claim.LeaseToken, DeviceTargetInput{Kind: "tap", X: &x, Y: &y, Width: 100, Height: 200}); err != nil {
		t.Fatalf("remote tap: %v", err)
	}
	if _, err := service.ActuateNativeSurface(ctx, "remote-tv", "alice", claim.LeaseToken, DirectActuation{Key: "KEYCODE_DPAD_CENTER"}); err != nil {
		t.Fatalf("remote key: %v", err)
	}
	if _, err := service.SetNativeController(ctx, "remote-tv", "alice", claim.LeaseToken, strategy.ControllerState{Buttons: []string{"DPAD_DOWN"}}, 50*time.Millisecond); err != nil {
		t.Fatalf("remote controller hold: %v", err)
	}
	if _, err := service.SetNativeController(ctx, "remote-tv", "alice", claim.LeaseToken, strategy.ControllerState{}, 0); err != nil {
		t.Fatalf("remote controller clear: %v", err)
	}
	if err := service.ReleaseDeviceTarget(ctx, "remote-tv", "alice", claim.LeaseToken); err != nil {
		t.Fatal(err)
	}
	var flowJobs []FleetJob
	describes := 0
	for _, job := range dispatch.calls {
		if job.Verb == "device describe" {
			describes++
		}
		if job.Verb == "flow run" {
			flowJobs = append(flowJobs, job)
		}
	}
	if describes != 1 {
		t.Fatalf("device describe calls = %d, want one cached inventory read per surface TTL", describes)
	}
	if len(flowJobs) != 4 {
		t.Fatalf("flow jobs = %d, want tap, key, controller hold, controller clear; calls=%+v", len(flowJobs), dispatch.calls)
	}
	for index, job := range flowJobs {
		if job.WorkspaceOwner != "alice" || job.Actor != deviceTargetActorPrefix+"alice" || job.LeaseToken != claim.LeaseToken || job.DeviceID != "bridge-remote" {
			t.Fatalf("flow job %d = %+v", index, job)
		}
	}
	var tapFlow, keyFlow, holdFlow, clearFlow Flow
	for index, job := range flowJobs {
		var encoded string
		var deviceID string
		for arg := 0; arg+1 < len(job.Args); arg++ {
			if job.Args[arg] == "--encoded-flow" {
				encoded = job.Args[arg+1]
			}
			if job.Args[arg] == "--device" {
				deviceID = job.Args[arg+1]
			}
		}
		if deviceID != "serial-1" {
			t.Fatalf("job %d device = %q", index, deviceID)
		}
		raw, err := base64.RawURLEncoding.DecodeString(encoded)
		if err != nil {
			t.Fatal(err)
		}
		var flow Flow
		if err := json.Unmarshal(raw, &flow); err != nil {
			t.Fatal(err)
		}
		switch index {
		case 0:
			tapFlow = flow
		case 1:
			keyFlow = flow
		case 2:
			holdFlow = flow
		case 3:
			clearFlow = flow
		}
	}
	if len(tapFlow.Steps) != 1 || tapFlow.Steps[0].Kind != "tap" || tapFlow.Steps[0].Arguments["coordinate_space"] != "pixel" {
		t.Fatalf("tap flow = %+v", tapFlow)
	}
	if len(keyFlow.Steps) != 1 || keyFlow.Steps[0].Kind != "key" || keyFlow.Steps[0].Target != "KEYCODE_DPAD_CENTER" {
		t.Fatalf("key flow = %+v", keyFlow)
	}
	if len(holdFlow.Steps) != 1 || holdFlow.Steps[0].Kind != "controller" || holdFlow.Steps[0].Arguments["duration_ms"].(float64) != 50 {
		t.Fatalf("hold flow = %+v", holdFlow)
	}
	if len(clearFlow.Steps) != 1 || clearFlow.Steps[0].Kind != "controller-clear" {
		t.Fatalf("clear flow = %+v", clearFlow)
	}
}

func TestRemoteWorkspaceInputMapsFrameFailure(t *testing.T) {
	result := RunResult{RunID: "node-run", Disposition: "failed", Chapters: []Chapter{{ID: "input", Title: "tap", Disposition: "failed", FailureClass: "frame-size", Message: "recorded screen size does not match"}}}
	service, _, _ := newRemoteWorkspaceService(t, flowResultBundle(t, result))
	ctx := t.Context()
	claim, err := service.ClaimNativeSurface(ctx, "remote-tv", "alice", "")
	if err != nil {
		t.Fatal(err)
	}
	x, y := 10, 20
	err = service.InputDeviceTarget(ctx, "remote-tv", "alice", claim.LeaseToken, DeviceTargetInput{Kind: "tap", X: &x, Y: &y, Width: 100, Height: 200})
	if err == nil || !strings.Contains(err.Error(), ErrDeviceTargetFrame.Error()) {
		t.Fatalf("frame failure = %v", err)
	}
	_ = service.ReleaseDeviceTarget(ctx, "remote-tv", "alice", claim.LeaseToken)
}

func TestNodeWorkspaceInputAcceptsBridgeConfirmedLease(t *testing.T) {
	svc, _, phone := pairedPhone(t)
	ctx := t.Context()
	if len(svc.Devices(ctx)) == 0 {
		t.Fatal("node discovered no fixture device")
	}
	leases := &stubLeases{}
	if err := leases.Hold(ctx, svc.deviceReachID(localUSB), "workspace-token", "control-plane", time.Minute); err != nil {
		t.Fatal(err)
	}
	svc.SetBridgeDeviceLeases(leases)
	x, y := 1, 1
	flow, err := workspaceInputFlow(DeviceTargetInput{Kind: "tap", X: &x, Y: &y, Width: 2, Height: 2})
	if err != nil {
		t.Fatal(err)
	}
	result, err := svc.RunWithLeaseConfirmed(ctx, flow, "SERIAL1234", deviceTargetActorPrefix+"alice", "workspace-token", true)
	if err != nil {
		t.Fatalf("node workspace flow: %v", err)
	}
	if result.Disposition != "passed" {
		t.Fatalf("result = %+v", result)
	}
	if len(phone.Calls()) != 1 || phone.Calls()[0].Pointer == nil || phone.Calls()[0].Pointer.Kind != "tap" {
		t.Fatalf("device calls = %+v", phone.Calls())
	}
}

func TestRemoteAgentTurnHandoffRoutesFrameAndInputThroughBridge(t *testing.T) {
	service, dispatch, _ := newRemoteWorkspaceService(t, flowResultBundle(t, RunResult{RunID: "node-input-run", Disposition: "passed", Binding: RunBinding{DeviceID: "node-remote", Transport: "remote", LeaseID: "node-lease"}}))
	ctx := t.Context()
	target, err := service.GetDeviceTarget(ctx, "remote-tv", "alice")
	if err != nil {
		t.Fatalf("remote target state: %v", err)
	}
	if target.Availability != "ready" || !target.CanObserve || !target.CanControl || target.ScreenState != "on" || target.LockState != "unlocked" || target.Driver != "idle" {
		t.Fatalf("remote target = %+v", target)
	}
	binding := DeviceTargetRunBinding{Owner: "alice", TargetID: "remote-tv", RunID: uuid.New(), GrantReceipt: "remote-grant", ExpiresAt: time.Now().Add(time.Minute)}
	agent, err := service.ShareDeviceTarget(ctx, binding, "", target.ControlID)
	if err != nil {
		t.Fatalf("share remote target: %v", err)
	}
	if agent.Driver != "agent" || agent.AgentRunID != binding.RunID.String() || !agent.CanObserve || !agent.CanControl {
		t.Fatalf("shared remote target = %+v", agent)
	}
	attached, epoch, err := service.DeviceTargetAgentTurn(ctx, "remote-tv")
	if err != nil || attached != binding || epoch != agent.ControlID {
		t.Fatalf("agent turn = %+v/%s, %v", attached, epoch, err)
	}
	x, y := 4, 8
	if err := service.InputDeviceTargetAgent(ctx, binding, agent.ControlID, DeviceTargetInput{Kind: "tap", X: &x, Y: &y, Width: 16, Height: 32}); err != nil {
		t.Fatalf("remote agent input: %v", err)
	}
	var flowJob *FleetJob
	for index := range dispatch.calls {
		if dispatch.calls[index].Verb == "flow run" {
			flowJob = &dispatch.calls[index]
		}
	}
	if flowJob == nil || flowJob.WorkspaceOwner != "alice" || flowJob.WorkspaceActor != deviceTargetAgentActorPrefix+binding.RunID.String() {
		t.Fatalf("agent flow job = %+v", flowJob)
	}
	if !strings.Contains(strings.Join(flowJob.Args, " "), deviceTargetAgentActorPrefix+binding.RunID.String()) {
		t.Fatalf("agent flow args = %v", flowJob.Args)
	}
	human, err := service.TakeDeviceTarget(ctx, "remote-tv", "alice", agent.ControlID)
	if err != nil {
		t.Fatalf("take remote target: %v", err)
	}
	if human.Driver != "human" || human.ReturnToRunID != binding.RunID.String() || human.LeaseToken == "" {
		t.Fatalf("human takeover = %+v", human)
	}
	returned, err := service.ReturnDeviceTarget(ctx, binding, human.LeaseToken, human.ControlID)
	if err != nil {
		t.Fatalf("return remote target: %v", err)
	}
	if returned.Driver != "agent" || returned.AgentRunID != binding.RunID.String() {
		t.Fatalf("returned remote target = %+v", returned)
	}
	if err := service.ReleaseDeviceTargetAgent(ctx, binding, returned.ControlID); err != nil {
		t.Fatalf("release remote agent turn: %v", err)
	}
}
