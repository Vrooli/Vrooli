package workspaceaccess

import (
	"context"
	"net/http"
	"slices"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
)

// explicitCredentials are proofs a caller presents on purpose (a CLI or
// service token, an Access assertion, the local-socket session and role).
// Such a caller is left to its verifier, including when the proof fails, so
// a bounded or mistaken credential never widens into the owner. An ambient
// browser cookie is not on this list: a stale sign-in must not lock the owner
// out of their own interface.
var explicitCredentials = []string{"Authorization", "Cf-Access-Jwt-Assertion", "X-Vrooli-Local-Session", "X-Vrooli-Local-HTTP-Role"}

// OwnerUIAvailability makes Planner's interface work by itself: a caller with
// no verified identity opens the installation owner's workspace as the owner,
// marked by api-core's UI availability fallback (source ui_fail_open). This
// is the ecosystem's explicit availability tradeoff; remote reach is governed
// by the access-protected tunnel, not by a per-app sign-in.
//
// Verified callers keep their own principal and workspace. Explicit
// credentials, delegated agent requests and Test Genie's leased fixtures keep
// their own boundaries. Exempt paths (the recipient-bound shared viewer and
// machine webhooks) see the caller as it arrived. Cross-site browser requests
// are still refused by BrowserBoundary.
//
// The access-protected tunnel injects a Cloudflare assertion this installation
// has no provider for, so the shared layer records FailureUnavailable for it.
// When that assertion is the only credential offered it is inert: the tunnel
// delivers a request that is this machine's owner, so the local operator path
// stands (device-control's operator.Open makes the same distinction). A
// resolved rejection, a credential this service does understand, and every
// cross-site caller are still refused.
func OwnerUIAvailability(bindings []authn.OwnerBinding, exempt []string, next http.Handler) http.Handler {
	key := InstallationOwnerKey(bindings)
	owner := localOwner(bindings)
	owner.Source, owner.Sources, owner.Scopes = identity.SourceUIFailOpen, []identity.AuthSource{identity.SourceUIFailOpen}, []string{"*"}
	fallback := authn.UIAvailabilityFallback(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Domain rows belong to the owner's subject, so the shared fallback's
		// marker carries the installation owner rather than a stand-in.
		ctx := r.Context()
		status, _ := identity.StatusFromContext(ctx)
		status.Principal = owner
		ctx = context.WithValue(identity.WithStatus(identity.WithPrincipal(ctx, owner), status), personalWorkspaceKey{}, key)
		next.ServeHTTP(w, r.WithContext(ctx))
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		principal, _ := identity.PrincipalFromContext(ctx)
		status, _ := identity.StatusFromContext(ctx)
		inertTunnelAssertion := status.FailureClass == identity.FailureUnavailable &&
			offered(r, "Cf-Access-Jwt-Assertion") &&
			!offered(r, "Authorization", "X-Vrooli-Local-Session", "X-Vrooli-Local-HTTP-Role")
		if principal.IsVerified() || slices.Contains(exempt, r.URL.Path) || provenance.FromContext(ctx).IsAgent() ||
			offered(r, TestLeaseHeader) || (offered(r, explicitCredentials...) && !inertTunnelAssertion) {
			next.ServeHTTP(w, r)
			return
		}
		fallback.ServeHTTP(w, r)
	})
}

func offered(r *http.Request, headers ...string) bool {
	return slices.ContainsFunc(headers, func(header string) bool { return len(r.Header.Values(header)) > 0 })
}
