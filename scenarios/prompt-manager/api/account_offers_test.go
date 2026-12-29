package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	common "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	lpbs "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	clients "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/landing_page_business_suite_v1connect"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
)

type fakePricingServer struct {
	clients.UnimplementedPricingServiceHandler
	overview *shared.PricingOverview
}

func (f fakePricingServer) GetPricing(_ context.Context, _ *connect.Request[lpbs.GetPricingRequest]) (*connect.Response[lpbs.GetPricingResponse], error) {
	return connect.NewResponse(&lpbs.GetPricingResponse{Pricing: f.overview}), nil
}

func testPricingOverview() *shared.PricingOverview {
	return &shared.PricingOverview{
		Bundle: &shared.Bundle{BundleKey: "business_suite", Name: "Business Suite", Environment: "production", DisplayCreditsMultiplier: 0.1, DisplayCreditsLabel: "credits"},
		Monthly: []*shared.PlanOption{
			{
				StripePriceId: "price_solo", PlanName: "Solo", PlanTier: "solo", BillingInterval: shared.BillingInterval_BILLING_INTERVAL_MONTH,
				AmountCents: 2900, Currency: "usd", DisplayEnabled: true, MonthlyIncludedCredits: 1000,
				Kind: shared.PlanKind_PLAN_KIND_SUBSCRIPTION,
				Metadata: map[string]*common.JsonValue{"app_entitlements": jsonObject(map[string]*common.JsonValue{
					"prompt-manager": jsonObject(map[string]*common.JsonValue{}),
				})},
			},
		},
		Yearly: []*shared.PlanOption{
			{
				StripePriceId: "price_pro", PlanName: "Pro", PlanTier: "pro", BillingInterval: shared.BillingInterval_BILLING_INTERVAL_YEAR,
				AmountCents: 7900, Currency: "usd", DisplayEnabled: true, MonthlyIncludedCredits: 5000,
				Kind: shared.PlanKind_PLAN_KIND_SUBSCRIPTION,
			},
		},
		SupporterContributions: []*shared.PlanOption{
			{
				StripePriceId: "price_support", PlanName: "Support the project", PlanTier: "donation",
				BillingInterval: shared.BillingInterval_BILLING_INTERVAL_ONE_TIME, AmountCents: 500,
				Currency: "usd", DisplayEnabled: true, Kind: shared.PlanKind_PLAN_KIND_SUPPORTER_CONTRIBUTION,
			},
		},
	}
}

func TestAccountPlansProxyProjectsOwnerCatalog(t *testing.T) {
	handler, base := startFakePricingConnect(t, testPricingOverview())
	t.Cleanup(handler.Close)
	u, _ := url.Parse(base)
	t.Setenv("LPBS_URL", base)
	t.Setenv("VROOLI_LIFECYCLE_MANAGED", "")
	router := mux.NewRouter()
	mountAccountOffers(router.PathPrefix("/api/v1").Subrouter(), nil)
	req := httptest.NewRequest(http.MethodGet, "http://localhost/api/v1/account/plans", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("missing no-store: %v", w.Header())
	}
	var response accountPlansResponse
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Plans) != 2 || response.Plans[0].Name != "Solo" || response.Plans[0].Tier != "solo" || response.Plans[1].ReviewURL == "" {
		t.Fatalf("unexpected plans: %+v", response.Plans)
	}
	if !strings.HasPrefix(response.Plans[1].ReviewURL, u.Scheme+"://"+u.Host+"/checkout?price_id=") {
		t.Fatalf("review URL did not resolve against authority origin: %s", response.Plans[1].ReviewURL)
	}
	if len(response.SupporterPlans) != 1 || response.SupporterPlans[0].Kind != "supporter_contribution" ||
		response.SupporterPlans[0].Period != "one_time" || response.SupporterPlans[0].Cents != 500 ||
		!strings.HasPrefix(response.SupporterPlans[0].ReviewURL, u.Scheme+"://"+u.Host+"/checkout?price_id=") {
		t.Fatalf("unexpected supporter plans: %+v", response.SupporterPlans)
	}
}

func TestAccountPlansProxyRefusesMissingOrInsecureAuthority(t *testing.T) {
	t.Setenv("LPBS_URL", "")
	t.Setenv("VROOLI_LIFECYCLE_MANAGED", "")
	router := mux.NewRouter()
	mountAccountOffers(router.PathPrefix("/api/v1").Subrouter(), nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://localhost/api/v1/account/plans", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("missing authority status = %d", w.Code)
	}
	t.Setenv("LPBS_URL", "http://billing.example")
	w = httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://localhost/api/v1/account/plans", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("insecure authority status = %d", w.Code)
	}
}

func jsonObject(fields map[string]*common.JsonValue) *common.JsonValue {
	return &common.JsonValue{Kind: &common.JsonValue_ObjectValue{ObjectValue: &common.JsonObject{Fields: fields}}}
}

func startFakePricingConnect(t *testing.T, overview *shared.PricingOverview) (*httptest.Server, string) {
	t.Helper()
	mux := http.NewServeMux()
	path, handler := clients.NewPricingServiceHandler(fakePricingServer{overview: overview})
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	return server, server.URL
}
