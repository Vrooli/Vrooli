package main

import (
	"context"
	"testing"
)

// Observe teardown from the same side of the boundary as a trusted executor.
type revocationObserver struct {
	recordingBrowserExecutor
	manager *PasswordManager
	t       *testing.T
}

func (o *revocationObserver) Close(_ context.Context, session browserSession) error {
	o.closed++
	p := o.manager
	if p.credentialUseMu.TryLock() {
		p.credentialUseMu.Unlock()
		o.t.Error("another operation could interleave with executor cleanup")
	}
	if !p.mu.TryRLock() {
		o.t.Fatal("manager state lock held during executor callback")
	}
	defer p.mu.RUnlock()
	current := p.browsers[session.ID]
	if current.Status == "active" || len(current.Filled) != 0 {
		o.t.Error("browser must be invalidated before executor cleanup")
	}
	return nil
}

func TestCredentialUseRevokesOnlyMatchingHandles(t *testing.T) {
	manager, _, _ := credentialUseFixture(t)
	observer := &revocationObserver{manager: manager, t: t}
	manager.SetTrustedBrowserExecutor(observer)
	for _, id := range []string{"child", "neighbor", "other"} {
		workspace := "workspace-a"
		if id == "other" {
			workspace = "workspace-b"
		}
		browser := browserSession{ID: id, Workspace: workspace, GrantID: id, RunID: "run", VaultID: "v", Status: "active", Filled: []string{"username"}}
		if id != "neighbor" {
			browser.GrantChain = []string{"parent", id}
		}
		manager.browsers[id] = browser
		manager.sshSigners[id] = sshSignerSession{ID: id, Workspace: workspace, GrantID: id, RunID: "run", VaultID: "v", Status: "active"}
		manager.brokers[id] = brokerSession{ID: id, Workspace: workspace, GrantID: id, RunID: "run", Status: "active"}
	}
	assertState := func(id, browser, signer, broker string, closed int) {
		t.Helper()
		got := [3]string{manager.browsers[id].Status, manager.sshSigners[id].Status, manager.brokers[id].Status}
		if want := [3]string{browser, signer, broker}; got != want || observer.closed != closed {
			t.Fatalf("%s browser, signer, broker statuses = %v with %d closes, want %v with %d closes", id, got, observer.closed, want, closed)
		}
	}
	ctx := context.Background()
	manager.terminateCredentialUseForRun(ctx, "workspace-a", "  ", "ignored")
	assertState("child", "active", "active", "active", 0)
	manager.terminateCredentialUse(ctx, "workspace-a", "parent", "", "retired")
	assertState("child", "retired", "active", "active", 1)
	assertState("neighbor", "active", "active", "active", 1)
	manager.terminateCredentialUse(ctx, "workspace-a", "", "v", "locked")
	assertState("neighbor", "locked", "locked", "active", 2)
	manager.terminateCredentialUseForRun(ctx, "workspace-a", " run ", "run_done")
	assertState("neighbor", "locked", "locked", "run_done", 2)
	assertState("child", "retired", "locked", "run_done", 2)
	assertState("other", "active", "active", "active", 2)
}

func TestBrowserCredentialUseClearsFieldsOnInvalidCode(t *testing.T) {
	fields := map[string]string{"password": "invented", "totp": "!"}
	if result, err := browserLoginFields("user", fields); err == nil || result != nil {
		t.Fatal("invalid code must not release a partial login")
	}
	for _, value := range fields {
		if value != "" {
			t.Fatal("decrypted field retained after an error")
		}
	}
}

func TestCredentialUseMailLookupUnavailable(t *testing.T) {
	var client *mailServiceCodeClient
	for _, c := range []*mailServiceCodeClient{client, {}} {
		result, err := c.WaitForVerificationCode(context.Background(), mailCodeRequest{AccountID: "test"})
		if err == nil || result.Found || result.Code != "" {
			t.Fatal("unconfigured mail lookup must return no code")
		}
	}
}
