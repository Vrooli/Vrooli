package main

import (
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
	"testing"
)

func TestSubscriptionOptionsKeepPublicRecurringPrices(t *testing.T) {
	plan := func() *shared.PlanOption {
		return &shared.PlanOption{PlanName: "Solo", PlanTier: "solo", Currency: "usd", DisplayEnabled: true, Kind: shared.PlanKind_PLAN_KIND_SUBSCRIPTION, AmountCents: 1250, MonthlyIncludedCredits: 55}
	}
	hidden, topup, variable, invalid, year := plan(), plan(), plan(), plan(), plan()
	hidden.DisplayEnabled = false
	topup.Kind = shared.PlanKind_PLAN_KIND_CREDITS_TOPUP
	variable.IsVariableAmount = true
	invalid.Currency = "???"
	year.AmountCents = 12000
	got := subscriptionOptions(&shared.PricingOverview{Bundle: &shared.Bundle{DisplayCreditsMultiplier: 0.1, DisplayCreditsLabel: "tokens"}, Monthly: []*shared.PlanOption{nil, hidden, topup, variable, invalid, plan()}, Yearly: []*shared.PlanOption{year}})
	if len(got) != 2 || got[0].Currency != "USD" || got[0].Cents != 1250 || got[1].Period != "year" || got[1].MonthlyCredits != 5.5 || got[1].CreditLabel != "tokens" || got[1].Cents != 12000 {
		t.Fatalf("unexpected plans: %+v", got)
	}
}
