package notifications_test

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/shared"

	"notification-hub/internal/hub"
)

func TestScopedSenderChecksRecipientBeforePersistenceAndReplaysDurableID(t *testing.T) {
	f := newSenderFixture(t)
	expires := time.Now().Add(10 * time.Minute).UTC().Format(time.RFC3339Nano)
	send := func(token, recipient, body string) (*connect.Response[v1.SendResponse], error) {
		req := connect.NewRequest(&v1.SendScopedRequest{
			ExpectedRecipient: recipient, Category: "fixed", ExpiresAt: expires,
			Notice: &v1.SendRequest{Title: "Planner", Body: body, SensitivityLabel: "private", IdempotencyKey: "scoped-test"},
		})
		if token != "" {
			req.Header().Set("Authorization", "Bearer "+token)
		}
		return f.client.SendScoped(t.Context(), req)
	}

	_, err := send("", "configured-owner", "Synthetic reminder")
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	_, err = send("snd-treasury", "different-owner", "Synthetic reminder")
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.Zero(t, f.count(t))

	first, err := send("snd-treasury", "configured-owner", "Synthetic reminder")
	require.NoError(t, err)
	replay, err := send("snd-treasury", "configured-owner", "Synthetic reminder")
	require.NoError(t, err)
	require.Equal(t, first.Msg.GetNotification().GetId(), replay.Msg.GetNotification().GetId())
	require.Equal(t, "configured-owner", replay.Msg.GetNotification().GetRequestedBy())
	_, err = send("snd-treasury", "configured-owner", "Changed terms")
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	f.service.SetDefaultRecipient("replacement-fixture")
	_, err = send("snd-treasury", "configured-owner", "Synthetic reminder")
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.Equal(t, 1, f.count(t))
}

type fixtureScopedPush func(context.Context, hub.PushSubscription, hub.PushMessage) (string, error)

func (f fixtureScopedPush) Send(ctx context.Context, sub hub.PushSubscription, message hub.PushMessage) (string, error) {
	return f(ctx, sub, message)
}

func TestScopedPlannerOwnerReadbackConfirmsSingleReceipt(t *testing.T) {
	ctx := t.Context()
	f := newSenderFixture(t)
	const recipient = "configured-owner"
	const endpoint = "https://push.fixture.invalid/browser"
	const title = "Personal Planner"
	const body = "A calendar commitment is starting soon."
	const link = "https://planner.fixture.invalid/plan"
	require.NoError(t, f.service.RegisterPushSubscription(ctx, recipient, hub.PushSubscription{
		Endpoint: endpoint, P256DH: "synthetic-key", Auth: "synthetic-auth", Origin: "https://hub.fixture.invalid",
	}))
	calls := make(chan hub.PushMessage, 4)
	f.service.SetPushSender(fixtureScopedPush(func(_ context.Context, _ hub.PushSubscription, msg hub.PushMessage) (string, error) {
		calls <- msg
		return "synthetic-provider-receipt", nil
	}))
	status, err := f.service.ChannelsStatus(ctx, recipient, "")
	require.NoError(t, err)
	require.Len(t, status, 1)
	require.Equal(t, "ready", status[0].Disposition)

	expires := time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)
	send := func() *v1.SendResponse {
		req := connect.NewRequest(&v1.SendScopedRequest{ExpectedRecipient: recipient, Category: "fixed", ExpiresAt: expires,
			Notice: &v1.SendRequest{Title: title, Body: body, ContextUrl: link, SensitivityLabel: "private", IdempotencyKey: "planner-fixture"}})
		req.Header().Set("Authorization", "Bearer snd-planner")
		got, err := f.client.SendScoped(ctx, req)
		require.NoError(t, err)
		return got.Msg
	}
	id := send().GetNotification().GetId()
	require.NotEmpty(t, id)
	require.Equal(t, id, send().GetNotification().GetId(), "retry reuses the accepted notice")

	var stored *v1.GetResponse
	require.Eventually(t, func() bool {
		read, err := f.client.Get(ctx, connect.NewRequest(&v1.GetRequest{Id: id}))
		if err != nil || read.Msg.GetNotification().GetState() != shared.NotificationState_NOTIFICATION_STATE_DELIVERED {
			return false
		}
		stored = read.Msg
		return true
	}, asyncWait, 10*time.Millisecond)
	require.Equal(t, body, stored.GetNotification().GetBody())
	require.Equal(t, link, stored.GetNotification().GetContextUrl())
	require.Len(t, stored.GetReceipts(), 1)
	require.Equal(t, "web_push", stored.GetReceipts()[0].GetChannel())
	require.Empty(t, stored.GetReceipts()[0].GetProviderId())
	require.Len(t, calls, 1)
	require.Equal(t, body, (<-calls).Body)

	f.service.SetDefaultRecipient("another-disposable-recipient")
	_, err = f.client.Get(ctx, connect.NewRequest(&v1.GetRequest{Id: id}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
}
