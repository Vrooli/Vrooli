package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/nodereach"
	machinespb "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines"
	machinesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines/machines_v1connect"
	pairingpb "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing"
	pairingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing/pairing_v1connect"
	registrypb "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
	registryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry/registry_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type fakeConnectBridge struct {
	mu           sync.Mutex
	nodes        []*registrypb.Node
	machines     []*machinespb.Machine
	requests     []*pairingpb.PairingRequest
	presets      []*pairingpb.PermissionPreset
	updateCalls  int
	lastUpdate   *registrypb.UpdateNodeRequest
	revokeCalls  int
	removeCalls  int
	issueCalls   int
	lastIssue    *pairingpb.IssuePairingCodeRequest
	approveCalls int
	lastApprove  *pairingpb.ApprovePairingRequest
	rejectWords  bool
}

type fakeRegistry struct {
	registryconnect.UnimplementedNodeRegistryServiceHandler
	state *fakeConnectBridge
}

func (f fakeRegistry) ListNodes(context.Context, *connect.Request[registrypb.ListNodesRequest]) (*connect.Response[registrypb.ListNodesResponse], error) {
	f.state.mu.Lock()
	defer f.state.mu.Unlock()
	return connect.NewResponse(&registrypb.ListNodesResponse{Nodes: append([]*registrypb.Node(nil), f.state.nodes...)}), nil
}

func (f fakeRegistry) GetNode(_ context.Context, req *connect.Request[registrypb.GetNodeRequest]) (*connect.Response[registrypb.GetNodeResponse], error) {
	f.state.mu.Lock()
	defer f.state.mu.Unlock()
	for _, node := range f.state.nodes {
		if node.GetId() == req.Msg.GetId() {
			return connect.NewResponse(&registrypb.GetNodeResponse{Node: node}), nil
		}
	}
	return nil, connect.NewError(connect.CodeNotFound, errors.New("no such node"))
}

func (f fakeRegistry) UpdateNode(_ context.Context, req *connect.Request[registrypb.UpdateNodeRequest]) (*connect.Response[registrypb.UpdateNodeResponse], error) {
	f.state.mu.Lock()
	defer f.state.mu.Unlock()
	f.state.updateCalls++
	f.state.lastUpdate = req.Msg
	for _, existing := range f.state.nodes {
		if existing.GetId() == req.Msg.GetId() {
			existing.Name = req.Msg.GetName()
			existing.Scopes = append([]string(nil), req.Msg.GetScopes()...)
			existing.OwnerRevision = 4
			return connect.NewResponse(&registrypb.UpdateNodeResponse{Node: existing}), nil
		}
	}
	return nil, connect.NewError(connect.CodeNotFound, errors.New("no such node"))
}

func (f fakeRegistry) RevokeNode(_ context.Context, req *connect.Request[registrypb.RevokeNodeRequest]) (*connect.Response[registrypb.RevokeNodeResponse], error) {
	f.state.mu.Lock()
	defer f.state.mu.Unlock()
	f.state.revokeCalls++
	for _, existing := range f.state.nodes {
		if existing.GetId() == req.Msg.GetId() {
			if existing.GetRevokedAt() != nil {
				return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("node is already revoked"))
			}
			existing.RevokedAt = timestamppb.New(time.Now())
			existing.Status = registrypb.NodeStatus_NODE_STATUS_REVOKED
			return connect.NewResponse(&registrypb.RevokeNodeResponse{Node: existing}), nil
		}
	}
	return nil, connect.NewError(connect.CodeNotFound, errors.New("no such node"))
}

func (f fakeRegistry) RemoveNode(_ context.Context, req *connect.Request[registrypb.RemoveNodeRequest]) (*connect.Response[registrypb.RemoveNodeResponse], error) {
	f.state.mu.Lock()
	defer f.state.mu.Unlock()
	f.state.removeCalls++
	remaining := make([]*registrypb.Node, 0, len(f.state.nodes))
	found := false
	for _, existing := range f.state.nodes {
		if existing.GetId() == req.Msg.GetId() {
			found = true
			continue
		}
		remaining = append(remaining, existing)
	}
	if !found {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no such node"))
	}
	f.state.nodes = remaining
	return connect.NewResponse(&registrypb.RemoveNodeResponse{RemovedNodeId: req.Msg.GetId()}), nil
}

type fakeMachines struct {
	machinesconnect.UnimplementedMachineServiceHandler
	state *fakeConnectBridge
}

func (f fakeMachines) ListMachines(context.Context, *connect.Request[machinespb.ListMachinesRequest]) (*connect.Response[machinespb.ListMachinesResponse], error) {
	f.state.mu.Lock()
	defer f.state.mu.Unlock()
	return connect.NewResponse(&machinespb.ListMachinesResponse{Machines: append([]*machinespb.Machine(nil), f.state.machines...)}), nil
}

type fakePairing struct {
	pairingconnect.UnimplementedPairingServiceHandler
	state *fakeConnectBridge
}

func (f fakePairing) ListPairingRequests(context.Context, *connect.Request[pairingpb.ListPairingRequestsRequest]) (*connect.Response[pairingpb.ListPairingRequestsResponse], error) {
	f.state.mu.Lock()
	defer f.state.mu.Unlock()
	return connect.NewResponse(&pairingpb.ListPairingRequestsResponse{
		Requests: append([]*pairingpb.PairingRequest(nil), f.state.requests...),
		Presets:  append([]*pairingpb.PermissionPreset(nil), f.state.presets...),
	}), nil
}

func (f fakePairing) IssuePairingCode(_ context.Context, req *connect.Request[pairingpb.IssuePairingCodeRequest]) (*connect.Response[pairingpb.IssuePairingCodeResponse], error) {
	f.state.mu.Lock()
	defer f.state.mu.Unlock()
	f.state.issueCalls++
	f.state.lastIssue = req.Msg
	return connect.NewResponse(&pairingpb.IssuePairingCodeResponse{
		Code: "pair-code-xyz", ControlPlanePublicKey: "cp-public-key",
		ExpiresAt: timestamppb.New(time.Date(2026, 12, 15, 17, 0, 0, 0, time.UTC)),
	}), nil
}

func (f fakePairing) ApprovePairing(_ context.Context, req *connect.Request[pairingpb.ApprovePairingRequest]) (*connect.Response[pairingpb.ApprovePairingResponse], error) {
	f.state.mu.Lock()
	defer f.state.mu.Unlock()
	f.state.approveCalls++
	f.state.lastApprove = req.Msg
	if f.state.rejectWords && req.Msg.GetApprove() && strings.Join(req.Msg.GetConfirmationWords(), " ") != "amber cedar harbor" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("words do not match"))
	}
	if req.Msg.GetApprove() {
		return connect.NewResponse(&pairingpb.ApprovePairingResponse{NodeId: "node-new", Status: pairingpb.PairingRequestStatus_PAIRING_REQUEST_STATUS_APPROVED}), nil
	}
	return connect.NewResponse(&pairingpb.ApprovePairingResponse{Status: pairingpb.PairingRequestStatus_PAIRING_REQUEST_STATUS_REJECTED}), nil
}

func newConnectTestBridge(t *testing.T, state *fakeConnectBridge) *MetricsHandler {
	t.Helper()
	mux := http.NewServeMux()
	regPath, regHandler := registryconnect.NewNodeRegistryServiceHandler(fakeRegistry{state: state})
	machinesPath, machinesHandler := machinesconnect.NewMachineServiceHandler(fakeMachines{state: state})
	pairingPath, pairingHandler := pairingconnect.NewPairingServiceHandler(fakePairing{state: state})
	mux.Handle(regPath, regHandler)
	mux.Handle(machinesPath, machinesHandler)
	mux.Handle(pairingPath, pairingHandler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return &MetricsHandler{log: slog.Default(), bridge: nodereach.New(nodereach.Config{BridgeURL: server.URL, Token: "fixture"})}
}

func baseConnectState() *fakeConnectBridge {
	return &fakeConnectBridge{
		nodes: []*registrypb.Node{
			{Id: "control", Name: "swarminator", Kind: registrypb.NodeKind_NODE_KIND_CONTROL_PLANE, Os: "linux", Arch: "amd64", Online: true, HeartbeatFresh: true, ChannelHeld: true, ProtocolCompatible: true, Dispatchable: true, RegistryRecordPresent: true, Status: registrypb.NodeStatus_NODE_STATUS_ONLINE, Scopes: []string{"vrooli-bridge:write"}, EnrollmentGeneration: 2, OwnerRevision: 3},
			{Id: "mini", Name: "minimouse", Kind: registrypb.NodeKind_NODE_KIND_AGENT, Os: "darwin", Arch: "amd64", Online: true, HeartbeatFresh: true, ChannelHeld: true, ProtocolCompatible: true, Dispatchable: true, RegistryRecordPresent: true, Status: registrypb.NodeStatus_NODE_STATUS_ONLINE, Scopes: []string{"vrooli-bridge:write"}, EnrollmentGeneration: 2, OwnerRevision: 3},
		},
		presets: []*pairingpb.PermissionPreset{
			{Name: "read-only", Description: "Read status and telemetry", Scopes: []string{"system-monitor:read", "vrooli-bridge:read"}, Withholds: []string{"write"}},
			{Name: "operate", Description: "Operate", Scopes: []string{"system-monitor:read", "system-monitor:write", "vrooli-bridge:read", "vrooli-bridge:write"}},
		},
		requests: []*pairingpb.PairingRequest{
			{Id: "req-1", Name: "cedar-01", Os: "linux", Arch: "amd64", Endpoint: "10.0.0.5", ConfirmationWords: []string{"amber", "cedar", "harbor"}, KeyFingerprint: "SHA256:abc", CreatedAt: timestamppb.New(time.Now())},
		},
	}
}

func TestHandleGetMachinesReconcilesLocalAndLineage(t *testing.T) {
	state := baseConnectState()
	state.nodes = append(state.nodes,
		&registrypb.Node{Id: "mini-old", Name: "minimouse", Kind: registrypb.NodeKind_NODE_KIND_AGENT, Os: "darwin", Arch: "amd64", RegistryRecordPresent: true, Status: registrypb.NodeStatus_NODE_STATUS_REVOKED, RevokedAt: timestamppb.New(time.Now()), EnrollmentGeneration: 1, OwnerRevision: 1},
	)
	state.machines = []*machinespb.Machine{{Id: "machine-mini", Lifecycle: "active", NodeLineage: []*machinespb.NodeLineage{{NodeId: "mini-old", Current: false}, {NodeId: "mini", Current: true}}}}
	handler := newConnectTestBridge(t, state)

	w := httptest.NewRecorder()
	handler.HandleGetMachines(w, httptest.NewRequest(http.MethodGet, "/api/v1/machines", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status %d body %s", w.Code, w.Body.String())
	}
	var rows []machineView
	if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %+v, want local and one current minimouse", rows)
	}
	if rows[0].ID != "" || rows[0].Bridge == nil || rows[0].Bridge.ID != "control" || !rows[0].ReadAccess {
		t.Fatalf("local row = %+v bridge=%+v", rows[0], rows[0].Bridge)
	}
	if rows[1].ID != "mini" || rows[1].ReadAccess {
		t.Fatalf("remote row = %+v", rows[1])
	}
}

func TestHandleMachineConnectReturnsEnrollmentState(t *testing.T) {
	handler := newConnectTestBridge(t, baseConnectState())
	w := httptest.NewRecorder()
	handler.HandleMachineConnect(w, httptest.NewRequest(http.MethodGet, "/api/v1/machines/connect", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status %d body %s", w.Code, w.Body.String())
	}
	var view machineConnectView
	if err := json.Unmarshal(w.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if !view.BridgeAvailable || !view.EnrollmentAvailable || view.Local == nil || view.Local.ID != "control" {
		t.Fatalf("connect view = %+v", view)
	}
	if len(view.PendingRequests) != 1 || view.PendingRequests[0].Name != "cedar-01" || len(view.PendingRequests[0].ConfirmationWords) != 3 {
		t.Fatalf("pending requests = %+v", view.PendingRequests)
	}
	if len(view.Presets) != 2 || view.Presets[0].Name != "read-only" {
		t.Fatalf("presets = %+v", view.Presets)
	}
	if view.Presets[0].GrantLevel != "read" || view.Presets[0].Elevated {
		t.Fatalf("read-only preset authority = %+v", view.Presets[0])
	}
	if view.Presets[1].GrantLevel != "operate" || !view.Presets[1].Elevated {
		t.Fatalf("operate preset authority = %+v", view.Presets[1])
	}
}

func TestHandleMachineConnectKeepsLocalStatusWhenPairingFails(t *testing.T) {
	handler := &MetricsHandler{log: slog.Default(), bridge: nodereach.New(nodereach.Config{BridgeURL: "http://bridge.invalid", HTTPClient: &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return nil, errors.New("offline")
	})}})}
	w := httptest.NewRecorder()
	handler.HandleMachineConnect(w, httptest.NewRequest(http.MethodGet, "/api/v1/machines/connect", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"bridge_available":false`) {
		t.Fatalf("unavailable connect response %d %s", w.Code, w.Body.String())
	}
}

func TestHandleIssueMachinePairingCodeUsesServerPreset(t *testing.T) {
	state := baseConnectState()
	handler := newConnectTestBridge(t, state)
	body := bytes.NewBufferString(`{"name":"cedar-01","preset":"read-only"}`)
	w := httptest.NewRecorder()
	handler.HandleIssueMachinePairingCode(w, httptest.NewRequest(http.MethodPost, "/api/v1/machines/connect/pairing-code", body))
	if w.Code != http.StatusOK {
		t.Fatalf("status %d body %s", w.Code, w.Body.String())
	}
	if state.issueCalls != 1 || state.lastIssue.GetName() != "cedar-01" {
		t.Fatalf("issue call = %+v", state.lastIssue)
	}
	if got := state.lastIssue.GetScopes(); len(got) != 2 || got[0] != "system-monitor:read" || got[1] != "vrooli-bridge:read" {
		t.Fatalf("issued scopes = %v", got)
	}
	if !strings.Contains(w.Body.String(), `"code":"pair-code-xyz"`) {
		t.Fatalf("response = %s", w.Body.String())
	}

	bad := httptest.NewRecorder()
	handler.HandleIssueMachinePairingCode(bad, httptest.NewRequest(http.MethodPost, "/api/v1/machines/connect/pairing-code", bytes.NewBufferString(`{"name":"x","preset":"superuser"}`)))
	if bad.Code != http.StatusBadRequest || state.issueCalls != 1 {
		t.Fatalf("invalid preset status=%d calls=%d body=%s", bad.Code, state.issueCalls, bad.Body.String())
	}
}

func TestHandleDecideMachinePairingRequiresWordsAndResolvesPreset(t *testing.T) {
	state := baseConnectState()
	state.rejectWords = true
	handler := newConnectTestBridge(t, state)

	missing := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/machines/connect/requests/req-1/decision", bytes.NewBufferString(`{"approve":true,"preset":"read-only"}`))
	req.SetPathValue("id", "req-1")
	handler.HandleDecideMachinePairing(missing, req)
	if missing.Code != http.StatusBadRequest || state.approveCalls != 0 {
		t.Fatalf("missing words status=%d calls=%d body=%s", missing.Code, state.approveCalls, missing.Body.String())
	}

	mismatch := httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/machines/connect/requests/req-1/decision", bytes.NewBufferString(`{"approve":true,"preset":"read-only","confirmation_words":["wrong","words","here"]}`))
	req.SetPathValue("id", "req-1")
	handler.HandleDecideMachinePairing(mismatch, req)
	if mismatch.Code != http.StatusBadRequest || state.approveCalls != 1 {
		t.Fatalf("mismatch status=%d calls=%d body=%s", mismatch.Code, state.approveCalls, mismatch.Body.String())
	}

	ok := httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/machines/connect/requests/req-1/decision", bytes.NewBufferString(`{"approve":true,"preset":"read-only","confirmation_words":["amber","cedar","harbor"]}`))
	req.SetPathValue("id", "req-1")
	handler.HandleDecideMachinePairing(ok, req)
	if ok.Code != http.StatusOK || !strings.Contains(ok.Body.String(), `"node_id":"node-new"`) {
		t.Fatalf("approve status=%d body=%s", ok.Code, ok.Body.String())
	}
	if got := state.lastApprove.GetScopes(); len(got) != 2 || got[0] != "system-monitor:read" {
		t.Fatalf("approval scopes = %v", got)
	}
}

func TestHandleGrantMachineMonitorAccessPreservesExistingScopes(t *testing.T) {
	state := baseConnectState()
	handler := newConnectTestBridge(t, state)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/machines/mini/monitor-access", nil)
	req.SetPathValue("id", "mini")
	handler.HandleGrantMachineMonitorAccess(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d body %s", w.Code, w.Body.String())
	}
	if state.updateCalls != 1 || state.lastUpdate == nil {
		t.Fatalf("update calls = %d", state.updateCalls)
	}
	got := state.lastUpdate.GetScopes()
	if len(got) != 3 || got[0] != "vrooli-bridge:write" || got[1] != "system-monitor:read" || got[2] != "vrooli-bridge:read" {
		t.Fatalf("updated scopes = %v, want existing write plus read scopes", got)
	}
	if state.lastUpdate.GetExpectedRevision() != 3 {
		t.Fatalf("expected revision = %v", state.lastUpdate.GetExpectedRevision())
	}
	var result grantAccessResponse
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || !result.ReadAccess || result.GrantLevel != "read" {
		t.Fatalf("grant response = %+v err=%v", result, err)
	}

	// A second grant is a no-op rather than another revision write.
	again := httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/machines/mini/monitor-access", nil)
	req.SetPathValue("id", "mini")
	handler.HandleGrantMachineMonitorAccess(again, req)
	if state.updateCalls != 1 {
		t.Fatalf("already-granted machine triggered %d update calls", state.updateCalls)
	}
}

func TestHandleGrantMachineMonitorAccessRejectsRevokedNode(t *testing.T) {
	state := baseConnectState()
	state.nodes[1].RevokedAt = timestamppb.New(time.Now())
	handler := newConnectTestBridge(t, state)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/machines/mini/monitor-access", nil)
	req.SetPathValue("id", "mini")
	handler.HandleGrantMachineMonitorAccess(w, req)
	if w.Code != http.StatusBadRequest || state.updateCalls != 0 {
		t.Fatalf("revoked grant status=%d updates=%d body=%s", w.Code, state.updateCalls, w.Body.String())
	}
}

func newMachineActionRequest(method, path, body string, pathID string) *http.Request {
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.SetPathValue("id", pathID)
	return req
}

func TestHandleRenameMachineUpdatesLabelAndPreservesGrant(t *testing.T) {
	state := baseConnectState()
	handler := newConnectTestBridge(t, state)
	w := httptest.NewRecorder()
	handler.HandleRenameMachine(w, newMachineActionRequest(http.MethodPost, "/api/v1/machines/mini/rename", `{"name":" mini-renamed "}`, "mini"))
	if w.Code != http.StatusOK {
		t.Fatalf("status %d body %s", w.Code, w.Body.String())
	}
	if state.updateCalls != 1 || state.lastUpdate.GetName() != "mini-renamed" || state.lastUpdate.GetExpectedRevision() != 3 {
		t.Fatalf("rename update = %+v calls=%d", state.lastUpdate, state.updateCalls)
	}
	if got := state.lastUpdate.GetScopes(); len(got) != 1 || got[0] != "vrooli-bridge:write" {
		t.Fatalf("rename changed scopes = %v", got)
	}
	if !strings.Contains(w.Body.String(), `"name":"mini-renamed"`) {
		t.Fatalf("response = %s", w.Body.String())
	}

	empty := httptest.NewRecorder()
	handler.HandleRenameMachine(empty, newMachineActionRequest(http.MethodPost, "/api/v1/machines/mini/rename", `{"name":"  "}`, "mini"))
	if empty.Code != http.StatusBadRequest || state.updateCalls != 1 {
		t.Fatalf("empty name status=%d updates=%d", empty.Code, state.updateCalls)
	}

	local := httptest.NewRecorder()
	handler.HandleRenameMachine(local, newMachineActionRequest(http.MethodPost, "/api/v1/machines/control/rename", `{"name":"host"}`, "control"))
	if local.Code != http.StatusBadRequest || state.updateCalls != 1 {
		t.Fatalf("local rename status=%d updates=%d body=%s", local.Code, state.updateCalls, local.Body.String())
	}
}

func TestHandleApplyMachinePermissionsResolvesPresetAndRequiresConfirmation(t *testing.T) {
	state := baseConnectState()
	handler := newConnectTestBridge(t, state)

	refused := httptest.NewRecorder()
	handler.HandleApplyMachinePermissions(refused, newMachineActionRequest(http.MethodPost, "/api/v1/machines/mini/permissions", `{"preset":"operate"}`, "mini"))
	if refused.Code != http.StatusBadRequest || state.updateCalls != 0 {
		t.Fatalf("unconfirmed operate status=%d updates=%d body=%s", refused.Code, state.updateCalls, refused.Body.String())
	}

	confirmed := httptest.NewRecorder()
	handler.HandleApplyMachinePermissions(confirmed, newMachineActionRequest(http.MethodPost, "/api/v1/machines/mini/permissions", `{"preset":"operate","confirm":true}`, "mini"))
	if confirmed.Code != http.StatusOK {
		t.Fatalf("operate status=%d body=%s", confirmed.Code, confirmed.Body.String())
	}
	if state.updateCalls != 1 || strings.Join(state.lastUpdate.GetScopes(), ",") != "system-monitor:read,system-monitor:write,vrooli-bridge:read,vrooli-bridge:write" {
		t.Fatalf("operate scopes = %v calls=%d", state.lastUpdate.GetScopes(), state.updateCalls)
	}
	if !strings.Contains(confirmed.Body.String(), `"grant_level":"operate"`) {
		t.Fatalf("operate response = %s", confirmed.Body.String())
	}

	readOnly := httptest.NewRecorder()
	handler.HandleApplyMachinePermissions(readOnly, newMachineActionRequest(http.MethodPost, "/api/v1/machines/mini/permissions", `{"preset":"read-only"}`, "mini"))
	if readOnly.Code != http.StatusOK {
		t.Fatalf("read-only status=%d body=%s", readOnly.Code, readOnly.Body.String())
	}
	if state.updateCalls != 2 || strings.Join(state.lastUpdate.GetScopes(), ",") != "system-monitor:read,vrooli-bridge:read" {
		t.Fatalf("read-only scopes = %v calls=%d", state.lastUpdate.GetScopes(), state.updateCalls)
	}
	if !strings.Contains(readOnly.Body.String(), `"grant_level":"read"`) {
		t.Fatalf("read-only response = %s", readOnly.Body.String())
	}

	again := httptest.NewRecorder()
	handler.HandleApplyMachinePermissions(again, newMachineActionRequest(http.MethodPost, "/api/v1/machines/mini/permissions", `{"preset":"read-only"}`, "mini"))
	if again.Code != http.StatusOK || state.updateCalls != 2 {
		t.Fatalf("unchanged permission status=%d updates=%d", again.Code, state.updateCalls)
	}

	unknown := httptest.NewRecorder()
	handler.HandleApplyMachinePermissions(unknown, newMachineActionRequest(http.MethodPost, "/api/v1/machines/mini/permissions", `{"preset":"superuser"}`, "mini"))
	if unknown.Code != http.StatusBadRequest || state.updateCalls != 2 {
		t.Fatalf("unknown preset status=%d updates=%d", unknown.Code, state.updateCalls)
	}
}

func TestHandleForgetMachineRequiresNameAndRevokesBeforeRemoving(t *testing.T) {
	state := baseConnectState()
	handler := newConnectTestBridge(t, state)

	wrong := httptest.NewRecorder()
	handler.HandleForgetMachine(wrong, newMachineActionRequest(http.MethodPost, "/api/v1/machines/mini/forget", `{"confirm_name":"other"}`, "mini"))
	if wrong.Code != http.StatusBadRequest || state.removeCalls != 0 || state.revokeCalls != 0 {
		t.Fatalf("wrong name status=%d revoke=%d remove=%d", wrong.Code, state.revokeCalls, state.removeCalls)
	}

	local := httptest.NewRecorder()
	handler.HandleForgetMachine(local, newMachineActionRequest(http.MethodPost, "/api/v1/machines/control/forget", `{"confirm_name":"swarminator"}`, "control"))
	if local.Code != http.StatusBadRequest || state.removeCalls != 0 {
		t.Fatalf("local forget status=%d remove=%d body=%s", local.Code, state.removeCalls, local.Body.String())
	}

	ok := httptest.NewRecorder()
	handler.HandleForgetMachine(ok, newMachineActionRequest(http.MethodPost, "/api/v1/machines/mini/forget", `{"confirm_name":"minimouse"}`, "mini"))
	if ok.Code != http.StatusOK || state.revokeCalls != 1 || state.removeCalls != 1 {
		t.Fatalf("forget status=%d revoke=%d remove=%d body=%s", ok.Code, state.revokeCalls, state.removeCalls, ok.Body.String())
	}
	if !strings.Contains(ok.Body.String(), `"removed":true`) {
		t.Fatalf("forget response = %s", ok.Body.String())
	}
}

func TestHandleForgetMachineAcceptsAnAlreadyRevokedNode(t *testing.T) {
	state := baseConnectState()
	state.nodes[1].RevokedAt = timestamppb.New(time.Now())
	state.nodes[1].Status = registrypb.NodeStatus_NODE_STATUS_REVOKED
	handler := newConnectTestBridge(t, state)
	ok := httptest.NewRecorder()
	handler.HandleForgetMachine(ok, newMachineActionRequest(http.MethodPost, "/api/v1/machines/mini/forget", `{"confirm_name":"minimouse"}`, "mini"))
	if ok.Code != http.StatusOK || state.removeCalls != 1 {
		t.Fatalf("revoked forget status=%d remove=%d body=%s", ok.Code, state.removeCalls, ok.Body.String())
	}
}
