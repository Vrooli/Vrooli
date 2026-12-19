package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/vrooli/packages/monetization-go/pricing"
	lpbs "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	clients "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/landing_page_business_suite_v1connect"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
)

const subscriptionAppKey = "web-console"
const subscriptionBundleKey = "business_suite"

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
	var storefront string
	// The installation selects the public catalog. Browser host only determines
	// where a customer can open the corresponding storefront.
	if lpbsLifecycleManaged() {
		if _, localErr := discovery.ResolveScenarioURLDefault(ctx, lpbsScenario); localErr == nil {
			ui, uiErr := discovery.ResolveExternalURL(ctx, lpbsScenario, discovery.ExternalHost(r))
			if uiErr != nil {
				writeRequestCatalogError(w, r, "subscription.plans", "subscription_authority_unavailable", "Storefront is temporarily unavailable")
				return
			}
			storefront = ui
		}
	}
	overview, err := s.lpbsPricing(ctx)
	if err != nil {
		writeRequestCatalogError(w, r, "subscription.plans", "subscription_authority_unavailable", "Plans are temporarily unavailable")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, pricing.LocalOptions(subscriptionAppKey, overview, storefront))
}

const lpbsScenario = "landing-page-business-suite"

func lpbsLifecycleManaged() bool { return os.Getenv("VROOLI_LIFECYCLE_MANAGED") == "true" }

// lpbsCatalogBase is the LPBS API that serves this installation's public
// catalog: the lifecycle-managed scenario when one runs here, otherwise the
// linked subscription authority.
func (s *Server) lpbsCatalogBase(ctx context.Context) string {
	if lpbsLifecycleManaged() {
		if local, err := discovery.ResolveScenarioURLDefault(ctx, lpbsScenario); err == nil {
			return strings.TrimRight(local, "/")
		}
	}
	if s == nil || s.subscriptionResolver == nil {
		return ""
	}
	return strings.TrimRight(s.subscriptionResolver.LPBSBaseURL, "/")
}

// lpbsPricing reads the live public catalog. Prices, credit conversion and
// top-up bounds come only from here; Web Console keeps no local price table.
func (s *Server) lpbsPricing(ctx context.Context) (*shared.PricingOverview, error) {
	base := s.lpbsCatalogBase(ctx)
	if base == "" {
		return nil, errors.New("pricing authority unavailable")
	}
	response, err := clients.NewPricingServiceClient(http.DefaultClient, base).GetPricing(ctx, connect.NewRequest(&lpbs.GetPricingRequest{BundleKey: subscriptionBundleKey}))
	if err != nil {
		return nil, err
	}
	if response.Msg.GetPricing() == nil || response.Msg.GetPricing().GetBundle() == nil {
		return nil, errors.New("pricing authority returned no bundle")
	}
	return response.Msg.GetPricing(), nil
}
