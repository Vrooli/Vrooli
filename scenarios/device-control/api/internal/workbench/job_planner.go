package workbench

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/localhttp"
	agent "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api/apiconnect"
	domain "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
)

// Agent Manager owns the activated definition, prompt resolution, metering
// and runtime. Source hashes pin the product's exact reviewed declarations.
// A new prompt resolution must still be current and covered by fresh consent.
const (
	plannerOwner   = "device-control"
	plannerKey     = "device-control/prioritize-check"
	plannerSource  = "06715db58c0ca7fd57a239214982d60c74d6edcc83d7f3f372bbcd7e06dccad4"
	plannerProfile = "5267b9f5612774510cb9c23f7e269fc832de284acbf4dbbaa8ded942e9836bc4"
	// The declaration has a $1 ceiling for admission. This narrower execution
	// grant asks to cancel at five cents measured. It is not a reservation.
	meterThreshold int64 = 50_000
)

var priorityRoute = regexp.MustCompile(`^/[a-zA-Z_/-]{0,96}$`)
var plannerDigest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

func priorityReason(focus string) string {
	switch focus {
	case "first_visit":
		return "entry"
	case "key_action":
		return "task"
	case "troubleshooting":
		return "status"
	}
	return ""
}

type plannerPreview struct {
	Digest string   `json:"digest,omitempty"`
	Reason string   `json:"reason,omitempty"`
	Target string   `json:"target"`
	Routes []string `json:"routes"`
}

type plannerReceipt struct {
	Digest      string `json:"digest"`
	ExecutionID string `json:"execution_id,omitempty"`
	Charge      *int64 `json:"charge_micros,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

type priorityPlanner struct {
	client rpc.AgentManagerServiceClient
	digest string
}

// Scope the presented proof independently to each exact Connect method.
// Never exchange the Studio bridge, an owner key or a timer for a service
// credential. The owner re-verifies this human and its own trigger policy.
type plannerTransport struct {
	auth   authn.Config
	human  *http.Request
	origin string
}

func (t plannerTransport) Do(req *http.Request) (*http.Response, error) {
	switch req.URL.Path {
	case rpc.AgentManagerServiceGetWorkflowRevisionProcedure,
		rpc.AgentManagerServiceListProfilesProcedure,
		rpc.AgentManagerServiceStartWorkflowExecutionProcedure,
		rpc.AgentManagerServiceWaitWorkflowExecutionProcedure,
		rpc.AgentManagerServiceGetWorkflowExecutionResultProcedure,
		rpc.AgentManagerServiceCancelWorkflowExecutionProcedure:
	default:
		return nil, authn.ErrCapability
	}
	c, err := t.auth.LocalClientFor(t.human.WithContext(req.Context()), "agent-manager", req.URL.Path, "agent-manager:write", func(context.Context, string) (string, error) { return t.origin, nil })
	if err != nil {
		return nil, err
	}
	return c.Do(req)
}

func (s *service) reviewedPlanner(r *http.Request) (*priorityPlanner, string) {
	// No development namespace may silently cross into the live owner.
	if localhttp.ScenarioNamespace("agent-manager") != "agent-manager" {
		return nil, "planner_isolated"
	}
	p, err := authn.RequireIndependentHuman(r.Context())
	if err != nil || !p.IsVerified() || (p.Source != identity.SourceScenarioAuthenticator && p.Source != identity.SourcePersonalLocal) ||
		(!p.ExpiresAt.IsZero() && !time.Now().Before(p.ExpiresAt)) {
		return nil, "planner_human"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
	defer cancel()
	// The endpoint is resolved from local service discovery only. LocalClientFor
	// refuses remote destinations, ambiguous proofs, and redirections.
	c, err := s.auth.LocalClientFor(r.WithContext(ctx), "agent-manager", rpc.AgentManagerServiceGetWorkflowRevisionProcedure, "agent-manager:write", s.resolveScenario)
	if err != nil {
		if errors.Is(err, authn.ErrHumanRequired) || errors.Is(err, authn.ErrCapability) {
			return nil, "planner_human"
		}
		return nil, "planner_offline"
	}
	client := rpc.NewAgentManagerServiceClient(plannerTransport{s.auth, r, c.BaseURL()}, c.BaseURL(), connect.WithReadMaxBytes(2<<20))
	response, err := client.GetWorkflowRevision(ctx, connect.NewRequest(&agent.GetWorkflowRevisionRequest{Owner: plannerOwner, Key: plannerKey}))
	if err != nil {
		return nil, plannerError(err)
	}
	rev := response.Msg.GetRevision()
	if !rev.GetActive() || rev.PromptStale || rev.Owner != plannerOwner || rev.Key != plannerKey || rev.SourceHash != plannerSource ||
		!plannerDigest.MatchString(rev.Digest) {
		return nil, "planner_revision"
	}
	// The owner may preserve a locally overridden profile when reconciling a
	// declaration. Never use one for an approved text-only prioritization.
	for offset := int32(0); offset < 5000; {
		page, err := client.ListProfiles(ctx, connect.NewRequest(&agent.ListProfilesRequest{Limit: proto.Int32(128), Offset: &offset}))
		if err != nil {
			return nil, plannerError(err)
		}
		for _, profile := range page.Msg.Profiles {
			if profile.GetProfileKey() != plannerKey {
				continue
			}
			box := profile.GetSandboxConfig()
			if profile.OwnerScenario != plannerOwner || profile.LocalOverride || profile.SourceHash != plannerProfile || profile.LastAppliedHash != plannerProfile ||
				profile.RoleRef != "code.cheap" || profile.MaxTurns != 1 || profile.SkipPermissionPrompt || profile.Features != nil || len(profile.AllowedTools) != 0 || len(profile.AllowedPaths) != 0 ||
				len(profile.DeclaredScopes) != 0 || len(profile.ExtraFlags) != 0 || len(profile.SkillPack) != 0 || profile.ToolRestrictionPolicy != "enforced" ||
				profile.NetworkAccess != domain.NetworkAccess_NETWORK_ACCESS_NONE || box.GetMode() != domain.SandboxMode_SANDBOX_MODE_PROTECTED ||
				box.GetNetworkMode() != domain.NetworkAccess_NETWORK_ACCESS_NONE || box.GetWritePolicy() == nil || len(box.WritePolicy.Paths) != 0 ||
				box.GetAutoApply() || box.GetApplyOnFailure() {
				return nil, "planner_revision"
			}
			return &priorityPlanner{client, rev.Digest}, ""
		}
		if !page.Msg.HasMore || len(page.Msg.Profiles) == 0 {
			break
		}
		offset += int32(len(page.Msg.Profiles))
	}
	return nil, "planner_revision"
}

func plannerError(err error) string {
	switch connect.CodeOf(err) {
	case connect.CodePermissionDenied, connect.CodeUnauthenticated:
		return "planner_human"
	case connect.CodeFailedPrecondition, connect.CodeNotFound, connect.CodeUnimplemented:
		return "planner_revision"
	}
	return "planner_offline"
}

func plannerGrant() *domain.WorkflowEngagementGrant {
	return &domain.WorkflowEngagementGrant{MaxTurns: 1, MaxTokens: 12000, MaxChargeMicroUsd: meterThreshold, MaxWallTimeSeconds: 45, MaxNodeAttempts: 1,
		MaxChildren: 1, MaxConcurrency: 1, MaxRecursion: 1, MaxWaitSeconds: 30, MaxRetries: proto.Int32(0)}
}

func priorityInput(focus string, routes []string) (*structpb.Value, error) {
	if priorityReason(focus) == "" || len(routes) < 2 || len(routes) > 8 {
		return nil, invalidAsset
	}
	items := make([]any, len(routes))
	for i, path := range routes {
		if !priorityRoute.MatchString(path) || slices.Contains(routes[:i], path) {
			return nil, invalidAsset
		}
		items[i] = path
	}
	return structpb.NewValue(map[string]any{"packet": map[string]any{"goal": focus, "routes": items}})
}

// Only a one-based position and the reason code may leave the planner.
// No model-produced URL, identifier, text, tool arguments or action is used.
func selectedRoute(out *structpb.Value, focus string, count int) (int, string) {
	fields := out.GetStructValue().GetFields()
	v := fields["result"].GetStructValue().GetFields()
	choice, ok := v["choice"].GetKind().(*structpb.Value_NumberValue)
	if !ok || len(fields) != 1 || len(v) != 2 {
		return -1, ""
	}
	reason := v["reason"].GetStringValue()
	if choice.NumberValue == 0 && reason == "insufficient" {
		return -1, reason
	}
	n := int(choice.NumberValue)
	if n < 1 || n > count || float64(n) != choice.NumberValue || reason != priorityReason(focus) {
		return -1, ""
	}
	return n - 1, reason
}

func (p *priorityPlanner) choose(ctx context.Context, run jobRun, plan jobPlan) (int, *plannerReceipt, string, string) {
	receipt := &plannerReceipt{Digest: p.digest}
	packet, err := priorityInput(run.Spec.Priority, plan.routes)
	if err != nil || ctx.Err() != nil {
		return -1, receipt, "skipped", "source_changed"
	}
	grant := plannerGrant()
	encoded, _ := proto.MarshalOptions{Deterministic: true}.Marshal(grant)
	hash := sha256.Sum256(encoded)
	req := &agent.StartWorkflowExecutionRequest{Owner: plannerOwner, WorkflowKey: plannerKey, DefinitionDigest: p.digest, Input: packet,
		IdempotencyKey: "device-control/priority/" + run.ID, EngagementGrant: grant, GrantDigest: "sha256:" + hex.EncodeToString(hash[:])}
	bound := func(e *domain.WorkflowExecution) bool {
		if e == nil {
			return false
		}
		id, err := uuid.Parse(e.Id)
		return err == nil && id != uuid.Nil && id.String() == e.Id && (receipt.ExecutionID == "" || receipt.ExecutionID == e.Id) &&
			e.Owner == req.Owner && e.WorkflowKey == req.WorkflowKey && e.DefinitionDigest == req.DefinitionDigest && e.IdempotencyKey == req.IdempotencyKey &&
			e.ParentExecutionId == "" && e.GrantDigest == req.GrantDigest && proto.Equal(e.EngagementGrant, req.EngagementGrant)
	}
	started, err := p.client.StartWorkflowExecution(ctx, connect.NewRequest(req))
	if err != nil {
		switch connect.CodeOf(err) {
		case connect.CodePermissionDenied, connect.CodeUnauthenticated, connect.CodeInvalidArgument, connect.CodeFailedPrecondition, connect.CodeNotFound, connect.CodeUnimplemented:
			return -1, receipt, "skipped", plannerError(err)
		}
		return -1, receipt, "unconfirmed", "planner_unknown"
	}
	if !bound(started.Msg.Execution) {
		return -1, receipt, "unconfirmed", "owner_mismatch"
	}
	receipt.ExecutionID = started.Msg.Execution.Id
	waited, err := p.client.WaitWorkflowExecution(ctx, connect.NewRequest(&agent.WaitWorkflowExecutionRequest{ExecutionId: receipt.ExecutionID, TimeoutSeconds: 46}))
	if err != nil || waited.Msg.TimedOut {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		stop, err := p.client.CancelWorkflowExecution(cleanup, connect.NewRequest(&agent.WorkflowExecutionOperationRequest{
			ExecutionId: receipt.ExecutionID, IdempotencyKey: req.IdempotencyKey + "/cancel", Reason: "Device Control review deadline or request interruption"}))
		if err == nil && bound(stop.Msg.Execution) && stop.Msg.Execution.Status == domain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_CANCELLED {
			receipt.recordCharge(stop.Msg.Execution)
			return -1, receipt, "failed", "timeout"
		}
		return -1, receipt, "unconfirmed", "planner_unknown"
	}
	terminal := waited.Msg.Execution
	if !bound(terminal) {
		return -1, receipt, "unconfirmed", "owner_mismatch"
	}
	receipt.recordCharge(terminal)
	switch terminal.Status {
	case domain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_UNSPECIFIED, domain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_PENDING,
		domain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_RUNNING, domain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_WAITING, domain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_CANCELLING:
		return -1, receipt, "unconfirmed", "planner_unknown"
	}
	if terminal.Status != domain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_SUCCEEDED {
		if terminal.Status == domain.WorkflowExecutionStatus_WORKFLOW_EXECUTION_STATUS_BUDGET_EXHAUSTED {
			return -1, receipt, "failed", "planner_budget"
		}
		return -1, receipt, "failed", "planner_failed"
	}
	if receipt.Charge == nil {
		return -1, receipt, "unconfirmed", "planner_accounting"
	}
	if *receipt.Charge > meterThreshold {
		return -1, receipt, "failed", "planner_budget"
	}
	report, err := p.client.GetWorkflowExecutionResult(ctx, connect.NewRequest(&agent.GetWorkflowExecutionResultRequest{ExecutionId: receipt.ExecutionID, ExplicitlyAuthorized: true}))
	if err != nil {
		return -1, receipt, "unconfirmed", "planner_unknown"
	}
	e := report.Msg.Execution
	if !bound(e) || !proto.Equal(e.Input, packet) || !proto.Equal(e.ChargeReceipt, terminal.ChargeReceipt) || e.Status != terminal.Status {
		return -1, receipt, "unconfirmed", "owner_mismatch"
	}
	index, reason := selectedRoute(e.Output, run.Spec.Priority, len(plan.paths))
	receipt.Reason = reason
	if index < 0 {
		if reason == "insufficient" {
			return -1, receipt, "skipped", "planner_abstained"
		}
		return -1, receipt, "failed", "planner_result"
	}
	return index, receipt, "", ""
}

func (receipt *plannerReceipt) recordCharge(e *domain.WorkflowExecution) {
	c := e.GetChargeReceipt()
	if c.GetMeasured() && c.Currency == "USD" && c.AmountMicroUsd != nil && *c.AmountMicroUsd >= 0 && e.GetBudgetUsage().GetAccountingComplete() {
		receipt.Charge = c.AmountMicroUsd
	}
}

type priorityConsent struct {
	Method         string `json:"method"`
	Digest         string `json:"digest"`
	CancelAtMicros int64  `json:"cancel_at_micros"`
}

type dispatchOptions struct {
	skillAvailable bool
	allCases       bool
	planner        *priorityPlanner
}

func (run jobRun) approvedScope(digest string) launch {
	scope := launch{Version: run.Revision, DeviceID: run.Spec.DeviceID}
	if run.Spec.Kind == "browser" {
		scope.Inputs = map[string]string{"source": run.Spec.Source, "workflow": run.Spec.AssetID, "digest": run.Spec.Digest, "version": strconv.Itoa(run.Spec.Version)}
	}
	if run.Spec.Priority != "" {
		scope.Inputs = map[string]string{"priority": run.Spec.Priority, "workflow": digest, "suite": run.Spec.Digest, "workspace": localhttp.ScenarioNamespace(plannerOwner)}
	}
	return scope
}

func (plan jobPlan) target() string {
	if plan.origin != "" || plan.scenario == "" {
		return plan.origin
	}
	return localhttp.ScenarioNamespace(plan.scenario)
}

func (s *service) priorityRun(ctx context.Context, owner string, run jobRun, plan jobPlan, client *priorityPlanner) (string, jobResult) {
	index, receipt, status, reason := client.choose(ctx, run, plan)
	if status != "" {
		return status, jobResult{Planner: receipt, Reason: reason}
	}
	// The model can only choose a position in the signed, original selection.
	// An edit while it was deciding must invalidate even an unchanged case.
	latest, err := s.suitePlan(ctx, owner, run.Spec)
	if err != nil || !slices.Equal(plan.paths, latest.paths) || !slices.Equal(plan.routes, latest.routes) || !slices.Equal(plan.caseDigests, latest.caseDigests) {
		return "skipped", jobResult{Planner: receipt, Reason: "source_changed"}
	}
	if ctx.Err() != nil {
		return "skipped", jobResult{Planner: receipt, Reason: "timeout"}
	}
	latest.paths = []string{plan.paths[index]}
	latest.routes = []string{plan.routes[index]}
	latest.digest = plan.caseDigests[index]
	status, result := s.validation.run(ctx, latest, run.ID)
	result.Planner = receipt
	return status, result
}
