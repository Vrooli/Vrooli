package watch

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/platform-go/managedservice"
	watchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/watch"
	watchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/watch/watch_v1connect"
	companionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion"
	companionconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion/companionv1connect"
	grantv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/credentialgrant"
	grantconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/credentialgrant/credentialgrant_v1connect"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
	registryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry/registry_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/shared"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// fakeBridge serves the calls the watcher needs, for the owner only.
type fakeBridge struct {
	registryconnect.UnimplementedNodeRegistryServiceHandler
	companionconnect.UnimplementedCompanionServiceHandler
	grantconnect.UnimplementedCredentialGrantServiceHandler
	watchconnect.UnimplementedWatchKeeperServiceHandler

	nodes     []*registryv1.Node
	state     companionv1.CompanionState
	installed []*companionv1.InstallRequest
	made      []*grantv1.CreateGrantRequest
	again     []*grantv1.RotateAddressRequest
	grants    []*grantv1.CredentialGrant
	lists     []*watchv1.WatchList
}

func (f *fakeBridge) ListNodes(context.Context, *connect.Request[registryv1.ListNodesRequest]) (*connect.Response[registryv1.ListNodesResponse], error) {
	return connect.NewResponse(&registryv1.ListNodesResponse{Nodes: f.nodes}), nil
}

func (f *fakeBridge) operation() (*connect.Response[companionv1.CompanionOperation], error) {
	return connect.NewResponse(&companionv1.CompanionOperation{State: f.state, ReasonCode: "service_not_started", Recovery: "look at its log"}), nil
}

func (f *fakeBridge) Install(_ context.Context, r *connect.Request[companionv1.InstallRequest]) (*connect.Response[companionv1.CompanionOperation], error) {
	f.installed = append(f.installed, r.Msg)
	return f.operation()
}

func (f *fakeBridge) Inspect(_ context.Context, r *connect.Request[companionv1.InspectRequest]) (*connect.Response[companionv1.CompanionOperation], error) {
	if r.Msg.GetServiceId() != managedservice.ComputeWatcher {
		return nil, errors.New("asked about another program")
	}
	return f.operation()
}

func (f *fakeBridge) ListGrants(context.Context, *connect.Request[grantv1.ListGrantsRequest]) (*connect.Response[grantv1.ListGrantsResponse], error) {
	return connect.NewResponse(&grantv1.ListGrantsResponse{Grants: f.grants}), nil
}

func (f *fakeBridge) CreateGrant(_ context.Context, r *connect.Request[grantv1.CreateGrantRequest]) (*connect.Response[grantv1.CredentialGrant], error) {
	f.made = append(f.made, r.Msg)
	one := &grantv1.CredentialGrant{Id: "grant-1", NodeId: r.Msg.GetNodeId(), LogicalId: r.Msg.GetLogicalId(), Field: r.Msg.GetField()}
	f.grants = append(f.grants, one)
	return connect.NewResponse(one), nil
}

func (f *fakeBridge) RotateAddress(_ context.Context, r *connect.Request[grantv1.RotateAddressRequest]) (*connect.Response[grantv1.RotationResponse], error) {
	f.again = append(f.again, r.Msg)
	return connect.NewResponse(&grantv1.RotationResponse{}), nil
}

func (f *fakeBridge) RevokeGrant(_ context.Context, r *connect.Request[grantv1.RevokeGrantRequest]) (*connect.Response[grantv1.CredentialGrant], error) {
	for _, grant := range f.grants {
		if grant.GetId() == r.Msg.GetId() {
			grant.RevokedAt = timestamppb.Now()
		}
	}
	return nil, connect.NewError(connect.CodeUnavailable, errors.New("the answer was lost"))
}

func (f *fakeBridge) Exchange(_ context.Context, r *connect.Request[watchv1.WatchList]) (*connect.Response[watchv1.WatchReport], error) {
	f.lists = append(f.lists, r.Msg)
	return connect.NewResponse(&watchv1.WatchReport{ConfirmedVersion: r.Msg.GetVersion()}), nil
}

func (f *fakeBridge) serve(t *testing.T) (Bridge, *httptest.Server) {
	mux := http.NewServeMux()
	mux.Handle(registryconnect.NewNodeRegistryServiceHandler(f))
	mux.Handle(companionconnect.NewCompanionServiceHandler(f))
	mux.Handle(grantconnect.NewCredentialGrantServiceHandler(f))
	path, exchange := watchconnect.NewWatchKeeperServiceHandler(f)
	mux.Handle("/api/v1/targets/attic/scenarios/compute-manager"+path, http.StripPrefix("/api/v1/targets/attic/scenarios/compute-manager", exchange))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "LocalSession owner" {
			http.Error(w, "owner only", http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	return Bridge{Client: nodereach.New(nodereach.Config{BridgeURL: server.URL, TokenProvider: func(context.Context) (string, error) { return "LocalSession owner", nil }})}, server
}

func node(id string, seen ...*sharedv1.CapabilityObservation) *registryv1.Node {
	return &registryv1.Node{Id: id, Name: id, Os: "darwin", Arch: "x86_64", BinaryArch: "amd64", Kind: registryv1.NodeKind_NODE_KIND_AGENT, Online: true, CapabilityInventory: seen}
}

func hosting(state sharedv1.CapabilityObservationState, detail string) *sharedv1.CapabilityObservation {
	return &sharedv1.CapabilityObservation{Capability: managedservice.CapabilityID, Id: managedservice.ComputeWatcher, State: state, Detail: detail}
}

func TestBridgeSaysWhichComputersCouldKeepWatch(t *testing.T) {
	gone := node("sold", hosting(sharedv1.CapabilityObservationState_CAPABILITY_OBSERVATION_STATE_READY, ""))
	gone.RevokedAt = timestamppb.Now()
	home := node("home")
	home.Kind = registryv1.NodeKind_NODE_KIND_CONTROL_PLANE
	f := &fakeBridge{nodes: []*registryv1.Node{
		node("attic", hosting(sharedv1.CapabilityObservationState_CAPABILITY_OBSERVATION_STATE_READY, "")),
		node("shed", hosting(sharedv1.CapabilityObservationState_CAPABILITY_OBSERVATION_STATE_READY, managedservice.WillStartWithoutSignIn)),
		node("old"),
		node("laptop", hosting(sharedv1.CapabilityObservationState_CAPABILITY_OBSERVATION_STATE_MISSING, string(managedservice.StoreNeedsAPerson))),
		gone, home,
	}}
	b, _ := f.serve(t)
	found, err := b.Computers(ctx)
	require.NoError(t, err)
	refusals := map[string]string{}
	for _, c := range found {
		refusals[c.Node] = c.Refusal
		require.Equal(t, c.Node == "shed", c.WillStartWithoutSignIn)
		require.Equal(t, c.Node == "home", c.This)
		require.Equal(t, "amd64", c.Arch, "the kind of program it runs, not the kind of chip")
	}
	delete(refusals, "home")
	require.Equal(t, map[string]string{"attic": "", "shed": "", "old": "needs_update", "laptop": "store_needs_a_person"}, refusals)
}

func TestBridgeInstallsTheWatcherAndSaysWhatWentWrong(t *testing.T) {
	f := &fakeBridge{state: companionv1.CompanionState_COMPANION_STATE_INSTALLING}
	b, _ := f.serve(t)
	require.NoError(t, b.Install(ctx, "attic", Program{Path: "/cache/watcher"}))
	require.Len(t, f.installed, 1)
	require.Equal(t, managedservice.ComputeWatcher, f.installed[0].GetServiceId())
	require.Equal(t, "attic", f.installed[0].GetNodeId())
	require.Equal(t, "/cache/watcher", f.installed[0].GetArtifactSourceRef())
	for state, want := range map[companionv1.CompanionState]Condition{
		companionv1.CompanionState_COMPANION_STATE_READY:  {},
		companionv1.CompanionState_COMPANION_STATE_ABSENT: {Gone: true},
		companionv1.CompanionState_COMPANION_STATE_FAILED: {Failed: true, Reason: "The watcher was copied there but doesn't run. Restart that computer, or choose another", Detail: "service_not_started: look at its log"},
	} {
		f.state = state
		got, err := b.Condition(ctx, "attic")
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
	f.state = companionv1.CompanionState_COMPANION_STATE_FAILED
	require.ErrorContains(t, b.Install(ctx, "attic", Program{Path: "/cache/watcher"}), "doesn't run")
}

func TestBridgeKeepsAKeyThereUntilItIsTakenBack(t *testing.T) {
	f := &fakeBridge{}
	b, _ := f.serve(t)
	grant, err := b.Lend(ctx, "attic", "vrooli/compute-manager", "digitalocean-watch-token")
	require.NoError(t, err)
	require.Len(t, f.made, 1)
	require.Equal(t, "durable", f.made[0].GetRetention(), "a key for one job is gone after a restart")

	same, err := b.Lend(ctx, "attic", "vrooli/compute-manager", "digitalocean-watch-token")
	require.NoError(t, err)
	require.Equal(t, grant, same)
	require.Len(t, f.made, 1)
	require.Len(t, f.again, 1, "asking again delivers the value again")

	require.NoError(t, b.TakeBack(ctx, grant), "it was taken back, although the answer was lost")
}

func TestBridgeCarriesTheListToThatComputer(t *testing.T) {
	f := &fakeBridge{}
	b, _ := f.serve(t)
	report, err := b.Exchange(ctx, "attic", &watchv1.WatchList{SenderId: "home", Version: 7})
	require.NoError(t, err)
	require.EqualValues(t, 7, report.GetConfirmedVersion())
	require.Len(t, f.lists, 1)
}

// Without Bridge nothing is known, and that must not look like an empty list
// of computers, a removed watcher or a returned key.
func TestBridgeNotAnsweringIsAlwaysAnError(t *testing.T) {
	b, server := (&fakeBridge{}).serve(t)
	server.Close()
	short, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	_, computers := b.Computers(short)
	_, condition := b.Condition(short, "attic")
	_, lend := b.Lend(short, "attic", "vrooli/compute-manager", "digitalocean-watch-token")
	_, exchange := b.Exchange(short, "attic", &watchv1.WatchList{})
	for what, err := range map[string]error{
		"computers": computers, "condition": condition, "lend": lend, "exchange": exchange,
		"install": b.Install(short, "attic", Program{}), "remove": b.Remove(short, "attic"), "take back": b.TakeBack(short, "grant-1"),
	} {
		require.Error(t, err, what)
	}
}
