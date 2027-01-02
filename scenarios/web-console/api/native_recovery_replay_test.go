package main

import (
	"context"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	sessionsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/sessions"
	sessionsH "web-console/handlers/sessions"
	"web-console/internal/continuity"
)

// Simulate a lost launch response. Only the retry's ID is used to read history
// and observe the next native exchange. The second handler has no manager,
// cache or source store, so it can only answer from the persisted receipt.
func recoverWithDurableRetry(t *testing.T, ctx context.Context, adapter *sessionsH.Adapter, old string) sessionsH.RecoverResult {
	t.Helper()
	source, err := adapter.Store.Get(ctx, old)
	if err != nil {
		t.Fatal(err)
	}
	key := "native-retry-" + old
	call := func(service *sessionsH.Adapter) (string, string, string) {
		t.Helper()
		handler := sessionsH.NewConnectHandler(sessionsH.Deps{Service: service})
		if !source.ArchivedAt.IsZero() {
			req := connect.NewRequest(&sessionsv1.ReopenRequest{Id: old})
			req.Header().Set("X-Idempotency-Key", key)
			resp, err := handler.Reopen(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			return resp.Msg.OldSessionId, resp.Msg.NewSessionId, resp.Msg.CommandSent
		}
		req := connect.NewRequest(&sessionsv1.RecoverRequest{Id: old})
		req.Header().Set("X-Idempotency-Key", key)
		resp, err := handler.Recover(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		return resp.Msg.OldSessionId, resp.Msg.NewSessionId, resp.Msg.CommandSent
	}

	path := filepath.Join(t.TempDir(), "recovery.db")
	db := setupTestDBAt(t, path)
	previous := adapter.LifecycleLedger
	adapter.LifecycleLedger = continuity.NewSQLLedger(db)
	firstOld, first, command := call(adapter)
	adapter.LifecycleLedger = previous
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	ledger := continuity.NewSQLLedger(openTestSQLite(t, path))
	receipt, err := ledger.Get(ctx, key)
	if err != nil || receipt.Status != "succeeded" || receipt.ActorID != first || receipt.SessionID != old {
		t.Fatalf("native recovery receipt mismatch: %+v %v", receipt, err)
	}
	retryOld, retry, _ := call(&sessionsH.Adapter{LifecycleLedger: ledger})
	if firstOld != old || retryOld != old || first == "" || first == old || retry != first {
		t.Fatalf("expected replacement for %s, got %s -> %s then %s -> %s", old, firstOld, first, retryOld, retry)
	}
	t.Log("Native recovery replay verified from reopened SQLite receipt")
	return sessionsH.RecoverResult{OldSessionID: retryOld, NewSessionID: retry, CommandSent: command}
}
