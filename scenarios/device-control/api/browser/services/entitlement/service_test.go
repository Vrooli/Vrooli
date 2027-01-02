package entitlement

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/vrooli/api-core/consumeridentity"
	entitlementclient "github.com/vrooli/vrooli/packages/entitlementclient-go"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/config"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/testutil"
)

func signedLeaseFixture(t *testing.T, identity, tier string) (string, []byte) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	const keyID = "test-lease-key"
	payload := entitlementclient.Payload{UserIdentity: identity, Status: "active", PlanTier: tier, Features: []string{monetization.FeatureAI}, Limits: []entitlementclient.Limit{{Key: "workflow_executions", Value: 10}}, Credits: map[string]any{"balance_credits": float64(41)}, NotAfter: time.Now().Add(time.Hour)}
	lease, err := entitlementclient.Sign(payload, keyID, key)
	if err != nil {
		t.Fatal(err)
	}
	keys := consumeridentity.NewKeySet(consumeridentity.PublicKey{ID: keyID, Key: &key.PublicKey})
	jwks, err := keys.JWKS()
	if err != nil {
		t.Fatal(err)
	}
	return lease, jwks
}

func TestGetEntitlementBindsAuthorityQueryAndResponseIdentity(t *testing.T) {
	lease, jwks := signedLeaseFixture(t, "alice@example.com", "pro")
	server := testutil.StartHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/jwks.json" {
			w.Write(jwks)
			return
		}
		if got := r.URL.Query().Get("user"); got != "alice@example.com" {
			t.Fatalf("authority query user = %q", got)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer opaque-access" {
			t.Fatalf("authorization = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"lease":"` + lease + `"}`))
	}))
	t.Setenv("APP_DATA_DIR", t.TempDir())
	svc := NewService(config.EntitlementConfig{ServiceURL: server.URL, RequestTimeout: time.Second}, nil, logrus.New())

	ent, err := svc.GetEntitlement(context.Background(), " Alice@Example.com ", "opaque-access")
	if err != nil {
		t.Fatal(err)
	}
	if ent.UserIdentity != "alice@example.com" || ent.Tier != "pro" || ent.Credits != 41 {
		t.Fatalf("entitlement = %#v", ent)
	}
}

func TestGetEntitlementRejectsAuthorityIdentityMismatchWithoutCredits(t *testing.T) {
	lease, jwks := signedLeaseFixture(t, "bob@example.com", "business")
	server := testutil.StartHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/.well-known/jwks.json" {
			w.Write(jwks)
			return
		}
		_, _ = w.Write([]byte(`{"lease":"` + lease + `"}`))
	}))
	t.Setenv("APP_DATA_DIR", t.TempDir())
	svc := NewService(config.EntitlementConfig{ServiceURL: server.URL, RequestTimeout: time.Second}, nil, logrus.New())

	_, err := svc.GetEntitlement(context.Background(), "alice@example.com", "opaque-access")
	if err == nil || !errors.Is(err, ErrEntitlementUnauthorized) && !strings.Contains(err.Error(), "unauthorized") {
		t.Fatalf("mismatch error = %v", err)
	}
}

func TestGetEntitlementRejectsAuthorityResponseWithoutIdentity(t *testing.T) {
	server := testutil.StartHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"lease":""}`))
	}))
	t.Setenv("APP_DATA_DIR", t.TempDir())
	svc := NewService(config.EntitlementConfig{ServiceURL: server.URL, RequestTimeout: time.Second}, nil, logrus.New())

	_, err := svc.GetEntitlement(context.Background(), "alice@example.com", "opaque-access")
	if err == nil || !strings.Contains(err.Error(), "malformed lease response") {
		t.Fatalf("missing identity error = %v", err)
	}
}

type testIssuerKeyStore struct{ jwks []byte }

func (s *testIssuerKeyStore) Load(context.Context, string) ([]byte, error) {
	return append([]byte(nil), s.jwks...), nil
}

func (s *testIssuerKeyStore) Save(_ context.Context, _ string, jwks []byte) error {
	s.jwks = append([]byte(nil), jwks...)
	return nil
}

func TestStoredLeaseNeverAuthorizesOnlineSpendingAndClearsOnDisconnect(t *testing.T) {
	appData := t.TempDir()
	t.Setenv("APP_DATA_DIR", appData)
	lease, jwks := signedLeaseFixture(t, "alice@example.com", "pro")
	server := testutil.StartHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/jwks.json" {
			_, _ = w.Write(jwks)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"lease":"` + lease + `"}`))
	}))
	configCfg := config.EntitlementConfig{RequestTimeout: time.Second, ServiceURL: server.URL}
	trust := &testIssuerKeyStore{}
	first := NewService(configCfg, nil, logrus.New())
	first.leases.SetIssuerKeyStore(trust)
	if _, err := first.GetEntitlement(context.Background(), "alice@example.com", "session"); err != nil {
		t.Fatal(err)
	}
	if _, err := first.leases.Cached("alice@example.com"); err != nil {
		t.Fatal(err)
	}
	server.Close()
	restarted := NewService(configCfg, nil, logrus.New())
	restarted.leases.SetIssuerKeyStore(trust)
	if lease, err := restarted.leases.Cached("alice@example.com"); err != nil || lease.PlanTier != "pro" {
		t.Fatalf("stored lease tier %q: %v", lease.PlanTier, err)
	}
	if _, err := restarted.GetEntitlement(context.Background(), "alice@example.com", ""); !errors.Is(err, ErrAccessTokenRequired) {
		t.Fatal("an existing lease cannot replace current consent")
	}
	if _, err := restarted.GetEntitlement(context.Background(), "alice@example.com", "other"); err == nil {
		t.Fatal("an offline authority must not grant online access")
	}
	if err := restarted.ClearSession(context.Background()); err != nil {
		t.Fatal(err)
	}
	revoked := NewService(configCfg, nil, logrus.New())
	revoked.leases.SetIssuerKeyStore(trust)
	if _, err := revoked.leases.Cached("alice@example.com"); err == nil {
		t.Fatal("revoked lease survived restart")
	}
}
