package main

import (
	"database/sql"
	"net/http/httptest"
	"testing"
)

// [REQ:SEC-AGENT-001]
func TestAgentRequestVisibility(t *testing.T) {
	manager := &PasswordManager{memory: true, requests: map[string]accessRequest{
		"job": {WorkspaceID: "local", RequestedBy: "worker", Status: "approved"},
	}}
	for _, role := range []string{"agent", "machine"} {
		for _, actor := range []string{"worker", "other"} {
			r := httptest.NewRequest("GET", "/api/v1/access-requests/job", nil)
			setOwnerAuthContext(r, ownerAuthContext{WorkspaceID: "local", PrincipalID: actor, Role: role})
			if !agentRouteAllowed(r) {
				t.Fatal("request lookup denied")
			}
			_, err := manager.getAccessRequest(r.Context(), "local", "job")
			r.Method = "POST"
			r.URL.Path += "/wait"
			if !agentRouteAllowed(r) {
				t.Fatal("wait denied")
			}
			_, _, waitErr := manager.waitForAccessRequest(r.Context(), "local", "job", 0)
			var want error
			if actor == "other" {
				want = sql.ErrNoRows
			}
			if err != want || waitErr != want {
				t.Fatalf("%s %s got %v and %v, want %v", role, actor, err, waitErr, want)
			}
		}
	}
	for _, path := range []string{"job/approve", "job/deny", "job/extra/wait", "/wait"} {
		if agentRouteAllowed(httptest.NewRequest("POST", "/api/v1/access-requests/"+path, nil)) {
			t.Fatalf("allowed %s", path)
		}
	}
}
