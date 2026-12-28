//go:build compute_qualification

package machines

import (
	"encoding/json"
	"io"
	"os"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/scheduletest"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines"
	onboard "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/onboard"
	"google.golang.org/protobuf/proto"

	localdb "vrooli-bridge/internal/database"
	machine "vrooli-bridge/internal/machines"
	"vrooli-bridge/internal/presence"
	"vrooli-bridge/internal/registry"
)

// TestVerificationEnrollmentPeer serves only Compute Manager's qualification
// child pipes. The sole replacement for a real SSH pairing is the fresh node
// registered below. Machine creation, lineage, trust, presence projection and
// scoped revocation use their normal handlers or domain services.
func TestVerificationEnrollmentPeer(t *testing.T) {
	if os.Getenv("VROOLI_VERIFICATION_PEER") != "isolated" {
		t.Skip("run via Compute Manager verification-guest")
	}
	ctx := machineOwnerContext()
	db := databasetest.NewSQLite(t)
	clk := scheduletest.New(time.Now().UTC())
	require.NoError(t, apidb.EnsureSchemas(ctx, db, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(registry.Schema), apidb.SchemaProviderFunc(machine.Schema)))
	nodes := registry.NewSQLiteRepository(db, clk)
	svc := machine.NewService(machine.NewSQLiteRepository(db, clk))
	live := presence.NewHub(clk)
	reg := registry.NewService(nodes)
	access := &disposableAccess{}
	h := NewConnectHandler(Deps{Service: svc, Projection: composedProjection{registry: reg, presence: live},
		NodeRevoker: nodeRevoker{registry: reg, pairing: access, interactive: access.disconnectInteractive, presence: live}})
	in, out := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	var host, address, node string
	var revoked time.Time
	for {
		var command struct {
			Method string
			Body   []byte
			Online bool
		}
		err := in.Decode(&command)
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		var response proto.Message
		switch command.Method {
		case "CreateMachineRequest":
			msg := &v1.CreateMachineRequest{}
			require.NoError(t, proto.Unmarshal(command.Body, msg))
			require.Empty(t, host)
			r, err := h.CreateMachine(ctx, connect.NewRequest(msg))
			require.NoError(t, err)
			host, address = r.Msg.Machine.Id, msg.GetLocators()[0].GetValue()
			response = r.Msg
		case "StartOnboardingRequest":
			msg := &onboard.StartOnboardingRequest{}
			require.NoError(t, proto.Unmarshal(command.Body, msg))
			require.Equal(t, host, msg.MachineId)
			require.Empty(t, node)
			const op = "isolated-enrollment"
			n, err := nodes.Create(ctx, registry.Node{Name: "disposable", OS: "linux", Arch: "amd64", Scopes: []string{"presence.read"}})
			require.NoError(t, err)
			node = n.ID
			linked, err := svc.LinkNode(ctx, host, node, op)
			require.NoError(t, err)
			_, err = nodes.SetEnrollmentGeneration(ctx, node, linked.EnrollmentGeneration)
			require.NoError(t, err)
			live.Connect(node)
			untrusted, err := h.GetMachine(ctx, connect.NewRequest(&v1.GetMachineRequest{Id: host}))
			require.NoError(t, err)
			require.False(t, untrusted.Msg.GetReadiness().GetReady())
			require.Contains(t, untrusted.Msg.GetReadiness().GetReasons(), "host_key_not_verified")
			live.Disconnect(node)
			_, err = svc.UpsertTrust(ctx, machine.TrustRecord{MachineID: host, ClientKeyRef: "ssh-key://qualification", HostKeyFingerprint: "SHA256:+xnpm5VjUOcN6iaLLxLwQNy49Q7ufxeCSeZthq5WvBw", HostKeyState: machine.HostKeyVerified,
				ConnectionState: machine.ConnectionTrusted, SSHUser: msg.User, SSHPort: 22})
			require.NoError(t, err)
			response = &onboard.StartOnboardingResponse{OpId: op}
		case "GetMachineRequest":
			msg := &v1.GetMachineRequest{}
			require.NoError(t, proto.Unmarshal(command.Body, msg))
			require.Equal(t, host, msg.Id)
			if command.Online && !live.IsOnline(node) && revoked.IsZero() {
				live.Connect(node)
			} else if !command.Online {
				live.Disconnect(node)
			}
			r, err := h.GetMachine(ctx, connect.NewRequest(msg))
			require.NoError(t, err)
			require.Equal(t, command.Online && revoked.IsZero(), r.Msg.GetReadiness().GetReady(), "%v", r.Msg.GetReadiness().GetReasons())
			if command.Online && revoked.IsZero() {
				require.Empty(t, r.Msg.GetDrift())
				require.Equal(t, r.Msg.GetMachine().GetEnrollmentGeneration(), r.Msg.GetCurrentNode().GetEnrollmentGeneration())
				require.Len(t, r.Msg.GetMachine().GetLocators(), 2)
				require.Equal(t, address, r.Msg.GetMachine().GetLocators()[0].GetValue())
				require.Equal(t, "ssh-host-key", r.Msg.GetMachine().GetLocators()[1].GetKind())
			}
			response = r.Msg
		case "RevokeMachineNodeRequest":
			msg := &v1.RevokeMachineNodeRequest{}
			require.NoError(t, proto.Unmarshal(command.Body, msg))
			require.Empty(t, msg.MachineId)
			require.Equal(t, host, msg.GetExpectedEnrollment().GetMachineId())
			require.Equal(t, node, msg.GetExpectedEnrollment().GetNodeId())
			access.affected = nil
			r, err := h.RevokeMachineNode(ctx, connect.NewRequest(msg))
			require.NoError(t, err)
			require.Equal(t, []string{"credential " + node, "interactive " + node}, access.affected)
			require.False(t, live.IsOnline(node))
			n, err := nodes.Get(ctx, node)
			require.NoError(t, err)
			require.True(t, n.Revoked())
			if !revoked.IsZero() {
				require.Equal(t, revoked, n.RevokedAt)
			}
			revoked = n.RevokedAt
			clk.Advance(time.Second)
			response = r.Msg
		default:
			t.Fatal("unexpected request type")
		}
		body, err := proto.Marshal(response)
		require.NoError(t, err)
		require.NoError(t, out.Encode(body))
	}
	require.False(t, revoked.IsZero(), "peer was left active")
}
