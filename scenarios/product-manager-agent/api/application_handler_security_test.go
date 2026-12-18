package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestApplicationHandlerAppliesSecurityHeadersAcrossResponses(t *testing.T) {
	handler := newApplicationHandler(&App{})
	cases := []struct {
		name   string
		method string
		path   string
		body   string
		status int
	}{
		{name: "application route", method: http.MethodPost, path: "/api/features/prioritize", body: `{"strategy":"value","features":[{"name":"first","reach":2,"impact":3}]}`, status: http.StatusOK},
		{name: "cors preflight", method: http.MethodOptions, path: "/api/features", status: http.StatusOK},
		{name: "not found", method: http.MethodGet, path: "/missing", status: http.StatusNotFound},
	}

	wantHeaders := map[string]string{
		"Strict-Transport-Security": "max-age=31536000; includeSubDomains",
		"X-Content-Type-Options":    "nosniff",
		"X-Frame-Options":           "DENY",
		"X-XSS-Protection":          "0",
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			if response.Code != tc.status {
				t.Fatalf("status = %d, want %d; body=%s", response.Code, tc.status, response.Body.String())
			}
			for name, want := range wantHeaders {
				if got := response.Header().Get(name); got != want {
					t.Errorf("%s = %q, want %q", name, got, want)
				}
			}
		})
	}
}
