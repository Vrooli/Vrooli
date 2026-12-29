package owner

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"scenario-authenticator/internal/accounts"

	"github.com/vrooli/api-core/authn"
)

type stored struct{ password string }

func (s *stored) HasAccounts(context.Context) (bool, error) { return true, nil }
func (s *stored) ResetOwnerPassword(_ context.Context, password string, _ accounts.RequestMeta) (string, error) {
	s.password = password
	return "o@example.test", nil
}

func TestOnlyAProofFromElsewhereSetsANewPassword(t *testing.T) {
	accounts := &stored{}
	h := Handler{Accounts: accounts, Proofs: []authn.Config{{Providers: []authn.Provider{authn.NewPersonalLocalProviderWithSessionToken("desktop-session")}}}}
	send := func(header ...string) int {
		r := httptest.NewRequest(http.MethodPost, Path+"/password", strings.NewReader(`{"password":"N3wPassword"}`))
		r.Host, r.RemoteAddr = "127.0.0.1", "127.0.0.1:5000"
		r.Header.Set("Content-Type", "application/json")
		for i := 0; i+1 < len(header); i += 2 {
			r.Header.Set(header[i], header[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for name, header := range map[string][]string{
		"being on this computer": nil,
		"a signed-in token":      {"Authorization", "Bearer anything"},
		"a made-up assertion":    {"Cf-Access-Jwt-Assertion", "made-up"},
		"an agent":               {"X-Vrooli-Local-Session", "desktop-session", "X-Agent-Identity-Token", "a"},
	} {
		if code := send(header...); code != http.StatusForbidden || accounts.password != "" {
			t.Errorf("%s: %d", name, code)
		}
	}
	if code := send("X-Vrooli-Local-Session", "desktop-session"); code != http.StatusOK || accounts.password != "N3wPassword" {
		t.Fatalf("the desktop app: %d", code)
	}
}

// The same proof, and nothing weaker, is what marks a request as the person's
// for the first account and the first link.
func TestPresenceMarksOnlyAProvenRequest(t *testing.T) {
	h := Handler{Proofs: []authn.Config{{Providers: []authn.Provider{authn.NewPersonalLocalProviderWithSessionToken("desktop-session")}}}}
	for proof, want := range map[string]bool{"": false, "wrong": false, "desktop-session": true} {
		var got bool
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		r.Host, r.RemoteAddr = "127.0.0.1", "127.0.0.1:5000"
		if proof != "" {
			r.Header.Set("X-Vrooli-Local-Session", proof)
		}
		h.Presence(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			got = accounts.OwnerPresent(r.Context())
		})).ServeHTTP(httptest.NewRecorder(), r)
		if got != want {
			t.Errorf("%q: present = %v", proof, got)
		}
	}
}
