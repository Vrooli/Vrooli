package commerce

import (
	"context"
	"testing"

	entitlementclient "github.com/vrooli/vrooli/packages/entitlementclient-go"
)

func TestSupporterStandingPostgresFollowsPaymentRefundAndPlan(t *testing.T) {
	ctx := context.Background()
	db, _ := newCommercePostgres(t)
	for _, statement := range []string{
		`INSERT INTO checkout_sessions(session_id,customer_email,status,session_type) VALUES ('cs_support','buyer@example.test','complete','supporter_contribution')`,
		`INSERT INTO stripe_webhook_events(stripe_event_id,livemode,event_type,stripe_object_id,payload_sha256,status) VALUES ('evt_paid',false,'checkout.session.completed','cs_support',repeat('a',64),'processed')`,
		`INSERT INTO stripe_checkout_payment_evidence(stripe_event_id,amount_minor,currency,payment_intent_id) VALUES ('evt_paid',500,'usd','pi_support')`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	service := NewService(db, testPlanCatalog{}, Runtime{})
	webhook := &StripeWebhookService{db: db}
	standing := func(rank int32, status string) string {
		t.Helper()
		got, err := service.supporterStanding(ctx, "buyer@example.test", status, rank)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := standing(0, "inactive"); got != entitlementclient.SupporterBySupport {
		t.Fatalf("after payment: %q", got)
	}
	for name, event := range map[string]map[string]interface{}{
		"partial refund": {"payment_intent": "pi_support", "refunded": false},
		"open dispute":   {"payment_intent": "pi_support", "status": "needs_response"},
	} {
		kind := "charge.refunded"
		if _, dispute := event["status"]; dispute {
			kind = "charge.dispute.closed"
		}
		handled, err := webhook.withdrawOneTimePurchase(ctx, kind, event, false)
		if err != nil || !handled || standing(0, "inactive") != entitlementclient.SupporterBySupport {
			t.Fatalf("%s must keep support: handled=%v err=%v", name, handled, err)
		}
	}
	full := map[string]interface{}{"payment_intent": "pi_support", "refunded": true}
	if handled, err := webhook.withdrawOneTimePurchase(ctx, "charge.refunded", full, true); err != nil || handled {
		t.Fatalf("other payment mode must not match: handled=%v err=%v", handled, err)
	}
	if handled, err := webhook.withdrawOneTimePurchase(ctx, "charge.refunded", full, false); err != nil || !handled {
		t.Fatalf("full refund: handled=%v err=%v", handled, err)
	}
	if got := standing(0, "inactive"); got != "" {
		t.Fatalf("after refund: %q", got)
	}
	if got := standing(2, "active"); got != entitlementclient.SupporterByPlan {
		t.Fatalf("paid plan: %q", got)
	}
	if got := standing(2, "canceled"); got != "" {
		t.Fatalf("canceled plan: %q", got)
	}
	if got := standing(0, "active"); got != "" {
		t.Fatalf("free plan: %q", got)
	}
}
