package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/vrooli/api-core/authn"
)

// [REQ:SEO-STORAGE]
func TestWorkspaceAdmission(t *testing.T) {
	policy, err := accessPolicy(func(key string) string {
		if key == "VROOLI_AUTH_PROVIDERS" {
			return "scenario_authenticator"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	local := func() *http.Request {
		r := httptest.NewRequest("GET", "http://localhost:1234/api/v1/projects", nil)
		r.RemoteAddr = "127.0.0.1:3000"
		return r
	}
	if a, ok := policy.subject(local()); !ok || a != "trusted-device" {
		t.Fatalf("local access: %s %t", a, ok)
	}
	for _, h := range []string{"X-Forwarded-For", "Forwarded", "X-Real-Ip", "Cf-Connecting-Ip", "X-Agent-Identity-Token", "X-Vrooli-Local-Session", "Origin", "Sec-Fetch-Site"} {
		r := local()
		r.Header.Set(h, "external.example")
		if _, ok := policy.subject(r); ok {
			t.Errorf("accepted %s", h)
		}
	}
	desktop := workspaceAccess{auth: authn.Config{Providers: []authn.Provider{authn.NewPersonalLocalProviderWithSessionToken("desktop")}}}
	r := local()
	if _, ok := desktop.subject(r); ok {
		t.Fatal("missing desktop session")
	}
	r.Header.Set("Authorization", "Bearer forged")
	if _, ok := desktop.subject(r); ok {
		t.Fatal("forged bearer")
	}
	r.Header.Set("Authorization", "Bearer desktop")
	if _, ok := desktop.subject(r); !ok {
		t.Fatal("valid desktop session")
	}
	r.Header.Set("X-Forwarded-For", "203.0.113.1")
	if _, ok := desktop.subject(r); ok {
		t.Fatal("remote desktop token")
	}
}
