//nolint:gofumpt // golangci-lint's bundled formatter disagrees with the pinned formatter.
package main

import (
	"context"
	"testing"
	"time"
)

// The design's "Always" replaces the old "permanent" grant, which lasted a
// hundred years. An always grant has no fixed end but lapses after 30 quiet
// days, so each protected use rolls the window forward.

// [REQ:SEC-ALWAYS-001]
func TestAlwaysGrantGetsAQuietWindow(t *testing.T) {
	manager := newPasswordManager(nil)
	ctx := context.Background()
	item := seedAskingItem(t, manager)

	grant, err := manager.createGrant(ctx, "local", "owner-a", createGrantInput{
		VaultID: "personal", ItemID: item.ID, PrincipalType: "agent", PrincipalID: "agent-echo",
		Members: []string{"agent-echo"}, Operations: []string{"use"}, Rolling: true,
	})
	if err != nil {
		t.Fatalf("always grant: %v", err)
	}
	if !grant.Rolling {
		t.Fatal("the grant was not marked as always")
	}
	life := time.Until(grant.ExpiresAt)
	if life < 29*24*time.Hour || life > 31*24*time.Hour {
		t.Fatalf("always grant life = %v, want about 30 days", life)
	}
	if life > 365*24*time.Hour {
		t.Fatal("an always grant must not last a hundred years")
	}
}

// [REQ:SEC-ALWAYS-001]
func TestRetiredPermanentMeansAlways(t *testing.T) {
	manager := newPasswordManager(nil)
	ctx := context.Background()
	item := seedAskingItem(t, manager)

	// The retired "permanent" flag is still accepted so an old caller cannot
	// silently create a grant that outlives its owner for a century; it now
	// means the same as "always".
	grant, err := manager.createGrant(ctx, "local", "owner-a", createGrantInput{
		VaultID: "personal", ItemID: item.ID, PrincipalType: "agent", PrincipalID: "agent-echo",
		Members: []string{"agent-echo"}, Operations: []string{"use"}, Permanent: true,
	})
	if err != nil {
		t.Fatalf("permanent grant: %v", err)
	}
	if !grant.Rolling || time.Until(grant.ExpiresAt) > 31*24*time.Hour {
		t.Fatalf("permanent grant = %+v, want a rolling window of about 30 days", grant)
	}
}

// [REQ:SEC-ALWAYS-001]
func TestAlwaysGrantRollsForwardOnUse(t *testing.T) {
	manager := newPasswordManager(nil)
	ctx := context.Background()
	item := seedAskingItem(t, manager)
	grant, err := manager.createGrant(ctx, "local", "owner-a", createGrantInput{
		VaultID: "personal", ItemID: item.ID, PrincipalType: "agent", PrincipalID: "agent-echo",
		Members: []string{"agent-echo"}, Operations: []string{"use"}, Rolling: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Push the window almost to its end, then use it: the quiet clock resets.
	manager.mu.Lock()
	near := manager.grants[grant.ID]
	near.ExpiresAt = time.Now().UTC().Add(time.Hour)
	manager.grants[grant.ID] = near
	manager.mu.Unlock()

	if err := manager.consumeGrantUse(ctx, "local", grant.ID); err != nil {
		t.Fatalf("consume use: %v", err)
	}
	after, err := manager.getGrant(ctx, "local", grant.ID)
	if err != nil {
		t.Fatal(err)
	}
	if time.Until(after.ExpiresAt) < 29*24*time.Hour {
		t.Fatalf("always grant did not roll forward: %v left", time.Until(after.ExpiresAt))
	}
}

// [REQ:SEC-ALWAYS-001]
func TestAlwaysGrantLapsesAfterAQuietWindow(t *testing.T) {
	// A grant that has gone 30 days without a use is no longer available.
	quiet := grantRecord{
		ID: "g", WorkspaceID: "local", PrincipalType: "agent", PrincipalID: "agent-echo",
		Members: []string{"agent-echo"}, Operations: []string{"use"}, Rolling: true,
		Status: "active", ExpiresAt: time.Now().UTC().Add(-time.Minute),
	}
	if grantAllows(quiet, "agent-echo", "item", "use", time.Now().UTC()) {
		t.Fatal("a quiet always grant is still available")
	}
}

// [REQ:SEC-ALWAYS-001]
func TestAlwaysAskCreatesRollingGrantOnApproval(t *testing.T) {
	manager := newPasswordManager(nil)
	ctx := context.Background()
	item := seedAskingItem(t, manager)
	request, err := manager.createAccessRequest(ctx, "local", "agent-echo", createAccessRequestInput{
		ItemID: item.ID, Operation: "use", Reason: "the nightly job", Rolling: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !request.Rolling {
		t.Fatal("the ask did not carry the always choice")
	}
	decided, err := manager.decideAccessRequest(ctx, "local", "owner-a", request.ID, request.RequestDigest, "approved", "ok")
	if err != nil {
		t.Fatal(err)
	}
	grant, err := manager.getGrant(ctx, "local", decided.GrantID)
	if err != nil {
		t.Fatal(err)
	}
	if !grant.Rolling || time.Until(grant.ExpiresAt) > 31*24*time.Hour {
		t.Fatalf("approved always ask = %+v, want a rolling window of about 30 days", grant)
	}
}
