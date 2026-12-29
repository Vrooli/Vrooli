package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/mux"
	credentials "github.com/vrooli/vrooli/packages/credentialclient-go"
	entitlement "github.com/vrooli/vrooli/packages/entitlementclient-go"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
)

// One temporary computer holds its own local session and trusted issuer
// cache. No credential store or website outside the test is used.
type supportComputer struct {
	credentials.Client
	mu     sync.Mutex
	values map[string]string
}

func (c *supportComputer) Status(ctx context.Context, id, field string) (credentials.CredentialStatus, error) {
	value, _ := c.Resolve(ctx, id, field)
	return credentials.CredentialStatus{ProviderState: "available", Configured: value != ""}, nil
}
func (c *supportComputer) Resolve(_ context.Context, id, field string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.values[id+"/"+field], nil
}
func (c *supportComputer) Provision(_ context.Context, r credentials.ProvisionRequest) (credentials.ProvisionResponse, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.values[r.Identity+"/"+r.Field] = r.Value
	return credentials.ProvisionResponse{}, nil
}

func TestSupportFollowsTheSignedAnswerAcrossAppsAndComputers(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	var through atomic.Value
	through.Store(entitlement.SupporterBySupport)
	var offline atomic.Bool
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if offline.Load() {
			http.Error(w, "offline", http.StatusServiceUnavailable)
			return
		}
		const email = "buyer@example.test"
		var body any
		switch r.URL.Path {
		case "/api/v1/auth/refresh":
			body = map[string]string{"access_token": "fixture", "refresh_token": "next", "expires_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}
		case "/api/v1/auth/me":
			body = map[string]any{"user": map[string]string{"email": email}}
		case "/api/v1/entitlements":
			token, err := entitlement.Sign(entitlement.Payload{UserIdentity: email, Status: "inactive", Supporter: through.Load().(string), NotAfter: time.Now().Add(72 * time.Hour)}, "temporary", key)
			if err != nil {
				t.Error(err)
				http.Error(w, "sign", 500)
				return
			}
			body = map[string]string{"lease": token}
		case "/.well-known/jwks.json":
			body = map[string]any{"keys": []map[string]string{{"kty": "RSA", "kid": "temporary", "alg": "RS256", "use": "sig", "n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes())}}}
		default:
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(site.Close)
	type computer struct {
		onboarding *monetization.Supporter
		pm         http.Handler
	}
	makeComputer := func(signedIn bool) computer {
		store := &supportComputer{values: map[string]string{}}
		if signedIn {
			store.values[credentials.SubscriptionIdentity+"/"+credentials.SubscriptionField] = "local-session"
		}
		path := filepath.Join(t.TempDir(), "supporter.json")
		// Each app constructs its own client for the same computer.
		pm := mux.NewRouter()
		mountAccountSupport(pm, monetization.NewSupporter(store, site.URL, path), func(*http.Request) string { return "/account" })
		return computer{monetization.NewSupporter(store, site.URL, path), pm}
	}
	check := func(c computer, refresh bool, status int, want string) {
		t.Helper()
		method, path := http.MethodGet, "/account/support"
		if refresh {
			method, path = http.MethodPost, path+"/refresh"
		}
		w := httptest.NewRecorder()
		c.pm.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("unexpected support response %d", w.Code)
		}
		if status != 200 {
			return
		}
		var got accountSupportResponse
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Supporter != (want != "") || got.Through != want || (want != "" && got.CheckedAt == nil) {
			t.Fatalf("shared record: %+v, %v, want %q", got, err, want)
		}
	}
	one, two, missing := makeComputer(true), makeComputer(true), makeComputer(false)
	if got, err := one.onboarding.Refresh(t.Context()); err != nil || !got.Supporter {
		t.Fatalf("first computer: %+v %v", got, err)
	}
	check(one, false, 200, "support")
	check(two, true, 200, "support")
	check(missing, false, 200, "")
	offline.Store(true)
	check(one, false, 200, "support")
	check(two, true, 503, "")
	check(two, false, 200, "support")
	if err := os.WriteFile(one.onboarding.Record.Path, []byte(`{"lease":"not-signed"}`), 0600); err != nil {
		t.Fatal(err)
	}
	check(one, false, 200, "")
	offline.Store(false)
	through.Store("")
	check(two, true, 200, "")
	if got, err := two.onboarding.Read(t.Context()); err != nil || got.Supporter || got.CheckedAt.IsZero() {
		t.Fatalf("refund did not reach the shared file: %+v %v", got, err)
	}
	through.Store(entitlement.SupporterByPlan)
	if got, err := two.onboarding.Refresh(t.Context()); err != nil || !got.Supporter {
		t.Fatalf("plan: %+v %v", got, err)
	}
	check(two, false, 200, "plan")
}
