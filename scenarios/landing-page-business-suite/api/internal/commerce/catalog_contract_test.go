package commerce

import (
	"errors"
	"testing"

	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
)

func TestNormalizeStripeImportSelections(t *testing.T) {
	selections, validationErrors, err := NormalizeStripeImportSelections([]ImportPlanSelection{
		{PriceID: " price_alpha ", Action: " IMPORT "},
		{PriceID: "price_alpha", Action: "overwrite"},
		{PriceID: "", Action: "skip"},
		{PriceID: "price_beta", Action: "invalid"},
	})
	if err != nil {
		t.Fatalf("NormalizeStripeImportSelections() error = %v", err)
	}
	if len(selections) != 1 || selections[0].PriceID != "price_alpha" || selections[0].Action != "import" {
		t.Fatalf("normalized selections = %#v", selections)
	}
	if len(validationErrors) != 3 {
		t.Fatalf("validation errors = %#v", validationErrors)
	}
}

func TestNormalizeStripeImportSelectionsRejectsNoUsableSelections(t *testing.T) {
	_, validationErrors, err := NormalizeStripeImportSelections([]ImportPlanSelection{{PriceID: "", Action: "import"}})
	if !errors.Is(err, ErrStripeImportNoValidSelections) {
		t.Fatalf("error = %v, want ErrStripeImportNoValidSelections", err)
	}
	if len(validationErrors) != 1 {
		t.Fatalf("validation errors = %#v", validationErrors)
	}
}

func TestBuildPricingOverviewExposesCreditTopupsSeparately(t *testing.T) {
	rangeOf := &shared.AmountRange{MinCents: 500, MaxCents: 50000, StepCents: 100, DefaultCents: 2500}
	overview, err := BuildPricingOverview(&shared.Bundle{BundleKey: "business_suite", Name: "Suite"}, []*shared.PlanOption{
		{PlanName: "Pro", PlanTier: "pro", BillingInterval: shared.BillingInterval_BILLING_INTERVAL_MONTH, DisplayEnabled: true},
		{PlanName: "$10 credits", PlanTier: "credits", BillingInterval: shared.BillingInterval_BILLING_INTERVAL_ONE_TIME, AmountCents: 1000, Currency: "usd", StripePriceId: "price_10", Kind: shared.PlanKind_PLAN_KIND_CREDITS_TOPUP, DisplayEnabled: true, DisplayWeight: 20},
		{PlanName: "Choose your credits", PlanTier: "credits", BillingInterval: shared.BillingInterval_BILLING_INTERVAL_ONE_TIME, Currency: "usd", StripePriceId: "credits_custom_usd", Kind: shared.PlanKind_PLAN_KIND_CREDITS_TOPUP, IsVariableAmount: true, VariableAmount: rangeOf, DisplayEnabled: true, DisplayWeight: 23},
		{PlanName: "Unbounded credits", PlanTier: "credits", BillingInterval: shared.BillingInterval_BILLING_INTERVAL_ONE_TIME, Currency: "usd", StripePriceId: "credits_unbounded", Kind: shared.PlanKind_PLAN_KIND_CREDITS_TOPUP, IsVariableAmount: true, DisplayEnabled: true},
		{PlanName: "Support", PlanTier: "donation", BillingInterval: shared.BillingInterval_BILLING_INTERVAL_ONE_TIME, AmountCents: 1000, Currency: "usd", Kind: shared.PlanKind_PLAN_KIND_SUPPORTER_CONTRIBUTION, DisplayEnabled: true},
	})
	if err != nil {
		t.Fatalf("BuildPricingOverview() error = %v", err)
	}
	if len(overview.CreditTopups) != 2 || overview.CreditTopups[0].StripePriceId != "credits_custom_usd" || overview.CreditTopups[1].StripePriceId != "price_10" {
		t.Fatalf("credit_topups = %#v, want the ranged variable top-up then the fixed pack", overview.CreditTopups)
	}
	if got := overview.CreditTopups[0].GetVariableAmount(); got.GetMinCents() != 500 || got.GetMaxCents() != 50000 || got.GetStepCents() != 100 || got.GetDefaultCents() != 2500 {
		t.Fatalf("variable_amount = %#v", got)
	}
	if len(overview.SupporterContributions) != 1 || overview.SupporterContributions[0].PlanName != "Support" {
		t.Fatalf("supporter_contributions = %#v, want only the supporter contribution", overview.SupporterContributions)
	}
}

func TestNormalizePlanOptionValidatesCreditTopupsFromTheCatalog(t *testing.T) {
	credit := func(id string, cents int64, mutate func(*shared.PlanOption)) *shared.PlanOption {
		plan := &shared.PlanOption{StripePriceId: id, PlanName: "credits", PlanTier: "credits", BillingInterval: shared.BillingInterval_BILLING_INTERVAL_ONE_TIME, AmountCents: cents, Currency: "usd", Kind: shared.PlanKind_PLAN_KIND_CREDITS_TOPUP}
		if mutate != nil {
			mutate(plan)
		}
		return plan
	}
	variable := func(r *shared.AmountRange) func(*shared.PlanOption) {
		return func(plan *shared.PlanOption) { plan.IsVariableAmount, plan.VariableAmount = true, r }
	}
	valid := &shared.AmountRange{MinCents: 500, MaxCents: 50000, StepCents: 100, DefaultCents: 2500}
	accepted := map[string]*shared.PlanOption{
		"fixed pack at any catalog price": credit("price_25", 2500, nil),
		"variable top-up with a range":    credit("credits_custom_usd", 0, variable(valid)),
	}
	for name, plan := range accepted {
		if err := NormalizePlanOption(plan, "business_suite"); err != nil {
			t.Fatalf("%s rejected: %v", name, err)
		}
	}
	rejected := map[string]*shared.PlanOption{
		"fixed pack without a price":         credit("price_zero", 0, nil),
		"range on a fixed pack":              credit("price_10", 1000, func(plan *shared.PlanOption) { plan.VariableAmount = valid }),
		"variable without a range":           credit("credits_custom_usd", 0, variable(nil)),
		"variable with a list amount":        credit("credits_custom_usd", 1000, variable(valid)),
		"variable keyed as a provider price": credit("price_variable", 0, variable(valid)),
		"range with a zero step":             credit("credits_custom_usd", 0, variable(&shared.AmountRange{MinCents: 500, MaxCents: 50000, DefaultCents: 2500})),
		"range max off a step":               credit("credits_custom_usd", 0, variable(&shared.AmountRange{MinCents: 500, MaxCents: 50050, StepCents: 100, DefaultCents: 2500})),
		"range default off a step":           credit("credits_custom_usd", 0, variable(&shared.AmountRange{MinCents: 500, MaxCents: 50000, StepCents: 100, DefaultCents: 2550})),
		"range default outside":              credit("credits_custom_usd", 0, variable(&shared.AmountRange{MinCents: 500, MaxCents: 50000, StepCents: 100, DefaultCents: 100})),
		"variable subscription": credit("pro_custom", 0, func(plan *shared.PlanOption) {
			plan.PlanTier, plan.Kind, plan.BillingInterval = "pro", shared.PlanKind_PLAN_KIND_SUBSCRIPTION, shared.BillingInterval_BILLING_INTERVAL_MONTH
			variable(valid)(plan)
		}),
	}
	for name, plan := range rejected {
		if err := NormalizePlanOption(plan, "business_suite"); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
}

func TestResolveCheckoutAmountFollowsThePlan(t *testing.T) {
	fixed := &shared.PlanOption{StripePriceId: "price_10", AmountCents: 1000}
	variable := &shared.PlanOption{StripePriceId: "credits_custom_usd", IsVariableAmount: true, VariableAmount: &shared.AmountRange{MinCents: 500, MaxCents: 50000, StepCents: 100, DefaultCents: 2500}}
	if got, err := ResolveCheckoutAmount(fixed, 0); err != nil || got != 1000 {
		t.Fatalf("fixed = %d, %v", got, err)
	}
	if got, err := ResolveCheckoutAmount(variable, 2500); err != nil || got != 2500 {
		t.Fatalf("variable = %d, %v", got, err)
	}
	for name, tc := range map[string]struct {
		plan  *shared.PlanOption
		cents int64
	}{
		"fixed plan with an amount":  {fixed, 1000},
		"variable without an amount": {variable, 0},
		"variable below the range":   {variable, 400},
		"variable above the range":   {variable, 50100},
		"variable off a step":        {variable, 2550},
	} {
		if _, err := ResolveCheckoutAmount(tc.plan, tc.cents); !errors.Is(err, ErrInvalidPurchaseAmount) {
			t.Fatalf("%s: error = %v, want ErrInvalidPurchaseAmount", name, err)
		}
	}
}
