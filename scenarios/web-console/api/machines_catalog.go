package main

// machines_catalog.go is the operator-facing fleet surface. It answers the two
// questions a person actually has about another computer — does it answer, and
// what may it do — and owns the join flow so that linking a machine never
// requires opening the control plane's own interface.
//
// It is a projection, not a second authority. Reachability comes from the same
// readiness vocabulary the session launcher renders, permission presets are
// served by the control plane, and the scopes behind a preset are never
// re-derived here. Bridge owner credentials stay on this side of the wire.

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"web-console/internal/errorcontract"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/api-core/scopecatalog"
	"google.golang.org/protobuf/types/known/timestamppb"

	credentialgrantv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/credentialgrant"
	credentialgrantconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/credentialgrant/credentialgrant_v1connect"
	bridgemachinesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/machines"
	onboardv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/onboard"
	pairingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
	applyv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/apply"
	applyconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/apply/applyv1connect"
	operatorinputsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/operatorinputs"
	operatorinputsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/operatorinputs/operatorinputsv1connect"
	readinessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/readiness"
	readinessconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/readiness/readinessv1connect"
	machinesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/machines"
	machinesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/machines/machines_v1connect"
)

// bridgeCallTimeout bounds every control-plane call this surface makes. The
// machines list is rendered on open, so a slow control plane must degrade to a
// stated reason rather than an unbounded spinner.
const bridgeCallTimeout = 3 * time.Second

const onboardingOperatorInputsContractVersion = "1"

type machineRPC struct {
	server *Server
}

func (s *Server) mountMachines() {
	path, handler := machinesconnect.NewMachineServiceHandler(&machineRPC{server: s}, connect.WithInterceptors(errorcontract.ConnectFailureInterceptor(nil)))
	connectx.RegisterServices(s.router, connectx.ServiceMount{Path: path, Handler: handler})
}

// fleet is one consistent read of the control plane: the machines it holds and
// the enrollment state an owner may act on. Both are fetched together because
// the surface renders them together, and a partial read would show a pending
// request with no presets to answer it with.
type fleet struct {
	machines   []*machinesv1.Machine
	requests   []*machinesv1.JoinRequest
	presets    []*machinesv1.PermissionPreset
	state      machinesv1.FleetState
	message    string
	recovery   string
	controlURL string
	consoleURL string
	reachable  bool
	detail     string
}

func (h *machineRPC) List(ctx context.Context, _ *connect.Request[machinesv1.ListRequest]) (*connect.Response[machinesv1.ListResponse], error) {
	view := h.readFleet(ctx)
	return connect.NewResponse(&machinesv1.ListResponse{
		State:          view.state,
		Machines:       view.machines,
		JoinRequests:   view.requests,
		Presets:        view.presets,
		Message:        view.message,
		RecoveryAction: view.recovery,
		ControlPlane: &machinesv1.ControlPlane{
			Reachable:  view.reachable,
			Endpoint:   view.controlURL,
			Detail:     view.detail,
			ConsoleUrl: view.consoleURL,
		},
	}), nil
}

func (h *machineRPC) IssueCode(ctx context.Context, req *connect.Request[machinesv1.IssueCodeRequest]) (*connect.Response[machinesv1.IssueCodeResponse], error) {
	client, _, err := h.client(ctx)
	if err != nil {
		return nil, err
	}
	issued, issueErr := client.IssueCode(ctx, nodereach.CodeRequest{Name: req.Msg.GetLabel()}, bridgeCallTimeout)
	if issueErr != nil {
		return nil, controlPlaneError("issue a join code", issueErr)
	}
	expiresAt := issued.GetExpiresAt()
	var remaining int64
	if expiresAt != nil {
		remaining = int64(time.Until(expiresAt.AsTime()).Seconds())
		if remaining < 0 {
			remaining = 0
		}
	}
	return connect.NewResponse(&machinesv1.IssueCodeResponse{
		Code:             issued.GetCode(),
		ExpiresAt:        expiresAt,
		ExpiresInSeconds: remaining,
	}), nil
}

func (h *machineRPC) Decide(ctx context.Context, req *connect.Request[machinesv1.DecideRequest]) (*connect.Response[machinesv1.DecideResponse], error) {
	client, _, err := h.client(ctx)
	if err != nil {
		return nil, err
	}
	requestID := strings.TrimSpace(req.Msg.GetRequestId())
	if requestID == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("a join request is required"))
	}
	scopes := req.Msg.GetScopes()
	if preset := strings.TrimSpace(req.Msg.GetPreset()); preset != "" {
		resolved, resolveErr := h.scopesForPreset(ctx, client, preset)
		if resolveErr != nil {
			return nil, resolveErr
		}
		scopes = resolved
	}
	nodeID, decideErr := client.Decide(ctx, nodereach.DecideRequest{
		RequestID:         requestID,
		Approve:           req.Msg.GetApprove(),
		Scopes:            scopes,
		ConfirmationWords: req.Msg.GetConfirmationWords(),
	}, bridgeCallTimeout)
	if decideErr != nil {
		return nil, controlPlaneError("answer this join request", decideErr)
	}
	if !req.Msg.GetApprove() {
		return connect.NewResponse(&machinesv1.DecideResponse{Message: "This machine was not linked."}), nil
	}
	return connect.NewResponse(&machinesv1.DecideResponse{
		Machine: h.machineByNodeID(ctx, nodeID),
		Message: "This machine is linked.",
	}), nil
}

func (h *machineRPC) SetGrant(ctx context.Context, req *connect.Request[machinesv1.SetGrantRequest]) (*connect.Response[machinesv1.SetGrantResponse], error) {
	client, _, err := h.client(ctx)
	if err != nil {
		return nil, err
	}
	nodeID, err := nodeIDForMachine(req.Msg.GetMachineId())
	if err != nil {
		return nil, err
	}
	scopes := req.Msg.GetScopes()
	if preset := strings.TrimSpace(req.Msg.GetPreset()); preset != "" {
		resolved, resolveErr := h.scopesForPreset(ctx, client, preset)
		if resolveErr != nil {
			return nil, resolveErr
		}
		scopes = resolved
	}
	node, setErr := client.SetScopes(ctx, nodeID, scopes, bridgeCallTimeout)
	if connect.CodeOf(setErr) == connect.CodeAborted {
		return nil, connect.NewError(connect.CodeAborted, errors.New("machine access changed while saving. Refresh the machine and review its current permissions before trying again"))
	}
	if setErr != nil {
		return nil, controlPlaneError("change what this machine may do", setErr)
	}
	presets := h.presetsOnly(ctx, client)
	return connect.NewResponse(&machinesv1.SetGrantResponse{Machine: h.machineForNode(node, presets)}), nil
}

func (h *machineRPC) Forget(ctx context.Context, req *connect.Request[machinesv1.ForgetRequest]) (*connect.Response[machinesv1.ForgetResponse], error) {
	client, _, err := h.client(ctx)
	if err != nil {
		return nil, err
	}
	nodeID, err := nodeIDForMachine(req.Msg.GetMachineId())
	if err != nil {
		return nil, err
	}
	if forgetErr := client.Forget(ctx, nodeID, bridgeCallTimeout); forgetErr != nil {
		return nil, controlPlaneError("forget this machine", forgetErr)
	}
	return connect.NewResponse(&machinesv1.ForgetResponse{ForgottenMachineId: req.Msg.GetMachineId()}), nil
}

func (h *machineRPC) PreflightOnboarding(ctx context.Context, req *connect.Request[onboardv1.PreflightOnboardingRequest]) (*connect.Response[onboardv1.PreflightOnboardingResponse], error) {
	client, _, err := h.client(ctx)
	if err != nil {
		return nil, err
	}
	result, err := client.PreflightOnboarding(ctx, req.Msg)
	if err != nil {
		return nil, controlPlaneError("preflight onboarding", err)
	}
	return connect.NewResponse(result), nil
}

func (h *machineRPC) StartOnboarding(ctx context.Context, req *connect.Request[onboardv1.StartOnboardingRequest]) (*connect.Response[onboardv1.StartOnboardingResponse], error) {
	client, _, err := h.client(ctx)
	if err != nil {
		return nil, err
	}
	result, err := client.StartOnboarding(ctx, req.Msg)
	if err != nil {
		return nil, controlPlaneError("start onboarding", err)
	}
	return connect.NewResponse(result), nil
}

func (h *machineRPC) GetConfiguration(ctx context.Context, req *connect.Request[machinesv1.GetConfigurationRequest]) (*connect.Response[machinesv1.GetConfigurationResponse], error) {
	client, _, err := h.client(ctx)
	if err != nil {
		return nil, err
	}
	nodeID, err := nodeIDForMachine(req.Msg.GetMachineId())
	if err != nil {
		return nil, err
	}
	callCtx, cancel := context.WithTimeout(ctx, bridgeCallTimeout)
	defer cancel()
	baseURL, err := client.ScenarioURL(callCtx, nodeID, "vrooli-onboarding")
	if err != nil {
		return nil, controlPlaneError("resolve target onboarding endpoint", err)
	}
	onboardingClient := operatorinputsconnect.NewOperatorInputsServiceClient(client.ConnectTransport(callCtx, baseURL), baseURL)
	// The Bridge URL has already selected the remote node. Once the request
	// arrives there, onboarding must treat it as a node-local call; forwarding
	// the remote node id in the body would make the node proxy the request back
	// through Bridge and produce a 502 loop.
	questions, err := onboardingClient.ListOperatorInputs(callCtx, connect.NewRequest(&operatorinputsv1.ListOperatorInputsRequest{Target: "local"}))
	if err != nil {
		return nil, controlPlaneError("read target configuration questions", err)
	}
	if questions == nil || questions.Msg == nil || strings.TrimSpace(questions.Msg.GetContractVersion()) != onboardingOperatorInputsContractVersion {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("target_onboarding_incompatible: the target onboarding API returned an unsupported operator-input contract; refresh or redeploy vrooli-onboarding on the target, then refresh this machine"))
	}
	readinessClient := readinessconnect.NewReadinessServiceClient(client.ConnectTransport(callCtx, baseURL), baseURL)
	readiness, err := readinessClient.GetReadiness(callCtx, connect.NewRequest(&readinessv1.GetReadinessRequest{Target: "local"}))
	if err != nil {
		return nil, controlPlaneError("read target readiness", err)
	}
	response := &machinesv1.GetConfigurationResponse{Questions: questions.Msg, Readiness: readiness.Msg, TargetId: nodeID}
	response.MachineDetail = h.machineDetailForNode(ctx, client, nodeID)
	return connect.NewResponse(response), nil
}

func (h *machineRPC) machineDetailForNode(ctx context.Context, client *nodereach.Client, nodeID string) *bridgemachinesv1.GetMachineResponse {
	machines, err := client.ListMachines(ctx, bridgeCallTimeout)
	if err != nil {
		return nil
	}
	for _, machine := range machines {
		if machine == nil || machine.GetId() == "" {
			continue
		}
		for _, lineage := range machine.GetNodeLineage() {
			if lineage.GetCurrent() && lineage.GetNodeId() == nodeID {
				detail, detailErr := client.GetMachine(ctx, machine.GetId(), bridgeCallTimeout)
				if detailErr == nil {
					return detail
				}
				return nil
			}
		}
	}
	return nil
}

func (h *machineRPC) ResolveConfiguration(ctx context.Context, req *connect.Request[machinesv1.ResolveConfigurationRequest]) (*connect.Response[machinesv1.ResolveConfigurationResponse], error) {
	client, _, err := h.client(ctx)
	if err != nil {
		return nil, err
	}
	nodeID, err := nodeIDForMachine(req.Msg.GetMachineId())
	if err != nil {
		return nil, err
	}
	callCtx, cancel := context.WithTimeout(ctx, bridgeCallTimeout)
	defer cancel()
	baseURL, err := client.ScenarioURL(callCtx, nodeID, "vrooli-onboarding")
	if err != nil {
		return nil, controlPlaneError("resolve target onboarding endpoint", err)
	}
	onboardingClient := operatorinputsconnect.NewOperatorInputsServiceClient(client.ConnectTransport(callCtx, baseURL), baseURL)
	result, err := onboardingClient.ResolveOperatorInputs(callCtx, connect.NewRequest(&operatorinputsv1.ResolveOperatorInputsRequest{
		Target: "local", ExpectedRevision: strings.TrimSpace(req.Msg.GetExpectedRevision()), Answers: req.Msg.GetAnswers(),
	}))
	if err != nil {
		return nil, controlPlaneError("submit target configuration answers", err)
	}
	return connect.NewResponse(&machinesv1.ResolveConfigurationResponse{Result: result.Msg, TargetId: nodeID}), nil
}

func (h *machineRPC) credentialGrantClient(ctx context.Context) (credentialgrantconnect.CredentialGrantServiceClient, error) {
	_, base := bridgeNodeClient(ctx)
	if !base.Available || strings.TrimSpace(base.BaseURL) == "" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("Bridge credentials are not configured"))
	}
	return credentialgrantconnect.NewCredentialGrantServiceClient(authenticatedHTTPClient(base.OwnerToken, base.ReauthToken), base.BaseURL), nil
}

func (h *machineRPC) ListCredentialGrants(ctx context.Context, req *connect.Request[machinesv1.ListCredentialGrantsRequest]) (*connect.Response[credentialgrantv1.ListGrantsResponse], error) {
	client, err := h.credentialGrantClient(ctx)
	if err != nil {
		return nil, err
	}
	nodeID, err := nodeIDForMachine(req.Msg.GetMachineId())
	if err != nil {
		return nil, err
	}
	result, err := client.ListGrants(ctx, connect.NewRequest(&credentialgrantv1.ListGrantsRequest{NodeId: nodeID}))
	if err != nil {
		return nil, controlPlaneError("read credential grants", err)
	}
	return result, nil
}

func (h *machineRPC) CreateCredentialGrant(ctx context.Context, req *connect.Request[credentialgrantv1.CreateGrantRequest]) (*connect.Response[credentialgrantv1.CredentialGrant], error) {
	client, err := h.credentialGrantClient(ctx)
	if err != nil {
		return nil, err
	}
	result, err := client.CreateGrant(ctx, req)
	if err != nil {
		return nil, controlPlaneError("create credential grant", err)
	}
	return result, nil
}

func (h *machineRPC) RevokeCredentialGrant(ctx context.Context, req *connect.Request[credentialgrantv1.RevokeGrantRequest]) (*connect.Response[credentialgrantv1.CredentialGrant], error) {
	client, err := h.credentialGrantClient(ctx)
	if err != nil {
		return nil, err
	}
	result, err := client.RevokeGrant(ctx, req)
	if err != nil {
		return nil, controlPlaneError("revoke credential grant", err)
	}
	return result, nil
}

func (h *machineRPC) AnswerSecret(ctx context.Context, req *connect.Request[credentialgrantv1.AnswerSecretRequest]) (*connect.Response[credentialgrantv1.CredentialGrant], error) {
	client, err := h.credentialGrantClient(ctx)
	if err != nil {
		return nil, err
	}
	result, err := client.AnswerSecret(ctx, req)
	if err != nil {
		return nil, controlPlaneError("deliver secret answer", err)
	}
	return result, nil
}

func (h *machineRPC) ReapplyConfiguration(ctx context.Context, req *connect.Request[machinesv1.ReapplyConfigurationRequest]) (*connect.Response[machinesv1.ReapplyConfigurationResponse], error) {
	client, _, err := h.client(ctx)
	if err != nil {
		return nil, err
	}
	nodeID, err := nodeIDForMachine(req.Msg.GetMachineId())
	if err != nil {
		return nil, err
	}
	baseURL, err := client.ScenarioURL(ctx, nodeID, "vrooli-onboarding")
	if err != nil {
		return nil, controlPlaneError("resolve target onboarding endpoint", err)
	}
	onboardingClient := applyconnect.NewApplyServiceClient(client.ConnectTransport(ctx, baseURL), baseURL)
	plan, err := onboardingClient.GetApplyPlan(ctx, connect.NewRequest(&applyv1.GetApplyPlanRequest{Target: "local"}))
	if err != nil {
		return nil, controlPlaneError("read target configuration apply plan", err)
	}
	if strings.TrimSpace(plan.Msg.GetPlanId()) == "" || strings.TrimSpace(plan.Msg.GetPlanDigest()) == "" || strings.TrimSpace(plan.Msg.GetRevision()) == "" {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("target returned an incomplete apply plan; reload configuration and retry"))
	}
	review, err := onboardingClient.ReviewApply(ctx, connect.NewRequest(&applyv1.ReviewApplyRequest{
		Target: "local", PlanId: plan.Msg.GetPlanId(), PlanDigest: plan.Msg.GetPlanDigest(), ExpectedRevision: plan.Msg.GetRevision(),
	}))
	if err != nil {
		return nil, controlPlaneError("review target configuration apply plan", err)
	}
	result, err := onboardingClient.StartApply(ctx, connect.NewRequest(&applyv1.StartApplyRequest{
		Target: "local", PlanId: review.Msg.GetPlanId(), PlanDigest: review.Msg.GetPlanDigest(), ExpectedRevision: review.Msg.GetRevision(),
		ConsentReceiptId: review.Msg.GetConsentReceiptId(), IdempotencyKey: "web-console:" + nodeID + ":" + plan.Msg.GetPlanDigest(),
	}))
	if err != nil {
		return nil, controlPlaneError("re-apply target configuration", err)
	}
	return connect.NewResponse(&machinesv1.ReapplyConfigurationResponse{Result: result.Msg, TargetId: nodeID}), nil
}

func (h *machineRPC) GetConfigurationApplyStatus(ctx context.Context, req *connect.Request[machinesv1.GetConfigurationApplyStatusRequest]) (*connect.Response[applyv1.GetApplyRunResponse], error) {
	client, _, err := h.client(ctx)
	if err != nil {
		return nil, err
	}
	nodeID, err := nodeIDForMachine(req.Msg.GetMachineId())
	if err != nil {
		return nil, err
	}
	runID := strings.TrimSpace(req.Msg.GetRunId())
	if runID == "" || strings.ContainsAny(runID, "/\\") {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("a valid apply run id is required"))
	}
	baseURL, err := client.ScenarioURL(ctx, nodeID, "vrooli-onboarding")
	if err != nil {
		return nil, controlPlaneError("resolve target onboarding endpoint", err)
	}
	onboardingClient := applyconnect.NewApplyServiceClient(client.ConnectTransport(ctx, baseURL), baseURL)
	result, err := onboardingClient.GetApplyRun(ctx, connect.NewRequest(&applyv1.GetApplyRunRequest{Target: "local", RunId: runID}))
	if err != nil {
		return nil, controlPlaneError("read configuration apply status", err)
	}
	return connect.NewResponse(result.Msg), nil
}

func (h *machineRPC) GetOnboarding(ctx context.Context, req *connect.Request[onboardv1.GetOnboardingRequest]) (*connect.Response[onboardv1.GetOnboardingResponse], error) {
	client, _, err := h.client(ctx)
	if err != nil {
		return nil, err
	}
	result, err := client.GetOnboarding(ctx, req.Msg)
	if err != nil {
		return nil, controlPlaneError("get onboarding", err)
	}
	return connect.NewResponse(result), nil
}

func (h *machineRPC) WaitOnboarding(ctx context.Context, req *connect.Request[onboardv1.WaitOnboardingRequest]) (*connect.Response[onboardv1.WaitOnboardingResponse], error) {
	client, _, err := h.client(ctx)
	if err != nil {
		return nil, err
	}
	result, err := client.WaitOnboarding(ctx, req.Msg)
	if err != nil {
		return nil, controlPlaneError("wait for onboarding", err)
	}
	return connect.NewResponse(result), nil
}

func (h *machineRPC) CancelOnboarding(ctx context.Context, req *connect.Request[onboardv1.CancelOnboardingRequest]) (*connect.Response[onboardv1.CancelOnboardingResponse], error) {
	client, _, err := h.client(ctx)
	if err != nil {
		return nil, err
	}
	result, err := client.CancelOnboarding(ctx, req.Msg)
	if err != nil {
		return nil, controlPlaneError("cancel onboarding", err)
	}
	return connect.NewResponse(result), nil
}

// readFleet assembles the whole surface in one pass. An unreachable or
// unenrolled control plane is a stated outcome with a recovery action, never an
// empty list the client has to interpret.
func (h *machineRPC) readFleet(ctx context.Context) fleet {
	targets := h.server.remoteTargets()
	view := fleet{
		machines: make([]*machinesv1.Machine, 0, len(targets)+1),
		requests: []*machinesv1.JoinRequest{},
		presets:  []*machinesv1.PermissionPreset{},
	}
	client, base := bridgeNodeClient(ctx)
	view.controlURL = base.BaseURL
	view.consoleURL = h.controlPlaneConsoleURL(ctx)
	view.reachable = client != nil

	local := &machinesv1.Machine{
		Target: catalogTarget(ctx, targetConnection{Target: localTerminalTarget()}),
		Grant: &machinesv1.Grant{
			Summary:       "Full control on this computer",
			Effects:       []string{"read", "write", "destructive"},
			CoversAllApps: true,
		},
		Manageable: false,
	}
	view.machines = append(view.machines, local)

	if client == nil {
		view.state = machinesv1.FleetState_FLEET_STATE_UNENROLLED
		view.message = base.Reason
		view.recovery = base.NextAction
		view.detail = base.Reason
		return view
	}

	enrollment, enrollErr := client.ListEnrollment(ctx, false, bridgeCallTimeout)
	if enrollErr == nil {
		view.presets = presetsToProto(enrollment.Presets)
		view.requests = joinRequestsToProto(enrollment.Requests)
	}

	linked := 0
	driftByNode := h.machineDriftByNode(ctx, client)
	for _, target := range targets {
		// The synthetic placeholder the catalog returns when Bridge holds no
		// nodes carries no node identity; it is a state, not a machine.
		if strings.TrimSpace(target.NodeID) == "" {
			view.message = target.Reason
			view.recovery = target.NextAction
			view.detail = target.Reason
			continue
		}
		linked++
		view.machines = append(view.machines, machineFromTarget(target, view.presets, driftByNode[target.NodeID]))
	}

	switch {
	case linked > 0:
		view.state = machinesv1.FleetState_FLEET_STATE_READY
	default:
		view.state = machinesv1.FleetState_FLEET_STATE_EMPTY
	}
	if enrollErr != nil && view.message == "" {
		view.message = "The control plane did not report which machines are asking to join."
		view.recovery = "Check Bridge health, then refresh."
	}
	return view
}

func (h *machineRPC) machineDriftByNode(ctx context.Context, client *nodereach.Client) map[string][]*machinesv1.MachineDrift {
	result := make(map[string][]*machinesv1.MachineDrift)
	machines, err := client.ListMachines(ctx, bridgeCallTimeout)
	if err != nil {
		return result
	}
	for _, machine := range machines {
		if machine == nil || machine.GetId() == "" {
			continue
		}
		for _, lineage := range machine.GetNodeLineage() {
			if !lineage.GetCurrent() || lineage.GetNodeId() == "" {
				continue
			}
			detail, detailErr := client.GetMachine(ctx, machine.GetId(), bridgeCallTimeout)
			if detailErr == nil && detail != nil {
				for _, item := range detail.GetDrift() {
					if item == nil {
						continue
					}
					result[lineage.GetNodeId()] = append(result[lineage.GetNodeId()], &machinesv1.MachineDrift{Kind: item.GetKind(), Name: item.GetName(), Reason: item.GetReason()})
				}
			}
			break
		}
	}
	return result
}

// machineFromTarget projects one catalog target into the machines vocabulary.
// The readiness facts stay untouched: the launcher and this surface must never
// disagree about whether a machine answers.
func machineFromTarget(target targetConnection, presets []*machinesv1.PermissionPreset, drift []*machinesv1.MachineDrift) *machinesv1.Machine {
	return &machinesv1.Machine{
		Target:              targetToProto(target),
		Grant:               grantFromScopes(target.Scopes, presets),
		HeartbeatAgeSeconds: heartbeatAgeSeconds(target.LastSeenAt),
		Manageable:          true,
		Drift:               drift,
	}
}

// grantFromScopes says the same thing three ways so each reader gets the form
// they need: a sentence, a shape, and the list itself.
func grantFromScopes(scopes []string, presets []*machinesv1.PermissionPreset) *machinesv1.Grant {
	cleaned := append([]string(nil), scopes...)
	effects, apps, wildcard := classifyScopes(cleaned)
	return &machinesv1.Grant{
		Summary:       grantSummaryForScopes(cleaned),
		Effects:       effects,
		AppCount:      int32(apps),
		CoversAllApps: wildcard,
		Scopes:        cleaned,
		Preset:        matchPreset(cleaned, presets),
	}
}

// classifyScopes reduces a scope list to the two things an operator judges it
// by: which effects it confers, and how far it reaches. A wildcard namespace is
// reported separately from a count because it also reaches apps that do not
// exist yet, which no count can express.
func classifyScopes(scopes []string) (effects []string, appCount int, coversAllApps bool) {
	return scopecatalog.ClassifyScopes(scopes)
}

func (h *machineRPC) machineForNode(node *registryv1.Node, presets []*machinesv1.PermissionPreset) *machinesv1.Machine {
	if node == nil {
		return nil
	}
	_, base := bridgeNodeClient(context.Background())
	return machineFromTarget(targetFromRegistryNode(base, node), presets, nil)
}

// machineByNodeID re-reads the fleet after a mutation so the client renders the
// control plane's post-state rather than an optimistic guess.
func (h *machineRPC) machineByNodeID(ctx context.Context, nodeID string) *machinesv1.Machine {
	if strings.TrimSpace(nodeID) == "" {
		return nil
	}
	for _, machine := range h.readFleet(ctx).machines {
		if machine.GetTarget().GetNodeId() == nodeID {
			return machine
		}
	}
	return nil
}

// scopesForPreset asks the control plane what a preset grants. Resolving it
// here rather than in the browser is what keeps a single authorization
// vocabulary: the console names a posture, the control plane owns its meaning.
func (h *machineRPC) scopesForPreset(ctx context.Context, client *nodereach.Client, preset string) ([]string, error) {
	enrollment, err := client.ListEnrollment(ctx, false, bridgeCallTimeout)
	if err != nil {
		return nil, controlPlaneError("read the permission presets", err)
	}
	for _, candidate := range enrollment.Presets {
		if strings.EqualFold(candidate.GetName(), preset) {
			return append([]string(nil), candidate.GetScopes()...), nil
		}
	}
	return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("the control plane does not offer a %q permission preset", preset))
}

func (h *machineRPC) presetsOnly(ctx context.Context, client *nodereach.Client) []*machinesv1.PermissionPreset {
	enrollment, err := client.ListEnrollment(ctx, false, bridgeCallTimeout)
	if err != nil {
		return nil
	}
	return presetsToProto(enrollment.Presets)
}

func (h *machineRPC) client(ctx context.Context) (*nodereach.Client, targetConnection, error) {
	client, base := bridgeNodeClient(ctx)
	if client == nil {
		return nil, base, connect.NewError(connect.CodeFailedPrecondition, errors.New("this computer is not enrolled with a fleet control plane"))
	}
	return client, base, nil
}

func presetsToProto(presets []*pairingv1.PermissionPreset) []*machinesv1.PermissionPreset {
	out := make([]*machinesv1.PermissionPreset, 0, len(presets))
	for _, preset := range presets {
		if preset == nil {
			continue
		}
		scopes := append([]string(nil), preset.GetScopes()...)
		effects, apps, _ := classifyScopes(scopes)
		out = append(out, &machinesv1.PermissionPreset{
			Name:        preset.GetName(),
			Title:       presetTitle(preset.GetName()),
			Description: preset.GetDescription(),
			Scopes:      scopes,
			Withholds:   append([]string(nil), preset.GetWithholds()...),
			Summary:     grantSummaryForScopes(scopes),
			Effects:     effects,
			AppCount:    int32(apps),
		})
	}
	return out
}

func joinRequestsToProto(requests []*pairingv1.PairingRequest) []*machinesv1.JoinRequest {
	out := make([]*machinesv1.JoinRequest, 0, len(requests))
	for _, request := range requests {
		if request == nil {
			continue
		}
		var requestedAt *timestamppb.Timestamp
		var age int64
		if created := request.GetCreatedAt(); created != nil {
			requestedAt = created
			age = int64(time.Since(created.AsTime()).Seconds())
			if age < 0 {
				age = 0
			}
		}
		out = append(out, &machinesv1.JoinRequest{
			Id:                  request.GetId(),
			Name:                request.GetName(),
			Os:                  request.GetOs(),
			Arch:                request.GetArch(),
			Endpoint:            request.GetEndpoint(),
			ConfirmationWords:   append([]string(nil), request.GetConfirmationWords()...),
			KeyFingerprint:      request.GetKeyFingerprint(),
			RequestedAt:         requestedAt,
			RequestedAgeSeconds: age,
		})
	}
	return out
}

// matchPreset names the posture a machine's grant corresponds to, or nothing
// when the grant was customized. Reporting a near-match as an exact one would
// hide a scope the operator never chose, so the comparison is exact.
func matchPreset(scopes []string, presets []*machinesv1.PermissionPreset) string {
	if len(scopes) == 0 {
		return ""
	}
	want := normalizedScopes(scopes)
	for _, preset := range presets {
		if want == normalizedScopes(preset.GetScopes()) {
			return preset.GetName()
		}
	}
	return ""
}

// presetTitle turns a control-plane identifier into the words a person reads.
// The identifier stays the value that travels on the wire; only the label
// changes, so the two never diverge into separate vocabularies.
func presetTitle(name string) string {
	words := strings.FieldsFunc(strings.TrimSpace(name), func(r rune) bool { return r == '-' || r == '_' })
	for i, word := range words {
		if i == 0 && word != "" {
			words[i] = strings.ToUpper(word[:1]) + word[1:]
			continue
		}
		words[i] = strings.ToLower(word)
	}
	return strings.Join(words, " ")
}

func normalizedScopes(scopes []string) string {
	cleaned := make([]string, 0, len(scopes))
	for _, scope := range scopes {
		if trimmed := strings.ToLower(strings.TrimSpace(scope)); trimmed != "" {
			cleaned = append(cleaned, trimmed)
		}
	}
	sort.Strings(cleaned)
	return strings.Join(cleaned, "\n")
}

func heartbeatAgeSeconds(lastSeen time.Time) int64 {
	if lastSeen.IsZero() {
		return 0
	}
	age := int64(time.Since(lastSeen).Seconds())
	if age < 0 {
		return 0
	}
	return age
}

// nodeIDForMachine accepts the catalog's machine id and returns the control
// plane's node id. The prefix exists so a machine id is never mistaken for a
// node id in a log or a URL.
func nodeIDForMachine(machineID string) (string, error) {
	trimmed := strings.TrimSpace(machineID)
	nodeID := strings.TrimPrefix(trimmed, "bridge-node:")
	if nodeID == "" || nodeID == trimmed {
		return "", connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("%q is not a linked machine", machineID))
	}
	return nodeID, nil
}

// controlPlaneConsoleURL resolves a link a browser can actually open to the
// control plane's own interface.
//
// This is deliberately not view.controlURL. That value is the Bridge API base
// this process dials — resolved through the API port, against loopback, on the
// server. Handing it to a browser produces a 404 from a Connect endpoint, and
// on any access path other than a browser on this same machine it names the
// wrong computer entirely. Origin belongs to the caller, so the resolution
// takes the host the request arrived on and reads the UI port.
//
// An empty result is a valid answer: it means the interface could not be
// located, and the client hides the link rather than offering a broken one.
func (h *machineRPC) controlPlaneConsoleURL(ctx context.Context) string {
	if h.server == nil || h.server.resolveConsoleURL == nil {
		return ""
	}
	url, err := h.server.resolveConsoleURL(ctx, "vrooli-bridge", discovery.ExternalHostFromContext(ctx))
	if err != nil {
		return ""
	}
	return url
}

// controlPlaneError keeps a refusal legible. A rejected confirmation is a
// safety outcome the operator must see as such; everything else is reported as
// the control plane being unable to complete the action.
func controlPlaneError(action string, err error) error {
	if classification, ok := scenarioProxyClassification(err); ok {
		switch classification {
		case "target_incompatible":
			return connect.NewError(connect.CodeFailedPrecondition, errors.New(targetSkewMessage("target_onboarding_incompatible", "its onboarding API is missing a procedure this console needs", err)))
		case "contract_mismatch":
			return connect.NewError(connect.CodeFailedPrecondition, errors.New(targetSkewMessage("target_onboarding_contract_mismatch", "its onboarding API rejected this console's contract", err)))
		case "target_unauthorized":
			return connect.NewError(connect.CodePermissionDenied, errors.New("target_onboarding_unauthorized: the target refused the onboarding API call; refresh the target trust or permission grant"))
		case "target_timeout":
			return connect.NewError(connect.CodeDeadlineExceeded, errors.New("target_onboarding_timeout: the target onboarding API did not respond before the deadline; check the target agent and retry"))
		case "target_service_failure":
			return connect.NewError(connect.CodeUnavailable, errors.New("target_onboarding_unavailable: the target onboarding service failed; check its health and retry"))
		case "target_unreachable":
			return connect.NewError(connect.CodeUnavailable, errors.New("target_onboarding_unreachable: the target could not be reached through Bridge; check the target agent and retry"))
		}
	}
	if nodereach.IsKind(err, nodereach.ErrInvalidRequest) {
		// The words are the one field the joining machine could not choose for
		// itself, so a mismatch is the single refusal an operator must be able
		// to act on. It gets a sentence rather than the wire message.
		if strings.Contains(err.Error(), "confirmation_words") {
			return connect.NewError(connect.CodeInvalidArgument, errors.New(
				"those words do not match what this machine is showing; if they never match, deny the request — something else is asking to join"))
		}
		return connect.NewError(connect.CodeInvalidArgument, err)
	}
	if nodereach.IsKind(err, nodereach.ErrNodeNotFound) {
		return connect.NewError(connect.CodeNotFound, err)
	}
	return connect.NewError(connect.CodeUnavailable, fmt.Errorf("could not %s: %w", action, err))
}

// targetSkewMessage explains a contract failure as the version skew it is: the
// machine runs an older Vrooli than this console. Restarting or re-applying the
// old build cannot add the missing procedure, so the sentence names the update.
// Bridge attaches both revisions and the one update command that can work on
// this node; without them the sentence still names the right repair.
func targetSkewMessage(code, symptom string, err error) string {
	var target, controlPlane, command, path string
	var connectErr *connect.Error
	if errors.As(err, &connectErr) {
		target = strings.TrimSpace(connectErr.Meta().Get("X-Vrooli-Target-Revision"))
		controlPlane = strings.TrimSpace(connectErr.Meta().Get("X-Vrooli-Control-Plane-Revision"))
		command = strings.TrimSpace(connectErr.Meta().Get("X-Vrooli-Update-Command"))
		path = strings.TrimSpace(connectErr.Meta().Get("X-Vrooli-Update-Path"))
	}
	if path == "restart" && command != "" {
		// The machine already has this console's revision; only its running
		// onboarding service predates it. Re-shipping the tree would not help.
		return fmt.Sprintf("%s: this machine already has this console's Vrooli revision (%s), but its onboarding service is still running an older build, so %s; restart it with `%s`, then refresh this machine", code, target, symptom, command)
	}
	message := code + ": this machine runs an older Vrooli than this console, so " + symptom
	if target != "" && controlPlane != "" {
		message += fmt.Sprintf(" (machine revision %s, control plane revision %s)", target, controlPlane)
	}
	if command != "" {
		return message + "; update the machine with `" + command + "`, then refresh this machine"
	}
	return message + "; update Vrooli on the machine, then refresh this machine"
}

func scenarioProxyClassification(err error) (string, bool) {
	var connectErr *connect.Error
	if !errors.As(err, &connectErr) {
		return "", false
	}
	classification := strings.TrimSpace(connectErr.Meta().Get("X-Vrooli-Error-Code"))
	return classification, classification != ""
}
