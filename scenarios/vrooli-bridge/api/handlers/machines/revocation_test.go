package machines

import (
	"context"
	"errors"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/scheduletest"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines"

	localdb "vrooli-bridge/internal/database"
	machine "vrooli-bridge/internal/machines"
	"vrooli-bridge/internal/presence"
	"vrooli-bridge/internal/registry"
)

// A new pairing can be committed after the handler has read the machine.
// Exercise the actual SQLite owner at that exact point without a real peer.
type beforeRevocation struct {
	change func()
	next   NodeRevoker
}

func (r beforeRevocation) RevokeMachineNode(ctx context.Context, target registry.Enrollment) error {
	r.change()
	return r.next.RevokeMachineNode(ctx, target)
}

type disposableAccess struct {
	affected []string
	fail     bool
}

func (a *disposableAccess) RevokeCredential(_ context.Context, node string) error {
	a.affected = append(a.affected, "credential "+node)
	if a.fail {
		return errors.New("simulated offline credential store")
	}
	return nil
}
func (a *disposableAccess) disconnectInteractive(_ context.Context, node string) error {
	a.affected = append(a.affected, "interactive "+node)
	return nil
}
func (a *disposableAccess) Disconnect(node string) int {
	a.affected = append(a.affected, "presence "+node)
	return 1
}

func TestReviewedEnrollmentRevocation(t *testing.T) {
	ctx := machineOwnerContext()
	db := databasetest.NewSQLite(t)
	clk := scheduletest.New(time.Date(2026, 12, 17, 1, 0, 0, 0, time.UTC))
	require.NoError(t, apidb.EnsureSchemas(ctx, db, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(registry.Schema), apidb.SchemaProviderFunc(machine.Schema)))
	nodes := registry.NewSQLiteRepository(db, clk)
	svc := machine.NewService(machine.NewSQLiteRepository(db, clk))
	first, err := nodes.Create(ctx, registry.Node{Name: "guest-1", OS: "linux", Arch: "amd64"})
	require.NoError(t, err)
	second, err := nodes.Create(ctx, registry.Node{Name: "guest-2", OS: "linux", Arch: "amd64"})
	require.NoError(t, err)
	host, err := svc.Create(ctx, machine.CreateInput{Locators: []machine.Locator{{Kind: "hostname", Value: "guest.invalid"}}})
	require.NoError(t, err)
	link := func(node, corr string) {
		_, err := svc.LinkNode(ctx, host.ID, node, corr)
		require.NoError(t, err)
	}
	link(first.ID, "before")
	access := &disposableAccess{}
	revoke := nodeRevoker{registry: registry.NewService(nodes), pairing: access, interactive: access.disconnectInteractive, presence: access}
	h := NewConnectHandler(Deps{Service: svc, NodeRevoker: revoke})
	request := func(node string, generation int64) *connect.Request[v1.RevokeMachineNodeRequest] {
		return connect.NewRequest(&v1.RevokeMachineNodeRequest{ExpectedEnrollment: &v1.ReviewedEnrollment{MachineId: host.ID, NodeId: node, EnrollmentGeneration: generation}})
	}
	_, err = h.RevokeMachineNode(context.Background(), request(first.ID, 1))
	require.Error(t, err)
	for _, r := range []*connect.Request[v1.RevokeMachineNodeRequest]{request("", 1), request(first.ID, 0), request(first.ID, -1), request("wrong", 1), request(first.ID, 2)} {
		_, err = h.RevokeMachineNode(ctx, r)
		require.Error(t, err)
	}
	mixed := request(first.ID, 1)
	mixed.Msg.MachineId = host.ID
	_, err = h.RevokeMachineNode(ctx, mixed)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	dry := request(first.ID, 1)
	dry.Header().Set(dryRunHeader, "true")
	result, err := h.RevokeMachineNode(ctx, dry)
	require.NoError(t, err)
	require.Empty(t, result.Msg.RevokedNodeId)
	for i, node := range []string{first.ID, second.ID} {
		h.deps.NodeRevoker = beforeRevocation{change: func() { link(node, "replacement-"+node) }, next: revoke}
		_, err = h.RevokeMachineNode(ctx, request(first.ID, int64(i+1)))
		require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	}
	h.deps.NodeRevoker = revoke
	require.Empty(t, access.affected)
	for _, id := range []string{first.ID, second.ID} {
		n, err := nodes.Get(ctx, id)
		require.NoError(t, err)
		require.False(t, n.Revoked())
	}
	access.fail = true
	live := presence.NewHub(clk)
	live.Connect(second.ID)
	h.deps.Projection = composedProjection{registry: registry.NewService(nodes), presence: live}
	read := connect.NewRequest(&v1.GetMachineRequest{Id: host.ID})
	before, err := h.GetMachine(ctx, read)
	require.NoError(t, err)
	require.True(t, before.Msg.GetCurrentNode().GetOnline())
	_, err = h.RevokeMachineNode(ctx, request(second.ID, 3))
	require.Error(t, err)
	want := []string{"credential " + second.ID, "interactive " + second.ID, "presence " + second.ID}
	require.Equal(t, want, access.affected)
	revoked, err := nodes.Get(ctx, second.ID)
	require.NoError(t, err)
	require.True(t, revoked.Revoked())
	// A committed revocation must override any stale presence record,
	// including between the SQLite commit and credential cleanup.
	after, err := h.GetMachine(ctx, read)
	require.NoError(t, err)
	require.Nil(t, after.Msg.CurrentNode)
	require.False(t, after.Msg.GetReadiness().GetReady())
	access.fail = false
	access.affected = nil
	clk.Advance(time.Minute)
	result, err = h.RevokeMachineNode(ctx, request(second.ID, 3))
	require.NoError(t, err)
	require.Equal(t, second.ID, result.Msg.RevokedNodeId)
	require.Equal(t, want, access.affected)
	retry, err := nodes.Get(ctx, second.ID)
	require.NoError(t, err)
	require.Equal(t, revoked.RevokedAt, retry.RevokedAt)
	other, err := nodes.Get(ctx, first.ID)
	require.NoError(t, err)
	require.False(t, other.Revoked())
}
