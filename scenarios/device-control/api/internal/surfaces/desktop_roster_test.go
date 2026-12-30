package surfaces

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	companionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion"
	companionconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion/companionv1connect"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
	registryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry/registry_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

type rosterRoundTrip func(*http.Request) (*http.Response, error)

func (f rosterRoundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

type rosterBridgeNodes struct {
	registryconnect.UnimplementedNodeRegistryServiceHandler
	mu    sync.Mutex
	nodes []*registryv1.Node
	lists int
	err   error
}

func (f *rosterBridgeNodes) set(nodes ...*registryv1.Node) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nodes, f.err = nodes, nil
}

func (f *rosterBridgeNodes) fail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func (f *rosterBridgeNodes) resetLists() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lists = 0
}

func (f *rosterBridgeNodes) listCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lists
}

func (f *rosterBridgeNodes) ListNodes(context.Context, *connect.Request[registryv1.ListNodesRequest]) (*connect.Response[registryv1.ListNodesResponse], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lists++
	if f.err != nil {
		return nil, f.err
	}
	out := make([]*registryv1.Node, len(f.nodes))
	copy(out, f.nodes)
	return connect.NewResponse(&registryv1.ListNodesResponse{Nodes: out}), nil
}

type rosterCompanionState struct {
	state    companionv1.CompanionState
	reason   string
	recovery string
	err      error
}

type rosterBridgeCompanions struct {
	companionconnect.UnimplementedCompanionServiceHandler
	mu     sync.Mutex
	states map[string]rosterCompanionState
	calls  map[string]int
}

func (f *rosterBridgeCompanions) set(nodeID string, state rosterCompanionState) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.states == nil {
		f.states = map[string]rosterCompanionState{}
	}
	f.states[nodeID] = state
}

func (f *rosterBridgeCompanions) count(nodeID string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[nodeID]
}

func (f *rosterBridgeCompanions) Inspect(_ context.Context, req *connect.Request[companionv1.InspectRequest]) (*connect.Response[companionv1.CompanionOperation], error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.calls == nil {
		f.calls = map[string]int{}
	}
	f.calls[req.Msg.GetNodeId()]++
	state, ok := f.states[req.Msg.GetNodeId()]
	if !ok {
		return connect.NewResponse(&companionv1.CompanionOperation{NodeId: req.Msg.GetNodeId(), State: companionv1.CompanionState_COMPANION_STATE_ABSENT}), nil
	}
	if state.err != nil {
		return nil, state.err
	}
	return connect.NewResponse(&companionv1.CompanionOperation{
		OperationId: "companion-secret-operation", NodeId: req.Msg.GetNodeId(),
		Version: "secret-companion-version", ServiceId: "secret-service",
		State: state.state, ReasonCode: state.reason, Recovery: state.recovery,
	}), nil
}

func rosterBridgeNode(id, name, osName string, kind registryv1.NodeKind, online, fresh bool, status registryv1.NodeStatus) *registryv1.Node {
	node := &registryv1.Node{Id: id, Name: name, Os: osName, Kind: kind, Online: online, HeartbeatFresh: fresh, Status: status}
	if fresh {
		node.LastSeenAt = timestamppb.New(time.Now().UTC())
	}
	return node
}

type desktopRosterFixture struct {
	handler    http.Handler
	nodes      *rosterBridgeNodes
	companions *rosterBridgeCompanions
	native     *control.Service
}

func newDesktopRosterFixture(t *testing.T) *desktopRosterFixture {
	t.Helper()
	registry := &rosterBridgeNodes{}
	companions := &rosterBridgeCompanions{}
	bridge := http.NewServeMux()
	registryPath, registryHandler := registryconnect.NewNodeRegistryServiceHandler(registry)
	bridge.Handle(registryPath, registryHandler)
	companionPath, companionHandler := companionconnect.NewCompanionServiceHandler(companions)
	bridge.Handle(companionPath, companionHandler)
	tokenPath := filepath.Join(t.TempDir(), "bridge-owner-token")
	require.NoError(t, os.WriteFile(tokenPath, []byte("fixture-owner-token"), 0o600))
	client := &http.Client{Timeout: 30 * time.Second, Transport: rosterRoundTrip(func(req *http.Request) (*http.Response, error) {
		if req.Header.Get("Authorization") == "" {
			return &http.Response{StatusCode: http.StatusUnauthorized, Header: make(http.Header), Body: http.NoBody}, nil
		}
		recorder := httptest.NewRecorder()
		bridge.ServeHTTP(recorder, req)
		return recorder.Result(), nil
	})}
	reader := control.NewBridgeNodeReader(client, func(context.Context, string) (string, error) {
		return "http://bridge.fixture", nil
	}, control.BridgeCredentialConfig{OwnerTokenFile: tokenPath})
	native, err := control.NewWithDBAndAttachedAndFleet(strategyregistry.New(), nil, nil, reader)
	require.NoError(t, err)
	native.SetHostNodeID("control-host")
	router := mux.NewRouter()
	(&service{native: native}).module().Mount(router)
	return &desktopRosterFixture{handler: operator.Open(router), nodes: registry, companions: companions, native: native}
}

func (f *desktopRosterFixture) computers(t *testing.T, change func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, Path+"/desktop/computers", nil)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	if change != nil {
		change(req)
	}
	recorder := httptest.NewRecorder()
	f.handler.ServeHTTP(recorder, req)
	return recorder
}

func (f *desktopRosterFixture) roster(t *testing.T) ([]linkedComputer, bool, string) {
	t.Helper()
	response := f.computers(t, nil)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var body struct {
		Computers   []linkedComputer `json:"computers"`
		Origin      string           `json:"origin"`
		Unavailable bool             `json:"unavailable"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.NotNil(t, body.Computers, "computers stays an array when empty")
	require.NotContains(t, response.Body.String(), "secret-")
	return body.Computers, body.Unavailable, response.Body.String()
}

func TestDesktopRosterProductionHandlerLifecycleAndDenials(t *testing.T) {
	fixture := newDesktopRosterFixture(t)
	controlPlane := rosterBridgeNode("control-host", "Control host", "linux", registryv1.NodeKind_NODE_KIND_CONTROL_PLANE, true, true, registryv1.NodeStatus_NODE_STATUS_ONLINE)
	fixture.nodes.set(controlPlane)

	fixture.nodes.resetLists()
	computers, unavailable, raw := fixture.roster(t)
	require.False(t, unavailable)
	require.Empty(t, computers)
	require.Contains(t, raw, `"computers":[]`)
	require.Equal(t, 1, fixture.nodes.listCount(), "one authoritative Bridge list per roster read")

	// Late enrollment: the Windows laptop joins after startup.
	windows := rosterBridgeNode("win-laptop", "Windows laptop", "windows", registryv1.NodeKind_NODE_KIND_AGENT, true, true, registryv1.NodeStatus_NODE_STATUS_ONLINE)
	fixture.nodes.set(controlPlane, windows)
	fixture.companions.set("win-laptop", rosterCompanionState{
		state: companionv1.CompanionState_COMPANION_STATE_ABSENT, reason: "artifact_not_installed", recovery: "deliver_verified_companion_artifact",
	})
	fixture.nodes.resetLists()
	computers, _, raw = fixture.roster(t)
	require.Equal(t, 1, fixture.nodes.listCount(), "late enrollment is one fresh Bridge list")
	require.Len(t, computers, 1)
	computer := computers[0]
	require.Equal(t, "win-laptop", computer.ID)
	require.True(t, computer.Online, "online stays Bridge reachability")
	require.Equal(t, "setup_needed", computer.Readiness)
	require.False(t, computer.Screen.Available)
	require.Equal(t, "setup_needed", computer.Screen.State)
	require.Equal(t, "artifact_not_installed", computer.Screen.Reason)
	require.Equal(t, "deliver_verified_companion_artifact", computer.Screen.Recovery)
	require.False(t, computer.CanView)
	require.False(t, computer.CanControl)
	require.Equal(t, "artifact_not_installed", computer.Reason)
	require.NotEmpty(t, computer.LastSeenAt)
	require.NotContains(t, raw, "companion-secret")
	require.Empty(t, fixture.native.ListLiveSessions(), "read-only discovery creates no session")

	// Companion present and ready: eligible for view and control, no session.
	fixture.companions.set("win-laptop", rosterCompanionState{state: companionv1.CompanionState_COMPANION_STATE_READY})
	computers, _, _ = fixture.roster(t)
	require.Len(t, computers, 1)
	require.Equal(t, "ready", computers[0].Readiness)
	require.True(t, computers[0].Screen.Available)
	require.True(t, computers[0].CanView)
	require.True(t, computers[0].CanControl)
	require.Empty(t, computers[0].Reason)
	require.Empty(t, fixture.native.ListLiveSessions())

	// Permission changes: look-only withholds control; a desktop permission
	// failure is setup-needed with no screen.
	windows.OwnLimit = "look-only"
	computers, _, _ = fixture.roster(t)
	require.Len(t, computers, 1)
	require.Equal(t, "ready", computers[0].Readiness)
	require.True(t, computers[0].CanView)
	require.False(t, computers[0].CanControl)
	require.Equal(t, "look_only", computers[0].Reason)

	windows.OwnLimit = ""
	fixture.companions.set("win-laptop", rosterCompanionState{
		state: companionv1.CompanionState_COMPANION_STATE_DEGRADED, reason: "screen_recording_permission_required", recovery: "allow_screen_recording_for_the_companion",
	})
	computers, _, _ = fixture.roster(t)
	require.Len(t, computers, 1)
	require.Equal(t, "setup_needed", computers[0].Readiness)
	require.False(t, computers[0].Screen.Available)
	require.False(t, computers[0].CanView)
	require.False(t, computers[0].CanControl)
	require.Equal(t, "screen_recording_permission_required", computers[0].Reason)

	// Offline: listed truthfully, never connectable, never companion-probed.
	windows = rosterBridgeNode("win-laptop", "Windows laptop", "windows", registryv1.NodeKind_NODE_KIND_AGENT, false, true, registryv1.NodeStatus_NODE_STATUS_OFFLINE)
	fixture.nodes.set(controlPlane, windows)
	inspects := fixture.companions.count("win-laptop")
	computers, _, _ = fixture.roster(t)
	require.Len(t, computers, 1)
	require.False(t, computers[0].Online)
	require.Equal(t, "offline", computers[0].Readiness)
	require.False(t, computers[0].Screen.Available)
	require.False(t, computers[0].CanView)
	require.False(t, computers[0].CanControl)
	require.Equal(t, inspects, fixture.companions.count("win-laptop"))

	// Expired/stale heartbeat: listed truthfully, never connectable.
	windows = rosterBridgeNode("win-laptop", "Windows laptop", "windows", registryv1.NodeKind_NODE_KIND_AGENT, false, false, registryv1.NodeStatus_NODE_STATUS_OFFLINE)
	windows.LastSeenAt = timestamppb.New(time.Now().Add(-2 * time.Hour))
	fixture.nodes.set(controlPlane, windows)
	computers, _, _ = fixture.roster(t)
	require.Len(t, computers, 1)
	require.Equal(t, "stale", computers[0].Readiness)
	require.False(t, computers[0].Online)
	require.Equal(t, "heartbeat_stale", computers[0].Reason)
	require.Equal(t, inspects, fixture.companions.count("win-laptop"))

	// Revoked: removed from the legitimate linked-host catalog.
	revoked := rosterBridgeNode("win-laptop", "Windows laptop", "windows", registryv1.NodeKind_NODE_KIND_AGENT, false, false, registryv1.NodeStatus_NODE_STATUS_REVOKED)
	revoked.RevokedAt = timestamppb.Now()
	fixture.nodes.set(controlPlane, revoked)
	computers, _, _ = fixture.roster(t)
	require.Empty(t, computers)
	require.Equal(t, inspects, fixture.companions.count("win-laptop"))

	// Negative cases: unknown/error companion states, local duplicates,
	// attached devices, duplicate registration and unknown platform/kind.
	duplicateLocal := rosterBridgeNode("control-host", "Local duplicate", "linux", registryv1.NodeKind_NODE_KIND_AGENT, true, true, registryv1.NodeStatus_NODE_STATUS_ONLINE)
	olderLocal := rosterBridgeNode("older-control", "Older local", "linux", registryv1.NodeKind_NODE_KIND_AGENT, true, true, registryv1.NodeStatus_NODE_STATUS_ONLINE)
	olderLocal.LooksLikeNodeId = "control-host"
	attached := rosterBridgeNode("attached-phone", "Phone", "android", registryv1.NodeKind_NODE_KIND_ATTACHED, true, true, registryv1.NodeStatus_NODE_STATUS_ONLINE)
	unknownOS := rosterBridgeNode("unknown-os", "Unknown platform", "freebsd", registryv1.NodeKind_NODE_KIND_AGENT, true, true, registryv1.NodeStatus_NODE_STATUS_ONLINE)
	unknownKind := rosterBridgeNode("unknown-kind", "Unknown kind", "windows", registryv1.NodeKind_NODE_KIND_UNSPECIFIED, true, true, registryv1.NodeStatus_NODE_STATUS_ONLINE)
	probeError := rosterBridgeNode("probe-error", "Probe error", "windows", registryv1.NodeKind_NODE_KIND_AGENT, true, true, registryv1.NodeStatus_NODE_STATUS_ONLINE)
	unknownCompanion := rosterBridgeNode("unknown-companion", "Unknown companion", "windows", registryv1.NodeKind_NODE_KIND_AGENT, true, true, registryv1.NodeStatus_NODE_STATUS_ONLINE)
	fixture.nodes.set(controlPlane, duplicateLocal, olderLocal, attached, unknownOS, unknownKind, probeError, unknownCompanion, unknownCompanion)
	fixture.companions.set("probe-error", rosterCompanionState{err: connect.NewError(connect.CodeUnavailable, errors.New("fixture probe unavailable"))})
	fixture.companions.set("unknown-companion", rosterCompanionState{state: companionv1.CompanionState_COMPANION_STATE_UNSPECIFIED})
	computers, _, _ = fixture.roster(t)
	byID := map[string]linkedComputer{}
	for _, item := range computers {
		byID[item.ID] = item
	}
	require.Len(t, computers, 4, "only the four real remote hosts remain")
	require.NotContains(t, byID, "control-host")
	require.NotContains(t, byID, "older-control")
	require.NotContains(t, byID, "attached-phone")
	for _, id := range []string{"unknown-os", "unknown-kind", "probe-error", "unknown-companion"} {
		item := byID[id]
		require.Equal(t, "unknown", item.Readiness, id)
		require.False(t, item.CanView, id)
		require.False(t, item.CanControl, id)
		require.False(t, item.Screen.Available, id)
	}
	require.Equal(t, 0, fixture.companions.count("unknown-os"))
	require.Equal(t, 0, fixture.companions.count("unknown-kind"))
	require.Equal(t, 1, fixture.companions.count("probe-error"))

	// A failed roster read is unavailable, never stale hosts.
	fixture.nodes.fail(connect.NewError(connect.CodeUnavailable, errors.New("fixture roster unavailable")))
	computers, unavailable, _ = fixture.roster(t)
	require.True(t, unavailable)
	require.Empty(t, computers)

	// Existing actor/test-mode denials and weaker callers stay refused.
	before := fixture.companions.count("unknown-companion")
	agent := fixture.computers(t, func(r *http.Request) {
		*r = *r.WithContext(identity.WithPrincipal(r.Context(), identity.Principal{
			Kind: identity.ActorAgent, Source: identity.SourceAgentProvenance, Verified: true, Subject: "fixture-agent", Scopes: []string{"device-control:read"},
		}))
	})
	require.Equal(t, http.StatusForbidden, agent.Code, agent.Body.String())
	testMode := fixture.computers(t, func(r *http.Request) {
		*r = *r.WithContext(coredb.WithTestMode(r.Context()))
	})
	require.Equal(t, http.StatusConflict, testMode.Code, testMode.Body.String())
	require.Contains(t, testMode.Body.String(), "unsupported")
	crossSite := fixture.computers(t, func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") })
	require.Equal(t, http.StatusForbidden, crossSite.Code, crossSite.Body.String())
	require.Equal(t, before, fixture.companions.count("unknown-companion"), "denied callers never reach readiness probes")
}
