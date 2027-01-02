package commerce

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
)

// The subscription period identifies the grant even when Stripe delivers
// different events for the same invoice. Only the checkout-bound wallet owns it.
func (s *StripeWebhookService) grantInvoiceCredits(ctx context.Context, invoice map[string]any, live, hasMode bool) error {
	reason := invoice["billing_reason"]
	if reason != "subscription_create" && reason != "subscription_cycle" {
		return nil
	}
	price := s.extractInvoicePriceID(invoice)
	if price == "" || s.planService == nil {
		return nil
	}
	plan, err := s.planService.GetPlanByPriceID(price)
	if err != nil || plan.GetMonthlyIncludedCredits() <= 0 {
		return nil
	}
	bundle, err := s.planService.GetBundleProduct()
	if err != nil {
		return err
	}
	environment := "test"
	if live {
		environment = "production"
	}
	if !hasMode || bundle.GetEnvironment() != environment || !bundle.GetMetadata()["subscription_credits"].GetBoolValue() ||
		plan.Kind != shared.PlanKind_PLAN_KIND_SUBSCRIPTION || plan.BillingInterval != shared.BillingInterval_BILLING_INTERVAL_MONTH {
		return errors.New("included credits require an enabled monthly catalog in the matching Stripe mode")
	}
	id := stripeReference(invoice["id"])
	sub := stripeInvoiceSubscription(invoice)
	customer := stripeReference(invoice["customer"])
	currency, _ := invoice["currency"].(string)
	paid := stripeAmount(invoice["amount_paid"])
	lines, _ := invoice["lines"].(map[string]any)
	data, _ := lines["data"].([]any)
	if id == "" || sub == "" || customer == "" || invoice["status"] != "paid" || invoice["paid_out_of_band"] == true || paid <= 0 || !strings.EqualFold(currency, plan.Currency) || len(data) != 1 || lines["has_more"] == true {
		return errors.New("expected one settled subscription invoice line")
	}
	line, _ := data[0].(map[string]any)
	period, _ := line["period"].(map[string]any)
	start := stripeAmount(period["start"])
	if start <= 0 || stripeAmount(period["end"]) <= start || line["proration"] == true || stripeAmount(line["amount"]) != plan.AmountCents || paid < plan.AmountCents {
		return errors.New("subscription credit period or payment does not match catalog")
	}
	payment := stripeReference(invoice["payment_intent"])
	charge := stripeReference(invoice["charge"])
	if payment == "" && charge == "" {
		payment, err = s.invoicePayment(ctx, id, paid)
		if err != nil {
			return err
		}
	}
	var account, email string
	err = s.db.QueryRowContext(ctx, `SELECT business_account_id,customer_email FROM subscriptions
 WHERE subscription_id=$1 AND customer_id=$2 AND price_id=$3 AND source='stripe'
 AND business_account_id IS NOT NULL AND business_account_id<>''`, sub, customer, price).Scan(&account, &email)
	if err != nil {
		return fmt.Errorf("await checkout account binding for paid invoice: %w", err)
	}
	key := fmt.Sprintf("subscription:%s:%s:%d", environment, sub, start)
	return NewCreditWalletService(s.db).AddCreditsForBusinessAccountContext(ctx, account, email, plan.MonthlyIncludedCredits, "subscription", "stripe", key, map[string]any{
		"invoice_id": id, "subscription_id": sub, "price_id": price, "livemode": live, "payment_intent_id": payment, "charge_id": charge,
		"paid_amount_minor": paid, "paid_currency": currency,
	})
}

// Newer Stripe invoices expose the PaymentIntent via Invoice Payments.
// Retain it so the existing refund and dispute paths can find the funding lot.
func (s *StripeWebhookService) invoicePayment(ctx context.Context, id string, paid int64) (string, error) {
	if s.provider == nil {
		return "", errors.New("missing invoice payment provider")
	}
	raw, err := s.provider.Request(ctx, http.MethodGet, "/v1/invoice_payments?invoice="+url.QueryEscape(id)+"&status=paid", nil, "")
	if err != nil {
		return "", err
	}
	var list struct {
		More bool `json:"has_more"`
		Data []struct {
			Invoice string
			Amount  int64 `json:"amount_paid"`
			Payment struct {
				Intent string `json:"payment_intent"`
			}
		}
	}
	if json.Unmarshal(raw, &list) != nil || list.More || len(list.Data) != 1 || list.Data[0].Invoice != id || list.Data[0].Amount != paid || list.Data[0].Payment.Intent == "" {
		return "", errors.New("cannot attribute paid invoice to a single Stripe payment")
	}
	return list.Data[0].Payment.Intent, nil
}
