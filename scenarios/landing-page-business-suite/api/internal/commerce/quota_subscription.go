package commerce

import "context"

// QuotaTier resolves admission from a fresh subscription snapshot. The
// display cache may include a canceled plan or a different application.
// Only the account owner's usable subscriptions can grant this bundle's
// quota. The snapshot already orders them by recency.
func (s *Service) QuotaTier(ctx context.Context, identity string) (string, error) {
	if s == nil || s.bundleKey == "" || s.normalizeEmail(identity) == "" {
		return "", ErrQuotaUnavailable
	}
	snapshot, err := s.subscriptions(ctx, s.normalizeEmail(identity), "")
	if err != nil {
		return "", err
	}
	for _, record := range snapshot.active {
		bundle, tier := record.bundleKey, record.planTier
		if (bundle == "" || tier == "") && record.priceID != "" {
			plan, err := s.planService.GetPlanByPriceID(record.priceID)
			if err != nil || plan == nil {
				continue
			}
			if bundle == "" {
				bundle = plan.BundleKey
			}
			if tier == "" {
				tier = plan.PlanTier
			}
		}
		if bundle != s.bundleKey {
			continue
		}
		return NormalizePlanTier(tier)
	}
	return "free", nil
}
