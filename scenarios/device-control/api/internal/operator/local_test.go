package operator

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
)

// verifiedAgentRequest is a request that the provenance middleware resolved to
// an active, verified agent run.
func verifiedAgentRequest(method, target string) *http.Request {
	r := httptest.NewRequest(method, target, nil)
	return r.WithContext(provenance.NewContext(r.Context(), provenance.Provenance{
		Actor:              provenance.ActorAgent,
		VerificationStatus: provenance.VerificationVerified,
		RunID:              "run-agent-default",
	}))
}

// An agent is a trusted operator of the local tools by default; the device list
// and the browser surface are open to it without an operator grant.
func TestVerifiedAgentIsLocalOperatorByDefault(t *testing.T) {
	for _, target := range []string{"/api/v1/devices", "/api/v1/browser/observability"} {
		owner, ok := Authorize(verifiedAgentRequest(http.MethodPost, target))
		require.True(t, ok, target)
		require.True(t, IsLocalOwner(owner), target)
	}
}

// Protection is an opt-in exception: a resource an owner names stays refused to
// an agent while the local human operator keeps full access.
func TestProtectingAResourceStillRefusesAgent(t *testing.T) {
	undo := Protect("/api/v1/devices/operator-protected-fixture")
	defer undo()
	_, ok := Authorize(verifiedAgentRequest(http.MethodPost, "/api/v1/devices/operator-protected-fixture/actuate"))
	require.False(t, ok, "an opted-in protected resource stays refused to an agent")

	var owner string
	Open(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		owner, ok = Authorize(r)
	})).ServeHTTP(httptest.NewRecorder(),
		httptest.NewRequest(http.MethodPost, "/api/v1/devices/operator-protected-fixture/actuate", nil))
	require.True(t, ok, "the local human operator is never affected by agent protection")
	require.True(t, IsLocalOwner(owner))
}

// An asserted identity header without a verified agent run never promotes the
// caller to the operator.
func TestUnverifiedAgentHeaderIsStillRefused(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/api/v1/devices", nil)
	r.Header.Set("X-Agent-Identity-Token", "asserted-but-unverified")
	_, ok := Authorize(r)
	require.False(t, ok)
}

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

func TestLocalOwnerRequiresVerifiedLocalContext(t *testing.T) {
	_, ok := LocalOwner(httptest.NewRequest(http.MethodPost, "/api/v1/agents/start", nil).Context())
	require.False(t, ok)

	var owner string
	Open(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		owner, ok = LocalOwner(r.Context())
	})).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/v1/agents/start", nil))
	require.True(t, ok)
	require.True(t, IsLocalOwner(owner))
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

func TestOpenInterfaceAdmitsTheTunnelAssertionItCannotVerify(t *testing.T) { // [REQ:DVC-P0-032]
	// The shared layer records FailureUnavailable when a credential is presented
	// but no verifier is configured. Behind the access-protected tunnel that is
	// the Cf-Access assertion, which this scenario does not consume, so the
	// tunnel's loopback operator still reaches the machine owner.
	status := func(r *http.Request, class identity.FailureClass) *http.Request {
		return r.WithContext(identity.WithStatus(r.Context(), identity.Status{FailureClass: class}))
	}
	r := status(httptest.NewRequest(http.MethodPost, "/api/v1/surfaces", nil), identity.FailureUnavailable)
	r.Header.Set("Cf-Access-Jwt-Assertion", "tunnel-issued")
	owner, ok := admitted(t, r)
	require.True(t, ok)
	require.True(t, IsLocalOwner(owner))

	// A resolved rejection (a real verifier refused the credential) is not the
	// same: it never becomes the local operator.
	rejected := status(httptest.NewRequest(http.MethodPost, "/api/v1/surfaces", nil), identity.FailureInvalid)
	rejected.Header.Set("Cf-Access-Jwt-Assertion", "tunnel-issued")
	_, ok = admitted(t, rejected)
	require.False(t, ok)

	// The same header on another website's request is still refused, so the
	// tunnel's header is not a bypass for a cross-site caller.
	cross := status(httptest.NewRequest(http.MethodPost, "/api/v1/surfaces", nil), identity.FailureUnavailable)
	cross.Header.Set("Cf-Access-Jwt-Assertion", "tunnel-issued")
	cross.Header.Set("Sec-Fetch-Site", "cross-site")
	_, ok = admitted(t, cross)
	require.False(t, ok)
}

func TestOpenInterfaceKeepsVerifiedCallersBounded(t *testing.T) { // [REQ:DVC-P0-032]
	agent := identity.Principal{Kind: identity.ActorAgent, Source: identity.SourceScenarioAuthenticator, Verified: true, Subject: "run-1", Scopes: []string{"device-control:read"}}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/surfaces", nil)
	_, ok := admitted(t, r.WithContext(identity.WithPrincipal(r.Context(), agent)))
	require.False(t, ok, "an agent-shaped identity principal without a provenance-verified run is not the local operator")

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
	for _, h := range []string{"X-Forwarded-Host", "Origin", "Authorization", "X-Vrooli-Local-Session", "X-Agent-Identity-Token", "X-Agent-Operation-Token", "X-Vrooli-Workspace-Target-Credential", "X-Vrooli-Browser-Grant-Receipt", "X-Vrooli-Local-HTTP-Role", "X-Surface-Owner", "X-Device-Target-Owner", "X-Browser-Target-Owner"} {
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
