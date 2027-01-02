package pricing

import (
	"testing"

	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
)

func TestTopUpOptionsPutVariableFirstThenFixedByAmount(t *testing.T) {
	topup := func(id string, cents int64) *shared.PlanOption {
		return &shared.PlanOption{StripePriceId: id, PlanName: id, Currency: "usd", Kind: shared.PlanKind_PLAN_KIND_CREDITS_TOPUP, AmountCents: cents, DisplayEnabled: true}
	}
	variable := topup("credits_custom_usd", 0)
	variable.IsVariableAmount = true
	variable.VariableAmount = &shared.AmountRange{MinCents: 500, MaxCents: 50000, StepCents: 100, DefaultCents: 2500}
	hidden := topup("price_hidden", 2000)
	hidden.DisplayEnabled = false
	brokenRange := topup("credits_broken", 0)
	brokenRange.IsVariableAmount = true
	brokenRange.VariableAmount = &shared.AmountRange{MinCents: 500, MaxCents: 50000, StepCents: 100, DefaultCents: 2550}
	unranged := topup("credits_unranged", 0)
	unranged.IsVariableAmount = true
	subscription := topup("price_sub", 1000)
	subscription.Kind = shared.PlanKind_PLAN_KIND_SUBSCRIPTION
	overview := &shared.PricingOverview{
		Bundle:       &shared.Bundle{CreditsPerUsd: 1_000_000, DisplayCreditsMultiplier: 0.001, DisplayCreditsLabel: "credits", Environment: "test"},
		CreditTopups: []*shared.PlanOption{topup("price_100", 10000), topup("price_10", 1000), hidden, brokenRange, unranged, subscription, topup("price_free", 0), variable, topup("price_50", 5000)},
	}
	got := TopUpOptions(overview)
	ids := []string{}
	for _, option := range got {
		ids = append(ids, option.PriceID)
	}
	want := []string{"credits_custom_usd", "price_10", "price_50", "price_100"}
	if len(ids) != len(want) {
		t.Fatalf("ids = %v, want %v", ids, want)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("ids = %v, want %v", ids, want)
		}
	}
	first := got[0]
	if first.Variable == nil || *first.Variable != (AmountRange{MinCents: 500, MaxCents: 50000, StepCents: 100, DefaultCents: 2500}) || first.Cents != 2500 {
		t.Fatalf("variable option = %#v", first)
	}
	if first.Currency != "USD" || first.CreditLabel != "credits" || !first.TestMode || first.DisplayCreditsPerCent != 10 {
		t.Fatalf("display fields = %#v", first)
	}
	if got[1].Variable != nil || got[1].Cents != 1000 {
		t.Fatalf("fixed option = %#v", got[1])
	}
}

func TestTopUpOptionsNeedACreditConversion(t *testing.T) {
	overview := &shared.PricingOverview{Bundle: &shared.Bundle{}, CreditTopups: []*shared.PlanOption{{StripePriceId: "price_10", PlanName: "$10", Currency: "usd", Kind: shared.PlanKind_PLAN_KIND_CREDITS_TOPUP, AmountCents: 1000, DisplayEnabled: true}}}
	if got := TopUpOptions(overview); len(got) != 0 {
		t.Fatalf("options without a conversion = %#v", got)
	}
}

func TestAmountRangeAccepts(t *testing.T) {
	r := AmountRange{MinCents: 500, MaxCents: 50000, StepCents: 100}
	for cents, want := range map[int64]bool{400: false, 500: true, 2500: true, 2550: false, 50000: true, 50100: false} {
		if r.Accepts(cents) != want {
			t.Fatalf("Accepts(%d) = %v, want %v", cents, !want, want)
		}
	}
}
