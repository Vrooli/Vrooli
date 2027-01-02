package commerce

import (
	common "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"testing"
)

func TestWebsiteOfferAttributionIsExclusive(t *testing.T) {
	plan := func(apps map[string]any) *PlanOption {
		return &PlanOption{Metadata: map[string]*common.JsonValue{"app_entitlements": toJsonValue(apps)}}
	}
	one := plan(map[string]any{"hidden": map[string]any{}})
	bundle := plan(map[string]any{"second": map[string]any{}, "hidden": map[string]any{}})
	if singleOfferApp(one) != "hidden" || singleOfferApp(bundle) != "" || singleOfferApp(&PlanOption{}) != "" {
		t.Fatal("incorrect checkout attribution")
	}
	result, err := ShopOffers(&PricingOverview{Monthly: []*PlanOption{one}, Yearly: []*PlanOption{bundle}})
	if err != nil || len(result) != 2 || result[1].Interval != "year" || len(result[1].Apps) != 2 || result[1].Apps[0] != "hidden" {
		t.Fatalf("offers=%+v err=%v", result, err)
	}
}
