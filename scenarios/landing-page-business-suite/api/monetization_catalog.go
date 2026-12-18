package main

import (
	"context"
	"errors"

	"landing-page-business-suite-api/internal/commerce"
	"landing-page-business-suite-api/internal/delivery"
)

// monetizationCatalogAdapter composes the domain-owned catalog readers at the
// API boundary and exposes only neutral catalog identities to conformance.
type monetizationCatalogAdapter struct {
	downloads *delivery.CatalogService
	limits    *commerce.LimitsService
}

func (a monetizationCatalogAdapter) ListAppKeysContext(ctx context.Context, bundleKey string) ([]string, error) {
	if a.downloads == nil {
		return nil, errors.New("download catalog unavailable")
	}
	return a.downloads.ListAppKeysContext(ctx, bundleKey)
}

func (a monetizationCatalogAdapter) ListTierLimitKeys(ctx context.Context, bundleKey string) (map[string][]string, error) {
	if a.limits == nil {
		return nil, errors.New("tier limits unavailable")
	}
	limits, err := a.limits.GetAppLimits(ctx, bundleKey)
	if err != nil {
		return nil, err
	}
	keys := make(map[string][]string, len(limits))
	for tier, values := range limits {
		for _, limit := range values {
			keys[tier] = append(keys[tier], limit.LimitKey)
		}
	}
	return keys, nil
}
