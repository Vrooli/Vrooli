package entitlement

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/consumeridentity"
	"github.com/vrooli/api-core/database"
	lpbs "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	clients "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/landing_page_business_suite_v1connect"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
	"google.golang.org/protobuf/encoding/protojson"
	"image-tools/internal/access"
)

func TestDesktopShopRequiresPackagedOrigin(t *testing.T) {
	signer, err := consumeridentity.GenerateSigner("test", "https://issuer.test", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	keys := consumeridentity.NewKeySet(consumeridentity.PublicKey{ID: signer.KeyID, Key: &signer.Private.PublicKey})
	public, err := keys.JWKS()
	if err != nil {
		t.Fatal(err)
	}
	configured := func(origin string) error {
		raw, err := json.Marshal(map[string]any{"release": time.Now().UTC(), "jwks": json.RawMessage(public), "shop_origin": origin})
		if err != nil {
			t.Fatal(err)
		}
		_, err = ParsePackage(raw)
		return err
	}
	if err := configured("https://shop.test"); err != nil {
		t.Fatal(err)
	}
	for _, origin := range []string{"javascript:x", "https://", "http://shop.test", "https://shop.test/login", "https://shop.test?key=token", "https://shop.test#target", "https://user@shop.test", "https://shop.test:70000"} {
		if configured(origin) == nil {
			t.Error("accepted", origin)
		}
	}
}

func shopCatalog(t *testing.T) *shared.PricingOverview {
	t.Helper()
	var catalog shared.PricingOverview
	err := protojson.Unmarshal([]byte(`{
   "bundle":{"bundleKey":"photos","environment":"production"},
   "householdLicenses":[{
    "bundleKey":"photos","planName":"Household","planTier":"household","displayEnabled":true,
    "billingInterval":"BILLING_INTERVAL_ONE_TIME","kind":"PLAN_KIND_HOUSEHOLD_LICENSE",
    "stripePriceId":"price_fixture","amountCents":"1545","currency":"eur",
    "metadata":{"app_entitlements":{"objectValue":{"fields":{"image-tools":{"objectValue":{"fields":{
      "features":{"listValue":{"values":[{"stringValue":"batch"}]}}
    }}}}}}}
   }]
 }`), &catalog)
	if err != nil {
		t.Fatal(err)
	}
	return &catalog
}
func TestOnlyOneFixedBatchPrice(t *testing.T) {
	valid := findOffer(shopCatalog(t))
	if valid == nil || valid.Amount != 1545 || valid.Currency != "EUR" || valid.Price != "price_fixture" || valid.Test {
		t.Fatal(valid)
	}
	for cause, edit := range map[string]func(*shared.PricingOverview, *shared.PlanOption){
		"none":         func(c *shared.PricingOverview, p *shared.PlanOption) { c.HouseholdLicenses = nil },
		"other bundle": func(c *shared.PricingOverview, p *shared.PlanOption) { p.BundleKey = "other" },
		"duplicate": func(c *shared.PricingOverview, p *shared.PlanOption) {
			c.HouseholdLicenses = append(c.HouseholdLicenses, p)
		},
		"conflicting price": func(c *shared.PricingOverview, p *shared.PlanOption) {
			c.HouseholdLicenses = append(c.HouseholdLicenses, &shared.PlanOption{StripePriceId: p.StripePriceId})
		},
		"wrong rail": func(c *shared.PricingOverview, p *shared.PlanOption) { c.Monthly = []*shared.PlanOption{p} },
		"other app": func(c *shared.PricingOverview, p *shared.PlanOption) {
			apps := p.Metadata["app_entitlements"].GetObjectValue().Fields
			apps["other"] = apps["image-tools"]
			delete(apps, "image-tools")
		},
		"no batch": func(c *shared.PricingOverview, p *shared.PlanOption) { p.Metadata = nil },
		"variable": func(c *shared.PricingOverview, p *shared.PlanOption) { p.IsVariableAmount = true },
		"monthly": func(c *shared.PricingOverview, p *shared.PlanOption) {
			p.BillingInterval = shared.BillingInterval_BILLING_INTERVAL_MONTH
		},
		"credits":      func(c *shared.PricingOverview, p *shared.PlanOption) { p.MonthlyIncludedCredits = 200 },
		"hidden":       func(c *shared.PricingOverview, p *shared.PlanOption) { p.DisplayEnabled = false },
		"no price":     func(c *shared.PricingOverview, p *shared.PlanOption) { p.AmountCents = 0 },
		"bad currency": func(c *shared.PricingOverview, p *shared.PlanOption) { p.Currency = "QQQ" },
		"not cents":    func(c *shared.PricingOverview, p *shared.PlanOption) { p.Currency = "JPY" },
		"unbound":      func(c *shared.PricingOverview, p *shared.PlanOption) { c.Bundle.Environment = "unrecognized" },
		"unsafe":       func(c *shared.PricingOverview, p *shared.PlanOption) { p.StripePriceId = "price_one&plan=bad" },
	} {
		c := shopCatalog(t)
		edit(c, c.HouseholdLicenses[0])
		if findOffer(c) != nil {
			t.Error("offered", cause)
		}
	}
}

type localCatalog struct {
	response *shared.PricingOverview
	reads    int
}

func (m *localCatalog) GetPricing(_ context.Context, r *connect.Request[lpbs.GetPricingRequest]) (*connect.Response[lpbs.GetPricingResponse], error) {
	m.reads++
	if r.Msg.IncludeHidden || r.Msg.BundleKey != "" || r.Header().Get("Cookie") != "" || r.Header().Get("Authorization") != "" {
		return nil, connect.NewError(connect.CodePermissionDenied, nil)
	}
	return connect.NewResponse(&lpbs.GetPricingResponse{Pricing: m.response}), nil
}
func TestOfferOnlyOnExplicitOwnerRequest(t *testing.T) {
	feed := &localCatalog{response: shopCatalog(t)}
	_, handler := clients.NewPricingServiceHandler(feed)
	shop := httptest.NewTLSServer(handler)
	defer shop.Close()
	install := &Store{Path: t.TempDir(), shopOrigin: shop.URL}
	prior := http.DefaultTransport
	http.DefaultTransport = shop.Client().Transport
	defer func() { http.DefaultTransport = prior }()
	send := func(s *Store, ctx context.Context, method, route, body string, want int) string {
		r := mux.NewRouter()
		Module(s).Mount(r)
		req := httptest.NewRequestWithContext(ctx, method, route, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Cookie", "private=test")
		req.Header.Set("Authorization", "Bearer test")
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != want || !strings.Contains(rec.Header().Get("Cache-Control"), "no-store") {
			t.Fatalf("got %d want %d: %s", rec.Code, want, rec.Body.String())
		}
		return rec.Body.String()
	}
	ctx := t.Context()
	if !strings.Contains(send(install, ctx, "GET", path, "", 200), shop.URL) {
		t.Fatal("missing packaged shop")
	}
	route := path + "/offer"
	for _, blocked := range []context.Context{access.WithGuest(ctx), access.WithOwner(ctx, "shared"), access.WithCaller(ctx, access.Actor{Kind: "agent"}), database.WithTestMode(ctx)} {
		send(install, blocked, "POST", route, "{}", 403)
	}
	send(nil, ctx, "POST", route, "{}", 403)
	send(&Store{}, ctx, "POST", route, "{}", 403)
	send(install, ctx, "POST", route, `{"url":"https://other.test"}`, 400)
	send(install, ctx, "POST", route, "null", 400)
	send(install, ctx, "POST", route, "{}{}", 400)
	if feed.reads != 0 {
		t.Fatal("contacted shop without explicit action")
	}
	got := send(install, ctx, "POST", route, "{\n }", 200)
	if !strings.Contains(got, "price_fixture") || strings.Contains(got, "metadata") || feed.reads != 1 {
		t.Fatal(got)
	}
	feed.response.Bundle.Environment = "test"
	if !strings.Contains(send(install, ctx, "POST", route, "{}", 200), `"test":true`) {
		t.Fatal("test offer labelled as real")
	}
	feed.response.HouseholdLicenses = nil
	send(install, ctx, "POST", route, "{}", 404)
	shop.Close()
	send(install, ctx, "POST", route, "{}", 503)
}
