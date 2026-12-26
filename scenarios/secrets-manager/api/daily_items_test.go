package main

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/gorilla/mux"
)

// [REQ:SEC-CUSTODY-001]
func TestPrivateItemTypesAndPasskeyReferences(t *testing.T) {
	p := newPasswordManager(nil)
	ctx := context.Background()
	for _, kind := range []string{"bank", "main_email", "passkey"} {
		input := createItemInput{Type: kind, Name: kind, URI: "https://example.test", Fields: map[string]string{"credential_id": "test-reference"}}
		item, err := p.createItem(ctx, "local", "personal", "owner", "", input)
		if err != nil || !item.ActsForYou || item.Who != "only_me" {
			t.Fatalf("%s: %v", kind, err)
		}
		if _, err := p.setItemWho(ctx, "local", "personal", "owner", item.ID, "some_agents"); err == nil {
			t.Fatal("shared private record")
		}
		input.Type = "login"
		if _, err := p.updateItem(ctx, "local", "personal", "owner", item.ID, item.Revision, input); err == nil {
			t.Fatal("downgraded protected item")
		}
	}
	for _, fields := range []map[string]string{{"uri": "http://example.test", "credential_id": "id"}, {"uri": "https://example.test"}, {"uri": "https://example.test", "credential_id": "id", "private_key": "invented"}} {
		if err := validateItemInput("passkey", "Device", fields); err == nil {
			t.Fatal("accepted invalid passkey reference")
		}
	}
}

// [REQ:SEC-CUSTODY-001]
func TestLockedVaultMetadataAndExport(t *testing.T) {
	h := newPasswordManagerHandlers(nil)
	router := mux.NewRouter()
	h.RegisterRoutes(router)
	p := h.manager
	item := seedCheckupItem(t, p, "private name", "invented")
	ctx := context.Background()
	handle, token, err := p.exportBundle(ctx, "local", "owner", "personal", exportInput{}, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.lock(ctx, "local", "personal", true); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"", "/" + item.ID, "/" + item.ID + "/history"} {
		res := vaultRequestWithHeaders(t, router, http.MethodGet, "/vaults/personal/items"+suffix, nil, map[string]string{"X-Workspace-ID": "local"})
		if res.Code != http.StatusLocked {
			t.Fatalf("%s returned %d", suffix, res.Code)
		}
	}
	for _, op := range []struct{ method, suffix string }{
		{http.MethodPut, ""}, {http.MethodPut, "/who"}, {http.MethodDelete, ""}, {http.MethodPost, "/restore"}, {http.MethodPost, "/history/1/restore"},
	} {
		res := vaultRequestWithHeaders(t, router, op.method, "/vaults/personal/items/"+item.ID+op.suffix, nil, map[string]string{"X-Workspace-ID": "local"})
		if res.Code != http.StatusLocked {
			t.Errorf("%s %s returned %d", op.method, op.suffix, res.Code)
		}
	}
	if _, err := p.redeemExport(ctx, "local", handle.ID, token); !errors.Is(err, errVaultLocked) {
		t.Fatalf("locked redemption: %v", err)
	}
}

func TestCheckupAndImportIdentifyExactAccounts(t *testing.T) {
	p := newPasswordManager(nil)
	ctx := context.Background()
	add := func(name, user, uri, password string) VaultItem {
		i, err := p.createItem(ctx, "local", "personal", "owner", "", createItemInput{Type: "login", Name: name, Username: user, URI: uri, Fields: map[string]string{"password": password}})
		if err != nil {
			t.Fatal(err)
		}
		return i
	}
	a := add("Office", "me", "https://example.test", "pass")
	b := add("Office copy", "me", "https://EXAMPLE.test/login", " pass")
	add("Office", "Me", "https://example.test", "other")
	add("Office", "me", "https://example.test:9443", "four")
	report, err := p.runCheckup(ctx, "local", "personal")
	if err != nil || len(report.DuplicateAccounts) != 1 || len(report.ReusedPasswords) != 0 || !containsAll(report.DuplicateAccounts[0].ItemIDs, []string{a.ID, b.ID}) {
		t.Fatalf("%+v %v", report, err)
	}
	items, err := p.exportItems(ctx, "local", "personal", []string{a.ID}, false)
	if err != nil {
		t.Fatal(err)
	}
	bundle := portableBundle{Version: 1, Format: "native", VaultID: "personal", Items: items}
	if _, err := p.importNative(ctx, "local", "personal", "owner", bundle, "replace"); err == nil {
		t.Fatal("ambiguous replacement")
	}
	if err := p.setTrashed(ctx, "local", "personal", a.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := p.setTrashed(ctx, "local", "personal", b.ID, true); err != nil {
		t.Fatal(err)
	}
	preview, err := p.previewImport(ctx, "local", "personal", bundle)
	if err != nil || preview["requires_duplicate_policy"] != false {
		t.Fatalf("%v %v", preview, err)
	}
	if _, err := p.importNative(ctx, "local", "personal", "owner", bundle, "replace"); err != nil {
		t.Fatal(err)
	}
	list, err := p.listItems(ctx, "local", "personal", "", false, 1, 100)
	if err != nil || len(list) != 3 {
		t.Fatal("overwrote unrelated account")
	}
}

// [REQ:SEC-AUDIT-001]
func TestPersistedTimelineIntegrityAndPaging(t *testing.T) {
	db := openWorkspaceSecurityDB(t)
	p := newPasswordManager(db)
	ctx := context.Background()
	for n := 0; n < 3; n++ {
		p.recordAudit(ctx, auditEvent{WorkspaceID: "local", ActorID: "owner", Action: "item.update", Outcome: "success", CreatedAt: time.Unix(int64(n+1), 123456789)})
	}
	events, err := p.auditPage(ctx, "local", 2, 2)
	if err != nil || len(events) != 1 || events[0].CreatedAt.Unix() != 1 || auditIntegritySummary(events) != "verified" {
		t.Fatalf("%+v %v", events, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE pm_audit_events SET detail='changed'`); err != nil {
		t.Fatal(err)
	}
	events, err = p.listAudit(ctx, "local")
	if err != nil || auditIntegritySummary(events) != "tampered" {
		t.Fatal("changed timeline appeared intact")
	}
}
