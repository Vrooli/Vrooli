package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/browsercapability"
	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration"
	"agent-manager/internal/orchestration/testutil"
	"agent-manager/internal/orchestration/testutil/mocks"
	"agent-manager/internal/rolepolicy"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/cli-core/cliutil"
	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
)

func ordinaryBrowserPolicy(t *testing.T) *rolepolicy.State {
	t.Helper()
	policy, err := rolepolicy.NewState("../../../config/role-policy-catalog.json", rolepolicy.Requirement{Required: true})
	if err != nil {
		t.Fatal(err)
	}
	return policy
}

// Exercise the run, identity, profile and open handlers together. The fixture
// substitutes only the launcher lease observation for this test process.
// It never installs a profile, touches a personal tab or starts a paid runner.
func TestOrdinaryBrowserGrant(t *testing.T) {
	for _, owner := range []string{"web-console-session", "terminal", "desktop-app", "unknown", "scenario-instance"} {
		t.Run(owner, func(t *testing.T) { checkOrdinaryBrowserGrant(t, owner) })
	}
}

func checkOrdinaryBrowserGrant(t *testing.T, owner string) {
	repos, events, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	policy := ordinaryBrowserPolicy(t)
	binding, err := cliutil.ObserveProcessBinding(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	session := ""
	if owner == "web-console-session" {
		session = "5e7ff659-cda1-4cbb-8ae3-02b4b3d433d6"
	}
	proof := orchestration.SessionBindingProofReaderFunc(func(_ context.Context, request orchestration.SessionBindingRequest) (orchestration.SessionBindingProof, error) {
		return orchestration.SessionBindingProof{
			ProofVersion: cliutil.AgentSessionBindingProofVersion, RunID: request.RunID.String(),
			HarnessSessionID: request.HarnessSessionID, LeaseSessionID: request.HarnessSessionID,
			WebConsoleSessionID: session, HarnessKind: request.HarnessKind, OwnerKind: owner, Binding: binding,
		}, nil
	})
	service := orchestration.New(repos.Profiles, repos.Tasks, repos.Runs,
		orchestration.WithEvents(events), orchestration.WithRolePolicyState(policy, handlerRoleResolver{}),
		orchestration.WithIdentitySecret([]byte("fixture-ordinary-web-console")), orchestration.WithSessionBindingProofReader(proof))
	router := mux.NewRouter()
	New(orchestration.NewHandlerServices(service)).RegisterRoutes(router)
	attached, err := service.AttachRun(context.Background(), orchestration.AttachRunRequest{
		HarnessKind: "codex", HarnessSession: "browser-check", WebConsoleSessionID: session, ProcessID: os.Getpid(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if attached.Run.ResolvedConfig != nil {
		t.Fatal("fixture must begin without a custom profile")
	}

	post := func(path, body, receipt string, want int) []byte {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/browser/"+path, strings.NewReader(body))
		req.Header.Set(cliutil.HeaderAgentIdentityToken, attached.Token)
		if receipt != "" {
			req.Header.Set(browserGrantReceiptHeader, receipt)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s returned HTTP %d, want %d", path, w.Code, want)
		}
		return w.Body.Bytes()
	}
	if owner == "unknown" || owner == "scenario-instance" {
		post("resolve-context", "", "", 403)
		return
	}
	var grant struct {
		Receipt           string                       `json:"grant_receipt"`
		IdentityExpiresAt time.Time                    `json:"identity_expires_at"`
		Capability        browsercapability.Capability `json:"capability"`
	}
	if err := json.Unmarshal(post("resolve-context", "", "", 200), &grant); err != nil {
		t.Fatal(err)
	}
	if grant.Capability.SelectedTabBrowser || grant.IdentityExpiresAt.IsZero() {
		t.Fatal("ordinary managed context must not advertise personal content and must include the credential expiry")
	}
	if owner != "web-console-session" {
		post("resolve-context?profile_mode=user_attached", "", "", 403)
	}
	p := grant.Capability.Permissions
	if grant.Receipt == "" || grant.Capability.Mode != browsercapability.ModeManaged ||
		p.ProfileMode != browsercapability.SessionProfileFresh || p.ProfileID != "managed-default" ||
		p.Level != browsercapability.ProfileAct || !p.View || !p.Control || p.AllowHistory || len(p.CredentialRefs) > 0 || len(p.ExtensionIDs) != 2 {
		t.Fatal("ordinary run did not receive isolated, interactive access")
	}
	post("resolve-profile", `{"profile_ref":"managed-default"}`, grant.Receipt, 200)
	for _, url := range []string{"https://example.test/", "http://127.0.0.1:5318/"} {
		var result struct {
			Authorized bool `json:"authorized"`
		}
		body := `{"mode":"managed","profile_id":"managed-default","initial_url":"` + url + `"}`
		if err := json.Unmarshal(post("authorize-open", body, grant.Receipt, 200), &result); err != nil || !result.Authorized {
			t.Fatal("ordinary navigation not authorized")
		}
	}
	post("authorize-open", `{"mode":"user-attached","profile_id":"managed-default","initial_url":"https://example.test/"}`, grant.Receipt, 403)
	post("resolve-profile", `{"profile_ref":"managed-default"}`, "foreign", 403)
	session = "replaced-session"
	post("resolve-context", "", "", 403)
	post("resolve-profile", `{"profile_ref":"managed-default"}`, grant.Receipt, 403)
}

// Start a task-only run using the shipped catalog and real admission, executor,
// storage and identity code. A disposable sandbox provider and mock runner
// stand in for external workspace management and paid model execution.
func TestOrdinaryBrowserGrantFromTaskOnly(t *testing.T) {
	repos, events, cleanup := testutil.SetupTestRepos(t)
	t.Cleanup(cleanup)
	policy := ordinaryBrowserPolicy(t)
	registry := runner.NewRegistry()
	launched := make(chan runner.ExecuteRequest, 1)
	done := make(chan struct{})
	mock := runner.NewMockRunner(domain.RunnerTypeCodex)
	mock.ExecuteFunc = func(ctx context.Context, req runner.ExecuteRequest) (*runner.ExecuteResult, error) {
		launched <- req
		select {
		case <-done:
			return &runner.ExecuteResult{Success: true, Summary: &domain.RunSummary{}}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if err := registry.Register(mock); err != nil {
		t.Fatal(err)
	}
	state := t.TempDir()
	service := orchestration.New(repos.Profiles, repos.Tasks, repos.Runs,
		orchestration.WithEvents(events), orchestration.WithRolePolicyState(policy, handlerRoleResolver{}),
		orchestration.WithIdentitySecret([]byte("ordinary-run-fixture")), orchestration.WithOwnerIdentity(fixtureOwnerVerifier{}),
		orchestration.WithRunners(registry), orchestration.WithRunStateRoot(state),
		orchestration.WithSandbox(mocks.NewFakeSandboxProvider()),
		orchestration.WithConfig(orchestration.OrchestratorConfig{DefaultProjectRoot: t.TempDir(), DefaultTimeout: time.Minute, MaxConcurrentRuns: 1}))
	quiesceRunsBeforeTempCleanup(t, service, state)
	defer close(done)
	router := mux.NewRouter()
	New(orchestration.NewHandlerServices(service), WithRolePolicyState(policy)).RegisterRoutes(router)
	task := encodeProtoJSON(t, &apipb.CreateTaskRequest{Task: &pb.Task{Title: "Inspect the local demo", Description: "Check the local demo in an isolated browser.", ScopePath: "src/"}})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/tasks", bytes.NewReader(task)))
	if response.Code != http.StatusCreated {
		t.Fatalf("task creation failed with HTTP %d", response.Code)
	}
	var created apipb.CreateTaskResponse
	decodeProtoJSON(t, response.Body.Bytes(), &created)

	body := encodeProtoJSON(t, &apipb.CreateRunRequest{TaskId: created.GetTask().GetId()})
	req := authenticatedRunTestRequest(bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	response = httptest.NewRecorder()
	router.ServeHTTP(response, req)
	if response.Code != http.StatusCreated {
		t.Fatalf("run creation failed with HTTP %d", response.Code)
	}
	var result apipb.CreateRunResponse
	decodeProtoJSON(t, response.Body.Bytes(), &result)
	run := result.GetRun()
	if run.GetAgentProfileId() != "" || run.GetResolvedConfig().GetRoleRef() != "code.default" || strings.Contains(run.GetResolvedConfig().GetFeatures().GetBrowserCapabilityJson(), "grantReceipt") {
		t.Fatal("task-only launch did not select a private default browser grant")
	}

	select {
	case launch := <-launched:
		token, receipt := launch.Environment["VROOLI_AGENT_IDENTITY_TOKEN"], launch.Environment["VROOLI_BROWSER_GRANT_RECEIPT"]
		if token == "" || receipt == "" || launch.RunID.String() != run.GetId() {
			t.Fatal("runner did not receive its own identity and browser grant")
		}
		open := httptest.NewRequest(http.MethodPost, "/api/v1/browser/authorize-open", strings.NewReader(`{"mode":"managed","profile_id":"managed-default","initial_url":"http://127.0.0.1:5318/"}`))
		open.Header.Set(cliutil.HeaderAgentIdentityToken, token)
		open.Header.Set(browserGrantReceiptHeader, receipt)
		response = httptest.NewRecorder()
		router.ServeHTTP(response, open)
		var decision struct {
			Authorized bool `json:"authorized"`
		}
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &decision) != nil || !decision.Authorized {
			t.Fatalf("local demo denied for a fresh task-only agent with HTTP %d", response.Code)
		}
	case <-time.After(10 * time.Second):
		stored, err := repos.Runs.Get(t.Context(), uuid.MustParse(run.GetId()))
		if err != nil {
			t.Fatal(err)
		}
		t.Fatalf("runner not launched, status=%s error=%s", stored.Status, stored.ErrorMsg)
	}
}
