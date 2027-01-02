package settings

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/consumeridentity"
	entitlementclient "github.com/vrooli/vrooli/packages/entitlementclient-go"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
	"github.com/vrooli/vrooli/packages/monetization-go/accountview"
)

func TestCustomerAllowanceRequiresSignedAccountAndMeterOwner(t *testing.T) {
	const identity = "reader@example.invalid"
	signer, err := consumeridentity.GenerateSigner("prose-fixture", "prose-fixture", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := consumeridentity.NewKeySet(consumeridentity.PublicKey{ID: signer.KeyID, Key: &signer.Private.PublicKey}).JWKS()
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		label, account, user, app string
		ok                        bool
	}{
		{"covered", "selected", identity, "compute-manager", true},
		{"another business", "other", identity, "compute-manager", false},
		{"another customer", "selected", "different@example.invalid", "compute-manager", false},
		{"another app", "selected", identity, "prose-studio", false},
		{"expired document", "selected", identity, "compute-manager", false},
		{"other bundle", "selected", identity, "compute-manager", false},
		{"untrusted document", "selected", identity, "compute-manager", false},
	} {
		t.Run(test.label, func(t *testing.T) {
			expires := time.Now().Add(time.Minute)
			if test.label == "expired document" {
				expires = time.Now().Add(250 * time.Millisecond)
			}
			bundle := "business_suite"
			if test.label == "other bundle" {
				bundle = "other"
			}
			lease, err := entitlementclient.Sign(entitlementclient.Payload{
				UserIdentity: test.user, BusinessAccountID: test.account, Status: "active", NotAfter: expires,
				AppEntitlements: []entitlementclient.AppEntitlement{{AppKey: test.app, BundleKey: bundle, Status: "active", Limits: []entitlementclient.Limit{{Key: "compute_minutes", Value: 360, BundleKey: "business_suite"}}}},
			}, signer.KeyID, signer.Private)
			if err != nil {
				t.Fatal(err)
			}
			if test.label == "expired document" {
				// The issuer refuses to sign an expired grant. Let a genuine
				// disposable grant expire before handing it to the reader.
				time.Sleep(time.Until(expires))
			}
			if test.label == "untrusted document" {
				lease = "invalid"
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					t.Errorf("account reader attempted %s on %s", r.Method, r.URL.Path)
				}
				switch r.URL.Path {
				case "/api/v1/business-accounts":
					fmt.Fprint(w, `{"accounts":[{"id":"selected"}]}`)
				case "/api/v1/auth/me":
					fmt.Fprintf(w, `{"user":{"email":%q}}`, identity)
				case "/api/v1/entitlements":
					_ = json.NewEncoder(w).Encode(map[string]string{"lease": lease})
				case "/.well-known/jwks.json":
					_, _ = w.Write(keys)
				default:
					t.Errorf("unexpected customer call %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			s := service{accountSession: func(ctx context.Context) (*accountview.View, error) {
				return accountview.Read(ctx, server.URL, "pretend-customer")
			}}
			res := call(s, "GET", "entitlement?business_account_id=selected", "")
			if (res.Code == 200) != test.ok || strings.Contains(res.Body.String(), "360") != test.ok || strings.Contains(res.Body.String(), identity) || strings.Contains(res.Body.String(), "pretend-customer") {
				t.Fatal(res.Code, res.Body)
			}
		})
	}
	if got := monetization.NewGateForApp(nil, nil, "business_suite", "prose-studio").CachedMeter(identity, "compute_minutes"); got.Allowed || got.Reason != monetization.ReasonMeterUndeclared {
		t.Fatal("Prose must not become a second compute meter", got.Reason)
	}
	if got := monetization.NewGateForApp(nil, nil, "business_suite", "compute-manager").CachedMeter(identity, "compute_minutes"); got.Allowed || got.Reason != monetization.ReasonMeterRequiresAuthority {
		t.Fatal("Class A requires an authoritative hold", got.Reason)
	}
}
