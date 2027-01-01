package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
)

type executionTestProvider struct{ principal identity.Principal }

func (p executionTestProvider) Source() identity.AuthSource { return p.principal.Source }
func (p executionTestProvider) VerifyRequest(context.Context, *http.Request) (identity.Principal, error) {
	return p.principal, nil
}

// [REQ:SEO-EXECUTION]
func TestOwnerSignInRetainsOnlyTrustedLocalWorkspace(t *testing.T) {
	operator := identity.Principal{Subject: "operator", Kind: identity.ActorHuman, Verified: true, Source: identity.SourceScenarioAuthenticator, Roles: []string{"owner"}, AuthenticationMethods: []string{"pwd"}, ExpiresAt: time.Now().Add(time.Minute)}
	request := func() *http.Request {
		r := httptest.NewRequest("POST", "http://127.0.0.1:21478/api/v1/execution/review", nil)
		r.RemoteAddr = "127.0.0.1:4120"
		r.AddCookie(&http.Cookie{Name: "vrooli_access_token", Value: "fixture"})
		return r
	}
	check := func(p identity.Principal, trusted bool, r *http.Request, want string) {
		t.Helper()
		a := workspaceAccess{auth: authn.Config{Providers: []authn.Provider{executionTestProvider{p}}}, trustedDevice: trusted}
		got, ok := a.subject(r)
		if got != want || ok != (want != "") {
			t.Fatalf("got %q %t, want %q", got, ok, want)
		}
	}
	check(operator, true, request(), "trusted-device")
	check(operator, false, request(), "operator")
	forwarded := request()
	forwarded.Header.Set("X-Forwarded-For", "203.0.113.15")
	check(operator, true, forwarded, "operator")
	bearer := request()
	bearer.Header.Del("Cookie")
	bearer.Header.Set("Authorization", "Bearer fixture")
	check(operator, true, bearer, "operator")
	ordinary := operator
	ordinary.Roles = []string{"user"}
	check(ordinary, true, request(), "")
	ordinary = operator
	ordinary.AuthenticationMethods = nil
	check(ordinary, true, request(), "")
	expired := operator
	expired.ExpiresAt = time.Now().Add(-time.Minute)
	check(expired, true, request(), "")
}
