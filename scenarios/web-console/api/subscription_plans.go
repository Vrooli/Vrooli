package main

import (
	"context"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	lpbs "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	clients "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/landing_page_business_suite_v1connect"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
)

// Keep private provider identifiers, metadata and purchase tokens out of the comparison.
type subscriptionOption struct {
	Name           string  `json:"name"`
	Tier           string  `json:"tier"`
	Period         string  `json:"period"`
	Cents          int64   `json:"cents"`
	Currency       string  `json:"currency"`
	CreditLabel    string  `json:"creditLabel"`
	MonthlyCredits float64 `json:"monthlyCredits"`
	Intro          bool    `json:"intro"`
}

func subscriptionOptions(pricing *shared.PricingOverview) []subscriptionOption {
	options := []subscriptionOption{}
	multiplier := pricing.GetBundle().GetDisplayCreditsMultiplier()
	if multiplier <= 0 {
		multiplier = 1
	}
	label := strings.TrimSpace(pricing.GetBundle().GetDisplayCreditsLabel())
	if label == "" {
		label = "credits"
	}
	for _, group := range []struct {
		period string
		plans  []*shared.PlanOption
	}{{"month", pricing.GetMonthly()}, {"year", pricing.GetYearly()}} {
		for _, p := range group.plans {
			if !p.GetDisplayEnabled() || p.GetKind() != shared.PlanKind_PLAN_KIND_SUBSCRIPTION || p.GetIsVariableAmount() || p.GetAmountCents() < 0 || p.GetMonthlyIncludedCredits() < 0 || strings.TrimSpace(p.GetPlanName()) == "" {
				continue
			}
			currency := strings.ToUpper(strings.TrimSpace(p.GetCurrency()))
			if len(currency) != 3 || strings.Trim(currency, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
				continue
			}
			options = append(options, subscriptionOption{Name: p.PlanName, Tier: p.PlanTier, Period: group.period, Cents: p.AmountCents, Currency: currency, CreditLabel: label, MonthlyCredits: float64(p.MonthlyIncludedCredits) * multiplier, Intro: p.IntroEnabled})
		}
	}
	return options
}

func (s *Server) subscriptionPlansHandler(w http.ResponseWriter, r *http.Request) {
	if !webConsoleSameOrigin(w, r) {
		return
	}
	if s.subscriptionResolver == nil || s.subscriptionResolver.LPBSBaseURL == "" {
		writeRequestCatalogError(w, r, "subscription.plans", "subscription_authority_unavailable", "Plans are temporarily unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	client := clients.NewPricingServiceClient(http.DefaultClient, strings.TrimRight(s.subscriptionResolver.LPBSBaseURL, "/"))
	response, err := client.GetPricing(ctx, connect.NewRequest(&lpbs.GetPricingRequest{}))
	if err != nil || response.Msg.Pricing == nil {
		writeRequestCatalogError(w, r, "subscription.plans", "subscription_authority_unavailable", "Plans are temporarily unavailable")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, subscriptionOptions(response.Msg.Pricing))
}
