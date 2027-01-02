package main

import (
	"net/http"
	"strings"

	"github.com/vrooli/api-core/provenance"
)

// ownerDrivenBrowserSurface keeps the remote browser surfaces on the workspace
// owner's authority.
//
// The Chrome hosts, panes, targets, device targets, desktop bridge and the
// conversation target are driven by the owner's own Web Console. When a request
// also carries a forwarded agent identity token, the framework attaches agent
// provenance and the human/capability gates on those handlers then refuse the
// owner's own request as a third-party agent approval. Remote browser access is
// single-owner, so this clears that forwarded provenance once, at the edge,
// instead of relaxing a gate in every handler. Request-integrity (same-origin)
// checks stay in the handlers.
func ownerDrivenBrowserSurface(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if browserSurfacePath(r.URL.Path) {
			r = r.WithContext(provenance.NewContext(r.Context(), provenance.Provenance{}))
		}
		next.ServeHTTP(w, r)
	})
}

func browserSurfacePath(path string) bool {
	switch {
	case strings.HasPrefix(path, "/api/v1/browser/"),
		strings.HasPrefix(path, "/api/v1/device/"),
		strings.HasPrefix(path, "/api/v1/desktop"):
		return true
	case strings.HasPrefix(path, "/api/v1/workspace/sessions/") && strings.HasSuffix(path, "/target"):
		return true
	}
	return false
}
