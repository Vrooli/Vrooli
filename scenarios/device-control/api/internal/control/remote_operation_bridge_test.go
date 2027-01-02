package control

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	artifactsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts"
	artifactsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts/artifacts_v1connect"
	dispatchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/dispatch"
	dispatchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/dispatch/dispatch_v1connect"
	runsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/runs"
	runsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/runs/runs_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"
	devicedomain "github.com/vrooli/vrooli/scenarios/device-control/api/internal/devices"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

// wireDispatchService implements the dispatch, run and artifact RPCs one fake
// Bridge server answers, so the real Connect clients and the real lease/reach
// protocol are exercised end to end.
type wireDispatchService struct {
	dispatchconnect.UnimplementedDispatchServiceHandler
	got        *dispatchv1.DispatchJobRequest
	leaseHeld  []*dispatchv1.HoldDeviceLeaseRequest
	leaseDrop  []*dispatchv1.ReleaseDeviceLeaseRequest
	runID      string
	dryRun     bool
	events     []*sharedv1.RunEvent
	status     runsv1.RunStatus
	artifact   []byte
	mediaType  string
	waitCalled bool
}

func (f *wireDispatchService) DispatchJob(_ context.Context, req *connect.Request[dispatchv1.DispatchJobRequest]) (*connect.Response[dispatchv1.DispatchJobResponse], error) {
	f.got = req.Msg
	return connect.NewResponse(&dispatchv1.DispatchJobResponse{
		RunId: f.runID, DryRun: f.dryRun, NodeId: req.Msg.GetNodeId(),
		Scenario: req.Msg.GetScenario(), Verb: req.Msg.GetVerb(), Args: req.Msg.GetArgs(),
	}), nil
}

func (f *wireDispatchService) HoldDeviceLease(_ context.Context, req *connect.Request[dispatchv1.HoldDeviceLeaseRequest]) (*connect.Response[dispatchv1.DeviceLeaseResponse], error) {
	f.leaseHeld = append(f.leaseHeld, req.Msg)
	return connect.NewResponse(&dispatchv1.DeviceLeaseResponse{DeviceId: req.Msg.GetDeviceId(), Held: true}), nil
}

func (f *wireDispatchService) ReleaseDeviceLease(_ context.Context, req *connect.Request[dispatchv1.ReleaseDeviceLeaseRequest]) (*connect.Response[dispatchv1.DeviceLeaseResponse], error) {
	f.leaseDrop = append(f.leaseDrop, req.Msg)
	return connect.NewResponse(&dispatchv1.DeviceLeaseResponse{DeviceId: req.Msg.GetDeviceId()}), nil
}

type wireRunsService struct {
	runsconnect.UnimplementedRunsServiceHandler
	f *wireDispatchService
}

func (r wireRunsService) WaitRun(_ context.Context, req *connect.Request[runsv1.WaitRunRequest]) (*connect.Response[runsv1.WaitRunResponse], error) {
	r.f.waitCalled = true
	return connect.NewResponse(&runsv1.WaitRunResponse{
		Run:      &runsv1.Run{Id: req.Msg.GetId(), Status: r.f.status, ExitCode: 0},
		TimedOut: false,
	}), nil
}

func (r wireRunsService) GetRun(_ context.Context, req *connect.Request[runsv1.GetRunRequest]) (*connect.Response[runsv1.GetRunResponse], error) {
	return connect.NewResponse(&runsv1.GetRunResponse{
		Run:    &runsv1.Run{Id: req.Msg.GetId(), Status: r.f.status, ExitCode: 0},
		Events: r.f.events,
	}), nil
}

type wireArtifactsService struct {
	artifactsconnect.UnimplementedArtifactsServiceHandler
	got     *artifactsv1.GetRunArtifactRequest
	art     []byte
	media   string
	runID   string
	name    string
	refOrig string
}

func (f *wireArtifactsService) GetRunArtifact(_ context.Context, req *connect.Request[artifactsv1.GetRunArtifactRequest]) (*connect.Response[artifactsv1.GetRunArtifactResponse], error) {
	f.got = req.Msg
	return connect.NewResponse(&artifactsv1.GetRunArtifactResponse{
		RunId: req.Msg.GetRunId(), Name: req.Msg.GetName(), MediaType: f.media,
		Data: f.art, ArtifactRef: "bridge://run/" + req.Msg.GetRunId() + "/" + req.Msg.GetName(),
	}), nil
}

// newRemoteOperationHarness stands up a fake Bridge that answers the real
// dispatch, run, lease and artifact RPCs, and returns the real Connect clients
// pointed at it.
func newRemoteOperationHarness(t *testing.T, artifact []byte, mediaType string) (*lazyBridgeFleetDispatch, *lazyBridgeArtifacts, *lazyBridgeDeviceLeases, *wireDispatchService) {
	t.Helper()
	state := &wireDispatchService{
		runID: "run-1", status: runsv1.RunStatus_RUN_STATUS_PASSED, artifact: artifact, mediaType: mediaType,
		events: []*sharedv1.RunEvent{{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_ARTIFACT_REF, ArtifactRef: "bridge://run/run-1/frame"}},
	}
	mux := http.NewServeMux()
	mux.Handle(dispatchconnect.NewDispatchServiceHandler(state))
	mux.Handle(runsconnect.NewRunsServiceHandler(wireRunsService{f: state}))
	mux.Handle(artifactsconnect.NewArtifactsServiceHandler(&wireArtifactsService{art: artifact, media: mediaType}))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	resolve := func(context.Context, string) (string, error) { return server.URL, nil }
	client := server.Client()
	return &lazyBridgeFleetDispatch{httpClient: client, resolveURL: resolve},
		&lazyBridgeArtifacts{httpClient: client, resolveURL: resolve},
		&lazyBridgeDeviceLeases{httpClient: client, resolveURL: resolve},
		state
}

// RemoteScreenshot drives the whole remote lane through the real Connect clients
// against a fake Bridge: the state read routes, the reach record is held and
// released, the typed verb is dispatched, and the produced artifact's bytes are
// fetched back.
func TestRemoteScreenshotOverBridgeWire(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\nfake-frame")
	dispatch, artifacts, leases, state := newRemoteOperationHarness(t, png, "image/png")

	service := New(strategyregistry.New(fakes.New("phone-1", strategy.StatusAvailable, strategy.CapInput)))
	service.devices.UpsertIdentity(devicedomain.Record{ID: "phone-1", Kind: "desktop", HostNodeID: "mac-mini", Serial: "serial-1"})
	service.SetFleetDispatch(dispatch)
	service.SetBridgeArtifacts(artifacts)
	service.SetBridgeDeviceLeases(leases)

	lease, err := service.Acquire("phone-1", "owner", time.Minute)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	got, err := service.RemoteScreenshot(context.Background(), "phone-1", "owner", lease.LeaseToken, RemoteCaptureOptions{Wake: true})
	if err != nil {
		t.Fatalf("remote screenshot over the wire: %v", err)
	}
	if string(got.Data) != string(png) {
		t.Fatalf("artifact = %q, want the node's bytes", got.Data)
	}
	if state.got == nil || state.got.GetVerb() != "device-control device screenshot" || state.got.GetNodeId() != "mac-mini" {
		t.Fatalf("dispatched job = %+v, want the qualified screenshot verb on mac-mini", state.got)
	}
	if len(state.got.GetArgs()) != 1 || state.got.GetArgs()[0] != "serial-1" {
		t.Fatalf("job args = %v, want the serial identity", state.got.GetArgs())
	}
	if !state.waitCalled {
		t.Fatal("the dispatch must block on the durable run")
	}
	if len(state.leaseHeld) != 1 || state.leaseHeld[0].GetDeviceId() != "phone-1" || state.leaseHeld[0].GetLeaseToken() != lease.LeaseToken {
		t.Fatalf("reach record = %+v, want the held lease registered with Bridge", state.leaseHeld)
	}
	if len(state.leaseDrop) != 1 {
		t.Fatalf("reach record releases = %d, want the record released after dispatch", len(state.leaseDrop))
	}
}

// RemoteDeviceState decodes the node's JSON state over the real dispatch client.
func TestRemoteDeviceStateOverBridgeWire(t *testing.T) {
	dispatch, artifacts, leases, state := newRemoteOperationHarness(t, nil, "")
	state.events = []*sharedv1.RunEvent{{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_LOG, LogChunk: `{"screen_state":"on","lock_state":"unlocked"}`}}

	service := New(strategyregistry.New(fakes.New("phone-1", strategy.StatusAvailable, strategy.CapInput)))
	service.devices.UpsertIdentity(devicedomain.Record{ID: "phone-1", Kind: "desktop", HostNodeID: "mac-mini", Serial: "serial-1"})
	service.SetFleetDispatch(dispatch)
	service.SetBridgeArtifacts(artifacts)
	service.SetBridgeDeviceLeases(leases)

	lease, err := service.Acquire("phone-1", "owner", time.Minute)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	got, err := service.RemoteDeviceState(context.Background(), "phone-1", "owner", lease.LeaseToken)
	if err != nil {
		t.Fatalf("remote device state over the wire: %v", err)
	}
	if got.ScreenState != "on" || got.LockState != "unlocked" {
		t.Fatalf("state = %+v, want the node's decoded JSON state", got)
	}
	if state.got == nil || state.got.GetVerb() != "device-control device state" {
		t.Fatalf("dispatched job = %+v, want the qualified state verb", state.got)
	}
}
