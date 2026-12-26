package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"prompt-manager/internal/store"
	"prompt-manager/internal/testutil/httpx"

	"github.com/vrooli/api-core/apihttptest"
)

// MockAgentStore implements store.AgentStore for testing
type MockAgentStore struct {
	agents map[string]*store.Agent
}

func NewMockAgentStore() *MockAgentStore {
	return &MockAgentStore{
		agents: make(map[string]*store.Agent),
	}
}

func (m *MockAgentStore) List(ctx context.Context) ([]store.Agent, error) {
	result := make([]store.Agent, 0, len(m.agents))
	for _, a := range m.agents {
		result = append(result, *a)
	}
	return result, nil
}

func (m *MockAgentStore) Get(ctx context.Context, id string) (*store.Agent, error) {
	if a, ok := m.agents[id]; ok {
		copy := *a
		return &copy, nil
	}
	return nil, fmt.Errorf("agent not found: %s", id)
}

func (m *MockAgentStore) Create(ctx context.Context, agent *store.Agent) error {
	m.agents[agent.ID] = agent
	return nil
}

func (m *MockAgentStore) Update(ctx context.Context, id string, agent *store.Agent) error {
	if _, ok := m.agents[id]; !ok {
		return fmt.Errorf("agent not found: %s", id)
	}
	agent.ID = id
	m.agents[id] = agent
	return nil
}

func (m *MockAgentStore) Delete(ctx context.Context, id string) error {
	delete(m.agents, id)
	return nil
}

// Embed collaborators that these handler cases never call.
type MockIndexStore struct{ store.IndexStore }

func (*MockIndexStore) RegenerateAgents(context.Context) error { return nil }

// MockRelationStore implements store.RelationStore for testing
type MockRelationStore struct {
	store.RelationStore
	relations []store.TeamMemberRelation
}

func (m *MockRelationStore) ListAgentTeams(ctx context.Context, agentID string) ([]store.TeamMemberRelation, error) {
	var result []store.TeamMemberRelation
	for _, rel := range m.relations {
		if rel.AgentID == agentID {
			result = append(result, rel)
		}
	}
	return result, nil
}

// MockTeamStore implements store.TeamStore for testing
type MockTeamStore struct {
	store.TeamStore
	teams map[string]*store.Team
}

func (m *MockTeamStore) Get(ctx context.Context, id string) (*store.Team, error) {
	if t, ok := m.teams[id]; ok {
		return t, nil
	}
	return nil, fmt.Errorf("team not found: %s", id)
}

func newTestHandlers(agents ...store.Agent) (*Handlers, *MockAgentStore) {
	agentStore := NewMockAgentStore()
	for i := range agents {
		agent := agents[i]
		agentStore.agents[agent.ID] = &agent
	}
	return NewHandlers(agentStore, &MockIndexStore{}, "", &MockRelationStore{}, &MockTeamStore{}), agentStore
}

func decode[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	var response T
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return response
}

func testAgent() store.Agent {
	return store.Agent{ID: "agent-1", DisplayName: "Test Agent", Status: store.AgentStatusActive, Description: "retained"}
}

func invoke(t *testing.T, handler func(http.ResponseWriter, *http.Request), method, path string, body any, vars map[string]string, status int) *httptest.ResponseRecorder {
	t.Helper()
	var req *http.Request
	if body == nil {
		req = httpx.Request(t, method, path, nil, vars)
	} else {
		req = httpx.JSONRequest(t, method, path, body, vars)
	}
	w := httpx.Recorder()
	handler(w, req)
	apihttptest.AssertStatus(t, w.Result(), status)
	return w
}

func equal[T comparable](t *testing.T, got, want T) {
	t.Helper()
	if got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestList(t *testing.T) {
	h, _ := newTestHandlers(testAgent())
	response := decode[[]Response](t, invoke(t, h.List, http.MethodGet, "/agents", nil, nil, http.StatusOK))
	equal(t, len(response), 1)
	equal(t, response[0].DisplayName, "Test Agent")
}

func TestCreate(t *testing.T) {
	h, _ := newTestHandlers()
	response := decode[Response](t, invoke(t, h.Create, http.MethodPost, "/agents", CreateRequest{DisplayName: "New Agent", Appearance: &AppearanceDTO{Body: "#FF0000", Head: "#00FF00", Accent: "#0000FF"}}, nil, http.StatusCreated))
	equal(t, response.DisplayName, "New Agent")
	equal(t, response.ID, "new-agent")
}

func TestCreateValidation(t *testing.T) {
	for name, body := range map[string]CreateRequest{
		"display name required": {},
		"invalid color":         {DisplayName: "New Agent", Appearance: &AppearanceDTO{Body: "bad", Head: "#00FF00", Accent: "#0000FF"}},
	} {
		t.Run(name, func(t *testing.T) {
			h, _ := newTestHandlers()
			invoke(t, h.Create, http.MethodPost, "/agents", body, nil, http.StatusBadRequest)
		})
	}
}

func TestGet(t *testing.T) {
	h, _ := newTestHandlers(testAgent())
	response := decode[Response](t, invoke(t, h.Get, http.MethodGet, "/agents/agent-1", nil, map[string]string{"id": "agent-1"}, http.StatusOK))
	equal(t, response.DisplayName, "Test Agent")
}

func TestGetNotFound(t *testing.T) {
	h, _ := newTestHandlers()
	invoke(t, h.Get, http.MethodGet, "/agents/missing", nil, map[string]string{"id": "missing"}, http.StatusNotFound)
}

func TestUpdateExplicitEmpty(t *testing.T) {
	h, _ := newTestHandlers(testAgent())
	empty := ""
	response := decode[Response](t, invoke(t, h.Update, http.MethodPut, "/agents/agent-1", UpdateRequest{DisplayName: &empty}, map[string]string{"id": "agent-1"}, http.StatusOK))
	equal(t, response.DisplayName, "")
	equal(t, response.Description, "retained")
}

func TestDelete(t *testing.T) {
	h, agents := newTestHandlers(testAgent())
	invoke(t, h.Delete, http.MethodDelete, "/agents/agent-1", nil, map[string]string{"id": "agent-1"}, http.StatusNoContent)
	equal(t, len(agents.agents), 0)
}

func TestListTeams(t *testing.T) {
	h, _ := newTestHandlers(testAgent())
	h.relationStore = &MockRelationStore{relations: []store.TeamMemberRelation{
		{TeamID: "team-alpha", AgentID: "agent-1", Roles: []string{"developer"}, Status: "active"},
		{TeamID: "team-beta", AgentID: "agent-1", Roles: []string{"lead"}, Status: "active"},
	}}
	h.teamStore = &MockTeamStore{teams: map[string]*store.Team{
		"team-alpha": {ID: "team-alpha", DisplayName: "Alpha Team"},
		"team-beta":  {ID: "team-beta", DisplayName: "Beta Team"},
	}}
	response := decode[AgentTeamsResponse](t, invoke(t, h.ListTeams, http.MethodGet, "/agents/agent-1/teams", nil, map[string]string{"id": "agent-1"}, http.StatusOK))
	equal(t, response.AgentID, "agent-1")
	equal(t, len(response.Memberships), 2)
	found := map[string]bool{}
	for _, membership := range response.Memberships {
		found[membership.TeamDisplayName] = true
	}
	equal(t, found["Alpha Team"] && found["Beta Team"], true)
}

func TestListTeamsAgentNotFound(t *testing.T) {
	h, _ := newTestHandlers()
	invoke(t, h.ListTeams, http.MethodGet, "/agents/missing/teams", nil, map[string]string{"id": "missing"}, http.StatusNotFound)
}
