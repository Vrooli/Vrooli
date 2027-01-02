package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts"
)

func localOwnerBrowserRequest(method, target, body string) *http.Request {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:43210"
	req.Header.Set("Origin", "http://localhost:21233")
	req.Header.Set("X-Forwarded-Host", "localhost:21233")
	return req
}

func TestApplyOwnerHeadersUsesLocalMachineExchangeForPersonalMode(t *testing.T) {
	t.Setenv("VROOLI_AUTH_MODE", "personal_local")
	previous := exchangeLocalMachinePrincipalForResource
	t.Cleanup(func() { exchangeLocalMachinePrincipalForResource = previous })
	var gotResource string
	exchangeLocalMachinePrincipalForResource = func(_ context.Context, resource string) (*accountsv1.LoginResponse, error) {
		gotResource = resource
		return &accountsv1.LoginResponse{
			Account: &accountsv1.Account{Id: "local-owner"},
			Tokens:  &accountsv1.TokenPair{AccessToken: "local-owner-token", RefreshToken: "local-refresh"},
		}, nil
	}

	req := localOwnerBrowserRequest(http.MethodGet, googleProfilePath+"?id=default", "")
	// A local browser may also hold a subscription bearer; the owner exchange
	// must replace it rather than forwarding an unverifiable token to Hub.
	req.Header.Set("Authorization", "Bearer subscription-token")
	headers := http.Header{}
	server := &Server{integrationHubURL: "https://hub.test"}
	if err := server.applyOwnerHeaders(context.Background(), req, "integration-hub", headers); err != nil {
		t.Fatalf("applyOwnerHeaders: %v", err)
	}
	if gotResource != "integration-hub" {
		t.Fatalf("resource = %q", gotResource)
	}
	if headers.Get("Authorization") != "Bearer local-owner-token" || headers.Get("Cf-Access-Jwt-Assertion") != "" {
		t.Fatalf("unexpected owner headers: %v", headers)
	}
}

func TestApplyOwnerHeadersKeepsHostedAssertion(t *testing.T) {
	t.Setenv("VROOLI_AUTH_MODE", "personal_local")
	previous := exchangeLocalMachinePrincipalForResource
	t.Cleanup(func() { exchangeLocalMachinePrincipalForResource = previous })
	exchangeLocalMachinePrincipalForResource = func(context.Context, string) (*accountsv1.LoginResponse, error) {
		t.Fatal("hosted request must not exchange local owner")
		return nil, nil
	}
	req := httptest.NewRequest(http.MethodGet, googleProfilePath, nil)
	req.Header.Set("Cf-Access-Jwt-Assertion", "signed-assertion")
	req.Header.Set("Authorization", "Bearer signed-user")
	headers := http.Header{}
	server := &Server{integrationHubURL: "https://hub.test"}
	if err := server.applyOwnerHeaders(context.Background(), req, "integration-hub", headers); err != nil {
		t.Fatalf("applyOwnerHeaders: %v", err)
	}
	if headers.Get("Cf-Access-Jwt-Assertion") != "signed-assertion" || headers.Get("Authorization") != "Bearer signed-user" {
		t.Fatalf("hosted headers changed: %v", headers)
	}
}

func TestLocalOwnerExchangeEligibilityRejectsHostedAndDelegatedRequests(t *testing.T) {
	t.Setenv("VROOLI_AUTH_MODE", "personal_local")
	tests := []struct {
		name   string
		mutate func(*http.Request)
		want   bool
	}{
		{name: "local browser", mutate: func(*http.Request) {}, want: true},
		{name: "hosted authority", mutate: func(r *http.Request) { r.Header.Set("X-Forwarded-Host", "web-console.example.test") }, want: false},
		{name: "cross origin", mutate: func(r *http.Request) { r.Header.Set("Origin", "https://attacker.example") }, want: false},
		{name: "cloudflare assertion", mutate: func(r *http.Request) { r.Header.Set("Cf-Access-Jwt-Assertion", "signed") }, want: false},
		{name: "delegated agent", mutate: func(r *http.Request) { r.Header.Set("X-Agent-Identity-Token", "agent") }, want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := localOwnerBrowserRequest(http.MethodGet, googleProfilePath, "")
			tc.mutate(req)
			if got := localOwnerExchangeEligible(req); got != tc.want {
				t.Fatalf("eligibility = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestGoogleProxyUsesLocalOwnerTokenForPersonalBrowser(t *testing.T) {
	t.Setenv("VROOLI_AUTH_MODE", "personal_local")
	previous := exchangeLocalMachinePrincipalForResource
	t.Cleanup(func() { exchangeLocalMachinePrincipalForResource = previous })
	exchangeLocalMachinePrincipalForResource = func(context.Context, string) (*accountsv1.LoginResponse, error) {
		return &accountsv1.LoginResponse{Tokens: &accountsv1.TokenPair{AccessToken: "local-owner-token"}}, nil
	}
	seen := make(chan string, 1)
	client := &http.Client{Transport: proxyRoundTripper(func(r *http.Request) (*http.Response, error) {
		seen <- r.Header.Get("Authorization")
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"ok":true}`)), Request: r}, nil
	})}
	server := &Server{integrationHubURL: "https://hub.test"}
	req := localOwnerBrowserRequest(http.MethodGet, googleProfilePath+"?id=default", "")
	response := httptest.NewRecorder()
	server.googleIntegrationProxyWithClient(response, req, client, googleProfilePath, http.MethodGet, http.MethodPut)
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%q", response.Code, response.Body.String())
	}
	if got := <-seen; got != "Bearer local-owner-token" {
		t.Fatalf("hub Authorization = %q", got)
	}
}
