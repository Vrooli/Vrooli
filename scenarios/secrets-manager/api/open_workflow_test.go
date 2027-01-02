package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"secrets-manager-api/internal/testutil/mocks"
)

// [REQ:SEC-AUTH-002]
// Exercise the real policy file and request boundary over an isolated database.
// A caller sends no actor, workspace, machine token, session or action proof.
func TestOpenWorkflowAcrossRestartAndStrictReentry(t *testing.T) {
	p := sqliteJobManager(t)
	item, err := p.createItem(t.Context(), "local", "personal", "owner", "", createItemInput{Type: "login", Name: "Example", Fields: map[string]string{"password": t.Name()}})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.lock(t.Context(), "local", "personal", true); err != nil {
		t.Fatal(err)
	}
	env := mocks.FakeEnv{PolicySettingsEnvironment: filepath.Join(t.TempDir(), "mode.json")}
	store := newPolicyStore(env)
	withPolicyMode(t, store)
	if _, err := store.SetMode(PolicyModeOpen, true); err != nil {
		t.Fatal(err)
	}
	withPolicyMode(t, newPolicyStore(env))
	router := ownerAuthBoundary(newAPIServer(p.db, NewLogger("test")).routes(), nil, nil)
	call := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		router.ServeHTTP(out, r)
		return out
	}
	if res := call("POST", "vaults/personal/unlock", "{}"); res.Code != 200 {
		t.Fatal("unlock", res.Code)
	}
	path := "vaults/personal/items/" + item.ID + "/reveal"
	res := call("POST", path, `{"fields":["password"]}`)
	var value struct {
		Fields map[string]string `json:"fields"`
	}
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &value) != nil || value.Fields["password"] != t.Name() {
		t.Fatal("unverified reveal", res.Code)
	}
	if res := call("PUT", "settings/authorization", `{"mode":"strict"}`); res.Code != 200 {
		t.Fatal("return to strict", res.Code)
	}
	withPolicyMode(t, newPolicyStore(env))
	if res := call(http.MethodPost, path, `{"fields":["password"]}`); res.Code != 401 && res.Code != 403 {
		t.Fatal("strict did not reject anonymous caller", res.Code)
	}
}

// Open callers can exercise owner paths even if they supply a known agent
// name. Preserve the rule itself so Strict can enforce it again.
func TestOpenDoesNotInheritOrEraseStrictAgentDenials(t *testing.T) {
	for _, p := range []*PasswordManager{newPasswordManager(nil), sqliteJobManager(t)} {
		ctx := t.Context()
		agent := newPlanetPrincipal("local", "fixture", "open")
		if err := p.ensurePlanet(ctx, "local", agent, "fixture", "open"); err != nil {
			t.Fatal(err)
		}
		item := seedAskingItem(t, p)
		if _, err := p.changeRule(ctx, "local", agentRule{Agent: agent, Item: item.ID, Mode: "never"}); err != nil {
			t.Fatal(err)
		}
		policy := newPolicyStore(mocks.FakeEnv{PolicySettingsEnvironment: filepath.Join(t.TempDir(), "policy.json")})
		withPolicyMode(t, policy)
		if _, err := policy.SetMode(PolicyModeOpen, true); err != nil {
			t.Fatal(err)
		}
		ask, err := p.createAccessRequest(ctx, "local", agent, createAccessRequestInput{ItemID: item.ID, Operation: "use"})
		if err != nil || ask.Status != "pending" {
			t.Fatal("open request", ask.Status, err)
		}
		approved, err := p.answerJob(ctx, "local", agent, ask.ID, ask.RequestDigest, "approved", "", "job", jobLoginInput{})
		if err != nil || len(approved.GrantIDs) != 1 {
			t.Fatal("open decision", err)
		}
		grant, err := p.getGrant(ctx, "local", approved.GrantIDs[0])
		if err != nil || !p.grantAllows(ctx, grant, agent, item.ID, "use", time.Now()) {
			t.Fatal("open use denied", err)
		}
		if _, err := policy.SetMode(PolicyModeStrict, true); err != nil {
			t.Fatal(err)
		}
		if p.grantAllows(ctx, grant, agent, item.ID, "use", time.Now()) {
			t.Fatal("return to strict failed to restore rule")
		}
	}
}
