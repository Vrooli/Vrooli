package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/vrooli/packages/monetization-go/pricing"
	lpbs "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	clients "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/landing_page_business_suite_v1connect"
)

const accountOfferAppKey = "prompt-manager"
const accountOfferBundleKey = "business_suite"

type accountPlanOffer struct {
	pricing.Option
	ReviewURL string `json:"reviewUrl,omitempty"`
}

type accountPlansResponse struct {
	Plans          []accountPlanOffer `json:"plans"`
	SupporterPlans []accountPlanOffer `json:"supporterPlans,omitempty"`
}

// mountAccountOffers exposes the owner catalog and review links without
// duplicating pricing or accepting browser-selected amounts. Checkout stays on
// the LPBS storefront.
func mountAccountOffers(v1 *mux.Router, transport http.RoundTripper) {
	v1.HandleFunc("/account/plans", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
		defer cancel()
		base, storefront, err := accountOfferBase(ctx, r)
		if err != nil {
			writeAccountOfferError(w, http.StatusServiceUnavailable, "Plans are temporarily unavailable")
			return
		}
		clientTransport := http.DefaultTransport
		if transport != nil {
			clientTransport = transport
		}
		client := clients.NewPricingServiceClient(&http.Client{Transport: clientTransport, Timeout: 5 * time.Second}, strings.TrimRight(base, "/"))
		response, err := client.GetPricing(ctx, connect.NewRequest(&lpbs.GetPricingRequest{BundleKey: accountOfferBundleKey}))
		if err != nil || response.Msg.Pricing == nil {
			writeAccountOfferError(w, http.StatusServiceUnavailable, "Plans are temporarily unavailable")
			return
		}
		options := pricing.LocalOptions(accountOfferAppKey, response.Msg.Pricing, storefront)
		plans := make([]accountPlanOffer, 0, len(options))
		for _, option := range options {
			plans = append(plans, resolveAccountOffer(option, base))
		}
		supporters := pricing.LocalSupporterOptions(accountOfferAppKey, response.Msg.Pricing, storefront)
		supporterPlans := make([]accountPlanOffer, 0, len(supporters))
		for _, option := range supporters {
			supporterPlans = append(supporterPlans, resolveAccountOffer(option, base))
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(accountPlansResponse{Plans: plans, SupporterPlans: supporterPlans})
	}).Methods(http.MethodGet)
}

func resolveAccountOffer(option pricing.Option, base string) accountPlanOffer {
	offer := accountPlanOffer{Option: option}
	if option.ReviewPath != "" {
		if strings.HasPrefix(option.ReviewPath, "http://") || strings.HasPrefix(option.ReviewPath, "https://") {
			offer.ReviewURL = option.ReviewPath
		} else {
			origin := option.ReviewOrigin
			if origin == "" {
				origin = strings.TrimRight(base, "/")
			}
			if parsed, parseErr := url.Parse(origin); parseErr == nil && parsed.Scheme != "" {
				if reference, refErr := url.Parse(option.ReviewPath); refErr == nil {
					offer.ReviewURL = parsed.ResolveReference(reference).String()
				}
			}
		}
	}
	return offer
}

func accountOfferBase(ctx context.Context, r *http.Request) (string, string, error) {
	base := strings.TrimSpace(os.Getenv("LPBS_URL"))
	storefront := strings.TrimSpace(os.Getenv("PROMPT_MANAGER_BILLING_URL"))
	if os.Getenv("VROOLI_LIFECYCLE_MANAGED") == "true" {
		const owner = "landing-page-business-suite"
		local, err := discovery.ResolveScenarioURLDefault(ctx, owner)
		if err == nil {
			base = local
			ui, uiErr := discovery.ResolveExternalURL(ctx, owner, discovery.ExternalHost(r))
			if uiErr == nil && strings.TrimSpace(ui) != "" {
				storefront = ui
			}
		}
	}
	if base == "" {
		return "", "", http.ErrNoLocation
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme == "" || parsed.Hostname() == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", "", http.ErrNoLocation
	}
	if parsed.Scheme != "https" && !(parsed.Scheme == "http" && (parsed.Hostname() == "localhost" || parsed.Hostname() == "127.0.0.1" || parsed.Hostname() == "::1")) {
		return "", "", http.ErrNoLocation
	}
	if storefront != "" {
		if parsedStorefront, parseErr := url.Parse(storefront); parseErr != nil || parsedStorefront.Scheme == "" || parsedStorefront.Hostname() == "" {
			storefront = ""
		}
	}
	return base, storefront, nil
}

func writeAccountOfferError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": message})
}
