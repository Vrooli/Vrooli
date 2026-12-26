package expiry

import (
	"context"
	"database/sql"
	"errors"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"compute-manager/internal/store"
	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications"
	hub "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications/notifications_v1connect"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/shared"
	_ "modernc.org/sqlite"
)

func TestCleanupReminder(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(store.Schema())
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	due := now.Add(reminderWindow + time.Second)
	add := func(id, provider, owner, actor, state string, deadline time.Time) {
		exec(`INSERT INTO instances(id,tenant,provider,provider_instance_id,spend_idempotency_key,state,expires_at,created_at) VALUES(?,?,?,?,?,?,?,'')`, id, owner, provider, "private-"+id, id, state, deadline.Format(time.RFC3339Nano))
		exec(`INSERT INTO instance_intents(id,idempotency_key,requested_by,provider,state,instance_id,created_at) VALUES(?,?,?,?,'fulfilled',?,'')`, id, id, actor, provider, id)
	}
	const running = "INSTANCE_STATE_RUNNING"
	add("private-id", "hetzner", "alice", "alice", running, due)
	add("other", "digitalocean", "bob", "bob", running, due)
	add("wrong", "hetzner", "alice", "bob", running, due)
	add("external", "adopted-vps", "alice", "alice", running, due)
	add("gone", "hetzner", "alice", "alice", "INSTANCE_STATE_DESTROYED", due)
	add("expired", "hetzner", "alice", "alice", running, now)
	var calls atomic.Int32
	keys := make(chan string, 16)
	server := httptest.NewServer(connect.NewUnaryHandler(hub.NotificationsServiceSendScopedProcedure, func(_ context.Context, req *connect.Request[v1.SendScopedRequest]) (*connect.Response[v1.SendResponse], error) {
		n := req.Msg.Notice
		if req.Header().Get("Authorization") != "Bearer fixture" || req.Msg.ExpectedRecipient != "alice" || req.Msg.Category != "rental-cleanup" || n.SensitivityLabel != "private" || n.IdempotencyKey == "" || strings.Contains(n.Body+n.IdempotencyKey, "private-") {
			t.Error("invalid notification scope")
		}
		keys <- n.IdempotencyKey
		count := calls.Add(1)
		if count <= 4 && req.Msg.ExpiresAt != due.Format(time.RFC3339Nano) {
			t.Error("wrong expiry")
		}
		if count == 1 {
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("offline"))
		}
		recipient := "alice"
		if count == 2 {
			recipient = "other"
		}
		return connect.NewResponse(&v1.SendResponse{Notification: &shared.Notification{Id: "receipt", RequestedBy: recipient, IdempotencyKey: "compute-manager/scoped/" + n.IdempotencyKey}}), nil
	}))
	defer server.Close()
	r := NewReminders(db, "alice", func(context.Context) (string, error) { return "Bearer fixture", nil })
	r.resolve = func(context.Context) (string, error) { return server.URL, nil }
	r.now = func() time.Time { return now }
	check := func(want int32, failed bool) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		err := r.check(ctx)
		if (err != nil) != failed || calls.Load() != want {
			t.Fatalf("got %d calls, error %v; want %d failed=%v", calls.Load(), err, want, failed)
		}
	}
	check(0, false)
	now = now.Add(time.Second)
	check(1, true)
	check(2, true)
	check(3, false)
	check(3, false)
	clear(r.accepted)
	check(4, false)
	first := <-keys
	for i := 0; i < 3; i++ {
		if <-keys != first {
			t.Fatal("retry changed key")
		}
	}
	now = due
	check(4, false)
	add("second", "digitalocean", "alice", "alice", running, now.Add(time.Minute))
	r.resolve = func(context.Context) (string, error) {
		exec("UPDATE instances SET expires_at=? WHERE id='second'", now.Add(2*time.Hour).Format(time.RFC3339Nano))
		return server.URL, nil
	}
	check(4, false)
	now = now.Add(95 * time.Minute)
	r.resolve = func(context.Context) (string, error) { return server.URL, nil }
	check(5, false)
	if <-keys == first {
		t.Fatal("distinct rentals shared a key")
	}
}
