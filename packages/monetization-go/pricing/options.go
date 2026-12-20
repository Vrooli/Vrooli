// Package pricing projects LPBS public offers for a single application.
package pricing

import (
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
	"net/url"
	"sort"
	"strings"
)

// Option carries public display fields and a path for reviewing the exact offer.
type Option struct {
	TestMode       bool    `json:"testMode,omitempty"`
	ReviewOrigin   string  `json:"reviewOrigin,omitempty"`
	Scope          string  `json:"scope"`
	AppCount       int     `json:"appCount,omitempty"`
	ReviewPath     string  `json:"reviewPath,omitempty"`
	PriceID        string  `json:"priceId,omitempty"`
	Name           string  `json:"name"`
	Tier           string  `json:"tier"`
	Kind           string  `json:"kind,omitempty"`
	Period         string  `json:"period"`
	Cents          int64   `json:"cents"`
	Currency       string  `json:"currency"`
	CreditLabel    string  `json:"creditLabel"`
	MonthlyCredits float64 `json:"monthlyCredits"`
	Intro          bool    `json:"intro"`
}

func Options(appKey string, pricing *shared.PricingOverview) []Option {
	return options(appKey, pricing, "")
}

// LocalOptions links sandbox prices only to the discovered sandbox storefront.
func LocalOptions(appKey string, pricing *shared.PricingOverview, storefront string) []Option {
	if pricing.GetBundle().GetEnvironment() != "test" {
		return Options(appKey, pricing)
	}
	return options(appKey, pricing, storefront)
}

func options(appKey string, pricing *shared.PricingOverview, storefront string) []Option {
	options := []Option{}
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
			scope, count := coverage(p, appKey)
			if scope == "" {
				continue
			}
			var review string
			if (pricing.GetBundle().GetEnvironment() == "production" || storefront != "") && p.GetStripePriceId() != "" {
				review = "/checkout?price_id=" + url.QueryEscape(p.GetStripePriceId())
			}
			options = append(options, Option{ReviewOrigin: storefront, TestMode: pricing.GetBundle().GetEnvironment() == "test", Scope: scope, AppCount: count, ReviewPath: review, PriceID: p.GetStripePriceId(), Name: p.PlanName, Tier: p.PlanTier, Kind: "subscription", Period: group.period, Cents: p.AmountCents, Currency: currency, CreditLabel: label, MonthlyCredits: float64(p.MonthlyIncludedCredits) * multiplier, Intro: p.IntroEnabled})
		}
	}
	sort.SliceStable(options, func(i, j int) bool {
		return options[i].Scope == "app" && options[j].Scope != "app"
	})
	return options
}

// SupporterOptions projects standalone one-time supporter contributions. They
// are optional support paths and never represent credits or subscriptions.
func SupporterOptions(appKey string, pricing *shared.PricingOverview) []Option {
	return supporterOptions(appKey, pricing, "")
}

// LocalSupporterOptions links sandbox supporter offers only to the sandbox storefront.
func LocalSupporterOptions(appKey string, pricing *shared.PricingOverview, storefront string) []Option {
	if pricing.GetBundle().GetEnvironment() != "test" {
		return supporterOptions(appKey, pricing, "")
	}
	return supporterOptions(appKey, pricing, storefront)
}

func supporterOptions(appKey string, pricing *shared.PricingOverview, storefront string) []Option {
	options := []Option{}
	multiplier := pricing.GetBundle().GetDisplayCreditsMultiplier()
	if multiplier <= 0 {
		multiplier = 1
	}
	label := strings.TrimSpace(pricing.GetBundle().GetDisplayCreditsLabel())
	if label == "" {
		label = "credits"
	}
	for _, p := range pricing.GetSupporterContributions() {
		if !p.GetDisplayEnabled() || p.GetKind() != shared.PlanKind_PLAN_KIND_SUPPORTER_CONTRIBUTION || p.GetIsVariableAmount() || p.GetAmountCents() <= 0 || strings.TrimSpace(p.GetPlanName()) == "" {
			continue
		}
		currency := strings.ToUpper(strings.TrimSpace(p.GetCurrency()))
		if len(currency) != 3 || strings.Trim(currency, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
			continue
		}
		scope, count := coverage(p, appKey)
		if scope == "" {
			continue
		}
		var review string
		if (pricing.GetBundle().GetEnvironment() == "production" || storefront != "") && p.GetStripePriceId() != "" {
			review = "/checkout?price_id=" + url.QueryEscape(p.GetStripePriceId())
		}
		options = append(options, Option{ReviewOrigin: storefront, TestMode: pricing.GetBundle().GetEnvironment() == "test", Scope: scope, AppCount: count, ReviewPath: review, PriceID: p.GetStripePriceId(), Name: p.PlanName, Tier: p.PlanTier, Kind: "supporter_contribution", Period: "one_time", Cents: p.AmountCents, Currency: currency, CreditLabel: label, MonthlyCredits: 0, Intro: false})
	}
	sort.SliceStable(options, func(i, j int) bool {
		return options[i].Cents < options[j].Cents
	})
	return options
}

// Older catalog entries without coverage remain discoverable separately.
// Never infer coverage from a tier name, price or display order.
func coverage(p *shared.PlanOption, appKey string) (string, int) {
	value, declared := p.GetMetadata()["app_entitlements"]
	if !declared {
		return "catalog", 0
	}
	grants := value.GetObjectValue().GetFields()
	if appKey == "" || grants[appKey] == nil {
		return "", 0
	}
	for key, grant := range grants {
		if key == "" || strings.TrimSpace(key) != key || grant.GetObjectValue() == nil {
			return "", 0
		}
	}
	if len(grants) == 1 {
		return "app", 1
	}
	return "bundle", len(grants)
}
