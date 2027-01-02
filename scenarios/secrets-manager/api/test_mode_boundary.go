package main

import (
	"context"
	"net/http"
	"path"
	"strings"

	"github.com/vrooli/api-core/database"
)

type pinnedTestLeaseKey struct{}

// testModeBoundary decides what the unauthenticated test-mode marker may do.
// The marker is a routing hint that any caller can send, so on its own it
// grants nothing: the request must be pinned to a live isolated test database,
// and it may never reach an effect that database cannot isolate (the host
// credential store, repository files, native messaging or agent processes).
func testModeBoundary(next http.Handler, db *database.RoutedDB) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !database.IsTestMode(r.Context()) || publicBootstrapRoute(r) {
			next.ServeHTTP(w, r)
			return
		}
		if !testModeRouteIsolated(r) {
			writeAuthBoundaryError(w, http.StatusForbidden, `{"error":"test_mode_host_effect","message":"this route reaches the host and is unavailable to test-mode requests"}`)
			return
		}
		var ctx context.Context
		var err error
		if db == nil {
			err = &database.ErrLeaseMismatch{}
		} else {
			ctx, err = db.PinTestPool(r.Context(), db.ActiveLeaseID())
		}
		if err != nil {
			writeAuthBoundaryError(w, http.StatusServiceUnavailable, `{"error":"test_lease_inactive","message":"test-mode requests need an active isolated test database"}`)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, pinnedTestLeaseKey{}, true)))
	})
}

func hasPinnedTestLease(ctx context.Context) bool {
	pinned, _ := ctx.Value(pinnedTestLeaseKey{}).(bool)
	return pinned && database.IsTestMode(ctx)
}

func publicRoute(r *http.Request) bool {
	return sharedItemsRequest(r) || sharedBrowserRequest(r) || publicBootstrapRoute(r)
}

// Shared discovery reads the vault, so marked requests still require a pinned
// test lease. Only bootstrap routes can run before that lease is installed.
func publicBootstrapRoute(r *http.Request) bool {
	switch r.URL.Path {
	case "/health", "/api/v1/health", "/api/v1/enrollment/start", "/api/v1/enrollment/status", "/api/v1/enrollment/complete",
		"/api/v1/auth/login", "/api/v1/auth/register", "/api/v1/auth/refresh":
		return true
	}
	return r.Method == http.MethodOptions || strings.HasPrefix(r.URL.Path, "/vrooli.dev_routing.v1.routing.RoutingService/")
}

// testModeIsolatedWrites are the route families whose writes stay inside the
// routed database. A new write route is refused in test mode until it is added.
var testModeIsolatedWrites = []string{
	"access", "access-requests", "assurance",
	"exports", "grants", "machine-principals", "members",
	"password/generate", "recovery/activate",
	"sources", "vaults",
}

func testModeRouteIsolated(r *http.Request) bool {
	if sharedBrowserRequest(r) {
		return false
	}
	clean := path.Clean(r.URL.Path)
	const rpcPrefix = "/vrooli.secrets_manager.v1.credentials.CredentialBrokerService/"
	if strings.HasPrefix(clean, rpcPrefix) {
		switch strings.TrimPrefix(clean, rpcPrefix) {
		case "RequestAccess", "GetAccessRequest", "WaitAccessRequest", "FinishAccessRequest", "ConsumeAccessRequest":
			return true
		}
		return false
	}
	route := strings.TrimPrefix(clean, "/api/v1/")
	family, _, _ := strings.Cut(route, "/")
	switch family {
	case "project-credentials", "settings", "files", "native-host", "credentials", "credential-use", "broker", "resources":
		return false
	case "vaults":
		// These adapters can contact a real provider or launch a browser.
		if strings.HasSuffix(route, "/provider") || strings.HasSuffix(route, "/rotation") {
			return false
		}
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return true
	}
	return testModeWriteAllowed(route)
}

func testModeWriteAllowed(route string) bool {
	for _, family := range testModeIsolatedWrites {
		if route == family || strings.HasPrefix(route, family+"/") {
			return true
		}
	}
	return false
}
