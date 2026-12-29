package administration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWaitlistMatchesExactPublicSite(t *testing.T) {
	if !matchesWaitlistDomain("https://site.example/api/v1", "site.example") {
		t.Fatal("valid origin refused")
	}
	for _, bad := range []string{"https://site.example.evil.test", "https://site.example:123", "https://admin@site.example", "https://site.example/unrelated", "http://site.example"} {
		if matchesWaitlistDomain(bad, "site.example") {
			t.Errorf("accepted %q", bad)
		}
	}
	if IsAllowedRemoteProxyPath("/landing_page_business_suite.v1.BrandingService/UpdateBranding") {
		t.Fatal("generic profile callers can change branding")
	}
}
func TestRemoteWaitlistOnlyWritesTheApprovedField(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("admin_session")
		if err != nil || cookie.Value != "fixture" || r.URL.Path != "/landing_page_business_suite.v1.BrandingService/UpdateBranding" || r.Header.Get("Authorization") != "" {
			t.Error("wrong owner request")
		}
		var body map[string]any
		if json.NewDecoder(r.Body).Decode(&body) != nil || len(body) != 1 || body["comingSoonEnabled"] != false {
			t.Errorf("wrong body %v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"branding":{"comingSoonEnabled":false}}`))
	}))
	defer server.Close()
	if err := updateWaitlist(t.Context(), server.Client(), server.URL, "fixture", false); err != nil {
		t.Fatal(err)
	}
}
