// Command stripe-cutover performs the one idempotent Stripe live-mode cutover
// for the landing-page business suite.
//
// It runs in two modes:
//
//	stripe-cutover --dry-run   # show exactly what would change; no provider contact
//	stripe-cutover --apply     # perform the cutover and verify the rail
//
// The three live credentials must already be present in the credential
// authority (identity vrooli/landing-page-business-suite, fields
// stripe-live-publishable-key, stripe-live-secret-key, stripe-live-webhook-secret).
// Values are read inside the authority boundary and are never printed.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"landing-page-business-suite-api/internal/administration"
	"landing-page-business-suite-api/internal/stripecutover"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

type config struct {
	dryRun  bool
	apply   bool
	json    bool
	plans   string
	service string
	apiBase string
}

func run(args []string) error {
	flags := flag.NewFlagSet("stripe-cutover", flag.ContinueOnError)
	var cfg config
	flags.BoolVar(&cfg.dryRun, "dry-run", false, "show what would change without enabling live mode or contacting Stripe (default)")
	flags.BoolVar(&cfg.apply, "apply", false, "perform the cutover and verify the rail")
	flags.BoolVar(&cfg.json, "json", false, "emit JSON output")
	flags.StringVar(&cfg.plans, "plans", "", "path to .vrooli/plans.json (auto-detected when empty)")
	flags.StringVar(&cfg.service, "service", "", "path to .vrooli/service.json (auto-detected when empty)")
	flags.StringVar(&cfg.apiBase, "api-base", "", "Stripe API base (default https://api.stripe.com)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if cfg.apply && cfg.dryRun {
		return fmt.Errorf("choose either --apply or --dry-run, not both")
	}
	if !cfg.apply {
		cfg.dryRun = true
	}

	scenarioRoot, err := resolveScenarioRoot()
	if err != nil {
		return err
	}
	if cfg.plans == "" {
		cfg.plans = filepath.Join(scenarioRoot, ".vrooli", "plans.json")
	}
	if cfg.service == "" {
		cfg.service = filepath.Join(scenarioRoot, ".vrooli", "service.json")
	}
	if cfg.apiBase == "" {
		cfg.apiBase = "https://api.stripe.com"
	}

	readCredential := func(field string) (string, error) {
		return administration.ResolveAuthorityCredential(envKeyForField(field))
	}

	opts := stripecutover.Options{
		PlansPath:      cfg.plans,
		ServicePath:    cfg.service,
		ReadCredential: readCredential,
		BundleKey:      "business_suite",
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	if cfg.dryRun {
		plan, err := stripecutover.DryRun(ctx, opts)
		if err != nil {
			return err
		}
		return emit(cfg.json, plan, printDryRun)
	}

	secret, err := administration.ResolveAuthorityCredential(envKeyForField(stripecutover.LiveSecretField))
	if err != nil {
		return fmt.Errorf("resolve live Stripe secret key: %w", err)
	}
	opts.Provider = stripecutover.NewStripeProvider(stripecutover.NewHTTPRequester(secret, cfg.apiBase))
	result, err := stripecutover.Apply(ctx, opts)
	if err != nil {
		if result != nil {
			_ = emit(cfg.json, result, printApply)
		}
		return err
	}
	return emit(cfg.json, result, printApply)
}

// envKeyForField maps an authority field to the environment-style key the
// administration resolver expects (stripe-live-secret-key -> STRIPE_LIVE_SECRET_KEY).
func envKeyForField(field string) string {
	return strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(field), "-", "_"))
}

// resolveScenarioRoot finds the directory that owns .vrooli/plans.json by
// walking up from the working directory.
func resolveScenarioRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, ".vrooli", "plans.json")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("could not find .vrooli/plans.json from %s", dir)
		}
		dir = parent
	}
}

func emit(asJSON bool, value any, human func(any)) error {
	if asJSON {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(value)
	}
	human(value)
	return nil
}

func printDryRun(value any) {
	plan, ok := value.(*stripecutover.Plan)
	if !ok {
		return
	}
	fmt.Println("Stripe live cutover — DRY RUN (no live mode enabled, no Stripe contact)")
	fmt.Println()
	fmt.Println("Live credentials (values never shown):")
	for _, credential := range plan.Credentials {
		state := "MISSING"
		if credential.Configured {
			state = "configured"
		}
		fmt.Printf("  - %-30s %s\n", credential.Field, state)
	}
	fmt.Println()
	fmt.Printf("Bundle:            %s\n", plan.BundleName)
	fmt.Printf("Catalog environment: %s -> %s\n", orNone(plan.CurrentEnvironment), plan.TargetEnvironment)
	fmt.Printf("STRIPE_MODE:         %s -> %s\n", orNone(plan.CurrentStripeMode), plan.TargetStripeMode)
	fmt.Printf("Live product:        %s (would resolve by name, else create)\n", orNone(plan.CurrentProductID))
	fmt.Println()
	fmt.Printf("Prices to map (%d):\n", len(plan.Prices))
	for _, price := range plan.Prices {
		fmt.Printf("  - %-22s %-6s %8d %s  lookup_key=%s\n", price.PlanName, price.Interval, price.AmountCents, price.Currency, price.LookupKey)
	}
	fmt.Println()
	fmt.Println("File changes:")
	for _, change := range plan.FileChanges {
		fmt.Printf("  ~ %s  %s: %s -> %s\n", change.Path, change.Field, orNone(change.From), change.To)
	}
	if plan.AlreadyCutOver {
		fmt.Println()
		fmt.Println("Catalog is already in production and STRIPE_MODE is already live; re-running would make no changes.")
	}
}

func printApply(value any) {
	result, ok := value.(*stripecutover.Result)
	if !ok {
		return
	}
	fmt.Println("Stripe live cutover — APPLIED")
	fmt.Println()
	fmt.Printf("Live product:   %s (%s)\n", result.LiveProductID, result.ProductAction)
	fmt.Printf("Prices matched: %d  created: %d\n", result.PricesMatched, result.PricesCreated)
	fmt.Printf("Plans rewritten: %d  STRIPE_MODE updated: %t\n", result.PlansRewritten, result.ServiceUpdated)
	fmt.Println()
	fmt.Println("Verification:")
	fmt.Printf("  - STRIPE_MODE:          %s\n", result.Verification.StripeMode)
	fmt.Printf("  - key pair mode:        %s\n", result.Verification.KeyPairMode)
	fmt.Printf("  - catalog loads:        %t\n", result.Verification.CatalogLoads)
	fmt.Printf("  - subscription prices:  %d\n", result.Verification.SubscriptionPrices)
	fmt.Printf("  - credit top-up prices: %d\n", result.Verification.CreditTopupPrices)
	fmt.Printf("  - provider reachable:   %t\n", result.Verification.ProviderReachable)
	for _, message := range result.Verification.Messages {
		fmt.Printf("  - %s\n", message)
	}
}

func orNone(value string) string {
	if strings.TrimSpace(value) == "" {
		return "(none)"
	}
	return value
}
