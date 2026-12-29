package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

type scenarioLinkFixture struct{}

func (scenarioLinkFixture) ResolveExternalURL(_ context.Context, scenario, host string) (string, error) {
	if host != "" || scenario != "device-control" {
		return "", nil
	}
	return "http://localhost:31617", nil
}

func (scenarioLinkFixture) ResolveExternalURLForNotice(context.Context, string) (string, error) {
	return "https://tunnel.example.test", nil
}

func (scenarioLinkFixture) OwnerUIResolver(*http.Request) func(context.Context, string) (string, error) {
	return func(_ context.Context, scenario string) (string, error) { return "https://" + scenario + ".here.test", nil }
}

// A way back asks where this browser can open the app, not where a notice would.
func TestScenarioLinkForThisBrowser(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/external-url?for=here&scenario=vrooli-onboarding", nil)
	if got, err := resolveScenarioLink(r, "vrooli-onboarding", scenarioLinkFixture{}); err != nil || got != "https://vrooli-onboarding.here.test" {
		t.Fatalf("unexpected destination %q, %v", got, err)
	}
}

func TestScenarioLinkLocalStudioAndRemoteTunnel(t *testing.T) {
	t.Setenv("UI_PORT", "31415")
	for _, check := range []struct {
		name   string
		header string
		value  string
	}{
		{"local", "", ""},
		{"tunnel", "Cf-Access-Jwt-Assertion", "fixture"},
		{"forwarded", "X-Forwarded-For", "198.51.100.1"},
		{"remote", "X-Forwarded-Host", "remote.example.test"},
		{"cross-site", "Sec-Fetch-Site", "cross-site"},
		{"proxy", "X-Forwarded-Proto", "https"},
	} {
		t.Run(check.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/api/v1/external-url?scenario=device-control", nil)
			r.RemoteAddr = "127.0.0.1:12345"
			r.Header.Set("X-Forwarded-Host", "localhost:31415")
			r.Header.Set("Sec-Fetch-Site", "same-origin")
			want := "http://localhost:31617"
			if check.header != "" {
				r.Header.Set(check.header, check.value)
				want = "https://tunnel.example.test"
			}
			if got, err := resolveScenarioLink(r, "device-control", scenarioLinkFixture{}); err != nil || got != want {
				t.Fatalf("unexpected destination %q, %v", got, err)
			}
			if got, err := resolveScenarioLink(r, "notification-hub", scenarioLinkFixture{}); err != nil || got != "https://tunnel.example.test" {
				t.Fatalf("another scenario changed routing %q, %v", got, err)
			}
		})
	}
}
