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

// The dial on every login: Every agent (the default), Some agents, Only you
// (opt-in protection).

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
func TestLoginsStartAgentPermissive(t *testing.T) {
	manager := newPasswordManager(nil)
	// The default posture is agent-permissive: any agent may use a new login.
	if item := newLogin(t, manager, "Bank", createItemInput{}); item.Who != itemWhoEveryAgent {
		t.Fatalf("new login who = %q, want %q", item.Who, itemWhoEveryAgent)
	}
	// Protection is an opt-in exception chosen at creation.
	protected, err := manager.createItem(context.Background(), "local", "personal", "owner-a", "", createItemInput{
		Type: "login", Name: "Protected", Who: itemWhoOnlyMe, Fields: map[string]string{"password": "x"},
	})
	if err != nil || protected.Who != itemWhoOnlyMe {
		t.Fatalf("protected login who = %q, %v, want %q", protected.Who, err, itemWhoOnlyMe)
	}
}

// [REQ:SEC-WHO-001]
func TestAgentCannotAskForAProtectedLogin(t *testing.T) {
	manager := newPasswordManager(nil)
	ctx := context.Background()
	item := newLogin(t, manager, "Mail", createItemInput{Who: itemWhoOnlyMe})

	// A protected (Only you) login is refused the same way a missing login is.
	if _, err := manager.createAccessRequest(ctx, "local", "agent-echo", createAccessRequestInput{ItemID: item.ID, Operation: "use"}); !errors.Is(err, errAccessDenied) {
		t.Fatalf("ask for a protected login error = %v, want access denied", err)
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
	item := newLogin(t, manager, "Mail", createItemInput{Who: itemWhoOnlyMe})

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

// [REQ:SEC-WHO-001]
// The topology: the default is agent-permissive, protection is opt-in, and the
// records that can never be shared with agents still start protected.
func TestDefaultItemWhoTopology(t *testing.T) {
	cases := []struct {
		itemType   string
		actsForYou bool
		want       string
	}{
		{"login", false, itemWhoEveryAgent},
		{"api_credential", false, itemWhoEveryAgent},
		{"secure_note", false, itemWhoEveryAgent},
		{"login", true, itemWhoOnlyMe},
		{"card", true, itemWhoOnlyMe},
		{"bank", true, itemWhoOnlyMe},
		{"main_email", false, itemWhoOnlyMe},
		{"passkey", false, itemWhoOnlyMe},
	}
	for _, c := range cases {
		if got := defaultItemWho(c.itemType, c.actsForYou); got != c.want {
			t.Errorf("defaultItemWho(%q, %v) = %q, want %q", c.itemType, c.actsForYou, got, c.want)
		}
	}
}
