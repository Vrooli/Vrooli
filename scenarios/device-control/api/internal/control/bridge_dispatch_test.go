package control

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/platform-go/substrate"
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

type fakeDispatchService struct {
	dispatchconnect.UnimplementedDispatchServiceHandler
	got    *dispatchv1.DispatchJobRequest
	runID  string
	dryRun bool
}

func (f *fakeDispatchService) DispatchJob(_ context.Context, req *connect.Request[dispatchv1.DispatchJobRequest]) (*connect.Response[dispatchv1.DispatchJobResponse], error) {
	f.got = req.Msg
	return connect.NewResponse(&dispatchv1.DispatchJobResponse{
		RunId: f.runID, DryRun: f.dryRun, NodeId: req.Msg.GetNodeId(),
		Scenario: req.Msg.GetScenario(), Verb: req.Msg.GetVerb(), Args: req.Msg.GetArgs(),
	}), nil
}

type fakeRunsService struct {
	runsconnect.UnimplementedRunsServiceHandler
	status   runsv1.RunStatus
	exitCode int32
	timedOut bool
	waited   bool
	events   []*sharedv1.RunEvent
}

func (f *fakeRunsService) WaitRun(_ context.Context, req *connect.Request[runsv1.WaitRunRequest]) (*connect.Response[runsv1.WaitRunResponse], error) {
	f.waited = true
	return connect.NewResponse(&runsv1.WaitRunResponse{
		Run:      &runsv1.Run{Id: req.Msg.GetId(), Status: f.status, ExitCode: f.exitCode},
		TimedOut: f.timedOut,
	}), nil
}

func (f *fakeRunsService) GetRun(_ context.Context, req *connect.Request[runsv1.GetRunRequest]) (*connect.Response[runsv1.GetRunResponse], error) {
	return connect.NewResponse(&runsv1.GetRunResponse{
		Run:    &runsv1.Run{Id: req.Msg.GetId(), Status: f.status, ExitCode: f.exitCode},
		Events: f.events,
	}), nil
}

func newFleetDispatchHarness(t *testing.T, dispatch *fakeDispatchService, runs *fakeRunsService) *lazyBridgeFleetDispatch {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle(dispatchconnect.NewDispatchServiceHandler(dispatch))
	mux.Handle(runsconnect.NewRunsServiceHandler(runs))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return &lazyBridgeFleetDispatch{
		httpClient: server.Client(),
		resolveURL: func(context.Context, string) (string, error) { return server.URL, nil },
	}
}

func TestFleetDispatchSendsTypedJobAndWaits(t *testing.T) {
	dispatch := &fakeDispatchService{runID: "run-1"}
	runs := &fakeRunsService{
		status: runsv1.RunStatus_RUN_STATUS_PASSED,
		events: []*sharedv1.RunEvent{
			{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_LOG, LogChunk: `{"device":"sim-1"}`},
			{Kind: sharedv1.RunEventKind_RUN_EVENT_KIND_ARTIFACT_REF, ArtifactRef: "artifact://frame-1"},
		},
	}
	client := newFleetDispatchHarness(t, dispatch, runs)

	run, err := client.Dispatch(context.Background(), FleetJob{
		NodeID: "mac-mini", Verb: "device screenshot", Args: []string{"sim-1"},
		DeviceID: "sim-1", LeaseToken: "lease-token",
	})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if !runs.waited {
		t.Fatal("a non-dry dispatch must block on the run")
	}
	if dispatch.got.GetScenario() != "device-control" {
		t.Fatalf("scenario = %q, want device-control", dispatch.got.GetScenario())
	}
	if dispatch.got.GetVerb() != "device-control device screenshot" || len(dispatch.got.GetArgs()) != 1 || dispatch.got.GetArgs()[0] != "sim-1" {
		t.Fatalf("job = %+v, want the qualified typed verb and args", dispatch.got)
	}
	if dispatch.got.GetDeviceId() != "sim-1" || dispatch.got.GetLeaseToken() != "lease-token" {
		t.Fatalf("device scope = %q/%q, want the device id and lease token", dispatch.got.GetDeviceId(), dispatch.got.GetLeaseToken())
	}
	if run.ID != "run-1" || run.Status != "RUN_STATUS_PASSED" || run.ExitCode != 0 {
		t.Fatalf("run = %+v, want a passed run", run)
	}
	if run.Output != `{"device":"sim-1"}` {
		t.Fatalf("output = %q, want the run's log chunk", run.Output)
	}
	if len(run.ArtifactRefs) != 1 || run.ArtifactRefs[0] != "artifact://frame-1" {
		t.Fatalf("artifact refs = %v, want [artifact://frame-1]", run.ArtifactRefs)
	}
	if run.NodeID != "mac-mini" {
		t.Fatalf("node = %q, want mac-mini", run.NodeID)
	}
}

func TestFleetDispatchDryRunDoesNotWait(t *testing.T) {
	dispatch := &fakeDispatchService{runID: "", dryRun: true}
	runs := &fakeRunsService{}
	client := newFleetDispatchHarness(t, dispatch, runs)

	run, err := client.Dispatch(context.Background(), FleetJob{NodeID: "mac-mini", Verb: "device list"})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if !run.DryRun || runs.waited {
		t.Fatalf("run = %+v, want a dry run with no wait", run)
	}
}

func TestFleetDispatchRequiresNodeAndVerb(t *testing.T) {
	client := &lazyBridgeFleetDispatch{}
	if _, err := client.Dispatch(context.Background(), FleetJob{Verb: "device list"}); err == nil {
		t.Fatal("a missing node must be refused before any call")
	}
	if _, err := client.Dispatch(context.Background(), FleetJob{NodeID: "mac-mini"}); err == nil {
		t.Fatal("a missing verb must be refused before any call")
	}
}

// A remote request with no dispatch client is refused, never run locally.
func TestDispatchDeviceVerbRefusesWithoutClient(t *testing.T) {
	if _, err := (&Service{}).DispatchDeviceVerb(context.Background(), FleetJob{NodeID: "n", Verb: "v"}); err != ErrFleetDispatchUnavailable {
		t.Fatalf("err = %v, want %v", err, ErrFleetDispatchUnavailable)
	}
}

// DeviceHostNode resolves the node a device is reachable through, and refuses a
// purely local device so a remote verb is never dispatched on its behalf.
func TestDeviceHostNodeResolvesAttachedDevice(t *testing.T) {
	store := devicedomain.NewStore()
	store.UpsertIdentity(devicedomain.Record{ID: "phone-1", Kind: "physical", HostNodeID: "mac-mini", Serial: "s"})
	store.UpsertIdentity(devicedomain.Record{ID: "local-1", Kind: "physical", Serial: "t"})
	service := &Service{devices: store}

	if node, ok := service.DeviceHostNode("phone-1"); !ok || node != "mac-mini" {
		t.Fatalf("host node = %q/%v, want mac-mini", node, ok)
	}
	if _, ok := service.DeviceHostNode("local-1"); ok {
		t.Fatal("a local device has no remote host node")
	}
	if _, ok := service.DeviceHostNode("unknown"); ok {
		t.Fatal("an unknown device has no remote host node")
	}
}

type stubDispatch struct {
	runs map[string]FleetRun
}

func (s stubDispatch) Dispatch(_ context.Context, job FleetJob) (FleetRun, error) {
	run, ok := s.runs[job.NodeID]
	if !ok {
		return FleetRun{}, fmt.Errorf("no run for node %q", job.NodeID)
	}
	return run, nil
}

// FleetDevices aggregates the local host directly and each fleet node through
// the dispatch lane, reporting a node that cannot be read rather than dropping
// it.
func TestFleetDevicesAggregatesLocalAndFleet(t *testing.T) {
	t.Setenv("DEVICE_CONTROL_PLACEMENT_NODES", "")
	service := &Service{
		devices: devicedomain.NewStore(),
		fleet: fakeFleet{nodes: []substrate.Node{
			{ID: "mac-mini", OS: substrate.MacOS, Kind: substrate.FleetNode, Present: []substrate.SubstrateKind{substrate.Native, substrate.MacOSHost}, Reachable: true},
			{ID: "offline", OS: substrate.Linux, Kind: substrate.FleetNode, Present: []substrate.SubstrateKind{substrate.Native}, Reachable: true},
		}},
		dispatch: stubDispatch{runs: map[string]FleetRun{
			"mac-mini": {ID: "run-1", NodeID: "mac-mini", Status: "RUN_STATUS_PASSED", Output: `{"devices":[]}`},
		}},
	}
	entries := service.FleetDevices(context.Background())
	if len(entries) != 3 {
		t.Fatalf("entries = %d, want 3 (local + 2 nodes)", len(entries))
	}
	byID := make(map[string]FleetNodeDevices, len(entries))
	for _, entry := range entries {
		byID[entry.NodeID] = entry
	}
	if byID["local"].Status != "ok" {
		t.Fatalf("local status = %q, want ok", byID["local"].Status)
	}
	if byID["mac-mini"].Output != `{"devices":[]}` || byID["mac-mini"].Status != "RUN_STATUS_PASSED" {
		t.Fatalf("mac-mini = %+v, want the node's device list", byID["mac-mini"])
	}
	if byID["offline"].Status != "unavailable" || byID["offline"].Error == "" {
		t.Fatalf("offline = %+v, want an unavailable entry with a reason", byID["offline"])
	}
}

type stubLeases struct {
	held     []string
	released []string
	err      error
}

func (s *stubLeases) Hold(_ context.Context, deviceID, token, actor string, _ time.Duration) error {
	if s.err != nil {
		return s.err
	}
	s.held = append(s.held, deviceID+":"+token)
	return nil
}

func (s *stubLeases) Release(_ context.Context, deviceID, token string) error {
	s.released = append(s.released, deviceID+":"+token)
	return nil
}

func (s *stubLeases) Held(_ context.Context, deviceID, token string) (bool, time.Time, error) {
	if s.err != nil {
		return false, time.Time{}, s.err
	}
	for _, held := range s.held {
		if held == deviceID+":"+token {
			return true, time.Now().Add(time.Minute), nil
		}
	}
	return false, time.Time{}, nil
}

// The node authorizes a dispatched actuation by asking Bridge, not by trusting
// the presented token (D-034): only a token Bridge confirms is held returns true.
func TestRoutedLeaseHeldConsultsBridge(t *testing.T) {
	leases := &stubLeases{}
	svc := &Service{leases: leases}
	if svc.routedLeaseHeld(context.Background(), "dev", "token") {
		t.Fatal("nothing is held before a hold")
	}
	if svc.routedLeaseHeld(context.Background(), "dev", "") {
		t.Fatal("an empty token is never held")
	}
	if err := leases.Hold(context.Background(), "dev", "token", "owner", time.Minute); err != nil {
		t.Fatalf("hold: %v", err)
	}
	if !svc.routedLeaseHeld(context.Background(), "dev", "token") {
		t.Fatal("a Bridge-held token must verify")
	}
	if svc.routedLeaseHeld(context.Background(), "dev", "other") {
		t.Fatal("a wrong token must not verify")
	}
}

// A device-scoped remote verb registers the reach record Bridge checks the
// dispatch against, keyed by the device's cross-node identity, then releases it
// once the dispatch returns.
func TestDispatchDeviceVerbRegistersAndReleasesReach(t *testing.T) {
	service := New(strategyregistry.New(fakes.New("phone-1", strategy.StatusAvailable, strategy.CapInput)))
	service.SetFleetDispatch(stubDispatch{runs: map[string]FleetRun{"mac-mini": {ID: "run-1", NodeID: "mac-mini"}}})
	leases := &stubLeases{}
	service.SetBridgeDeviceLeases(leases)

	lease, err := service.Acquire("phone-1", "owner", time.Minute)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	if _, err := service.DispatchDeviceVerb(context.Background(), FleetJob{
		NodeID: "mac-mini", Verb: "device state", Args: []string{"phone-1"},
		DeviceID: "phone-1", LeaseToken: lease.LeaseToken, Actor: "owner",
	}); err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if len(leases.held) != 1 || leases.held[0] != "phone-1:"+lease.LeaseToken {
		t.Fatalf("held = %v, want the device reach record", leases.held)
	}
	if len(leases.released) != 1 || leases.released[0] != leases.held[0] {
		t.Fatalf("released = %v, want the reach record released after dispatch", leases.released)
	}
}

// A device-scoped remote verb with no reach registrar is refused: it can never
// be authorized, so it must not be dispatched.
func TestDispatchDeviceVerbRefusesDeviceScopeWithoutRegistrar(t *testing.T) {
	service := New(strategyregistry.New(fakes.New("phone-1", strategy.StatusAvailable, strategy.CapInput)))
	service.SetFleetDispatch(stubDispatch{runs: map[string]FleetRun{"mac-mini": {ID: "run-1"}}})
	_, err := service.DispatchDeviceVerb(context.Background(), FleetJob{
		NodeID: "mac-mini", Verb: "device state", DeviceID: "phone-1", LeaseToken: "t",
	})
	if err == nil {
		t.Fatal("a device-scoped remote verb without a reach registrar must be refused")
	}
}
