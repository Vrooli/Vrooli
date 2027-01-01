package commerce

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestMonthlyCreditInvoices(t *testing.T) {
	db, _ := newCommercePostgres(t)
	// A live catalog can change mode, product and price. Exercise a fixed
	// test account and the exact invoice amount used below.
	const price = "price_monthly_fixture"
	bundle := testBundle("business_suite", "test")
	bundle.Metadata = map[string]any{"subscription_credits": true}
	plans := createTestPlanService(t, bundle, []planFileFormat{{
		StripePriceID: price, PlanName: "Aquila", PlanTier: "pro", Kind: "subscription",
		BillingInterval: "month", Currency: "usd", AmountCents: 1000, MonthlyIncludedCredits: 7_000_000,
		DisplayEnabled: true,
	}})
	svc := StripeWebhookService{db: db, planService: plans}
	invoice := func(period int) map[string]any {
		return map[string]any{"id": fmt.Sprintf("in_%d", period), "customer": "cus_fixture", "payment_intent": fmt.Sprintf("pi_%d", period), "subscription": "sub_fixture", "currency": "usd", "amount_paid": float64(1000), "status": "paid", "billing_reason": "subscription_cycle",
			"lines": map[string]any{"data": []any{map[string]any{"amount": float64(1000), "pricing": map[string]any{"price_details": map[string]any{"price": price}}, "period": map[string]any{"start": float64(period), "end": float64(period + 1)}}}}}
	}
	apply := func(i map[string]any) error { return svc.grantInvoiceCredits(t.Context(), i, false, true) }
	first := invoice(1)
	first["billing_reason"] = "subscription_create"
	if apply(first) == nil {
		t.Fatal("unbound payment must retry")
	}
	if _, err := db.Exec("INSERT INTO subscriptions(subscription_id,customer_id,customer_email,business_account_id,status,price_id,bundle_key) VALUES('sub_fixture','cus_fixture','owner@example.com','acct_fixture','active',$1,'business_suite')", price); err != nil {
		t.Fatal(err)
	}
	if err := apply(first); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if err := apply(invoice(2)); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	for field, value := range map[string]any{"amount_paid": float64(0), "customer": "other", "status": "open", "currency": "eur", "paid_out_of_band": true} {
		bad := invoice(3)
		bad[field] = value
		if apply(bad) == nil {
			t.Errorf("accepted %s", field)
		}
	}
	if svc.grantInvoiceCredits(t.Context(), invoice(3), true, true) == nil {
		t.Fatal("accepted live event")
	}
	var count int
	var total int64
	if err := db.QueryRow("SELECT COUNT(*),SUM(remaining) FROM credit_funding_lots WHERE business_account_id='acct_fixture' AND source_kind='subscription' AND provider='stripe'").Scan(&count, &total); err != nil || count != 2 || total != 14000000 {
		t.Fatalf("lots=%d total=%d err=%v", count, total, err)
	}

	accounts := NewService(db, plans, Runtime{})
	checkAccess := func(want bool) {
		t.Helper()
		eligible, err := accounts.SubscribedBefore(t.Context(), "owner@example.com", "business_suite", time.Now().Add(time.Hour))
		if err != nil || eligible != want {
			t.Fatalf("withdrawal access=%v want %v, err=%v", eligible, want, err)
		}
		snapshot, err := accounts.subscriptions(t.Context(), "owner@example.com", "acct_fixture")
		if err != nil || (len(snapshot.active) > 0) != want {
			t.Fatalf("want access=%v got %d active subscriptions, err=%v", want, len(snapshot.active), err)
		}
	}
	checkAccess(true)
	refund := map[string]any{"id": "ch_fixture", "payment_intent": "pi_1", "amount_refunded": float64(1000)}
	if err := svc.handleFundingReversal(t.Context(), "evt_refund", "charge.refunded", refund, false); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT SUM(remaining) FROM credit_funding_lots WHERE business_account_id='acct_fixture'").Scan(&total); err != nil || total != 7000000 {
		t.Fatalf("refund left %d credits: %v", total, err)
	}
	checkAccess(true)
	refund["id"] = "ch_current"
	refund["payment_intent"] = "pi_2"
	refund["amount_refunded"] = float64(200)
	if err := svc.handleFundingReversal(t.Context(), "evt_partial", "charge.refunded", refund, false); err != nil {
		t.Fatal(err)
	}
	checkAccess(true)
	refund["amount_refunded"] = float64(1000)
	if err := svc.handleFundingReversal(t.Context(), "evt_current", "charge.refunded", refund, false); err != nil {
		t.Fatal(err)
	}
	checkAccess(false)
	if err := apply(invoice(3)); err != nil {
		t.Fatal(err)
	}
	checkAccess(true)
}

func TestSubscriptionInvoicePaymentLookup(t *testing.T) {
	provider := &stripeCouponRequesterFake{response: `{"data":[{"invoice":"in_test","amount_paid":1000,"payment":{"payment_intent":"pi_1"}}]}`}
	svc := StripeWebhookService{provider: provider}
	payment, err := svc.invoicePayment(t.Context(), "in_test", 1000)
	if err != nil || payment != "pi_1" || provider.path != "/v1/invoice_payments?invoice=in_test&status=paid" {
		t.Fatalf("payment=%s path=%s err=%v", payment, provider.path, err)
	}
	if _, err := svc.invoicePayment(t.Context(), "in_other", 1000); err == nil {
		t.Fatal("accepted payment for another invoice")
	}
}
