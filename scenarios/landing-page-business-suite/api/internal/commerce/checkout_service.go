package commerce

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	lpbsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	checkoutSessionSubscription = "subscription"
	checkoutSessionCredits      = "credits_topup"
	checkoutSessionContribution = "supporter_contribution"
	checkoutSessionHousehold    = "household_license"
)

// ErrIncludedCreditsRequireAccount marks a checkout for a plan that grants
// included credits but carries no authenticated business account. Such a plan
// cannot be sold account-less, so the caller must sign in and select an account
// rather than see the request reported as an internal server failure.
var ErrIncludedCreditsRequireAccount = errors.New("select an authenticated account for included credits")

// CheckoutService owns normalized checkout construction, customer identity
// reuse, coupon selection, provider session creation, and durable local
// session recording. API composition supplies provider access and public-key
// presentation data through narrow callbacks.
type CheckoutService struct {
	tax         CheckoutTax
	store       StripeStore
	plans       *PlanService
	requester   StripeRequester
	introOffers *IntroOfferService
	introCoupon func(string) string
	publicKey   func() string
	logf        func(string, map[string]interface{})
}

type CheckoutServiceOptions struct {
	Tax         CheckoutTax
	Store       StripeStore
	Plans       *PlanService
	Requester   StripeRequester
	IntroOffers *IntroOfferService
	IntroCoupon func(string) string
	PublicKey   func() string
	Log         func(string, map[string]interface{})
}

type Attribution struct {
	VisitorID, SessionID, VariantSlug, LandingPath, DeviceClass, UTMSource, UTMMedium, UTMCampaign, ReferrerKind, CountryCode string
	StripeTestRunID, StripeTestOutcome                                                                                        string
}

// CheckoutItem selects what a checkout sells. AmountCents is the customer's
// chosen amount for a variable-amount plan and must be zero for a fixed price.
type CheckoutItem struct {
	PriceID     string
	AmountCents int64
}

// requestedAmountMetadataKey carries a variable top-up's server-validated
// amount on the provider session and the local checkout record so settlement
// can prove the paid total is the amount the customer chose.
const requestedAmountMetadataKey = "requested_amount_cents"

func NewCheckoutService(options CheckoutServiceOptions) *CheckoutService {
	return &CheckoutService{tax: options.Tax, store: options.Store, plans: options.Plans, requester: options.Requester, introOffers: options.IntroOffers, introCoupon: options.IntroCoupon, publicKey: options.PublicKey, logf: options.Log}
}

func (s *CheckoutService) Create(ctx context.Context, priceID, successURL, cancelURL, customerEmail string) (*lpbsv1.CheckoutSession, error) {
	return s.create(ctx, CheckoutItem{PriceID: priceID}, successURL, cancelURL, customerEmail, "", Attribution{})
}

func (s *CheckoutService) CreateWithAttribution(ctx context.Context, item CheckoutItem, successURL, cancelURL, customerEmail string, attribution Attribution) (*lpbsv1.CheckoutSession, error) {
	return s.create(ctx, item, successURL, cancelURL, customerEmail, "", attribution)
}

// CreateForBusinessAccount binds the provider checkout to one LPBS business
// account. Membership validation belongs to the authenticated API boundary;
// this service only propagates the already-authorized commercial subject into
// provider metadata and the durable local checkout projection.
func (s *CheckoutService) CreateForBusinessAccount(ctx context.Context, priceID, successURL, cancelURL, customerEmail, businessAccountID string) (*lpbsv1.CheckoutSession, error) {
	return s.create(ctx, CheckoutItem{PriceID: priceID}, successURL, cancelURL, customerEmail, businessAccountID, Attribution{})
}

func (s *CheckoutService) CreateForBusinessAccountWithAttribution(ctx context.Context, item CheckoutItem, successURL, cancelURL, customerEmail, businessAccountID string, attribution Attribution) (*lpbsv1.CheckoutSession, error) {
	return s.create(ctx, item, successURL, cancelURL, customerEmail, businessAccountID, attribution)
}

func (s *CheckoutService) create(ctx context.Context, item CheckoutItem, successURL, cancelURL, customerEmail, businessAccountID string, attribution Attribution) (*lpbsv1.CheckoutSession, error) {
	priceID := strings.TrimSpace(item.PriceID)
	if s.plans == nil || s.store == nil || s.requester == nil {
		return nil, fmt.Errorf("checkout dependencies unavailable")
	}
	customerEmail = normalizeEmail(customerEmail)
	if businessAccountID != "" {
		tx, err := s.store.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		err = checkFundingPurchaseBlock(ctx, tx, businessAccountID)
		_ = tx.Rollback()
		if err != nil {
			return nil, err
		}
	}
	plan, err := s.plans.GetPlanByPriceID(priceID)
	if err != nil {
		return nil, fmt.Errorf("price %s not found: %w", priceID, err)
	}
	if plan.Kind == shared.PlanKind_PLAN_KIND_HOUSEHOLD_LICENSE {
		if !plan.DisplayEnabled {
			return nil, fmt.Errorf("household license is no longer offered")
		}
		if _, err := householdFeatures(plan); err != nil {
			return nil, err
		}
	}
	if plan.GetMonthlyIncludedCredits() > 0 && businessAccountID == "" {
		return nil, ErrIncludedCreditsRequireAccount
	}
	amount, err := ResolveCheckoutAmount(plan, item.AmountCents)
	if err != nil {
		return nil, err
	}
	lineItem, resolvedPriceID, err := s.lineItem(ctx, plan, amount)
	if err != nil {
		return nil, err
	}
	if successURL == "" {
		successURL = "/success"
	}
	if cancelURL == "" {
		cancelURL = "/cancel"
	}
	mode, kind, sessionType := checkoutShape(plan)
	values := url.Values{"mode": {mode}, "success_url": {successURL}, "cancel_url": {cancelURL}, "line_items[0][quantity]": {"1"}, "metadata[bundle_key]": {plan.BundleKey}, "metadata[plan_tier]": {plan.PlanTier}}
	if app := singleOfferApp(plan); app != "" {
		values.Set("metadata[app_key]", app)
		values.Set("metadata[shop]", "website")
	}
	for key, value := range lineItem {
		values.Set(key, value)
	}
	if plan.IsVariableAmount {
		values.Set("metadata["+requestedAmountMetadataKey+"]", strconv.FormatInt(amount, 10))
	}
	if attribution.StripeTestRunID != "" || attribution.StripeTestOutcome != "" {
		if !strings.HasPrefix(attribution.StripeTestRunID, "py1-") || !stripeTestOutcomeNameAllowed(attribution.StripeTestOutcome) {
			return nil, fmt.Errorf("invalid Stripe test outcome metadata")
		}
		values.Set("metadata[lpbs_py1_test_run_id]", attribution.StripeTestRunID)
		values.Set("metadata[lpbs_py1_test_outcome]", attribution.StripeTestOutcome)
		if mode == "subscription" {
			values.Set("subscription_data[metadata][lpbs_py1_test_run_id]", attribution.StripeTestRunID)
			values.Set("subscription_data[metadata][lpbs_py1_test_outcome]", attribution.StripeTestOutcome)
		}
	}
	businessAccountID = strings.TrimSpace(businessAccountID)
	if businessAccountID != "" {
		values.Set("metadata[business_account_id]", businessAccountID)
		if mode == "subscription" {
			values.Set("subscription_data[metadata][business_account_id]", businessAccountID)
		}
	}
	if customerEmail != "" {
		values.Set("customer_email", customerEmail)
		values.Set("metadata[user_identity]", customerEmail)
	}
	customerID, err := NewAccountLinkService(s.store).LookupCheckoutCustomer(ctx, customerEmail, businessAccountID)
	if err != nil {
		return nil, err
	}
	if customerID != "" {
		values.Del("customer_email")
		values.Set("customer", customerID)
	}
	if s.tax != nil && mode == "subscription" {
		s.tax.Configure(values, customerID != "")
	}
	appliedCoupon := s.applyCoupon(ctx, values, plan, resolvedPriceID, customerEmail, mode)
	body, err := s.requester.Request(ctx, http.MethodPost, "/v1/checkout/sessions", strings.NewReader(values.Encode()), "application/x-www-form-urlencoded")
	if err != nil {
		return nil, fmt.Errorf("create checkout for price %s: %w", priceID, err)
	}
	var response stripeCheckoutResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("decode stripe response: %w", err)
	}
	if sessionType == checkoutSessionHousehold && (response.AmountTotal != amount || !strings.EqualFold(response.Currency, plan.Currency) || response.Mode != "payment" || response.Status != "open") {
		return nil, fmt.Errorf("unexpected provider checkout for household license")
	}
	if !plan.IsVariableAmount && response.AmountTotal != 0 {
		amount = response.AmountTotal
	}
	if err := s.record(ctx, response, priceID, sessionType, amount, plan, appliedCoupon, businessAccountID, attribution); err != nil {
		return nil, err
	}
	publicKey := ""
	if s.publicKey != nil {
		publicKey = s.publicKey()
	}
	return &lpbsv1.CheckoutSession{SessionId: response.ID, SessionKind: kind, Status: lpbsv1.CheckoutSessionStatus_CHECKOUT_SESSION_STATUS_OPEN, Url: response.URL, PublishableKey: publicKey, CustomerEmail: response.CustomerEmail, StripePriceId: priceID, AmountCents: amount, Currency: plan.Currency, SuccessUrl: successURL, CancelUrl: cancelURL, CreatedAt: timestamppb.Now()}, nil
}

// lineItem prices the single checkout line. A fixed plan references its
// provider price; a variable plan is priced by the server on the bundle
// product so the customer cannot change the amount on the provider's page.
func (s *CheckoutService) lineItem(ctx context.Context, plan *PlanOption, amount int64) (map[string]string, string, error) {
	if !plan.IsVariableAmount {
		resolvedPriceID, err := s.ResolvePriceID(ctx, plan.StripePriceId)
		if err != nil {
			return nil, "", fmt.Errorf("resolve price %s: %w", plan.StripePriceId, err)
		}
		return map[string]string{"line_items[0][price]": resolvedPriceID}, resolvedPriceID, nil
	}
	if plan.Kind != shared.PlanKind_PLAN_KIND_CREDITS_TOPUP {
		return nil, "", fmt.Errorf("%w: variable amounts are only sold as credit top-ups", ErrInvalidPurchaseAmount)
	}
	bundle, err := s.plans.GetBundleProduct()
	if err != nil {
		return nil, "", err
	}
	if bundle == nil || strings.TrimSpace(bundle.StripeProductId) == "" {
		return nil, "", fmt.Errorf("bundle product not configured for variable credit top-up")
	}
	return map[string]string{
		"line_items[0][price_data][currency]":    strings.ToLower(plan.Currency),
		"line_items[0][price_data][product]":     strings.TrimSpace(bundle.StripeProductId),
		"line_items[0][price_data][unit_amount]": strconv.FormatInt(amount, 10),
	}, "", nil
}

type stripeCheckoutResponse struct {
	LiveMode      bool   `json:"livemode"`
	Currency      string `json:"currency"`
	Mode          string `json:"mode"`
	ID            string `json:"id"`
	URL           string `json:"url"`
	Status        string `json:"status"`
	Subscription  string `json:"subscription"`
	Customer      string `json:"customer"`
	CustomerEmail string `json:"customer_email"`
	AmountTotal   int64  `json:"amount_total"`
}

func checkoutShape(plan *PlanOption) (string, lpbsv1.SessionKind, string) {
	if plan.Kind == shared.PlanKind_PLAN_KIND_CREDITS_TOPUP {
		return "payment", lpbsv1.SessionKind_SESSION_KIND_CREDITS_TOPUP, checkoutSessionCredits
	}
	if plan.Kind == shared.PlanKind_PLAN_KIND_HOUSEHOLD_LICENSE {
		return "payment", lpbsv1.SessionKind_SESSION_KIND_HOUSEHOLD_LICENSE, checkoutSessionHousehold
	}
	if plan.Kind == shared.PlanKind_PLAN_KIND_SUPPORTER_CONTRIBUTION {
		return "payment", lpbsv1.SessionKind_SESSION_KIND_SUPPORTER_CONTRIBUTION, checkoutSessionContribution
	}
	return "subscription", lpbsv1.SessionKind_SESSION_KIND_SUBSCRIPTION, checkoutSessionSubscription
}

func (s *CheckoutService) applyCoupon(ctx context.Context, values url.Values, plan *PlanOption, resolvedPriceID, email, mode string) string {
	if mode != "subscription" || email == "" || s.introOffers == nil {
		return ""
	}
	if couponID := s.plans.GetCouponForPlan(resolvedPriceID); couponID != "" {
		eligible, err := s.introOffers.Eligible(ctx, email)
		if err != nil {
			s.log("coupon_eligibility_check_failed", map[string]interface{}{"email": email, "error": err.Error()})
			return ""
		}
		if !eligible {
			return ""
		}
		values.Set("discounts[0][coupon]", couponID)
		values.Set("metadata[coupon_applied]", couponID)
		values.Set("metadata[coupon_source]", "plan_mapping")
		s.log("plan_coupon_applying", map[string]interface{}{"level": "info", "email": email, "coupon_id": couponID, "price_id": resolvedPriceID, "source": "plan_mapping"})
		return couponID
	}
	if plan.BillingInterval != shared.BillingInterval_BILLING_INTERVAL_MONTH || s.introCoupon == nil {
		return ""
	}
	eligible, err := s.introOffers.Eligible(ctx, email)
	if err != nil {
		s.log("intro_eligibility_check_failed", map[string]interface{}{"email": email, "error": err.Error()})
		return ""
	}
	if !eligible {
		return ""
	}
	couponID := s.introCoupon(plan.PlanTier)
	if couponID == "" {
		return ""
	}
	values.Set("discounts[0][coupon]", couponID)
	values.Set("metadata[intro_coupon_applied]", couponID)
	values.Set("metadata[coupon_source]", "tier_config")
	s.log("intro_coupon_applying", map[string]interface{}{"level": "info", "email": email, "coupon_id": couponID, "plan_tier": plan.PlanTier, "source": "tier_config"})
	return couponID
}

// ResolvePriceID accepts either a Stripe price ID or a lookup key.
func (s *CheckoutService) ResolvePriceID(ctx context.Context, key string) (string, error) {
	trimmed := strings.TrimSpace(key)
	if trimmed == "" {
		return "", fmt.Errorf("stripe price id is required")
	}
	if strings.HasPrefix(trimmed, "price_") {
		return trimmed, nil
	}
	values := url.Values{"lookup_keys[]": {trimmed}, "limit": {"1"}, "expand[]": {"data.product"}}
	body, err := s.requester.Request(ctx, http.MethodGet, "/v1/prices?"+values.Encode(), nil, "")
	if err != nil {
		return "", err
	}
	var response struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return "", fmt.Errorf("decode stripe price lookup: %w", err)
	}
	if len(response.Data) == 0 || strings.TrimSpace(response.Data[0].ID) == "" {
		return "", fmt.Errorf("no stripe price found for lookup key %s", trimmed)
	}
	return response.Data[0].ID, nil
}

func (s *CheckoutService) record(ctx context.Context, response stripeCheckoutResponse, priceID, sessionType string, amount int64, plan *PlanOption, couponID, businessAccountID string, attribution Attribution) error {
	metadata := map[string]interface{}{"bundle_key": plan.BundleKey, "plan_tier": plan.PlanTier, "kind": plan.Kind.String()}
	if app := singleOfferApp(plan); app != "" {
		metadata["app_key"] = app
		metadata["currency"] = strings.ToLower(plan.Currency)
		metadata["shop"] = "website"
		// A zero-due checkout may still retain its catalog price in amount_cents.
		metadata["stripe_live"] = response.LiveMode
		metadata["stripe_amount_due"] = response.AmountTotal
	}
	if sessionType == checkoutSessionHousehold {
		features, err := householdFeatures(plan)
		if err != nil {
			return err
		}
		metadata["features"] = features
	}
	if plan.IsVariableAmount {
		metadata[requestedAmountMetadataKey] = amount
	}
	if strings.TrimSpace(businessAccountID) != "" {
		metadata["business_account_id"] = strings.TrimSpace(businessAccountID)
	}
	if attribution.VisitorID != "" {
		metadata["visitor_id"] = attribution.VisitorID
	}
	if attribution.SessionID != "" {
		metadata["session_id"] = attribution.SessionID
	}
	if attribution.VariantSlug != "" {
		metadata["variant_slug"] = attribution.VariantSlug
	}
	if attribution.LandingPath != "" {
		metadata["landing_path"] = attribution.LandingPath
	}
	if attribution.UTMSource != "" {
		metadata["utm_source"] = attribution.UTMSource
	}
	if attribution.UTMMedium != "" {
		metadata["utm_medium"] = attribution.UTMMedium
	}
	if attribution.UTMCampaign != "" {
		metadata["utm_campaign"] = attribution.UTMCampaign
	}
	if attribution.ReferrerKind != "" {
		metadata["referrer_kind"] = attribution.ReferrerKind
	}
	if attribution.CountryCode != "" {
		metadata["country_code"] = attribution.CountryCode
	}
	if couponID != "" {
		metadata["intro_coupon_applied"] = couponID
	}
	if attribution.StripeTestRunID != "" && stripeTestOutcomeNameAllowed(attribution.StripeTestOutcome) {
		metadata["lpbs_py1_test_run_id"] = attribution.StripeTestRunID
		metadata["lpbs_py1_test_outcome"] = attribution.StripeTestOutcome
	}
	encoded, _ := json.Marshal(metadata)
	if strings.TrimSpace(businessAccountID) != "" {
		_, err := s.store.ExecContext(ctx, `INSERT INTO checkout_sessions (session_id, customer_email, business_account_id, customer_id, price_id, subscription_id, status, session_type, amount_cents, metadata, visitor_id, attribution_session_id, variant_slug, landing_path, device_class, utm_source, utm_medium, utm_campaign, referrer_kind, country_code, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,NOW(),NOW()) ON CONFLICT (session_id) DO UPDATE SET customer_email = EXCLUDED.customer_email, business_account_id = EXCLUDED.business_account_id, customer_id = EXCLUDED.customer_id, price_id = EXCLUDED.price_id, subscription_id = EXCLUDED.subscription_id, status = EXCLUDED.status, session_type = EXCLUDED.session_type, amount_cents = EXCLUDED.amount_cents, metadata = EXCLUDED.metadata, visitor_id = EXCLUDED.visitor_id, attribution_session_id = EXCLUDED.attribution_session_id, variant_slug = EXCLUDED.variant_slug, landing_path = EXCLUDED.landing_path, device_class = EXCLUDED.device_class, utm_source = EXCLUDED.utm_source, utm_medium = EXCLUDED.utm_medium, utm_campaign = EXCLUDED.utm_campaign, referrer_kind = EXCLUDED.referrer_kind, country_code = EXCLUDED.country_code, updated_at = NOW()
		WHERE checkout_sessions.session_type IS DISTINCT FROM 'household_license' AND EXCLUDED.session_type IS DISTINCT FROM 'household_license'`, response.ID, response.CustomerEmail, businessAccountID, response.Customer, priceID, response.Subscription, response.Status, sessionType, amount, string(encoded), attribution.VisitorID, attribution.SessionID, attribution.VariantSlug, attribution.LandingPath, attribution.DeviceClass, attribution.UTMSource, attribution.UTMMedium, attribution.UTMCampaign, attribution.ReferrerKind, attribution.CountryCode)
		return err
	}
	_, err := s.store.ExecContext(ctx, `INSERT INTO checkout_sessions (session_id, customer_email, customer_id, price_id, subscription_id, status, session_type, amount_cents, metadata, visitor_id, attribution_session_id, variant_slug, landing_path, device_class, utm_source, utm_medium, utm_campaign, referrer_kind, country_code, created_at, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,NOW(),NOW()) ON CONFLICT (session_id) DO UPDATE SET customer_email = EXCLUDED.customer_email, customer_id = EXCLUDED.customer_id, price_id = EXCLUDED.price_id, subscription_id = EXCLUDED.subscription_id, status = EXCLUDED.status, session_type = EXCLUDED.session_type, amount_cents = EXCLUDED.amount_cents, metadata = EXCLUDED.metadata, visitor_id = EXCLUDED.visitor_id, attribution_session_id = EXCLUDED.attribution_session_id, variant_slug = EXCLUDED.variant_slug, landing_path = EXCLUDED.landing_path, device_class = EXCLUDED.device_class, utm_source = EXCLUDED.utm_source, utm_medium = EXCLUDED.utm_medium, utm_campaign = EXCLUDED.utm_campaign, referrer_kind = EXCLUDED.referrer_kind, country_code = EXCLUDED.country_code, updated_at = NOW()
		WHERE checkout_sessions.session_type IS DISTINCT FROM 'household_license' AND EXCLUDED.session_type IS DISTINCT FROM 'household_license'`, response.ID, response.CustomerEmail, response.Customer, priceID, response.Subscription, response.Status, sessionType, amount, string(encoded), attribution.VisitorID, attribution.SessionID, attribution.VariantSlug, attribution.LandingPath, attribution.DeviceClass, attribution.UTMSource, attribution.UTMMedium, attribution.UTMCampaign, attribution.ReferrerKind, attribution.CountryCode)
	return err
}

func (s *CheckoutService) log(event string, fields map[string]interface{}) {
	if s.logf != nil {
		s.logf(event, fields)
	}
}

// Attribute once, while the offer is known. Never apportion a bundle or
// reconstruct historical sales from today's price catalog.
func singleOfferApp(plan *PlanOption) string {
	declarations, _, err := parseAppEntitlementDeclarations(plan.GetMetadata())
	if err == nil && len(declarations) == 1 {
		for app := range declarations {
			return app
		}
	}
	return ""
}
