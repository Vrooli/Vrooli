//nolint:gofumpt // golangci-lint's bundled formatter disagrees with the pinned formatter.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

// seedAskingItem creates one login in the unlocked memory vault so an ask has a
// real place to name.
func seedAskingItem(t *testing.T, manager *PasswordManager) VaultItem {
	t.Helper()
	// The item is agent-visible: "everything starts at Only you", so a test
	// that exercises asking must first share the login with agents.
	item, err := manager.createItem(context.Background(), "local", "personal", "owner-a", "", createItemInput{
		Type: "login", Name: "GitHub", Username: "alice", URI: "https://github.com/login",
		Who: "some_agents", Fields: map[string]string{"password": "s3cret"},
	})
	if err != nil {
		t.Fatalf("seed item: %v", err)
	}
	return item
}

// [REQ:SEC-AUTH-003]
// [REQ:SEC-AUTH-005]
func TestAskBeforeGrantCreatesGrantOnApproval(t *testing.T) {
	manager := newPasswordManager(nil)
	ctx := context.Background()
	item := seedAskingItem(t, manager)

	// The agent has no grant. Asking must still be possible: this is the whole
	// point of the redesign.
	request, err := manager.createAccessRequest(ctx, "local", "agent-echo", createAccessRequestInput{
		ItemID: item.ID, Operation: "use", Reason: "sign in to push the release branch", DurationSec: 3600,
	})
	if err != nil {
		t.Fatalf("ask without a grant must be allowed: %v", err)
	}
	if request.GrantID != "" {
		t.Fatalf("ask should start with no grant, got %q", request.GrantID)
	}
	if request.Reason != "sign in to push the release branch" {
		t.Fatalf("reason not stored: %q", request.Reason)
	}
	if time.Until(request.ExpiresAt) < time.Hour-time.Minute {
		t.Fatalf("ask deadline = %v, want about an hour by default", request.ExpiresAt)
	}

	// A yes creates the grant.
	decided, err := manager.decideAccessRequest(ctx, "local", "owner-a", request.ID, request.RequestDigest, "approved", "ok")
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if decided.GrantID == "" {
		t.Fatal("approval did not create a grant")
	}
	grant, err := manager.getGrant(ctx, "local", decided.GrantID)
	if err != nil {
		t.Fatalf("read created grant: %v", err)
	}
	if !grantAllows(grant, "agent-echo", item.ID, "use", time.Now().UTC()) {
		t.Fatal("the created grant does not allow exactly what was asked")
	}
	if grantAllows(grant, "agent-echo", item.ID, "reveal", time.Now().UTC()) {
		t.Fatal("the created grant is wider than what was asked")
	}
	if grantAllows(grant, "someone-else", item.ID, "use", time.Now().UTC()) {
		t.Fatal("the created grant admits a different agent")
	}
}

// [REQ:SEC-AUTH-003]
func TestAskStaysInsideANamedGrant(t *testing.T) {
	manager := newPasswordManager(nil)
	ctx := context.Background()
	item := seedAskingItem(t, manager)

	// A named grant that does not cover the item must still refuse the ask.
	grant, err := manager.createGrant(ctx, "local", "owner-a", createGrantInput{
		VaultID: "personal", ItemID: item.ID, PrincipalType: "agent", PrincipalID: "agent-echo",
		Members: []string{"agent-echo"}, Operations: []string{"use"}, ExpiresAt: time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.createAccessRequest(ctx, "local", "agent-echo", createAccessRequestInput{
		GrantID: grant.ID, ItemID: item.ID, Operation: "reveal",
	}); !errors.Is(err, errAccessDenied) {
		t.Fatalf("ask outside a named grant error = %v, want access denied", err)
	}
	if _, err := manager.createAccessRequest(ctx, "local", "agent-echo", createAccessRequestInput{
		GrantID: grant.ID, ItemID: item.ID, Operation: "use",
	}); err != nil {
		t.Fatalf("ask inside a named grant must be allowed: %v", err)
	}
}

// [REQ:SEC-AUTH-003]
func TestAskForUnknownItemIsRefused(t *testing.T) {
	manager := newPasswordManager(nil)
	if _, err := manager.createAccessRequest(context.Background(), "local", "agent-echo", createAccessRequestInput{
		ItemID: "does-not-exist", Operation: "use",
	}); !errors.Is(err, errAccessDenied) {
		t.Fatalf("ask for an unknown item error = %v, want access denied", err)
	}
}

// [REQ:SEC-AUTH-005]
func TestAskReasonIsBounded(t *testing.T) {
	manager := newPasswordManager(nil)
	item := seedAskingItem(t, manager)
	_, err := manager.createAccessRequest(context.Background(), "local", "agent-echo", createAccessRequestInput{
		ItemID: item.ID, Operation: "use", Reason: strings.Repeat("x", maxAccessRequestReason+1),
	})
	if err == nil || !strings.Contains(err.Error(), "reason") {
		t.Fatalf("overlong reason error = %v, want a named bound error", err)
	}
}

// [REQ:SEC-AUTH-004]
func TestApprovalNeedsProofInStrictMode(t *testing.T) {
	store := &PolicyStore{policy: AuthorizationPolicy{mode: PolicyModeStrict}, source: "settings"}
	withPolicyMode(t, store)
	router := newAPIServer(nil, NewLogger("test")).routes()

	grantResponse := vaultRequest(t, router, http.MethodPost, "/api/v1/grants", map[string]any{
		"vault_id": "vault-a", "item_id": "item-a", "principal_type": "agent",
		"principal_id": "agent-a", "selector_mode": "current_snapshot", "operations": []string{"use"},
	})
	if grantResponse.Code != http.StatusCreated {
		t.Fatalf("grant status = %d: %s", grantResponse.Code, grantResponse.Body.String())
	}
	var grant grantRecord
	if err := json.Unmarshal(grantResponse.Body.Bytes(), &grant); err != nil {
		t.Fatal(err)
	}
	pending := vaultRequestWithHeaders(t, router, http.MethodPost, "/api/v1/access-requests", map[string]string{
		"grant_id": grant.ID, "item_id": "item-a", "operation": "use",
	}, map[string]string{"X-Actor-ID": "agent-a"})
	if pending.Code != http.StatusCreated {
		t.Fatalf("request status = %d: %s", pending.Code, pending.Body.String())
	}
	var access accessRequest
	if err := json.Unmarshal(pending.Body.Bytes(), &access); err != nil {
		t.Fatal(err)
	}

	// No proof: the yes must be refused even though the caller is the owner.
	unproven := vaultRequest(t, router, http.MethodPost, "/api/v1/access-requests/"+access.ID+"/approve", map[string]string{
		"request_digest": access.RequestDigest,
	})
	if unproven.Code == http.StatusOK {
		t.Fatalf("approval without proof succeeded: %s", unproven.Body.String())
	}

	// The right proof succeeds.
	proof := vaultRequest(t, router, http.MethodPost, "/api/v1/assurance", map[string]string{"passphrase": fixturePassphrase,
		"operation": approvalAssuranceOperation(access.ID), "request_digest": access.RequestDigest,
	})
	if proof.Code != http.StatusCreated {
		t.Fatalf("assurance status = %d: %s", proof.Code, proof.Body.String())
	}
	var token struct {
		AssuranceToken string `json:"assurance_token"`
	}
	if err := json.Unmarshal(proof.Body.Bytes(), &token); err != nil {
		t.Fatal(err)
	}
	proven := vaultRequest(t, router, http.MethodPost, "/api/v1/access-requests/"+access.ID+"/approve", map[string]string{
		"request_digest": access.RequestDigest, "assurance_token": token.AssuranceToken,
	})
	if proven.Code != http.StatusOK {
		t.Fatalf("proven approval status = %d: %s", proven.Code, proven.Body.String())
	}
}

func TestOpenModeApprovalNeedsNoProof(t *testing.T) {
	store := &PolicyStore{policy: AuthorizationPolicy{mode: PolicyModeOpen}, source: "settings"}
	withPolicyMode(t, store)
	router := newAPIServer(nil, NewLogger("test")).routes()

	grantResponse := vaultRequest(t, router, http.MethodPost, "/api/v1/grants", map[string]any{
		"vault_id": "vault-a", "item_id": "item-a", "principal_type": "agent",
		"principal_id": "agent-a", "selector_mode": "current_snapshot", "operations": []string{"use"},
	})
	if grantResponse.Code != http.StatusCreated {
		t.Fatalf("grant status = %d: %s", grantResponse.Code, grantResponse.Body.String())
	}
	var grant grantRecord
	if err := json.Unmarshal(grantResponse.Body.Bytes(), &grant); err != nil {
		t.Fatal(err)
	}
	pending := vaultRequestWithHeaders(t, router, http.MethodPost, "/api/v1/access-requests", map[string]string{
		"grant_id": grant.ID, "item_id": "item-a", "operation": "use",
	}, map[string]string{"X-Actor-ID": "agent-a"})
	if pending.Code != http.StatusCreated {
		t.Fatalf("request status = %d: %s", pending.Code, pending.Body.String())
	}
	var access accessRequest
	if err := json.Unmarshal(pending.Body.Bytes(), &access); err != nil {
		t.Fatal(err)
	}
	// Open mode also lets the same principal approve their own request.
	approval := vaultRequestWithHeaders(t, router, http.MethodPost, "/api/v1/access-requests/"+access.ID+"/approve", map[string]string{
		"request_digest": access.RequestDigest,
	}, map[string]string{"X-Actor-ID": "agent-a"})
	if approval.Code != http.StatusOK {
		t.Fatalf("open-mode approval status = %d: %s", approval.Code, approval.Body.String())
	}
}
