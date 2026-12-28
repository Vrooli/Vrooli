package commerce

import "sort"

// ShopOffer is the public recurring price and its exact app coverage. A
// shared offer belongs in the price list once, never once per app as revenue.
type ShopOffer struct {
	Name     string   `json:"name"`
	Apps     []string `json:"apps"`
	Amount   int64    `json:"amount"`
	Currency string   `json:"currency"`
	Interval string   `json:"interval"`
}

func ShopOffers(pricing *PricingOverview) ([]ShopOffer, error) {
	result := []ShopOffer{}
	for _, group := range []struct {
		period string
		plans  []*PlanOption
	}{{"month", pricing.GetMonthly()}, {"year", pricing.GetYearly()}} {
		for _, plan := range group.plans {
			declarations, declared, err := parseAppEntitlementDeclarations(plan.GetMetadata())
			if err != nil {
				return nil, err
			}
			if !declared {
				continue
			}
			apps := make([]string, 0, len(declarations))
			for app := range declarations {
				apps = append(apps, app)
			}
			sort.Strings(apps)
			result = append(result, ShopOffer{Name: plan.PlanName, Apps: apps, Amount: plan.AmountCents, Currency: plan.Currency, Interval: group.period})
		}
	}
	return result, nil
}
