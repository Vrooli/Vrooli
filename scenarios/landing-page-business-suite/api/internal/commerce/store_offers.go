package commerce

// StoreProduct identifies a subscription offer within a configured app.
// An absent Play offer ID means a base-plan purchase, never a wildcard.
type StoreProduct struct {
	Sandbox                               bool
	Store, ProductID, BasePlanID, OfferID string
}

type StoreOffer struct {
	Tier, PriceID, BundleKey string
}

type ResolveStoreOffer func(StoreProduct) (StoreOffer, error)

// ResolveStoreOffer uses the same live catalog that powers web checkout.
// Neither an obsolete startup snapshot nor a provider token selects a tier.
func (s *PlanService) ResolveStoreOffer(key StoreProduct) (StoreOffer, error) {
	if s == nil || s.planStore == nil {
		return StoreOffer{}, ErrReceiptInvalid
	}
	catalog, err := s.GetPricingOverview()
	if err != nil {
		return StoreOffer{}, err
	}
	return matchStoreOffer(catalog, s.BundleKey(), key)
}

func matchStoreOffer(catalog *PricingOverview, bundle string, key StoreProduct) (StoreOffer, error) {
	environment := "production"
	if key.Sandbox {
		environment = "test"
	}
	if catalog.GetBundle().GetBundleKey() != bundle || catalog.GetBundle().GetEnvironment() != environment || bundle == "" || key.ProductID == "" {
		return StoreOffer{}, ErrReceiptInvalid
	}
	var found StoreOffer
	for _, group := range [][]*PlanOption{catalog.Monthly, catalog.Yearly} {
		for _, plan := range group {
			if plan == nil {
				continue
			}
			metadata := plan.Metadata
			var candidate StoreProduct
			switch key.Store {
			case "apple":
				candidate = StoreProduct{Store: "apple", ProductID: metadata["apple_product_id"].GetStringValue()}
			case "google":
				if key.BasePlanID == "" {
					return StoreOffer{}, ErrReceiptInvalid
				}
				candidate = StoreProduct{Store: "google", ProductID: metadata["google_play_product_id"].GetStringValue(), BasePlanID: metadata["google_play_base_plan_id"].GetStringValue(), OfferID: metadata["google_play_offer_id"].GetStringValue()}
			default:
				return StoreOffer{}, ErrReceiptInvalid
			}
			candidate.Sandbox = key.Sandbox
			if key != candidate {
				continue
			}
			if found.PriceID != "" || plan.StripePriceId == "" || plan.PlanTier == "" {
				return StoreOffer{}, ErrReceiptInvalid
			}
			found = StoreOffer{Tier: plan.PlanTier, PriceID: plan.StripePriceId, BundleKey: bundle}
		}
	}
	if found.PriceID == "" {
		return StoreOffer{}, ErrReceiptInvalid
	}
	return found, nil
}
