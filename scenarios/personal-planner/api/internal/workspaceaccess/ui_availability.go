package workspaceaccess

import (
	"context"
	"net/http"
	"slices"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
)

// OwnerUIAvailability makes Planner's interface work by itself on the trusted
// machine: a caller at this computer with no verified identity opens the
// installation owner's workspace as the owner, marked by api-core's UI
// availability fallback (source ui_fail_open). A nonlocal anonymous caller
// never receives the owner fallback; it must present an identity the configured
// providers verify (the running installation's one owner sign-in or managed
// binding).
//
// Verified callers keep their own principal and workspace. Explicit
// credentials, delegated agent requests and Test Genie's leased fixtures keep
// their own boundaries. Exempt paths (the recipient-bound shared viewer and
// machine webhooks) see the caller as it arrived. Cross-site browser requests
// are still refused by BrowserBoundary.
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
		if principal.IsVerified() || slices.Contains(exempt, r.URL.Path) || provenance.FromContext(ctx).IsAgent() ||
			len(r.Header.Values(TestLeaseHeader)) != 0 || authn.HasExplicitCredentials(r) ||
			!authn.FromThisComputer(r) {
			next.ServeHTTP(w, r)
			return
		}
		fallback.ServeHTTP(w, r)
	})
}
