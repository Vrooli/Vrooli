// Package stripecutover performs the one idempotent Stripe live-mode cutover
// for the landing-page business suite: given the three live credentials are
// already in the credential authority, it points the catalog at production,
// imports or creates the matching live prices, flips STRIPE_MODE to live, and
// verifies the rail.
//
// The package never holds or prints a credential value beyond what an injected
// reader transiently returns for a presence/verification check, and it never
// enables live mode or contacts the provider in a dry run.
package stripecutover

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"landing-page-business-suite-api/internal/commerce"
)

// The credential authority fields the cutover requires, in the authority's
// field spelling (not the environment spelling).
const (
	LivePublishableField = "stripe-live-publishable-key"
	LiveSecretField      = "stripe-live-secret-key"
	LiveWebhookField     = "stripe-live-webhook-secret"

	targetEnvironment = "production"
	targetStripeMode  = "live"
	oneTimeInterval   = "one_time"
	lookupKeyPrefix   = "lpbs"
)

// CredentialReader resolves a credential-authority field to its value. It must
// never be logged. A non-nil error or an empty value means "not configured".
type CredentialReader func(field string) (string, error)

// Options configures a dry run or an apply.
type Options struct {
	// PlansPath is the catalog file (".vrooli/plans.json").
	PlansPath string
	// ServicePath is the scenario config file (".vrooli/service.json").
	ServicePath string
	// ReadCredential checks credential presence. Required.
	ReadCredential CredentialReader
	// Provider is the live provider edge. Required for Apply; unused by DryRun.
	Provider Provider
	// BundleKey is the expected bundle key; defaults to "business_suite".
	BundleKey string
	// Now overrides the clock for deterministic tests.
	Now func() time.Time
}

// CredentialCheck reports one required field's presence, never its value.
type CredentialCheck struct {
	Field      string
	Configured bool
}

// PriceDecision is one catalog plan's live mapping decision.
type PriceDecision struct {
	PlanName    string
	Tier        string
	Interval    string
	AmountCents int64
	Currency    string
	LookupKey   string
	// Action is "match", "create", or "unchanged".
	Action      string
	TestPriceID string
	LivePriceID string
}

// FileChange is one field edit the cutover will make.
type FileChange struct {
	Path  string
	Field string
	From  string
	To    string
}

// Plan is the dry-run view: everything the cutover would change, with no
// provider contact and no live mode enabled.
type Plan struct {
	Credentials        []CredentialCheck
	BundleName         string
	CurrentProductID   string
	CurrentEnvironment string
	TargetEnvironment  string
	CurrentStripeMode  string
	TargetStripeMode   string
	// ProductAction is "reuse-or-create" in a dry run, and "reuse"/"create"
	// after an apply resolved the live product.
	ProductAction  string
	Prices         []PriceDecision
	FileChanges    []FileChange
	AlreadyCutOver bool
}

// Verification is the post-apply proof that the rail is ready.
type Verification struct {
	StripeMode         string
	KeyPairMode        string
	CatalogLoads       bool
	SubscriptionPrices int
	CreditTopupPrices  int
	ProviderReachable  bool
	Messages           []string
}

// Result is a completed apply.
type Result struct {
	Plan
	Applied        bool
	LiveProductID  string
	PricesMatched  int
	PricesCreated  int
	PlansRewritten int
	ServiceUpdated bool
	Verification   Verification
}

// DryRun reports exactly what Apply would change without enabling live mode or
// touching the provider.
func DryRun(ctx context.Context, opts Options) (*Plan, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	bundleKey := bundleKeyOr(opts.BundleKey)
	catalog, mode, err := prepare(opts, bundleKey)
	if err != nil {
		return nil, err
	}

	plan := newPlan(catalog, mode, checkCredentials(opts.ReadCredential))
	plan.ProductAction = "reuse-or-create"
	for _, p := range catalog.Plans {
		if decision, ok := decisionFor(catalog, bundleKey, p); ok {
			decision.Action = "match-or-create"
			plan.Prices = append(plan.Prices, decision)
		}
	}
	plan.FileChanges = planChanges(opts, catalog, mode, plan.Prices)
	plan.AlreadyCutOver = strings.EqualFold(plan.CurrentEnvironment, targetEnvironment) &&
		strings.EqualFold(mode, targetStripeMode)
	return &plan, nil
}

// Apply performs the cutover. It is idempotent: re-running against an already
// cut-over catalog and an already-live mode makes no change.
func Apply(ctx context.Context, opts Options) (*Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if opts.Provider == nil {
		return nil, fmt.Errorf("live provider is required")
	}
	bundleKey := bundleKeyOr(opts.BundleKey)

	checks := checkCredentials(opts.ReadCredential)
	if missing := missingFields(checks); len(missing) > 0 {
		return nil, fmt.Errorf("%w: %s", ErrMissingCredentials, strings.Join(missing, ", "))
	}

	catalog, mode, err := prepare(opts, bundleKey)
	if err != nil {
		return nil, err
	}

	result := &Result{Plan: newPlan(catalog, mode, checks)}

	// Resolve the live product: reuse one already named for the bundle, or
	// create it. Stripe products have no lookup key, so the bundle name is the
	// stable identity across test and live.
	products, err := opts.Provider.ListProducts(ctx)
	if err != nil {
		return nil, fmt.Errorf("list live products: %w", err)
	}
	liveProduct, found := findProduct(products, result.BundleName, result.CurrentProductID)
	if found {
		result.ProductAction = "reuse"
	} else {
		created, err := opts.Provider.CreateProduct(ctx, result.BundleName)
		if err != nil {
			return nil, fmt.Errorf("create live product %q: %w", result.BundleName, err)
		}
		liveProduct = created
		result.ProductAction = "create"
	}
	if strings.TrimSpace(liveProduct.ID) == "" {
		return nil, fmt.Errorf("live product has no id")
	}
	result.LiveProductID = liveProduct.ID

	prices, err := opts.Provider.ListPrices(ctx, liveProduct.ID)
	if err != nil {
		return nil, fmt.Errorf("list live prices: %w", err)
	}

	// Map every priced plan to a live price, creating one when no match exists.
	for i := range catalog.Plans {
		decision, ok := decisionFor(catalog, bundleKey, catalog.Plans[i])
		if !ok {
			continue
		}
		live, matched := matchPrice(prices, decision)
		if matched {
			decision.Action = "match"
			decision.LivePriceID = live.ID
			result.PricesMatched++
		} else {
			created, err := opts.Provider.CreatePrice(ctx, CreatePriceRequest{
				ProductID:  liveProduct.ID,
				Currency:   decision.Currency,
				UnitAmount: decision.AmountCents,
				Interval:   decision.Interval,
				LookupKey:  decision.LookupKey,
			})
			if err != nil {
				return nil, fmt.Errorf("create live price for %q: %w", decision.PlanName, err)
			}
			decision.Action = "create"
			decision.LivePriceID = created.ID
			result.PricesCreated++
			prices = append(prices, created)
		}
		catalog.Plans[i].StripePriceID = decision.LivePriceID
		result.Prices = append(result.Prices, decision)
	}

	// Capture the field-level change list before mutating the catalog, so it
	// reports the environment change as well as the price-id changes.
	result.FileChanges = planChanges(opts, catalog, result.CurrentStripeMode, result.Prices)

	// Rewrite the catalog to production with live price ids, then flip the
	// scenario's Stripe mode. Both edits are skipped when already applied.
	catalog.Bundle.Environment = targetEnvironment
	catalog.Bundle.StripeProductID = liveProduct.ID
	if err := writeCatalog(opts.PlansPath, catalog, opts.Now); err != nil {
		return nil, err
	}
	result.PlansRewritten = len(result.Prices)

	changed, err := setServiceStripeMode(opts.ServicePath, targetStripeMode)
	if err != nil {
		return nil, err
	}
	result.ServiceUpdated = changed
	result.Applied = true

	verification, err := verify(ctx, opts, bundleKey)
	if err != nil {
		return result, fmt.Errorf("verify rail after cutover: %w", err)
	}
	result.Verification = verification
	result.AlreadyCutOver = strings.EqualFold(result.CurrentEnvironment, targetEnvironment) &&
		strings.EqualFold(result.CurrentStripeMode, targetStripeMode)
	return result, nil
}

// verify proves the rail is ready: the key pair is live-mode, the catalog loads
// under live mode (the mode/environment coupling the server enforces), it still
// offers subscription and credit prices, and the provider answers.
func verify(ctx context.Context, opts Options, bundleKey string) (Verification, error) {
	verification := Verification{StripeMode: targetStripeMode}

	publishable, _ := opts.ReadCredential(LivePublishableField)
	secret, _ := opts.ReadCredential(LiveSecretField)
	verification.KeyPairMode = commerce.StripeKeyMode(secret)
	if verification.KeyPairMode != targetStripeMode {
		return verification, fmt.Errorf("live secret key is not live-mode")
	}
	if err := commerce.ValidateStripeKeyModePair(publishable, secret); err != nil {
		return verification, err
	}

	// Load the catalog through the same PlanStore the API uses, so the
	// STRIPE_MODE=live ⇒ environment=production coupling is exercised for real.
	previous, hadPrevious := os.LookupEnv("STRIPE_MODE")
	if err := os.Setenv("STRIPE_MODE", targetStripeMode); err != nil {
		return verification, err
	}
	defer func() {
		if hadPrevious {
			_ = os.Setenv("STRIPE_MODE", previous)
			return
		}
		_ = os.Unsetenv("STRIPE_MODE")
	}()

	store := commerce.NewPlanStoreWithOptions(commerce.PlanStoreOptions{
		PlansPath:  opts.PlansPath,
		BundleKey:  bundleKey,
		DisplayEnv: targetEnvironment,
	})
	if err := store.LoadAll(); err != nil {
		return verification, err
	}
	overview, err := store.GetPricingOverview()
	if err != nil {
		return verification, err
	}
	verification.CatalogLoads = true
	verification.SubscriptionPrices = len(overview.GetMonthly()) + len(overview.GetYearly())
	verification.CreditTopupPrices = len(overview.GetCreditTopups())
	if overview.GetBundle() == nil {
		return verification, fmt.Errorf("catalog has no bundle")
	}
	if verification.SubscriptionPrices == 0 {
		return verification, fmt.Errorf("catalog has no subscription prices")
	}
	if verification.CreditTopupPrices == 0 {
		return verification, fmt.Errorf("catalog has no credit top-up prices")
	}

	if err := opts.Provider.Reachable(ctx); err != nil {
		return verification, err
	}
	verification.ProviderReachable = true
	verification.Messages = append(verification.Messages,
		fmt.Sprintf("Stripe %s credentials, production catalog, and provider route are ready", targetStripeMode))
	return verification, nil
}

// --- catalog helpers ---

// prepare validates the paths and loads the inputs a dry run and an apply both
// need: the catalog, its bundle key, and the current Stripe mode. It performs
// no provider contact and writes nothing.
func prepare(opts Options, bundleKey string) (*commerce.PlansFileFormat, string, error) {
	if strings.TrimSpace(opts.PlansPath) == "" {
		return nil, "", fmt.Errorf("plans path is required")
	}
	if opts.ReadCredential == nil {
		return nil, "", fmt.Errorf("credential reader is required")
	}
	catalog, err := loadCatalog(opts.PlansPath)
	if err != nil {
		return nil, "", err
	}
	if err := assertBundleKey(catalog, bundleKey); err != nil {
		return nil, "", err
	}
	mode, err := readServiceStripeMode(opts.ServicePath)
	if err != nil {
		return nil, "", err
	}
	return catalog, mode, nil
}

// newPlan builds the plan fields a dry run and an apply share, from the loaded
// catalog and current mode. Neither has resolved the live product yet.
func newPlan(catalog *commerce.PlansFileFormat, mode string, checks []CredentialCheck) Plan {
	return Plan{
		Credentials:        checks,
		BundleName:         strings.TrimSpace(catalog.Bundle.Name),
		CurrentProductID:   strings.TrimSpace(catalog.Bundle.StripeProductID),
		CurrentEnvironment: strings.TrimSpace(catalog.Bundle.Environment),
		TargetEnvironment:  targetEnvironment,
		CurrentStripeMode:  mode,
		TargetStripeMode:   targetStripeMode,
	}
}

func bundleKeyOr(bundleKey string) string {
	if strings.TrimSpace(bundleKey) == "" {
		return "business_suite"
	}
	return strings.TrimSpace(bundleKey)
}

func loadCatalog(path string) (*commerce.PlansFileFormat, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read plans file %s: %w", path, err)
	}
	var catalog commerce.PlansFileFormat
	if err := json.Unmarshal(data, &catalog); err != nil {
		return nil, fmt.Errorf("parse plans file %s: %w", path, err)
	}
	return &catalog, nil
}

func assertBundleKey(catalog *commerce.PlansFileFormat, bundleKey string) error {
	if got := strings.TrimSpace(catalog.Bundle.BundleKey); got != "" && got != bundleKey {
		return fmt.Errorf("catalog bundle key %q does not match expected %q", got, bundleKey)
	}
	return nil
}

func writeCatalog(path string, catalog *commerce.PlansFileFormat, now func() time.Time) error {
	clock := now
	if clock == nil {
		clock = time.Now
	}
	catalog.UpdatedAt = clock().UTC().Format(time.RFC3339)
	data, err := json.MarshalIndent(catalog, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal plans: %w", err)
	}
	data = append(data, '\n')
	if err := writeFileAtomic(path, data, 0o644); err != nil {
		return fmt.Errorf("write plans file %s: %w", path, err)
	}
	return nil
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tempFile, err := os.CreateTemp(dir, ".plans-cutover-*.json")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tempName := tempFile.Name()
	defer func() { _ = tempFile.Close(); _ = os.Remove(tempName) }()
	if _, err := tempFile.Write(data); err != nil {
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tempFile.Sync(); err != nil {
		return fmt.Errorf("sync temp file: %w", err)
	}
	if err := tempFile.Chmod(perm); err != nil {
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if err := tempFile.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tempName, path); err != nil {
		return fmt.Errorf("replace file: %w", err)
	}
	return nil
}

// --- decision helpers ---

// decisionFor returns the live mapping for a catalog plan, or ok=false when the
// plan carries no provider price (free, variable-amount, or placeholder plans).
// A plan the storefront does not display is not part of the public catalog
// (BuildPricingOverview drops it too), so the cutover must not create or reuse a
// live price for it: hidden test plans stay out of the live account.
func decisionFor(catalog *commerce.PlansFileFormat, bundleKey string, p commerce.PlanFileFormat) (PriceDecision, bool) {
	if p.IsVariableAmount {
		return PriceDecision{}, false
	}
	if !p.DisplayEnabled {
		return PriceDecision{}, false
	}
	if !strings.HasPrefix(strings.TrimSpace(p.StripePriceID), "price_") {
		return PriceDecision{}, false
	}
	return PriceDecision{
		PlanName:    strings.TrimSpace(p.PlanName),
		Tier:        strings.TrimSpace(p.PlanTier),
		Interval:    normalizeInterval(p.BillingInterval),
		AmountCents: p.AmountCents,
		Currency:    strings.ToLower(strings.TrimSpace(p.Currency)),
		LookupKey:   deriveLookupKey(bundleKey, p),
		TestPriceID: strings.TrimSpace(p.StripePriceID),
	}, true
}

// deriveLookupKey is deterministic and unique per plan so a re-run matches the
// price a previous run created instead of creating a duplicate.
func deriveLookupKey(bundleKey string, p commerce.PlanFileFormat) string {
	parts := []string{
		lookupKeyPrefix,
		slug(bundleKey),
		slug(p.PlanName),
		normalizeInterval(p.BillingInterval),
		fmt.Sprintf("%d", p.AmountCents),
	}
	key := strings.Join(parts, "_")
	if len(key) > 200 {
		key = key[:200]
	}
	return key
}

// matchPrice finds a live price by deterministic lookup key first, then by
// currency, amount, and interval. The amount/interval fallback lets the cutover
// reuse prices an operator already created in the live account.
func matchPrice(prices []LivePrice, want PriceDecision) (LivePrice, bool) {
	for _, price := range prices {
		if price.Active && price.LookupKey != "" && price.LookupKey == want.LookupKey {
			return price, true
		}
	}
	for _, price := range prices {
		if !price.Active {
			continue
		}
		if strings.EqualFold(price.Currency, want.Currency) &&
			price.UnitAmount == want.AmountCents &&
			normalizeInterval(price.Interval) == want.Interval {
			return price, true
		}
	}
	return LivePrice{}, false
}

func findProduct(products []LiveProduct, name, existingID string) (LiveProduct, bool) {
	if id := strings.TrimSpace(existingID); id != "" {
		for _, product := range products {
			if product.ID == id {
				return product, true
			}
		}
	}
	name = strings.TrimSpace(name)
	for _, product := range products {
		if product.Active && strings.EqualFold(strings.TrimSpace(product.Name), name) {
			return product, true
		}
	}
	return LiveProduct{}, false
}

func normalizeInterval(interval string) string {
	switch strings.ToLower(strings.TrimSpace(interval)) {
	case "month", "monthly":
		return "month"
	case "year", "yearly":
		return "year"
	default:
		return oneTimeInterval
	}
}

var slugPattern = regexp.MustCompile(`[^a-z0-9]+`)

func slug(value string) string {
	slugged := slugPattern.ReplaceAllString(strings.ToLower(strings.TrimSpace(value)), "_")
	return strings.Trim(slugged, "_")
}

// --- credential + file helpers ---

func checkCredentials(read CredentialReader) []CredentialCheck {
	fields := []string{LivePublishableField, LiveSecretField, LiveWebhookField}
	checks := make([]CredentialCheck, 0, len(fields))
	for _, field := range fields {
		value, err := read(field)
		checks = append(checks, CredentialCheck{Field: field, Configured: err == nil && strings.TrimSpace(value) != ""})
	}
	return checks
}

func missingFields(checks []CredentialCheck) []string {
	missing := make([]string, 0, len(checks))
	for _, check := range checks {
		if !check.Configured {
			missing = append(missing, check.Field)
		}
	}
	return missing
}

var stripeModePattern = regexp.MustCompile(`("STRIPE_MODE"\s*:\s*)"([^"]*)"`)

// readServiceStripeMode returns the configured STRIPE_MODE, or "" when unset.
func readServiceStripeMode(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("read service file %s: %w", path, err)
	}
	var doc struct {
		Environment map[string]any `json:"environment"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return "", fmt.Errorf("parse service file %s: %w", path, err)
	}
	if doc.Environment == nil {
		return "", nil
	}
	mode, _ := doc.Environment["STRIPE_MODE"].(string)
	return strings.TrimSpace(mode), nil
}

// setServiceStripeMode rewrites only the STRIPE_MODE string value in the
// service file, leaving the rest of the document byte-for-byte intact. It
// reports whether the value changed.
func setServiceStripeMode(path, target string) (bool, error) {
	if strings.TrimSpace(path) == "" {
		return false, fmt.Errorf("service path is required")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false, fmt.Errorf("read service file %s: %w", path, err)
	}
	matches := stripeModePattern.FindAllSubmatchIndex(data, -1)
	if len(matches) == 0 {
		return false, fmt.Errorf("service file %s has no STRIPE_MODE entry to update", path)
	}
	if len(matches) > 1 {
		return false, fmt.Errorf("service file %s has %d STRIPE_MODE entries; refusing to guess", path, len(matches))
	}
	match := matches[0]
	current := string(data[match[4]:match[5]])
	if current == target {
		return false, nil
	}
	updated := make([]byte, 0, len(data))
	updated = append(updated, data[:match[4]]...)
	updated = append(updated, target...)
	updated = append(updated, data[match[5]:]...)
	if err := writeFileAtomic(path, updated, 0o644); err != nil {
		return false, fmt.Errorf("write service file %s: %w", path, err)
	}
	return true, nil
}

// planChanges lists the field edits the cutover would make.
func planChanges(opts Options, catalog *commerce.PlansFileFormat, mode string, prices []PriceDecision) []FileChange {
	changes := make([]FileChange, 0, 4)
	if !strings.EqualFold(strings.TrimSpace(catalog.Bundle.Environment), targetEnvironment) {
		changes = append(changes, FileChange{
			Path:  opts.PlansPath,
			Field: "bundle.environment",
			From:  strings.TrimSpace(catalog.Bundle.Environment),
			To:    targetEnvironment,
		})
	}
	if !strings.EqualFold(mode, targetStripeMode) {
		changes = append(changes, FileChange{
			Path:  opts.ServicePath,
			Field: "environment.STRIPE_MODE",
			From:  mode,
			To:    targetStripeMode,
		})
	}
	sorted := append([]PriceDecision(nil), prices...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Tier == sorted[j].Tier {
			return sorted[i].PlanName < sorted[j].PlanName
		}
		return sorted[i].Tier < sorted[j].Tier
	})
	for _, price := range sorted {
		target := price.LivePriceID
		if target == "" {
			target = "would-create:" + price.LookupKey
		}
		changes = append(changes, FileChange{
			Path:  opts.PlansPath,
			Field: fmt.Sprintf("plans[%s %s].stripe_price_id", price.PlanName, price.Interval),
			From:  price.TestPriceID,
			To:    target,
		})
	}
	return changes
}

// ErrMissingCredentials is returned when a required live credential is absent.
var ErrMissingCredentials = errors.New("live Stripe credentials are not configured")
