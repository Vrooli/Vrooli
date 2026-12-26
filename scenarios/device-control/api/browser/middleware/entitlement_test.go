package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sirupsen/logrus"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/config"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/entitlement"
)

func TestInjectEntitlementDropsUnverifiedAccountInformation(t *testing.T) {
	t.Setenv("APP_DATA_DIR", t.TempDir())
	service := entitlement.NewService(config.EntitlementConfig{}, nil, logrus.New())
	req := httptest.NewRequest(http.MethodPost, "/api/v1/ai", nil)
	req.Header.Set("Authorization", "Bearer short-lived-token")
	req.Header.Set("X-User-Identity", "attacker@example.com")
	recorder := httptest.NewRecorder()
	called := false
	Account(service)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		if got := monetization.AccessTokenFromContext(r.Context()); got != "" {
			t.Errorf("shared access token = %q", got)
		}
		if got := monetization.UserIdentityFromContext(r.Context()); got != "" {
			t.Errorf("identity hint = %q", got)
		}
		if monetization.SnapshotFromContext(r.Context()) != nil {
			t.Error("unavailable LPBS authority unexpectedly injected an entitlement")
		}
		w.WriteHeader(http.StatusNoContent)
	})).ServeHTTP(recorder, req)
	if !called || recorder.Code != http.StatusNoContent {
		t.Fatalf("middleware called=%v status=%d", called, recorder.Code)
	}
}

func TestInjectEntitlementResolvesIdentityFromLPBSForRemoteLease(t *testing.T) {
	t.Setenv("APP_DATA_DIR", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/me":
			if r.Header.Get("Authorization") != "Bearer short-lived-token" {
				t.Errorf("authorization = %q", r.Header.Get("Authorization"))
			}
			_, _ = w.Write([]byte(`{"user":{"email":"Verified@Example.com"}}`))
		case "/api/v1/entitlements":
			if got := r.URL.Query().Get("user"); got != "verified@example.com" {
				t.Errorf("requested identity = %q", got)
			}
			http.Error(w, "fake authority unavailable", http.StatusServiceUnavailable)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	service := entitlement.NewService(config.EntitlementConfig{ServiceURL: server.URL}, nil, logrus.New())
	req := httptest.NewRequest(http.MethodPost, "/api/v1/ai", nil)
	req.Header.Set("Authorization", "Bearer short-lived-token")
	req.Header.Set("X-User-Identity", "attacker@example.com")
	recorder := httptest.NewRecorder()
	Account(service)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := monetization.UserIdentityFromContext(r.Context()); got != "verified@example.com" {
			t.Errorf("verified identity = %q", got)
		}
		if monetization.SnapshotFromContext(r.Context()) != nil {
			t.Error("unavailable entitlement authority unexpectedly injected a lease")
		}
	})).ServeHTTP(recorder, req)
}
