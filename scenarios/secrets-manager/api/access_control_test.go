//nolint:gofumpt // golangci-lint's bundled formatter disagrees with the pinned formatter.
package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

// seedEveryoneOut builds one active grant, one broker session, one browser
// session, one SSH signer, and one pending ask for the local workspace.
func seedEveryoneOut(t *testing.T, manager *PasswordManager) (grantRecord, accessRequest) {
	t.Helper()
	ctx := context.Background()
	item := seedAskingItem(t, manager)
	grant, err := manager.createGrant(ctx, "local", "owner-a", createGrantInput{
		VaultID: "personal", ItemID: item.ID, PrincipalType: "agent", PrincipalID: "agent-echo",
		Members: []string{"agent-echo"}, Operations: []string{"use"},
		Target: "https://93.184.216.34", ExpiresAt: time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("grant: %v", err)
	}
	if _, _, err := manager.createBrokerSession(ctx, "local", "agent-echo", brokerSessionInput{
		GrantID: grant.ID, ItemID: item.ID, TargetOrigin: "https://93.184.216.34", DurationSec: 60,
	}); err != nil {
		t.Fatalf("broker session: %v", err)
	}
	request, err := manager.createAccessRequest(ctx, "local", "agent-echo", createAccessRequestInput{ItemID: item.ID, Operation: "use", Reason: "finish the job"})
	if err != nil {
		t.Fatalf("access request: %v", err)
	}
	manager.mu.Lock()
	manager.browsers["browser-1"] = browserSession{ID: "browser-1", Workspace: "local", Actor: "agent-echo", GrantID: grant.ID, Status: "active", Expires: time.Now().Add(time.Hour)}
	manager.sshSigners["ssh-1"] = sshSignerSession{ID: "ssh-1", Workspace: "local", Actor: "agent-echo", GrantID: grant.ID, Status: "active", Expires: time.Now().Add(time.Hour)}
	manager.mu.Unlock()
	return grant, request
}

// [REQ:SEC-ACCESS-001]
func TestEveryoneOutEndsGrantsAndSessions(t *testing.T) {
	manager := newPasswordManager(nil)
	ctx := context.Background()
	grant, _ := seedEveryoneOut(t, manager)

	report, err := manager.exitEveryone(ctx, "local")
	if err != nil {
		t.Fatalf("exitEveryone: %v", err)
	}
	if report.RevokedGrants != 1 {
		t.Fatalf("revoked grants = %d, want 1", report.RevokedGrants)
	}
	if report.ClosedSessions < 3 {
		t.Fatalf("closed sessions = %d, want broker + browser + ssh", report.ClosedSessions)
	}

	after, err := manager.getGrant(ctx, "local", grant.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != "revoked" {
		t.Fatalf("grant status = %q, want revoked", after.Status)
	}
	manager.mu.RLock()
	defer manager.mu.RUnlock()
	for _, session := range manager.brokers {
		if session.Status == "active" {
			t.Fatal("a broker session survived Everyone out")
		}
	}
	for _, session := range manager.browsers {
		if session.Status == "active" {
			t.Fatal("a browser session survived Everyone out")
		}
	}
	for _, session := range manager.sshSigners {
		if session.Status == "active" {
			t.Fatal("an SSH signer survived Everyone out")
		}
	}
}

// [REQ:SEC-ACCESS-001]
func TestEveryoneOutLeavesAsksAndIsIdempotent(t *testing.T) {
	manager := newPasswordManager(nil)
	ctx := context.Background()
	_, request := seedEveryoneOut(t, manager)

	if _, err := manager.exitEveryone(ctx, "local"); err != nil {
		t.Fatal(err)
	}
	// Ending access does not erase the record of who asked.
	still, err := manager.getAccessRequest(ctx, "local", request.ID)
	if err != nil || still.Status != "pending" {
		t.Fatalf("ask after Everyone out = %+v, err = %v, want pending", still, err)
	}
	// A second press changes nothing and must not error.
	second, err := manager.exitEveryone(ctx, "local")
	if err != nil {
		t.Fatalf("second Everyone out: %v", err)
	}
	if second.RevokedGrants != 0 || second.ClosedSessions != 0 {
		t.Fatalf("second Everyone out = %+v, want nothing left to end", second)
	}
}

// [REQ:SEC-ACCESS-002]
func TestAccessSummaryCountsWithoutNames(t *testing.T) {
	manager := newPasswordManager(nil)
	ctx := context.Background()
	grant, _ := seedEveryoneOut(t, manager)

	summary, err := manager.summarizeAccess(ctx, "local")
	if err != nil {
		t.Fatal(err)
	}
	if summary.PendingAsks != 1 || summary.ActiveGrants != 1 || summary.OpenSessions != 3 {
		t.Fatalf("summary = %+v, want 1 ask, 1 grant, 3 sessions", summary)
	}
	encoded, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"agent-echo", grant.ID, "93.184.216.34", "GitHub"} {
		if strings.Contains(string(encoded), leak) {
			t.Fatalf("summary leaked %q: %s", leak, encoded)
		}
	}
	var fields map[string]any
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatal(err)
	}
	if len(fields) != 4 || fields["inside_agents"] != float64(1) {
		t.Fatalf("summary has %d fields, want three session handles for one agent and only the four counts: %v", len(fields), fields)
	}
}

// [REQ:SEC-ACCESS-001]
func TestEveryoneOutWorksWhileLocked(t *testing.T) {
	router := newAPIServer(nil, NewLogger("test")).routes()
	// The memory vault belongs to the local workspace, so every request names it.
	local := map[string]string{"X-Workspace-ID": "local", "X-Actor-ID": "owner-a"}

	grantResponse := vaultRequestWithHeaders(t, router, http.MethodPost, "/api/v1/grants", map[string]any{
		"vault_id": "vault-a", "item_id": "item-a", "principal_type": "agent",
		"principal_id": "agent-a", "selector_mode": "current_snapshot", "operations": []string{"use"},
	}, local)
	if grantResponse.Code != http.StatusCreated {
		t.Fatalf("grant status = %d: %s", grantResponse.Code, grantResponse.Body.String())
	}
	// Lock the vault first: shutting a door must not need a key.
	if lock := vaultRequestWithHeaders(t, router, http.MethodPost, "/api/v1/vaults/personal/lock", nil, local); lock.Code != http.StatusOK {
		t.Fatalf("lock status = %d: %s", lock.Code, lock.Body.String())
	}

	exit := vaultRequestWithHeaders(t, router, http.MethodPost, "/api/v1/access/exit-all", nil, local)
	if exit.Code != http.StatusOK {
		t.Fatalf("exit-all while locked status = %d: %s", exit.Code, exit.Body.String())
	}
	var report accessExitReport
	if err := json.Unmarshal(exit.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.RevokedGrants < 1 {
		t.Fatalf("exit-all report = %+v, want at least one revoked grant", report)
	}

	summary := vaultRequestWithHeaders(t, router, http.MethodGet, "/api/v1/access/summary", nil, local)
	if summary.Code != http.StatusOK {
		t.Fatalf("summary status = %d: %s", summary.Code, summary.Body.String())
	}
	var fields map[string]any
	if err := json.Unmarshal(summary.Body.Bytes(), &fields); err != nil {
		t.Fatal(err)
	}
	if len(fields) != 4 || fields["inside_agents"] != float64(0) {
		t.Fatalf("summary fields = %v, want only counts and no agents inside after revocation", fields)
	}
}
