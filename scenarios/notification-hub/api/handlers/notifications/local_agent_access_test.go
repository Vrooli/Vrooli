package notifications_test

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
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications"
	notificationsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications/notifications_v1connect"

	notificationsH "notification-hub/handlers/notifications"
	"notification-hub/internal/identity"
	"notification-hub/internal/modules"
	"notification-hub/internal/testutil/hubtest"
)

type localReadPolicy bool

func (p localReadPolicy) IsAllowed(_ context.Context, actor, resource, action string) (bool, error) {
	return bool(p) && actor == "agent" && resource == "notifications" && action == "read", nil
}

func TestLoopbackCLIReadsNotificationsOnlyWhenAgentReadPermissionIsEnabled(t *testing.T) {
	ctx := context.Background()
	primary := databasetest.NewSQLite(t)
	require.NoError(t, database.EnsureSchemas(ctx, primary, modules.AllSchemas()...))
	db := database.NewFromPrimary(primary)
	service := hubtest.New(t, db, nil, nil)
	service.SetDefaultRecipient("alice")
	createdAt := time.Now().UTC().Format(time.RFC3339Nano)
	_, err := db.ExecContext(ctx, `INSERT INTO notifications (id, requested_by, title, body, urgency, sensitivity_label, idempotency_key, dedupe_key, dedupe_window_seconds, created_at, updated_at) VALUES ('local-notice', 'alice', 'Local test', 'body', 'normal', 'public', 'local-notice', '', 300, ?, ?)`, createdAt, createdAt)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO notification_events (notification_id, state, reason, created_at) VALUES ('local-notice', 'pending', 'accepted', ?)`, createdAt)
	require.NoError(t, err)

	serve := func(allowed bool) notificationsconnect.NotificationsServiceClient {
		router := mux.NewRouter()
		notificationsH.ModuleWithPolicy(service, nil, identity.ServiceVerifiers{}, localReadPolicy(allowed)).Mount(router)
		server := httptest.NewServer(router)
		t.Cleanup(server.Close)
		return notificationsconnect.NewNotificationsServiceClient(server.Client(), server.URL)
	}
	allowed := serve(true)
	list, err := allowed.List(ctx, connect.NewRequest(&v1.ListRequest{Limit: 10}))
	require.NoError(t, err)
	require.Len(t, list.Msg.GetNotifications(), 1)
	require.Equal(t, "local-notice", list.Msg.GetNotifications()[0].GetId())

	denied := serve(false)
	_, err = denied.List(ctx, connect.NewRequest(&v1.ListRequest{Limit: 10}))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
}
