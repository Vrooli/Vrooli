package main

import (
	"context"
	"fmt"
	"strings"

	"landing-page-business-suite-api/internal/commerce"
	"landing-page-business-suite-api/internal/envx"
	"landing-page-business-suite-api/internal/logx"

	lpbsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
)

// StripePriceInfo is the legacy API projection for typed price verification.
type StripePriceInfo struct {
	ID          string `json:"id"`
	LookupKey   string `json:"lookup_key,omitempty"`
	Currency    string `json:"currency"`
	AmountCents int64  `json:"amount_cents"`
	Interval    string `json:"interval,omitempty"`
	Active      bool   `json:"active"`
	ProductName string `json:"product_name,omitempty"`
}

func (s *StripeService) checkoutService() *commerce.CheckoutService { return s.checkoutWithTax(nil) }
func (s *StripeService) checkoutWithTax(tax commerce.CheckoutTax) *commerce.CheckoutService {
	return commerce.NewCheckoutService(commerce.CheckoutServiceOptions{Tax: tax, Store: s.db, Plans: s.planService, Requester: stripeCouponRequester{service: s}, IntroOffers: s.introOfferService(), IntroCoupon: s.introCouponForTier, PublicKey: s.publishableKey, Log: logx.Info})
}

func (s *StripeService) introCouponForTier(tier string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.introCouponConfig.GetCouponForTier(tier)
}

func (s *StripeService) publishableKey() string { return s.getConfig().publishableKey }

func (s *StripeService) VerifyStripePriceTyped(key string) (*StripePriceInfo, error) {
	result, err := s.VerifyStripePrice(key)
	if err != nil {
		return nil, err
	}
	return &StripePriceInfo{ID: result["id"].(string), LookupKey: result["lookup_key"].(string), Currency: result["currency"].(string), AmountCents: result["amount_cents"].(int64), Interval: result["interval"].(string), Active: result["active"].(bool), ProductName: result["product"].(string)}, nil
}

func (s *StripeService) resolveStripePriceID(key string) (string, error) {
	return s.checkoutService().ResolvePriceID(context.Background(), key)
}

func (s *StripeService) VerifyStripePrice(key string) (map[string]interface{}, error) {
	resolved, err := s.resolveStripePriceID(key)
	if err != nil {
		return nil, err
	}
	price, err := s.FetchStripePriceDetails(context.Background(), resolved)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{"id": price.PriceID, "lookup_key": price.LookupKey, "currency": price.Currency, "amount_cents": price.AmountCents, "interval": price.Interval, "active": price.Active, "product": price.ProductName}, nil
}

// CreateCheckoutSession keeps the established service contract while the
// commerce package owns the provider-neutral workflow.
// [REQ:STRIPE-ROUTES] POST /api/checkout/create endpoint
func (s *StripeService) CreateCheckoutSession(priceID, successURL, cancelURL, customerEmail string) (*lpbsv1.CheckoutSession, error) {
	return s.checkoutService().Create(context.Background(), priceID, successURL, cancelURL, customerEmail)
}

// CreateCheckoutSessionContext preserves request-scoped storage routing for
// the public checkout path. Background callers use CreateCheckoutSession.
func (s *StripeService) CreateCheckoutSessionContext(ctx context.Context, priceID, successURL, cancelURL, customerEmail string) (*lpbsv1.CheckoutSession, error) {
	return s.checkoutService().Create(ctx, priceID, successURL, cancelURL, customerEmail)
}

// CreateCheckoutSessionWithAttributionContext is the public checkout path. The
// item carries the customer's chosen amount for a variable-amount plan.
func (s *StripeService) CreateCheckoutSessionWithAttributionContext(ctx context.Context, item commerce.CheckoutItem, successURL, cancelURL, customerEmail string, attribution commerce.Attribution) (*lpbsv1.CheckoutSession, error) {
	return s.checkoutService().CreateWithAttribution(ctx, item, successURL, cancelURL, customerEmail, attribution)
}

// CreateTestOutcomeCheckoutSession is an internal-only path for the Test Genie
// payment replay. It uses the same checkout service as customer requests and
// adds correlation metadata only when both the host and Stripe key are test
// mode. The public handlers never call this method.
func (s *StripeService) CreateTestOutcomeCheckoutSession(ctx context.Context, priceID, successURL, cancelURL, customerEmail, runID, outcome string) (*lpbsv1.CheckoutSession, error) {
	if s == nil || !stripeOutcomeEnvironmentAllowed(runtimeEnvironment()) || !strings.EqualFold(strings.TrimSpace(envx.Get("STRIPE_MODE")), "test") {
		return nil, fmt.Errorf("test outcome checkout is restricted to explicit Stripe test targets")
	}
	config := s.getConfig()
	if !strings.HasPrefix(config.secretKey, "sk_test_") && !strings.HasPrefix(config.secretKey, "rk_test_") {
		return nil, fmt.Errorf("test outcome checkout requires an authority-resolved Stripe test key")
	}
	// Tax rehearsal is opt-in and confined to the guarded test checkout.
	var tax commerce.CheckoutTax
	if envx.Get("LPBS_TEST_CHECKOUT_TAX") == "stripe" {
		tax = commerce.StripeAutomaticTax{}
	}
	return s.checkoutWithTax(tax).CreateWithAttribution(ctx, commerce.CheckoutItem{PriceID: priceID}, successURL, cancelURL, customerEmail, commerce.Attribution{
		StripeTestRunID: runID, StripeTestOutcome: outcome,
	})
}

// CreateCheckoutSessionForBusinessAccount binds a checkout to the explicitly
// authorized LPBS commercial account selected by the caller.
func (s *StripeService) CreateCheckoutSessionForBusinessAccount(priceID, successURL, cancelURL, customerEmail, businessAccountID string) (*lpbsv1.CheckoutSession, error) {
	return s.checkoutService().CreateForBusinessAccount(context.Background(), priceID, successURL, cancelURL, customerEmail, businessAccountID)
}

// CreateCheckoutSessionForBusinessAccountContext is the request-scoped variant
// used by authenticated billing calls, including explicit test-mode requests.
func (s *StripeService) CreateCheckoutSessionForBusinessAccountContext(ctx context.Context, priceID, successURL, cancelURL, customerEmail, businessAccountID string) (*lpbsv1.CheckoutSession, error) {
	return s.checkoutService().CreateForBusinessAccount(ctx, priceID, successURL, cancelURL, customerEmail, businessAccountID)
}

func (s *StripeService) CreateCheckoutSessionForBusinessAccountWithAttributionContext(ctx context.Context, item commerce.CheckoutItem, successURL, cancelURL, customerEmail, businessAccountID string, attribution commerce.Attribution) (*lpbsv1.CheckoutSession, error) {
	return s.checkoutService().CreateForBusinessAccountWithAttribution(ctx, item, successURL, cancelURL, customerEmail, businessAccountID, attribution)
}

// ConfirmCheckout asks Stripe about the checkout a buyer just returned from.
func (s *StripeService) ConfirmCheckout(ctx context.Context, sessionID string) error {
	if s == nil || !s.getConfig().hasSecret {
		return nil
	}
	return s.checkouts.ConfirmSession(ctx, sessionID)
}

// ConfirmBuyerCheckouts asks Stripe about one buyer's open checkouts.
func (s *StripeService) ConfirmBuyerCheckouts(ctx context.Context, email, businessAccountID string) error {
	if s == nil || !s.getConfig().hasSecret {
		return nil
	}
	return s.checkouts.ConfirmBuyer(ctx, email, businessAccountID)
}

// ConfirmDueCheckouts is one round of the quiet regular check.
func (s *StripeService) ConfirmDueCheckouts(ctx context.Context) error {
	if s == nil || !s.getConfig().hasSecret {
		return nil
	}
	return s.checkouts.ConfirmDue(ctx)
}

// PaymentQuestionRefusal says, for the owner, that Stripe will not answer about
// payments with this key. It is learned from a question already asked.
func (s *StripeService) PaymentQuestionRefusal() string {
	if s == nil || s.checkouts == nil {
		return ""
	}
	return s.checkouts.Refusal()
}

// ReconcileCheckoutFees only inspects the configured bundle and key mode.
// Unknown modes cannot select either test or live receipts.
func (s *StripeService) ReconcileCheckoutFees(ctx context.Context) error {
	if s == nil || s.planService == nil {
		return nil
	}
	cfg := s.getConfig()
	mode := commerce.StripeKeyMode(cfg.secretKey)
	if !cfg.hasSecret || mode == "" {
		return nil
	}
	return s.webhookService().ReconcileCheckoutFees(ctx, s.planService.BundleKey(), mode == "live")
}
