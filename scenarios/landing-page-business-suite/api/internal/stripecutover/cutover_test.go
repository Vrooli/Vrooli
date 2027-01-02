package stripecutover

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"landing-page-business-suite-api/internal/commerce"
)

// --- fixtures ---

const testPlansJSON = `{
  "bundle": {
    "bundle_key": "business_suite",
    "name": "Vrooli Business Suite",
    "stripe_product_id": "prod_test_bundle",
    "credits_per_usd": 1000000,
    "display_credits_multiplier": 1,
    "display_credits_label": "credits",
    "environment": "test",
    "metadata": {"credit_expiry": "never"}
  },
  "plans": [
    {
      "stripe_price_id": "price_test_solo_month",
      "plan_name": "Solo",
      "plan_tier": "solo",
      "billing_interval": "month",
      "amount_cents": 2900,
      "currency": "usd",
      "display_weight": 10,
      "display_enabled": true,
      "monthly_included_credits": 0,
      "one_time_bonus_credits": 0,
      "plan_rank": 1,
      "kind": "subscription",
      "is_variable_amount": false
    },
    {
      "stripe_price_id": "price_test_solo_year",
      "plan_name": "Solo",
      "plan_tier": "solo",
      "billing_interval": "year",
      "amount_cents": 23900,
      "currency": "usd",
      "display_weight": 10,
      "display_enabled": true,
      "monthly_included_credits": 0,
      "one_time_bonus_credits": 0,
      "plan_rank": 1,
      "kind": "subscription",
      "is_variable_amount": false
    },
    {
      "stripe_price_id": "price_test_credits_10",
      "plan_name": "$10 credits",
      "plan_tier": "credits",
      "billing_interval": "one_time",
      "amount_cents": 1000,
      "currency": "usd",
      "display_weight": 20,
      "display_enabled": true,
      "monthly_included_credits": 0,
      "one_time_bonus_credits": 0,
      "plan_rank": 5,
      "kind": "credits_topup",
      "is_variable_amount": false
    },
    {
      "stripe_price_id": "credits_custom_usd",
      "plan_name": "Choose your credits",
      "plan_tier": "credits",
      "billing_interval": "one_time",
      "amount_cents": 0,
      "currency": "usd",
      "display_weight": 23,
      "display_enabled": true,
      "monthly_included_credits": 0,
      "one_time_bonus_credits": 0,
      "plan_rank": 5,
      "kind": "credits_topup",
      "is_variable_amount": true,
      "variable_amount": {"min_cents": 500, "max_cents": 50000, "step_cents": 100, "default_cents": 2500}
    }
  ],
  "updated_at": "2026-12-23T07:31:22Z"
}`

const testServiceJSON = `{
  "service": {"name": "landing-page-business-suite"},
  "environment": {
    "PUBLIC_BASE_URL": "https://vrooli.com",
    "STRIPE_MODE": "test",
    "STRIPE_PLANS_PATH": ".vrooli/plans.json"
  }
}`

func writeFixture(t *testing.T) (plansPath, servicePath string) {
	t.Helper()
	dir := t.TempDir()
	plansPath = filepath.Join(dir, "plans.json")
	servicePath = filepath.Join(dir, "service.json")
	if err := os.WriteFile(plansPath, []byte(testPlansJSON), 0o644); err != nil {
		t.Fatalf("write plans fixture: %v", err)
	}
	if err := os.WriteFile(servicePath, []byte(testServiceJSON), 0o644); err != nil {
		t.Fatalf("write service fixture: %v", err)
	}
	return plansPath, servicePath
}

func allCredentials(field string) (string, error) {
	switch field {
	case LivePublishableField:
		return "pk_live_testfixture", nil
	case LiveSecretField:
		return "sk_live_testfixture", nil
	case LiveWebhookField:
		return "whsec_testfixture", nil
	default:
		return "", fmt.Errorf("unknown credential field %s", field)
	}
}

// --- fake provider ---

type fakeProvider struct {
	products        []LiveProduct
	prices          map[string][]LivePrice
	createdProducts []string
	createdPrices   []CreatePriceRequest
	productCalls    int
	reachableCalls  int
	reachableErr    error
	nextProductID   string
	nextPriceID     int
}

func newFakeProvider() *fakeProvider {
	return &fakeProvider{prices: map[string][]LivePrice{}, nextProductID: "prod_live_bundle"}
}

func (f *fakeProvider) ListProducts(context.Context) ([]LiveProduct, error) {
	f.productCalls++
	return f.products, nil
}

func (f *fakeProvider) ListPrices(_ context.Context, productID string) ([]LivePrice, error) {
	return f.prices[productID], nil
}

func (f *fakeProvider) CreateProduct(_ context.Context, name string) (LiveProduct, error) {
	f.createdProducts = append(f.createdProducts, name)
	product := LiveProduct{ID: f.nextProductID, Name: name, Active: true}
	f.products = append(f.products, product)
	return product, nil
}

func (f *fakeProvider) CreatePrice(_ context.Context, req CreatePriceRequest) (LivePrice, error) {
	f.nextPriceID++
	f.createdPrices = append(f.createdPrices, req)
	price := LivePrice{
		ID:         fmt.Sprintf("price_live_%d", f.nextPriceID),
		ProductID:  req.ProductID,
		LookupKey:  req.LookupKey,
		Currency:   req.Currency,
		UnitAmount: req.UnitAmount,
		Interval:   normalizeInterval(req.Interval),
		Active:     true,
	}
	f.prices[req.ProductID] = append(f.prices[req.ProductID], price)
	return price, nil
}

func (f *fakeProvider) Reachable(context.Context) error {
	f.reachableCalls++
	return f.reachableErr
}

type panickingProvider struct{}

func (panickingProvider) ListProducts(context.Context) ([]LiveProduct, error) {
	panic("dry run contacted the provider")
}
func (panickingProvider) ListPrices(context.Context, string) ([]LivePrice, error) {
	panic("dry run contacted the provider")
}
func (panickingProvider) CreateProduct(context.Context, string) (LiveProduct, error) {
	panic("dry run contacted the provider")
}
func (panickingProvider) CreatePrice(context.Context, CreatePriceRequest) (LivePrice, error) {
	panic("dry run contacted the provider")
}
func (panickingProvider) Reachable(context.Context) error {
	panic("dry run contacted the provider")
}

// --- tests ---

func TestDryRunReportsChangesWithoutProviderContact(t *testing.T) {
	plansPath, servicePath := writeFixture(t)
	before, _ := os.ReadFile(plansPath)

	plan, err := DryRun(context.Background(), Options{
		PlansPath:      plansPath,
		ServicePath:    servicePath,
		ReadCredential: allCredentials,
		Provider:       panickingProvider{},
	})
	if err != nil {
		t.Fatalf("DryRun() error = %v", err)
	}
	if plan.AlreadyCutOver {
		t.Fatal("AlreadyCutOver = true, want false")
	}
	if plan.TargetEnvironment != "production" || plan.TargetStripeMode != "live" {
		t.Fatalf("targets = %q/%q", plan.TargetEnvironment, plan.TargetStripeMode)
	}
	if plan.CurrentEnvironment != "test" || plan.CurrentStripeMode != "test" {
		t.Fatalf("current = %q/%q", plan.CurrentEnvironment, plan.CurrentStripeMode)
	}
	// Variable-amount and non-price plans are skipped; three priced plans remain.
	if len(plan.Prices) != 3 {
		t.Fatalf("prices = %d, want 3: %#v", len(plan.Prices), plan.Prices)
	}
	for _, credential := range plan.Credentials {
		if !credential.Configured {
			t.Fatalf("credential %s reported unconfigured", credential.Field)
		}
	}
	after, _ := os.ReadFile(plansPath)
	if string(before) != string(after) {
		t.Fatal("DryRun modified the catalog file")
	}
	serviceAfter, _ := os.ReadFile(servicePath)
	if string(serviceAfter) != testServiceJSON {
		t.Fatal("DryRun modified the service file")
	}
	if !hasChange(plan.FileChanges, "bundle.environment", "test", "production") {
		t.Fatalf("missing environment change: %#v", plan.FileChanges)
	}
	if !hasChange(plan.FileChanges, "environment.STRIPE_MODE", "test", "live") {
		t.Fatalf("missing STRIPE_MODE change: %#v", plan.FileChanges)
	}
}

func TestDryRunReportsMissingCredentials(t *testing.T) {
	plansPath, servicePath := writeFixture(t)
	reader := func(field string) (string, error) {
		if field == LiveWebhookField {
			return "", fmt.Errorf("unconfigured")
		}
		return "present", nil
	}
	plan, err := DryRun(context.Background(), Options{
		PlansPath:      plansPath,
		ServicePath:    servicePath,
		ReadCredential: reader,
	})
	if err != nil {
		t.Fatalf("DryRun() error = %v", err)
	}
	var missing []string
	for _, credential := range plan.Credentials {
		if !credential.Configured {
			missing = append(missing, credential.Field)
		}
	}
	if len(missing) != 1 || missing[0] != LiveWebhookField {
		t.Fatalf("missing = %#v, want [%s]", missing, LiveWebhookField)
	}
}

func TestApplyCreatesLivePricesAndRewritesCatalog(t *testing.T) {
	plansPath, servicePath := writeFixture(t)
	provider := newFakeProvider()
	fixedNow := func() time.Time { return time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC) }

	result, err := Apply(context.Background(), Options{
		PlansPath:      plansPath,
		ServicePath:    servicePath,
		ReadCredential: allCredentials,
		Provider:       provider,
		Now:            fixedNow,
	})
	if err != nil {
		t.Fatalf("Apply() error = %v", err)
	}
	if !result.Applied {
		t.Fatal("Applied = false")
	}
	if len(provider.createdProducts) != 1 || provider.createdProducts[0] != "Vrooli Business Suite" {
		t.Fatalf("created products = %#v", provider.createdProducts)
	}
	if result.PricesCreated != 3 || result.PricesMatched != 0 {
		t.Fatalf("created/matched = %d/%d, want 3/0", result.PricesCreated, result.PricesMatched)
	}
	if !result.Verification.CatalogLoads || !result.Verification.ProviderReachable {
		t.Fatalf("verification = %#v", result.Verification)
	}
	if result.Verification.KeyPairMode != "live" {
		t.Fatalf("key pair mode = %q, want live", result.Verification.KeyPairMode)
	}
	if !hasChange(result.FileChanges, "bundle.environment", "test", "production") {
		t.Fatalf("applied changes missing environment: %#v", result.FileChanges)
	}
	if !hasChange(result.FileChanges, "environment.STRIPE_MODE", "test", "live") {
		t.Fatalf("applied changes missing STRIPE_MODE: %#v", result.FileChanges)
	}

	// Catalog now targets production with live price ids.
	var catalog struct {
		Bundle struct {
			Environment     string `json:"environment"`
			StripeProductID string `json:"stripe_product_id"`
		} `json:"bundle"`
		Plans []struct {
			PlanName      string `json:"plan_name"`
			StripePriceID string `json:"stripe_price_id"`
		} `json:"plans"`
	}
	data, _ := os.ReadFile(plansPath)
	if err := json.Unmarshal(data, &catalog); err != nil {
		t.Fatalf("unmarshal catalog: %v", err)
	}
	if catalog.Bundle.Environment != "production" {
		t.Fatalf("environment = %q, want production", catalog.Bundle.Environment)
	}
	if catalog.Bundle.StripeProductID != "prod_live_bundle" {
		t.Fatalf("product id = %q", catalog.Bundle.StripeProductID)
	}
	for _, plan := range catalog.Plans {
		if plan.PlanName == "Choose your credits" {
			if plan.StripePriceID != "credits_custom_usd" {
				t.Fatalf("variable plan price id changed to %q", plan.StripePriceID)
			}
			continue
		}
		if !strings.HasPrefix(plan.StripePriceID, "price_live_") {
			t.Fatalf("plan %s still has %q", plan.PlanName, plan.StripePriceID)
		}
	}

	// Service file flipped to live, everything else untouched.
	serviceData, _ := os.ReadFile(servicePath)
	var service struct {
		Service struct {
			Name string `json:"name"`
		} `json:"service"`
		Environment map[string]string `json:"environment"`
	}
	if err := json.Unmarshal(serviceData, &service); err != nil {
		t.Fatalf("unmarshal service: %v", err)
	}
	if service.Environment["STRIPE_MODE"] != "live" {
		t.Fatalf("STRIPE_MODE = %q, want live", service.Environment["STRIPE_MODE"])
	}
	if service.Environment["PUBLIC_BASE_URL"] != "https://vrooli.com" {
		t.Fatalf("PUBLIC_BASE_URL changed to %q", service.Environment["PUBLIC_BASE_URL"])
	}
	if service.Service.Name != "landing-page-business-suite" {
		t.Fatalf("service name changed to %q", service.Service.Name)
	}
}

func TestApplyIsIdempotent(t *testing.T) {
	plansPath, servicePath := writeFixture(t)
	provider := newFakeProvider()
	opts := Options{
		PlansPath:      plansPath,
		ServicePath:    servicePath,
		ReadCredential: allCredentials,
		Provider:       provider,
	}

	first, err := Apply(context.Background(), opts)
	if err != nil {
		t.Fatalf("first Apply() error = %v", err)
	}
	if first.PricesCreated != 3 {
		t.Fatalf("first created = %d, want 3", first.PricesCreated)
	}
	plansAfterFirst, _ := os.ReadFile(plansPath)

	second, err := Apply(context.Background(), opts)
	if err != nil {
		t.Fatalf("second Apply() error = %v", err)
	}
	if second.PricesCreated != 0 || second.PricesMatched != 3 {
		t.Fatalf("second created/matched = %d/%d, want 0/3", second.PricesCreated, second.PricesMatched)
	}
	if len(provider.createdProducts) != 1 {
		t.Fatalf("product created %d times, want 1", len(provider.createdProducts))
	}
	plansAfterSecond, _ := os.ReadFile(plansPath)
	var firstDoc, secondDoc map[string]any
	_ = json.Unmarshal(plansAfterFirst, &firstDoc)
	_ = json.Unmarshal(plansAfterSecond, &secondDoc)
	// updated_at may differ; everything else must be identical.
	delete(firstDoc, "updated_at")
	delete(secondDoc, "updated_at")
	if fmt.Sprintf("%v", firstDoc) != fmt.Sprintf("%v", secondDoc) {
		t.Fatal("second Apply changed the catalog beyond updated_at")
	}
	if !second.AlreadyCutOver {
		t.Fatal("second AlreadyCutOver = false, want true")
	}
}

func TestApplyRefusesWhenCredentialsMissing(t *testing.T) {
	plansPath, servicePath := writeFixture(t)
	reader := func(string) (string, error) { return "", fmt.Errorf("unconfigured") }
	_, err := Apply(context.Background(), Options{
		PlansPath:      plansPath,
		ServicePath:    servicePath,
		ReadCredential: reader,
		Provider:       newFakeProvider(),
	})
	if err == nil || !strings.Contains(err.Error(), "stripe-live-secret-key") {
		t.Fatalf("Apply() error = %v, want missing-credentials refusal", err)
	}
	before, _ := os.ReadFile(plansPath)
	if string(before) != testPlansJSON {
		t.Fatal("Apply modified the catalog despite missing credentials")
	}
}

func TestApplyReusesExistingLivePrices(t *testing.T) {
	plansPath, servicePath := writeFixture(t)
	provider := newFakeProvider()
	provider.products = []LiveProduct{{ID: "prod_existing", Name: "Vrooli Business Suite", Active: true}}
	existingKey := deriveLookupKey("business_suite", commerce.PlanFileFormat{PlanName: "Solo", BillingInterval: "month", AmountCents: 2900})
	provider.prices["prod_existing"] = []LivePrice{
		{ID: "price_existing_solo_month", ProductID: "prod_existing", LookupKey: existingKey, Currency: "usd", UnitAmount: 2900, Interval: "month", Active: true},
	}

	result, err := Apply(context.Background(), Options{
		PlansPath:      plansPath,
		ServicePath:    servicePath,
		ReadCredential: allCredentials,
		Provider:       provider,
	})
	if err != nil {
		t.Fatalf("Apply() error = %v", err)
	}
	if len(provider.createdProducts) != 0 {
		t.Fatalf("created products = %#v, want reuse", provider.createdProducts)
	}
	if result.PricesMatched < 1 {
		t.Fatalf("matched = %d, want >= 1", result.PricesMatched)
	}
}

func TestSetServiceStripeModeIsSurgical(t *testing.T) {
	_, servicePath := writeFixture(t)
	changed, err := setServiceStripeMode(servicePath, "live")
	if err != nil {
		t.Fatalf("setServiceStripeMode() error = %v", err)
	}
	if !changed {
		t.Fatal("changed = false, want true")
	}
	data, _ := os.ReadFile(servicePath)
	if !strings.Contains(string(data), `"STRIPE_MODE": "live"`) {
		t.Fatalf("service file missing live mode: %s", data)
	}
	// Idempotent second call makes no change.
	changedAgain, err := setServiceStripeMode(servicePath, "live")
	if err != nil || changedAgain {
		t.Fatalf("second call changed=%t err=%v", changedAgain, err)
	}
}

func TestMatchPricePrefersLookupKey(t *testing.T) {
	want := PriceDecision{Currency: "usd", AmountCents: 2900, Interval: "month", LookupKey: "lpbs_business_suite_solo_month_2900"}
	prices := []LivePrice{
		{ID: "by_amount", Currency: "usd", UnitAmount: 2900, Interval: "month", Active: true},
		{ID: "by_key", LookupKey: want.LookupKey, Currency: "usd", UnitAmount: 9999, Interval: "month", Active: true},
	}
	got, ok := matchPrice(prices, want)
	if !ok || got.ID != "by_key" {
		t.Fatalf("matchPrice() = %#v/%t, want by_key", got, ok)
	}
}

func TestMatchPriceFallsBackToAmountAndInterval(t *testing.T) {
	want := PriceDecision{Currency: "usd", AmountCents: 1000, Interval: "one_time", LookupKey: "absent"}
	prices := []LivePrice{
		{ID: "one_time_10", Currency: "usd", UnitAmount: 1000, Interval: "one_time", Active: true},
	}
	got, ok := matchPrice(prices, want)
	if !ok || got.ID != "one_time_10" {
		t.Fatalf("matchPrice() = %#v/%t, want one_time_10", got, ok)
	}
}

// --- helpers ---

func hasChange(changes []FileChange, field, from, to string) bool {
	for _, change := range changes {
		if change.Field == field && change.From == from && change.To == to {
			return true
		}
	}
	return false
}

// A plan the storefront does not display is not part of the public catalog, so
// the cutover must never create or reuse a live price for it. This is the guard
// that keeps a hidden test plan (for example "Donation test only") out of the
// live Stripe account.
func TestDecisionForSkipsPlansTheStorefrontDoesNotDisplay(t *testing.T) {
	dir := t.TempDir()
	plansPath := filepath.Join(dir, "plans.json")
	servicePath := filepath.Join(dir, "service.json")
	plans := `{
  "bundle": {"bundle_key": "business_suite", "name": "Vrooli Business Suite", "stripe_product_id": "prod_test_bundle", "environment": "test"},
  "plans": [
    {"stripe_price_id": "price_test_visible", "plan_name": "Solo", "plan_tier": "solo", "billing_interval": "month", "amount_cents": 2900, "currency": "usd", "display_enabled": true, "kind": "subscription"},
    {"stripe_price_id": "price_test_hidden", "plan_name": "Donation test only", "plan_tier": "donation", "billing_interval": "one_time", "amount_cents": 100, "currency": "usd", "display_enabled": false, "kind": "subscription"},
    {"stripe_price_id": "price_test_hidden_free", "plan_name": "Hidden free tier", "plan_tier": "free", "billing_interval": "month", "amount_cents": 0, "currency": "usd", "display_enabled": false, "kind": "subscription"}
  ]
}`
	if err := os.WriteFile(plansPath, []byte(plans), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(servicePath, []byte(testServiceJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	plan, err := DryRun(context.Background(), Options{PlansPath: plansPath, ServicePath: servicePath, ReadCredential: allCredentials, Provider: panickingProvider{}})
	if err != nil {
		t.Fatalf("DryRun() error = %v", err)
	}
	if len(plan.Prices) != 1 || plan.Prices[0].PlanName != "Solo" {
		t.Fatalf("prices = %#v, want only the displayed plan", plan.Prices)
	}
	for _, decision := range plan.Prices {
		if strings.Contains(decision.PlanName, "Donation") || strings.Contains(decision.PlanName, "Hidden") {
			t.Fatalf("hidden plan reached the cutover: %#v", decision)
		}
	}
}
