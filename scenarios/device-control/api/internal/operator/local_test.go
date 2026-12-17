package operator

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
)

// admitted runs a request through Open and reports the owner Authorize sees.
func admitted(t *testing.T, r *http.Request) (string, bool) {
	t.Helper()
	var owner string
	var ok bool
	Open(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		owner, ok = Authorize(r)
	})).ServeHTTP(httptest.NewRecorder(), r)
	return owner, ok
}

func TestOpenInterfaceNeedsNoSignIn(t *testing.T) { // [REQ:DVC-P0-032]
	for _, site := range []string{"", "same-origin", "none"} {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			r := httptest.NewRequest(method, "/api/v1/surfaces", nil)
			if site != "" {
				r.Header.Set("Sec-Fetch-Site", site)
			}
			owner, ok := admitted(t, r)
			require.True(t, ok, "site %q method %s", site, method)
			require.True(t, IsLocalOwner(owner))
		}
	}
}

func TestOpenInterfaceRefusesOtherWebsites(t *testing.T) { // [REQ:DVC-P0-032]
	for _, site := range []string{"cross-site", "same-site"} {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/surfaces", nil)
		r.Header.Set("Sec-Fetch-Site", site)
		_, ok := admitted(t, r)
		require.False(t, ok, site)
	}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/surfaces", nil)
	r.Header.Add("Sec-Fetch-Site", "same-origin")
	r.Header.Add("Sec-Fetch-Site", "cross-site")
	_, ok := admitted(t, r)
	require.False(t, ok)
}

func TestOpenInterfaceKeepsVerifiedCallersBounded(t *testing.T) { // [REQ:DVC-P0-032]
	agent := identity.Principal{Kind: identity.ActorAgent, Source: identity.SourceScenarioAuthenticator, Verified: true, Subject: "run-1", Scopes: []string{"device-control:read"}}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/surfaces", nil)
	_, ok := admitted(t, r.WithContext(identity.WithPrincipal(r.Context(), agent)))
	require.False(t, ok, "a verified agent must not become the local operator")

	r = httptest.NewRequest(http.MethodPost, "/api/v1/surfaces", nil)
	r.Header.Set("X-Agent-Identity-Token", "unverified")
	_, ok = admitted(t, r)
	require.False(t, ok, "an agent credential never falls back to the operator")
}

func TestOpenIsOnlyForUnclaimedSameOriginRequests(t *testing.T) { // [REQ:DVC-P0-032]
	request := func() *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/surfaces", nil)
		r.Host = "127.0.0.1:19164"
		r.RemoteAddr = "[::1]:12000"
		r.Header.Set("X-Forwarded-Host", "localhost:23645")
		r.Header.Set("Origin", "http://localhost:23645")
		return r
	}
	for _, site := range []string{"", "same-origin"} {
		r := request()
		if site != "" {
			r.Header.Set("Sec-Fetch-Site", site)
		}
		_, ok := admitted(t, r)
		require.True(t, ok)
		for _, origin := range []string{"null", "https://other.example", "http://localhost:19164"} {
			r := r.Clone(r.Context())
			r.Header.Set("Origin", origin)
			_, ok := admitted(t, r)
			require.False(t, ok, origin)
		}
	}
	for _, h := range []string{"X-Forwarded-Host", "Origin", "Authorization", "X-Vrooli-Local-Session", "X-Agent-Identity-Token", "X-Agent-Operation-Token", "X-Vrooli-Workspace-Target-Credential", "X-Vrooli-Browser-Grant-Receipt", "X-Vrooli-Local-HTTP-Role", "Cf-Access-Jwt-Assertion", "X-Surface-Owner", "X-Device-Target-Owner", "X-Browser-Target-Owner"} {
		t.Run(h, func(t *testing.T) {
			r := request()
			r.Header.Add(h, "invalid")
			Open(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				require.False(t, Local(r.Context()))
				_, allow := Authorize(r)
				require.False(t, allow)
			})).ServeHTTP(httptest.NewRecorder(), r)
		})
	}
	r := request()
	_, ok := admitted(t, r.WithContext(identity.WithStatus(r.Context(), identity.Status{FailureClass: identity.FailureInvalid})))
	require.False(t, ok)
}
