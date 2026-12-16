package main

import (
	"context"
	"net/http"
	"os"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/vrooli/packages/monetization-go/pricing"
	lpbs "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	clients "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/landing_page_business_suite_v1connect"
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
	base := s.subscriptionResolver.LPBSBaseURL
	var storefront string
	// The installation selects the public catalog. Browser host only determines
	// where a customer can open the corresponding storefront.
	if os.Getenv("VROOLI_LIFECYCLE_MANAGED") == "true" {
		const owner = "landing-page-business-suite"
		local, err := discovery.ResolveScenarioURLDefault(ctx, owner)
		if err == nil {
			ui, uiErr := discovery.ResolveExternalURL(ctx, owner, discovery.ExternalHost(r))
			if uiErr != nil {
				writeRequestCatalogError(w, r, "subscription.plans", "subscription_authority_unavailable", "Storefront is temporarily unavailable")
				return
			}
			base, storefront = local, ui
		}
	}
	client := clients.NewPricingServiceClient(http.DefaultClient, strings.TrimRight(base, "/"))
	response, err := client.GetPricing(ctx, connect.NewRequest(&lpbs.GetPricingRequest{BundleKey: subscriptionBundleKey}))
	if err != nil || response.Msg.Pricing == nil {
		writeRequestCatalogError(w, r, "subscription.plans", "subscription_authority_unavailable", "Plans are temporarily unavailable")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, pricing.LocalOptions(subscriptionAppKey, response.Msg.Pricing, storefront))
}
