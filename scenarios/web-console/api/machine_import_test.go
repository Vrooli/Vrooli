package main

import (
	"github.com/vrooli/api-core/authn"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/api-core/identity"
)

func TestSubscriptionMachineImport(t *testing.T) {
	human := identity.Principal{Kind: identity.ActorHuman, Subject: "fixture", Verified: true}
	for _, tc := range []struct {
		name          string
		principal     identity.Principal
		header, value string
		allowed       bool
	}{
		{"local operator", human, "Origin", "http://localhost:8080", true},
		{"packaged operator", human, "", "", true},
		{"anonymous", identity.Principal{}, "", "", false},
		{"service", identity.Principal{Kind: identity.ActorService, Subject: "fixture", Verified: true}, "", "", false},
		{"remote proxy", human, "X-Forwarded-For", "192.0.2.1", false},
		{"other loopback origin", human, "Origin", "http://localhost:8081", false},
		{"tunnel authority", human, "X-Forwarded-Host", "remote.example", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "http://localhost:8080/api/v1/auth/subscription/session", nil)
			req.RemoteAddr = "127.0.0.1:12345"
			req = req.WithContext(identity.WithPrincipal(req.Context(), tc.principal))
			if tc.header != "" {
				req.Header.Set(tc.header, tc.value)
			}
			ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }
			status := httptest.NewRecorder()
			machineStatus(ok)(status, req)
			if status.Code != 204 || status.Header().Get("Cache-Control") != "no-store" || (status.Header().Get("X-Web-Console-Machine-Import") == "allowed") != tc.allowed {
				t.Fatalf("status %d headers %v", status.Code, status.Header())
			}
			req.Method = http.MethodPost
			result := httptest.NewRecorder()
			machineImport(ok)(result, req)
			if (tc.allowed && result.Code != 204) || (!tc.allowed && result.Code != 403) {
				t.Fatalf("import status %d", result.Code)
			}
		})
	}
}

func TestSubscriptionPackagedOperator(t *testing.T) {
	root := t.TempDir()
	t.Setenv("WC_MONETIZATION_APP_DATA_DIR", root)
	if err := os.Mkdir(filepath.Join(root, "runtime"), 0700); err != nil {
		t.Fatal(err)
	}
	tokenFile := filepath.Join(root, "runtime", "auth-token")
	if err := os.WriteFile(tokenFile, []byte("isolated-operator-session"), 0600); err != nil {
		t.Fatal(err)
	}
	provider := authn.NewPersonalLocalProviderWithTokenFile(tokenFile)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, err := provider.VerifyRequest(r.Context(), r)
		if err != nil {
			http.Error(w, "session refused", 401)
			return
		}
		machineImport(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusCreated)
		})(w, r.WithContext(identity.WithPrincipal(r.Context(), principal)))
	}))
	defer server.Close()
	postPackagedJSON(t, t.Context(), server.Client(), server.URL+"/api/v1/auth/subscription/session", map[string]string{"refresh_token": "fixture"}, http.StatusCreated, nil)
}
