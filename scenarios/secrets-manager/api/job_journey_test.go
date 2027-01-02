package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/mux"
)

// [REQ:SEC-AUTH-004]
// [REQ:SEC-JOB-001]
func TestJobSignedAgentTwoPlacesProofUseAndExit(t *testing.T) {
	t.Setenv("SECRETS_MANAGER_OWNER_TOKEN", "fixture-owner")
	withPolicyMode(t, &PolicyStore{policy: AuthorizationPolicy{mode: PolicyModeStrict}, source: "settings"})
	manager := newPasswordManager(nil)
	ctx := context.Background()
	var calls atomic.Int32
	var places []accessRequestPlace
	var origins []string
	for _, name := range []string{"one", "two"} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer fixture-"+name {
				t.Error("wrong item for origin")
			}
			calls.Add(1)
			w.WriteHeader(http.StatusNoContent)
		}))
		defer server.Close()
		item, err := manager.createItem(ctx, "local", "personal", "owner-a", "", createItemInput{Type: "api_credential", Name: name, Who: "some_agents", URI: server.URL, Fields: map[string]string{"token": "fixture-" + name}})
		if err != nil {
			t.Fatal(err)
		}
		places = append(places, accessRequestPlace{ItemID: item.ID, Operation: "use"})
		origins = append(origins, server.URL)
	}
	identity := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"valid": true, "claims": map[string]string{"run_id": "7ee425dd-743a-4575-88ee-46ce1bfd9a72", "workspace_id": "local", "profile_key": "codex", "conversation_id": "fixture"}})
	}))
	defer identity.Close()
	handlers := &passwordManagerHandlers{manager: manager}
	router := mux.NewRouter()
	handlers.RegisterRoutes(router.PathPrefix("/api/v1").Subrouter())
	boundary := ownerAuthBoundary(router, nil, &agentIdentityVerifier{baseURL: identity.URL, client: identity.Client()})
	agent := map[string]string{"X-Agent-Identity-Token": "invented-run", "X-Workspace-ID": "local"}
	owner := map[string]string{"X-Workspace-ID": "local", "Authorization": "Bearer fixture-owner"}
	post := func(path string, payload any, headers map[string]string, want int, out any) {
		t.Helper()
		response := vaultRequestWithHeaders(t, boundary, http.MethodPost, "/api/v1/"+path, payload, headers)
		if response.Code != want {
			t.Fatalf("%s got %d want %d: %s", path, response.Code, want, response.Body.String())
		}
		if out != nil {
			if err := json.Unmarshal(response.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	var req accessRequest
	post("access-requests", createAccessRequestInput{Places: places, Reason: "two invented lookups"}, agent, 201, &req)
	if req.GrantID != "" || !req.AlwaysAllowed {
		t.Fatalf("unexpected ask %+v", req)
	}
	answer := "access-requests/" + req.ID + "/approve"
	post(answer, nil, agent, 403, nil)
	proof := func(suffix string) string {
		var issued struct {
			Token string `json:"assurance_token"`
		}
		post("assurance", map[string]string{"passphrase": fixturePassphrase, "operation": approvalAssuranceOperation(req.ID) + suffix, "request_digest": req.RequestDigest}, owner, 201, &issued)
		return issued.Token
	}
	payload := map[string]string{"duration": "always", "request_digest": req.RequestDigest, "assurance_token": proof("")}
	response := vaultRequestWithHeaders(t, boundary, http.MethodPost, "/api/v1/"+answer, payload, owner)
	if response.Code < 400 {
		t.Fatal("duration was widened with job-only proof")
	}
	payload["assurance_token"] = proof(":always")
	post(answer, payload, owner, 200, nil)
	var decision struct {
		Request accessRequest `json:"request"`
	}
	post("access-requests/"+req.ID+"/wait", nil, agent, 200, &decision)
	if len(decision.Request.GrantIDs) != 2 {
		t.Fatal("missing grants")
	}
	var operations string
	for i, id := range decision.Request.GrantIDs {
		var session struct {
			ID    string `json:"session_id"`
			Token string `json:"session_token"`
		}
		post("broker/sessions", brokerSessionInput{ItemID: places[i].ItemID, GrantID: id, TargetOrigin: origins[i], AllowInternal: true}, agent, 201, &session)
		operations = "broker/sessions/" + session.ID + "/operations"
		agent["X-Broker-Session"] = session.Token
		post(operations, brokerOperationInput{Method: "GET", Path: "/read"}, agent, 200, nil)
		grant, err := manager.getGrant(ctx, "local", id)
		if err != nil || !grant.Rolling || grant.UseCount != 1 || time.Until(grant.ExpiresAt) < 29*24*time.Hour {
			t.Fatalf("rolling use %+v %v", grant, err)
		}
	}
	if err := manager.lock(ctx, "local", "personal", true); err != nil {
		t.Fatal(err)
	}
	var report accessExitReport
	post("access/exit-all", nil, owner, 200, &report)
	if report.RevokedGrants != 2 || report.ClosedSessions != 2 {
		t.Fatalf("incomplete exit %+v", report)
	}
	if err := manager.lock(ctx, "local", "personal", false); err != nil {
		t.Fatal(err)
	}
	post(operations, brokerOperationInput{Method: "GET", Path: "/read"}, agent, 403, nil)
	if calls.Load() != 2 {
		t.Fatalf("got %d broker calls", calls.Load())
	}

	post("access-requests", createAccessRequestInput{Places: places}, agent, 201, &req)
	var replacement accessRequest
	narrow := map[string]any{"request_digest": req.RequestDigest, "positions": []int{0}}
	path := "access-requests/" + req.ID + "/narrow"
	post(path, narrow, agent, 403, nil)
	post(path, narrow, owner, 200, &replacement)
	if replacement.ReplacesID != req.ID || len(replacement.Places) != 1 {
		t.Fatal("incorrect subset")
	}
	endpoint := "/api/v1/agents/" + req.RequestedBy + "/rules/" + places[0].ItemID
	rule := map[string]string{"mode": "always"}
	if res := vaultRequestWithHeaders(t, boundary, http.MethodPut, endpoint, rule, owner); res.Code < 400 {
		t.Fatal("no proof")
	}
	rule["passphrase"] = fixturePassphrase
	if res := vaultRequestWithHeaders(t, boundary, http.MethodPut, endpoint, rule, owner); res.Code != 200 {
		t.Fatalf("rule %d %s", res.Code, res.Body.String())
	}
	var automatic accessRequest
	post("access-requests", createAccessRequestInput{Places: places[:1]}, agent, 201, &automatic)
	if automatic.Status != "approved" {
		t.Fatalf("automatic %s", automatic.Status)
	}
	post("agents/stop-crew", map[string]any{"agent_ids": []string{req.RequestedBy}}, owner, 200, nil)
	post("access-requests", createAccessRequestInput{Places: places[:1]}, agent, 403, nil)
	post("agents/"+req.RequestedBy+"/resume", map[string]string{"passphrase": fixturePassphrase}, owner, 200, nil)
	var restored accessRequest
	post("access-requests", createAccessRequestInput{Places: places[:1]}, agent, 201, &restored)
	if restored.Status != "pending" {
		t.Fatal("resume silently reinstated automatic access")
	}

	for _, step := range []createAccessRequestInput{
		{Kind: "money", Proposal: fixtureProposal(), Reason: "simulate one receipt"},
		{Kind: "hands", Reason: "manual check"},
	} {
		req = accessRequest{}
		post("access-requests", step, agent, 201, &req)
		path := "access-requests/" + req.ID
		var answered accessRequest
		post(path+"/approve", map[string]string{"request_digest": req.RequestDigest, "assurance_token": proof("")}, owner, 200, &answered)
		if len(answered.GrantIDs) != 0 || answered.GrantID != "" {
			t.Fatal("human step granted access")
		}
		if step.Kind == "money" {
			body := map[string]any{"request_digest": req.RequestDigest, "proposal": step.Proposal, "result": "simulated"}
			post(path+"/consume", body, owner, 403, nil)
			post(path+"/consume", body, agent, 200, nil)
			post(path+"/consume", body, agent, 409, nil)
		} else {
			body := map[string]string{"request_digest": req.RequestDigest}
			post(path+"/give-back", body, agent, 403, nil)
			post(path+"/give-back", body, owner, 428, nil)
			body["passphrase"] = fixturePassphrase
			post(path+"/give-back", body, owner, 200, nil)
		}
	}
}
