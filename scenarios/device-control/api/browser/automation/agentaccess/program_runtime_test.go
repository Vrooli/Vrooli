package agentaccess

import (
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/drivertest"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/engine"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/session"
	"google.golang.org/protobuf/proto"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api/apiconnect"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/capture/captureconnect"
)

func workflowDelegation() (*http.Request, captureVerifierFixture) {
	r := httptest.NewRequest(http.MethodPost, apiconnect.WorkflowsServiceGetWorkflowProcedure, nil)
	r.Header.Set("Authorization", "Bearer service-proof")
	r.Header.Set("X-Agent-Identity-Token", "agent-proof")
	r.Header.Set("X-Vrooli-Browser-Grant-Receipt", "browser-grant")
	return r, captureVerifierFixture{
		acceptToken: "service-proof",
		principal: identity.Principal{
			Verified: true, Kind: identity.ActorService, Subject: "program-runtime-browser-workflows",
			Audience: "scenario-authenticator:device-control", Issuer: "scenario-authenticator",
			Scopes: []string{"device-control:browser-workflows"},
		},
	}
}

func TestProgramRuntimeAdmitsExactWorkflowProceduresWithDistinctProofs(t *testing.T) {
	for _, path := range []string{
		apiconnect.WorkflowsServiceListWorkflowsProcedure, apiconnect.WorkflowsServiceGetWorkflowProcedure,
		apiconnect.WorkflowsServiceCreateWorkflowProcedure, apiconnect.WorkflowsServiceUpdateWorkflowProcedure,
		apiconnect.WorkflowsServiceValidateWorkflowProcedure, apiconnect.WorkflowsServiceExecuteWorkflowProcedure,
		apiconnect.WorkflowsServiceExecuteAdhocWorkflowProcedure, apiconnect.ExecutionsServiceListExecutionsProcedure,
		apiconnect.ExecutionsServiceGetExecutionProcedure, apiconnect.ExecutionsServiceGetExecutionTimelineProcedure,
		apiconnect.ExecutionsServiceStopExecutionProcedure, apiconnect.ExecutionsServiceWaitForExecutionProcedure,
		apiconnect.ExecutionsServiceGetExecutionScreenshotsProcedure,
	} {
		r, v := workflowDelegation()
		r.URL.Path = path
		admitted, err := AdmitProgramRuntime(r, v)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		p, ok := identity.PrincipalFromContext(admitted.Context())
		proof, err := credentialsFromContext(admitted.Context())
		if !ok || p.Subject != v.principal.Subject || err != nil || proof.identityToken != "agent-proof" || proof.grantReceipt != "browser-grant" {
			t.Fatalf("%s: missing delegated proof", path)
		}
		if len(admitted.Header) != 0 || len(r.Header) != 3 || HasBrowserAgentCredentials(r.Context()) {
			t.Fatalf("%s: proofs leaked to subsequent handlers", path)
		}
	}
}

func TestProgramRuntimeDeniesOtherCapabilitiesAndAmbiguousProofs(t *testing.T) {
	for name, alter := range map[string]func(*http.Request, *captureVerifierFixture){
		"capture": func(r *http.Request, _ *captureVerifierFixture) {
			r.URL.Path = captureconnect.CaptureServiceCaptureProcedure
		},
		"workflow deletion": func(r *http.Request, _ *captureVerifierFixture) {
			r.URL.Path = apiconnect.WorkflowsServiceDeleteWorkflowProcedure
		},
		"resume": func(r *http.Request, _ *captureVerifierFixture) {
			r.URL.Path = apiconnect.ExecutionsServiceResumeExecutionProcedure
		},
		"artifact": func(r *http.Request, _ *captureVerifierFixture) { r.URL.Path = "/api/v1/browser/screenshots/file" },
		"prefix":   func(r *http.Request, _ *captureVerifierFixture) { r.URL.Path += "/anything" },
		"encoded path": func(r *http.Request, _ *captureVerifierFixture) {
			r.URL.RawPath = strings.Replace(r.URL.Path, "Get", "%47et", 1)
		},
		"query":          func(r *http.Request, _ *captureVerifierFixture) { r.URL.RawQuery = "x=1" },
		"method":         func(r *http.Request, _ *captureVerifierFixture) { r.Method = http.MethodGet },
		"missing bearer": func(r *http.Request, _ *captureVerifierFixture) { r.Header.Del("Authorization") },
		"duplicate bearer": func(r *http.Request, _ *captureVerifierFixture) {
			r.Header.Add("Authorization", "Bearer service-proof")
		},
		"duplicate identity": func(r *http.Request, _ *captureVerifierFixture) {
			r.Header.Add("X-Agent-Identity-Token", "second-agent")
		},
		"missing grant": func(r *http.Request, _ *captureVerifierFixture) { r.Header.Del("X-Vrooli-Browser-Grant-Receipt") },
		"combined grant": func(r *http.Request, _ *captureVerifierFixture) {
			r.Header.Set("X-Vrooli-Browser-Grant-Receipt", "grant,another")
		},
		"unverified":   func(_ *http.Request, v *captureVerifierFixture) { v.principal.Verified = false },
		"other source": func(_ *http.Request, v *captureVerifierFixture) { v.principal.Subject = "other-browser-workflows" },
		"other role":   func(_ *http.Request, v *captureVerifierFixture) { v.principal = validCapturePrincipal() },
		"mixed scope": func(_ *http.Request, v *captureVerifierFixture) {
			v.principal.Scopes = append(v.principal.Scopes, "device-control:capture")
		},
		"other issuer": func(_ *http.Request, v *captureVerifierFixture) { v.principal.Issuer = "untrusted" },
		"other audience": func(_ *http.Request, v *captureVerifierFixture) {
			v.principal.Audience = "scenario-authenticator:other"
		},
		"bad token": func(_ *http.Request, v *captureVerifierFixture) { v.err = errors.New("private identity failure") },
	} {
		t.Run(name, func(t *testing.T) {
			r, v := workflowDelegation()
			alter(r, &v)
			if admitted, err := AdmitProgramRuntime(r, v); admitted != nil || err != errProgramRuntimeDenied {
				t.Fatalf("admission did not fail closed, err=%v", err)
			}
		})
	}
}

func TestProgramRuntimeCarriesProjectProofThroughAgentManager(t *testing.T) {
	const project = "27c626d3-a397-4549-ba81-da2b5b44f23c"
	r, verifier := workflowDelegation()
	admitted, err := AdmitProgramRuntime(r, verifier)
	if err != nil {
		t.Fatal(err)
	}
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/browser/workflow-scope/authorize" ||
			r.Header.Get("Authorization") != "Bearer device-control-proof" || r.Header.Get("X-Agent-Identity-Token") != "agent-proof" ||
			r.Header.Get("X-Vrooli-Browser-Grant-Receipt") != "browser-grant" {
			t.Error("incorrect service or agent authority")
		}
		var target map[string]string
		if json.NewDecoder(r.Body).Decode(&target) != nil || len(target) != 2 || target["project_id"] != project {
			t.Error("invalid project scope target")
		}
		switch target["operation"] {
		case "browser.workflow.read":
			w.WriteHeader(http.StatusNoContent)
		case "browser.workflow.write":
			w.WriteHeader(http.StatusAccepted)
		default:
			t.Error("invalid operation")
		}
	}))
	defer owner.Close()
	scopes := AgentManagerProjectScopeAuthorizer{RunContext: &AgentManagerRunContext{BaseURL: owner.URL, Client: owner.Client()}, ServiceTokens: browserEvidenceTestTokenSource("device-control-proof")}
	if err := scopes.AuthorizeProjectRead(admitted.Context(), project); err != nil {
		t.Fatal(err)
	}
	if err := scopes.AuthorizeProjectWrite(admitted.Context(), project); err == nil {
		t.Fatal("pending approval must not grant write")
	}
	scopes.ServiceTokens = nil
	if err := scopes.AuthorizeProjectRead(admitted.Context(), project); err == nil {
		t.Fatal("missing Device Control service proof accepted")
	}
}

// This is the ordinary Agent Manager managed-default profile. Its 256 MiB
// budget must be metered by the leased driver, not treated as a refusal.
func TestProgramRuntimeManagedDefaultEnforcesTransferAtSession(t *testing.T) { // [REQ:DVC-P0-020]
	r, verifier := workflowDelegation()
	admitted, err := AdmitProgramRuntime(r, verifier)
	if err != nil {
		t.Fatal(err)
	}
	ctx := admitted.Context()
	const initialURL = "http://127.0.0.1:45123/workspace"
	const limit = 256 << 20
	manager := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Agent-Identity-Token") != "agent-proof" || r.Header.Get("X-Vrooli-Browser-Grant-Receipt") != "browser-grant" {
			t.Error("agent credentials missing")
			http.Error(w, "denied", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/browser/resolve-context":
			_, _ = w.Write([]byte(`{"caller_id":"run:run-1","run_id":"run-1","grant_receipt":"browser-grant","capability":{"enabled":true,"permissions":{"profileId":"managed-default"}}}`))
		case "/api/v1/browser/resolve-caller":
			_, _ = w.Write([]byte(`{"caller_id":"run:run-1","grant_receipt":"browser-grant"}`))
		case "/api/v1/browser/resolve-profile":
			_, _ = w.Write([]byte(`{"status":"active","run_id":"run-1","grant_receipt":"browser-grant","mode":"managed","permission_profile":{"profileId":"managed-default","profileMode":"fresh","level":"act","view":true,"control":true,"allowedOrigins":["http://*","https://*"]},"session_permission_mapping":{"view":true,"control":true,"profile_mode":"fresh"},"budget":{"sessionMinutes":60,"actions":1000,"bytes":268435456},"unsupported_sessionpermission_fields":[]}`))
		case "/api/v1/browser/authorize-open":
			var req map[string]string
			if json.NewDecoder(r.Body).Decode(&req) != nil || req["mode"] != "managed" || req["profile_id"] != "managed-default" || req["initial_url"] != initialURL {
				t.Error("incorrect open request")
			}
			_, _ = w.Write([]byte(`{"authorized":true,"grant_receipt":"browser-grant"}`))
		default:
			t.Errorf("unexpected manager path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer manager.Close()
	executionID := uuid.New()
	var calls, checks atomic.Int32
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("X-Agent-Identity-Token") != "" || r.Header.Get("Authorization") != "" {
			t.Error("agent or service credential sent to driver")
		}
		switch r.URL.Path {
		case "/session/start":
			var req driver.CreateSessionRequest
			if json.NewDecoder(r.Body).Decode(&req) != nil || req.ExecutionID != executionID.String() || req.Options.ReuseMode != "fresh" || req.Options.PermissionProfile == nil || req.Options.PermissionProfile.MaxBytes != limit {
				t.Error("managed driver did not receive a fresh metered profile")
			}
			_ = json.NewEncoder(w).Encode(driver.CreateSessionResponse{SessionID: "managed-run", LeaseID: "private-lease", ActivePageID: "page-1"})
		case "/session/managed-run/status":
			if r.URL.Query().Get("lease_id") != "private-lease" || r.URL.Query().Get("execution_id") != executionID.String() {
				t.Error("wrong transfer meter binding")
			}
			used := limit - 1
			if checks.Add(1) > 1 {
				used = limit
			}
			_ = json.NewEncoder(w).Encode(map[string]int{"transfer_bytes": used, "transfer_errors": 0})
		case "/session/managed-run/run":
			calls.Add(1)
			drivertest.Reply(w, r, &contracts.ProtoStepOutcome{Success: true, FinalUrl: proto.String(initialURL)})
		case "/session/managed-run/close":
			_, _ = w.Write([]byte(`{"success":true}`))
		default:
			t.Errorf("unexpected driver path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer backend.Close()
	client, err := driver.NewClientWithURL(backend.URL)
	if err != nil {
		t.Fatal(err)
	}
	scope := &AgentManagerProjectScopeAuthorizer{RunContext: &AgentManagerRunContext{BaseURL: manager.URL, Client: manager.Client()}, ByteBudgetVerifier: DriverTransferBudget{Client: client}}
	grant, err := scope.AuthorizeWorkflowObservation(ctx, initialURL, 2)
	if err != nil {
		t.Fatal(err)
	}
	eng, err := engine.NewPlaywrightEngineWithSessionManager(session.NewManagerWithClient(client), nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := eng.StartSession(ctx, engine.SessionSpec{ExecutionID: executionID, WorkflowID: uuid.New(), ManagedSession: grant})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := s.Close(ctx); err != nil {
			t.Error(err)
		}
	}()
	open := contracts.CompiledInstruction{Index: 1, NodeID: "open", Action: &actions.ActionDefinition{Type: actions.ActionType_ACTION_TYPE_NAVIGATE, Params: &actions.ActionDefinition_Navigate{Navigate: &actions.NavigateParams{Url: initialURL}}}}
	if result, err := s.Run(ctx, open); err != nil || !result.Success {
		t.Fatalf("default managed browser could not open local scenario: %v", err)
	}
	if _, err := s.Run(ctx, open); err == nil || checks.Load() != 2 || calls.Load() != 1 {
		t.Fatalf("budget boundary accepted: checks=%d actions=%d err=%v", checks.Load(), calls.Load(), err)
	}
}
