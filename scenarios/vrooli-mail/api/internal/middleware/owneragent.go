package middleware

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/api-core/identity"
	"vrooli-mail/internal/settings"
)

// OwnerAgentPolicy turns the installation's owner-agent access settings into
// Mail capabilities for verified Agent Manager agents. Defaults are off; when
// enabled, the settings are the owner's approval and no per-agent approval is
// required. A locally attached agent may lack an owner subject; when the
// installation has exactly one mailbox owner we attribute it to that owner.
func OwnerAgentPolicy(next http.Handler, repo settings.Repository, resolveOwner func(context.Context) (string, error), now func() time.Time) http.Handler {
	if now == nil {
		now = time.Now
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, ok := identity.PrincipalFromContext(r.Context())
		if !ok || !principal.IsVerified() || principal.Kind != identity.ActorAgent || principal.Source != identity.SourceAgentProvenance || repo == nil {
			next.ServeHTTP(w, r)
			return
		}
		policy, err := repo.Read(r.Context())
		if err != nil {
			next.ServeHTTP(w, r)
			return
		}
		current := now()
		read := policy.ReadAllowed(current)
		draft := policy.DraftAllowed(current)
		if !read && !draft {
			next.ServeHTTP(w, r)
			return
		}
		scopes := append([]string(nil), principal.Scopes...)
		if read {
			scopes = appendScope(scopes, "vrooli-mail:read")
			// The phone channel is part of the owner's readable communications,
			// so its read scope is granted alongside mail read. Reading
			// verification codes stays separately gated by the code setting.
			scopes = appendScope(scopes, "vrooli-mail:phone.read")
		}
		if draft {
			scopes = appendScope(scopes, "vrooli-mail:write")
		}
		owner := principal.Owner
		if strings.TrimSpace(principal.OwnerSubject()) == "" && resolveOwner != nil {
			if inferred, err := resolveOwner(r.Context()); err == nil {
				owner = strings.TrimSpace(inferred)
			}
		}
		principal.Scopes = scopes
		principal.Owner = owner
		next.ServeHTTP(w, r.WithContext(identity.WithPrincipal(r.Context(), principal)))
	})
}

func appendScope(scopes []string, scope string) []string {
	for _, existing := range scopes {
		if existing == scope {
			return scopes
		}
	}
	return append(scopes, scope)
}
