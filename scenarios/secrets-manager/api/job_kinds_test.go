package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/database"
)

// [REQ:SEC-FINISH-001]
// [REQ:SEC-SIGNIN-001]
func TestJobLoginAndHumanSteps(t *testing.T) {
	t.Run("memory", func(t *testing.T) { exerciseJobKinds(t, newPasswordManager(nil)) })
	t.Run("sqlite", func(t *testing.T) { exerciseJobKinds(t, sqliteJobManager(t)) })
}

func TestPostgresJobLoginAndHumanSteps(t *testing.T) {
	t.Setenv("SECRETS_MANAGER_VAULT_KEY", base64.RawStdEncoding.EncodeToString([]byte("01234567890123456789012345678901")))
	ctx := t.Context()
	dsn := isolatedPostgresDSN(t)
	db, err := database.Open(ctx, database.Config{Driver: database.DriverPostgres, DSN: dsn, MaxOpenConns: 3})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for i := 0; i < 2; i++ {
		if err := initializeVaultStorage(ctx, db.Primary(), database.DriverPostgres); err != nil {
			t.Fatal(err)
		}
	}
	manager := newPasswordManager(db)
	if err := manager.lock(ctx, "local", "personal", false); err != nil {
		t.Fatal(err)
	}
	exerciseJobKinds(t, manager)
	exerciseAgentRules(t, manager)
}

func exerciseJobKinds(t *testing.T, p *PasswordManager) {
	t.Helper()
	ctx := context.Background()
	actor := newPlanetPrincipal("local", "fixture", "conversation")
	if err := p.ensurePlanet(ctx, "local", actor, "fixture", "conversation"); err != nil {
		t.Fatal(err)
	}
	ask := func(in createAccessRequestInput) accessRequest {
		t.Helper()
		in.Reason = "invented release"
		req, err := p.createAccessRequest(ctx, "local", actor, in)
		if err != nil {
			t.Fatal(err)
		}
		return req
	}
	answer := func(req accessRequest, login jobLoginInput) accessRequest {
		t.Helper()
		result, err := p.answerJob(ctx, "local", "owner", req.ID, req.RequestDigest, "approved", "", "job", login)
		if err != nil {
			t.Fatal(err)
		}
		if !p.memory {
			p = newPasswordManager(p.db)
		}
		if req.Kind == "hands" {
			if result.Status != "owner_turn" {
				t.Fatalf("missing takeover %s", result.Status)
			}
			got, timed, err := p.waitForAccessRequest(ctx, "local", req.ID, time.Millisecond)
			if err != nil || !timed || got.Status != "owner_turn" {
				t.Fatalf("unexpected premature return %+v %v", got, err)
			}
			result, err = p.giveBack(ctx, "local", "owner", req.ID, req.RequestDigest)
			if err != nil {
				t.Fatal(err)
			}
		}
		got, timedOut, err := p.waitForAccessRequest(ctx, "local", req.ID, time.Second)
		if err != nil || timedOut || got.Status != result.Status || got.Kind != req.Kind || got.Origin != req.Origin || got.Username != req.Username || got.SensitiveAction != req.SensitiveAction || got.RefusedID != req.RefusedID {
			t.Fatalf("wrong receipt %+v %v", got, err)
		}
		return got
	}
	for _, kind := range []string{"new_account", "missing_login"} {
		in := createAccessRequestInput{Kind: kind, Origin: "https://fixture.invalid", Username: kind + "@example.invalid"}
		req := ask(in)
		if len(req.Places) != 0 || req.AlwaysAllowed {
			t.Fatalf("unexpected access before approval %+v", req)
		}
		login := jobLoginInput{VaultID: "personal"}
		if kind == "missing_login" {
			login.LoginPassword = "invented existing password"
		}
		if err := p.lock(ctx, "local", "personal", true); err != nil {
			t.Fatal(err)
		}
		if _, err := p.answerJob(ctx, "local", "owner", req.ID, req.RequestDigest, "approved", "", "job", login); !errors.Is(err, errVaultLocked) {
			t.Fatalf("saved while locked %v", err)
		}
		if err := p.lock(ctx, "local", "personal", false); err != nil {
			t.Fatal(err)
		}
		got := answer(req, login)
		if got.Status != "approved" || len(got.GrantIDs) != 1 || got.ItemID == "" || got.Operation != "inject" {
			t.Fatalf("missing login receipt %+v", got)
		}
		record, err := p.loadItemRecord(ctx, "local", "personal", got.ItemID)
		if err != nil {
			t.Fatal(err)
		}
		fields, err := p.decrypt("personal", got.ItemID, record.Ciphertext)
		if err != nil || fields["username"] != in.Username || fields["uri"] != in.Origin || fields["password"] == "" {
			t.Fatal("login unavailable on resume")
		}
		if kind == "missing_login" && fields["password"] != login.LoginPassword {
			t.Fatal("existing password replaced")
		}
		encoded, _ := json.Marshal(got)
		if strings.Contains(string(encoded), fields["password"]) || strings.Contains(record.Ciphertext, fields["password"]) {
			t.Fatal("plaintext leaked")
		}
		grant, err := p.getGrant(ctx, "local", got.GrantID)
		if err != nil || grant.Target != in.Origin || !p.grantAllows(ctx, grant, actor, got.ItemID, "inject", time.Now()) || p.grantAllows(ctx, grant, actor, got.ItemID, "reveal", time.Now()) {
			t.Fatal("wrong sign-in authority")
		}
		// An agent can only use the just-saved login via the trusted browser.
		// No network is involved. The browser sees the same password that
		// survived the restart, and the handle stops when the worker finishes.
		browser := &recordingBrowserExecutor{}
		p.SetTrustedBrowserExecutor(browser)
		session, err := p.createBrowserSession(ctx, "local", actor, browserUseInput{GrantID: grant.ID, ItemID: got.ItemID, Origin: in.Origin, Account: in.Username, DocumentID: "fixture-signup", Allowed: []string{"login", "submit"}})
		if err != nil {
			t.Fatal(err)
		}
		fill := browserActionInput{Action: "fill", Origin: session.Origin, DocumentID: session.DocumentID}
		if _, err := p.browserAction(ctx, "local", actor, session.ID, fill); err != nil || browser.filled["password"] != fields["password"] {
			t.Fatalf("could not fill saved login: %v", err)
		}
		if _, err := p.finishJob(ctx, "local", actor, req.ID, "checked the form"); err != nil {
			t.Fatal(err)
		}
		if _, err := p.browserAction(ctx, "local", actor, session.ID, fill); err == nil {
			t.Fatal("finished job retained browser access")
		}
		dup := ask(in)
		if _, err := p.answerJob(ctx, "local", "owner", dup.ID, dup.RequestDigest, "approved", "", "job", login); !errors.Is(err, errItemConflict) {
			t.Fatalf("duplicate accepted %v", err)
		}
	}
	item := seedAskingItem(t, p)
	tonight := ask(createAccessRequestInput{Kind: "tonight", DurationSec: 14400, ItemID: item.ID, Operation: "use", SensitiveAction: "send"})
	if tonight.AlwaysAllowed {
		t.Fatal("offered always")
	}
	if _, err := p.decideJob(ctx, "local", "owner", tonight.ID, tonight.RequestDigest, "approved", "", "always"); !errors.Is(err, errAccessDenied) {
		t.Fatalf("permanent sensitive approval %v", err)
	}
	if _, err := p.createAccessRequest(ctx, "local", actor, createAccessRequestInput{Kind: "odd", RefusedID: tonight.ID, Reason: "test"}); !errors.Is(err, errAccessDenied) {
		t.Fatalf("accepted fabricated refusal %v", err)
	}
	if _, err := p.decideJob(ctx, "local", "owner", tonight.ID, tonight.RequestDigest, "denied", "", "job"); err != nil {
		t.Fatal(err)
	}
	for _, in := range []createAccessRequestInput{{Kind: "hands", Origin: "https://example.invalid"}, {Kind: "odd", RefusedID: tonight.ID}, {Kind: "money", Proposal: fixtureProposal()}} {
		got := answer(ask(in), jobLoginInput{})
		if got.Status != map[string]string{"money": "authorized", "hands": "returned", "odd": "acknowledged"}[in.Kind] || got.GrantID != "" || len(got.Places) != 0 {
			t.Fatalf("unexpected authority %+v", got)
		}
		if in.Kind == "money" {
			exerciseReceipt(t, p, got)
		}
		in.ItemID, in.Operation = item.ID, "use"
		if _, err := p.createAccessRequest(ctx, "local", actor, in); err == nil {
			t.Fatal("smuggled place in human step")
		}
	}
	if list, err := p.listAccessRequests(ctx, "local"); err != nil || len(list) != 8 {
		t.Fatalf("queue length %d %v", len(list), err)
	}
}

// [REQ:SEC-SIGNIN-001]
func TestJobLoginRollbackOnGrantFailure(t *testing.T) {
	p := sqliteJobManager(t)
	ctx := t.Context()
	req, err := p.createAccessRequest(ctx, "local", "worker", createAccessRequestInput{Kind: "new_account", Origin: "https://example.invalid", Username: "fixture", Reason: "join"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.db.ExecContext(ctx, `CREATE TRIGGER fail_grant BEFORE INSERT ON pm_grants BEGIN SELECT RAISE(ABORT,'grant write failed'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.answerJob(ctx, "local", "owner", req.ID, req.RequestDigest, "approved", "", "job", jobLoginInput{VaultID: "personal"}); err == nil {
		t.Fatal("missing failure")
	}
	var count int
	if err := p.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pm_items`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("orphaned login %d %v", count, err)
	}
	if got, err := p.getAccessRequest(ctx, "local", req.ID); err != nil || got.Status != "pending" || got.ItemID != "" {
		t.Fatalf("partial answer %+v %v", got, err)
	}
}

// [REQ:SEC-SIGNIN-001]
func TestJobMissingLoginOverHTTP(t *testing.T) {
	router := newAPIServer(nil, NewLogger("test")).routes()
	r := vaultRequestWithHeaders(t, router, http.MethodPost, "/api/v1/access-requests", map[string]string{"kind": "missing_login", "origin": "https://example.invalid", "username": "test", "reason": "sign in"}, map[string]string{"X-Workspace-ID": "local", "X-Actor-ID": "worker"})
	var req accessRequest
	if r.Code != 201 || json.Unmarshal(r.Body.Bytes(), &req) != nil {
		t.Fatalf("ask %d %s", r.Code, r.Body)
	}
	owner := map[string]string{"X-Workspace-ID": "local"}
	response := vaultRequestWithHeaders(t, router, http.MethodPost, "/api/v1/assurance", map[string]string{"passphrase": fixturePassphrase, "operation": approvalAssuranceOperation(req.ID), "request_digest": req.RequestDigest}, owner)
	var proof struct {
		Token string `json:"assurance_token"`
	}
	if response.Code != 201 || json.Unmarshal(response.Body.Bytes(), &proof) != nil {
		t.Fatalf("proof status %d", response.Code)
	}
	approval := vaultRequestWithHeaders(t, router, http.MethodPost, "/api/v1/access-requests/"+req.ID+"/approve", map[string]string{"assurance_token": proof.Token, "request_digest": req.RequestDigest, "vault_id": "personal", "login_password": "invented password"}, owner)
	if approval.Code != 200 || strings.Contains(approval.Body.String(), "invented password") {
		t.Fatalf("approval status %d", approval.Code)
	}
}
