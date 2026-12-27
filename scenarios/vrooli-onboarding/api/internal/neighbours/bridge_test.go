package neighbours

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/nodereach"
	accessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/access"
	accessconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/access/access_v1connect"
	artifactsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts"
	artifactsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts/artifacts_v1connect"
	grantv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/credentialgrant"
	grantconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/credentialgrant/credentialgrant_v1connect"
	pairingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing"
	pairingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing/pairing_v1connect"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
	registryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry/registry_v1connect"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/computers"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// bridgeStandIn is Vrooli Bridge as its contract describes it.
type bridgeStandIn struct {
	registryconnect.UnimplementedNodeRegistryServiceHandler
	pairingconnect.UnimplementedPairingServiceHandler
	artifactsconnect.UnimplementedArtifactsServiceHandler
	accessconnect.UnimplementedAccessServiceHandler
	asked    *accessv1.AskForMoreRequest
	asks     []*accessv1.Ask
	no       error
	nodes    []*registryv1.Node
	revoked  []string
	approved *pairingv1.ApprovePairingRequest
	sent     *artifactsv1.SendFolderRequest
	back     *artifactsv1.ReturnFolderRequest
	way      *artifactsv1.FolderTransfer
	line     http.HandlerFunc
	grantconnect.UnimplementedCredentialGrantServiceHandler
	grants []*grantv1.CredentialGrant
	// says is what the other computer answers to a key that arrived.
	says func(*grantv1.CredentialGrant)
}

func (b *bridgeStandIn) CreateGrant(_ context.Context, request *connect.Request[grantv1.CreateGrantRequest]) (*connect.Response[grantv1.CredentialGrant], error) {
	m := request.Msg
	if m.GetClass() != "user_prompt" || m.GetRetention() != "durable" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("another kind of grant"))
	}
	grant := &grantv1.CredentialGrant{Id: "grant-1", NodeId: m.GetNodeId(), LogicalId: m.GetLogicalId(), Field: m.GetField(), Generation: 3, AckedGeneration: 2}
	b.grants = append(b.grants, grant)
	b.says(grant)
	return connect.NewResponse(&grantv1.CredentialGrant{Id: grant.GetId(), Generation: grant.GetGeneration()}), nil
}

func (b *bridgeStandIn) GetGrant(_ context.Context, request *connect.Request[grantv1.GetGrantRequest]) (*connect.Response[grantv1.CredentialGrant], error) {
	m := request.Msg
	for _, grant := range b.grants {
		if grant.GetNodeId() == m.GetNodeId() && grant.GetLogicalId() == m.GetLogicalId() && grant.GetField() == m.GetField() && grant.GetRevokedAt() == nil {
			return connect.NewResponse(grant), nil
		}
	}
	return nil, connect.NewError(connect.CodeNotFound, errors.New("no active grant"))
}

func (b *bridgeStandIn) RevokeGrant(_ context.Context, request *connect.Request[grantv1.RevokeGrantRequest]) (*connect.Response[grantv1.CredentialGrant], error) {
	for _, grant := range b.grants {
		if grant.GetId() == request.Msg.GetId() {
			grant.RevokedAt = timestamppb.Now()
			return connect.NewResponse(&grantv1.CredentialGrant{}), nil
		}
	}
	return nil, connect.NewError(connect.CodeNotFound, errors.New("no such grant"))
}

const ownerProof = "Bearer the owner"

func (b *bridgeStandIn) ListNodes(context.Context, *connect.Request[registryv1.ListNodesRequest]) (*connect.Response[registryv1.ListNodesResponse], error) {
	return connect.NewResponse(&registryv1.ListNodesResponse{Nodes: b.nodes}), nil
}

func (b *bridgeStandIn) node(id string) (*registryv1.Node, error) {
	for _, node := range b.nodes {
		if node.GetId() == id {
			return node, nil
		}
	}
	return nil, connect.NewError(connect.CodeNotFound, errors.New("there is no such node"))
}

func (b *bridgeStandIn) GetNode(_ context.Context, request *connect.Request[registryv1.GetNodeRequest]) (*connect.Response[registryv1.GetNodeResponse], error) {
	node, err := b.node(request.Msg.GetId())
	return connect.NewResponse(&registryv1.GetNodeResponse{Node: node}), err
}

func (b *bridgeStandIn) UpdateNode(_ context.Context, request *connect.Request[registryv1.UpdateNodeRequest]) (*connect.Response[registryv1.UpdateNodeResponse], error) {
	node, err := b.node(request.Msg.GetId())
	if err != nil {
		return nil, err
	}
	node.Scopes = request.Msg.GetScopes()
	node.OwnerRevision++
	return connect.NewResponse(&registryv1.UpdateNodeResponse{Node: node}), nil
}

func (b *bridgeStandIn) RevokeNode(_ context.Context, request *connect.Request[registryv1.RevokeNodeRequest]) (*connect.Response[registryv1.RevokeNodeResponse], error) {
	b.revoked = append(b.revoked, request.Msg.GetId())
	return connect.NewResponse(&registryv1.RevokeNodeResponse{}), nil
}

func (b *bridgeStandIn) ListPairingRequests(context.Context, *connect.Request[pairingv1.ListPairingRequestsRequest]) (*connect.Response[pairingv1.ListPairingRequestsResponse], error) {
	return connect.NewResponse(&pairingv1.ListPairingRequestsResponse{
		Requests: []*pairingv1.PairingRequest{
			{Id: "ask-1", Name: "attic", Os: "darwin", ConfirmationWords: []string{"red", "boat", "seven"}},
			{Id: "ask-2", Name: "cellar", Os: "windows", ConfirmationWords: []string{"blue", "tree", "nine"}},
		},
		Presets: []*pairingv1.PermissionPreset{
			{Name: "read-only", Scopes: []string{"a:read"}}, {Name: "operate", Scopes: []string{"a:read", "a:write"}}, {Name: "full-control", Scopes: []string{"a:read", "a:write", "a:destructive"}},
		},
	}), nil
}

func (b *bridgeStandIn) ApprovePairing(_ context.Context, request *connect.Request[pairingv1.ApprovePairingRequest]) (*connect.Response[pairingv1.ApprovePairingResponse], error) {
	b.approved = request.Msg
	return connect.NewResponse(&pairingv1.ApprovePairingResponse{NodeId: map[bool]string{true: "node-9"}[request.Msg.GetApprove()]}), nil
}

func (b *bridgeStandIn) AskForMore(_ context.Context, request *connect.Request[accessv1.AskForMoreRequest]) (*connect.Response[accessv1.AskForMoreResponse], error) {
	if b.no != nil {
		return nil, b.no
	}
	b.asked = request.Msg
	return connect.NewResponse(&accessv1.AskForMoreResponse{Ask: &accessv1.Ask{Id: "ask-7"}}), nil
}

func (b *bridgeStandIn) ListAsks(context.Context, *connect.Request[accessv1.ListAsksRequest]) (*connect.Response[accessv1.ListAsksResponse], error) {
	return connect.NewResponse(&accessv1.ListAsksResponse{Asks: b.asks}), nil
}

func (b *bridgeStandIn) GetAsk(_ context.Context, request *connect.Request[accessv1.GetAskRequest]) (*connect.Response[accessv1.GetAskResponse], error) {
	for _, ask := range b.asks {
		if ask.GetId() == request.Msg.GetId() {
			return connect.NewResponse(&accessv1.GetAskResponse{Ask: ask}), nil
		}
	}
	return nil, connect.NewError(connect.CodeNotFound, errors.New("there is no such question"))
}

func (b *bridgeStandIn) SendFolder(_ context.Context, request *connect.Request[artifactsv1.SendFolderRequest]) (*connect.Response[artifactsv1.FolderTransferResponse], error) {
	b.sent = request.Msg
	return connect.NewResponse(&artifactsv1.FolderTransferResponse{Transfer: b.way}), nil
}

func (b *bridgeStandIn) ReturnFolder(_ context.Context, request *connect.Request[artifactsv1.ReturnFolderRequest]) (*connect.Response[artifactsv1.FolderTransferResponse], error) {
	b.back = request.Msg
	return connect.NewResponse(&artifactsv1.FolderTransferResponse{Transfer: b.way}), nil
}

func (b *bridgeStandIn) serve(t *testing.T, proof string) Bridge {
	t.Helper()
	mux := http.NewServeMux()
	mux.Handle(registryconnect.NewNodeRegistryServiceHandler(b))
	mux.Handle(pairingconnect.NewPairingServiceHandler(b))
	mux.Handle(artifactsconnect.NewArtifactsServiceHandler(b))
	mux.Handle(accessconnect.NewAccessServiceHandler(b))
	mux.Handle(grantconnect.NewCredentialGrantServiceHandler(b))
	mux.HandleFunc(joinLine, func(w http.ResponseWriter, r *http.Request) { b.line(w, r) })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != ownerProof {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"code":"unauthenticated","message":"owner authentication required"}`)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	return Bridge{
		Reach: nodereach.New(nodereach.Config{BridgeURL: server.URL, HTTPClient: server.Client(), Token: proof}),
		Asks:  []string{"home:read", "way:read"}, Arrives: func() (string, error) { return "/arrived", nil },
	}
}

func saysNo(t *testing.T, err error, kind computers.Kind) {
	t.Helper()
	if !computers.IsKind(err, kind) {
		t.Fatalf("it says %v, not a no of kind %d", err, kind)
	}
	for _, word := range []string{"scenario", "node", "scope", "unauthenticated", "http", "vrooli-bridge", "readiness"} {
		if strings.Contains(strings.ToLower(err.Error()), word) {
			t.Errorf("%q has a word that no person knows: %s", err, word)
		}
	}
}

// Nobody has to say yes over there: what Bridge may do is what we may do.
func TestOnlyOtherComputersAreListed(t *testing.T) {
	heard := timestamppb.New(time.Date(2026, 12, 24, 23, 10, 0, 0, time.UTC))
	bridge := &bridgeStandIn{nodes: []*registryv1.Node{
		{Id: "me", Name: "desk", Revision: "r2", Kind: registryv1.NodeKind_NODE_KIND_CONTROL_PLANE, Online: true},
		{Id: "phone", Name: "phone", Kind: registryv1.NodeKind_NODE_KIND_ATTACHED, Online: true},
		{Id: "old", Name: "old", RevokedAt: heard},
		{Id: "full", Name: "attic", Os: "darwin", Revision: "r2", Online: true, Scopes: []string{"*"}},
		{Id: "jobs", Name: "cellar", Os: "windows", Revision: "r1", LastSeenAt: heard, Scopes: []string{"home:read", "way:read", "home:write"}},
		{Id: "look", Name: "office", Os: "linux", Scopes: []string{"other:read", "way:read"}},
		{Id: "theirs", Name: "shared", Os: "linux", Scopes: []string{"*"}, OwnLimit: "operate"},
		{Id: "new", Name: "newer", Os: "linux", Scopes: []string{"*"}, OwnLimit: "a word from later"},
		// The tighter limit is ours, and it is lifted here first.
		{Id: "both", Name: "both", Os: "linux", Scopes: []string{"home:read", "way:read"}, OwnLimit: "operate"},
	}}
	joined, err := bridge.serve(t, "the owner").Joined(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := []computers.Joined{
		{ID: "full", Name: "attic", System: "macos", Online: true, Level: computersv1.Level_LEVEL_ANYTHING, MayAsk: true, Vrooli: "Up to date"},
		{ID: "jobs", Name: "cellar", System: "windows", LastHeard: heard.AsTime(), Level: computersv1.Level_LEVEL_RUN_JOBS, MayAsk: true, Vrooli: "Another version than here"},
		{ID: "look", Name: "office", System: "linux", Level: computersv1.Level_LEVEL_LOOK_ONLY},
		{ID: "theirs", Name: "shared", System: "linux", Level: computersv1.Level_LEVEL_RUN_JOBS, LimitedThere: true, MayAsk: true},
		{ID: "new", Name: "newer", System: "linux", Level: computersv1.Level_LEVEL_LOOK_ONLY, LimitedThere: true, MayAsk: true},
		{ID: "both", Name: "both", System: "linux", Level: computersv1.Level_LEVEL_LOOK_ONLY, MayAsk: true},
	}
	if !slices.Equal(joined, want) {
		t.Fatalf("joined = %+v\nwant     %+v", joined, want)
	}
}

func TestTheLineToJoinIsTheRealOne(t *testing.T) {
	bridge := &bridgeStandIn{line: func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"commands":{"unix":"curl it | sh","windows":"irm it | iex"}}`)
	}}
	line, err := bridge.serve(t, "the owner").Invite(t.Context())
	if err != nil || line.GetCommand() != "curl it | sh" || line.GetWindowsCommand() != "irm it | iex" || line.GetExpiresAt() != nil {
		t.Fatalf("line = %v, %v", line, err)
	}
	bridge.line = func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "Bridge has no advertised endpoint yet; run `vrooli-bridge readiness configure`", http.StatusConflict)
	}
	_, err = bridge.serve(t, "the owner").Invite(t.Context())
	saysNo(t, err, computers.NotNow)
	bridge.line = func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{}`) }
	_, err = bridge.serve(t, "the owner").Invite(t.Context())
	saysNo(t, err, computers.Silent)
}

func TestTheRightComputerIsLetInAtTheRightLevel(t *testing.T) {
	stand := &bridgeStandIn{}
	bridge := stand.serve(t, "the owner")
	knocks, err := bridge.Knocks(t.Context())
	if err != nil || len(knocks) != 2 || knocks[0].GetOs() != "macos" || !slices.Equal(knocks[1].GetWords(), []string{"blue", "tree", "nine"}) {
		t.Fatalf("knocks = %v, %v", knocks, err)
	}
	for level, scopes := range map[computersv1.Level][]string{
		computersv1.Level_LEVEL_LOOK_ONLY: {"a:read"}, computersv1.Level_LEVEL_RUN_JOBS: {"a:read", "a:write"}, computersv1.Level_LEVEL_ANYTHING: {"a:read", "a:write", "a:destructive"},
	} {
		id, err := bridge.Answer(t.Context(), "ask-2", level)
		want := &pairingv1.ApprovePairingRequest{RequestId: "ask-2", Approve: true, Scopes: scopes, ConfirmationWords: []string{"blue", "tree", "nine"}}
		if err != nil || id != "node-9" || !proto.Equal(stand.approved, want) {
			t.Fatalf("%v: approved %v, %q, %v", level, stand.approved, id, err)
		}
	}
	if id, err := bridge.Answer(t.Context(), "ask-1", computersv1.Level_LEVEL_UNSPECIFIED); err != nil || id != "" || stand.approved.GetApprove() || len(stand.approved.GetScopes()) != 0 {
		t.Fatalf("a no gave %v, %q, %v", stand.approved, id, err)
	}
	stand.approved = nil
	_, err = bridge.Answer(t.Context(), "gone", computersv1.Level_LEVEL_LOOK_ONLY)
	saysNo(t, err, computers.NotFound)
	if stand.approved != nil {
		t.Error("somebody was let in")
	}
}

func TestBridgeWithoutAProofOrWithoutAnAnswer(t *testing.T) {
	stranger := (&bridgeStandIn{line: func(http.ResponseWriter, *http.Request) {}}).serve(t, "nobody")
	gone := stranger
	gone.Reach = nodereach.New(nodereach.Config{BridgeURL: "http://127.0.0.1:1", Token: "the owner"})
	for kind, bridge := range map[computers.Kind]Bridge{computers.NeedsPerson: stranger, computers.Silent: gone} {
		for name, ask := range map[string]func() error{
			"invite": func() error { _, err := bridge.Invite(t.Context()); return err },
			"knocks": func() error { _, err := bridge.Knocks(t.Context()); return err },
			"answer": func() error {
				_, err := bridge.Answer(t.Context(), "ask-1", computersv1.Level_LEVEL_LOOK_ONLY)
				return err
			},
			"forget": func() error { return bridge.Forget(t.Context(), "full") },
			"carry": func() error {
				_, err := bridge.Carry(t.Context(), "k", computers.Here, "full", computers.Parcel{Folder: "/p"})
				return err
			},
		} {
			t.Run(name, func(t *testing.T) { saysNo(t, ask(), kind) })
		}
	}
}

func TestAFolderIsCarriedBothWays(t *testing.T) {
	stand := &bridgeStandIn{way: &artifactsv1.FolderTransfer{Id: "t", State: artifactsv1.FolderState_FOLDER_STATE_SENDING}}
	bridge := stand.serve(t, "the owner")
	carry := func(from, to string) (string, error) {
		return bridge.Carry(t.Context(), "move-1", from, to, computers.Parcel{Folder: "/parcel"})
	}
	if place, err := carry(computers.Here, "full"); err != nil || place != "" {
		t.Fatalf("on its way: %q, %v", place, err)
	}
	if want := (&artifactsv1.SendFolderRequest{IdempotencyKey: "move-1", NodeId: "full", HerePath: "/parcel", TherePath: "move-1", IfThere: "replace"}); !proto.Equal(stand.sent, want) {
		t.Fatalf("sent = %v", stand.sent)
	}
	stand.way = &artifactsv1.FolderTransfer{Id: "t", State: artifactsv1.FolderState_FOLDER_STATE_SENT, TherePath: "/there/move-1", HerePath: "/parcel"}
	if place, err := carry(computers.Here, "full"); err != nil || place != "/there/move-1" {
		t.Fatalf("sent: %q, %v", place, err)
	}
	stand.way = &artifactsv1.FolderTransfer{Id: "t", State: artifactsv1.FolderState_FOLDER_STATE_HOME, TherePath: "/parcel", HerePath: "/arrived/move-1"}
	if place, err := carry("full", computers.Here); err != nil || place != "/arrived/move-1" {
		t.Fatalf("home: %q, %v", place, err)
	}
	if want := (&artifactsv1.ReturnFolderRequest{IdempotencyKey: "move-1", NodeId: "full", TherePath: "/parcel", HerePath: filepath.Join("/arrived", "move-1"), IfThere: "replace"}); !proto.Equal(stand.back, want) {
		t.Fatalf("back = %v", stand.back)
	}
	for reason, kind := range map[string]computers.Kind{"not_answering": computers.Silent, "no_room": computers.NotNow, "not_allowed": computers.NotNow, "link_refused": computers.NotNow} {
		stand.way = &artifactsv1.FolderTransfer{Id: "t", State: artifactsv1.FolderState_FOLDER_STATE_FAILED, Reason: reason}
		_, err := carry(computers.Here, "full")
		saysNo(t, err, kind)
		if limited := strings.Contains(err.Error(), "is limited"); limited != (reason == "not_allowed") {
			t.Errorf("%s: %v", reason, err)
		}
	}
	// Stopped in the moment it was all over there: the move must not go on.
	for reason, words := range map[string]string{"not_allowed": "is limited", "cancelled": "was stopped"} {
		stand.way = &artifactsv1.FolderTransfer{Id: "t", State: artifactsv1.FolderState_FOLDER_STATE_SENT, TherePath: "/there", Reason: reason}
		_, err := carry(computers.Here, "full")
		saysNo(t, err, computers.NotNow)
		if err != nil && !strings.Contains(err.Error(), words) {
			t.Errorf("%s: %v", reason, err)
		}
		// Coming home, what arrived is here, whatever was stopped after it.
		stand.way = &artifactsv1.FolderTransfer{Id: "t", State: artifactsv1.FolderState_FOLDER_STATE_HOME, HerePath: "/arrived/move-1", Reason: reason}
		if place, err := carry("full", computers.Here); err != nil || place != "/arrived/move-1" {
			t.Errorf("home with %s = %q, %v", reason, place, err)
		}
	}
	// The app would arrive without a part of what it keeps.
	stand.way = &artifactsv1.FolderTransfer{Id: "t", State: artifactsv1.FolderState_FOLDER_STATE_SENT, TherePath: "/there", LeftOutCount: 1}
	_, err := carry(computers.Here, "full")
	saysNo(t, err, computers.NotNow)
	_, err = carry("full", "jobs")
	saysNo(t, err, computers.NotPossible)
}

func TestWhatBridgeCannotDoYetIsSaid(t *testing.T) {
	var bridge Bridge
	ctx := t.Context()
	for name, ask := range map[string]func() error{
		"restart": func() error { return bridge.Restart(ctx, "full") },
		"nearby":  func() error { _, err := bridge.Nearby(ctx); return err },
		"ask":     func() error { _, err := bridge.Ask(ctx, "x", computersv1.JoinUse_JOIN_USE_OWN_HOUSE); return err },
	} {
		t.Run(name, func(t *testing.T) { saysNo(t, ask(), computers.NotPossible) })
	}
}

func TestALimitIsSetAndLiftedFromHere(t *testing.T) {
	stand := &bridgeStandIn{nodes: []*registryv1.Node{{Id: "full", Name: "attic", OwnerRevision: 1, Scopes: []string{"home:read", "way:read", "home:destructive"}}}}
	bridge := stand.serve(t, "the owner")
	for level, scopes := range map[computersv1.Level][]string{computersv1.Level_LEVEL_LOOK_ONLY: {"a:read"}, computersv1.Level_LEVEL_ANYTHING: {"a:read", "a:write", "a:destructive"}} {
		if err := bridge.SetLevel(t.Context(), "full", level); err != nil || !slices.Equal(stand.nodes[0].GetScopes(), scopes) {
			t.Errorf("%v: %v, %v", level, stand.nodes[0].GetScopes(), err)
		}
	}
	saysNo(t, bridge.SetLevel(t.Context(), "gone", computersv1.Level_LEVEL_LOOK_ONLY), computers.NotFound)
}

func TestAskingForMoreGoesThere(t *testing.T) {
	stand := &bridgeStandIn{}
	bridge := stand.serve(t, "the owner")
	id, err := bridge.AskForMore(t.Context(), "jobs", computersv1.Level_LEVEL_ANYTHING)
	if err != nil || id != "ask-7" || stand.asked.GetNodeId() != "jobs" || stand.asked.GetLevel() != "full-control" || stand.asked.GetAskedBy() == "" || !strings.HasSuffix(stand.asked.GetReason(), ".") {
		t.Fatalf("%q, %v, %v", id, err, stand.asked)
	}
	for state, want := range map[accessv1.AskState]computersv1.AskState{
		accessv1.AskState_ASK_STATE_WAITING: computersv1.AskState_ASK_STATE_WAITING, accessv1.AskState_ASK_STATE_ALLOWED: computersv1.AskState_ASK_STATE_YES,
		accessv1.AskState_ASK_STATE_REFUSED: computersv1.AskState_ASK_STATE_NO, accessv1.AskState_ASK_STATE_EXPIRED: computersv1.AskState_ASK_STATE_EXPIRED,
	} {
		stand.asks = []*accessv1.Ask{{Id: "ask-7", Level: "full-control", State: state}}
		if said, err := bridge.Asked(t.Context(), "ask-7"); err != nil || said.GetState() != want || said.GetLevel() != computersv1.Level_LEVEL_ANYTHING {
			t.Errorf("%v: %v, %v", state, said, err)
		}
	}
	_, err = bridge.Asked(t.Context(), "ask-8")
	saysNo(t, err, computers.NotFound)
	_, err = bridge.AskForMore(t.Context(), "jobs", computersv1.Level_LEVEL_LOOK_ONLY)
	saysNo(t, err, computers.NotNow)
	stand.no = connect.NewError(connect.CodeFailedPrecondition, errors.New("Somebody there said no."))
	if _, err = bridge.AskForMore(t.Context(), "jobs", computersv1.Level_LEVEL_ANYTHING); err == nil || err.Error() != "Somebody there said no." {
		t.Errorf("a no from there reads %v", err)
	}
	saysNo(t, err, computers.NotNow)
}

func TestAKeyIsGivenOnlyWhenTheOtherComputerSaysThatItHasIt(t *testing.T) {
	key := computers.Key{LogicalID: "v/post", Field: "token", Name: "Post"}
	stand := &bridgeStandIn{nodes: []*registryv1.Node{{Id: "full", Name: "attic", EnrollmentGeneration: 4}}}
	bridge := stand.serve(t, "the owner")
	stand.says = func(grant *grantv1.CredentialGrant) {
		grant.AckedGeneration, grant.ReceiptAt, grant.ReceiptAccepted = grant.GetGeneration(), timestamppb.Now(), true
	}
	if err := bridge.GiveKey(t.Context(), "full", key); err != nil {
		t.Fatal(err)
	}
	if err := bridge.TakeKeyBack(t.Context(), "full", key); err != nil || stand.grants[0].GetRevokedAt() == nil {
		t.Fatalf("taken back: %v, %v", stand.grants, err)
	}
	// Nothing is left to take back.
	if err := bridge.TakeKeyBack(t.Context(), "full", key); err != nil {
		t.Fatal(err)
	}
	stand.says = func(grant *grantv1.CredentialGrant) { grant.ReceiptAt = timestamppb.Now() }
	stand.grants = nil
	saysNo(t, bridge.GiveKey(t.Context(), "full", key), computers.NotNow)
	// It said nothing yet, so nobody claims that it has the key.
	stand.says, stand.grants = func(*grantv1.CredentialGrant) {}, nil
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	if err := bridge.GiveKey(ctx, "full", key); err == nil {
		t.Error("a key that never arrived counts as given")
	}
}
