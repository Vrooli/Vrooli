package apihttp_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
)

func TestTestModeLeaseMustBeExplicitAndCannotBecomeAuthority(t *testing.T) {
	t.Setenv(apihttp.TestModeForceEnableEnv, "1")
	for _, tc := range []struct {
		name   string
		mode   string
		ids    []string
		status int
	}{
		{"lease alone", "", []string{"lease-a"}, 400},
		{"wrong mode", "true", []string{"lease-a"}, 400},
		{"empty", "1", []string{""}, 400},
		{"multiple", "1", []string{"lease-a", "lease-b"}, 400},
		{"invalid shape", "1", []string{"lease-a,lease-b"}, 400},
		{"valid", "1", []string{"lease-a"}, 204},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/fixture", nil)
			if tc.mode != "" {
				req.Header.Set(apihttp.TestModeHeader, tc.mode)
			}
			for _, id := range tc.ids {
				req.Header.Add(apihttp.TestLeaseHeader, id)
			}
			w := httptest.NewRecorder()
			apihttp.TestModeMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if !database.TestRouteMatches(r.Context(), "lease-a") || database.TestRouteMatches(r.Context(), "lease-b") {
					t.Fatal("identity constraint was lost")
				}
				downstream := identity.WithPrincipal(r.Context(), identity.Principal{Kind: identity.ActorAgent, Subject: "test", Verified: true})
				if database.TestRouteMatches(downstream, "lease-a") {
					t.Fatal("inner authentication bypassed request policy")
				}
				recorder := &recordingRoundTripper{}
				transport := apihttp.TestModeTransport{Base: recorder}
				out := httptest.NewRequestWithContext(r.Context(), "GET", "/downstream", nil)
				res, err := transport.RoundTrip(out)
				if err != nil {
					t.Fatal(err)
				}
				res.Body.Close()
				if recorder.request.Header.Get(apihttp.TestLeaseHeader) != "lease-a" || out.Header.Get(apihttp.TestLeaseHeader) != "" {
					t.Fatal("HTTP fanout lost or changed the lease")
				}
				out.Header.Set(apihttp.TestLeaseHeader, "another")
				if _, err := transport.RoundTrip(out); err == nil {
					t.Fatal("rebound caller lease")
				}
				w.WriteHeader(204)
			})).ServeHTTP(w, req)
			if w.Code != tc.status {
				t.Fatalf("got %d, want %d", w.Code, tc.status)
			}
		})
	}
}

func TestTestModeLeaseWebSocketRejectsDelegatedSelection(t *testing.T) {
	t.Setenv(apihttp.TestModeForceEnableEnv, "1")
	for _, delegated := range []bool{false, true} {
		ctx := t.Context()
		if delegated {
			ctx = provenance.NewContext(ctx, provenance.Provenance{Actor: provenance.ActorAgent, VerificationStatus: provenance.VerificationVerified, RunID: "fixture"})
		}
		req := httptest.NewRequestWithContext(ctx, "GET", "/socket?__vrooli_test_mode=1&__vrooli_test_lease_id=lease-2", nil)
		req.Header.Set("Upgrade", "websocket")
		req.Header.Set("Connection", "Upgrade")
		w := httptest.NewRecorder()
		apihttp.TestModeMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if database.TestLeaseID(r.Context()) != "lease-2" {
				t.Fatal("lease lost on upgrade")
			}
			w.WriteHeader(204)
		})).ServeHTTP(w, req)
		if delegated && w.Code != 403 || !delegated && w.Code != 204 {
			t.Fatalf("delegated=%v got %d", delegated, w.Code)
		}
	}
}
