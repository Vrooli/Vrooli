package message

import (
	"context"
	"errors"
	apidb "github.com/vrooli/api-core/database"
	dbtest "github.com/vrooli/api-core/databasetest"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/message"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/message/message_v1connect"
	"net/http"
	"net/http/httptest"
	"portal/internal/agentchat"
	"portal/internal/chat"
	localdb "portal/internal/database"
	am "portal/internal/integrations/agentmanager"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/shared"
)

func TestAgentFailureStatusAndSecrecy(t *testing.T) {
	private := errors.New("/private/upstream/token")
	for code, event := range map[connect.Code]string{
		connect.CodeDeadlineExceeded: "agent_deadline_exceeded",
		connect.CodeCanceled:         "agent_canceled",
		connect.CodeNotFound:         "agent_run_not_found",
		connect.CodePermissionDenied: "agent_permission_denied",
		connect.CodeUnauthenticated:  "agent_authorization_required",
		connect.CodeUnavailable:      "agent_manager_unavailable",
		connect.CodeInternal:         "agent_manager_run_failed",
	} {
		err := errors.Join(am.ErrUnavailable, connect.NewError(code, private))
		public := agentRunError(err)
		require.Equal(t, code, public.Code())
		require.NotContains(t, public.Message(), private.Error())
		got, message := agentStreamError(err)
		require.Equal(t, event, got)
		require.Equal(t, public.Message(), message)
	}
	require.Equal(t, connect.CodeInternal, agentRunError(private).Code())
	_, message := agentStreamError(private)
	require.NotContains(t, message, private.Error())
}

type failingAgent struct{ controlledAgent }

func (*failingAgent) Start(context.Context, am.StartInput) (am.Session, error) {
	return am.Session{}, connect.NewError(connect.CodePermissionDenied, errors.New("/private/upstream/token"))
}
func TestAgentStreamRedactsOwnerDenial(t *testing.T) {
	ctx := context.Background()
	db := dbtest.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(ctx, db, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(chat.Schema), apidb.SchemaProviderFunc(agentchat.Schema)))
	chats := chat.NewService(chat.NewSQLiteRepository(db, nil))
	c, err := chats.CreateChat(ctx, chat.CreateChatInput{Title: "RPC fixture"})
	require.NoError(t, err)
	m, err := chats.SendUserMessage(ctx, chat.SendMessageInput{ChatID: c.ID, Content: "fixture"})
	require.NoError(t, err)
	repo := agentchat.NewSQLiteRepository(db)
	handler := NewHandler(chats, nil, agentchat.NewService(agentchat.Config{Chat: chats, Runs: repo, AgentManager: &failingAgent{}}), nil)
	_, h := rpc.NewMessageServiceHandler(handler)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proof := am.WithVerifiedCreateCaller(r.Context(), "fixture", identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "fixture", ExpiresAt: time.Now().Add(time.Hour), Scopes: []string{"agent-manager:write"}}, false)
		h.ServeHTTP(w, r.WithContext(proof))
	}))
	defer server.Close()
	client := rpc.NewMessageServiceClient(server.Client(), server.URL)
	stream, err := client.StreamCompletion(ctx, connect.NewRequest(&pb.StreamCompletionRequest{Mode: shared.ChatMode_CHAT_MODE_AGENT, ChatId: c.ID, FromMessageId: m.ID}))
	require.NoError(t, err)
	defer stream.Close()
	require.True(t, stream.Receive())
	require.True(t, stream.Receive())
	event := stream.Msg()
	require.Equal(t, pb.CompletionEventKind_COMPLETION_EVENT_KIND_ERROR, event.Kind)
	require.Equal(t, "agent_permission_denied", event.ErrorCode)
	require.Equal(t, "This account cannot perform that agent action.", event.ErrorMessage)
	require.Equal(t, event.ErrorMessage, event.Text)
	require.False(t, stream.Receive())
	require.NoError(t, stream.Err())
}
