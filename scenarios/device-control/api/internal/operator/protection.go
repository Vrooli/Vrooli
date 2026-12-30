package operator

import (
	"net/http"

	"github.com/vrooli/api-core/authn"
)

// An agent is a trusted operator of this machine's local tools by default.
// Protection is an opt-in exception: a request target stays refused to a
// verified agent only when an owner names it. The one exception registry lives
// in the shared authn package (authn.ProtectTargets/TargetProtected), so a
// scenario cannot keep a private exception list that silently disagrees with
// the rest of the fleet. See
// docs/internal/auth-consolidation/TRUST-FIRST-TOPOLOGY.md.

// Protect names specific request targets that stay refused to a verified agent
// run. It is the only way to withhold a resource from an agent; calling it with
// no targets (the default) leaves the whole interface open to agents. The local
// human operator is never affected. Matching is by exact path or path prefix on
// a segment boundary, so "/api/v1/devices/fixture" also protects
// "/api/v1/devices/fixture/actuate". The returned function removes the named
// targets again.
func Protect(targets ...string) func() {
	return authn.ProtectTargets(targets...)
}

// Protected reports whether the request targets a resource an owner opted to
// protect from agents.
func Protected(r *http.Request) bool {
	if r == nil {
		return false
	}
	return authn.TargetProtected(r.URL.Path)
}
