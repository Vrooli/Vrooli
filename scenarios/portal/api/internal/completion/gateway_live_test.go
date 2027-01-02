package completion_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"portal/internal/chat"
	"portal/internal/completion"
	"portal/internal/integrations/openrouter"
)

// Synthetic conversation in an isolated database. No hosted route or operator chat.
func TestLiveLocalGatewayChat(t *testing.T) {
	if os.Getenv("PORTAL_TEST_LOCAL_GATEWAY") != "1" {
		t.Skip("requires a running AI Gateway with a local chat model")
	}
	svc, chats, _ := newCompletionService(t, nil, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	c, err := chats.CreateChat(ctx, chat.CreateChatInput{Title: "Portal local test"})
	require.NoError(t, err)
	require.Equal(t, "gateway/local", c.Model)
	m, err := chats.SendUserMessage(ctx, chat.SendMessageInput{ChatID: c.ID, Content: "Reply with only the word ready."})
	require.NoError(t, err)
	var text string
	result, err := svc.Stream(ctx, completion.StreamInput{ChatID: c.ID, FromMessageID: m.ID}, func(ev openrouter.StreamEvent) error { text += ev.Token; return nil })
	require.NoError(t, err)
	require.Equal(t, text, result.AssistantMessage.Content)
	require.Equal(t, m.ID, result.AssistantMessage.ParentMessageID)
	require.Equal(t, "ready", strings.TrimRight(strings.ToLower(strings.TrimSpace(text)), "."))
	require.NotEmpty(t, result.Usage.Provider)
	require.NotEmpty(t, result.Usage.Model)
	t.Logf("provider=%s model=%s tokens=%d", result.Usage.Provider, result.Usage.Model, result.Usage.TotalTokens)
}
