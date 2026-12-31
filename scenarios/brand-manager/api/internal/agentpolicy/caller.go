package agentpolicy

import (
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
)

type caller struct {
	provenance              provenance.Provenance
	principal               identity.Principal
	present, agent, bounded bool
}

// Observed agent signals only narrow existing access. A caller header
// cannot serve as proof of identity or bypass a verified restriction.
func requestCaller(r *http.Request) caller {
	p := provenance.FromContext(r.Context())
	principal, present := identity.PrincipalFromContext(r.Context())
	hint := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Vrooli-Caller")))
	agent := p.IsAgent() || principal.Kind == identity.ActorAgent || p.Invocation.HarnessKind != "" || strings.Contains(hint, "agent")
	_, authority := authn.RequestOperationAuthorityFromContext(r.Context())
	return caller{provenance: p, principal: principal, present: present, agent: agent, bounded: authority || p.Grant != nil || principal.Grant != nil}
}

func (c caller) valid(r *http.Request, now time.Time) bool {
	p := c.provenance
	if p.VerificationStatus == provenance.VerificationInvalid {
		return false
	}
	if r.Header.Get("X-Agent-Identity-Token") != "" && !p.IsVerifiedAgent() {
		return false
	}
	if c.present && !c.principal.ExpiresAt.IsZero() && !now.Before(c.principal.ExpiresAt) {
		return false
	}
	return !p.IsAgent() || p.ExpiresAt.IsZero() || now.Before(p.ExpiresAt)
}

// A local decision cannot expand the delegated operation.
func (c caller) checkGrant(r *http.Request, route string, op operation) error {
	if !c.bounded {
		return nil
	}
	ctx := r.Context()
	if p := c.provenance; !c.present && p.IsVerifiedAgent() {
		ctx = identity.WithPrincipal(ctx, identity.Principal{Kind: identity.ActorAgent, Verified: true, Subject: p.RunID, Owner: p.Subject, Source: identity.SourceAgentProvenance, Scopes: p.Scopes, Grant: p.Grant, ExpiresAt: p.ExpiresAt})
	}
	for _, key := range op.keys {
		permission, known := permissions[key]
		if !known {
			return authn.ErrOperation
		}
		if _, err := authn.RequireOperation(ctx, "brand-manager:"+permission.effect, permission.operation, "brand-manager:"+strings.TrimPrefix(route, "/")); err != nil {
			return err
		}
	}
	return nil
}
