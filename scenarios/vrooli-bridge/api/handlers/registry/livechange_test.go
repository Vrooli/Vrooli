package registry

import (
	"context"
	"log"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/livechange"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/platform-go/managedservice"
	livechangev1 "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1"
	livechangev1connect "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1/livechangev1connect"
	companionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
	"google.golang.org/protobuf/types/known/timestamppb"

	"vrooli-bridge/internal/auth"
	"vrooli-bridge/internal/companion"
	"vrooli-bridge/internal/presence"
	"vrooli-bridge/internal/registry"
	"vrooli-bridge/internal/registry/mocks"
)

type countingOlderSelf struct {
	older map[string]string
	calls int
}

func (c *countingOlderSelf) RevokeCredential(context.Context, string) error { return nil }

func (c *countingOlderSelf) OlderSelf(_ context.Context, nodeID string) (string, error) {
	c.calls++
	return c.older[nodeID], nil
}

func TestRosterCursorAvoidsPerNodeOlderSelfLookups(t *testing.T) {
	now := time.Now().UTC()
	svc := &mocks.FakeService{ListOut: []registry.Node{
		{ID: "n1", Name: "one", OS: "linux", Arch: "amd64", LastSeenAt: now},
		{ID: "n2", Name: "two", OS: "linux", Arch: "amd64", LastSeenAt: now},
	}}
	credentials := &countingOlderSelf{older: map[string]string{"n1": "older-n1"}}
	h := NewConnectHandler(Deps{Service: svc, Presence: fakePresence{}, Credentials: credentials})

	first, err := h.rosterCursor(ownerCtx())
	require.NoError(t, err)
	require.Zero(t, credentials.calls, "idle watch must not perform per-node older-self lookups")
	second, err := h.rosterCursor(ownerCtx())
	require.NoError(t, err)
	require.Equal(t, first, second)
	require.Zero(t, credentials.calls, "repeated idle watch reads must stay free of older-self lookups")

	credentials.older["n1"] = "changed-older"
	unchanged, err := h.rosterCursor(ownerCtx())
	require.NoError(t, err)
	require.Equal(t, first, unchanged, "watch must not derive older matches")
	require.Zero(t, credentials.calls)

	resp, err := h.ListNodes(ownerCtx(), connect.NewRequest(&registryv1.ListNodesRequest{}))
	require.NoError(t, err)
	require.Equal(t, 2, credentials.calls, "normal ListNodes still derives older matches once per node")
	byID := map[string]*registryv1.Node{}
	for _, node := range resp.Msg.GetNodes() {
		byID[node.GetId()] = node
	}
	require.Equal(t, "changed-older", byID["n1"].GetLooksLikeNodeId())
}

func TestRosterCursorStaleTransitionWithoutTimeChurn(t *testing.T) {
	now := time.Now().UTC()
	const staleAfter = time.Minute
	svc := &mocks.FakeService{}
	online := map[string]bool{}
	flagged := map[string]bool{}
	presence := fakePresence{online: online, flagged: flagged}
	h := NewConnectHandler(Deps{Service: svc, Presence: presence, PresenceStaleAfter: staleAfter})
	cursor := func(lastSeen time.Time, isOnline, isFlagged bool) string {
		online["n1"] = isOnline
		flagged["n1"] = isFlagged
		svc.ListOut = []registry.Node{{
			ID: "n1", Name: "desktop", OS: "linux", Arch: "amd64",
			LastSeenAt: lastSeen,
		}}
		got, err := h.rosterCursor(ownerCtx())
		require.NoError(t, err)
		return got
	}

	freshOnline := cursor(now.Add(-5*time.Second), true, false)
	require.Equal(t, freshOnline, cursor(now.Add(-10*time.Second), true, false),
		"fresh heartbeat timestamp changes must not churn the cursor")

	staleOnline := cursor(now.Add(-2*time.Minute), true, false)
	require.NotEqual(t, freshOnline, staleOnline, "fresh-to-stale transition is meaningful")
	require.Equal(t, staleOnline, cursor(now.Add(-3*time.Minute), true, false),
		"aging after stale must not churn the cursor")

	freshOffline := cursor(now.Add(-5*time.Second), false, false)
	staleOffline := cursor(now.Add(-2*time.Minute), false, false)
	require.NotEqual(t, freshOffline, staleOffline,
		"HeartbeatFresh must change independently of online")
	require.Equal(t, staleOffline, cursor(now.Add(-3*time.Minute), false, false))

	require.NotEqual(t, freshOnline, cursor(now.Add(-5*time.Second), true, true),
		"protocol-compatibility/dispatchable presence change is meaningful")
}

func TestRosterCursorRequiresOwnerOnEveryRead(t *testing.T) {
	svc := &mocks.FakeService{}
	h := newHarness(svc, nil)
	_, err := h.rosterCursor(context.Background())
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))

	_, err = h.rosterCursor(auth.WithIdentity(context.Background(), auth.Identity{OwnerID: "agent", Kind: "agent"}))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
}

func TestRosterCursorExcludesHeartbeatNoiseAndTracksMeaningfulState(t *testing.T) {
	now := time.Now().UTC()
	base := registry.Node{
		ID:                   "n1",
		Name:                 "desktop",
		Kind:                 registry.KindAgent,
		DeploymentTier:       "local",
		OS:                   "linux",
		Arch:                 "amd64",
		MachineArch:          "amd64",
		BinaryArch:           "amd64",
		Revision:             "abc123",
		Endpoint:             "desktop.local",
		Capabilities:         []string{"shell", "files"},
		Scopes:               []string{"command:read", "command:write"},
		OwnerRevision:        2,
		EnrollmentGeneration: 3,
		LastSeenAt:           now,
		UpdatedAt:            now.Add(-time.Hour),
		CapabilityInventory:  []registry.CapabilityObservation{{Capability: "ai-cli", ID: "codex", Label: "Codex", State: "ready", Version: "1.0"}},
		CapabilityProbedAt:   now.Add(-time.Minute),
		ConfigurationOpID:    "op-1",
		ConfigurationState:   "ready",
		ConfigurationAt:      now.Add(-time.Minute),
	}
	svc := &mocks.FakeService{}
	status := fakePresence{online: map[string]bool{"n1": true}}
	h := newHarness(svc, status)
	cursor := func(n registry.Node) string {
		svc.ListOut = []registry.Node{n}
		got, err := h.rosterCursor(ownerCtx())
		require.NoError(t, err)
		return got
	}

	baseline := cursor(base)
	require.True(t, strings.HasPrefix(baseline, "lc1."))
	require.Equal(t, baseline, cursor(base), "same roster must produce the same opaque cursor")

	noise := base
	noise.LastSeenAt = now.Add(-time.Second)
	noise.UpdatedAt = now.Add(time.Second)
	noise.CapabilityProbedAt = now.Add(time.Second)
	noise.ConfigurationAt = now.Add(time.Second)
	noise.EnrollmentKeyDigest = "secret-shaped-digest"
	noise.CapabilityInventory = []registry.CapabilityObservation{{Capability: "ai-cli", ID: "codex", Label: "Codex", State: "ready", Version: "1.0", ProbedAt: now}}
	require.Equal(t, baseline, cursor(noise), "heartbeat/probe timestamps and secret material must not wake watchers")

	changes := map[string]func(*registry.Node){
		"name": func(n *registry.Node) { n.Name = "renamed" },
		"identity": func(n *registry.Node) {
			n.OS = "darwin"
			n.MachineArch = "arm64"
		},
		"capabilities": func(n *registry.Node) { n.Capabilities = []string{"shell", "files", "browser"} },
		"inventory": func(n *registry.Node) {
			n.CapabilityInventory = []registry.CapabilityObservation{{Capability: "ai-cli", ID: "codex", Label: "Codex", State: "missing", Version: "1.0"}}
		},
		"permissions":   func(n *registry.Node) { n.Scopes = []string{"command:read"} },
		"enrollment":    func(n *registry.Node) { n.EnrollmentGeneration = 4 },
		"revocation":    func(n *registry.Node) { n.RevokedAt = now },
		"configuration": func(n *registry.Node) { n.ConfigurationState = "pending" },
	}
	for name, mutate := range changes {
		t.Run(name, func(t *testing.T) {
			changed := base
			changed.Capabilities = append([]string(nil), base.Capabilities...)
			changed.Scopes = append([]string(nil), base.Scopes...)
			changed.CapabilityInventory = append([]registry.CapabilityObservation(nil), base.CapabilityInventory...)
			mutate(&changed)
			require.NotEqual(t, baseline, cursor(changed))
		})
	}

	offline := newHarness(svc, fakePresence{})
	svc.ListOut = []registry.Node{base}
	offlineCursor, err := offline.rosterCursor(ownerCtx())
	require.NoError(t, err)
	require.NotEqual(t, baseline, offlineCursor, "presence online/offline overlay must change the cursor")
}

func TestRosterCursorTracksRealPresenceHubConnectAndClose(t *testing.T) {
	hub := presence.NewHub(schedule.System())
	node := registry.Node{
		ID: "n1", Name: "desktop", OS: "linux", Arch: "amd64",
		LastSeenAt: time.Now().UTC(),
	}
	svc := &mocks.FakeService{ListOut: []registry.Node{node}}
	h := newHarness(svc, hub)
	offline, err := h.rosterCursor(ownerCtx())
	require.NoError(t, err)

	conn := hub.Connect("n1")
	online, err := h.rosterCursor(ownerCtx())
	require.NoError(t, err)
	require.NotEqual(t, offline, online)

	conn.Close()
	closed, err := h.rosterCursor(ownerCtx())
	require.NoError(t, err)
	require.Equal(t, offline, closed)
}

func TestRegistryModuleMountsRosterWatchChangesAndEndpoint(t *testing.T) {
	node := registry.Node{
		ID: "n1", Name: "desktop", OS: "linux", Arch: "amd64",
		LastSeenAt: time.Now().UTC(),
	}
	svc := &mocks.FakeService{ListOut: []registry.Node{node}}
	mod := Module(svc, fakePresence{}, nil, nil, time.Minute, log.Default())
	var liveEndpoint bool
	for _, ep := range mod.Endpoints {
		if ep.ID == "live_changes" && ep.Path == livechangev1connect.ChangeFeedServiceWatchChangesProcedure {
			liveEndpoint = true
		}
	}
	require.True(t, liveEndpoint, "registry module must publish the canonical live change endpoint")
	require.Equal(t, livechange.Endpoints()[0].Path, livechangev1connect.ChangeFeedServiceWatchChangesProcedure)

	muxRouter := mux.NewRouter()
	mod.Mount(muxRouter)
	deniedServer := httptest.NewServer(muxRouter)
	t.Cleanup(deniedServer.Close)
	deniedClient := livechangev1connect.NewChangeFeedServiceClient(deniedServer.Client(), deniedServer.URL)
	_, err := deniedClient.WatchChanges(context.Background(), connect.NewRequest(&livechangev1.WatchChangesRequest{}))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err), "watch must require the ListNodes owner gate")

	authServer := httptest.NewServer(auth.Middleware(&auth.FakeValidator{Identity: auth.Identity{OwnerID: "owner-1"}}, log.Default())(muxRouter))
	t.Cleanup(authServer.Close)
	authClient := livechangev1connect.NewChangeFeedServiceClient(authServer.Client(), authServer.URL)
	req := connect.NewRequest(&livechangev1.WatchChangesRequest{})
	req.Header().Set("Authorization", "Bearer owner")
	resp, err := authClient.WatchChanges(context.Background(), req)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(resp.Msg.GetCursor(), "lc1."))
	require.Equal(t, "no-store", resp.Header().Get("Cache-Control"))
}

func TestRosterCursorScopedToRoster(t *testing.T) {
	svc := &mocks.FakeService{ListOut: []registry.Node{{ID: "n1", Name: "desktop", OS: "linux", Arch: "amd64"}}}
	h := newHarness(svc, nil)
	got, err := h.rosterCursor(ownerCtx())
	require.NoError(t, err)
	require.Equal(t, livechange.ScopedCursor(rosterScope, mustRevision(t, h)), got)
}

func mustRevision(t *testing.T, h *connectHandler) string {
	t.Helper()
	resp, err := h.ListNodes(ownerCtx(), connect.NewRequest(&registryv1.ListNodesRequest{}))
	require.NoError(t, err)
	revision, err := rosterRevision(resp.Msg.GetNodes())
	require.NoError(t, err)
	return revision
}

type recordingCompanionPusher struct {
	commands []*companionv1.CompanionCommand
}

func (p *recordingCompanionPusher) PushCompanionCommand(_ context.Context, _ string, cmd *companionv1.CompanionCommand) error {
	p.commands = append(p.commands, cmd)
	return nil
}

func TestRosterCursorDesktopCompanionObservedLifecycle(t *testing.T) {
	now := time.Now().UTC()
	node := registry.Node{ID: "n1", Name: "desktop", OS: "linux", Arch: "amd64", LastSeenAt: now}
	svc := &mocks.FakeService{ListOut: []registry.Node{node}}
	manager := companion.NewManager(func(string) bool { return true }, &recordingCompanionPusher{})
	h := NewConnectHandler(Deps{Service: svc, Presence: fakePresence{}, DesktopCompanion: manager})
	cursor := func() string {
		got, err := h.rosterCursor(ownerCtx())
		require.NoError(t, err)
		return got
	}
	ctx := context.Background()

	startup := cursor()
	require.Equal(t, startup, cursor(), "startup with no companion observation must be stable")

	// Initial async inspection pending is transient; its terminal receipt must
	// still produce exactly one observed invalidation from startup.
	pending, err := manager.Do(ctx, companion.Request{Node: "n1", Kind: companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_INSPECT})
	require.NoError(t, err)
	require.Equal(t, startup, cursor(), "pending inspect must not churn the observed projection")
	receipt := &companionv1.CompanionResponse{
		OperationId: pending.GetOperationId(), NodeId: "n1", Version: "1.0.0",
		State: companionv1.CompanionState_COMPANION_STATE_READY, ReasonCode: "ready",
		Recovery: "none", ObservedAt: timestamppb.New(now),
	}
	require.True(t, manager.Deliver(receipt))
	observed := cursor()
	require.NotEqual(t, startup, observed, "terminal inspection receipt must invalidate the roster watch")

	// Duplicate equivalent fresh probe reads and duplicate receipts stay stable.
	fresh, err := manager.Do(ctx, companion.Request{Node: "n1", Kind: companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_INSPECT})
	require.NoError(t, err)
	require.Equal(t, pending.GetOperationId(), fresh.GetOperationId())
	require.Equal(t, observed, cursor(), "fresh repeated inspect must not form a notification loop")
	require.False(t, manager.Deliver(receipt))
	require.Equal(t, observed, cursor(), "duplicate equivalent receipt must not churn")

	// Rejected and stale receipts are ignored.
	require.False(t, manager.Deliver(&companionv1.CompanionResponse{
		OperationId: "other-operation", NodeId: "n1", State: companionv1.CompanionState_COMPANION_STATE_FAILED,
	}))
	require.Equal(t, observed, cursor(), "rejected receipt must not wake the feed")

	// Start revoke, then send the old inspect receipt as a stale request.
	revokePending, err := manager.Do(ctx, companion.Request{Node: "n1", Kind: companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_REVOKE, Reason: "operator_request"})
	require.NoError(t, err)
	revoking := cursor()
	require.NotEqual(t, observed, revoking, "revoke state change must wake the feed")
	stale := *receipt
	stale.State = companionv1.CompanionState_COMPANION_STATE_DEGRADED
	require.False(t, manager.Deliver(&stale))
	require.Equal(t, revoking, cursor(), "stale receipt must not wake after a newer request")

	// Managed programs unrelated to desktop never enter the projection.
	other, err := manager.Do(ctx, companion.Request{Node: "n1", Service: managedservice.ComputeWatcher, Kind: companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_INSPECT})
	require.NoError(t, err)
	require.True(t, manager.Deliver(&companionv1.CompanionResponse{
		NodeId: "n1", ServiceId: managedservice.ComputeWatcher, OperationId: other.GetOperationId(),
		State: companionv1.CompanionState_COMPANION_STATE_READY, ReasonCode: "ready",
	}))
	require.Equal(t, revoking, cursor())

	// Terminal revoke wakes without any registry mutation.
	revokedKnown := len(svc.ListOut)
	require.True(t, manager.Deliver(&companionv1.CompanionResponse{
		OperationId: revokePending.GetOperationId(), NodeId: "n1",
		State: companionv1.CompanionState_COMPANION_STATE_REVOKED, ReasonCode: "revoked",
		Recovery: "reinstall", ObservedAt: timestamppb.New(now.Add(time.Second)),
	}))
	require.NotEqual(t, revoking, cursor(), "terminal revoke receipt must wake the feed")
	require.Equal(t, revokedKnown, len(svc.ListOut), "watch projection must not mutate the registry")
}

func TestRosterCursorDesktopCompanionStartupIncludedAndManagedExcluded(t *testing.T) {
	now := time.Now().UTC()
	svc := &mocks.FakeService{ListOut: []registry.Node{{ID: "n1", Name: "desktop", LastSeenAt: now}}}
	manager := companion.NewManager(func(string) bool { return true }, &recordingCompanionPusher{})
	ctx := context.Background()
	pending, err := manager.Do(ctx, companion.Request{Node: "n1", Kind: companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_INSPECT})
	require.NoError(t, err)
	require.True(t, manager.Deliver(&companionv1.CompanionResponse{
		OperationId: pending.GetOperationId(), NodeId: "n1", Version: "1.0.0",
		State: companionv1.CompanionState_COMPANION_STATE_ABSENT, ReasonCode: "absent",
	}))
	h := NewConnectHandler(Deps{Service: svc, Presence: fakePresence{}, DesktopCompanion: manager})
	withStartup, err := h.rosterCursor(ownerCtx())
	require.NoError(t, err)

	empty := NewConnectHandler(Deps{Service: svc, Presence: fakePresence{}})
	withoutCompanion, err := empty.rosterCursor(ownerCtx())
	require.NoError(t, err)
	require.NotEqual(t, withStartup, withoutCompanion, "startup projection must include an existing desktop observation")

	other, err := manager.Do(ctx, companion.Request{Node: "n1", Service: managedservice.ComputeWatcher, Kind: companionv1.CompanionOperationKind_COMPANION_OPERATION_KIND_INSPECT})
	require.NoError(t, err)
	require.True(t, manager.Deliver(&companionv1.CompanionResponse{
		NodeId: "n1", ServiceId: managedservice.ComputeWatcher, OperationId: other.GetOperationId(),
		State: companionv1.CompanionState_COMPANION_STATE_READY, ReasonCode: "ready",
	}))
	afterOther, err := h.rosterCursor(ownerCtx())
	require.NoError(t, err)
	require.Equal(t, withStartup, afterOther, "unrelated managed programs must not change desktop projection")
}
