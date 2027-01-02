package main

import (
	"net/http"
	"testing"
)

// [REQ:SEC-ACCESS-002]
func TestLockedWorkspaceHidesNamedFeedsAndKeepsEmergencyControls(t *testing.T) {
	router := newAPIServer(nil, NewLogger("test")).routes()
	call := func(method, path string, body any, want int) {
		t.Helper()
		response := vaultRequest(t, router, method, "/api/v1/"+path, body)
		if response.Code != want {
			t.Fatalf("%s %s status %d, want %d", method, path, response.Code, want)
		}
	}
	call("POST", "vaults/fixture/lock", nil, 200)
	for _, path := range []string{"agents", "access-requests", "grants", "audit", "sources"} {
		call("GET", path, nil, http.StatusLocked)
	}
	call("GET", "access/summary", nil, 200)
	call("POST", "access/exit-all", nil, 200)
	call("POST", "vaults/fixture/unlock", map[string]string{"passphrase": fixturePassphrase}, 200)
	call("GET", "agents", nil, 200)
}
