package commerce

import (
	"database/sql"
	"errors"
	"testing"
)

func webhookReceiptDatabase(t *testing.T) *sql.DB {
	t.Helper()
	open := reconciliationFixture(t, "lpbs_webhook_receipts_test")
	db := open()
	if _, err := db.Exec(OperationsSchema()); err != nil {
		t.Fatalf("apply isolated webhook schema: %v", err)
	}
	return db
}

func TestStripeWebhookReceiptStaleProcessingReclaimUsesDatabaseClock(t *testing.T) {
	db := webhookReceiptDatabase(t)
	ctx := t.Context()
	service := &StripeWebhookService{db: db}
	body := []byte(`{"id":"evt_stale","type":"future.event","data":{"object":{"id":"obj_stale"}}}`)
	firstClaim, claimed, err := service.beginWebhookReceipt(ctx, "evt_stale", "future.event", "obj_stale", false, body, nil)
	if err != nil || !claimed {
		t.Fatalf("initial claim = %t, %v", claimed, err)
	}
	if _, err := db.Exec(`UPDATE stripe_webhook_events SET last_seen_at='2000-01-01 00:00:00' WHERE stripe_event_id='evt_stale'`); err != nil {
		t.Fatal(err)
	}
	secondClaim, claimed, err := service.beginWebhookReceipt(ctx, "evt_stale", "future.event", "obj_stale", false, body, nil)
	if err != nil || !claimed || secondClaim == firstClaim {
		t.Fatalf("stale processing reclaim = %t, token_changed=%t, err=%v", claimed, secondClaim != firstClaim, err)
	}
	if err := service.finishWebhookReceipt(ctx, "evt_stale", firstClaim, nil); !errors.Is(err, ErrStripeWebhookReceiptClaimLost) {
		t.Fatalf("old claim finish = %v; want claim lost", err)
	}
	if err := service.finishWebhookReceipt(ctx, "evt_stale", secondClaim, nil); err != nil {
		t.Fatalf("new claim finish = %v", err)
	}
}

func TestPaymentReconciliationWaitsForCommittedWebhook(t *testing.T) {
	db := webhookReceiptDatabase(t)
	if _, err := db.Exec(FinancialSchema()); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	service := &StripeWebhookService{db: db}
	state, err := NewSQLPaymentReconciliationStateStore(db)
	if err != nil {
		t.Fatal(err)
	}
	event, err := decodeStripeReconciliationEvent([]byte(`{"id":"evt_busy","created":101,"livemode":false,"type":"future.event","data":{"object":{"id":"obj_busy"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	claim, claimed, err := service.beginWebhookReceipt(ctx, event.Cursor.EventID, event.Type, event.ObjectID, false, event.Payload, nil)
	if err != nil || !claimed {
		t.Fatalf("claim: %v", err)
	}
	runner := PaymentReconciliationRunner{State: state, Source: &fixedPaymentReconciliationSource{events: []PaymentReconciliationEvent{event}}, Processor: StripeWebhookReconciliationProcessor{Webhook: service}}
	report, err := runner.RunOnce(ctx)
	if !errors.Is(err, ErrStripeWebhookReceiptBusy) || report.HasCursor || report.Replayed != 0 {
		t.Fatalf("in-progress receipt counted as completed: %+v, %v", report, err)
	}
	// Simulate loss of the original handler and restart the scheduler.
	if _, err := db.Exec(`UPDATE stripe_webhook_events SET last_seen_at=NOW()-interval '1 hour' WHERE stripe_event_id='evt_busy'`); err != nil {
		t.Fatal(err)
	}
	runner.State, err = NewSQLPaymentReconciliationStateStore(db)
	if err != nil {
		t.Fatal(err)
	}
	report, err = runner.RunOnce(ctx)
	if err != nil || report.Applied != 1 || report.Cursor.EventID != "evt_busy" {
		t.Fatalf("failed to recover handoff: %+v, %v", report, err)
	}
	if err := service.finishWebhookReceipt(ctx, event.Cursor.EventID, claim, nil); !errors.Is(err, ErrStripeWebhookReceiptClaimLost) {
		t.Fatalf("abandoned worker retained claim: %v", err)
	}
	var attempts int
	if err := db.QueryRow("SELECT attempts FROM stripe_webhook_events WHERE status='processed' AND stripe_event_id='evt_busy'").Scan(&attempts); err != nil || attempts != 2 {
		t.Fatalf("attempts=%d err=%v", attempts, err)
	}
}
