package workbench

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	agent "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
	domain "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
)

func TestPrioritiesMatchOwnerDeclarations(t *testing.T) {
	for name, want := range map[string]string{"prioritize-check.json": plannerSource, "prioritize-check-profile.json": plannerProfile} {
		data, err := os.ReadFile(filepath.Join("../../../.vrooli/agent-manager", name))
		require.NoError(t, err)
		require.Equal(t, want, fmt.Sprintf("%x", sha256.Sum256(data)), "review and reconcile any changed Agent Manager definition")
	}
}

// Only a synthetic per-request human session reaches the disposable loopback
// Connect peer. The peer has no runner, model provider or network credentials.
type plannerFixture struct {
	rpc.UnimplementedAgentManagerServiceHandler
	t                             *testing.T
	mode                          string
	digest                        string
	onWait                        func()
	start                         *agent.StartWorkflowExecutionRequest
	id                            string
	starts, waits, cancels, reads atomic.Int32
}

func (f *plannerFixture) GetWorkflowRevision(_ context.Context, req *connect.Request[agent.GetWorkflowRevisionRequest]) (*connect.Response[agent.GetWorkflowRevisionResponse], error) {
	if req.Msg.GetKey() != plannerKey || req.Msg.GetOwner() != plannerOwner {
		f.t.Error("unexpected workflow")
	}
	f.reads.Add(1)
	return connect.NewResponse(&agent.GetWorkflowRevisionResponse{Revision: &domain.WorkflowRevision{Active: true, Owner: plannerOwner, Key: plannerKey, SourceHash: plannerSource, Digest: f.digest, PromptStale: f.mode == "stale"}}), nil
}
func (f *plannerFixture) ListProfiles(_ context.Context, _ *connect.Request[agent.ListProfilesRequest]) (*connect.Response[agent.ListProfilesResponse], error) {
	profile := &domain.AgentProfile{ProfileKey: plannerKey, OwnerScenario: plannerOwner, SourceHash: plannerProfile, LastAppliedHash: plannerProfile, RoleRef: "code.cheap",
		MaxTurns: 1, ToolRestrictionPolicy: "enforced", NetworkAccess: domain.NetworkAccess_NETWORK_ACCESS_NONE, LocalOverride: f.mode == "override",
		SandboxConfig: &domain.SandboxConfig{Mode: domain.SandboxMode_SANDBOX_MODE_PROTECTED, NetworkMode: domain.NetworkAccess_NETWORK_ACCESS_NONE, WritePolicy: &domain.WorkspaceWritePolicy{}}}
	if f.mode == "browser" {
		profile.Features = &domain.FeatureFlags{EnableBrowser: true}
	}
	if f.mode == "tools" {
		profile.AllowedTools = []string{"shell"}
	}
	return connect.NewResponse(&agent.ListProfilesResponse{Profiles: []*domain.AgentProfile{profile}}), nil
}
func (f *plannerFixture) execution(status domain.WorkflowExecutionStatus) *domain.WorkflowExecution {
	return &domain.WorkflowExecution{Id: f.id, Owner: plannerOwner, WorkflowKey: plannerKey, DefinitionDigest: f.digest, IdempotencyKey: f.start.IdempotencyKey, Status: status,
		GrantDigest: f.start.GrantDigest, EngagementGrant: f.start.EngagementGrant, BudgetUsage: &domain.WorkflowBudgetUsage{Turns: 1, AccountingComplete: true},
		ChargeReceipt: &domain.ChargeReceipt{Currency: "USD", Measured: true, AmountMicroUsd: proto.Int64(348)}}
}
func (f *plannerFixture) StartWorkflowExecution(_ context.Context, req *connect.Request[agent.StartWorkflowExecutionRequest]) (*connect.Response[agent.WorkflowExecutionResponse], error) {
	f.starts.Add(1)
	f.start = req.Msg
	if f.mode == "denied" {
		return nil, connect.NewError(connect.CodePermissionDenied, fmt.Errorf("fixture denial"))
	}
	if f.mode == "lost" {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("lost"))
	}
	run := f.execution(domain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_RUNNING)
	if f.mode == "grant" {
		run.EngagementGrant.MaxChargeMicroUsd++
	}
	return connect.NewResponse(&agent.WorkflowExecutionResponse{Execution: run}), nil
}
func (f *plannerFixture) WaitWorkflowExecution(_ context.Context, req *connect.Request[agent.WaitWorkflowExecutionRequest]) (*connect.Response[agent.WaitWorkflowExecutionResponse], error) {
	f.waits.Add(1)
	if req.Msg.ExecutionId != f.id || req.Msg.TimeoutSeconds != 46 {
		f.t.Error("wrong wait")
	}
	if f.onWait != nil {
		f.onWait()
	}
	run := f.execution(domain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_SUCCEEDED)
	switch f.mode {
	case "unknown":
		run.ChargeReceipt.Measured = false
	case "no-cost":
		run.ChargeReceipt.AmountMicroUsd = nil
	case "budget":
		run.ChargeReceipt.AmountMicroUsd = proto.Int64(meterThreshold + 4)
	case "foreign":
		run.Id = uuid.NewString()
	}
	return connect.NewResponse(&agent.WaitWorkflowExecutionResponse{Execution: run, TimedOut: f.mode == "timeout"}), nil
}
func (f *plannerFixture) CancelWorkflowExecution(_ context.Context, req *connect.Request[agent.WorkflowExecutionOperationRequest]) (*connect.Response[agent.WorkflowExecutionOperationResponse], error) {
	f.cancels.Add(1)
	if req.Msg.ExecutionId != f.id || req.Msg.IdempotencyKey != f.start.IdempotencyKey+"/cancel" {
		f.t.Error("wrong cancellation")
	}
	return connect.NewResponse(&agent.WorkflowExecutionOperationResponse{Execution: f.execution(domain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_CANCELLED)}), nil
}
func (f *plannerFixture) GetWorkflowExecutionResult(_ context.Context, req *connect.Request[agent.GetWorkflowExecutionResultRequest]) (*connect.Response[agent.WorkflowExecutionResponse], error) {
	if req.Msg.ExecutionId != f.id || !req.Msg.ExplicitlyAuthorized {
		f.t.Error("wrong payload authorization")
	}
	run := f.execution(domain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_SUCCEEDED)
	run.Input = f.start.Input
	answer := map[string]any{"choice": 2, "reason": "status"}
	switch f.mode {
	case "other":
		run.Input = structpb.NewStringValue("wrong input")
	case "url":
		answer["url"] = "https://fixture.invalid"
	case "index":
		answer["choice"] = 3
	case "decimal":
		answer["choice"] = 1.5
	case "abstained":
		answer["choice"], answer["reason"] = 0, "insufficient"
	case "wrong-goal":
		answer["reason"] = "task"
	}
	run.Output, _ = structpb.NewValue(map[string]any{"result": answer})
	return connect.NewResponse(&agent.WorkflowExecutionResponse{Execution: run}), nil
}
func (f *plannerFixture) attach(local *jobFixture) {
	const proof = "controlled-timing-fixture"
	local.auth = authn.Config{Providers: []authn.Provider{authn.NewPersonalLocalProviderWithSessionToken(proof, "agent-manager:write", "device-control:write")}}
	prefix, handler := rpc.NewAgentManagerServiceHandler(f)
	router := http.NewServeMux()
	router.Handle(prefix, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Vrooli-Local-Session") != proof || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			http.Error(w, "no proof", 403)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	server := httptest.NewServer(router)
	f.t.Cleanup(server.Close)
	local.resolveScenario = func(ctx context.Context, name string) (string, error) {
		if name != "agent-manager" {
			f.t.Error("wrong owner")
		}
		return server.URL, nil
	}
	app := local.handler
	local.handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if f.mode != "unauthenticated" {
			r.RemoteAddr = "127.0.0.1:3000"
			r.Header.Set("X-Vrooli-Local-Session", proof)
			p, err := local.auth.Authenticate(r.Context(), r)
			if err != nil {
				f.t.Fatalf("synthetic desktop proof: %v", err)
			}
			if f.mode == "agent" {
				p.Kind = identity.ActorAgent
			}
			if f.mode == "bad-proof" {
				r.Header.Set("X-Vrooli-Local-Session", "expired")
			}
			r = r.WithContext(identity.WithPrincipal(r.Context(), p))
		}
		app.ServeHTTP(w, r)
	})
}

func priorityFixture(t *testing.T) (*jobFixture, *plannerFixture, *suiteFixture, jobSpec, string) {
	t.Helper()
	t.Setenv("VROOLI_VARIANT", "")
	f := jobSetup(t)
	planner := &plannerFixture{t: t, digest: "sha256:" + strings.Repeat("a", 64), id: uuid.NewString()}
	planner.attach(f)
	owner := &suiteFixture{t: t}
	owner.attach(f)
	dir := filepath.Join(f.catalog.root, "fixture", "bas", "cases")
	require.NoError(t, os.MkdirAll(dir, 0700))
	for _, name := range []string{"library", "runs"} {
		data := strings.ReplaceAll(localCase, "activity", name)
		require.NoError(t, os.WriteFile(filepath.Join(dir, name+".json"), []byte(data), 0600))
	}
	var catalog catalogSnapshot
	f.request(t, "GET", "catalog", nil, 200, &catalog)
	require.Len(t, catalog.Assets, 2)
	item := suite{Name: "Check local release", Scenario: "fixture", Cases: []string{catalog.Assets[0].ID, catalog.Assets[1].ID}}
	f.request(t, "PUT", "suites", item, 200, &item)
	spec := scheduledAction()
	spec.Name = "Local release"
	spec.Kind, spec.Action, spec.DeviceID, spec.AssetID, spec.Version, spec.Steps, spec.Seconds = "suite", "", "", item.ID, 1, 2, 90
	spec.Priority, spec.SpendMicros = "troubleshooting", meterThreshold
	return f, planner, owner, spec, dir
}

type priorityReview struct {
	Approval approval       `json:"approval"`
	Priority plannerPreview `json:"priority"`
}

func (f *jobFixture) reviewPriority(t *testing.T, run jobRun) priorityReview {
	t.Helper()
	var review priorityReview
	f.request(t, "POST", "job-runs/"+run.ID+"/review", nil, 200, &review)
	require.Equal(t, run.ID, review.Approval.ID)
	require.Equal(t, []string{"/library", "/runs"}, review.Priority.Routes)
	return review
}
func (f *jobFixture) choose(t *testing.T, r priorityReview, c priorityConsent, want int) jobRun {
	t.Helper()
	var item jobRun
	f.request(t, "POST", "job-runs/"+r.Approval.ID+"/decide", map[string]any{"decision": "approve", "approval": r.Approval, "priority": c}, want, &item)
	return item
}

func TestPriorityHumanConsentAndSelectedProof(t *testing.T) {
	f, planner, v, spec, _ := priorityFixture(t)
	saved := f.toggle(t, f.save(t, spec))
	f.clock.Advance(time.Minute)
	require.NoError(t, f.sweep(t.Context()))
	require.Zero(t, planner.reads.Load())
	require.Zero(t, planner.starts.Load())
	run := f.runs(t)[0]
	review := f.reviewPriority(t, run)
	require.Empty(t, review.Priority.Reason)
	require.Equal(t, planner.digest, review.Priority.Digest)
	f.approve(t, review.Approval, true, 428)
	c := priorityConsent{Method: "recommend", Digest: planner.digest}
	f.choose(t, review, c, 428)
	c.CancelAtMicros = meterThreshold
	planner.digest = "sha256:" + strings.Repeat("b", 64)
	f.choose(t, review, c, 409)
	c.Digest = planner.digest
	f.choose(t, review, c, 428)
	planner.mode = "override"
	require.Equal(t, "planner_revision", f.reviewPriority(t, run).Priority.Reason)
	planner.mode = ""
	review = f.reviewPriority(t, run)
	require.Zero(t, planner.starts.Load())
	result := f.choose(t, review, c, 200)
	require.Equal(t, "passed", result.Status)
	require.Equal(t, saved.ID, result.JobID)
	require.Equal(t, []string{"bas/cases/runs.json"}, result.Result.Cases)
	require.Equal(t, result.Result.Cases, v.request.BrowserCaseSelector.CasePaths)
	require.Equal(t, []string{"/runs"}, result.Result.Routes)
	require.Equal(t, "fixture", result.Result.Target)
	require.NotEqual(t, run.Spec.Digest, v.request.BrowserCaseSelector.ObserverDigest)
	require.Equal(t, planner.id, result.Result.Planner.ExecutionID)
	require.Equal(t, int64(348), *result.Result.Planner.Charge)
	require.Equal(t, "status", result.Result.Planner.Reason)
	require.True(t, proto.Equal(plannerGrant(), planner.start.EngagementGrant))
	require.Equal(t, "device-control/priority/"+run.ID, planner.start.IdempotencyKey)
	inputJSON, err := planner.start.Input.MarshalJSON()
	require.NoError(t, err)
	require.JSONEq(t, `{"packet":{"goal":"troubleshooting","routes":["/library","/runs"]}}`, string(inputJSON))
	require.Equal(t, result.ID, f.choose(t, review, c, 200).ID)
	require.Equal(t, int32(1), planner.starts.Load())
	require.Equal(t, int32(1), planner.waits.Load())
	require.Equal(t, 1, v.starts)
	require.Zero(t, f.native.Load()+f.agent.Load())
}

func TestPriorityLocalAlternativeNeverInvokesPlanner(t *testing.T) {
	for _, mode := range []string{"unauthenticated", "agent", "bad-proof", "stale", "override", "browser", "tools", "isolated", "ready"} {
		t.Run(mode, func(t *testing.T) {
			f, p, v, spec, _ := priorityFixture(t)
			p.mode = mode
			if mode == "isolated" {
				t.Setenv("VROOLI_VARIANT", "isolated")
			}
			run := f.trigger(t, f.save(t, spec))
			review := f.reviewPriority(t, run)
			if mode == "ready" {
				require.Empty(t, review.Priority.Reason)
			} else {
				require.NotEmpty(t, review.Priority.Reason)
			}
			if mode == "unauthenticated" || mode == "agent" || mode == "isolated" || mode == "bad-proof" {
				require.Zero(t, p.reads.Load())
			}
			result := f.choose(t, review, priorityConsent{Method: "all", Digest: review.Priority.Digest}, 200)
			require.Equal(t, "passed", result.Status)
			require.Nil(t, result.Result.Planner)
			require.Len(t, result.Result.Cases, 2)
			require.Equal(t, run.Spec.Digest, v.request.BrowserCaseSelector.ObserverDigest)
			require.Zero(t, p.starts.Load())
			require.Equal(t, 1, v.starts)
			require.Zero(t, f.native.Load()+f.agent.Load())
		})
	}
}

func TestPriorityRejectsInvalidOrStaleResults(t *testing.T) {
	for mode, reason := range map[string]string{"abstained": "planner_abstained", "denied": "planner_human", "lost": "planner_unknown", "grant": "owner_mismatch", "foreign": "owner_mismatch", "timeout": "timeout", "unknown": "planner_accounting", "no-cost": "planner_accounting", "budget": "planner_budget", "other": "owner_mismatch", "url": "planner_result", "decimal": "planner_result", "index": "planner_result", "wrong-goal": "planner_result", "edited": "source_changed"} {
		t.Run(mode, func(t *testing.T) {
			f, p, v, spec, dir := priorityFixture(t)
			p.mode = mode
			if mode == "edited" {
				p.onWait = func() {
					if err := os.WriteFile(filepath.Join(dir, "library.json"), []byte(localCase), 0600); err != nil {
						t.Error(err)
					}
				}
			}
			run := f.trigger(t, f.save(t, spec))
			r := f.reviewPriority(t, run)
			result := f.choose(t, r, priorityConsent{Method: "recommend", Digest: r.Priority.Digest, CancelAtMicros: meterThreshold}, 200)
			require.NotEqual(t, "passed", result.Status)
			require.Equal(t, reason, result.Result.Reason)
			require.Zero(t, v.starts)
			if mode == "timeout" {
				require.Equal(t, int32(1), p.cancels.Load())
			}
		})
	}
}

func TestPriorityOnlyOneBoundedLocalChoice(t *testing.T) {
	f, p, _, spec, _ := priorityFixture(t)
	for _, change := range []func(*jobSpec){
		func(j *jobSpec) { j.Approval = monitorMode; j.ApprovalDays = 7 },
		func(j *jobSpec) { j.Seconds = 50 },
		func(j *jobSpec) { j.Priority = "read-anything" },
		func(j *jobSpec) { j.SpendMicros = 0 },
		func(j *jobSpec) { j.SpendMicros++ },
	} {
		invalid := spec
		change(&invalid)
		f.request(t, "PUT", "jobs", map[string]any{"spec": invalid}, 400, nil)
	}
	for _, path := range []string{"/runs?query", "https://elsewhere", "/accounts/13", "/runs", "/other.value", "/a#b"} {
		_, err := priorityInput("first_visit", []string{path, "/runs"})
		require.Error(t, err, path)
	}
	require.Zero(t, p.starts.Load()+p.reads.Load())
}
