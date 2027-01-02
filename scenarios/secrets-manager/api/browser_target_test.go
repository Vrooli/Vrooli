package main

import (
	"context"
	"errors"
	"testing"
)

func TestBrowserLoginTargetOrigin(t *testing.T) {
	const origin = "https://login.example.test:8443"
	for _, path := range []string{"/login", "/account/sign-in?lang=en#form"} {
		if got, err := browserTargetOrigin(origin + path); err != nil || got != origin {
			t.Fatalf("target %q returned %q, %v", path, got, err)
		}
		if _, err := normalizeCredentialOrigin(origin + path); err == nil {
			t.Fatal("a grant must still specify a bare origin")
		}
	}
	for _, target := range []string{"/login", "//login.example.test:8443/login", "https://login.example.test:8443@elsewhere.test/login", "https://elsewhere.test/login", "http://login.example.test:8443/login", "https://login.example.test/login", "https://login.example.test:8443\\@elsewhere.test/login"} {
		if got, err := browserTargetOrigin(target); err == nil && got == origin {
			t.Fatalf("unexpected origin match for %q", target)
		}
	}
}

func TestBrowserLoginPathHonorsGrant(t *testing.T) {
	manager, item, grant := credentialUseFixture(t)
	manager.SetTrustedBrowserExecutor(&recordingBrowserExecutor{})
	ctx := context.Background()
	input := browserUseInput{
		GrantID: grant.ID, ItemID: item.ID, Origin: grant.Target, Account: item.Username,
		TargetURL: grant.Target + "/login", Selectors: map[string]string{"password": "#password"},
		DocumentID: "fixture", Allowed: []string{"login"},
	}
	session, err := manager.createBrowserSession(ctx, "workspace-a", "agent-a", input)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.browserAction(ctx, "workspace-a", "agent-a", session.ID, browserActionInput{
		Action: "navigate", NavigationURL: grant.Target + "/second-step",
	}); err != nil {
		t.Fatal(err)
	}
	input.TargetURL = "https://other.example.test/login"
	if _, err := manager.createBrowserSession(ctx, "workspace-a", "agent-a", input); !errors.Is(err, errBrowserAuthorizationRequired) {
		t.Fatalf("foreign target error = %v", err)
	}
}

func TestBrowserFillOnlySessionCannotSubmit(t *testing.T) {
	manager, item, grant := credentialUseFixture(t)
	manager.SetTrustedBrowserExecutor(&recordingBrowserExecutor{})
	ctx := context.Background()
	session, err := manager.createBrowserSession(ctx, "workspace-a", "agent-a", browserUseInput{
		GrantID: grant.ID, ItemID: item.ID, Origin: grant.Target, Account: item.Username,
		DocumentID: "fixture", Allowed: []string{"login"}, SubmitSelector: "#submit",
	})
	if err != nil {
		t.Fatal(err)
	}
	act := func(action string) error {
		_, err := manager.browserAction(ctx, "workspace-a", "agent-a", session.ID, browserActionInput{Action: action})
		return err
	}
	if err := act("fill"); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"submit", "confirm"} {
		if err := act(action); !errors.Is(err, errAccessDenied) {
			t.Fatalf("%s error = %v", action, err)
		}
	}
}

func TestBrowserRecordCountRequiresOwnerPath(t *testing.T) {
	for _, operations := range [][]string{{"inject"}, {"count_records:/first", "count_records:/second"}, {"count_records://other.test/path"}, {"count_records:/path?query"}, {"count_records:/a/../b"}, {"count_records:/%2fother"}} {
		if path := recordCountPath(operations); path != "" {
			t.Errorf("unexpected path %q", path)
		}
	}
	manager, item, grant := credentialUseFixture(t)
	manager.SetTrustedBrowserExecutor(&recordingBrowserExecutor{})
	ctx := context.Background()
	session, err := manager.createBrowserSession(ctx, "workspace-a", "agent-a", browserUseInput{
		GrantID: grant.ID, ItemID: item.ID, Origin: grant.Target, Account: item.Username, DocumentID: "fixture", Allowed: []string{"login"},
	})
	if err != nil {
		t.Fatal(err)
	}
	session.Confirmed = true
	manager.browsers[session.ID] = session
	if _, err := manager.browserAction(ctx, "workspace-a", "agent-a", session.ID, browserActionInput{Action: "count-records"}); !errors.Is(err, errAccessDenied) {
		t.Fatalf("unapproved count error = %v", err)
	}
}

func TestBrowserRunLoginRequiresUniqueExactGrant(t *testing.T) {
	manager, item, grant := credentialUseFixture(t)
	ctx := context.Background()
	const run = "124adc3c-dbd8-4dd3-8f6f-32185b6436db"
	actor := "agent-run:" + run
	request := browserUseInput{RunID: run, Origin: grant.Target}
	for i := 0; i <= 2; i++ {
		input := request
		err := manager.resolveRunLogin(ctx, "workspace-a", run, actor, &input)
		if i == 1 {
			if err != nil || input.Account != item.Username || input.ItemID != item.ID {
				t.Fatal("unique grant did not select the bound login")
			}
		} else if !errors.Is(err, errAccessDenied) {
			t.Fatalf("expected denial with %d grants", i)
		}
		if i == 2 {
			break
		}
		_, err = manager.createGrant(ctx, "workspace-a", "owner-a", createGrantInput{VaultID: grant.VaultID, ItemID: item.ID, PrincipalType: "agent", PrincipalID: actor, Operations: []string{"inject"}, Target: grant.Target})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestCredentialTargetsUseCanonicalHostAndPort(t *testing.T) {
	for address, expected := range map[string]string{
		"https://EXAMPLE.test:443/sign-in": "https://example.test",
		"http://example.test:80/":          "http://example.test",
		"https://example.test:8443":        "https://example.test:8443",
		"ssh://EXAMPLE.test":               "example.test:22",
		"ssh://[::1]:2222":                 "[::1]:2222",
	} {
		if got, err := credentialTarget(address); err != nil || got != expected {
			t.Errorf("%s resolved to %s (%v)", address, got, err)
		}
	}
	for _, address := range []string{"http://:80", "ssh://host:0", "ssh://host:65536", "ssh://host/dir", "https://user@example.test", "file:///etc"} {
		if _, err := credentialTarget(address); err == nil {
			t.Errorf("accepted %s", address)
		}
	}
}

func TestEditedLoginInvalidatesBrowserSessionAndPreviousOrigin(t *testing.T) {
	p, item, grant := credentialUseFixture(t)
	ctx := context.Background()
	executor := &recordingBrowserExecutor{}
	p.SetTrustedBrowserExecutor(executor)
	input := browserUseInput{GrantID: grant.ID, ItemID: item.ID, Account: item.Username, Origin: grant.Target, DocumentID: "fixture", Allowed: []string{"login"}}
	session, err := p.createBrowserSession(ctx, "workspace-a", "agent-a", input)
	if err != nil {
		t.Fatal(err)
	}
	_, err = p.updateItem(ctx, "workspace-a", item.VaultID, "owner", item.ID, item.Revision, createItemInput{Type: "login", Name: item.Name, Username: item.Username, URI: "https://other.test", Fields: map[string]string{"password": "replacement"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.browserAction(ctx, "workspace-a", "agent-a", session.ID, browserActionInput{Action: "fill"}); !errors.Is(err, errAccessDenied) || len(executor.filled) > 0 {
		t.Fatalf("stale session: %v", err)
	}
	if _, err = p.createBrowserSession(ctx, "workspace-a", "agent-a", input); !errors.Is(err, errAccessDenied) {
		t.Fatalf("mismatched origin: %v", err)
	}
}
