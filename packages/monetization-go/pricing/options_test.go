package pricing

import (
	common "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
	"testing"
)

func TestSupporterOptionsProjectOnlyFixedContributions(t *testing.T) {
	object := func(fields map[string]*common.JsonValue) *common.JsonValue {
		return &common.JsonValue{Kind: &common.JsonValue_ObjectValue{ObjectValue: &common.JsonObject{Fields: fields}}}
	}
	plan := func(name string, cents int64, metadata map[string]*common.JsonValue) *shared.PlanOption {
		return &shared.PlanOption{
			PlanName: name, PlanTier: "donation", Currency: "usd", Kind: shared.PlanKind_PLAN_KIND_SUPPORTER_CONTRIBUTION,
			BillingInterval: shared.BillingInterval_BILLING_INTERVAL_ONE_TIME, AmountCents: cents, StripePriceId: "price_" + name,
			DisplayEnabled: true, Metadata: metadata,
		}
	}
	app := plan("Pond", 500, map[string]*common.JsonValue{"app_entitlements": object(map[string]*common.JsonValue{"a": object(nil)})})
	catalog := plan("Garden", 1000, nil)
	wrongApp := plan("Other", 1500, map[string]*common.JsonValue{"app_entitlements": object(map[string]*common.JsonValue{"b": object(nil)})})
	hidden := plan("Hidden", 2500, nil)
	hidden.DisplayEnabled = false
	variable := plan("Variable", 3000, nil)
	variable.IsVariableAmount = true
	overview := &shared.PricingOverview{
		Bundle:                 &shared.Bundle{Environment: "production"},
		SupporterContributions: []*shared.PlanOption{catalog, hidden, variable, wrongApp, app},
	}
	options := SupporterOptions("a", overview)
	if len(options) != 2 || options[0].Name != "Pond" || options[0].Scope != "app" || options[0].Cents != 500 ||
		options[0].Kind != "supporter_contribution" || options[0].Period != "one_time" ||
		options[0].ReviewPath != "/checkout?price_id=price_Pond" || options[0].PriceID != "price_Pond" || options[1].Name != "Garden" || options[1].Scope != "catalog" {
		t.Fatal(options)
	}
	overview.Bundle.Environment = "test"
	options = LocalSupporterOptions("a", overview, "http://localhost:23224")
	if len(options) != 2 || options[0].ReviewOrigin != "http://localhost:23224" || options[0].ReviewPath == "" || !options[0].TestMode {
		t.Fatal(options)
	}
	if got := Options("a", overview); len(got) != 0 {
		t.Fatalf("supporter contributions leaked into subscription options: %#v", got)
	}
}

func TestAppOffersFollowOwnerScopeAndAmount(t *testing.T) {
	object := func(fields map[string]*common.JsonValue) *common.JsonValue {
		return &common.JsonValue{Kind: &common.JsonValue_ObjectValue{ObjectValue: &common.JsonObject{Fields: fields}}}
	}
	plan := func(keys ...string) *shared.PlanOption {
		fields := map[string]*common.JsonValue{}
		for _, k := range keys {
			fields[k] = object(nil)
		}
		return &shared.PlanOption{PlanName: "Solo", Currency: "USD", Kind: shared.PlanKind_PLAN_KIND_SUBSCRIPTION, DisplayEnabled: true, AmountCents: 987, StripePriceId: "price_test", Metadata: map[string]*common.JsonValue{"app_entitlements": object(fields)}}
	}
	app := plan("a")
	legacy := plan()
	legacy.Metadata = nil
	catalog := &shared.PricingOverview{Bundle: &shared.Bundle{Environment: "production"}, Monthly: []*shared.PlanOption{plan("b"), plan("a", "b"), plan(), legacy, app, plan("a", " ")}}
	options := Options("a", catalog)
	if len(options) != 3 || options[0].Scope != "app" || options[0].ReviewPath != "/checkout?price_id=price_test" || options[0].PriceID != "price_test" || options[1].Scope != "bundle" || options[1].AppCount != 2 || options[2].Scope != "catalog" {
		t.Fatal(options)
	}
	app.AmountCents = 456
	catalog.Bundle.Environment = "test"
	if got := Options("a", catalog)[0]; got.Cents != 456 || got.ReviewPath != "" {
		t.Fatal(got)
	}
}
