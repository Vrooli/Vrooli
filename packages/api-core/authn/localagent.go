package authn

import (
	"context"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
)

// LocalAgentBaseline reports whether the verified caller is an *undelegated
// local agent*: a live Agent Manager run credential presented to a service on
// this host, carrying no operator-approved operation grant.
//
// This is the one place the portfolio's "agents are not blocked by default"
// rule is expressed. The operator's own agent holds the local operator's
// capability by default, so an ordinary read or write does not first require a
// per-run grant. Protection is opt-in and specific: a route that must stay
// closed refuses an agent by requiring an independent human
// (RequireIndependentHuman), secret material, or a reviewed operation grant.
//
// The predicate is deliberately narrow:
//   - a delegated agent (principal.Grant != nil) is NOT a baseline agent; it
//     keeps the grant's narrower operation/target limits, and
//   - a verified service principal is never a local agent.
//
// Every caller must be a middleware-verified agent; an unverified header is not
// authority. See docs/concepts/AUTHORIZATION.md.
func LocalAgentBaseline(ctx context.Context) bool {
	p, ok := identity.PrincipalFromContext(ctx)
	if !ok {
		return false
	}
	return LocalAgentBaselinePrincipal(p, provenance.FromContext(ctx))
}

// LocalAgentBaselinePrincipal is LocalAgentBaseline for a boundary that already
// holds the verified principal and provenance (for example a route enforcer
// that resolved the principal itself instead of reading it from context).
func LocalAgentBaselinePrincipal(p identity.Principal, prov provenance.Provenance) bool {
	if p.Kind != identity.ActorAgent || !p.Verified || p.Grant != nil {
		return false
	}
	return prov.IsVerifiedAgent()
}
