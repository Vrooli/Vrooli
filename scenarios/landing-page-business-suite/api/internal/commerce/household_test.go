package commerce

import (
	"testing"

	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
)

func TestHouseholdOfferNeedsOneFixedPriceAndOneAppWithoutCredits(t *testing.T) {
	kind := shared.PlanKind_PLAN_KIND_HOUSEHOLD_LICENSE
	if PlanKindForTier("household") != kind || MapPlanKind("household_license") != kind || PlanKindString(kind) != "household_license" {
		t.Fatal("catalog lost household offer type")
	}
	features := map[string]any{"features": []any{"batch"}}
	offer := func() *PlanOption {
		return &PlanOption{PlanTier: "household", Kind: kind, BillingInterval: shared.BillingInterval_BILLING_INTERVAL_ONE_TIME,
			AmountCents: 7900, Metadata: appEntitlementsMetadata(map[string]any{"image-tools": features})}
	}
	valid := offer()
	grants, err := householdFeatures(valid)
	if err != nil || len(grants) != 1 || grants[0] != "batch" || singleOfferApp(valid) != "image-tools" {
		t.Fatal(grants, err)
	}
	for name, change := range map[string]func(*PlanOption){
		"free":              func(p *PlanOption) { p.AmountCents = 0 },
		"open amount":       func(p *PlanOption) { p.IsVariableAmount = true },
		"intro offer":       func(p *PlanOption) { p.IntroEnabled = true },
		"credits":           func(p *PlanOption) { p.OneTimeBonusCredits = 5 },
		"recurring credits": func(p *PlanOption) { p.MonthlyIncludedCredits = 1 },
		"subscription":      func(p *PlanOption) { p.Kind = shared.PlanKind_PLAN_KIND_SUBSCRIPTION },
		"wrong tier":        func(p *PlanOption) { p.PlanTier = "pro" },
		"unset interval":    func(p *PlanOption) { p.BillingInterval = 0 },
		"no app":            func(p *PlanOption) { p.Metadata = nil },
		"extra app": func(p *PlanOption) {
			p.Metadata = appEntitlementsMetadata(map[string]any{"image-tools": features, "other": features})
		},
		"empty features": func(p *PlanOption) {
			p.Metadata = appEntitlementsMetadata(map[string]any{"image-tools": map[string]any{}})
		},
		"noncanonical app": func(p *PlanOption) { p.Metadata = appEntitlementsMetadata(map[string]any{" bad ": features}) },
	} {
		t.Run(name, func(t *testing.T) {
			p := offer()
			change(p)
			if _, err := householdFeatures(p); err == nil {
				t.Fatal("accepted inconsistent household terms")
			}
		})
	}
}
