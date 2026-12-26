//nolint:gofumpt // golangci-lint's bundled formatter disagrees with the pinned formatter.
package main

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"secrets-manager-api/internal/testutil/mocks"
)

// The dial on every login: Only you (the default), Some agents, Every agent.

func newLogin(t *testing.T, manager *PasswordManager, name string, input createItemInput) VaultItem {
	t.Helper()
	input.Type, input.Name = "login", name
	if input.Fields == nil {
		input.Fields = map[string]string{"password": "x"}
	}
	item, err := manager.createItem(context.Background(), "local", "personal", "owner-a", "", input)
	if err != nil {
		t.Fatalf("create login %s: %v", name, err)
	}
	return item
}

// [REQ:SEC-WHO-001]
func TestLoginsStartAtOnlyYou(t *testing.T) {
	manager := newPasswordManager(nil)
	if item := newLogin(t, manager, "Bank", createItemInput{}); item.Who != itemWhoOnlyMe {
		t.Fatalf("new login who = %q, want %q", item.Who, itemWhoOnlyMe)
	}
}

// [REQ:SEC-WHO-001]
func TestAgentCannotAskForAnOnlyYouLogin(t *testing.T) {
	manager := newPasswordManager(nil)
	ctx := context.Background()
	item := newLogin(t, manager, "Mail", createItemInput{})

	// Told no such login exists, the same way a missing login is reported.
	if _, err := manager.createAccessRequest(ctx, "local", "agent-echo", createAccessRequestInput{ItemID: item.ID, Operation: "use"}); !errors.Is(err, errAccessDenied) {
		t.Fatalf("ask for an Only-you login error = %v, want access denied", err)
	}
	// Once shared, the same ask is allowed.
	if _, err := manager.setItemWho(ctx, "local", "personal", "owner-a", item.ID, itemWhoSomeAgents); err != nil {
		t.Fatalf("share login: %v", err)
	}
	if _, err := manager.createAccessRequest(ctx, "local", "agent-echo", createAccessRequestInput{ItemID: item.ID, Operation: "use", Reason: "sign in"}); err != nil {
		t.Fatalf("ask for a shared login: %v", err)
	}
}

func TestOpenModeAsksForAnOnlyYouLogin(t *testing.T) {
	store := newPolicyStore(mocks.FakeEnv{PolicySettingsEnvironment: filepath.Join(t.TempDir(), "authorization.json")})
	if _, err := store.SetMode(PolicyModeOpen, false); err != nil {
		t.Fatal(err)
	}
	withPolicyMode(t, store)
	manager := newPasswordManager(nil)
	ctx := context.Background()
	item := newLogin(t, manager, "Mail", createItemInput{})

	// Open mode unlocks everything for any agent, so even an Only-you login can
	// be asked for. This is never the default and is recorded.
	if _, err := manager.createAccessRequest(ctx, "local", "agent-echo", createAccessRequestInput{ItemID: item.ID, Operation: "use"}); err != nil {
		t.Fatalf("open mode ask for an Only-you login: %v", err)
	}
}

// [REQ:SEC-WHO-002]
func TestEveryAgentIsRefusedForALoginThatActsForYou(t *testing.T) {
	manager := newPasswordManager(nil)
	ctx := context.Background()

	// A login that can act for you can never be created at every_agent...
	if _, err := manager.createItem(ctx, "local", "personal", "owner-a", "", createItemInput{
		Type: "login", Name: "Bank", Who: itemWhoEveryAgent, ActsForYou: true, Fields: map[string]string{"password": "x"},
	}); err == nil {
		t.Fatal("creating an every-agent login that acts for you must be refused")
	}
	// ...nor be turned to every_agent later.
	item := newLogin(t, manager, "Bank", createItemInput{ActsForYou: true})
	if _, err := manager.setItemWho(ctx, "local", "personal", "owner-a", item.ID, itemWhoEveryAgent); err == nil {
		t.Fatal("turning the dial to every agent on a login that acts for you must be refused")
	}
	// Sharing with some agents is still allowed.
	if _, err := manager.setItemWho(ctx, "local", "personal", "owner-a", item.ID, itemWhoSomeAgents); err != nil {
		t.Fatalf("sharing an acts-for-you login with some agents: %v", err)
	}
}

// [REQ:SEC-WHO-001]
func TestSettingOnlyYouEndsAgentGrants(t *testing.T) {
	manager := newPasswordManager(nil)
	ctx := context.Background()
	item := seedAskingItem(t, manager)
	grant, err := manager.createGrant(ctx, "local", "owner-a", createGrantInput{
		VaultID: "personal", ItemID: item.ID, PrincipalType: "agent", PrincipalID: "agent-echo",
		Members: []string{"agent-echo"}, Operations: []string{"use"}, ExpiresAt: time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.setItemWho(ctx, "local", "personal", "owner-a", item.ID, itemWhoOnlyMe); err != nil {
		t.Fatal(err)
	}
	after, err := manager.getGrant(ctx, "local", grant.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != "revoked" {
		t.Fatalf("grant status = %q, want revoked when the login goes back to Only you", after.Status)
	}
}

func TestSetItemWhoRejectsAMisspelling(t *testing.T) {
	manager := newPasswordManager(nil)
	item := newLogin(t, manager, "Mail", createItemInput{})
	if _, err := manager.setItemWho(context.Background(), "local", "personal", "owner-a", item.ID, "everyone"); err == nil {
		t.Fatal("a misspelled dial must be refused, not silently treated as Only you")
	}
}
