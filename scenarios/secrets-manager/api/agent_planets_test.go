package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

// [REQ:SEC-PLANET-001]
func TestPlanetPrincipalIsStableForToolAndProject(t *testing.T) {
	first := newPlanetPrincipal("workspace-a", "claude-code", "conversation-1")
	again := newPlanetPrincipal("workspace-a", "claude-code", "conversation-1")
	if first != again {
		t.Fatalf("same tool and project gave different planets: %q vs %q", first, again)
	}
	if first == newPlanetPrincipal("workspace-a", "claude-code", "conversation-2") {
		t.Fatal("a different project must be a different planet")
	}
	if first == newPlanetPrincipal("workspace-a", "codex", "conversation-1") {
		t.Fatal("a different tool must be a different planet")
	}
	if first == newPlanetPrincipal("workspace-b", "claude-code", "conversation-1") {
		t.Fatal("a different workspace must be a different planet")
	}
}

// [REQ:SEC-PLANET-002]
func TestFirstAskRecordsAPlanetAndTheOwnerNamesIt(t *testing.T) {
	manager := newPasswordManager(nil)
	handlers := &passwordManagerHandlers{manager: manager}
	principal := newPlanetPrincipal("workspace-a", "claude-code", "conversation-1")
	if err := manager.ensurePlanet(context.Background(), "workspace-a", principal, "claude-code", "conversation-1"); err != nil {
		t.Fatal(err)
	}

	listed := httptest.NewRecorder()
	handlers.listAgentsHandler(listed, ownerRequest(http.MethodGet, "/api/v1/agents", "workspace-a"))
	var body struct {
		Agents []planetRecord `json:"agents"`
	}
	if err := json.Unmarshal(listed.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Agents) != 1 || body.Agents[0].PrincipalID != principal {
		t.Fatalf("agents = %+v", body.Agents)
	}
	if body.Agents[0].Status != "new" || body.Agents[0].Name != "Claude Code" {
		t.Fatalf("a new planet should await a name, got %+v", body.Agents[0])
	}

	named := httptest.NewRequest(http.MethodPut, "/api/v1/agents/"+principal+"/name", bytes.NewBufferString(`{"name":"Echo"}`))
	named = mux.SetURLVars(named, map[string]string{"id": principal})
	setOwnerAuthContext(named, ownerAuthContext{WorkspaceID: "workspace-a", PrincipalID: "owner-a", Role: "owner"})
	namedResponse := httptest.NewRecorder()
	handlers.nameAgentHandler(namedResponse, named)
	if namedResponse.Code != http.StatusOK {
		t.Fatalf("name status = %d %s", namedResponse.Code, namedResponse.Body.String())
	}
	var record planetRecord
	if err := json.Unmarshal(namedResponse.Body.Bytes(), &record); err != nil {
		t.Fatal(err)
	}
	if record.Name != "Echo" || record.Status != "named" {
		t.Fatalf("named planet = %+v", record)
	}
}

// [REQ:SEC-PLANET-002]
func TestStoppingAPlanetEndsEveryGrantItHolds(t *testing.T) {
	manager := newPasswordManager(nil)
	handlers := &passwordManagerHandlers{manager: manager}
	principal := newPlanetPrincipal("workspace-a", "claude-code", "conversation-1")
	if err := manager.ensurePlanet(context.Background(), "workspace-a", principal, "claude-code", "conversation-1"); err != nil {
		t.Fatal(err)
	}
	manager.grants["g1"] = grantRecord{ID: "g1", WorkspaceID: "workspace-a", PrincipalType: "agent", PrincipalID: principal, Status: "active", Operations: []string{"use"}, ExpiresAt: time.Now().Add(time.Hour)}

	stop := httptest.NewRequest(http.MethodPost, "/api/v1/agents/"+principal+"/stop", nil)
	stop = mux.SetURLVars(stop, map[string]string{"id": principal})
	setOwnerAuthContext(stop, ownerAuthContext{WorkspaceID: "workspace-a", PrincipalID: "owner-a", Role: "owner"})
	stopped := httptest.NewRecorder()
	handlers.stopAgentHandler(stopped, stop)
	if stopped.Code != http.StatusOK {
		t.Fatalf("stop status = %d %s", stopped.Code, stopped.Body.String())
	}
	if manager.grants["g1"].Status != "revoked" {
		t.Fatal("a stopped planet must hold no active grant")
	}
	record, err := manager.getPlanet(context.Background(), "workspace-a", principal)
	if err != nil || record.Status != "stopped" {
		t.Fatalf("planet after stop = %+v, err=%v", record, err)
	}
}

// [REQ:SEC-PLANET-001]
func TestTwoRunsOfOneToolAndProjectShareAPlanet(t *testing.T) {
	t.Setenv("SECRETS_MANAGER_OWNER_TOKEN", "")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		runID := uuid.NewString()
		project := "conversation-1"
		if body["token"] == "no-project" {
			project = ""
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"valid": true, "claims": map[string]any{
			"run_id":          runID,
			"workspace_id":    "workspace-a",
			"profile_key":     "claude-code",
			"conversation_id": project,
		}})
	}))
	defer server.Close()
	verifier := &agentIdentityVerifier{baseURL: server.URL, client: server.Client()}

	var seen []string
	handler := ownerAuthBoundary(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, actor := requestIdentity(r)
		seen = append(seen, actor)
		w.WriteHeader(http.StatusNoContent)
	}), nil, verifier)

	for _, token := range []string{"run-one", "run-two", "no-project"} {
		request := httptest.NewRequest(http.MethodPost, "/api/v1/broker/sessions", nil)
		request.Header.Set("X-Agent-Identity-Token", token)
		request.Header.Set("X-Workspace-ID", "workspace-a")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != http.StatusNoContent {
			t.Fatalf("run %s status = %d", token, response.Code)
		}
	}
	if len(seen) != 3 || seen[0] != seen[1] {
		t.Fatalf("two runs of one tool and project named different principals: %v", seen)
	}
	if !strings.HasPrefix(seen[2], "agent-run:") {
		t.Fatal("a tool without a project inherited access across runs")
	}
	if want := newPlanetPrincipal("workspace-a", "claude-code", "conversation-1"); seen[0] != want {
		t.Fatalf("principal = %q, want planet %q", seen[0], want)
	}
}

// [REQ:SEC-PLANET-001]
func TestRunWithoutASignedToolKeepsItsOwnPrincipal(t *testing.T) {
	t.Setenv("SECRETS_MANAGER_OWNER_TOKEN", "")
	runID := uuid.NewString()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"valid": true, "claims": map[string]any{"run_id": runID, "workspace_id": "workspace-a"}})
	}))
	defer server.Close()
	verifier := &agentIdentityVerifier{baseURL: server.URL, client: server.Client()}

	var actor string
	handler := ownerAuthBoundary(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, actor = requestIdentity(r)
	}), nil, verifier)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/broker/sessions", nil)
	request.Header.Set("X-Agent-Identity-Token", "opaque-run-token")
	request.Header.Set("X-Workspace-ID", "workspace-a")
	handler.ServeHTTP(httptest.NewRecorder(), request)

	if actor != "agent-run:"+runID {
		t.Fatalf("actor = %q, want the run's own principal", actor)
	}
}

// [REQ:SEC-PLANET-001]
func TestAGrantOnAPlanetIsHeldByEveryRunOfThatAgent(t *testing.T) {
	principal := newPlanetPrincipal("workspace-a", "claude-code", "conversation-1")
	grant := grantRecord{
		ID: "g1", WorkspaceID: "workspace-a", VaultID: "personal", ItemID: "item-1",
		PrincipalType: "agent", PrincipalID: principal, SelectorMode: "current_snapshot",
		Members: []string{principal}, Operations: []string{"use"}, Status: "active",
		ExpiresAt: time.Now().Add(time.Hour),
	}
	now := time.Now().UTC()
	if !grantAllows(grant, principal, "item-1", "use", now) {
		t.Fatal("the planet the grant names must be allowed")
	}
	// A run of the same tool and project computes this same principal, so the
	// grant is held by the agent and not by one run.
	if newPlanetPrincipal("workspace-a", "claude-code", "conversation-1") != principal {
		t.Fatal("a later run must meet the same planet")
	}
	other := newPlanetPrincipal("workspace-a", "codex", "conversation-2")
	if grantAllows(grant, other, "item-1", "use", now) {
		t.Fatal("a different agent must not hold the grant")
	}
}

func ownerRequest(method, path, workspace string) *http.Request {
	request := httptest.NewRequest(method, path, nil)
	setOwnerAuthContext(request, ownerAuthContext{WorkspaceID: workspace, PrincipalID: "owner-a", Role: "owner"})
	return request
}

// TestAnAgentsFirstAskRegistersItsPlanet is the whole feature end to end: a
// verified run asks for a login, the boundary names its planet, the ask is
// recorded against the planet, and the owner's agent list shows it.
// [REQ:SEC-PLANET-001]
func TestAnAgentsFirstAskRegistersItsPlanet(t *testing.T) {
	t.Setenv("SECRETS_MANAGER_OWNER_TOKEN", "")
	manager := newPasswordManager(nil)
	handlers := &passwordManagerHandlers{manager: manager}
	if _, err := manager.ensureVault(context.Background(), "local", "personal"); err != nil {
		t.Fatal(err)
	}
	item, err := manager.createItem(context.Background(), "local", "personal", "owner-a", "ask-1", createItemInput{Type: "login", Name: "GitHub", Who: "some_agents", Fields: map[string]string{"password": "fixture"}})
	if err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"valid": true, "claims": map[string]any{
			"run_id":          uuid.NewString(),
			"workspace_id":    "local",
			"profile_key":     "claude-code",
			"conversation_id": "conversation-1",
		}})
	}))
	defer server.Close()

	router := mux.NewRouter()
	handlers.RegisterRoutes(router.PathPrefix("/api/v1").Subrouter())
	boundary := ownerAuthBoundary(router, nil, &agentIdentityVerifier{baseURL: server.URL, client: server.Client()})

	body := `{"places":[{"item_id":"` + item.ID + `","operation":"use"}],"reason":"to publish"}`
	request := httptest.NewRequest(http.MethodPost, "/api/v1/access-requests", strings.NewReader(body))
	request.Header.Set("X-Agent-Identity-Token", "opaque-run-token")
	request.Header.Set("X-Workspace-ID", "local")
	response := httptest.NewRecorder()
	boundary.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("ask status = %d %s", response.Code, response.Body.String())
	}

	principal := newPlanetPrincipal("local", "claude-code", "conversation-1")
	agents, err := manager.listPlanets(context.Background(), "local")
	if err != nil {
		t.Fatal(err)
	}
	if len(agents) != 1 || agents[0].PrincipalID != principal || agents[0].Status != "new" {
		t.Fatalf("agents after the first ask = %+v", agents)
	}
	requests, err := manager.listAccessRequests(context.Background(), "local")
	if err != nil || len(requests) != 1 {
		t.Fatalf("requests = %+v, err=%v", requests, err)
	}
	if requests[0].RequestedBy != principal {
		t.Fatalf("ask was recorded against %q, want the planet %q", requests[0].RequestedBy, principal)
	}
}
