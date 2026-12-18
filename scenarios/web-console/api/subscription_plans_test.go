package main

import (
	"encoding/json"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
	"github.com/vrooli/vrooli/packages/monetization-go/pricing"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
	"net/http/httptest"
	"os"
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
	got := pricing.Options(subscriptionAppKey, &shared.PricingOverview{Bundle: &shared.Bundle{DisplayCreditsMultiplier: 0.1, DisplayCreditsLabel: "tokens"}, Monthly: []*shared.PlanOption{nil, hidden, topup, variable, invalid, plan()}, Yearly: []*shared.PlanOption{year}})
	if len(got) != 2 || got[0].Currency != "USD" || got[0].Cents != 1250 || got[1].Period != "year" || got[1].MonthlyCredits != 5.5 || got[1].CreditLabel != "tokens" || got[1].Cents != 12000 {
		t.Fatalf("unexpected plans: %+v", got)
	}
}

// Opt in to a read-only smoke check against the running public LPBS catalog.
func TestSubscriptionOptionsFromLPBS(t *testing.T) {
	base := os.Getenv("TEST_LPBS_PRICING_URL")
	if base == "" {
		t.Skip("set TEST_LPBS_PRICING_URL to exercise the running catalog")
	}
	server := Server{subscriptionResolver: &credentialclient.ConsumerSessionResolver{LPBSBaseURL: base}}
	req := httptest.NewRequest("GET", "http://localhost/api/v1/auth/subscription/plans", nil)
	req.RemoteAddr = "127.0.0.1:9000"
	req.Header.Set("Origin", "http://localhost")
	rec := httptest.NewRecorder()
	server.subscriptionPlansHandler(rec, req)
	var options []pricing.Option
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(rec.Body.Bytes(), &options) != nil {
		t.Fatalf("catalog response %d: %.180s", rec.Code, rec.Body.String())
	}
	counts := map[string]int{}
	for _, o := range options {
		counts[o.Scope]++
	}
	t.Logf("LPBS public offers by scope: %v", counts)
}
