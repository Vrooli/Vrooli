package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil/fakecomputer"
)

func requireBaselineSecurityHeaders(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	for name, want := range map[string]string{
		"Strict-Transport-Security": "max-age=31536000; includeSubDomains",
		"X-Content-Type-Options":    "nosniff",
		"X-Frame-Options":           "DENY",
		"X-XSS-Protection":          "0",
	} {
		values := response.Header().Values(name)
		if len(values) != 1 || values[0] != want {
			t.Errorf("%s = %q, want exactly [%q]", name, values, want)
		}
	}
	for _, name := range []string{
		"Access-Control-Allow-Origin",
		"Access-Control-Allow-Credentials",
		"Access-Control-Allow-Methods",
		"Access-Control-Allow-Headers",
	} {
		if values := response.Header().Values(name); len(values) != 0 {
			t.Errorf("%s = %q, want absent", name, values)
		}
	}
}

func TestComposedBoundaryAppliesSecurityHeadersToNormalAndFailurePaths(t *testing.T) {
	server := New(fakecomputer.Auth())
	handler := server.Handler()
	cases := []struct {
		name       string
		method     string
		target     string
		remoteAddr string
		headers    http.Header
		wantStatus int
	}{
		{
			name: "health route succeeds", method: http.MethodGet,
			target: "http://127.0.0.1:8080/health", remoteAddr: "127.0.0.1:4000",
			wantStatus: http.StatusOK,
		},
		{
			name: "api health route succeeds", method: http.MethodGet,
			target: "http://127.0.0.1:8080/api/v1/health", remoteAddr: "127.0.0.1:4000",
			wantStatus: http.StatusOK,
		},
		{
			name: "test-mode marker reaches route", method: http.MethodGet,
			target: "http://127.0.0.1:8080/health", remoteAddr: "127.0.0.1:4000",
			headers:    http.Header{"X-Vrooli-Test-Mode": {"1"}},
			wantStatus: http.StatusOK,
		},
		{
			name: "unknown route errors", method: http.MethodGet,
			target: "http://127.0.0.1:8080/api/v1/not-a-route", remoteAddr: "127.0.0.1:4000",
			wantStatus: http.StatusNotFound,
		},
		{
			name: "anonymous remote mutation rejected", method: http.MethodPost,
			target:     "http://example.com/vrooli.vrooli_onboarding.v1.operatorstate.OperatorStateService/PatchOperatorState",
			remoteAddr: "198.51.100.20:44000",
			headers: http.Header{
				"Content-Type":  {"application/json"},
				"Origin":        {"https://attacker.example"},
				"Authorization": {"Bearer forged-local-token"},
			},
			wantStatus: http.StatusUnauthorized,
		},
		{
			name: "malformed test routing headers rejected", method: http.MethodGet,
			target: "http://127.0.0.1:8080/health", remoteAddr: "127.0.0.1:4000",
			headers: http.Header{
				"X-Vrooli-Test-Mode":     {"1"},
				"X-Vrooli-Test-Lease-Id": {"lease-a", "lease-b"},
			},
			wantStatus: http.StatusBadRequest,
		},
		{
			name: "invalid test routing upgrade rejected", method: http.MethodGet,
			target: "http://127.0.0.1:8080/health?__vrooli_test_lease_id=lease-a", remoteAddr: "127.0.0.1:4000",
			wantStatus: http.StatusBadRequest,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(tc.method, tc.target, nil)
			request.RemoteAddr = tc.remoteAddr
			for name, values := range tc.headers {
				for _, value := range values {
					request.Header.Add(name, value)
				}
			}
			response := recordRequest(handler, request)
			if response.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d: %s", response.Code, tc.wantStatus, response.Body.String())
			}
			requireBaselineSecurityHeaders(t, response)
		})
	}
}
