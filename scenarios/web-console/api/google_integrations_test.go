package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type proxyRoundTripper func(*http.Request) (*http.Response, error)

func (f proxyRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestGoogleIntegrationProxyForwardsVerifiedIdentityAndFixedOperations(t *testing.T) {
	type observation struct {
		uri, body string
		headers   http.Header
	}
	seen := make(chan observation, 6)
	client := &http.Client{Transport: proxyRoundTripper(func(r *http.Request) (*http.Response, error) {
		var data []byte
		if r.Body != nil {
			data, _ = io.ReadAll(r.Body)
		}
		seen <- observation{uri: r.URL.RequestURI(), body: string(data), headers: r.Header.Clone()}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"ok":true}`)), Request: r}, nil
	})}
	server := &Server{integrationHubURL: "https://hub.test"}
	tests := []struct {
		name, method, target, body, wantPath string
	}{
		{"profile read", http.MethodGet, "/api/v1/integrations/google/client-profile?id=work", "", "/api/v1/integrations/google/client-profile?id=work"},
		{"profile write", http.MethodPut, "/api/v1/integrations/google/client-profile", `{"id":"work"}`, "/api/v1/integrations/google/client-profile"},
		{"start authorization", http.MethodPost, "/api/v1/integrations/google/oauth/start", `{"profile_id":"work"}`, "/api/v1/integrations/google/oauth/start"},
		{"candidate list", http.MethodGet, "/api/v1/integrations/google/oauth/candidates?limit=20&extra=ignored", "", "/api/v1/integrations/google/oauth/candidates?limit=20"},
		{"candidate read", http.MethodGet, "/api/v1/integrations/google/oauth/candidate?id=candidate-1", "", "/api/v1/integrations/google/oauth/candidate?id=candidate-1"},
		{"candidate select", http.MethodPost, "/api/v1/integrations/google/oauth/candidate", `{"candidate_id":"candidate-1"}`, "/api/v1/integrations/google/oauth/candidate"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.target, strings.NewReader(tc.body))
			req.RemoteAddr = "127.0.0.1:1234"
			req.Header.Set("Origin", "http://console.test")
			req.Header.Set("X-Forwarded-Host", "console.test")
			req.Header.Set("Cf-Access-Jwt-Assertion", "signed-assertion")
			req.Header.Set("Authorization", "Bearer signed-user")
			req.Header.Set("X-Vrooli-Identity", "untrusted-subject")
			rec := httptest.NewRecorder()
			switch tc.name {
			case "profile read", "profile write":
				server.googleIntegrationProxyWithClient(rec, req, client, googleProfilePath, http.MethodGet, http.MethodPut)
			case "start authorization":
				server.googleIntegrationProxyWithClient(rec, req, client, googleStartPath, http.MethodPost)
			case "candidate list":
				server.googleIntegrationProxyWithClient(rec, req, client, googleCandidatesPath, http.MethodGet)
			case "candidate read", "candidate select":
				server.googleIntegrationProxyWithClient(rec, req, client, googleCandidatePath, http.MethodGet, http.MethodPost)
			}
			if rec.Code != http.StatusOK {
				t.Fatalf("status=%d body=%q", rec.Code, rec.Body.String())
			}
			got := <-seen
			if got.uri != tc.wantPath {
				t.Fatalf("upstream request URI=%q want=%q", got.uri, tc.wantPath)
			}
			if got.headers.Get("Cf-Access-Jwt-Assertion") != "signed-assertion" || got.headers.Get("Authorization") != "Bearer signed-user" {
				t.Fatalf("verified identity headers missing: %v", got.headers)
			}
			if got.headers.Get("X-Vrooli-Identity") != "" {
				t.Fatalf("untrusted identity header forwarded: %v", got.headers)
			}
			if got.body != tc.body {
				t.Fatalf("upstream body=%q want=%q", got.body, tc.body)
			}
		})
	}
}

func TestGoogleIntegrationProxyRejectsCrossOriginAndOversizeBody(t *testing.T) {
	called := false
	client := &http.Client{Transport: proxyRoundTripper(func(r *http.Request) (*http.Response, error) {
		called = true
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{}`)), Header: make(http.Header), Request: r}, nil
	})}
	server := &Server{integrationHubURL: "https://hub.test"}

	request := httptest.NewRequest(http.MethodPost, "/api/v1/integrations/google/oauth/start", strings.NewReader(`{}`))
	request.RemoteAddr = "127.0.0.1:1234"
	request.Header.Set("Origin", "https://attacker.test")
	request.Header.Set("X-Forwarded-Host", "console.test")
	response := httptest.NewRecorder()
	server.googleIntegrationProxyWithClient(response, request, client, googleStartPath, http.MethodPost)
	if response.Code != http.StatusForbidden || called {
		t.Fatalf("cross-origin proxy status=%d upstreamCalled=%t", response.Code, called)
	}

	request = httptest.NewRequest(http.MethodPost, "/api/v1/integrations/google/oauth/start", strings.NewReader(strings.Repeat("x", googleProxyBodyMax+1)))
	request.RemoteAddr = "127.0.0.1:1234"
	request.Header.Set("Origin", "http://console.test")
	request.Header.Set("X-Forwarded-Host", "console.test")
	response = httptest.NewRecorder()
	server.googleIntegrationProxyWithClient(response, request, client, googleStartPath, http.MethodPost)
	if response.Code != http.StatusRequestEntityTooLarge || called {
		t.Fatalf("oversize proxy status=%d upstreamCalled=%t", response.Code, called)
	}
}
