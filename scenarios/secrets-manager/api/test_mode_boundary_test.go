package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
)

func boundaryStatus(t *testing.T, db *database.RoutedDB, method, target string, marked bool) (int, bool) {
	t.Helper()
	t.Setenv(apihttp.TestModeForceEnableEnv, "1")
	t.Setenv("SECRETS_MANAGER_OWNER_TOKEN", "fixture-owner-token")
	reached := false
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { reached = true })
	handler := apihttp.TestModeMiddleware(testModeBoundary(ownerAuthBoundary(next, nil, nil), db))
	request := httptest.NewRequest(method, target, nil)
	if marked {
		request.Header.Set(apihttp.TestModeHeader, apihttp.TestModeValue)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response.Code, reached
}

func boundaryDB(t *testing.T, lease bool) *database.RoutedDB {
	t.Helper()
	ctx := context.Background()
	db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: "file:" + filepath.Join(t.TempDir(), "primary.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if lease {
		if err := db.InstallTestPool(ctx, "file:"+filepath.Join(t.TempDir(), "leased.db"), "boundary-lease", 0); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func TestTestModeMarkerAloneNeverSkipsOwnerAuth(t *testing.T) {
	db := boundaryDB(t, false)
	for _, target := range []string{
		"/api/v1/credentials/secrets/status", "/api/v1/credentials/doctor", "/api/v1/credentials/keyring/inspect",
		"/api/v1/security/compliance", "/api/v1/campaigns", "/api/v1/files/content?path=PRD.md",
	} {
		for name, pool := range map[string]*database.RoutedDB{"no lease": db, "no database": nil} {
			if code, reached := boundaryStatus(t, pool, http.MethodGet, target, true); reached || code < 400 {
				t.Errorf("%s (%s): code=%d reached=%t, want refusal", target, name, code, reached)
			}
		}
	}
}

func TestTestModeWithLeaseCannotReachHostEffects(t *testing.T) {
	db := boundaryDB(t, true)
	for _, route := range []struct{ method, target string }{
		{http.MethodPost, "/api/v1/credentials/secrets/provision"},
		{http.MethodPost, "/api/v1/credentials/keyring/repair"},
		{http.MethodPost, "/api/v1/credentials/receipt-signing/rotate"},
		{http.MethodPost, "/api/v1/vaults/personal/items/one/provider"},
		{http.MethodGet, "/api/v1/vaults/personal/items/one/rotation"},
		{http.MethodPost, "/api/v1/broker/sessions/one/operations"},
		{http.MethodPost, "/vrooli.secrets_manager.v1.credentials.CredentialBrokerService/ExecuteBrokerOperation"},
		{http.MethodGet, "/api/v1/credentials/secrets/status"},
		{http.MethodPost, "/api/v1/vulnerabilities/fix"},
		{http.MethodPost, "/api/v1/security/../vulnerabilities/fix"},
		{http.MethodGet, "/api/v1/files/content?path=PRD.md"},
		{http.MethodPost, "/api/v1/security/scan-files"},
		{http.MethodPost, "/api/v1/native-host/fill"},
		{http.MethodPost, "/api/v1/credential-use/browser/sessions"},
		{http.MethodPost, "/api/v1/not-yet-classified"},
	} {
		if code, reached := boundaryStatus(t, db, route.method, route.target, true); reached || code != http.StatusForbidden {
			t.Errorf("%s %s: code=%d reached=%t, want 403", route.method, route.target, code, reached)
		}
	}
}

func TestTestModeWithLeaseReachesIsolatedRoutes(t *testing.T) {
	db := boundaryDB(t, true)
	for _, route := range []struct{ method, target string }{
		{http.MethodGet, "/api/v1/access/summary"},
		{http.MethodPost, "/api/v1/vaults/default/items"},
		{http.MethodPost, "/api/v1/grants"},
	} {
		if code, reached := boundaryStatus(t, db, route.method, route.target, true); !reached || code != http.StatusOK {
			t.Errorf("%s %s: code=%d reached=%t, want handler", route.method, route.target, code, reached)
		}
		if _, reached := boundaryStatus(t, db, route.method, route.target, false); reached {
			t.Errorf("%s %s: an unmarked request inherited the test lease", route.method, route.target)
		}
	}
}
