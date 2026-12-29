// Package access shares the installation-owner boundary for private Studio operations.
package access

import (
	"github.com/vrooli/api-core/authn"
	"net/http"
)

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
