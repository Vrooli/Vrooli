package teams

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"

	"prompt-manager/internal/store"
	"prompt-manager/internal/teamconfig"

	"github.com/gorilla/mux"
	teamspb "github.com/vrooli/vrooli/packages/proto/gen/go/prompt-manager/v1/teams"
	"google.golang.org/protobuf/encoding/protojson"
)

// MockTeamStore implements store.TeamStore for testing.
// Also implements teamDocReader for export handler tests.
type MockTeamStore struct {
	teams                 map[string]*store.Team
	roles                 map[string]*store.TeamRoles
	orgChart              map[string]*store.OrgChart
	responsibilities      map[string]map[string]string // teamID -> agentID -> content
	heartbeatInstructions map[string]map[string]string // teamID -> agentID -> content
	err                   error                        // Inject errors for testing failure paths
}

func NewMockTeamStore() *MockTeamStore {
	return &MockTeamStore{
		teams:                 make(map[string]*store.Team),
		roles:                 make(map[string]*store.TeamRoles),
		orgChart:              make(map[string]*store.OrgChart),
		responsibilities:      make(map[string]map[string]string),
		heartbeatInstructions: make(map[string]map[string]string),
	}
}

func TestEffectiveManagedTeamEdgesProjectsActiveDeliveryTeams(t *testing.T) {
	storeMock := NewMockTeamStore()
	storeMock.teams["effort-supervision"] = &store.Team{ID: "effort-supervision", Purpose: "supervision"}
	storeMock.teams["delivery"] = &store.Team{ID: "delivery", Purpose: "delivery", EffortRefs: []string{"effort:one"}}
	storeMock.teams["empty"] = &store.Team{ID: "empty", Purpose: "delivery"}
	storeMock.teams["archived"] = &store.Team{ID: "archived", Purpose: "delivery", EffortRefs: []string{"effort:old"}, Archived: true}
	storeMock.teams["second"] = &store.Team{ID: "second", Purpose: "supervision"}
	storeMock.orgChart["second"] = &store.OrgChart{ManagedTeamEdges: []store.ManagedTeamEdge{
		{ManagerTeamID: "second", ManagedTeamID: "delivery", Status: "archived"},
		{ManagerTeamID: "second", ManagedTeamID: "empty", Status: "active"},
		{ManagerTeamID: "second", ManagedTeamID: "archived", Status: "active"},
	}}
	st := &countingTeams{MockTeamStore: storeMock}
	relations := &countingMemberships{MockRelationStore: NewMockRelationStore()}
	relations.teamMembers["delivery"] = map[string]*store.TeamMemberRelation{"agent": {AgentID: "agent"}}
	h := &Handlers{teamStore: st, relationStore: relations}
	ctx := context.Background()
	rows, err := h.ListTeams(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 5 || st.lists != 1 || st.gets != 0 || st.charts != 4 || relations.reads != 5 {
		t.Fatalf("rows=%d list=%d get=%d charts=%d memberships=%d", len(rows), st.lists, st.gets, st.charts, relations.reads)
	}
	byID := map[string]Response{}
	for _, row := range rows {
		byID[row.ID] = row
		if row.MemberIDs == nil || row.MemberCount != len(row.MemberIDs) {
			t.Fatalf("membership for %s: %#v", row.ID, row.MemberIDs)
		}
	}
	if !slices.Equal(byID["effort-supervision"].ManagedTeamIDs, []string{"delivery"}) ||
		!slices.Equal(byID["delivery"].ManagedByTeamIDs, []string{"effort-supervision"}) ||
		!slices.Equal(byID["second"].ManagedTeamIDs, []string{"empty"}) ||
		!slices.Equal(byID["delivery"].MemberIDs, []string{"agent"}) {
		t.Fatalf("unexpected projection: %#v", byID)
	}
	detail, err := h.GetTeam(ctx, "delivery")
	if err != nil || !slices.Equal(detail.ManagedByTeamIDs, byID["delivery"].ManagedByTeamIDs) || len(detail.Members) != 1 || relations.reads != 6 {
		t.Fatalf("detail=%#v err=%v membership reads=%d", detail, err, relations.reads)
	}
	relations.err = errors.New("unavailable")
	detail, err = h.GetTeam(ctx, "delivery")
	if err != nil || detail.MemberIDs != nil {
		t.Fatalf("failed membership read: %#v, %v", detail.MemberIDs, err)
	}
}

type countingTeams struct {
	*MockTeamStore
	lists, gets, charts int
}

func (s *countingTeams) List(ctx context.Context) ([]store.Team, error) {
	s.lists++
	return s.MockTeamStore.List(ctx)
}
func (s *countingTeams) Get(ctx context.Context, id string) (*store.Team, error) {
	s.gets++
	return s.MockTeamStore.Get(ctx, id)
}
func (s *countingTeams) GetOrgChart(ctx context.Context, id string) (*store.OrgChart, error) {
	s.charts++
	return s.MockTeamStore.GetOrgChart(ctx, id)
}

type countingMemberships struct {
	*MockRelationStore
	reads int
}

func (s *countingMemberships) ListTeamMembers(ctx context.Context, id string) ([]store.TeamMemberRelation, error) {
	s.reads++
	return s.MockRelationStore.ListTeamMembers(ctx, id)
}

func TestProjectedSupervisionAuthority(t *testing.T) {
	h := &Handlers{teamStore: NewMockTeamStore()}
	edges := h.effectiveManagedTeamEdges(context.Background(), store.Team{ID: "supervisor", Purpose: "supervision"}, []string{"delivery"})
	if len(edges) != 1 || edges[0].ManagedTeamID != "delivery" || edges[0].AuthorityRef != "agent-manager:effort-board" {
		t.Fatalf("unexpected projected edges: %#v", edges)
	}
}

// GetResponsibilities implements teamDocReader.
func (m *MockTeamStore) GetResponsibilities(_ context.Context, teamID, agentID string) (string, error) {
	if agents, ok := m.responsibilities[teamID]; ok {
		if content, ok := agents[agentID]; ok {
			return content, nil
		}
	}
	return "", fmt.Errorf("not found")
}

// GetHeartbeatInstructions implements teamDocReader.
func (m *MockTeamStore) GetHeartbeatInstructions(_ context.Context, teamID, agentID string) (string, error) {
	if agents, ok := m.heartbeatInstructions[teamID]; ok {
		if content, ok := agents[agentID]; ok {
			return content, nil
		}
	}
	return "", fmt.Errorf("not found")
}

func (m *MockTeamStore) List(ctx context.Context) ([]store.Team, error) {
	if m.err != nil {
		return nil, m.err
	}
	result := make([]store.Team, 0, len(m.teams))
	for _, t := range m.teams {
		result = append(result, *t)
	}
	return result, nil
}

func (m *MockTeamStore) Get(ctx context.Context, id string) (*store.Team, error) {
	if m.err != nil {
		return nil, m.err
	}
	if t, ok := m.teams[id]; ok {
		return t, nil
	}
	return nil, fmt.Errorf("team not found: %s", id)
}

func (m *MockTeamStore) Create(ctx context.Context, team *store.Team) error {
	if m.err != nil {
		return m.err
	}
	if _, exists := m.teams[team.ID]; exists {
		return fmt.Errorf("team already exists: %s", team.ID)
	}
	m.teams[team.ID] = team
	// Initialize default roles and org chart
	m.roles[team.ID] = &store.TeamRoles{TeamID: team.ID, Roles: []store.Role{}}
	m.orgChart[team.ID] = &store.OrgChart{TeamID: team.ID, Edges: []store.OrgEdge{}}
	return nil
}

func (m *MockTeamStore) Update(ctx context.Context, id string, updates *store.Team) error {
	if m.err != nil {
		return m.err
	}
	existing, ok := m.teams[id]
	if !ok {
		return fmt.Errorf("team not found: %s", id)
	}
	if updates.DisplayName != "" {
		existing.DisplayName = updates.DisplayName
	}
	if updates.Mission != "" {
		existing.Mission = updates.Mission
	}
	if updates.EnabledSet {
		existing.Enabled = updates.Enabled
	}
	if updates.ArchivedSet {
		existing.Archived = updates.Archived
		if existing.Archived {
			existing.Enabled = false
		}
	}
	if updates.Runtime.Mode != "" {
		existing.Runtime = updates.Runtime
	}
	if updates.Coordination.Pattern != "" {
		existing.Coordination = updates.Coordination
	}
	if updates.Execution.QueuePolicy != "" {
		existing.Execution = updates.Execution
	}
	return nil
}

func (m *MockTeamStore) Delete(ctx context.Context, id string) error {
	if m.err != nil {
		return m.err
	}
	if _, ok := m.teams[id]; !ok {
		return fmt.Errorf("team not found: %s", id)
	}
	delete(m.teams, id)
	delete(m.roles, id)
	delete(m.orgChart, id)
	return nil
}

func (m *MockTeamStore) GetRoles(ctx context.Context, teamID string) (*store.TeamRoles, error) {
	if m.err != nil {
		return nil, m.err
	}
	if roles, ok := m.roles[teamID]; ok {
		return roles, nil
	}
	return nil, fmt.Errorf("team not found: %s", teamID)
}

func (m *MockTeamStore) GetOrgChart(ctx context.Context, teamID string) (*store.OrgChart, error) {
	if m.err != nil {
		return nil, m.err
	}
	if org, ok := m.orgChart[teamID]; ok {
		return org, nil
	}
	return nil, fmt.Errorf("team not found: %s", teamID)
}

func (m *MockTeamStore) SetOrgChart(ctx context.Context, teamID string, org *store.OrgChart) error {
	if m.err != nil {
		return m.err
	}
	if _, ok := m.teams[teamID]; !ok {
		return fmt.Errorf("team not found: %s", teamID)
	}
	m.orgChart[teamID] = org
	return nil
}

func (m *MockTeamStore) GetMembers(ctx context.Context, teamID string) ([]store.TeamMemberRelation, error) {
	return nil, nil
}

// SetRoles sets team roles (mock implementation)
func (m *MockTeamStore) SetRoles(ctx context.Context, teamID string, roles *store.TeamRoles) error {
	if m.err != nil {
		return m.err
	}
	if _, ok := m.teams[teamID]; !ok {
		return fmt.Errorf("team not found: %s", teamID)
	}
	m.roles[teamID] = roles
	return nil
}

// MockAgentStore implements store.AgentStore for testing
type MockAgentStore struct {
	agents map[string]*store.Agent
	err    error
}

func NewMockAgentStore() *MockAgentStore {
	return &MockAgentStore{
		agents: make(map[string]*store.Agent),
	}
}

func (m *MockAgentStore) List(ctx context.Context) ([]store.Agent, error) {
	if m.err != nil {
		return nil, m.err
	}
	result := make([]store.Agent, 0, len(m.agents))
	for _, a := range m.agents {
		result = append(result, *a)
	}
	return result, nil
}

func (m *MockAgentStore) Get(ctx context.Context, id string) (*store.Agent, error) {
	if m.err != nil {
		return nil, m.err
	}
	if a, ok := m.agents[id]; ok {
		return a, nil
	}
	return nil, fmt.Errorf("agent not found: %s", id)
}

func (m *MockAgentStore) Create(ctx context.Context, agent *store.Agent) error {
	if m.err != nil {
		return m.err
	}
	m.agents[agent.ID] = agent
	return nil
}

func (m *MockAgentStore) Update(ctx context.Context, id string, agent *store.Agent) error {
	if m.err != nil {
		return m.err
	}
	if existing, ok := m.agents[id]; ok {
		if agent.DisplayName != "" {
			existing.DisplayName = agent.DisplayName
		}
	}
	return nil
}

func (m *MockAgentStore) Delete(ctx context.Context, id string) error {
	if m.err != nil {
		return m.err
	}
	delete(m.agents, id)
	return nil
}

// MockRelationStore implements store.RelationStore for testing
type MockRelationStore struct {
	teamMembers map[string]map[string]*store.TeamMemberRelation // teamID -> agentID -> relation
	err         error
}

func NewMockRelationStore() *MockRelationStore {
	return &MockRelationStore{
		teamMembers: make(map[string]map[string]*store.TeamMemberRelation),
	}
}

func (m *MockRelationStore) GetTeamMember(ctx context.Context, teamID, agentID string) (*store.TeamMemberRelation, error) {
	if m.err != nil {
		return nil, m.err
	}
	if team, ok := m.teamMembers[teamID]; ok {
		if rel, ok := team[agentID]; ok {
			return rel, nil
		}
	}
	return nil, fmt.Errorf("membership not found: team=%s agent=%s", teamID, agentID)
}

func (m *MockRelationStore) SetTeamMember(ctx context.Context, rel *store.TeamMemberRelation) error {
	if m.err != nil {
		return m.err
	}
	if m.teamMembers[rel.TeamID] == nil {
		m.teamMembers[rel.TeamID] = make(map[string]*store.TeamMemberRelation)
	}
	m.teamMembers[rel.TeamID][rel.AgentID] = rel
	return nil
}

func (m *MockRelationStore) DeleteTeamMember(ctx context.Context, teamID, agentID string) error {
	if m.err != nil {
		return m.err
	}
	if team, ok := m.teamMembers[teamID]; ok {
		if _, ok := team[agentID]; ok {
			delete(team, agentID)
			return nil
		}
	}
	return fmt.Errorf("membership not found: team=%s agent=%s", teamID, agentID)
}

func (m *MockRelationStore) ListTeamMembers(ctx context.Context, teamID string) ([]store.TeamMemberRelation, error) {
	if m.err != nil {
		return nil, m.err
	}
	var result []store.TeamMemberRelation
	if team, ok := m.teamMembers[teamID]; ok {
		for _, rel := range team {
			result = append(result, *rel)
		}
	}
	return result, nil
}

func (m *MockRelationStore) ListAgentTeams(ctx context.Context, agentID string) ([]store.TeamMemberRelation, error) {
	if m.err != nil {
		return nil, m.err
	}
	var result []store.TeamMemberRelation
	for _, team := range m.teamMembers {
		for _, rel := range team {
			if rel.AgentID == agentID {
				result = append(result, *rel)
			}
		}
	}
	return result, nil
}

// MockIndexStore implements store.IndexStore for testing
type MockIndexStore struct{}

func (m *MockIndexStore) RegenerateAll(ctx context.Context) error    { return nil }
func (m *MockIndexStore) RegenerateSkills(ctx context.Context) error { return nil }
func (m *MockIndexStore) RegenerateAgents(ctx context.Context) error { return nil }
func (m *MockIndexStore) RegenerateTeams(ctx context.Context) error  { return nil }
func (m *MockIndexStore) GetSkillsIndex(ctx context.Context) (*store.SkillsIndex, error) {
	return nil, nil
}

func (m *MockIndexStore) GetAgentsIndex(ctx context.Context) (*store.AgentsIndex, error) {
	return nil, nil
}

func (m *MockIndexStore) GetTeamsIndex(ctx context.Context) (*store.TeamsIndex, error) {
	return nil, nil
}

func (m *MockIndexStore) RegenerateTopics(ctx context.Context) error { return nil }
func (m *MockIndexStore) GetTopicsIndex(ctx context.Context) (*store.TopicsIndex, error) {
	return nil, nil
}

// Test helper to create handlers with mocks
func setupTestHandlers() (*Handlers, *MockTeamStore, *MockAgentStore, *MockRelationStore) {
	teamStore := NewMockTeamStore()
	agentStore := NewMockAgentStore()
	relationStore := NewMockRelationStore()
	indexStore := &MockIndexStore{}
	handlers := NewHandlers(teamStore, agentStore, relationStore, indexStore, nil)
	return handlers, teamStore, agentStore, relationStore
}

func independentCreateRequest(displayName string) CreateRequest {
	return CreateRequest{
		DisplayName:  displayName,
		Runtime:      teamconfig.Runtime{Mode: teamconfig.RuntimeModeMultiProcess},
		Coordination: newIndependentTestTeam("tmp", displayName).Coordination,
		Execution:    teamconfig.Execution{QueuePolicy: teamconfig.QueuePolicyBoundedParallel, MaxConcurrentRuns: 2},
	}
}

func leaderLedCreateRequest(displayName, leadAgentID string) CreateRequest {
	return CreateRequest{
		DisplayName: displayName,
		Runtime:     teamconfig.Runtime{Mode: teamconfig.RuntimeModeSingleProcess},
		Coordination: teamconfig.Coordination{
			Pattern:       teamconfig.CoordinationPatternLeaderLed,
			LeadAgentID:   leadAgentID,
			ReportingMode: teamconfig.ReportingModeLeader,
			MessagingMode: teamconfig.MessagingModeInSession,
			Capabilities: teamconfig.Capabilities{
				ShowOrgContext:           true,
				InjectInbox:              false,
				AllowPeerTriggers:        false,
				ShowTaskBoardGuidance:    true,
				ShowKnowledgeLogGuidance: true,
				RequireHandoff:           true,
			},
		},
		Execution: teamconfig.Execution{QueuePolicy: teamconfig.QueuePolicySerialized, MaxConcurrentRuns: 1},
	}
}

// ============== List Tests ==============

func TestList(t *testing.T) {
	handlers, teamStore, _, _ := setupTestHandlers()

	teamStore.teams["team-1"] = &store.Team{
		ID:          "team-1",
		DisplayName: "Test Team",
		Mission:     "Test mission",
	}

	req := httptest.NewRequest("GET", "/teams", nil)
	w := httptest.NewRecorder()

	handlers.List(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", w.Code)
	}

	var response []Response
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	if len(response) != 1 {
		t.Errorf("Expected 1 team, got %d", len(response))
	}

	if response[0].DisplayName != "Test Team" {
		t.Errorf("Expected display name 'Test Team', got '%s'", response[0].DisplayName)
	}
}

func TestListEmpty(t *testing.T) {
	handlers, _, _, _ := setupTestHandlers()

	req := httptest.NewRequest("GET", "/teams", nil)
	w := httptest.NewRecorder()

	handlers.List(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", w.Code)
	}

	var response []Response
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	if len(response) != 0 {
		t.Errorf("Expected 0 teams, got %d", len(response))
	}
}

// ============== Get Tests ==============

func TestGet(t *testing.T) {
	handlers, teamStore, _, _ := setupTestHandlers()

	teamStore.teams["team-1"] = &store.Team{
		ID:          "team-1",
		DisplayName: "Test Team",
		Mission:     "Test mission",
	}
	teamStore.roles["team-1"] = &store.TeamRoles{TeamID: "team-1", Roles: []store.Role{}}
	teamStore.orgChart["team-1"] = &store.OrgChart{TeamID: "team-1", Edges: []store.OrgEdge{}}

	req := httptest.NewRequest("GET", "/teams/team-1", nil)
	req = mux.SetURLVars(req, map[string]string{"id": "team-1"})
	w := httptest.NewRecorder()

	handlers.Get(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", w.Code)
	}

	var response TeamDetailsResponse
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	if response.DisplayName != "Test Team" {
		t.Errorf("Expected display name 'Test Team', got '%s'", response.DisplayName)
	}
}

func TestGetNotFound(t *testing.T) {
	handlers, _, _, _ := setupTestHandlers()

	req := httptest.NewRequest("GET", "/teams/nonexistent", nil)
	req = mux.SetURLVars(req, map[string]string{"id": "nonexistent"})
	w := httptest.NewRecorder()

	handlers.Get(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("Expected status 404, got %d", w.Code)
	}
}

// ============== Create Tests ==============

func TestCreate(t *testing.T) {
	handlers, teamStore, _, _ := setupTestHandlers()

	body := CreateRequest{
		DisplayName:  "New Team",
		Mission:      "Build great things",
		Runtime:      independentCreateRequest("New Team").Runtime,
		Coordination: independentCreateRequest("New Team").Coordination,
		Execution:    independentCreateRequest("New Team").Execution,
	}
	bodyBytes, _ := json.Marshal(body)

	req := httptest.NewRequest("POST", "/teams", bytes.NewReader(bodyBytes))
	w := httptest.NewRecorder()

	handlers.Create(w, req)

	if w.Code != http.StatusCreated {
		t.Errorf("Expected status 201, got %d: %s", w.Code, w.Body.String())
	}

	var response TeamDetailsResponse
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	if response.DisplayName != "New Team" {
		t.Errorf("Expected display name 'New Team', got '%s'", response.DisplayName)
	}

	if response.ID != "new-team" {
		t.Errorf("Expected ID 'new-team', got '%s'", response.ID)
	}

	// Verify stored
	if _, ok := teamStore.teams["new-team"]; !ok {
		t.Error("Team was not stored")
	}
}

func TestCreateWithCustomID(t *testing.T) {
	handlers, teamStore, _, _ := setupTestHandlers()

	body := independentCreateRequest("Custom ID Team")
	body.ID = "custom-team-id"
	bodyBytes, _ := json.Marshal(body)

	req := httptest.NewRequest("POST", "/teams", bytes.NewReader(bodyBytes))
	w := httptest.NewRecorder()

	handlers.Create(w, req)

	if w.Code != http.StatusCreated {
		t.Errorf("Expected status 201, got %d", w.Code)
	}

	var response TeamDetailsResponse
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	if response.ID != "custom-team-id" {
		t.Errorf("Expected ID 'custom-team-id', got '%s'", response.ID)
	}

	if _, ok := teamStore.teams["custom-team-id"]; !ok {
		t.Error("Team was not stored with custom ID")
	}
}

func TestCreateWithRuntimePolicy(t *testing.T) {
	handlers, teamStore, _, _ := setupTestHandlers()

	body := leaderLedCreateRequest("SP Team", "lead-agent")
	bodyBytes, _ := json.Marshal(body)

	req := httptest.NewRequest("POST", "/teams", bytes.NewReader(bodyBytes))
	w := httptest.NewRecorder()

	handlers.Create(w, req)

	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}

	var response TeamDetailsResponse
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	if response.Runtime.Mode != teamconfig.RuntimeModeSingleProcess {
		t.Errorf("expected runtime.mode %q, got %q", teamconfig.RuntimeModeSingleProcess, response.Runtime.Mode)
	}
	if response.Coordination.Pattern != teamconfig.CoordinationPatternLeaderLed {
		t.Errorf("expected coordination.pattern %q, got %q", teamconfig.CoordinationPatternLeaderLed, response.Coordination.Pattern)
	}

	stored := teamStore.teams["sp-team"]
	if stored == nil {
		t.Fatal("team not stored")
	}
	if stored.Runtime.Mode != teamconfig.RuntimeModeSingleProcess {
		t.Errorf("stored runtime.mode = %q, want %q", stored.Runtime.Mode, teamconfig.RuntimeModeSingleProcess)
	}
}

func TestCreateWithInvalidRuntimeMode(t *testing.T) {
	handlers, _, _, _ := setupTestHandlers()

	body := independentCreateRequest("Bad Mode")
	body.Runtime.Mode = "invalid-mode"
	bodyBytes, _ := json.Marshal(body)

	req := httptest.NewRequest("POST", "/teams", bytes.NewReader(bodyBytes))
	w := httptest.NewRecorder()

	handlers.Create(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

func TestCreateMissingDisplayName(t *testing.T) {
	handlers, _, _, _ := setupTestHandlers()

	body := CreateRequest{}
	bodyBytes, _ := json.Marshal(body)

	req := httptest.NewRequest("POST", "/teams", bytes.NewReader(bodyBytes))
	w := httptest.NewRecorder()

	handlers.Create(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected status 400, got %d", w.Code)
	}
}

func TestCreateConflict(t *testing.T) {
	handlers, teamStore, _, _ := setupTestHandlers()

	teamStore.teams["existing-team"] = newIndependentTestTeam("existing-team", "Existing Team")

	body := independentCreateRequest("New Team")
	body.ID = "existing-team"
	bodyBytes, _ := json.Marshal(body)

	req := httptest.NewRequest("POST", "/teams", bytes.NewReader(bodyBytes))
	w := httptest.NewRecorder()

	handlers.Create(w, req)

	if w.Code != http.StatusConflict {
		t.Errorf("Expected status 409, got %d", w.Code)
	}
}

// ============== Update Tests ==============

func TestUpdate(t *testing.T) {
	handlers, teamStore, _, _ := setupTestHandlers()

	team := newIndependentTestTeam("team-1", "Original Name")
	team.Mission = "Original mission"
	teamStore.teams["team-1"] = team
	teamStore.roles["team-1"] = &store.TeamRoles{TeamID: "team-1", Roles: []store.Role{}}
	teamStore.orgChart["team-1"] = &store.OrgChart{TeamID: "team-1", Edges: []store.OrgEdge{}}

	newName := "Updated Name"
	body := UpdateRequest{
		DisplayName: &newName,
	}
	bodyBytes, _ := json.Marshal(body)

	req := httptest.NewRequest("PUT", "/teams/team-1", bytes.NewReader(bodyBytes))
	req = mux.SetURLVars(req, map[string]string{"id": "team-1"})
	w := httptest.NewRecorder()

	handlers.Update(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", w.Code)
	}

	var response TeamDetailsResponse
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	if response.DisplayName != "Updated Name" {
		t.Errorf("Expected display name 'Updated Name', got '%s'", response.DisplayName)
	}
}

func TestUpdateNotFound(t *testing.T) {
	handlers, _, _, _ := setupTestHandlers()

	newName := "Updated Name"
	body := UpdateRequest{
		DisplayName: &newName,
	}
	bodyBytes, _ := json.Marshal(body)

	req := httptest.NewRequest("PUT", "/teams/nonexistent", bytes.NewReader(bodyBytes))
	req = mux.SetURLVars(req, map[string]string{"id": "nonexistent"})
	w := httptest.NewRecorder()

	handlers.Update(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("Expected status 404, got %d", w.Code)
	}
}

func TestUpdateArchivesTeamAndPreventsExecution(t *testing.T) {
	handlers, teamStore, _, _ := setupTestHandlers()
	teamStore.teams["team-1"] = newIndependentTestTeam("team-1", "Archive Me")

	archived := true
	bodyBytes, _ := json.Marshal(UpdateRequest{Archived: &archived})
	req := httptest.NewRequest("PUT", "/teams/team-1", bytes.NewReader(bodyBytes))
	req = mux.SetURLVars(req, map[string]string{"id": "team-1"})
	w := httptest.NewRecorder()
	handlers.Update(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected archive update 200, got %d: %s", w.Code, w.Body.String())
	}
	if !teamStore.teams["team-1"].Archived {
		t.Fatal("expected team to be archived")
	}
	if teamStore.teams["team-1"].Enabled {
		t.Fatal("archived team must be disabled")
	}

	enabled := true
	bodyBytes, _ = json.Marshal(UpdateRequest{Enabled: &enabled})
	req = httptest.NewRequest("PUT", "/teams/team-1", bytes.NewReader(bodyBytes))
	req = mux.SetURLVars(req, map[string]string{"id": "team-1"})
	w = httptest.NewRecorder()
	handlers.Update(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected archived enable refusal 400, got %d: %s", w.Code, w.Body.String())
	}
}

// ============== Delete Tests ==============

func TestDelete(t *testing.T) {
	handlers, teamStore, _, _ := setupTestHandlers()

	teamStore.teams["team-1"] = &store.Team{
		ID:          "team-1",
		DisplayName: "Test Team",
	}

	req := httptest.NewRequest("DELETE", "/teams/team-1", nil)
	req = mux.SetURLVars(req, map[string]string{"id": "team-1"})
	w := httptest.NewRecorder()

	handlers.Delete(w, req)

	if w.Code != http.StatusNoContent {
		t.Errorf("Expected status 204, got %d", w.Code)
	}

	if _, ok := teamStore.teams["team-1"]; ok {
		t.Error("Expected team to be deleted")
	}
}

func TestDeleteNotFound(t *testing.T) {
	handlers, _, _, _ := setupTestHandlers()

	req := httptest.NewRequest("DELETE", "/teams/nonexistent", nil)
	req = mux.SetURLVars(req, map[string]string{"id": "nonexistent"})
	w := httptest.NewRecorder()

	handlers.Delete(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("Expected status 404, got %d", w.Code)
	}
}

// ============== AddMember Tests ==============

func TestAddMember(t *testing.T) {
	handlers, teamStore, agentStore, _ := setupTestHandlers()

	teamStore.teams["team-1"] = &store.Team{
		ID:          "team-1",
		DisplayName: "Test Team",
	}
	teamStore.roles["team-1"] = &store.TeamRoles{TeamID: "team-1", Roles: []store.Role{}}

	agentStore.agents["agent-1"] = &store.Agent{
		ID:          "agent-1",
		DisplayName: "Test Agent",
		Status:      store.AgentStatusActive,
	}

	body := AddMemberRequest{
		AgentID: "agent-1",
		Roles:   []string{"developer"},
	}
	bodyBytes, _ := json.Marshal(body)

	req := httptest.NewRequest("POST", "/teams/team-1/members", bytes.NewReader(bodyBytes))
	req = mux.SetURLVars(req, map[string]string{"id": "team-1"})
	w := httptest.NewRecorder()

	handlers.AddMember(w, req)

	if w.Code != http.StatusCreated {
		t.Errorf("Expected status 201, got %d: %s", w.Code, w.Body.String())
	}

	var response MemberDTO
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	if response.AgentID != "agent-1" {
		t.Errorf("Expected agent ID 'agent-1', got '%s'", response.AgentID)
	}

	if response.Status != store.MemberStatusActive {
		t.Errorf("Expected status 'active', got '%s'", response.Status)
	}
}

func TestBoundedMemberMutationsRequireExactTeamManagementTarget(t *testing.T) {
	ctxForTarget := func(target string) context.Context {
		return identity.WithPrincipal(context.Background(), identity.Principal{
			Kind: identity.ActorAgent, Subject: "delivery-run", Verified: true,
			Scopes: []string{"prompt-manager:read", "prompt-manager:write"},
			Grant: &identity.OperationGrant{
				ID: "reviewed-team-management", Policy: "team-management", Approver: "owner", ExpiresAt: time.Now().Add(time.Hour),
				Rules: []identity.OperationRule{{Policy: "team-management", Operations: []string{"team.manage"}, Targets: []string{target}}},
			},
		})
	}

	for _, operation := range []string{"add", "update", "remove", "roles"} {
		t.Run(operation, func(t *testing.T) {
			h, teamStore, agentStore, relations := setupTestHandlers()
			teamStore.teams["team-1"] = &store.Team{ID: "team-1", DisplayName: "Delivery"}
			agentStore.agents["agent-1"] = &store.Agent{ID: "agent-1", DisplayName: "Worker", Status: store.AgentStatusActive}
			if operation == "update" || operation == "remove" {
				if err := relations.SetTeamMember(context.Background(), &store.TeamMemberRelation{TeamID: "team-1", AgentID: "agent-1", Status: store.MemberStatusActive}); err != nil {
					t.Fatal(err)
				}
			}

			wrongTarget := ctxForTarget("prompt-manager:team/other")
			var err error
			switch operation {
			case "add":
				_, err = h.AddTeamMember(wrongTarget, "team-1", AddMemberRequest{AgentID: "agent-1"})
			case "update":
				status := store.MemberStatusInactive
				_, err = h.UpdateTeamMember(wrongTarget, "team-1", "agent-1", UpdateMemberRequest{Status: &status})
			case "remove":
				err = h.RemoveTeamMember(wrongTarget, "team-1", "agent-1")
			case "roles":
				_, err = h.SetTeamRoles(wrongTarget, "team-1", SetRolesRequest{Roles: []RoleDTO{{ID: "lead", Name: "Lead"}}})
			}
			if !errors.Is(err, authn.ErrOperation) {
				t.Fatalf("wrong target error=%v, want operation refusal", err)
			}
			member, lookupErr := relations.GetTeamMember(context.Background(), "team-1", "agent-1")
			if operation == "add" && lookupErr == nil {
				t.Fatal("refused add created a membership")
			}
			if (operation == "update" || operation == "remove") && (lookupErr != nil || member.Status != store.MemberStatusActive) {
				t.Fatalf("refused %s changed membership: member=%#v err=%v", operation, member, lookupErr)
			}
			if operation == "roles" && teamStore.roles["team-1"] != nil {
				t.Fatalf("refused role update changed stored roles: %+v", teamStore.roles["team-1"])
			}

			exactTarget := ctxForTarget("prompt-manager:team/team-1")
			switch operation {
			case "add":
				_, err = h.AddTeamMember(exactTarget, "team-1", AddMemberRequest{AgentID: "agent-1"})
			case "update":
				status := store.MemberStatusInactive
				_, err = h.UpdateTeamMember(exactTarget, "team-1", "agent-1", UpdateMemberRequest{Status: &status})
			case "remove":
				err = h.RemoveTeamMember(exactTarget, "team-1", "agent-1")
			case "roles":
				_, err = h.SetTeamRoles(exactTarget, "team-1", SetRolesRequest{Roles: []RoleDTO{{ID: "lead", Name: "Lead"}}})
			}
			if err != nil {
				t.Fatalf("exact target %s failed: %v", operation, err)
			}
			if operation == "roles" && (teamStore.roles["team-1"] == nil || len(teamStore.roles["team-1"].Roles) != 1 || teamStore.roles["team-1"].Roles[0].ID != "lead") {
				t.Fatalf("exact target role update did not persist: %+v", teamStore.roles["team-1"])
			}
		})
	}
}

func TestAddMemberMissingAgentID(t *testing.T) {
	handlers, teamStore, _, _ := setupTestHandlers()

	teamStore.teams["team-1"] = &store.Team{
		ID:          "team-1",
		DisplayName: "Test Team",
	}

	body := AddMemberRequest{
		Roles: []string{"developer"},
	}
	bodyBytes, _ := json.Marshal(body)

	req := httptest.NewRequest("POST", "/teams/team-1/members", bytes.NewReader(bodyBytes))
	req = mux.SetURLVars(req, map[string]string{"id": "team-1"})
	w := httptest.NewRecorder()

	handlers.AddMember(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("Expected status 400, got %d", w.Code)
	}
}

func TestAddMemberTeamNotFound(t *testing.T) {
	handlers, _, agentStore, _ := setupTestHandlers()

	agentStore.agents["agent-1"] = &store.Agent{
		ID:          "agent-1",
		DisplayName: "Test Agent",
	}

	body := AddMemberRequest{
		AgentID: "agent-1",
	}
	bodyBytes, _ := json.Marshal(body)

	req := httptest.NewRequest("POST", "/teams/nonexistent/members", bytes.NewReader(bodyBytes))
	req = mux.SetURLVars(req, map[string]string{"id": "nonexistent"})
	w := httptest.NewRecorder()

	handlers.AddMember(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("Expected status 404, got %d", w.Code)
	}
}

func TestAddMemberAgentNotFound(t *testing.T) {
	handlers, teamStore, _, _ := setupTestHandlers()

	teamStore.teams["team-1"] = &store.Team{
		ID:          "team-1",
		DisplayName: "Test Team",
	}

	body := AddMemberRequest{
		AgentID: "nonexistent-agent",
	}
	bodyBytes, _ := json.Marshal(body)

	req := httptest.NewRequest("POST", "/teams/team-1/members", bytes.NewReader(bodyBytes))
	req = mux.SetURLVars(req, map[string]string{"id": "team-1"})
	w := httptest.NewRecorder()

	handlers.AddMember(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("Expected status 404, got %d", w.Code)
	}
}

// ============== UpdateMember Tests ==============

func TestUpdateMember(t *testing.T) {
	handlers, teamStore, agentStore, relationStore := setupTestHandlers()

	teamStore.teams["team-1"] = &store.Team{
		ID:          "team-1",
		DisplayName: "Test Team",
	}

	agentStore.agents["agent-1"] = &store.Agent{
		ID:          "agent-1",
		DisplayName: "Test Agent",
	}

	relationStore.teamMembers["team-1"] = map[string]*store.TeamMemberRelation{
		"agent-1": {
			TeamID:  "team-1",
			AgentID: "agent-1",
			Roles:   []string{"developer"},
			Status:  store.MemberStatusActive,
		},
	}

	newStatus := store.MemberStatusInactive
	body := UpdateMemberRequest{
		Roles:  []string{"lead", "developer"},
		Status: &newStatus,
	}
	bodyBytes, _ := json.Marshal(body)

	req := httptest.NewRequest("PUT", "/teams/team-1/members/agent-1", bytes.NewReader(bodyBytes))
	req = mux.SetURLVars(req, map[string]string{"id": "team-1", "agentId": "agent-1"})
	w := httptest.NewRecorder()

	handlers.UpdateMember(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	var response MemberDTO
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	if len(response.Roles) != 2 {
		t.Errorf("Expected 2 roles, got %d", len(response.Roles))
	}

	if response.Status != store.MemberStatusInactive {
		t.Errorf("Expected status 'inactive', got '%s'", response.Status)
	}
}

func TestUpdateMemberNotFound(t *testing.T) {
	handlers, teamStore, _, _ := setupTestHandlers()

	teamStore.teams["team-1"] = &store.Team{
		ID:          "team-1",
		DisplayName: "Test Team",
	}

	body := UpdateMemberRequest{
		Roles: []string{"lead"},
	}
	bodyBytes, _ := json.Marshal(body)

	req := httptest.NewRequest("PUT", "/teams/team-1/members/nonexistent", bytes.NewReader(bodyBytes))
	req = mux.SetURLVars(req, map[string]string{"id": "team-1", "agentId": "nonexistent"})
	w := httptest.NewRecorder()

	handlers.UpdateMember(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("Expected status 404, got %d", w.Code)
	}
}

func TestUpdateMemberRejectsDeactivatingEnabledLeader(t *testing.T) {
	handlers, teamStore, agentStore, relationStore := setupTestHandlers()

	team := newLeaderLedSingleProcessTestTeam("team-1", "Test Team", "lead-agent")
	team.Enabled = true
	teamStore.teams["team-1"] = team

	agentStore.agents["lead-agent"] = &store.Agent{
		ID:          "lead-agent",
		DisplayName: "Lead Agent",
	}

	relationStore.teamMembers["team-1"] = map[string]*store.TeamMemberRelation{
		"lead-agent": {
			TeamID:  "team-1",
			AgentID: "lead-agent",
			Status:  store.MemberStatusActive,
		},
	}

	newStatus := store.MemberStatusInactive
	body := UpdateMemberRequest{Status: &newStatus}
	bodyBytes, _ := json.Marshal(body)

	req := httptest.NewRequest("PUT", "/teams/team-1/members/lead-agent", bytes.NewReader(bodyBytes))
	req = mux.SetURLVars(req, map[string]string{"id": "team-1", "agentId": "lead-agent"})
	w := httptest.NewRecorder()

	handlers.UpdateMember(w, req)

	if w.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d: %s", w.Code, w.Body.String())
	}
	if got := relationStore.teamMembers["team-1"]["lead-agent"].Status; got != store.MemberStatusActive {
		t.Fatalf("lead status = %q, want %q", got, store.MemberStatusActive)
	}
}

// ============== RemoveMember Tests ==============

func TestRemoveMember(t *testing.T) {
	handlers, teamStore, _, relationStore := setupTestHandlers()

	teamStore.teams["team-1"] = &store.Team{
		ID:          "team-1",
		DisplayName: "Test Team",
	}

	relationStore.teamMembers["team-1"] = map[string]*store.TeamMemberRelation{
		"agent-1": {
			TeamID:  "team-1",
			AgentID: "agent-1",
			Roles:   []string{"developer"},
			Status:  store.MemberStatusActive,
		},
	}

	req := httptest.NewRequest("DELETE", "/teams/team-1/members/agent-1", nil)
	req = mux.SetURLVars(req, map[string]string{"id": "team-1", "agentId": "agent-1"})
	w := httptest.NewRecorder()

	handlers.RemoveMember(w, req)

	if w.Code != http.StatusNoContent {
		t.Errorf("Expected status 204, got %d", w.Code)
	}

	if _, ok := relationStore.teamMembers["team-1"]["agent-1"]; ok {
		t.Error("Expected member to be removed")
	}
}

func TestRemoveMemberNotFound(t *testing.T) {
	handlers, teamStore, _, _ := setupTestHandlers()

	teamStore.teams["team-1"] = &store.Team{
		ID:          "team-1",
		DisplayName: "Test Team",
	}

	req := httptest.NewRequest("DELETE", "/teams/team-1/members/nonexistent", nil)
	req = mux.SetURLVars(req, map[string]string{"id": "team-1", "agentId": "nonexistent"})
	w := httptest.NewRecorder()

	handlers.RemoveMember(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("Expected status 404, got %d", w.Code)
	}
}

func TestRemoveMemberRejectsEnabledLeaderLead(t *testing.T) {
	handlers, teamStore, _, relationStore := setupTestHandlers()

	team := newLeaderLedSingleProcessTestTeam("team-1", "Test Team", "lead-agent")
	team.Enabled = true
	teamStore.teams["team-1"] = team

	relationStore.teamMembers["team-1"] = map[string]*store.TeamMemberRelation{
		"lead-agent": {
			TeamID:  "team-1",
			AgentID: "lead-agent",
			Status:  store.MemberStatusActive,
		},
	}

	req := httptest.NewRequest("DELETE", "/teams/team-1/members/lead-agent", nil)
	req = mux.SetURLVars(req, map[string]string{"id": "team-1", "agentId": "lead-agent"})
	w := httptest.NewRecorder()

	handlers.RemoveMember(w, req)

	if w.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d: %s", w.Code, w.Body.String())
	}
	if _, ok := relationStore.teamMembers["team-1"]["lead-agent"]; !ok {
		t.Fatal("expected lead membership to remain intact")
	}
}

// ============== GetRoles Tests ==============

func TestGetRoles(t *testing.T) {
	handlers, teamStore, _, _ := setupTestHandlers()

	teamStore.teams["team-1"] = &store.Team{
		ID:          "team-1",
		DisplayName: "Test Team",
	}
	teamStore.roles["team-1"] = &store.TeamRoles{
		TeamID: "team-1",
		Roles: []store.Role{
			{ID: "dev", Name: "Developer", Description: "Writes code"},
			{ID: "lead", Name: "Lead", Description: "Leads team"},
		},
	}

	req := httptest.NewRequest("GET", "/teams/team-1/roles", nil)
	req = mux.SetURLVars(req, map[string]string{"id": "team-1"})
	w := httptest.NewRecorder()

	handlers.GetRoles(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", w.Code)
	}

	var response []RoleDTO
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	if len(response) != 2 {
		t.Errorf("Expected 2 roles, got %d", len(response))
	}
}

func TestGetRolesNotFound(t *testing.T) {
	handlers, _, _, _ := setupTestHandlers()

	req := httptest.NewRequest("GET", "/teams/nonexistent/roles", nil)
	req = mux.SetURLVars(req, map[string]string{"id": "nonexistent"})
	w := httptest.NewRecorder()

	handlers.GetRoles(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("Expected status 404, got %d", w.Code)
	}
}

// ============== SetRoles Tests ==============

func TestSetRoles(t *testing.T) {
	handlers, teamStore, _, _ := setupTestHandlers()

	teamStore.teams["team-1"] = &store.Team{
		ID:          "team-1",
		DisplayName: "Test Team",
	}

	body := SetRolesRequest{
		Roles: []RoleDTO{
			{ID: "dev", Name: "Developer"},
		},
	}
	bodyBytes, _ := json.Marshal(body)

	req := httptest.NewRequest("PUT", "/teams/team-1/roles", bytes.NewReader(bodyBytes))
	req = mux.SetURLVars(req, map[string]string{"id": "team-1"})
	w := httptest.NewRecorder()

	handlers.SetRoles(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	var response []RoleDTO
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}
	if len(response) != 1 || response[0].ID != "dev" {
		t.Errorf("Expected updated roles to include dev, got %+v", response)
	}
}

// ============== OrgChart Tests ==============

// ============== Team Message Tests ==============

// ============== GetExclusiveMembers Tests ==============

func TestGetExclusiveMembers(t *testing.T) {
	handlers, teamStore, agentStore, relationStore := setupTestHandlers()

	teamStore.teams["team-1"] = &store.Team{
		ID:          "team-1",
		DisplayName: "Test Team",
	}
	teamStore.teams["team-2"] = &store.Team{
		ID:          "team-2",
		DisplayName: "Other Team",
	}

	agentStore.agents["agent-1"] = &store.Agent{ID: "agent-1", DisplayName: "Exclusive Agent"}
	agentStore.agents["agent-2"] = &store.Agent{ID: "agent-2", DisplayName: "Shared Agent"}
	agentStore.agents["agent-3"] = &store.Agent{ID: "agent-3", DisplayName: "Another Exclusive"}

	// agent-1 only in team-1
	_ = relationStore.SetTeamMember(context.Background(), &store.TeamMemberRelation{TeamID: "team-1", AgentID: "agent-1"})
	// agent-2 in both teams
	_ = relationStore.SetTeamMember(context.Background(), &store.TeamMemberRelation{TeamID: "team-1", AgentID: "agent-2"})
	_ = relationStore.SetTeamMember(context.Background(), &store.TeamMemberRelation{TeamID: "team-2", AgentID: "agent-2"})
	// agent-3 only in team-1
	_ = relationStore.SetTeamMember(context.Background(), &store.TeamMemberRelation{TeamID: "team-1", AgentID: "agent-3"})

	req := httptest.NewRequest("GET", "/teams/team-1/exclusive-members", nil)
	req = mux.SetURLVars(req, map[string]string{"id": "team-1"})
	w := httptest.NewRecorder()

	handlers.GetExclusiveMembers(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d: %s", w.Code, w.Body.String())
	}

	var response ExclusiveMembersResponse
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	if response.TeamID != "team-1" {
		t.Errorf("Expected teamId 'team-1', got '%s'", response.TeamID)
	}

	if len(response.Members) != 2 {
		t.Fatalf("Expected 2 exclusive members, got %d", len(response.Members))
	}

	// Verify exclusive members (order may vary)
	exclusiveIDs := make(map[string]string) // agentID -> displayName
	for _, m := range response.Members {
		exclusiveIDs[m.AgentID] = m.DisplayName
	}

	if name, ok := exclusiveIDs["agent-1"]; !ok || name != "Exclusive Agent" {
		t.Errorf("Expected agent-1 with name 'Exclusive Agent', got ok=%v name='%s'", ok, name)
	}
	if name, ok := exclusiveIDs["agent-3"]; !ok || name != "Another Exclusive" {
		t.Errorf("Expected agent-3 with name 'Another Exclusive', got ok=%v name='%s'", ok, name)
	}
	if _, ok := exclusiveIDs["agent-2"]; ok {
		t.Error("agent-2 should NOT be exclusive (belongs to 2 teams)")
	}
}

func TestGetExclusiveMembersTeamNotFound(t *testing.T) {
	handlers, _, _, _ := setupTestHandlers()

	req := httptest.NewRequest("GET", "/teams/nonexistent/exclusive-members", nil)
	req = mux.SetURLVars(req, map[string]string{"id": "nonexistent"})
	w := httptest.NewRecorder()

	handlers.GetExclusiveMembers(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("Expected status 404, got %d", w.Code)
	}
}

func TestGetExclusiveMembersNoMembers(t *testing.T) {
	handlers, teamStore, _, _ := setupTestHandlers()

	teamStore.teams["team-1"] = &store.Team{
		ID:          "team-1",
		DisplayName: "Empty Team",
	}

	req := httptest.NewRequest("GET", "/teams/team-1/exclusive-members", nil)
	req = mux.SetURLVars(req, map[string]string{"id": "team-1"})
	w := httptest.NewRecorder()

	handlers.GetExclusiveMembers(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", w.Code)
	}

	var response ExclusiveMembersResponse
	if err := json.NewDecoder(w.Body).Decode(&response); err != nil {
		t.Fatalf("Failed to decode response: %v", err)
	}

	if len(response.Members) != 0 {
		t.Errorf("Expected 0 exclusive members, got %d", len(response.Members))
	}
}

func TestTeamResponseIncludesCentralHome(t *testing.T) {
	st := NewMockTeamStore()
	team := &store.Team{ID: "delivery", HomePath: ".vrooli/work/delivery/delivery"}
	st.teams[team.ID] = team
	h := &Handlers{teamStore: st}
	summary, _ := h.toResponse(context.Background(), team, teamRelationships{})
	body, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]interface{}
	if err = json.Unmarshal(body, &result); err != nil {
		t.Fatal(err)
	}
	wire := &teamspb.Team{}
	if err := protojson.Unmarshal(body, wire); err != nil {
		t.Fatal("Connect response lost the typed home path", err)
	}
	if wire.HomePath != team.HomePath {
		t.Fatal("Connect response omitted home path")
	}
	if result["homePath"] != team.HomePath {
		t.Fatalf("team API discarded the central home: %s", body)
	}
}
