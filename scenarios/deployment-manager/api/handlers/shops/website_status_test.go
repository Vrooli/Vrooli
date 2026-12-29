package shops

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSiteDomain(t *testing.T) {
	for _, bad := range []string{"http://app.example", "localhost", "127.0.0.1", "[::1]", "app.example:443", "https://user@app.example", "app.example/path", "app.example?query", "-bad.example", "app.example#hash"} {
		if _, err := siteDomain(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if host, err := siteDomain(" https://App.Example/ "); err != nil || host != "app.example" {
		t.Fatalf("host=%q error=%v", host, err)
	}
}

type websiteTransport func(*http.Request) (*http.Response, error)

func (f websiteTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestWebsiteSignalsAreIndependent(t *testing.T) {
	const health = `{"service":"landing-page-business-suite-%s","readiness":true,"build_identity":"sha256:%s","dependencies":{"payments":{"connected":true},"unknown":{"connected":true}}}`
	build := strings.Repeat("a", 64)
	for _, tc := range []struct {
		name                string
		home                int
		apiBuild, branding  string
		wantLive            bool
		wantBuild, wantMode string
	}{
		{"ready", 200, build, `{"branding":{"siteName":"Site"}}`, true, build, "Testing"},
		{"mixed", 200, strings.Repeat("b", 64), `{"branding":{"siteName":"Site","comingSoonEnabled":true}}`, true, "", "Waitlist"},
		{"unavailable", 503, build, "{}", false, build, "Unknown"},
		{"redirect", 302, "invalid", "{}", false, "", "Unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: websiteTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host != "app.example" || r.URL.Scheme != "https" || r.Header.Get("Authorization") != "" {
					t.Errorf("unexpected site request %s", r.URL)
				}
				code := 200
				body := ""
				switch r.URL.Path {
				case "/":
					code = tc.home
					body = "<html>site</html>"
				case "/health":
					body = fmt.Sprintf(health, "ui", build)
				case "/api/v1/health":
					body = fmt.Sprintf(health, "api", tc.apiBuild)
				case "/landing_page_business_suite.v1.PricingService/GetPricing":
					body = `{"pricing":{"bundle":{"environment":"test"},"monthly":[{}]}}`
				case "/landing_page_business_suite.v1.BrandingService/GetPublicBranding":
					body = tc.branding
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
				}
				return &http.Response{Header: http.Header{"Content-Type": {"application/json"}}, StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			client.Transport = websiteOrigin{"app.example", client.Transport}
			got := inspectWebsite(t.Context(), client, "app.example")
			if got.CheckedAt.IsZero() || got.Live != tc.wantLive || got.Mode != tc.wantMode || got.Build != tc.wantBuild || !got.API.Dependencies["payments"] || len(got.API.Dependencies) != 1 {
				t.Fatalf("observation=%+v", got)
			}
		})
	}
}

func TestWebsiteRequiresReadBeforeProbe(t *testing.T) {
	w := httptest.NewRecorder()
	websiteStatus(w, httptest.NewRequest(http.MethodGet, "/api/v1/website?domain=localhost", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("anonymous status=%d", w.Code)
	}
}

func TestWaitlistRequiresIndependentHumanDecision(t *testing.T) {
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/v1/website/mode", strings.NewReader(`{"domain":"app.example","enabled":true,"confirm":"change-public-waitlist"}`))
	(&Handler{}).websiteMode(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("anonymous mode change=%d", w.Code)
	}
}

func TestWebsiteOriginRejectsInvalidRequestsBeforeDial(t *testing.T) {
	deny := websiteTransport(func(r *http.Request) (*http.Response, error) {
		t.Fatalf("reached the network for %s", r.URL)
		return nil, nil
	})
	for _, target := range []string{"http://app.example/health", "https://other.example/", "https://app.example:443/", "https://user@app.example/", "//other.example/health", "https://127.0.0.1/"} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := (websiteOrigin{"app.example", deny}).RoundTrip(req); err == nil {
			t.Errorf("accepted %s", target)
		}
	}
}

func TestWebsiteOriginDisallowsPrivateDialsAndRedirects(t *testing.T) {
	c := websiteClient("app.example")
	origin := c.Transport.(websiteOrigin)
	transport := origin.transport.(*http.Transport)
	if transport.Proxy != nil || transport.DialContext == nil {
		t.Fatal("must dial a validated IP directly")
	}
	for _, addr := range []string{"127.0.0.1:443", "10.0.0.7:443", "169.254.169.254:443", "100.64.0.1:443", "[::ffff:127.0.0.1]:443", "[fc00::1]:443"} {
		conn, err := transport.DialContext(t.Context(), "tcp", addr)
		if conn != nil {
			conn.Close()
		}
		if err == nil || err.Error() != "no public address" {
			t.Errorf("expected a rejected private address for %s, got %v", addr, err)
		}
	}
	calls := 0
	origin.transport = websiteTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.String() != "https://app.example/api/v1/auth/me" || r.Host != "app.example" {
			t.Fatalf("unexpected request %s", r.URL)
		}
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://other.example/"}}, Body: http.NoBody}, nil
	})
	c.Transport = origin
	if code := siteRead(t.Context(), c, "/api/v1/auth/me", nil); code != 302 || calls != 1 {
		t.Fatalf("status %d after %d calls", code, calls)
	}
}
