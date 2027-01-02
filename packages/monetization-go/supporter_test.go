package monetization

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
	entitlementclient "github.com/vrooli/vrooli/packages/entitlementclient-go"
	lpbs "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	clients "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/landing_page_business_suite_v1connect"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
)

type memoryCredentials struct {
	credentialclient.Client
	values map[string]string
}

func (m *memoryCredentials) Status(_ context.Context, identity, field string) (credentialclient.CredentialStatus, error) {
	return credentialclient.CredentialStatus{ProviderState: "available", Configured: m.values[identity+"/"+field] != ""}, nil
}

func (m *memoryCredentials) Resolve(_ context.Context, identity, field string) (string, error) {
	return m.values[identity+"/"+field], nil
}

func (m *memoryCredentials) Provision(_ context.Context, r credentialclient.ProvisionRequest) (credentialclient.ProvisionResponse, error) {
	m.values[r.Identity+"/"+r.Field] = r.Value
	return credentialclient.ProvisionResponse{}, nil
}

func TestSupporterRefreshFollowsTheWebsite(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	through := entitlementclient.SupporterBySupport
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body any
		switch r.URL.Path {
		case "/api/v1/auth/refresh":
			body = map[string]string{"access_token": "access", "refresh_token": "next", "expires_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}
		case "/api/v1/auth/me":
			body = map[string]any{"user": map[string]string{"email": "buyer@example.test"}}
		case "/api/v1/entitlements":
			token, err := entitlementclient.Sign(entitlementclient.Payload{UserIdentity: "buyer@example.test", Status: "inactive", Supporter: through, NotAfter: time.Now().Add(72 * time.Hour)}, "throwaway", key)
			if err != nil {
				t.Error(err)
			}
			body = map[string]string{"lease": token}
		case "/.well-known/jwks.json":
			body = map[string]any{"keys": []map[string]string{{"kty": "RSA", "kid": "throwaway", "alg": "RS256", "use": "sig", "n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes())}}}
		default:
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(body)
	}))
	defer site.Close()
	ctx := context.Background()
	credentials := &memoryCredentials{values: map[string]string{}}
	supporter := NewSupporter(credentials, site.URL, filepath.Join(t.TempDir(), "supporter.json"))

	if got, err := supporter.Refresh(ctx); err != nil || got.Supporter || supporter.SignedIn(ctx) {
		t.Fatalf("no account: %+v %v", got, err)
	}
	credentials.values[credentialclient.SubscriptionIdentity+"/"+credentialclient.SubscriptionField] = "refresh"
	if got, err := supporter.Refresh(ctx); err != nil || got.Through != entitlementclient.SupporterBySupport || !supporter.SignedIn(ctx) {
		t.Fatalf("paid: %+v %v", got, err)
	}
	if got, err := supporter.Read(ctx); err != nil || !got.Supporter {
		t.Fatalf("kept: %+v %v", got, err)
	}
	through = ""
	if got, err := supporter.Refresh(ctx); err != nil || got.Supporter {
		t.Fatalf("refunded: %+v %v", got, err)
	}
	if got, err := supporter.Read(ctx); err != nil || got.Supporter {
		t.Fatalf("refund kept: %+v %v", got, err)
	}
	through = entitlementclient.SupporterByPlan
	if _, err := supporter.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	// A day later an app's ordinary question reaches the website by itself.
	through = ""
	if got, err := supporter.Current(ctx); err != nil || !got.Supporter {
		t.Fatalf("a fresh record is not asked again: %+v %v", got, err)
	}
	later := time.Now().Add(supporterRecheck + time.Hour)
	supporter.Now = func() time.Time { return later }
	supporter.Session.Now = time.Now
	if got, err := supporter.Current(ctx); err != nil || got.Supporter {
		t.Fatalf("a day later the refund shows: %+v %v", got, err)
	}
	supporter.Now = nil
	through = entitlementclient.SupporterByPlan
	if _, err := supporter.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	site.Close()
	supporter.Now = func() time.Time { return later }
	if got, err := supporter.Current(ctx); err != nil || got.Through != entitlementclient.SupporterByPlan {
		t.Fatalf("unreachable keeps the record: %+v %v", got, err)
	}
	supporter.Now = nil
	if _, err := supporter.Refresh(ctx); err == nil {
		t.Fatal("unreachable website must be reported")
	}
	if got, err := supporter.Read(ctx); err != nil || got.Through != entitlementclient.SupporterByPlan {
		t.Fatalf("offline: %+v %v", got, err)
	}
}

type pricingSite struct {
	clients.UnimplementedPricingServiceHandler
	environment string
}

func (p pricingSite) GetPricing(context.Context, *connect.Request[lpbs.GetPricingRequest]) (*connect.Response[lpbs.GetPricingResponse], error) {
	return connect.NewResponse(&lpbs.GetPricingResponse{Pricing: &shared.PricingOverview{
		Bundle:                 &shared.Bundle{Environment: p.environment},
		SupporterContributions: []*shared.PlanOption{{PlanName: "Support", StripePriceId: "price_five", AmountCents: 500, Currency: "usd", DisplayEnabled: true, Kind: shared.PlanKind_PLAN_KIND_SUPPORTER_CONTRIBUTION}},
	}}), nil
}

func TestSupporterAmountsComeFromARealCatalogOnly(t *testing.T) {
	for environment, want := range map[string]int{"production": 1, "test": 0} {
		mux := http.NewServeMux()
		mux.Handle(clients.NewPricingServiceHandler(pricingSite{environment: environment}))
		site := httptest.NewServer(mux)
		amounts, err := NewSupporter(&memoryCredentials{}, site.URL, "unused").Amounts(context.Background())
		site.Close()
		if err != nil || len(amounts) != want {
			t.Fatalf("%s: %+v %v", environment, amounts, err)
		}
		if want == 1 && (amounts[0].Label != "$5" || amounts[0].PayURL != site.URL+"/checkout?price_id=price_five") {
			t.Fatalf("unexpected amount: %+v", amounts[0])
		}
	}
}
