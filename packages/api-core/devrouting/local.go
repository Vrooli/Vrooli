package devrouting

import (
	"net/http"
	"strings"

	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/authn"
)

// LocalMux guards routes mounted on it so only direct requests from this
// computer may reach them. A browser, UI proxy, or remote caller receives the
// same not-found answer as an unmounted path.
type LocalMux struct{ *http.ServeMux }

// Handle mounts handler behind the host-local control boundary.
func (m LocalMux) Handle(pattern string, handler http.Handler) {
	m.ServeMux.Handle(pattern, hostLocal(handler))
}

func hostLocal(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !localRequest(r) {
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// LocalTestMode allows a local test browser to consume a lease through the
// scenario's UI. Only the direct control client can install or change it.
// Reject a remote marker before the pinned middleware selects any storage.
func LocalTestMode(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if testModeMarked(r) && (!authn.FromThisComputer(r) || !apihttp.SameOriginOrNonBrowser(r)) {
			http.Error(w, "test routing unavailable", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func localRequest(r *http.Request) bool {
	if r == nil || r.URL == nil || r.URL.IsAbs() || !authn.FromThisComputer(r) {
		return false
	}
	for _, header := range []string{
		"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto",
		"X-Real-Ip", "Cf-Connecting-Ip", "Cf-Ray",
		"Origin", "Sec-Fetch-Site", "Sec-Fetch-Mode", "Sec-Fetch-Dest", "Sec-Fetch-User", "Sec-Fetch-Storage-Access",
	} {
		if len(r.Header.Values(header)) != 0 {
			return false
		}
	}
	return true
}

func testModeMarked(r *http.Request) bool {
	if r == nil {
		return false
	}
	if len(r.Header.Values(apihttp.TestModeHeader)) != 0 || len(r.Header.Values(apihttp.TestLeaseHeader)) != 0 {
		return true
	}
	if r.URL == nil {
		return false
	}
	return strings.Contains(r.URL.RawQuery, apihttp.TestModeWebSocketQuery) ||
		strings.Contains(r.URL.RawQuery, apihttp.TestLeaseWebSocketQuery) ||
		strings.Contains(r.URL.RawQuery, "__vrooli_test_")
}
