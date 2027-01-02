// Package access shares the installation-owner boundary for private Studio operations.
package access

import (
	"github.com/vrooli/api-core/authn"
	"net/http"
)

// Permitted admits the installation owner through local use or a verified owner
// sign-in. Agent identity and operation tokens are refused for every private
// Studio route, including the stateless manuscript audit: Prose Studio has no
// reviewed agent operation policy or grant covering that route, so a verified
// agent is never promoted to owner. See docs/operations/MANUSCRIPT.md.
func Permitted(config authn.Config, r *http.Request, capability string) bool {
	if v := r.Header.Get("Sec-Fetch-Site"); v != "" && v != "none" && v != "same-origin" {
		return false
	}
	if len(r.Header.Values("X-Agent-Identity-Token"))+len(r.Header.Values("X-Agent-Operation-Token")) > 0 {
		return false
	}
	if authn.FromThisComputer(r) && r.Header.Get("Authorization") == "" && r.Header.Get("Cf-Access-Jwt-Assertion") == "" {
		return true
	}
	p, err := config.Authenticate(r.Context(), r)
	return err == nil && authn.ProvenOwner(p, capability)
}
