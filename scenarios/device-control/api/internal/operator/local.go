package operator

import (
	"context"
	"net/http"

	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
)

// Open makes the interface work by itself: a person who opens Device Control
// is its local operator, with no sign-in and no terminal step. Verified callers
// keep their own principal, so agent runs and service roles stay bounded.
// A cross-site browser request never receives the operator principal; another
// website cannot drive this machine's browsers and devices. Remote reach is
// governed by the access-protected tunnel, not by a per-app login.
func Open(next http.Handler) http.Handler {
	fallback := authn.UIAvailabilityFallback(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A missing identity and a rejected credential are different states.
		// Leave signed callers with their own verifier, including when it fails.
		ctx := r.Context()
		principal, _ := identity.PrincipalFromContext(ctx)
		status, _ := identity.StatusFromContext(ctx)
		// This scenario authenticates no Cloudflare Access provider, so the
		// access-protected tunnel's Cf-Access-Jwt-Assertion is an unverifiable
		// credential: the shared layer records FailureUnavailable for it. The
		// tunnel delivers a loopback request that is this machine's owner, so
		// when that assertion is the only credential offered, it is inert and
		// the local operator path stands. A resolved rejection (a real verifier
		// refused it), a credential this service does understand, and every
		// cross-site caller are still refused.
		inertTunnelAssertion := status.FailureClass == identity.FailureUnavailable &&
			offered(r, "Cf-Access-Jwt-Assertion") &&
			!offered(r, "Authorization", "X-Vrooli-Local-Session", "X-Vrooli-Local-HTTP-Role")
		if Local(ctx) || principal.IsVerified() || (failedIdentity(status) && !inertTunnelAssertion) || !sameOrigin(r) || delegated(r) ||
			offered(r, "Authorization", "X-Vrooli-Local-Session", "X-Vrooli-Local-HTTP-Role") {
			next.ServeHTTP(w, r)
			return
		}
		fallback.ServeHTTP(w, r)
	})
}

// Local reports whether the request comes from this machine's operator: the
// interface opened directly, the kernel-authenticated owner socket, the
// optional private browser launcher, or a verified agent run. An agent is a
// trusted operator of the local tools by default; protection is an opt-in
// exception on a specific resource (see Protect), never a default gate.
func Local(ctx context.Context) bool {
	if localhttp.IsOwner(ctx) || localhttp.IsPersonalBrowser(ctx) {
		return true
	}
	if provenance.FromContext(ctx).IsVerifiedAgent() {
		return true
	}
	principal, ok := identity.PrincipalFromContext(ctx)
	return ok && principal.IsHuman() && principal.Source == identity.SourceUIFailOpen
}

func failedIdentity(status identity.Status) bool {
	return status.FailureClass != "" && status.FailureClass != identity.FailureMissing
}

// delegated reports whether the request asserts an identity this local
// operator gate must not accept on the caller's word alone. A verified agent
// run is a trusted local operator by default, so it is delegated only when the
// request targets a resource an owner opted to protect (see Protect). Every
// unverified asserted header stays delegated, so a caller cannot promote itself
// to the operator by presenting one.
func delegated(r *http.Request) bool {
	ctx := r.Context()
	if provenance.FromContext(ctx).IsVerifiedAgent() {
		return Protected(r)
	}
	return provenance.FromContext(ctx).IsAgent() || offered(r,
		cliutil.HeaderAgentIdentityToken, cliutil.HeaderAgentOperationToken, cliutil.HeaderWorkspaceTargetCredential,
		"X-Vrooli-Browser-Grant-Receipt", "X-Surface-Owner", "X-Device-Target-Owner", "X-Browser-Target-Owner")
}

// Same-origin traffic can arrive directly or through the local UI. Older
// browsers can omit Fetch Metadata. An explicit Origin must always agree.
func sameOrigin(r *http.Request) bool {
	if r.URL.IsAbs() || len(r.Header.Values("Sec-Fetch-Site")) > 1 || len(r.Header.Values("X-Forwarded-Host")) > 1 {
		return false
	}
	switch r.Header.Get("Sec-Fetch-Site") {
	case "", "same-origin", "none":
		return !offered(r, "Origin") || apihttp.MatchesWebSocketOrigin(r)
	default:
		return false
	}
}
