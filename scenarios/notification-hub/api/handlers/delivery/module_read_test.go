package delivery_test

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/delivery"
	deliveryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/delivery/delivery_v1connect"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/shared"

	deliveryH "notification-hub/handlers/delivery"
	"notification-hub/internal/modules"
	"notification-hub/internal/testutil/hubtest"
)

func TestConfiguredRecipientCanReadDeliveryViewsWithoutIdentity(t *testing.T) {
	ctx := context.Background()
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(ctx, primary, modules.AllSchemas()...))
	db := database.NewFromPrimary(primary)
	service := hubtest.New(t, db, nil, nil)
	service.SetDefaultRecipient("alice")
	createdAt := time.Now().UTC().Format(time.RFC3339Nano)
	insert := func(id, recipient, contextURL string) {
		t.Helper()
		_, err := db.ExecContext(ctx, `INSERT INTO notifications (id, requested_by, title, body, urgency, sensitivity_label, idempotency_key, dedupe_key, dedupe_window_seconds, context_url, created_at, updated_at) VALUES (?, ?, ?, 'body', 'normal', 'public', ?, '', 300, ?, ?, ?)`, id, recipient, id, id, contextURL, createdAt, createdAt)
		require.NoError(t, err)
		reason := "accepted"
		if id == "alice-delivery" {
			reason = "raw adapter failure sentinel: endpoint=https://private.example/token"
		}
		state := "pending"
		if id == "alice-delivery" {
			state = "delivered"
		}
		_, err = db.ExecContext(ctx, `INSERT INTO notification_events (notification_id, state, reason, created_at) VALUES (?, ?, ?, ?)`, id, state, reason, createdAt)
		require.NoError(t, err)
	}
	insert("alice-delivery", "alice", "https://agent-manager.example/runs/run-42")
	insert("bob-delivery", "bob", "https://agent-manager.example/runs/run-43")

	router := mux.NewRouter()
	deliveryH.Module(service).Mount(router)
	server := httptest.NewServer(router)
	defer server.Close()
	client := deliveryconnect.NewDeliveryServiceClient(server.Client(), server.URL)

	timeline, err := client.GetTimeline(ctx, connect.NewRequest(&v1.GetTimelineRequest{Limit: 50}))
	require.NoError(t, err, "ordinary delivery reads must not require an owner login")
	require.Len(t, timeline.Msg.GetNotifications(), 1)
	require.Equal(t, "alice-delivery", timeline.Msg.GetNotifications()[0].GetId())
	require.Equal(t, "https://agent-manager.example/runs/run-42", timeline.Msg.GetNotifications()[0].GetContextUrl())
	require.Equal(t, shared.NotificationState_NOTIFICATION_STATE_DELIVERED, timeline.Msg.GetNotifications()[0].GetState())
	require.Empty(t, timeline.Msg.GetNotifications()[0].GetReason(), "recipient timeline must not expose raw event errors")
	require.NotContains(t, timeline.Msg.String(), "raw adapter failure sentinel")

	_, err = db.ExecContext(ctx, `INSERT INTO receipts (id, notification_id, channel, machine_id, provider_id, delivered_at)
		VALUES ('alice-receipt', 'alice-delivery', 'web_push', 'private-machine', 'https://private.example/token', ?)`, createdAt)
	require.NoError(t, err)
	delivered, err := client.Deliver(ctx, connect.NewRequest(&v1.DeliverRequest{Id: "alice-delivery"}))
	require.NoError(t, err)
	require.Len(t, delivered.Msg.GetReceipts(), 1)
	receipt := delivered.Msg.GetReceipts()[0]
	require.Equal(t, "alice-receipt", receipt.GetId())
	require.Equal(t, "web_push", receipt.GetChannel())
	require.Empty(t, receipt.GetProviderId())
	require.Empty(t, receipt.GetMachineId())
	_, err = client.Deliver(ctx, connect.NewRequest(&v1.DeliverRequest{Id: "bob-delivery"}))
	require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	other, _, err := service.Get(ctx, "bob-delivery")
	require.NoError(t, err)
	require.Equal(t, "pending", other.State)

	analytics, err := client.GetAnalytics(ctx, connect.NewRequest(&v1.GetAnalyticsRequest{}))
	require.NoError(t, err)
	require.EqualValues(t, 1, analytics.Msg.GetTotalNotifications())
}
