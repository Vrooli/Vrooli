package main

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	monetization "github.com/vrooli/vrooli/packages/monetization-go"
)

func TestDirectUsageOutboxPreservesUnverifiedAppScope(t *testing.T) {
	svc, _, db := createTestUsageService(t)
	defer db.Close()
	if _, err := db.Exec(monetization.SQLiteSchema); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(usageReportHandler(svc))
	defer server.Close()
	ctx := t.Context()
	now := time.Now().UTC().Add(time.Hour)
	store := monetization.NewSQLStore(db, monetization.SQLDialectSQLite)
	transport := monetization.NewLPBSUsageTransport(server.URL, func(context.Context, string) (string, error) { return "fixture", nil }, server.Client())
	outbox := monetization.NewOutbox(store, transport)
	outbox.Now = func() time.Time { return now }
	u := monetization.Usage{OperationID: "acbd0000-1111-2222-3333-111222333444", UserIdentity: "user@example.com", BundleKey: "business_suite", AppKey: "device-control", MeterKey: "compute_minutes", Units: 2, OccurredAt: now, Metadata: map[string]string{"prompt_tokens": "11", "is_byok": "true"}}
	if err := outbox.Enqueue(ctx, u); err != nil {
		t.Fatal(err)
	}
	if n, err := outbox.Drain(ctx, 1); n != 0 || err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("expected unresolved app authority, count=%d err=%v", n, err)
	}
	if n, err := outbox.Drain(ctx, 1); n != 0 || err != nil {
		t.Fatalf("retried too soon, count=%d err=%v", n, err)
	}
	pending, err := store.Pending(ctx, 1, now.Add(time.Hour))
	if err != nil || len(pending) != 1 || pending[0].Attempts != 1 || pending[0].Usage.AppKey != u.AppKey || pending[0].Usage.OperationID != u.OperationID {
		t.Fatalf("failed to retain original event, err=%v", err)
	}
	var mutations int
	if err := db.QueryRow("SELECT (SELECT count(*) FROM usage_records)+(SELECT count(*) FROM direct_usage_receipts)").Scan(&mutations); err != nil || mutations != 0 {
		t.Fatalf("unverified app created records=%d err=%v", mutations, err)
	}
}
