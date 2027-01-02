package main

import (
	"errors"
	"testing"
	"time"
)

func TestJobAgentRules(t *testing.T) {
	t.Run("memory", func(t *testing.T) { exerciseAgentRules(t, newPasswordManager(nil)) })
	t.Run("sqlite", func(t *testing.T) { exerciseAgentRules(t, sqliteJobManager(t)) })
}

func exerciseAgentRules(t *testing.T, p *PasswordManager) {
	ctx := t.Context()
	const ws = "local"
	a, b := seedAskingItem(t, p), seedAskingItem(t, p)
	actor := newPlanetPrincipal(ws, "fixture", "jobs")
	if err := p.ensurePlanet(ctx, ws, actor, "fixture", "jobs"); err != nil {
		t.Fatal(err)
	}
	rule := func(mode string) {
		t.Helper()
		if _, err := p.changeRule(ctx, ws, agentRule{Agent: actor, Item: a.ID, Mode: mode}); err != nil {
			t.Fatal(err)
		}
	}
	ask := func(status string, in createAccessRequestInput) accessRequest {
		t.Helper()
		r, err := p.createAccessRequest(ctx, ws, actor, in)
		if err != nil || r.Status != status {
			t.Fatalf("want %s got %s %v", status, r.Status, err)
		}
		return r
	}
	single := createAccessRequestInput{ItemID: a.ID, Operation: "inject"}
	rule("always")
	// Another API instance may update the policy after approval preparation.
	if !p.memory {
		rule("ask_first")
		stale := ask("pending", single)
		other := newPasswordManager(p.db)
		if _, err := other.changeRule(ctx, ws, agentRule{Agent: actor, Item: a.ID, Mode: "never"}); err != nil {
			t.Fatal(err)
		}
		stale.Status, stale.DecidedBy = "approved", "owner"
		if err := p.commitJob(ctx, &stale, false, nil); !errors.Is(err, errAccessDenied) {
			t.Fatalf("stale decision committed: %v", err)
		}
		rule("always")
	}
	auto := ask("approved", single)
	g, err := p.getGrant(ctx, ws, auto.GrantIDs[0])
	if err != nil || !p.grantAllows(ctx, g, actor, a.ID, "inject", time.Now()) {
		t.Fatalf("automatic grant %v", err)
	}
	if err := p.consumeGrantUse(ctx, ws, g.ID); err != nil {
		t.Fatal(err)
	}
	rules, err := p.rulesFor(ctx, ws, actor, a.ID)
	if err != nil || len(rules) != 1 || rules[0].Expires == nil || time.Until(*rules[0].Expires) < 29*24*time.Hour {
		t.Fatalf("quiet window %+v %v", rules, err)
	}
	ask("pending", createAccessRequestInput{ItemID: a.ID, Operation: "inject", SensitiveAction: "send"})
	both := ask("pending", createAccessRequestInput{Places: []accessRequestPlace{{ItemID: a.ID, Operation: "inject"}, {ItemID: b.ID, Operation: "use"}}})
	if _, err := p.narrowJob(ctx, ws, both.ID, both.RequestDigest, []int{2}); err == nil {
		t.Fatal("invalid position accepted")
	}
	sub, err := p.narrowJob(ctx, ws, both.ID, both.RequestDigest, []int{0})
	if err != nil || sub.Status != "pending" || !sub.ExpiresAt.Equal(both.ExpiresAt) {
		t.Fatalf("replacement %s deadline %s vs %s err %v", sub.Status, sub.ExpiresAt, both.ExpiresAt, err)
	}
	if _, err := p.decideJob(ctx, ws, "owner", sub.ID, both.RequestDigest, "approved", "", "job"); err == nil {
		t.Fatal("old proof reused")
	}
	if _, err := p.decideJob(ctx, ws, "owner", sub.ID, sub.RequestDigest, "approved", "", "job"); err != nil {
		t.Fatal(err)
	}
	got, timed, err := p.waitForAccessRequest(ctx, ws, both.ID, time.Second)
	if err != nil || timed || got.ID != sub.ID || got.ItemID != a.ID || len(got.GrantIDs) != 1 {
		t.Fatalf("wait %v %v %s", timed, err, got.Status)
	}
	rule("never")
	if p.grantAllows(ctx, g, actor, a.ID, "inject", time.Now()) {
		t.Fatal("never did not override grant")
	}
	ask("denied", single)
	if _, err := p.setItemWho(ctx, ws, a.VaultID, "owner", a.ID, itemWhoEveryAgent); err != nil {
		t.Fatal(err)
	}
	rule("ask_first")
	ask("pending", single)
	rule("inherit")
	ask("approved", single)
	peer := newPlanetPrincipal(ws, "fixture", "peer")
	if err := p.ensurePlanet(ctx, ws, peer, "fixture", "peer"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.stopCrew(ctx, ws, []string{actor, "unregistered"}); err == nil {
		t.Fatal("invalid crew accepted")
	}
	ask("approved", single)
	if _, err := p.stopCrew(ctx, ws, []string{peer, actor}); err != nil {
		t.Fatal(err)
	}
	if a, err := p.getPlanet(ctx, ws, peer); err != nil || a.Status != "stopped" {
		t.Fatalf("crew status %v %v", a, err)
	}
	if _, err := p.createAccessRequest(ctx, ws, actor, single); err == nil {
		t.Fatal("stopped planet admitted")
	}
	if _, err := p.resumePlanet(ctx, ws, actor); err != nil {
		t.Fatal(err)
	}
	rule("always")
	ask("approved", single)
	report, err := p.exitEveryone(ctx, ws)
	if err != nil || report.DisabledRules != 1 || report.RestrictedItems != 1 {
		t.Fatalf("exit %+v %v", report, err)
	}
	ask("pending", single)
	key, err := p.createItem(ctx, ws, "personal", "owner", "", createItemInput{Type: "api_credential", Name: "Fixture", URI: "https://fixture.invalid", Who: itemWhoEveryAgent, Fields: map[string]string{"token": "synthetic"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.nativeFields(ctx, ws, key.VaultID, key.ID, key.Revision); err != nil {
		t.Fatalf("unmetered key unexpectedly blocked: %v", err)
	}
	grant, err := p.createGrant(ctx, ws, "owner", createGrantInput{VaultID: key.VaultID, ItemID: key.ID, PrincipalType: "agent", PrincipalID: actor, Operations: []string{"inject"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.keyBudget(ctx, ws, key.ID, &keyLimit{Cost: 1, Limit: 10}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := p.nativeFields(ctx, ws, key.VaultID, key.ID, key.Revision); !errors.Is(err, errAccessDenied) {
		t.Fatalf("metered field returned: %v", err)
	}
	if p.grantAllows(ctx, grant, actor, key.ID, "inject", time.Now()) {
		t.Fatal("old injection grant still usable")
	}
	ask("approved", createAccessRequestInput{ItemID: key.ID, Operation: "use"})
	inject := ask("pending", createAccessRequestInput{ItemID: key.ID, Operation: "inject"})
	if _, err := p.decideJob(ctx, ws, "owner", inject.ID, inject.RequestDigest, "approved", "", "job"); !errors.Is(err, errAccessDenied) {
		t.Fatalf("approved metered injection: %v", err)
	}
}

func TestJobGrantIdentityPreservesCase(t *testing.T) {
	p := newPasswordManager(nil)
	g, err := p.createGrant(t.Context(), "local", "owner", createGrantInput{VaultID: "personal", PrincipalType: "agent", PrincipalID: "Juniper", Operations: []string{"inject"}})
	if err != nil {
		t.Fatal(err)
	}
	if !grantAllows(g, "Juniper", "login", "inject", time.Now()) || grantAllows(g, "juniper", "login", "inject", time.Now()) {
		t.Fatal("actor IDs folded")
	}
}
