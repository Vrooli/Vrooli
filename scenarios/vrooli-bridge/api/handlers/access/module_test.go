package access

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	internal "vrooli-bridge/internal/access"
	"vrooli-bridge/internal/auth"
	localdb "vrooli-bridge/internal/database"
	"vrooli-bridge/internal/nodeauth"
	"vrooli-bridge/internal/presence"
	"vrooli-bridge/internal/registry"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/scheduletest"
	"github.com/vrooli/platform-go/nodestate"
	accessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/access"
	accessconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/access/access_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type proofs struct{ err error }

func (p proofs) VerifyProof(context.Context, nodeauth.Proof) error { return p.err }

type caller struct{ kind identity.ActorKind }

func (c caller) client(t *testing.T, h *handler) accessconnect.AccessServiceClient {
	t.Helper()
	_, serve := accessconnect.NewAccessServiceHandler(h)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c.kind != "" {
			r = r.WithContext(auth.WithIdentity(r.Context(), auth.Identity{OwnerID: "me", Kind: c.kind}))
		}
		serve.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	return accessconnect.NewAccessServiceClient(server.Client(), server.URL)
}

// office is both computers at once: it asks, and it is asked.
func office(t *testing.T) (*handler, string) {
	t.Helper()
	db := databasetest.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(t.Context(), db, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(registry.Schema), apidb.SchemaProviderFunc(Schema)))
	repo := registry.NewSQLiteRepository(db, scheduletest.New(time.Now()))
	node, err := repo.Create(t.Context(), registry.Node{Name: "office", OS: "linux", Arch: "amd64", Kind: registry.KindAgent, Scopes: []string{"*"}})
	require.NoError(t, err)
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(nodestate.ControlPlaneKeyPath(dir), []byte("key"), 0o600))
	require.NoError(t, os.WriteFile(nodestate.NodeIDPath(dir), []byte(node.ID+"\n"), 0o600))
	return &handler{Deps{
		Proofs: proofs{}, StateDir: dir, ThisComputer: "laptop", Now: time.Now, Logger: log.New(io.Discard, "", 0),
		Service: internal.NewService(internal.Config{Store: internal.NewStore(db), Nodes: registry.NewService(repo, registry.WithGrantValidator(func([]string) error { return nil })), Health: func(string) (presence.HealthSnapshot, bool) {
			limit, _ := nodestate.ReadAccessLimit(dir)
			if limit == nil {
				return presence.HealthSnapshot{}, true
			}
			return presence.HealthSnapshot{OwnLimit: limit.Level}, true
		}}),
	}}, node.ID
}

func code(err error) connect.Code {
	if err == nil {
		return 0
	}
	return connect.CodeOf(err)
}

func TestAnAgentMayAskAndOnlyAPersonThereAnswers(t *testing.T) {
	h, node := office(t)
	agent, person, nobody := caller{identity.ActorAgent}.client(t, h), caller{identity.ActorHuman}.client(t, h), caller{}.client(t, h)
	question := &accessv1.AskForMoreRequest{NodeId: node, Level: nodestate.LevelFull, Reason: "to update your apps", AskedBy: "Demo"}
	_, err := nobody.AskForMore(t.Context(), connect.NewRequest(question))
	require.Equal(t, connect.CodeUnauthenticated, code(err))
	_, err = agent.AskForMore(t.Context(), connect.NewRequest(question))
	require.Equal(t, connect.CodeFailedPrecondition, code(err), "it has no limit")
	require.NoError(t, nodestate.LimitAccess(h.StateDir, nodestate.LevelLook, "me", time.Now()))
	asked, err := agent.AskForMore(t.Context(), connect.NewRequest(question))
	require.NoError(t, err)
	ask := asked.Msg.GetAsk()
	require.Equal(t, "Demo (an agent), on laptop", ask.GetAskedBy())
	require.Equal(t, accessv1.AskState_ASK_STATE_WAITING, ask.GetState())

	// The agent of that computer keeps it there.
	require.NoError(t, nodestate.KeepAccessAsk(h.StateDir, nodestate.AccessAsk{ID: ask.GetId(), Level: ask.GetLevel(), Reason: ask.GetReason(), AskedBy: ask.GetAskedBy(), AskedAt: ask.GetAskedAt().AsTime(), ExpiresAt: ask.GetExpiresAt().AsTime()}))
	received, err := agent.ListReceivedAsks(t.Context(), connect.NewRequest(&accessv1.ListReceivedAsksRequest{}))
	require.NoError(t, err)
	require.Len(t, received.Msg.GetAsks(), 1)
	require.Equal(t, node, received.Msg.GetAsks()[0].GetNodeId())
	require.Equal(t, nodestate.LevelLook, received.Msg.GetAllowedLevel())
	require.Equal(t, "me", received.Msg.GetLimitSetBy())
	require.True(t, received.Msg.GetJoined())

	yes := connect.NewRequest(&accessv1.AnswerReceivedAskRequest{Id: ask.GetId(), Allow: true})
	for name, client := range map[string]accessconnect.AccessServiceClient{"an agent": agent, "nobody": nobody, "a service": caller{identity.ActorService}.client(t, h)} {
		_, err := client.AnswerReceivedAsk(t.Context(), yes)
		require.Equal(t, connect.CodeUnauthenticated, code(err), name)
	}
	fromThere := connect.NewRequest(yes.Msg)
	fromThere.Header().Set(nodestate.CarriedHeader, "1")
	_, err = person.AnswerReceivedAsk(t.Context(), fromThere)
	require.Equal(t, connect.CodePermissionDenied, code(err), "whoever asks answers through the other computer")
	said, err := person.AnswerReceivedAsk(t.Context(), yes)
	require.NoError(t, err)
	require.Equal(t, accessv1.AskState_ASK_STATE_ALLOWED, said.Msg.GetAsk().GetState())
	require.Equal(t, "me", said.Msg.GetAsk().GetAnsweredBy())
	_, err = person.AnswerReceivedAsk(t.Context(), yes)
	require.Equal(t, connect.CodeFailedPrecondition, code(err))
	received, err = person.ListReceivedAsks(t.Context(), connect.NewRequest(&accessv1.ListReceivedAsksRequest{}))
	require.NoError(t, err)
	require.Empty(t, received.Msg.GetAsks())
	require.Equal(t, nodestate.LevelFull, received.Msg.GetAllowedLevel())
}

func TestOnlyAPersonAtThisComputerLimitsIt(t *testing.T) {
	h, _ := office(t)
	person := caller{identity.ActorHuman}.client(t, h)
	set := func(client accessconnect.AccessServiceClient, level string, carried bool) (string, error) {
		request := connect.NewRequest(&accessv1.SetLimitRequest{Level: level})
		if carried {
			request.Header().Set(nodestate.CarriedHeader, "1")
		}
		answer, err := client.SetLimit(t.Context(), request)
		if err != nil {
			return "", err
		}
		return answer.Msg.GetAllowedLevel(), nil
	}
	read := func() *accessv1.ListReceivedAsksResponse {
		answer, err := person.ListReceivedAsks(t.Context(), connect.NewRequest(&accessv1.ListReceivedAsksRequest{}))
		require.NoError(t, err)
		return answer.Msg
	}
	require.Equal(t, nodestate.LevelFull, read().GetAllowedLevel())
	require.Empty(t, read().GetLimitSetBy())
	for _, level := range nodestate.Levels() {
		for name, kind := range map[string]identity.ActorKind{"an agent": identity.ActorAgent, "nobody": "", "a service": identity.ActorService} {
			_, err := set(caller{kind}.client(t, h), level, false)
			require.Equal(t, connect.CodeUnauthenticated, code(err), name)
		}
		_, err := set(person, level, true)
		require.Equal(t, connect.CodePermissionDenied, code(err), "the first computer lifts the limit through this one")
		got, err := set(person, level, false)
		require.NoError(t, err)
		require.Equal(t, level, got)
		require.Equal(t, level, read().GetAllowedLevel())
	}
	_, err := set(person, "read-only", false)
	require.Equal(t, connect.CodeInvalidArgument, code(err))
	_, err = set(person, nodestate.LevelOperate, false)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(h.StateDir, "access", "limit.json"), []byte("{"), 0o600))
	require.True(t, read().GetLimitUnreadable())
	require.Equal(t, nodestate.LevelLook, read().GetAllowedLevel())
}

func TestAnAnswerNeedsTheProofOfItsComputer(t *testing.T) {
	h, node := office(t)
	require.NoError(t, nodestate.LimitAccess(h.StateDir, nodestate.LevelLook, "me", time.Now()))
	asked, err := caller{identity.ActorHuman}.client(t, h).AskForMore(t.Context(), connect.NewRequest(&accessv1.AskForMoreRequest{NodeId: node, Level: nodestate.LevelFull, Reason: "why", AskedBy: "Demo"}))
	require.NoError(t, err)
	report := func(as string) error {
		request := connect.NewRequest(&accessv1.ReportAnswerRequest{AskId: asked.Msg.GetAsk().GetId(), NodeId: node, Allowed: true, AnsweredBy: "person", AnsweredAt: timestamppb.Now()})
		request.Header().Set(nodeauth.HeaderNode, as)
		request.Header().Set(nodeauth.HeaderTS, "1")
		request.Header().Set(nodeauth.HeaderSig, "c2ln")
		_, err := caller{}.client(t, h).ReportAnswer(t.Context(), request)
		return err
	}
	state := func() accessv1.AskState {
		answer, err := caller{identity.ActorHuman}.client(t, h).GetAsk(t.Context(), connect.NewRequest(&accessv1.GetAskRequest{Id: asked.Msg.GetAsk().GetId()}))
		require.NoError(t, err)
		return answer.Msg.GetAsk().GetState()
	}
	require.Equal(t, connect.CodeUnauthenticated, code(report("somebody")))
	h.Proofs = proofs{errors.New("wrong key")}
	require.Equal(t, connect.CodeUnauthenticated, code(report(node)))
	require.Equal(t, accessv1.AskState_ASK_STATE_WAITING, state())
	h.Proofs = proofs{}
	require.NoError(t, report(node))
	require.Equal(t, accessv1.AskState_ASK_STATE_ALLOWED, state())
}
