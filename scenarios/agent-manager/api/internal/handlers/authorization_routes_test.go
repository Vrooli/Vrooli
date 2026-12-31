package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	validationconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1/scenariovalidationv1connect"

	"agent-manager/internal/domain"
	"agent-manager/internal/orchestration"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/lifecycle"
	"github.com/vrooli/api-core/owneridentity"
	apipb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	apiconnect "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
	measurepb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/measures"
	measureconnect "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/measures/measures_v1connect"
	permissionsv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/permissions/permissionsv1connect"
	commonconnect "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1/commonv1connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
)

func TestUnverifiedLocalGitControlTowerDraftStartFailsOpenToProgrammatic(t *testing.T) {
	input, err := structpb.NewValue(map[string]any{"snapshot_digest": "sha256:fixture"})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name       string
		peer       string
		owner      string
		workflow   string
		path       string
		wantStatus int
	}{
		{name: "staged draft", peer: "127.0.0.1:43122", owner: "git-control-tower", workflow: "git-control-tower/staged-message", path: apiconnect.AgentManagerServiceStartWorkflowExecutionProcedure, wantStatus: http.StatusNoContent},
		{name: "deep staged draft", peer: "[::1]:43122", owner: "git-control-tower", workflow: "git-control-tower/staged-message-deep", path: apiconnect.AgentManagerServiceStartWorkflowExecutionProcedure, wantStatus: http.StatusNoContent},
		{name: "other workflow", peer: "127.0.0.1:43122", owner: "git-control-tower", workflow: "git-control-tower/arbitrary", path: apiconnect.AgentManagerServiceStartWorkflowExecutionProcedure, wantStatus: http.StatusUnauthorized},
		{name: "other owner", peer: "127.0.0.1:43122", owner: "other", workflow: "git-control-tower/staged-message", path: apiconnect.AgentManagerServiceStartWorkflowExecutionProcedure, wantStatus: http.StatusUnauthorized},
		{name: "proxied peer", peer: "192.0.2.10:43122", owner: "git-control-tower", workflow: "git-control-tower/staged-message", path: apiconnect.AgentManagerServiceStartWorkflowExecutionProcedure, wantStatus: http.StatusNoContent},
		{name: "proxied peer other workflow", peer: "192.0.2.10:43122", owner: "git-control-tower", workflow: "git-control-tower/arbitrary", path: apiconnect.AgentManagerServiceStartWorkflowExecutionProcedure, wantStatus: http.StatusUnauthorized},
		{name: "other endpoint", peer: "127.0.0.1:43122", owner: "git-control-tower", workflow: "git-control-tower/staged-message", path: "/agent_manager.v1.AgentManagerService/CancelWorkflowExecution", wantStatus: http.StatusUnauthorized},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			body, err := protojson.Marshal(&apipb.StartWorkflowExecutionRequest{Owner: tc.owner, WorkflowKey: tc.workflow, Input: input, IdempotencyKey: "gct-fixture"})
			if err != nil {
				t.Fatal(err)
			}
			request := httptest.NewRequest(http.MethodPost, tc.path, bytes.NewReader(body))
			request.RemoteAddr = tc.peer
			request.Header.Set("X-Agent-Identity-Token", "unverifiable-agent-proof")
			request.Header.Set("X-Vrooli-Workflow-Initiator", "human")
			reached := false
			handler := AgentOperationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				reached = true
				if r.Header.Get("X-Agent-Identity-Token") != "" || r.Header.Get("X-Vrooli-Workflow-Initiator") != "" {
					t.Errorf("unverified caller claims were forwarded: %v", r.Header)
				}
				if got := workflowInitiator(r.Context(), r.Header.Get("X-Agent-Identity-Token")); got != domain.WorkflowInitiatorProgrammatic {
					t.Errorf("initiator = %q, want programmatic", got)
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != tc.wantStatus || reached != (tc.wantStatus == http.StatusNoContent) {
				t.Fatalf("status=%d reached=%t, want %d", response.Code, reached, tc.wantStatus)
			}
		})
	}
}

func TestUnverifiedAgentShapedGitControlTowerDraftStartFailsOpenToProgrammatic(t *testing.T) {
	body, err := protojson.Marshal(&apipb.StartWorkflowExecutionRequest{
		Owner: "git-control-tower", WorkflowKey: "git-control-tower/staged-message",
		IdempotencyKey: "gct-unverified-agent-fixture", Input: &structpb.Value{Kind: &structpb.Value_StructValue{StructValue: &structpb.Struct{}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, apiconnect.AgentManagerServiceStartWorkflowExecutionProcedure, bytes.NewReader(body))
	request.RemoteAddr = "192.0.2.10:43122"
	request.Header.Set("X-Agent-Identity-Token", "unverifiable-agent-proof")
	request = request.WithContext(identity.WithPrincipal(request.Context(), identity.Principal{Kind: identity.ActorAgent, Subject: "unverified-run", Verified: false}))
	var reached bool
	handler := AgentOperationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		if r.Header.Get("X-Agent-Identity-Token") != "" {
			t.Errorf("unverified agent token was forwarded: %v", r.Header)
		}
		if got := workflowInitiator(r.Context(), r.Header.Get("X-Agent-Identity-Token")); got != domain.WorkflowInitiatorProgrammatic {
			t.Errorf("initiator = %q, want programmatic", got)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if !reached || response.Code != http.StatusNoContent {
		t.Fatalf("status=%d reached=%t, want admission", response.Code, reached)
	}
}

func TestBinaryConnectGitControlTowerDraftStartFailsOpenToProgrammatic(t *testing.T) {
	input, err := structpb.NewValue(map[string]any{"snapshot_digest": "sha256:fixture"})
	if err != nil {
		t.Fatal(err)
	}
	body, err := proto.Marshal(&apipb.StartWorkflowExecutionRequest{
		Owner: "git-control-tower", WorkflowKey: "git-control-tower/staged-message-deep",
		IdempotencyKey: "gct-binary-connect-fixture", Input: input,
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, apiconnect.AgentManagerServiceStartWorkflowExecutionProcedure, bytes.NewReader(body))
	request.RemoteAddr = "192.0.2.10:43122"
	request.Header.Set("Content-Type", "application/proto")
	request.Header.Set("X-Agent-Identity-Token", "unverifiable-agent-proof")
	request = request.WithContext(identity.WithPrincipal(request.Context(), identity.Principal{Kind: identity.ActorAgent, Subject: "unverified-run", Verified: false}))
	reached := false
	handler := AgentOperationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		if r.Header.Get("X-Agent-Identity-Token") != "" {
			t.Errorf("unverified caller token was forwarded: %v", r.Header)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent || !reached {
		t.Fatalf("status=%d reached=%t, want binary Connect draft admission", response.Code, reached)
	}
}

func TestNarrowWorkflowChildCanReadOwningExecutionWithoutManagementScope(t *testing.T) {
	principal := identity.Principal{Kind: identity.ActorAgent, Subject: "child-run", Verified: true, Source: identity.SourceAgentProvenance, Scopes: []string{"git-control-tower:read"}}
	request := httptest.NewRequest(http.MethodPost, apiconnect.AgentManagerServiceGetWorkflowExecutionProcedure, strings.NewReader(`{"executionId":"owning-workflow"}`))
	request = request.WithContext(identity.WithPrincipal(request.Context(), principal))
	passed := false
	h := AgentOperationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { passed = true; w.WriteHeader(http.StatusNoContent) }))
	recorder := httptest.NewRecorder()
	h.ServeHTTP(recorder, request)
	if !passed || recorder.Code != http.StatusNoContent {
		t.Fatalf("read-only child cannot verify its evidence owner: %d", recorder.Code)
	}
}

// Phase 3: the middleware and the CreateRun handler must agree on an anonymous
// create-run via ONE switch read. These assert the SAME anonymous request is
// refused by the middleware when VROOLI_AUTH01_ENFORCE is on and admitted to the
// handler when it is off — the gate no longer silently overrides the switch.
func TestAnonymousCreateRunHonorsTheEnforcementSwitch(t *testing.T) {
	for _, path := range []string{"/api/v1/runs", "/api/v1/tasks"} {
		// Switch OFF: anonymous create-run/task reaches the handler.
		t.Setenv(owneridentity.CreateRunCallerEnforceEnv, "")
		reached := false
		AgentOperationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { reached = true; w.WriteHeader(http.StatusAccepted) })).
			ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, path, nil))
		if !reached {
			t.Fatalf("switch off: anonymous %s did not reach the handler (middleware overrode the switch)", path)
		}
		// Switch ON: the same anonymous request is refused at the middleware.
		t.Setenv(owneridentity.CreateRunCallerEnforceEnv, "true")
		w := httptest.NewRecorder()
		AgentOperationMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			t.Fatalf("switch on: anonymous %s reached the handler", path)
		})).
			ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil))
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("switch on: anonymous %s want 401, got %d", path, w.Code)
		}
	}
}

// A non-create anonymous operation is refused regardless of the switch — the
// reconciliation is scoped to create-run/task, not a blanket anonymous allow.
func TestAnonymousNonCreateOpAlwaysRefused(t *testing.T) {
	for _, enforce := range []string{"", "true"} {
		t.Setenv(owneridentity.CreateRunCallerEnforceEnv, enforce)
		w := httptest.NewRecorder()
		AgentOperationMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			t.Fatalf("anonymous global mutation reached the handler (enforce=%q)", enforce)
		})).
			ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/runs/stop-all", nil))
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("anonymous non-create op want 401 (enforce=%q), got %d", enforce, w.Code)
		}
	}
}

func TestAgentRoutesRetainGlobalManagementBoundary(t *testing.T) {
	for _, interactive := range []bool{false, true} {
		for _, path := range []string{apiconnect.AgentManagerServiceCreateCohortWatchProcedure, "/agent_manager.v1.AgentManagerService/FutureMutation", "/api/v1/runs/stop-all"} {
			p := identity.Principal{Kind: identity.ActorAgent, Subject: "run", Verified: true, Scopes: []string{"agent-manager:write"}}
			if interactive {
				p.Grant = &identity.OperationGrant{}
			}
			r := httptest.NewRequest(http.MethodPost, path, nil)
			r = r.WithContext(identity.WithPrincipal(r.Context(), p))
			w := httptest.NewRecorder()
			AgentOperationMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("agent acquired global mutation") })).ServeHTTP(w, r)
			if w.Code != http.StatusForbidden {
				t.Fatalf("%s: %d", path, w.Code)
			}
		}
	}
}

func TestDeclarationRoutesRequireVerifiedAgentAtIngress(t *testing.T) {
	for _, tc := range []struct {
		name       string
		path       string
		principal  *identity.Principal
		wantStatus int
	}{
		{
			name: "verified agent may validate declarations",
			path: apiconnect.AgentManagerServicePlanScenarioDeclarationsProcedure,
			principal: &identity.Principal{
				Kind: identity.ActorAgent, Subject: "run-1", Verified: true,
				Scopes: []string{"agent-manager:write"},
			},
			wantStatus: http.StatusNoContent,
		},
		{
			name: "unverified agent remains refused",
			path: apiconnect.AgentManagerServicePlanScenarioDeclarationsProcedure,
			principal: &identity.Principal{
				Kind: identity.ActorAgent, Subject: "run-1", Scopes: []string{"agent-manager:write"},
			},
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "anonymous plan remains refused",
			path:       apiconnect.AgentManagerServicePlanScenarioDeclarationsProcedure,
			wantStatus: http.StatusUnauthorized,
		},
		{
			name: "verified agent reaches exact reconciliation authorization",
			path: apiconnect.AgentManagerServiceReconcileScenarioDeclarationsProcedure,
			principal: &identity.Principal{
				Kind: identity.ActorAgent, Subject: "run-1", Verified: true,
				Scopes: []string{"agent-manager:write"},
			},
			wantStatus: http.StatusNoContent,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reached := false
			h := AgentOperationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				reached = true
				w.WriteHeader(http.StatusNoContent)
			}))
			req := httptest.NewRequest(http.MethodPost, tc.path, nil)
			if tc.principal != nil {
				req = req.WithContext(identity.WithPrincipal(req.Context(), *tc.principal))
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != tc.wantStatus || reached != (tc.wantStatus == http.StatusNoContent) {
				t.Fatalf("status=%d reached=%v want status=%d", w.Code, reached, tc.wantStatus)
			}
		})
	}
}

// Applying the shared permission policy is operator-only by default; the host
// switch delegates it to agents without changing the default.
func TestAgentPermissionPolicyApplyIsOperatorOnlyByDefault(t *testing.T) {
	principal := identity.Principal{Kind: identity.ActorAgent, Subject: "run-apply", Verified: true}
	for _, tc := range []struct {
		name       string
		delegate   string
		wantStatus int
	}{
		{"default stays operator-only", "", http.StatusForbidden},
		{"delegated admits the agent", "true", http.StatusNoContent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(AgentPermissionPolicyAgentApplyEnv, tc.delegate)
			reached := false
			h := AgentOperationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				reached = true
				w.WriteHeader(http.StatusNoContent)
			}))
			req := httptest.NewRequest(http.MethodPost, apiconnect.AgentManagerServiceReconcilePermissionPolicyProcedure, strings.NewReader(`{}`))
			req = req.WithContext(identity.WithPrincipal(req.Context(), principal))
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != tc.wantStatus || reached != (tc.wantStatus == http.StatusNoContent) {
				t.Fatalf("status=%d reached=%v want status=%d", w.Code, reached, tc.wantStatus)
			}
		})
	}
}

// Profile reconciliation and orchestration-settings writes are operator-only by
// default; each host switch delegates only its own route, never the other.
func TestAgentControlPlaneWritesAreOperatorOnlyByDefault(t *testing.T) {
	principal := identity.Principal{Kind: identity.ActorAgent, Subject: "run-control", Verified: true}
	for _, tc := range []struct {
		name       string
		method     string
		path       string
		env        string
		delegate   string
		wantStatus int
	}{
		{"profile reconcile default", http.MethodPost, apiconnect.AgentManagerServiceReconcileScenarioProfilesProcedure, AgentProfileReconcileEnv, "", http.StatusForbidden},
		{"profile reconcile delegated", http.MethodPost, apiconnect.AgentManagerServiceReconcileScenarioProfilesProcedure, AgentProfileReconcileEnv, "on", http.StatusNoContent},
		{"profile reconcile REST default", http.MethodPost, "/api/v1/profiles/reconcile-scenario", AgentProfileReconcileEnv, "", http.StatusForbidden},
		{"settings put default", http.MethodPut, "/api/v1/orchestration-settings", AgentOrchestrationSettingsEnv, "", http.StatusForbidden},
		{"settings put delegated", http.MethodPut, "/api/v1/orchestration-settings", AgentOrchestrationSettingsEnv, "yes", http.StatusNoContent},
		{"settings reset default", http.MethodPost, "/api/v1/orchestration-settings/reset", AgentOrchestrationSettingsEnv, "", http.StatusForbidden},
		{"profile switch does not open settings", http.MethodPut, "/api/v1/orchestration-settings", AgentProfileReconcileEnv, "true", http.StatusForbidden},
		{"settings switch does not open profiles", http.MethodPost, "/api/v1/profiles/reconcile-scenario", AgentOrchestrationSettingsEnv, "true", http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(AgentProfileReconcileEnv, "")
			t.Setenv(AgentOrchestrationSettingsEnv, "")
			t.Setenv(tc.env, tc.delegate)
			reached := false
			h := AgentOperationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				reached = true
				w.WriteHeader(http.StatusNoContent)
			}))
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{}`))
			req = req.WithContext(identity.WithPrincipal(req.Context(), principal))
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != tc.wantStatus || reached != (tc.wantStatus == http.StatusNoContent) {
				t.Fatalf("status=%d reached=%v want status=%d", w.Code, reached, tc.wantStatus)
			}
		})
	}
}

func TestPolicyValidationAndPreviewReadsDoNotOpenMutationRoutes(t *testing.T) {
	for _, tc := range []struct {
		name       string
		path       string
		wantStatus int
	}{
		{name: "conformance DescribeProvider", path: validationconnect.ScenarioValidationServiceDescribeProviderProcedure, wantStatus: http.StatusNoContent},
		{name: "conformance ValidateScenario", path: validationconnect.ScenarioValidationServiceValidateScenarioProcedure, wantStatus: http.StatusNoContent},
		{name: "conformance ValidateTarget", path: validationconnect.ScenarioValidationServiceValidateTargetProcedure, wantStatus: http.StatusNoContent},
		{name: "conformance PreviewFix", path: validationconnect.ScenarioValidationServicePreviewFixProcedure, wantStatus: http.StatusForbidden},
		{name: "conformance ApplyFix", path: validationconnect.ScenarioValidationServiceApplyFixProcedure, wantStatus: http.StatusForbidden},
		{name: "role policy explain Connect", path: apiconnect.AgentManagerServiceExplainRolePolicyProcedure, wantStatus: http.StatusNoContent},
		{name: "role policy validate Connect", path: apiconnect.AgentManagerServiceValidateRolePolicyCatalogProcedure, wantStatus: http.StatusNoContent},
		{name: "permission policy validate Connect", path: apiconnect.AgentManagerServiceValidatePermissionPolicyCatalogProcedure, wantStatus: http.StatusNoContent},
		{name: "permission policy plan Connect", path: apiconnect.AgentManagerServicePlanPermissionPolicyProcedure, wantStatus: http.StatusNoContent},
		{name: "permission policy doctor Connect", path: apiconnect.AgentManagerServiceDoctorPermissionPolicyProcedure, wantStatus: http.StatusNoContent},
		{name: "run artifact integrity read Connect", path: apiconnect.AgentManagerServiceVerifyRunArtifactsProcedure, wantStatus: http.StatusNoContent},
		{name: "browser open admission reaches grant owner", path: "/api/v1/browser/authorize-open", wantStatus: http.StatusNoContent},
		{name: "browser caller resolution reaches grant owner", path: "/api/v1/browser/resolve-caller", wantStatus: http.StatusNoContent},
		{name: "browser profile resolution reaches grant owner", path: "/api/v1/browser/resolve-profile", wantStatus: http.StatusNoContent},
		{name: "browser context resolution reaches grant owner", path: "/api/v1/browser/resolve-context", wantStatus: http.StatusNoContent},
		{name: "browser target policy reaches grant owner", path: browserTargetAuthorizePath, wantStatus: http.StatusNoContent},
		{name: "role policy reload Connect stays protected", path: apiconnect.AgentManagerServiceReloadRolePolicyCatalogProcedure, wantStatus: http.StatusForbidden},
		{name: "permission policy reconcile Connect stays protected", path: apiconnect.AgentManagerServiceReconcilePermissionPolicyProcedure, wantStatus: http.StatusForbidden},
		{name: "unknown route stays protected", path: "/api/v1/permission-policy/future", wantStatus: http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reached := false
			principal := identity.Principal{Kind: identity.ActorAgent, Subject: "run-read", Verified: true}
			h := AgentOperationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				reached = true
				w.WriteHeader(http.StatusNoContent)
			}))
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(`{"profile_id":"00000000-0000-4000-8000-000000000001"}`))
			req = req.WithContext(identity.WithPrincipal(req.Context(), principal))
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			wantReached := tc.wantStatus == http.StatusNoContent
			if w.Code != tc.wantStatus || reached != wantReached {
				t.Fatalf("status=%d reached=%v want status=%d", w.Code, reached, tc.wantStatus)
			}
		})
	}
}

func TestBrowserTabConsentRoutesRequireDedicatedDeviceControlServiceRole(t *testing.T) {
	for _, path := range []string{"/api/v1/browser/tab-consent/issue", "/api/v1/browser/tab-consent/verify", "/api/v1/browser/tab-consent/revoke"} {
		for _, tc := range []struct {
			name    string
			kind    identity.ActorKind
			subject string
			scopes  []string
			want    int
		}{
			{name: "dedicated Device Control role", kind: identity.ActorService, subject: BrowserTabConsentBrokerServiceSubject, scopes: []string{BrowserTabConsentBrokerScope}, want: http.StatusNoContent},
			{name: "wrong service scope", kind: identity.ActorService, subject: BrowserTabConsentBrokerServiceSubject, scopes: []string{"agent-manager:write"}, want: http.StatusForbidden},
			{name: "run agent", kind: identity.ActorAgent, subject: "run-1", scopes: []string{"agent-manager:write"}, want: http.StatusForbidden},
			{name: "other service", kind: identity.ActorService, subject: "device-control-agent-manager", scopes: []string{BrowserTabConsentBrokerScope}, want: http.StatusForbidden},
		} {
			t.Run(path+"/"+tc.name, func(t *testing.T) {
				reached := false
				h := AgentOperationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { reached = true; w.WriteHeader(http.StatusNoContent) }))
				req := httptest.NewRequest(http.MethodPost, path, nil)
				principal := identity.Principal{Kind: tc.kind, Subject: tc.subject, Verified: true, Scopes: tc.scopes}
				req = req.WithContext(identity.WithPrincipal(req.Context(), principal))
				response := httptest.NewRecorder()
				h.ServeHTTP(response, req)
				if response.Code != tc.want || reached != (tc.want == http.StatusNoContent) {
					t.Fatalf("status=%d reached=%v want=%d", response.Code, reached, tc.want)
				}
			})
		}
	}
}

func TestOnlyNamedServicesReachTheirExactBrowserEvidenceRoutes(t *testing.T) {
	for _, tc := range []struct {
		name, path, subject string
		kind                identity.ActorKind
		want                int
	}{
		{"Device Control exact grant request", "/api/v1/browser/evidence/authorize/123e4567-e89b-12d3-a456-426614174000", orchestration.BrowserEvidenceServiceSubject, identity.ActorService, http.StatusNoContent},
		{"Device Control exact broker ingest", "/api/v1/browser/evidence/123e4567-e89b-12d3-a456-426614174000", orchestration.BrowserEvidenceServiceSubject, identity.ActorService, http.StatusNoContent},
		{"LPBS exact settlement attestation", "/api/v1/browser/settlement-attestation/123e4567-e89b-12d3-a456-426614174000", browserSettlementAttestationSubject, identity.ActorService, http.StatusNoContent},
		{"LPBS wildcard attestation", "/api/v1/browser/settlement-attestation/*", browserSettlementAttestationSubject, identity.ActorService, http.StatusForbidden},
		{"Device Control cannot call LPBS attestation", "/api/v1/browser/settlement-attestation/123e4567-e89b-12d3-a456-426614174000", orchestration.BrowserEvidenceServiceSubject, identity.ActorService, http.StatusForbidden},
		{"Device Control wildcard", "/api/v1/browser/evidence/authorize/*", orchestration.BrowserEvidenceServiceSubject, identity.ActorService, http.StatusForbidden},
		{"other service", "/api/v1/browser/evidence/authorize/123e4567-e89b-12d3-a456-426614174000", "other-service", identity.ActorService, http.StatusForbidden},
		{"Device Control on run-agent route", "/api/v1/browser/record-evidence", orchestration.BrowserEvidenceServiceSubject, identity.ActorService, http.StatusForbidden},
		{"verified run on self-report route", "/api/v1/browser/record-evidence", "123e4567-e89b-12d3-a456-426614174000", identity.ActorAgent, http.StatusNoContent},
		{"run cannot call Device Control ingest", "/api/v1/browser/evidence/123e4567-e89b-12d3-a456-426614174000", "123e4567-e89b-12d3-a456-426614174000", identity.ActorAgent, http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reached := false
			h := AgentOperationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { reached = true; w.WriteHeader(http.StatusNoContent) }))
			req := httptest.NewRequest(http.MethodPost, tc.path, nil)
			p := identity.Principal{Kind: tc.kind, Subject: tc.subject, Verified: true, Scopes: []string{"agent-manager:write"}}
			req = req.WithContext(identity.WithPrincipal(req.Context(), p))
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != tc.want || reached != (tc.want == http.StatusNoContent) {
				t.Fatalf("status=%d reached=%v want=%d", w.Code, reached, tc.want)
			}
		})
	}
}

func TestAgentRoutesPreserveOwnedLocalLifecycleContract(t *testing.T) {
	h := AgentOperationMiddleware(lifecycle.LoopbackOnly(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })))
	for _, tc := range []struct {
		peer string
		want int
	}{{"127.0.0.1:1234", http.StatusNoContent}, {"192.0.2.1:1234", http.StatusForbidden}} {
		r := httptest.NewRequest(http.MethodPost, commonconnect.LifecycleMaintenanceServicePrepareProcedure, nil)
		r.RemoteAddr = tc.peer
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Fatalf("peer %s: %d", tc.peer, w.Code)
		}
	}
}

func TestLocalIdentityOnlyAttachmentDoesNotRequireAnExistingGrant(t *testing.T) {
	h := AgentOperationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	for _, tc := range []struct {
		peer string
		want int
	}{{"127.0.0.1:1234", http.StatusNoContent}, {"192.0.2.1:1234", http.StatusForbidden}} {
		for _, path := range []string{"/api/v1/runs/attach", apiconnect.AgentManagerServiceAttachRunProcedure} {
			r := httptest.NewRequest(http.MethodPost, path, nil)
			r.RemoteAddr = tc.peer
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Fatalf("path %s peer %s: %d", path, tc.peer, w.Code)
			}
		}
	}
}

func TestConnectDetachRunRequiresMatchingVerifiedSelfIdentity(t *testing.T) {
	runID := uuid.NewString()
	for _, tc := range []struct {
		name       string
		subject    string
		verified   bool
		body       string
		wantStatus int
		wantReach  bool
	}{
		{name: "matching verified identity", subject: runID, verified: true, body: `{"runId":"` + runID + `","reason":"exited"}`, wantStatus: http.StatusNoContent, wantReach: true},
		{name: "different run", subject: uuid.NewString(), verified: true, body: `{"runId":"` + runID + `"}`, wantStatus: http.StatusForbidden},
		{name: "unverified identity", subject: runID, body: `{"runId":"` + runID + `"}`, wantStatus: http.StatusUnauthorized},
		{name: "missing target", subject: runID, verified: true, body: `{}`, wantStatus: http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reached := false
			h := AgentOperationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				reached = true
				body, err := io.ReadAll(r.Body)
				if err != nil || string(body) != tc.body {
					t.Errorf("handler body = %q, %v; want restored %q", body, err, tc.body)
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			r := httptest.NewRequest(http.MethodPost, apiconnect.AgentManagerServiceDetachRunProcedure, strings.NewReader(tc.body))
			r.Header.Set("Content-Type", "application/json")
			r = r.WithContext(identity.WithPrincipal(r.Context(), identity.Principal{Kind: identity.ActorAgent, Subject: tc.subject, Verified: tc.verified}))
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.wantStatus || reached != tc.wantReach {
				t.Fatalf("status=%d reached=%t want status=%d reached=%t body=%s", w.Code, reached, tc.wantStatus, tc.wantReach, w.Body.String())
			}
		})
	}
}

// G2: transcript continuity (import-transcript, external/tombstone) is mounted
// LoopbackOnly — a loopback caller (a co-located web-console) reaches the
// handler; a non-loopback caller is refused. This is the chosen contract:
// web-console holds no agent-manager service credential, and continuity is a
// same-host, zero-authority operation, so the loopback fence is its authority.
func TestTranscriptContinuityIsLoopbackOnly(t *testing.T) {
	h := AgentOperationMiddleware(lifecycle.LoopbackOnly(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusCreated) })))
	for _, path := range []string{"/api/v1/runs/import-transcript", "/api/v1/runs/external/tombstone"} {
		for _, tc := range []struct {
			peer string
			want int
		}{
			{"127.0.0.1:5555", http.StatusCreated},    // positive: loopback import succeeds
			{"192.0.2.10:5555", http.StatusForbidden}, // negative: non-loopback refused
		} {
			r := httptest.NewRequest(http.MethodPost, path, nil)
			r.RemoteAddr = tc.peer
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Fatalf("%s from %s: got %d want %d", path, tc.peer, w.Code, tc.want)
			}
		}
	}
}

// G2 regression: the previous behavior was a hard 401 for an anonymous
// import-transcript (it fell through to "verified operator required"). Confirm
// an anonymous NON-loopback caller is now refused by the loopback fence (403),
// not silently admitted — the fix does not open the endpoint to anyone.
func TestTranscriptContinuityAnonymousNonLoopbackRefused(t *testing.T) {
	reached := false
	h := AgentOperationMiddleware(lifecycle.LoopbackOnly(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true })))
	r := httptest.NewRequest(http.MethodPost, "/api/v1/runs/import-transcript", nil)
	r.RemoteAddr = "203.0.113.7:4444"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if reached {
		t.Fatal("non-loopback anonymous import-transcript reached the handler")
	}
	if w.Code != http.StatusForbidden {
		t.Fatalf("non-loopback anonymous import-transcript want 403, got %d", w.Code)
	}
}

func TestAnonymousQuiesceIsLoopbackOnly(t *testing.T) {
	h := AgentOperationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	for _, tc := range []struct {
		peer string
		want int
	}{{"127.0.0.1:5555", http.StatusNoContent}, {"192.0.2.10:5555", http.StatusForbidden}} {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/runs/quiesce", nil)
		r.RemoteAddr = tc.peer
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Fatalf("anonymous quiesce from %s: got %d, want %d", tc.peer, w.Code, tc.want)
		}
	}
	// The anonymous exception must not spread to adjacent management routes.
	r := httptest.NewRequest(http.MethodPost, "/api/v1/runs/stop-all", nil)
	r.RemoteAddr = "127.0.0.1:5555"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous loopback stop-all: got %d, want %d", w.Code, http.StatusUnauthorized)
	}
}

func TestSignedEventWebhooksReachTheirSignatureCheckWithoutACaller(t *testing.T) {
	for _, path := range []string{ProgramEventWebhookPath, DecisionEventWebhookPath} {
		reached := false
		h := AgentOperationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { reached = true; w.WriteHeader(http.StatusUnauthorized) }))
		r := httptest.NewRequest(http.MethodPost, path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if !reached {
			t.Fatalf("%s: the middleware refused a signed webhook before its handler verified the signature (%d)", path, w.Code)
		}
	}
}

func TestAgentRunsMayRecordEffortBookkeeping(t *testing.T) {
	for _, interactive := range []bool{false, true} {
		for _, path := range []string{apiconnect.AgentManagerServiceRecordEffortSignalProcedure, apiconnect.AgentManagerServiceMarkEffortDecisionRecordedProcedure} {
			p := identity.Principal{Kind: identity.ActorAgent, Subject: "run", Verified: true}
			if interactive {
				p.Grant = &identity.OperationGrant{}
			}
			r := httptest.NewRequest(http.MethodPost, path, nil)
			r = r.WithContext(identity.WithPrincipal(r.Context(), p))
			w := httptest.NewRecorder()
			AgentOperationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })).ServeHTTP(w, r)
			if w.Code != http.StatusNoContent {
				t.Fatalf("%s (interactive=%v): %d", path, interactive, w.Code)
			}
		}
	}
}

func TestInteractiveGrantsReachEffortMetadataHandler(t *testing.T) {
	p := identity.Principal{Kind: identity.ActorAgent, Subject: "run", Verified: true, Scopes: []string{"agent-manager:write"}, Grant: &identity.OperationGrant{}}
	r := httptest.NewRequest(http.MethodPost, apiconnect.AgentManagerServiceReconcileEffortMetadataProcedure, nil)
	r = r.WithContext(identity.WithPrincipal(r.Context(), p))
	reached := false
	AgentOperationMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true })).ServeHTTP(httptest.NewRecorder(), r)
	if !reached {
		t.Fatal("interactive grant could not reach the handler that checks effort.reconcile")
	}
}

func TestDeliveryCommissionReachesItsBoundedOwnerHandler(t *testing.T) {
	ctx := grantContext([]string{"effort.delivery"}, []string{"agent-manager:effort/hub"})
	r := httptest.NewRequest(http.MethodPost, apiconnect.AgentManagerServiceEnrollEffortProcedure, nil).WithContext(ctx)
	reached := false
	AgentOperationMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true })).ServeHTTP(httptest.NewRecorder(), r)
	if !reached {
		t.Fatal("approved delivery call cannot reach its domain authorization check")
	}
}

func TestOrchestratorRoutesReachTheirOwnHandlerChecks(t *testing.T) {
	for _, tc := range []struct {
		path        string
		interactive bool
		want        bool
	}{
		{"/api/v1/tasks", false, true},
		{"/api/v1/tasks", true, true},
		{"/api/v1/runs/wake-by-key", false, true},
		{"/api/v1/runs/wake-by-key", true, true},
	} {
		p := identity.Principal{Kind: identity.ActorAgent, Subject: "run", Verified: true, Scopes: []string{"agent-manager:write"}}
		if tc.interactive {
			p.Grant = &identity.OperationGrant{}
		}
		r := httptest.NewRequest(http.MethodPost, tc.path, nil)
		r = r.WithContext(identity.WithPrincipal(r.Context(), p))
		reached := false
		AgentOperationMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true })).ServeHTTP(httptest.NewRecorder(), r)
		if reached != tc.want {
			t.Fatalf("%s interactive=%v: reached=%v, want %v", tc.path, tc.interactive, reached, tc.want)
		}
	}
}

func TestVerifiedAgentCanWaitForWorkflowExecutionWithoutOpeningMutations(t *testing.T) {
	paths := []string{
		"/api/v1/workflow-executions/{id}/wait",
		"/api/v1/workflow-executions/{id}/advance",
		"/api/v1/workflow-executions/{id}/signals",
		"/api/v1/workflow-executions/{id}/cancel",
		"/api/v1/workflow-executions/{id}/retry",
		"/api/v1/workflow-executions/{id}/resume",
	}
	for _, tc := range []struct {
		name       string
		path       string
		grant      bool
		wantStatus int
	}{
		{name: "wait is an ordinary verified-agent read", path: paths[0], wantStatus: http.StatusNoContent},
		{name: "interactive grant does not open advance", path: paths[1], grant: true, wantStatus: http.StatusForbidden},
		{name: "interactive grant does not open signals", path: paths[2], grant: true, wantStatus: http.StatusForbidden},
		{name: "interactive grant does not open cancel", path: paths[3], grant: true, wantStatus: http.StatusForbidden},
		{name: "interactive grant does not open retry", path: paths[4], grant: true, wantStatus: http.StatusForbidden},
		{name: "interactive grant does not open resume", path: paths[5], grant: true, wantStatus: http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			router := mux.NewRouter()
			router.Handle(tc.path, AgentOperationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusNoContent)
			}))).Methods(http.MethodPost)
			p := identity.Principal{Kind: identity.ActorAgent, Subject: "run-1", Verified: true, Scopes: []string{"agent-manager:write"}}
			if tc.grant {
				p.Grant = &identity.OperationGrant{}
			}
			r := httptest.NewRequest(http.MethodPost, strings.Replace(tc.path, "{id}", "execution-1", 1), nil)
			r = r.WithContext(identity.WithPrincipal(r.Context(), p))
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			if w.Code != tc.wantStatus {
				t.Fatalf("status=%d want %d body=%s", w.Code, tc.wantStatus, w.Body.String())
			}
		})
	}
}

func TestVerifiedAgentCanFenceOnlyGitControlTowerMessageWorkflows(t *testing.T) {
	for _, tc := range []struct {
		name       string
		owner      string
		workflow   string
		wantStatus int
	}{
		{name: "staged message", owner: "git-control-tower", workflow: "git-control-tower/staged-message", wantStatus: http.StatusNoContent},
		{name: "deep staged message", owner: "git-control-tower", workflow: "git-control-tower/staged-message-deep", wantStatus: http.StatusNoContent},
		{name: "other owner", owner: "other", workflow: "git-control-tower/staged-message", wantStatus: http.StatusForbidden},
		{name: "other workflow", owner: "git-control-tower", workflow: "git-control-tower/arbitrary", wantStatus: http.StatusForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body, err := json.Marshal(map[string]string{"owner": tc.owner, "workflowKey": tc.workflow, "idempotencyKey": "fixture", "operationKey": "cancel/fixture"})
			if err != nil {
				t.Fatal(err)
			}
			reached := false
			handler := AgentOperationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				reached = true
				w.WriteHeader(http.StatusNoContent)
			}))
			request := httptest.NewRequest(http.MethodPost, workflowExecutionCancelByKeyPath, bytes.NewReader(body))
			request = request.WithContext(identity.WithPrincipal(request.Context(), identity.Principal{Kind: identity.ActorAgent, Subject: "verified-gct", Verified: true}))
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != tc.wantStatus || reached != (tc.wantStatus == http.StatusNoContent) {
				t.Fatalf("status=%d reached=%t, want %d", response.Code, reached, tc.wantStatus)
			}
		})
	}
}

func TestConversationSearchUsesOrdinaryReadAdmission(t *testing.T) {
	path := "/agent_manager.v1.ConversationSearchService/SearchConversations"
	for _, tc := range []struct {
		name          string
		principal     *identity.Principal
		invalidHeader bool
		want          int
	}{
		{name: "anonymous local read", want: http.StatusNoContent},
		{name: "ordinary read middleware with token", invalidHeader: true, want: http.StatusNoContent},
		{name: "ordinary read middleware with unverified context", principal: &identity.Principal{Kind: identity.ActorAgent, Subject: "run", Scopes: []string{"agent-manager:read"}}, want: http.StatusNoContent},
		{name: "verified identity without read scope", principal: &identity.Principal{Kind: identity.ActorAgent, Subject: "run", Verified: true, Scopes: []string{"other:read"}}, want: http.StatusNoContent},
		{name: "read", principal: &identity.Principal{Kind: identity.ActorAgent, Subject: "run", Verified: true, Scopes: []string{"agent-manager:read"}}, want: http.StatusNoContent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, path, nil)
			if tc.principal != nil {
				req = req.WithContext(identity.WithPrincipal(req.Context(), *tc.principal))
			}
			if tc.invalidHeader {
				req.Header.Set("X-Agent-Identity-Token", "invalid")
			}
			rec := httptest.NewRecorder()
			AgentOperationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })).ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status=%d want=%d", rec.Code, tc.want)
			}
		})
	}
}

// An agent's evidence prune reaches the handler, which turns a real prune into
// an operator decision instead of the middleware's bare global-management 403.
func TestAgentEvidencePruneReachesTheApprovalHandler(t *testing.T) {
	for _, interactive := range []bool{false, true} {
		p := identity.Principal{Kind: identity.ActorAgent, Subject: "run", Verified: true}
		if interactive {
			p.Grant = &identity.OperationGrant{}
		}
		r := httptest.NewRequest(http.MethodPost, "/api/v1/storage/evidence/prune", strings.NewReader(`{"efforts":["x"],"reason":"r"}`))
		r = r.WithContext(identity.WithPrincipal(r.Context(), p))
		reached := false
		w := httptest.NewRecorder()
		AgentOperationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { reached = true; w.WriteHeader(http.StatusAccepted) })).ServeHTTP(w, r)
		if !reached || w.Code != http.StatusAccepted {
			t.Fatalf("interactive=%t: agent evidence prune refused at the middleware: %d %s", interactive, w.Code, w.Body.String())
		}
	}
}

// Every MeasuresService procedure is an agent read. The procedure set is
// enumerated from the generated service descriptor, so a new measure that is
// not admitted fails here instead of returning 403 to agents in production.
func TestEveryMeasuresProcedureIsAgentReadable(t *testing.T) {
	service := measurepb.File_agent_manager_v1_measures_measures_proto.Services().ByName("MeasuresService")
	methods := service.Methods()
	if methods.Len() == 0 {
		t.Fatal("MeasuresService descriptor declares no procedures")
	}
	procedures := []string{measureconnect.MeasuresServiceRunStatusDistributionProcedure, measureconnect.MeasuresServiceRunCostProcedure, "/measures/execute"}
	var operatorOnly []string
	for i := 0; i < methods.Len(); i++ {
		route := "/" + string(service.FullName()) + "/" + string(methods.Get(i).Name())
		if OperatorOnlyMeasureMethods[string(methods.Get(i).Name())] {
			operatorOnly = append(operatorOnly, route)
			continue
		}
		procedures = append(procedures, route)
	}
	if len(operatorOnly) != len(OperatorOnlyMeasureMethods) {
		t.Fatalf("operator-only measure methods %v are not all MeasuresService procedures", OperatorOnlyMeasureMethods)
	}
	agent := identity.Principal{Kind: identity.ActorAgent, Subject: "run", Verified: true, Scopes: []string{"agent-manager:read"}}
	for _, procedure := range procedures {
		req := httptest.NewRequest(http.MethodPost, procedure, nil)
		req = req.WithContext(identity.WithPrincipal(req.Context(), agent))
		rec := httptest.NewRecorder()
		AgentOperationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })).ServeHTTP(rec, req)
		if rec.Code != http.StatusNoContent {
			t.Errorf("%s: status=%d want agent read admission; body=%s", procedure, rec.Code, rec.Body.String())
		}
	}

	// Usage mode writes are operator-only: an agent is refused at the middleware.
	for _, route := range operatorOnly {
		req := httptest.NewRequest(http.MethodPost, route, nil)
		req = req.WithContext(identity.WithPrincipal(req.Context(), agent))
		rec := httptest.NewRecorder()
		AgentOperationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })).ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s: agent status=%d want 403", route, rec.Code)
		}
	}

	// The read-only rule is scoped to the measures service: a mutating RPC in
	// the main service keeps the management boundary.
	req := httptest.NewRequest(http.MethodPost, apiconnect.AgentManagerServicePurgeDataProcedure, nil)
	req = req.WithContext(identity.WithPrincipal(req.Context(), agent))
	rec := httptest.NewRecorder()
	AgentOperationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })).ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("PurgeData status=%d want 403", rec.Code)
	}
}

func TestPermissionProjectionConnectProceduresAreAgentReadable(t *testing.T) {
	procedures := []string{
		permissionsv1connect.PermissionProjectionServiceListPermissionProjectionProcedure,
		permissionsv1connect.PermissionProjectionServiceReadPermissionProjectionProcedure,
	}
	agent := identity.Principal{Kind: identity.ActorAgent, Subject: "run", Owner: "operator", Verified: true}
	for _, procedure := range procedures {
		req := httptest.NewRequest(http.MethodPost, procedure, nil).WithContext(identity.WithPrincipal(context.Background(), agent))
		rec := httptest.NewRecorder()
		AgentOperationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })).ServeHTTP(rec, req)
		if rec.Code != http.StatusNoContent {
			t.Errorf("%s: status=%d want owner-backed agent read admission; body=%s", procedure, rec.Code, rec.Body.String())
		}
	}
}

func TestStopAllAdmitsOnlyAGrantCoveringEveryRun(t *testing.T) {
	serve := func(targets ...string) int {
		grant := &identity.OperationGrant{ID: "g", Approver: "owner", Operations: []string{"agent.manage"}, Targets: targets, ExpiresAt: time.Now().Add(time.Hour)}
		p := identity.Principal{Kind: identity.ActorAgent, Subject: "run", Verified: true, Scopes: []string{"agent-manager:write"}, Grant: grant}
		r := httptest.NewRequest(http.MethodPost, "/api/v1/runs/stop-all", nil)
		r = r.WithContext(identity.WithPrincipal(r.Context(), p))
		w := httptest.NewRecorder()
		AgentOperationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })).ServeHTTP(w, r)
		return w.Code
	}
	if got := serve("agent-manager:run/*"); got != http.StatusNoContent {
		t.Fatalf("all-runs grant got %d, want admitted", got)
	}
	if got := serve("agent-manager:run/" + uuid.NewString()); got != http.StatusForbidden {
		t.Fatalf("one-run grant got %d, want 403", got)
	}
}

func TestVerifiedAgentCanReachConnectContinueRunLineageGuard(t *testing.T) {
	reached := false
	router := mux.NewRouter()
	router.Handle(apiconnect.AgentManagerServiceContinueRunProcedure, AgentOperationMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached = true
		w.WriteHeader(http.StatusNoContent)
	}))).Methods(http.MethodPost)
	request := httptest.NewRequest(http.MethodPost, apiconnect.AgentManagerServiceContinueRunProcedure, nil)
	request = request.WithContext(identity.WithPrincipal(request.Context(), identity.Principal{
		Kind: identity.ActorAgent, Subject: uuid.NewString(), Verified: true, Scopes: []string{"agent-manager:write"},
	}))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent || !reached {
		t.Fatalf("status=%d reached=%t body=%s; expected the existing handler lineage guard to run", response.Code, reached, response.Body.String())
	}
}

// TestAnonymousOwnerGatedOperationNamesTheStepUpSeam pins the server half of the
// operator password step-up: a POST to an owner-gated operation from a caller the
// server cannot identify is a 401 that carries authn.OwnerStepUpHeader, so the
// shared CLI can ask the person at the keyboard for their password once and
// retry instead of dead-ending. The refusal stays a refusal — no principal is
// synthesized and the handler is never reached.
func TestAnonymousOwnerGatedOperationNamesTheStepUpSeam(t *testing.T) {
	reached := false
	handler := AgentOperationMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	request := httptest.NewRequest(http.MethodPost, apiconnect.AgentManagerServiceReconcilePermissionPolicyProcedure, strings.NewReader(`{"explicitlyAuthorized":true}`))
	request.RemoteAddr = "203.0.113.9:4444"
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if reached {
		t.Fatal("an unidentified caller reached an owner-gated handler")
	}
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d want 401", response.Code)
	}
	if got := response.Header().Get(authn.OwnerStepUpHeader); got != authn.OwnerStepUpRequired {
		t.Fatalf("%s=%q want %q", authn.OwnerStepUpHeader, got, authn.OwnerStepUpRequired)
	}
}

// TestUnresolvedAgentTokenNamesTheStepUpSeam covers the other anonymous-refusal
// branch: a shell that forwards an ambient agent identity token the server
// cannot resolve must still be offered the operator password step-up (the step-up
// retry drops the ambient token), instead of dead-ending on "verified agent
// caller required".
func TestUnresolvedAgentTokenNamesTheStepUpSeam(t *testing.T) {
	reached := false
	handler := AgentOperationMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	request := httptest.NewRequest(http.MethodPost, apiconnect.AgentManagerServiceReconcilePermissionPolicyProcedure, strings.NewReader(`{"explicitlyAuthorized":true}`))
	request.RemoteAddr = "203.0.113.9:4444"
	request.Header.Set("X-Agent-Identity-Token", "unresolved-agent-token")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if reached {
		t.Fatal("an unidentified caller reached an owner-gated handler")
	}
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d want 401", response.Code)
	}
	if got := response.Header().Get(authn.OwnerStepUpHeader); got != authn.OwnerStepUpRequired {
		t.Fatalf("%s=%q want %q", authn.OwnerStepUpHeader, got, authn.OwnerStepUpRequired)
	}
}
