// Package handlers provides HTTP handlers for the agent-manager API.
// This file contains integration tests for API endpoints.
package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"agent-manager/internal/adapters/database"
	"agent-manager/internal/adapters/event"
	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration"
	"agent-manager/internal/orchestration/testutil"
	"agent-manager/internal/permissionpolicy"
	"agent-manager/internal/protoconv"
	"agent-manager/internal/rolepolicy"
	"agent-manager/internal/testutil/hosthome"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	coreidentity "github.com/vrooli/api-core/identity"
	"google.golang.org/protobuf/proto"

	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	"github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	commonpb "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

// =============================================================================
// TEST SETUP HELPERS
// =============================================================================

// decodeProtoJSON decodes a proto JSON response body into a proto message.
func decodeProtoJSON(t *testing.T, body []byte, msg proto.Message) {
	t.Helper()
	// Use protojson via protoconv for consistent unmarshalling
	if err := protoconv.UnmarshalJSON(body, msg); err != nil {
		t.Fatalf("failed to decode proto JSON: %v\nBody: %s", err, string(body))
	}
}

// callProcedure invokes one AgentManagerService procedure the way the CLI does:
// a JSON Connect unary POST routed through the full handler chain.
func callProcedure(t *testing.T, router http.Handler, procedure string, msg proto.Message) *httptest.ResponseRecorder {
	t.Helper()
	return callProcedureWith(t, router, procedure, msg, nil)
}

// callProcedureWith is callProcedure with extra request headers (credentials).
func callProcedureWith(t *testing.T, router http.Handler, procedure string, msg proto.Message, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, procedure, bytes.NewReader(encodeProtoJSON(t, msg)))
	req.Header.Set("Content-Type", "application/json")
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	return rr
}

func encodeProtoJSON(t *testing.T, msg proto.Message) []byte {
	t.Helper()
	body, err := protoconv.MarshalJSON(msg)
	if err != nil {
		t.Fatalf("failed to encode proto JSON: %v", err)
	}
	return body
}

// testOwnerCredential and its verifier exist only in disposable HTTP fixtures.
// Requests must opt in explicitly; production verification is never bypassed.
const testOwnerCredential = "fixture-human-owner"

type fixtureOwnerVerifier struct{}

func (fixtureOwnerVerifier) Verify(_ context.Context, token string) (coreidentity.Principal, error) {
	if token != testOwnerCredential {
		return coreidentity.Principal{}, coreidentity.NewFailure(coreidentity.FailureInvalid, coreidentity.SourceScenarioAuthenticator)
	}
	return coreidentity.Principal{
		Kind: coreidentity.ActorHuman, Verified: true, Subject: "fixture-owner",
		Scopes: []string{"agent-manager:write", "agent-manager:supervise"}, ExpiresAt: time.Now().Add(time.Hour),
	}, nil
}

func authenticatedRunTestRequest(body io.Reader) *http.Request {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/runs", body)
	req.Header.Set("Authorization", "Bearer "+testOwnerCredential)
	return req
}

// setupTestHandler creates a handler with SQLite-backed repositories for testing.
func setupTestHandler(t *testing.T) (*Handler, *mux.Router) {
	t.Helper()
	return setupTestHandlerWithRunner(t, runner.NewMockRunner(domain.RunnerTypeClaudeCode))
}

// setupTestHandlerWithRunner lets lifecycle tests control runner completion
// without relying on scheduler timing.
func setupTestHandlerWithRunner(t *testing.T, mock *runner.MockRunner) (*Handler, *mux.Router) {
	t.Helper()
	handler, router, _, _ := setupTestHandlerWithRunnerAndRepos(t, mock)
	return handler, router
}

func setupTestHandlerWithRunnerAndRepos(t *testing.T, mock *runner.MockRunner) (*Handler, *mux.Router, *database.Repositories, event.Store) {
	return setupTestHandlerWithRunnerAndReposOverride(t, mock, nil)
}

func setupTestHandlerWithRunnerAndReposOverride(t *testing.T, mock *runner.MockRunner, beforeOrchestrator func(*database.Repositories)) (*Handler, *mux.Router, *database.Repositories, event.Store) {
	t.Helper()
	repos, eventStore, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	if beforeOrchestrator != nil {
		beforeOrchestrator(repos)
	}

	// Create runner registry with mock runner
	registry := runner.NewRegistry()
	if err := registry.Register(mock); err != nil {
		t.Fatalf("register runner: %v", err)
	}

	// Create orchestrator with dependencies. A DefaultProjectRoot is
	// supplied so handler tests that create tasks without an explicit
	// projectRoot can still reach RunStatusPending — SandboxConfig.Mode
	// is the single source of truth for RunMode, so a default-config
	// run resolves to sandboxed and preflightScopePath needs a project
	// root.
	// This fixture owns its runner selection. Operator catalogs must be free to
	// change their selected subset without making endpoint tests require live
	// alternative runners or silently falling through to another provider.
	catalog := rolepolicy.Catalog{SchemaVersion: rolepolicy.CurrentSchemaVersion, Metadata: rolepolicy.Metadata{CatalogID: "handler-fixture", UpdatedAt: "2026-10-27"}, DefaultRole: "code.default", Roles: map[string]rolepolicy.Role{
		"code.default": {Description: "Endpoint fixture", Intent: "test endpoint contracts", Candidates: []rolepolicy.Candidate{{Runner: mock.Type(), ResourceRole: "code.default"}}},
		"browser.agent": {
			Description: "Browser task endpoint fixture", Intent: "test bounded browser capability flow",
			Candidates:        []rolepolicy.Candidate{{Runner: mock.Type(), ResourceRole: "code.default"}},
			BrowserCandidates: []rolepolicy.BrowserCandidate{{Runner: mock.Type(), ResourceRole: "browser.session"}},
		},
	}}
	catalogBytes, err := json.Marshal(catalog)
	if err != nil {
		t.Fatal(err)
	}
	catalogPath := filepath.Join(t.TempDir(), "role-policy.json")
	if err := os.WriteFile(catalogPath, catalogBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	roleState, err := rolepolicy.NewState(catalogPath, rolepolicy.Requirement{Required: true})
	if err != nil {
		t.Fatalf("load role policy state: %v", err)
	}
	permissionState, err := permissionpolicy.NewState(permissionpolicy.ResolvePath(), permissionpolicy.Requirement{Required: true})
	if err != nil {
		t.Fatalf("load permission policy state: %v", err)
	}
	runStateRoot := t.TempDir()
	orch := orchestration.New(
		repos.Profiles,
		repos.Tasks,
		repos.Runs,
		orchestration.WithConfig(orchestration.OrchestratorConfig{
			DefaultTimeout:     5 * time.Minute,
			MaxConcurrentRuns:  10,
			DefaultProjectRoot: t.TempDir(),
		}),
		orchestration.WithEvents(eventStore),
		orchestration.WithOwnerIdentity(fixtureOwnerVerifier{}),
		orchestration.WithRunners(registry),
		orchestration.WithRunStateRoot(runStateRoot),
		orchestration.WithRolePolicyState(roleState, handlerRoleResolver{}),
		orchestration.WithWorkflowRepository(repos.Workflows),
		orchestration.WithWorkflowExecutionRepository(repos.WorkflowExecutions),
	)
	quiesceRunsBeforeTempCleanup(t, orch, runStateRoot)

	// Create handler
	handler := New(
		orchestration.NewHandlerServices(orch),
		WithRolePolicyState(roleState),
		WithPermissionPolicy(permissionState, permissionpolicy.NewService(permissionState, handlerPermissionProjector{}, nil)),
	)

	// Create router and register routes
	r := mux.NewRouter()
	handler.RegisterRoutes(r)
	connectPath, connectHandler := apiconnect.NewAgentManagerServiceHandler(NewAgentManagerConnectHandler(handler))
	r.PathPrefix(connectPath).Handler(connectHandler)
	r.HandleFunc("/health", handler.Health).Methods("GET")
	r.HandleFunc("/api/v1/health", handler.Health).Methods("GET")

	return handler, r, repos, eventStore
}

func createRunnableTestRun(t *testing.T, router *mux.Router) *pb.Run {
	t.Helper()
	key := "sync-run-" + uuid.NewString()
	profileBody := encodeProtoJSON(t, &apipb.CreateProfileRequest{Profile: &pb.AgentProfile{
		Name:       key,
		ProfileKey: key,
		RoleRef:    "code.default",
	}})
	profileRR := httptest.NewRecorder()
	router.ServeHTTP(profileRR, httptest.NewRequest(http.MethodPost, "/api/v1/profiles", bytes.NewReader(profileBody)))
	if profileRR.Code != http.StatusCreated {
		t.Fatalf("create profile status=%d body=%s", profileRR.Code, profileRR.Body.String())
	}
	var profile apipb.CreateProfileResponse
	decodeProtoJSON(t, profileRR.Body.Bytes(), &profile)

	taskBody := encodeProtoJSON(t, &apipb.CreateTaskRequest{Task: &pb.Task{
		Title: key, Description: "Complete the handler test run.", ScopePath: "src/sync-run",
	}})
	taskRR := httptest.NewRecorder()
	router.ServeHTTP(taskRR, httptest.NewRequest(http.MethodPost, "/api/v1/tasks", bytes.NewReader(taskBody)))
	if taskRR.Code != http.StatusCreated {
		t.Fatalf("create task status=%d body=%s", taskRR.Code, taskRR.Body.String())
	}
	var task apipb.CreateTaskResponse
	decodeProtoJSON(t, taskRR.Body.Bytes(), &task)

	profileID := profile.Profile.GetId()
	runBody := encodeProtoJSON(t, &apipb.CreateRunRequest{TaskId: task.Task.GetId(), AgentProfileId: &profileID})
	runRR := httptest.NewRecorder()
	router.ServeHTTP(runRR, authenticatedRunTestRequest(bytes.NewReader(runBody)))
	if runRR.Code != http.StatusCreated {
		t.Fatalf("create run status=%d body=%s", runRR.Code, runRR.Body.String())
	}
	var run apipb.CreateRunResponse
	decodeProtoJSON(t, runRR.Body.Bytes(), &run)
	return run.Run
}

type handlerRoleResolver struct{}

func (handlerRoleResolver) Resolve(_ context.Context, runnerType domain.RunnerType, role string) (rolepolicy.ResolvedRole, error) {
	return rolepolicy.ResolvedRole{
		Runner: runnerType, Role: role, Model: "test-model", Provenance: rolepolicy.ResourceProvenance{Source: "handler test", ObservedAt: "2026-07-10"},
		Enforcement: rolepolicy.EnforcementPosture{Permissions: "native"}, PolicyPath: "/tmp/test-policy", PolicyDigest: "sha256:0000000000000000000000000000000000000000000000000000000000000000",
	}, nil
}

// handlerPermissionProjector preserves the operator-contract behavior while
// keeping handler tests independent from resource CLIs and native config files.
type handlerPermissionProjector struct{}

func (handlerPermissionProjector) Plan(_ context.Context, request permissionpolicy.ProjectionRequest) (permissionpolicy.ProjectionResult, error) {
	return handlerPermissionProjection(request), nil
}

func (handlerPermissionProjector) Reconcile(_ context.Context, request permissionpolicy.ProjectionRequest, explicitlyAuthorized bool) (permissionpolicy.ProjectionResult, error) {
	if !explicitlyAuthorized {
		return permissionpolicy.ProjectionResult{}, permissionpolicy.ErrAuthorizationRequired
	}
	return handlerPermissionProjection(request), nil
}

func handlerPermissionProjection(request permissionpolicy.ProjectionRequest) permissionpolicy.ProjectionResult {
	return permissionpolicy.ProjectionResult{
		Runner:             request.Runner,
		Scope:              request.Document.Scope,
		DesiredDigest:      "sha256:test",
		DesiredFingerprint: "desired:test",
		LiveFingerprint:    "live:test",
		Enforcement:        permissionpolicy.EnforcementPosture{Permissions: "native"},
		Changes:            []string{},
		NativePaths:        []string{},
	}
}

// =============================================================================
// PROFILE HANDLER TESTS
// =============================================================================
// [REQ:REQ-P0-001] Create Agent Profile
// [REQ:REQ-P0-002] Update Agent Profile

func TestEnsureProfileCreatesReturnsExistingAndUpdates(t *testing.T) {
	_, router := setupTestHandler(t)
	request := func(update bool, name string) *httptest.ResponseRecorder {
		body := encodeProtoJSON(t, &apipb.EnsureProfileRequest{
			ProfileKey:     "ensured-profile",
			Defaults:       &pb.AgentProfile{Name: name, ProfileKey: "ensured-profile", RoleRef: "code.default", MaxTurns: 10},
			UpdateExisting: update,
		})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/profiles/ensure", bytes.NewReader(body))
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		return rr
	}
	first := request(false, "first")
	if first.Code != http.StatusOK {
		t.Fatalf("create status=%d body=%s", first.Code, first.Body.String())
	}
	var created apipb.EnsureProfileResponse
	decodeProtoJSON(t, first.Body.Bytes(), &created)
	if !created.Created || created.Updated || created.Profile.GetName() != "first" {
		t.Fatalf("created response=%+v", &created)
	}
	existing := request(false, "ignored")
	var unchanged apipb.EnsureProfileResponse
	decodeProtoJSON(t, existing.Body.Bytes(), &unchanged)
	if existing.Code != http.StatusOK || unchanged.Created || unchanged.Updated || unchanged.Profile.GetName() != "first" {
		t.Fatalf("existing status=%d response=%+v", existing.Code, &unchanged)
	}
	updated := request(true, "updated")
	var updatedResponse apipb.EnsureProfileResponse
	decodeProtoJSON(t, updated.Body.Bytes(), &updatedResponse)
	if updated.Code != http.StatusOK || !updatedResponse.Updated || updatedResponse.Profile.GetName() != "updated" {
		t.Fatalf("updated status=%d response=%+v", updated.Code, &updatedResponse)
	}
}

func TestProbeRunnerReturnsTypedHealthResultAndRejectsUnknownRunner(t *testing.T) {
	_, router := setupTestHandler(t)
	valid := callProcedure(t, router, apiconnect.AgentManagerServiceProbeRunnerProcedure, &apipb.ProbeRunnerRequest{RunnerType: pb.RunnerType_RUNNER_TYPE_CLAUDE_CODE})
	if valid.Code != http.StatusOK {
		t.Fatalf("probe status=%d body=%s", valid.Code, valid.Body.String())
	}
	var response apipb.ProbeRunnerResponse
	decodeProtoJSON(t, valid.Body.Bytes(), &response)
	if response.GetResult() == nil || !response.GetResult().GetSuccess() {
		t.Fatalf("probe response=%+v", &response)
	}
	invalid := callProcedure(t, router, apiconnect.AgentManagerServiceProbeRunnerProcedure, &apipb.ProbeRunnerRequest{RunnerType: pb.RunnerType_RUNNER_TYPE_UNSPECIFIED})
	if invalid.Code != http.StatusBadRequest {
		t.Fatalf("invalid probe status=%d body=%s", invalid.Code, invalid.Body.String())
	}
}

// content-desk and git-control-tower read runs through the typed client, so the
// procedure must answer the same run the REST route does.
func TestGetRunProcedureReturnsTheRunTheRESTRouteReturns(t *testing.T) {
	_, router := setupTestHandler(t)
	run := createRunnableTestRun(t, router)
	found := callProcedure(t, router, apiconnect.AgentManagerServiceGetRunProcedure, &apipb.GetRunRequest{RunId: run.GetId()})
	if found.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", found.Code, found.Body.String())
	}
	var response apipb.GetRunResponse
	decodeProtoJSON(t, found.Body.Bytes(), &response)
	if response.GetRun().GetId() != run.GetId() {
		t.Fatalf("run=%+v want id %s", response.GetRun(), run.GetId())
	}
	missing := callProcedure(t, router, apiconnect.AgentManagerServiceGetRunProcedure, &apipb.GetRunRequest{RunId: "00000000-0000-4000-8000-000000000000"})
	if missing.Code != http.StatusNotFound {
		t.Fatalf("missing run status=%d body=%s", missing.Code, missing.Body.String())
	}
}

// asset-studio, content-desk and the vrooli-events fixtures address these
// procedures directly, so each must answer what its REST twin answers.
func TestProfileTaskAndRunProceduresMatchTheirRESTTwins(t *testing.T) {
	_, router := setupTestHandler(t)
	key := "procedure-" + uuid.NewString()
	rest := httptest.NewRecorder()
	router.ServeHTTP(rest, httptest.NewRequest(http.MethodPost, "/api/v1/profiles", bytes.NewReader(encodeProtoJSON(t, &apipb.CreateProfileRequest{Profile: &pb.AgentProfile{Name: key, ProfileKey: key, RoleRef: "code.default"}}))))
	var created apipb.CreateProfileResponse
	decodeProtoJSON(t, rest.Body.Bytes(), &created)
	profileID := created.Profile.GetId()

	got := callProcedure(t, router, apiconnect.AgentManagerServiceGetProfileProcedure, &apipb.GetProfileRequest{ProfileId: profileID})
	var profile apipb.GetProfileResponse
	decodeProtoJSON(t, got.Body.Bytes(), &profile)
	if got.Code != http.StatusOK || profile.Profile.GetProfileKey() != key {
		t.Fatalf("GetProfile status=%d body=%s", got.Code, got.Body.String())
	}
	if missing := callProcedure(t, router, apiconnect.AgentManagerServiceGetProfileProcedure, &apipb.GetProfileRequest{ProfileId: uuid.NewString()}); missing.Code != http.StatusNotFound {
		t.Fatalf("missing profile status=%d", missing.Code)
	}
	limit := int32(5)
	listed := callProcedure(t, router, apiconnect.AgentManagerServiceListProfilesProcedure, &apipb.ListProfilesRequest{Limit: &limit})
	var list apipb.ListProfilesResponse
	decodeProtoJSON(t, listed.Body.Bytes(), &list)
	if listed.Code != http.StatusOK || len(list.Profiles) == 0 || list.Total != int32(len(list.Profiles)) {
		t.Fatalf("ListProfiles status=%d body=%s", listed.Code, listed.Body.String())
	}

	taskCall := callProcedure(t, router, apiconnect.AgentManagerServiceCreateTaskProcedure, &apipb.CreateTaskRequest{Task: &pb.Task{Title: key, Description: "Complete the procedure test run.", ScopePath: "src/procedure"}})
	var task apipb.CreateTaskResponse
	decodeProtoJSON(t, taskCall.Body.Bytes(), &task)
	if taskCall.Code != http.StatusOK || task.Task.GetId() == "" {
		t.Fatalf("CreateTask status=%d body=%s", taskCall.Code, taskCall.Body.String())
	}
	if rejected := callProcedure(t, router, apiconnect.AgentManagerServiceCreateTaskProcedure, &apipb.CreateTaskRequest{}); rejected.Code != http.StatusBadRequest {
		t.Fatalf("task-less CreateTask status=%d body=%s", rejected.Code, rejected.Body.String())
	}

	credential := map[string]string{"Authorization": "Bearer " + testOwnerCredential}
	runCall := callProcedureWith(t, router, apiconnect.AgentManagerServiceCreateRunProcedure, &apipb.CreateRunRequest{TaskId: task.Task.GetId(), AgentProfileId: &profileID}, credential)
	var run apipb.CreateRunResponse
	decodeProtoJSON(t, runCall.Body.Bytes(), &run)
	if runCall.Code != http.StatusOK || run.Run.GetId() == "" || run.Run.GetTaskId() != task.Task.GetId() {
		t.Fatalf("CreateRun status=%d body=%s", runCall.Code, runCall.Body.String())
	}
	if noTask := callProcedureWith(t, router, apiconnect.AgentManagerServiceCreateRunProcedure, &apipb.CreateRunRequest{}, credential); noTask.Code != http.StatusBadRequest {
		t.Fatalf("task-less CreateRun status=%d body=%s", noTask.Code, noTask.Body.String())
	}
}

// Admission is path-keyed, so the procedures must be admitted exactly as the
// REST routes they twin: verified agents and anonymous callers alike.
func TestRunCreationProceduresShareTheRouteAdmission(t *testing.T) {
	guarded := AgentOperationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	agent := coreidentity.Principal{Kind: coreidentity.ActorAgent, Subject: "run-1", Verified: true}
	status := func(path string, principal *coreidentity.Principal) int {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		if principal != nil {
			req = req.WithContext(coreidentity.WithPrincipal(req.Context(), *principal))
		}
		rr := httptest.NewRecorder()
		guarded.ServeHTTP(rr, req)
		return rr.Code
	}
	for route, procedure := range map[string]string{
		"/api/v1/runs":  apiconnect.AgentManagerServiceCreateRunProcedure,
		"/api/v1/tasks": apiconnect.AgentManagerServiceCreateTaskProcedure,
	} {
		for name, principal := range map[string]*coreidentity.Principal{"verified agent": &agent, "anonymous": nil} {
			if want, got := status(route, principal), status(procedure, principal); got != want {
				t.Errorf("%s %s: procedure status=%d, route status=%d", procedure, name, got, want)
			}
		}
	}
}

func TestRolePolicyOperatorEndpointsExposeAndValidateActiveCatalog(t *testing.T) {
	_, router := setupTestHandler(t)

	status := callProcedure(t, router, apiconnect.AgentManagerServiceGetRolePolicyStatusProcedure, &apipb.GetRolePolicyStatusRequest{})
	if status.Code != http.StatusOK {
		t.Fatalf("status endpoint=%d body=%s", status.Code, status.Body.String())
	}
	var statusResponse apipb.GetRolePolicyStatusResponse
	decodeProtoJSON(t, status.Body.Bytes(), &statusResponse)
	if !statusResponse.GetStatus().GetReady() || statusResponse.GetStatus().GetActiveDigest() == "" {
		t.Fatalf("status response=%+v", statusResponse.GetStatus())
	}

	// The catalog read is served by both transports (the UI and Test Genie
	// read it over REST); both must project the same active catalog.
	rest := httptest.NewRecorder()
	router.ServeHTTP(rest, httptest.NewRequest(http.MethodGet, "/api/v1/role-policy/catalog", nil))
	rpc := callProcedure(t, router, apiconnect.AgentManagerServiceGetRolePolicyCatalogProcedure, &apipb.GetRolePolicyCatalogRequest{})
	for name, catalog := range map[string]*httptest.ResponseRecorder{"REST": rest, "Connect": rpc} {
		if catalog.Code != http.StatusOK {
			t.Fatalf("%s catalog endpoint=%d body=%s", name, catalog.Code, catalog.Body.String())
		}
		var catalogResponse apipb.GetRolePolicyCatalogResponse
		decodeProtoJSON(t, catalog.Body.Bytes(), &catalogResponse)
		if catalogResponse.GetCatalog() == nil || len(catalogResponse.GetCatalog().GetRoles()) == 0 {
			t.Fatalf("%s catalog response=%+v", name, catalogResponse.GetCatalog())
		}
	}

	validate := callProcedure(t, router, apiconnect.AgentManagerServiceValidateRolePolicyCatalogProcedure, &apipb.ValidateRolePolicyCatalogRequest{})
	if validate.Code != http.StatusOK {
		t.Fatalf("validate status=%d body=%s", validate.Code, validate.Body.String())
	}
	var validateResponse apipb.ValidateRolePolicyCatalogResponse
	decodeProtoJSON(t, validate.Body.Bytes(), &validateResponse)
	if !validateResponse.GetValid() || validateResponse.GetCandidateDigest() == "" {
		t.Fatalf("validate response=%+v", &validateResponse)
	}
	reload := callProcedure(t, router, apiconnect.AgentManagerServiceReloadRolePolicyCatalogProcedure, &apipb.ReloadRolePolicyCatalogRequest{})
	var reloadResponse apipb.ReloadRolePolicyCatalogResponse
	decodeProtoJSON(t, reload.Body.Bytes(), &reloadResponse)
	if !reloadResponse.GetActivated() || !reloadResponse.GetStatus().GetReady() {
		t.Fatalf("reload response=%+v", &reloadResponse)
	}
}

func TestExplainRolePolicyReturnsResolvedProfileSnapshot(t *testing.T) {
	_, router := setupTestHandler(t)
	run := createRunnableTestRun(t, router)
	if run.GetAgentProfileId() == "" {
		t.Fatalf("run is missing agent profile: %+v", run)
	}
	rr := callProcedure(t, router, apiconnect.AgentManagerServiceExplainRolePolicyProcedure, &apipb.ExplainRolePolicyRequest{
		Target: &apipb.ExplainRolePolicyRequest_ProfileId{ProfileId: run.GetAgentProfileId()},
	})
	if rr.Code != http.StatusOK {
		t.Fatalf("explain status=%d body=%s", rr.Code, rr.Body.String())
	}
	var response apipb.ExplainRolePolicyResponse
	decodeProtoJSON(t, rr.Body.Bytes(), &response)
	if response.GetTargetType() != "profile" || response.GetTargetId() != run.GetAgentProfileId() || response.GetSnapshot() == nil || response.GetSnapshot().GetRoleRef() != "code.default" || response.GetSummary() == "" {
		t.Fatalf("explain response=%+v", &response)
	}

	for _, request := range []*apipb.ExplainRolePolicyRequest{
		{},
		{Target: &apipb.ExplainRolePolicyRequest_ProfileId{ProfileId: "not-a-uuid"}},
	} {
		invalid := callProcedure(t, router, apiconnect.AgentManagerServiceExplainRolePolicyProcedure, request)
		if invalid.Code != http.StatusBadRequest {
			t.Fatalf("invalid explain status=%d body=%s", invalid.Code, invalid.Body.String())
		}
	}
}

func TestPermissionPolicyReadOnlyOperatorEndpointsExposeActiveCatalog(t *testing.T) {
	_, router := setupTestHandler(t)

	status := callProcedure(t, router, apiconnect.AgentManagerServiceGetPermissionPolicyStatusProcedure, &apipb.GetPermissionPolicyStatusRequest{})
	if status.Code != http.StatusOK {
		t.Fatalf("status endpoint=%d body=%s", status.Code, status.Body.String())
	}
	var statusResponse apipb.GetPermissionPolicyStatusResponse
	decodeProtoJSON(t, status.Body.Bytes(), &statusResponse)
	if !statusResponse.GetStatus().GetReady() || statusResponse.GetStatus().GetActiveDigest() == "" {
		t.Fatalf("status response=%+v", statusResponse.GetStatus())
	}

	catalog := callProcedure(t, router, apiconnect.AgentManagerServiceGetPermissionPolicyCatalogProcedure, &apipb.GetPermissionPolicyCatalogRequest{})
	if catalog.Code != http.StatusOK {
		t.Fatalf("catalog endpoint=%d body=%s", catalog.Code, catalog.Body.String())
	}
	var catalogResponse apipb.GetPermissionPolicyCatalogResponse
	decodeProtoJSON(t, catalog.Body.Bytes(), &catalogResponse)
	if catalogResponse.GetCatalog() == nil || len(catalogResponse.GetCatalog().GetRules()) == 0 {
		t.Fatalf("catalog response=%+v", catalogResponse.GetCatalog())
	}

	validate := callProcedure(t, router, apiconnect.AgentManagerServiceValidatePermissionPolicyCatalogProcedure, &apipb.ValidatePermissionPolicyCatalogRequest{})
	if validate.Code != http.StatusOK {
		t.Fatalf("validate endpoint=%d body=%s", validate.Code, validate.Body.String())
	}
	var validateResponse apipb.ValidatePermissionPolicyCatalogResponse
	decodeProtoJSON(t, validate.Body.Bytes(), &validateResponse)
	if !validateResponse.GetValid() || validateResponse.GetCandidateDigest() == "" {
		t.Fatalf("validate response=%+v", &validateResponse)
	}

	reload := callProcedure(t, router, apiconnect.AgentManagerServiceReloadPermissionPolicyCatalogProcedure, &apipb.ReloadPermissionPolicyCatalogRequest{})
	if reload.Code != http.StatusOK {
		t.Fatalf("reload endpoint=%d body=%s", reload.Code, reload.Body.String())
	}
	var reloadResponse apipb.ReloadPermissionPolicyCatalogResponse
	decodeProtoJSON(t, reload.Body.Bytes(), &reloadResponse)
	if !reloadResponse.GetActivated() || !reloadResponse.GetStatus().GetReady() {
		t.Fatalf("reload response=%+v", &reloadResponse)
	}
}

func TestPermissionPolicyPlanDoctorAndAuthorizedReconcileUseDeclaredState(t *testing.T) {
	_, router := setupTestHandler(t)

	for name, call := range map[string]*httptest.ResponseRecorder{
		"plan":   callProcedure(t, router, apiconnect.AgentManagerServicePlanPermissionPolicyProcedure, &apipb.PlanPermissionPolicyRequest{}),
		"doctor": callProcedure(t, router, apiconnect.AgentManagerServiceDoctorPermissionPolicyProcedure, &apipb.DoctorPermissionPolicyRequest{}),
	} {
		if call.Code != http.StatusOK {
			t.Fatalf("%s status=%d body=%s", name, call.Code, call.Body.String())
		}
	}

	unauthorized := callProcedure(t, router, apiconnect.AgentManagerServiceReconcilePermissionPolicyProcedure, &apipb.ReconcilePermissionPolicyRequest{})
	if unauthorized.Code != http.StatusBadRequest {
		t.Fatalf("unauthorized reconcile status=%d body=%s", unauthorized.Code, unauthorized.Body.String())
	}
	authorized := callProcedure(t, router, apiconnect.AgentManagerServiceReconcilePermissionPolicyProcedure, &apipb.ReconcilePermissionPolicyRequest{ExplicitlyAuthorized: true})
	if authorized.Code != http.StatusOK {
		t.Fatalf("authorized reconcile status=%d body=%s", authorized.Code, authorized.Body.String())
	}
	var response apipb.ReconcilePermissionPolicyResponse
	decodeProtoJSON(t, authorized.Body.Bytes(), &response)
	if response.GetResult() == nil || !response.GetResult().GetSuccess() || len(response.GetResult().GetResources()) == 0 {
		t.Fatalf("reconcile response=%+v", &response)
	}
}

// TestCreateProfile_Success tests successful profile creation.
// [REQ:REQ-P0-001] Verify profile creation with valid data
func TestHealth_Success(t *testing.T) {
	_, router := setupTestHandler(t)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("expected status %d, got %d", http.StatusOK, rr.Code)
	}

	var result commonpb.HealthResponse
	if err := protoconv.UnmarshalJSON(rr.Body.Bytes(), &result); err != nil {
		t.Fatalf("failed to decode health response: %v", err)
	}

	// Verify required fields per health-api.schema.json
	if result.Status == commonpb.HealthStatus_HEALTH_STATUS_UNSPECIFIED {
		t.Error("health status should not be empty")
	}
	if result.Service != "agent-manager" {
		t.Errorf("expected service 'agent-manager', got '%s'", result.Service)
	}
	if result.Timestamp == "" {
		t.Error("timestamp should not be empty")
	}
	// Readiness should be true for a healthy system
	if !result.Readiness {
		t.Error("expected readiness to be true")
	}
}

// TestHealth_ApiV1Path tests the /api/v1/health endpoint.
// [REQ:REQ-P0-011] Verify both health endpoint paths work
func TestHealth_ApiV1Path(t *testing.T) {
	_, router := setupTestHandler(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Errorf("expected status %d, got %d", http.StatusOK, rr.Code)
	}
}

// =============================================================================
// RUN HANDLER TESTS
// =============================================================================
// [REQ:REQ-P0-004] Run Status Tracking
// [REQ:REQ-P0-005] Run Creation

// TestCreateRun_Success tests successful run creation.
// [REQ:REQ-P0-005] Verify run creation with valid data
func TestRequestIDMiddleware(t *testing.T) {
	_, router := setupTestHandler(t)

	// Test without request ID - should be assigned
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	requestID := rr.Header().Get("X-Request-ID")
	if requestID == "" {
		t.Error("expected X-Request-ID header to be set")
	}

	// Test with existing request ID - should be preserved
	customID := uuid.New().String()
	req = httptest.NewRequest(http.MethodGet, "/health", nil)
	req.Header.Set("X-Request-ID", customID)
	rr = httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Header().Get("X-Request-ID") != customID {
		t.Errorf("expected X-Request-ID to be preserved, got '%s'", rr.Header().Get("X-Request-ID"))
	}
}

// =============================================================================
// ERROR RESPONSE TESTS
// =============================================================================

// TestErrorResponse_Format tests that error responses have proper structure.
func TestErrorResponse_Format(t *testing.T) {
	_, router := setupTestHandler(t)

	// Request non-existent resource
	req := httptest.NewRequest(http.MethodGet, "/api/v1/profiles/"+uuid.New().String(), nil)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)

	if rr.Code != http.StatusNotFound {
		t.Errorf("expected status %d, got %d", http.StatusNotFound, rr.Code)
	}

	var errResp commonpb.ErrorResponse
	if err := protoconv.UnmarshalJSON(rr.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("failed to decode error response: %v", err)
	}

	if errResp.Code == "" {
		t.Error("error response should have code")
	}
	if errResp.Message == "" {
		t.Error("error response should have message")
	}
	if errResp.Details == nil || errResp.Details.Fields["request_id"] == nil {
		t.Error("error response should include request_id")
	}
}

// =============================================================================
// EDGE CASE TESTS - MALFORMED INPUT
// =============================================================================

// TestCreateProfile_MalformedJSON tests profile creation with invalid JSON.

// quiesceRunsBeforeTempCleanup registers a cleanup that runs before the
// fixture's t.TempDir cleanups (cleanups run last-in-first-out). Endpoint
// tests start runs that execute on dispatcher goroutines and keep writing into
// the run-state root, including seeding the run's CODEX_HOME. Removing the
// root while such a run is still active fails the removal with "directory not
// empty" and the goroutine then recreates the files, leaving the directory on
// disk. Waiting for the dispatcher to go idle first makes removal deterministic.
func quiesceRunsBeforeTempCleanup(t *testing.T, orch *orchestration.Orchestrator, runStateRoot string) {
	t.Helper()
	t.Cleanup(func() {
		deadline := time.Now().Add(15 * time.Second)
		for orch.SpawnStats().ActiveCount > 0 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		if active := orch.SpawnStats().ActiveCount; active > 0 {
			t.Errorf("%d run(s) still executing after the test; the run-state root cannot be removed safely", active)
		}
		for _, leak := range hosthome.FindLeaks(runStateRoot, false) {
			t.Errorf("run-scoped Codex credential is not the dummy login: %s", leak)
		}
	})
}
