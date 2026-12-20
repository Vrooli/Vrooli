// Package apihttp provides shared HTTP middleware used across scenario APIs.
//
// The middleware in this package layers on top of any Go http.Handler — it is
// agnostic to whether a handler is hand-rolled REST, gorilla/mux, or a
// Connect-RPC handler.
package apihttp

import (
	"context"
	"regexp"

	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/projectmeta"
	"github.com/vrooli/api-core/provenance"
)

// TestModeHeader is the single recognized request header that opts an
// in-flight request into the test-mode routing path. Only the exact value
// "1" turns it on; any other value (including "true", "yes", empty, missing)
// is ignored.
const (
	TestModeHeader          = "X-Vrooli-Test-Mode"
	TestModeValue           = "1"
	TestLeaseHeader         = "X-Vrooli-Test-Lease-ID"
	TestLeaseWebSocketQuery = "__vrooli_test_lease_id"
	// TestModeWebSocketQuery carries the same development-only routing marker
	// for browser WebSockets, whose constructor cannot set request headers.
	TestModeWebSocketQuery = "__vrooli_test_mode"
)

// TestModeForceEnableEnv is a documented escape hatch: when set to "1",
// TestModeMiddleware behaves as if the project were in development mode
// regardless of service.json. Intended for CI scenarios where the mode flag
// can't easily be flipped.
const TestModeForceEnableEnv = "VROOLI_TEST_MODE_FORCE_ENABLE"

// The lease is a non-secret routing constraint. Neither the marker nor a
// claimed lease ID authorizes a delegated caller to choose another data plane.
// In particular, a forwarded agent cannot inherit the receiving server's trust.
func MayRouteTestTraffic(ctx context.Context) bool {
	if provenance.FromContext(ctx).IsVerifiedAgent() {
		return false
	}
	principal, verified := identity.PrincipalFromContext(ctx)
	return !verified || (principal.Kind != identity.ActorAgent && principal.Grant == nil)
}

var testLeasePattern = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_.:-]{0,191}$")

// TestModeMiddleware preserves the development-only marker. A marked request
// with an explicit lease is never allowed to silently become an ordinary
// primary request, including on a production endpoint or malformed upgrade.
func TestModeMiddleware(next http.Handler) http.Handler {
	enabled := projectmeta.IsDevelopment() || os.Getenv(TestModeForceEnableEnv) == "1"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		modes := r.Header.Values(TestModeHeader)
		ids := r.Header.Values(TestLeaseHeader)
		marked := len(modes) == 1 && modes[0] == TestModeValue
		if r.URL != nil && strings.Contains(r.URL.RawQuery, "__vrooli_test_") {
			query, err := url.ParseQuery(r.URL.RawQuery)
			ws := webSocketTestMode(r)
			if strings.Contains(r.URL.RawQuery, TestLeaseWebSocketQuery) && (err != nil || !ws) {
				http.Error(w, "invalid test routing upgrade", http.StatusBadRequest)
				return
			}
			if ws {
				marked = true
				ids = append(ids, query[TestLeaseWebSocketQuery]...)
			}
		}
		if len(ids) > 1 || (len(ids) == 1 && (!marked || !testLeasePattern.MatchString(ids[0]))) {
			http.Error(w, "invalid test routing headers", http.StatusBadRequest)
			return
		}
		if len(ids) > 0 && !enabled {
			http.Error(w, "test routing unavailable", http.StatusPreconditionFailed)
			return
		}
		if enabled && marked {
			if !MayRouteTestTraffic(r.Context()) {
				http.Error(w, "test routing unavailable", http.StatusForbidden)
				return
			}
			lease := ""
			if len(ids) == 1 {
				lease = ids[0]
			}
			r = r.WithContext(database.WithTestModeRequest(r.Context(), lease, MayRouteTestTraffic))
		}
		next.ServeHTTP(w, r)
	})
}

func webSocketTestMode(r *http.Request) bool {
	if r.Method != http.MethodGet || !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return false
	}
	upgrade := false
	for _, value := range r.Header.Values("Connection") {
		for _, token := range strings.Split(value, ",") {
			upgrade = upgrade || strings.EqualFold(strings.TrimSpace(token), "upgrade")
		}
	}
	if !upgrade {
		return false
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	values := query[TestModeWebSocketQuery]
	return err == nil && len(values) == 1 && values[0] == TestModeValue
}
