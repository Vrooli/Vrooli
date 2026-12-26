package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/protectedbrowser"
)

// The fixture keeps the site's accepted value separately from the vault.
// A fresh document starts signed out, even after a successful change.
type inventedAccountSite struct {
	recordingBrowserExecutor
	accepted, code, failLoginFor string
	matched                      bool
	opened, changes              int
}

func (s *inventedAccountSite) Prepare(_ context.Context, session browserSession, input browserUseInput) (string, error) {
	s.opened++
	s.matched = false
	if session.Origin != "https://invented.test" || !strings.HasPrefix(input.TargetURL, session.Origin+"/") {
		return "", errAccessDenied
	}
	return session.ID, nil
}

func (s *inventedAccountSite) Fill(_ context.Context, _ browserSession, fields map[string]string) ([]string, error) {
	s.filled = map[string]string{}
	var keys []string
	for key, value := range fields {
		s.filled[key] = value
		keys = append(keys, key)
	}
	return keys, nil
}

func (s *inventedAccountSite) Submit(_ context.Context, session browserSession) protectedbrowser.Submission {
	if s.filled["password"] != s.accepted || s.filled["username"] != "invented" || s.filled["totp"] != s.code {
		return protectedbrowser.SubmissionDispatched
	}
	if next := s.filled["new_password"]; next != "" {
		s.changes++
		s.accepted = next
		s.matched = session.SuccessSelector == "#changed"
	} else {
		s.matched = s.accepted != s.failLoginFor && (session.SuccessSelector == "#signed-in" || session.SuccessSelector == "#account-closed" || session.SuccessSelector == "#two-step-enabled")
	}
	return protectedbrowser.SubmissionDispatched
}

func (s *inventedAccountSite) Confirm(context.Context, browserSession) protectedbrowser.Confirmation {
	if s.matched {
		return protectedbrowser.ConfirmationMatched
	}
	return protectedbrowser.ConfirmationAbsent
}

// [REQ:SEC-MAINT-001]
func TestStagedRotationResumesAndRollsBackUsingIndependentSignIns(t *testing.T) {
	const origin = "https://invented.test"
	const old = "invented-old"
	const next = "invented-new"
	ctx := context.Background()
	db := openWorkspaceSecurityDB(t)
	p := newPasswordManager(db)
	t.Setenv("SECRETS_MANAGER_ROTATION_FIXTURE_ORIGIN", origin)
	t.Setenv("SECRETS_MANAGER_ROTATION_FIXTURE_CODE", "required")
	site := &inventedAccountSite{accepted: old, code: "103456"}
	p.SetTrustedBrowserExecutor(site)
	if err := p.lock(ctx, "local", "personal", false); err != nil {
		t.Fatal(err)
	}
	input := createItemInput{Type: "login", Who: itemWhoSomeAgents, Name: "Invented", Username: "invented", URI: origin, Fields: map[string]string{"password": old, "notes": "keep"}}
	item, err := p.createItem(ctx, "local", "personal", "owner", "", input)
	if err != nil {
		t.Fatal(err)
	}
	call := func(action, code, password string, rev int) rotationReceipt {
		t.Helper()
		r, err := p.rotate(ctx, "local", "owner", "personal", item.ID, rotationInput{Action: action, Revision: rev, Code: code, Password: password}, nil)
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		return r
	}
	assertValue := func(expected string) {
		t.Helper()
		rows, err := p.exportItems(ctx, "local", "personal", []string{item.ID}, true)
		if err != nil || len(rows) != 1 || rows[0].Fields["password"] != expected || rows[0].Fields["notes"] != "keep" {
			t.Fatal("current password or unrelated fields changed")
		}
	}
	stage := call("stage", "", next, 1)
	if stage.Status != "staged" || stage.ID == "" || site.opened != 0 {
		t.Fatal("site reached before stage")
	}
	if _, err := p.updateItem(ctx, "local", "personal", "owner", item.ID, 1, input); !errors.Is(err, errItemConflict) {
		t.Fatalf("concurrent edit: %v", err)
	}
	assertValue(old)
	var payload string
	if err := db.QueryRowContext(ctx, `SELECT encrypted_candidate FROM pm_password_rotations WHERE item_id=$1`, item.ID).Scan(&payload); err != nil || strings.Contains(payload, next) {
		t.Fatal("missing encrypted candidate")
	}
	p = newPasswordManager(db)
	p.SetTrustedBrowserExecutor(site)
	if got := call("verify", "", "", 1); got.ID != stage.ID || got.Status != "needs_code" || site.opened != 0 {
		t.Fatal("did not pause for owner code")
	}
	site.failLoginFor = next
	if got := call("verify", site.code, "", 1); got.Status != "unconfirmed" || site.accepted != next || site.opened != 2 {
		t.Fatal("change was not independently checked")
	}
	assertValue(old)
	if got := call("verify", site.code, "", 1); got.Status != "unconfirmed" || site.changes != 1 {
		t.Fatal("replayed a change")
	}
	if got := call("cancel", site.code, "", 1); got.Status != "rolled_back" || site.accepted != old {
		t.Fatal("failed site rollback")
	}
	assertValue(old)
	site.failLoginFor = ""
	call("stage", "", next, 1)
	if got := call("verify", site.code, "", 1); got.Status != "verified" || got.Revision != 2 || site.accepted != next || site.opened != site.closed {
		t.Fatalf("commit failed: %+v", got)
	}
	assertValue(next)
	history, err := p.listHistory(ctx, "local", "personal", item.ID)
	if err != nil || len(history) != 1 {
		t.Fatal("wrong history after commit")
	}
	audit, err := p.listAudit(ctx, "local")
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(audit)
	if strings.Contains(string(encoded), next) || strings.Contains(string(encoded), site.code) || !strings.Contains(string(encoded), stage.ID) || !strings.Contains(string(encoded), "rolled_back") {
		t.Fatal("missing or unsafe receipt")
	}
}

// [REQ:SEC-MAINT-001]
func TestRotationAgentNeedsExactGrantAndCannotSupplyPassword(t *testing.T) {
	const origin = "https://invented.test"
	ctx := context.Background()
	p := newPasswordManager(openWorkspaceSecurityDB(t))
	t.Setenv("SECRETS_MANAGER_ROTATION_FIXTURE_ORIGIN", origin)
	t.Setenv("SECRETS_MANAGER_ROTATION_FIXTURE_CODE", "")
	site := &inventedAccountSite{accepted: "fixture-password"}
	p.SetTrustedBrowserExecutor(site)
	if err := p.lock(ctx, "local", "personal", false); err != nil {
		t.Fatal(err)
	}
	item, err := p.createItem(ctx, "local", "personal", "owner", "", createItemInput{Type: "login", Who: itemWhoSomeAgents, Name: "Invented", Username: "invented", URI: origin, Fields: map[string]string{"password": site.accepted}})
	if err != nil {
		t.Fatal(err)
	}
	input := createGrantInput{VaultID: item.VaultID, PrincipalID: "agent", PrincipalType: "agent", ItemID: item.ID, Operations: []string{"rotate_password"}, Target: origin, Rolling: true, ExpiresAt: time.Now().Add(time.Hour)}
	if _, err := p.createGrant(ctx, "local", "owner", input); err == nil {
		t.Fatal("accepted standing rotation")
	}
	input.Rolling = false
	input.OneUse = true
	grant, err := p.createGrant(ctx, "local", "owner", input)
	if err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	h := passwordManagerHandlers{manager: p}
	h.RegisterRoutes(router)
	invoke := func(actor, suffix string) int {
		req := httptest.NewRequest(http.MethodPost, "/credential-use/account-chore", strings.NewReader(`{"operation":"rotate_password","grant_id":"`+grant.ID+`"`+suffix+`}`))
		setOwnerAuthContext(req, ownerAuthContext{WorkspaceID: "local", PrincipalID: actor, Role: "agent"})
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if strings.Contains(res.Body.String(), site.accepted) {
			t.Fatal("credential in response")
		}
		return res.Code
	}
	if invoke("other", "") != 403 || invoke("agent", `,"password":"chosen"`) == 200 || site.opened != 0 {
		t.Fatal("invalid access")
	}
	if status := invoke("agent", ""); status != 200 || site.changes != 1 {
		t.Fatalf("authorized rotation: %d", status)
	}
	if invoke("agent", "") != 403 || site.changes != 1 {
		t.Fatal("replayed one-use grant")
	}
}

// [REQ:SEC-MAINT-001]
func TestAccountChoresRequireSeparatePermissionsAndConfirmBeforeArchiving(t *testing.T) {
	const origin = "https://invented.test"
	const seed = "JBSWY3DPEHPK3PXP"
	ctx := context.Background()
	p := newPasswordManager(openWorkspaceSecurityDB(t))
	t.Setenv("SECRETS_MANAGER_ROTATION_FIXTURE_ORIGIN", origin)
	site := &inventedAccountSite{accepted: "fixture-password"}
	p.SetTrustedBrowserExecutor(site)
	if err := p.lock(ctx, "local", "personal", false); err != nil {
		t.Fatal(err)
	}
	item, err := p.createItem(ctx, "local", "personal", "owner", "", createItemInput{Type: "login", Who: itemWhoSomeAgents, Name: "Invented", Username: "invented", URI: origin, Fields: map[string]string{"password": site.accepted, "totp": seed}})
	if err != nil {
		t.Fatal(err)
	}
	grant := func(operation string) grantRecord {
		t.Helper()
		granted, err := p.createGrant(ctx, "local", "owner", createGrantInput{VaultID: item.VaultID, PrincipalID: "agent", PrincipalType: "agent", ItemID: item.ID, Operations: []string{operation}, Target: origin, ExpiresAt: time.Now().Add(time.Hour)})
		if err != nil || !granted.OneUse {
			t.Fatalf("missing single-use grant: %v", err)
		}
		return granted
	}
	enable := grant("enable_totp")
	if _, err := p.runAccountChore(ctx, enable, "agent", "close_account"); !errors.Is(err, errAccessDenied) {
		t.Fatal("cross-purpose grant")
	}
	site.code, _ = generateTOTPCode(seed, time.Now(), 30, 6, "SHA1")
	if result, err := p.runAccountChore(ctx, enable, "agent", "enable_totp"); err != nil || result.Status != "verified" || site.opened != 2 {
		t.Fatalf("two-step result=%v err=%v", result, err)
	}
	rejected := grant("close_account")
	site.code = "invalid"
	if result, err := p.runAccountChore(ctx, rejected, "agent", "close_account"); err != nil || result.Status != "unconfirmed" {
		t.Fatalf("unexpected close: %v %v", result, err)
	}
	if meta, err := p.metadata(ctx, "local", "personal", item.ID); err != nil || meta.Trashed {
		t.Fatal("premature archival")
	}
	closeGrant := grant("close_account")
	site.code, _ = generateTOTPCode(seed, time.Now(), 30, 6, "SHA1")
	if result, err := p.runAccountChore(ctx, closeGrant, "agent", "close_account"); err != nil || result.Status != "closed_and_archived" {
		t.Fatalf("close result=%v err=%v", result, err)
	}
	if meta, err := p.metadata(ctx, "local", "personal", item.ID); err != nil || !meta.Trashed || meta.Who != itemWhoOnlyMe {
		t.Fatal("missing owner-only archive")
	}
}

// [REQ:SEC-MAINT-001]
func TestFixtureProfileRejectsProductionAndUnrelatedOrigins(t *testing.T) {
	item := VaultItem{Type: "login", Username: "invented", URI: "https://production.example"}
	t.Setenv("SECRETS_MANAGER_ROTATION_FIXTURE_ORIGIN", item.URI)
	if adapterFor("local", item).Origin != "" {
		t.Fatal("nonfixture domain allowed")
	}
	item.URI = "https://invented.test"
	if adapterFor("local", item).Origin != "" {
		t.Fatal("unconfigured fixture allowed")
	}
}
