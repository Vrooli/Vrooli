package message

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
	dbtest "github.com/vrooli/api-core/databasetest"
	chatrpc "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/chat/chat_v1connect"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/message/message_v1connect"
	chathandler "portal/handlers/chat"
	"portal/internal/chat"
	"portal/internal/completion"
	localdb "portal/internal/database"
)

// The UI and speech service are live. All conversation writes go to a
// throwaway Portal database with no agent runner or hosted provider key.
func TestLocalVoiceChatBrowser(t *testing.T) {
	port := os.Getenv("PORTAL_TEST_LOCAL_VOICE_UI_PORT")
	if port == "" {
		t.Skip("requires Portal UI, Chrome, Audio Tools and AI Gateway")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()
	db := dbtest.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(ctx, db, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(chat.Schema)))
	chats := chat.NewService(chat.NewSQLiteRepository(db, nil))
	c, err := chats.CreateChat(ctx, chat.CreateChatInput{Title: "Local voice check"})
	require.NoError(t, err)
	require.Equal(t, "gateway/local", c.Model)
	mux := http.NewServeMux()
	mux.Handle(chatrpc.NewChatServiceHandler(chathandler.NewHandler(chats)))
	mux.Handle(rpc.NewMessageServiceHandler(NewHandler(chats, completion.NewService(completion.Config{Chat: chats}), nil, nil)))
	server := httptest.NewServer(mux)
	defer server.Close()
	cmd := exec.CommandContext(ctx, "python3", "../../../ui/scripts/check-local-voice-chat.py", port, server.URL)
	output, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", output)
	messages, _, err := chats.GetTree(ctx, c.ID)
	require.NoError(t, err)
	require.Len(t, messages, 2)
	for _, m := range messages {
		require.Equal(t, "gateway/local", m.Model)
		if m.Role == chat.RoleAssistant {
			require.NotEmpty(t, m.Content)
			require.NotContains(t, m.Content, "host_pressure")
		}
	}
	var provider, model string
	require.NoError(t, db.QueryRowContext(ctx, "SELECT provider,model FROM usage_records WHERE chat_id=?", c.ID).Scan(&provider, &model))
	t.Logf("local voice chat provider=%s model=%s", provider, model)
}
