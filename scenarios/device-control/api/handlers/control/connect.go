package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"

	"google.golang.org/protobuf/types/known/structpb"

	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	agentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/agents"
	agentsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/agents/agents_v1connect"
	devicesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/devices"
	devicesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/devices/devices_v1connect"
	evidencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/evidence"
	evidenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/evidence/evidence_v1connect"
	flowsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/flows"
	flowsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/flows/flows_v1connect"
	sessionsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/sessions"
	sessionsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/sessions/sessions_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/shared"
	strategiesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/strategies"
	strategiesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/strategies/strategies_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func registerConnectServices(r *mux.Router, h *handler) {
	registerAuthConnectService(r, h)
	path, svc := agentsconnect.NewAgentServiceHandler(&agentConnect{h})
	connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: svc})
	path, svc = devicesconnect.NewDeviceServiceHandler(&deviceConnect{h})
	connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: svc})
	path, svc = strategiesconnect.NewStrategyServiceHandler(&strategyConnect{h})
	connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: svc})
	path, svc = sessionsconnect.NewSessionServiceHandler(&sessionConnect{h})
	connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: svc})
	path, svc = flowsconnect.NewFlowServiceHandler(&flowConnect{h})
	connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: svc})
	path, svc = evidenceconnect.NewEvidenceServiceHandler(&evidenceConnect{h})
	connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: svc})
}

type agentConnect struct{ h *handler }

func (c *agentConnect) StartAgent(ctx context.Context, req *connect.Request[agentsv1.StartAgentRequest]) (*connect.Response[agentsv1.StartAgentResponse], error) {
	planningMode := strings.TrimSpace(req.Msg.GetPlanningMode())
	if err := validatePublicAgentPlanningMode(planningMode); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	input := agentStartInput{
		Goal: req.Msg.GetGoal(), DeviceID: req.Msg.GetDeviceId(), Actor: req.Msg.GetActor(),
		SkillAvailable: req.Msg.GetSkillAvailable(), DryRun: req.Msg.GetDryRun(),
		ExpectSelected: req.Msg.GetExpectSelected(), ExpectText: req.Msg.GetExpectText(),
		ExpectForegroundPackage: req.Msg.GetExpectForegroundPackage(),
		ExpectScreenState:       req.Msg.GetExpectScreenState(),
		AISource:                req.Msg.GetAiSource(), MaxIterations: int(req.Msg.GetMaxIterations()),
		MaxDurationMS: int(req.Msg.GetMaxDurationMs()), PlanningMode: planningMode,
		ObservationPreference: req.Msg.GetObservationPreference(),
	}
	owner, _ := operator.LocalOwner(ctx)
	agent, code, err := c.h.executeAgentStart(ctx, req.Header(), input, owner)
	if err != nil {
		if code == "agent_run_refused" || code == "agent_authority_unavailable" {
			return nil, connect.NewError(connect.CodePermissionDenied, err)
		}
		if code == "invalid_inference_routing" || code == "invalid_semantic_calibration" || code == "invalid_agent_bounds" || code == "invalid_observation_preference" {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	payload, err := json.Marshal(agent)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	var value map[string]any
	if err := json.Unmarshal(payload, &value); err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	result, err := structpb.NewStruct(value)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return connect.NewResponse(&agentsv1.StartAgentResponse{Agent: result}), nil
}

type deviceConnect struct{ h *handler }

func (c *deviceConnect) InspectDevice(ctx context.Context, req *connect.Request[devicesv1.InspectDeviceRequest]) (*connect.Response[devicesv1.InspectDeviceResponse], error) {
	profile, err := c.h.service.InspectDevice(ctx, req.Msg.DeviceId, req.Msg.Transport)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	var voice *devicesv1.VoiceInspection
	if v := profile.Voice; v != nil {
		voice = &devicesv1.VoiceInspection{MicrophoneFeature: v.MicrophoneFeature, AssistantRoleHolders: v.AssistantRoleHolders, AssistantComponent: v.AssistantComponent, VoiceInteractionComponent: v.VoiceInteractionComponent, VoiceInteractionServices: v.VoiceInteractionServices, PolicyInputTypes: v.PolicyInputTypes, Unavailable: v.Unavailable}
	}
	encoders := make([]*devicesv1.VideoEncoder, 0, len(profile.VideoEncoders))
	for _, encoder := range profile.VideoEncoders {
		encoders = append(encoders, &devicesv1.VideoEncoder{MimeType: encoder.MIMEType, Name: encoder.Name, SoftwareOnly: encoder.SoftwareOnly, HardwareAccelerated: encoder.HardwareAccelerated})
	}
	return connect.NewResponse(&devicesv1.InspectDeviceResponse{DeviceId: req.Msg.DeviceId, Transport: req.Msg.Transport, ObservedAt: timestamppb.New(profile.ObservedAt), Abis: profile.ABIs, MemoryTotalBytes: profile.MemoryTotalBytes, DataTotalBytes: profile.DataTotalBytes, DataAvailableBytes: profile.DataAvailableBytes, WebviewPackage: profile.WebViewPackage, WebviewVersion: profile.WebViewVersion, HomeComponent: profile.HomeComponent, LowRam: profile.LowRAM, Voice: voice, VideoEncoders: encoders, Unavailable: profile.Unavailable}), nil
}

func (c *deviceConnect) InspectSystemInventory(ctx context.Context, req *connect.Request[devicesv1.InspectSystemInventoryRequest]) (*connect.Response[devicesv1.InspectSystemInventoryResponse], error) {
	result, err := c.h.service.InspectSystemInventory(ctx, internal.SystemInventoryRequest{DeviceID: req.Msg.DeviceId, Actor: req.Msg.Actor, LeaseToken: req.Msg.LeaseToken, Transport: req.Msg.Transport})
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	v := result.Inventory
	return connect.NewResponse(&devicesv1.InspectSystemInventoryResponse{DeviceId: result.DeviceID, Transport: result.Transport, ObservedAt: timestamppb.New(v.ObservedAt), CpuLogicalCores: v.CPULogicalCores, Load_1: v.Load1, Load_5: v.Load5, Load_15: v.Load15, MemoryTotalBytes: v.MemoryTotalBytes, MemoryAvailableBytes: v.MemoryAvailableBytes, DataTotalBytes: v.DataTotalBytes, DataAvailableBytes: v.DataAvailableBytes, InstalledPackages: v.InstalledPackages, PackagesTruncated: v.PackagesTruncated, Unavailable: v.Unavailable, AuditId: result.Audit.ID}), nil
}

func (c *deviceConnect) ListDevices(ctx context.Context, _ *connect.Request[devicesv1.ListDevicesRequest]) (*connect.Response[devicesv1.ListDevicesResponse], error) {
	items := c.h.service.StoredDevices()
	out := make([]*devicesv1.Device, 0, len(items))
	for _, d := range items {
		out = append(out, deviceProto(d))
	}
	return connect.NewResponse(&devicesv1.ListDevicesResponse{Devices: out}), nil
}

func (c *deviceConnect) ConnectDevice(ctx context.Context, req *connect.Request[devicesv1.ConnectDeviceRequest]) (*connect.Response[devicesv1.ConnectDeviceResponse], error) {
	rungs := c.h.service.OnboardingLive(ctx, req.Msg.Kind)
	out := make([]*devicesv1.OnboardingRung, 0, len(rungs))
	first := internal.FirstOnboardingAction(rungs)
	for _, rung := range rungs {
		out = append(out, &devicesv1.OnboardingRung{Id: rung.ID, Prerequisite: rung.Prerequisite, Owner: rung.Owner, Status: rung.Status, NextAction: rung.NextAction})
	}
	return connect.NewResponse(&devicesv1.ConnectDeviceResponse{Rungs: out, FirstNextAction: first}), nil
}

func (c *deviceConnect) ReconnectDevice(ctx context.Context, req *connect.Request[devicesv1.ReconnectDeviceRequest]) (*connect.Response[devicesv1.ReconnectDeviceResponse], error) {
	device, err := c.h.service.ReconnectDevice(ctx, req.Msg.DeviceId)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&devicesv1.ReconnectDeviceResponse{Device: deviceProto(device)}), nil
}

func (c *deviceConnect) ExecuteVolume(ctx context.Context, req *connect.Request[devicesv1.ExecuteVolumeRequest]) (*connect.Response[devicesv1.ExecuteVolumeResponse], error) {
	request := internal.VolumeRequest{Device: req.Msg.Device, Actor: req.Msg.Actor, Goal: req.Msg.Goal, Operation: req.Msg.Operation, Direction: req.Msg.Direction, VerificationPolicy: req.Msg.VerificationPolicy, OperationID: req.Msg.OperationId}
	if req.Msg.Value != nil {
		value := req.Msg.Value
		request.Value = value
	}
	result, err := c.h.service.ExecuteVolume(ctx, request)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	response := &devicesv1.ExecuteVolumeResponse{Status: result.Status, OperationId: result.OperationID, DeviceId: result.DeviceID, DeviceName: result.DeviceName, VerificationClass: result.VerificationClass, Evidence: result.Evidence, RecoveryAttempts: int32(result.RecoveryAttempts), NextAction: result.NextAction}
	response.Plan = volumeStruct(result.Plan)
	response.Before = volumeStruct(result.Before)
	response.After = volumeStruct(result.After)
	return connect.NewResponse(response), nil
}

// CaptureDevice is the typed one-call capture binding. A capability gap is a
// successful response that carries its next actions (decision D-010).
func (c *deviceConnect) CaptureDevice(ctx context.Context, req *connect.Request[devicesv1.CaptureDeviceRequest]) (*connect.Response[devicesv1.CaptureDeviceResponse], error) {
	result, err := c.h.service.Capture(ctx, internal.CaptureRequest{Device: req.Msg.Device, Actor: req.Msg.Actor, Kind: req.Msg.Kind, Seconds: int(req.Msg.Seconds), Package: req.Msg.Package, Wake: req.Msg.Wake, Home: req.Msg.Home, RequireAudio: req.Msg.RequireAudio})
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	response := &devicesv1.CaptureDeviceResponse{Disposition: result.Disposition, DeviceId: result.Binding.DeviceID, NextAction: strings.Join(result.NextActions, "\n")}
	for _, reference := range result.Evidence {
		response.EvidenceIds = append(response.EvidenceIds, reference.ID)
	}
	if len(result.Chapters) > 0 {
		last := result.Chapters[len(result.Chapters)-1]
		response.Message, response.FailureClass, response.FailureCode = last.Message, last.FailureClass, last.FailureCode
		for i := len(result.Chapters) - 1; i >= 0; i-- {
			if result.Chapters[i].Outcome != nil {
				response.Outcome = flowOperationOutcomeProto(result.Chapters[i].Outcome)
				break
			}
		}
	}
	return connect.NewResponse(response), nil
}

func (c *deviceConnect) LaunchApp(ctx context.Context, req *connect.Request[devicesv1.LaunchAppRequest]) (*connect.Response[devicesv1.LaunchAppResponse], error) {
	result, err := c.h.service.LaunchApp(ctx, internal.LaunchAppRequest{Device: req.Msg.Device, Actor: req.Msg.Actor, App: req.Msg.App, Wake: req.Msg.Wake})
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&devicesv1.LaunchAppResponse{Status: result.Status, DeviceId: result.DeviceID, Package: result.Package, ForegroundPackage: result.ForegroundPackage, Detail: result.Detail, NextAction: strings.Join(result.NextActions, "\n"), Outcome: deviceOperationOutcomeProto(result.Outcome)}), nil
}

func (c *deviceConnect) InstallApp(ctx context.Context, req *connect.Request[devicesv1.InstallAppRequest]) (*connect.Response[devicesv1.InstallAppResponse], error) {
	result, err := c.h.service.InstallApp(ctx, internal.InstallAppRequest{Device: req.Msg.Device, Actor: req.Msg.Actor, APK: req.Msg.Apk, Open: req.Msg.Open, Screenshot: req.Msg.Screenshot})
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&devicesv1.InstallAppResponse{Status: result.Status, DeviceId: result.DeviceID, Package: result.Package, VersionName: result.VersionName, VersionCode: result.VersionCode, Detail: result.Detail, LaunchStatus: result.LaunchStatus, ForegroundPackage: result.ForegroundPackage, NextAction: strings.Join(result.NextActions, "\n"), EvidenceIds: result.EvidenceIDs, InstallAccepted: result.Outcome.DispatchStatus == "acknowledged", ObservedPackage: result.ObservedPackage, ObservedVersionName: result.ObservedVersionName, ObservedVersionCode: result.ObservedVersionCode, PackageReadbackStatus: legacyPackageReadbackStatus(result.Outcome.ObservationStatus), Outcome: deviceOperationOutcomeProto(result.Outcome)}), nil
}

// PlanDevice binds the cheap-route query to the same selector the bounded agent
// uses, so a program can pick the free path deliberately. It is read-only and
// takes no lease.
func (c *deviceConnect) PlanDevice(ctx context.Context, req *connect.Request[devicesv1.PlanDeviceRequest]) (*connect.Response[devicesv1.DevicePlan], error) {
	plan, err := c.h.service.PlanGoal(ctx, req.Msg.GetDevice(), req.Msg.GetGoal(), req.Msg.GetExpectForeground(), req.Msg.GetProbe())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	return connect.NewResponse(devicePlanProto(plan)), nil
}

// RunDevice executes a goal's cheapest deterministic route as one call, or
// reports the observation it needs. It never spends inference.
func (c *deviceConnect) RunDevice(ctx context.Context, req *connect.Request[devicesv1.RunDeviceRequest]) (*connect.Response[devicesv1.RunDeviceResponse], error) {
	if strings.TrimSpace(req.Msg.GetDevice()) == "" || strings.TrimSpace(req.Msg.GetGoal()) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("device and goal are required"))
	}
	result, err := c.h.service.RunGoal(ctx, internal.GoalRunRequest{
		Device: req.Msg.GetDevice(), Actor: req.Msg.GetActor(), Goal: req.Msg.GetGoal(),
		ExpectedForeground: req.Msg.GetExpectForeground(), Probe: req.Msg.GetProbe(), DryRun: req.Msg.GetDryRun(),
	})
	if err != nil && result.Plan.DeviceID == "" {
		// The device could not be resolved at all, so no plan exists to report.
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	response := &devicesv1.RunDeviceResponse{Plan: devicePlanProto(result.Plan), Executed: result.Executed, Reason: result.Reason}
	if result.Run != nil {
		response.Run = volumeStruct(result.Run)
	}
	if err != nil {
		// A deterministic route was selected but could not be dispatched. Keep the
		// plan in the response and explain why nothing ran rather than dropping it.
		if response.Reason == "" {
			response.Reason = err.Error()
		}
	}
	return connect.NewResponse(response), nil
}

// SurfaceDevice is the program-runtime form of the one-read capability plane: a
// program can learn a device's executable steps, observation modalities, every
// gap and its fix, and the live channels it can follow, before acting.
func (c *deviceConnect) SurfaceDevice(ctx context.Context, req *connect.Request[devicesv1.SurfaceDeviceRequest]) (*connect.Response[devicesv1.SurfaceDeviceResponse], error) {
	surface, err := c.h.service.DeviceSurface(ctx, req.Msg.GetDevice(), req.Msg.GetState())
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	return connect.NewResponse(&devicesv1.SurfaceDeviceResponse{Surface: volumeStruct(surface)}), nil
}

func devicePlanProto(plan internal.DevicePlan) *devicesv1.DevicePlan {
	out := &devicesv1.DevicePlan{
		DeviceId: plan.DeviceID, Goal: plan.Goal, Transport: plan.Transport,
		Deterministic: plan.Deterministic, NeedsObservation: plan.NeedsObservation, Notes: plan.Notes,
		Cost:     &devicesv1.PlanCost{InferenceCalls: int32(plan.Cost.InferenceCalls), Class: plan.Cost.Class},
		Fallback: &devicesv1.PlanCost{InferenceCalls: int32(plan.Fallback.InferenceCalls), Class: plan.Fallback.Class},
	}
	if plan.Route != nil {
		route := &devicesv1.PlanRoute{StepKind: plan.Route.StepKind, Action: plan.Route.Action, Source: plan.Route.Source}
		if plan.Route.Value != nil {
			route.Value, _ = structpb.NewValue(plan.Route.Value)
		}
		out.Route = route
	}
	return out
}

func legacyPackageReadbackStatus(status string) string {
	switch status {
	case "matching":
		return "matching"
	case "mismatching":
		return "mismatch"
	case "unavailable":
		return "unavailable"
	default:
		return ""
	}
}

func deviceOperationOutcomeProto(outcome internal.OperationOutcome) *sharedv1.OperationOutcome {
	return &sharedv1.OperationOutcome{Action: outcome.Action, DispatchStatus: outcome.DispatchStatus, ObservationStatus: outcome.ObservationStatus, ObservationSource: outcome.ObservationSource, ObservedState: outcome.ObservedState, PostconditionStatus: outcome.PostconditionStatus, CausalityStatus: outcome.CausalityStatus}
}

func flowOperationOutcomeProto(outcome *internal.OperationOutcome) *sharedv1.OperationOutcome {
	if outcome == nil {
		return nil
	}
	return &sharedv1.OperationOutcome{Action: outcome.Action, DispatchStatus: outcome.DispatchStatus, ObservationStatus: outcome.ObservationStatus, ObservationSource: outcome.ObservationSource, ObservedState: outcome.ObservedState, PostconditionStatus: outcome.PostconditionStatus, CausalityStatus: outcome.CausalityStatus}
}

func volumeStruct(value any) *structpb.Struct {
	encoded, err := json.Marshal(value)
	if err != nil {
		return &structpb.Struct{}
	}
	var object map[string]any
	if err := json.Unmarshal(encoded, &object); err != nil {
		return &structpb.Struct{}
	}
	valueStruct, err := structpb.NewStruct(object)
	if err != nil {
		return &structpb.Struct{}
	}
	return valueStruct
}

func deviceProto(d internal.Device) *devicesv1.Device {
	caps := make([]*devicesv1.CapabilitySnapshot, 0, len(d.Capabilities))
	for _, c := range d.Capabilities {
		caps = append(caps, &devicesv1.CapabilitySnapshot{Name: c.Name, Status: c.Status, Prerequisite: c.Prerequisite, NextAction: c.NextAction})
	}
	out := &devicesv1.Device{Id: d.ID, Name: d.Name, Kind: d.Kind, Serial: d.Serial, Model: d.Model, OsVersion: d.OSVersion, StrategyId: d.StrategyID, Status: d.Status, Health: d.Health, HealthReason: d.HealthReason, HostNodeId: d.HostNodeID, Transport: d.Transport, Capabilities: caps, ObservedAt: timestamppb.New(d.ObservedAt), FirstSeenAt: d.FirstSeenAt.Format(time.RFC3339Nano), LastSeenAt: d.LastSeenAt.Format(time.RFC3339Nano), IdentityKey: d.IdentityKey, IdentityReason: d.IdentityReason}
	for _, profile := range d.Transports {
		transport := &devicesv1.TransportProfile{StrategyId: profile.StrategyID, Name: profile.Name, Role: profile.Role, Endpoint: profile.Endpoint, Health: profile.Health, HealthReason: profile.HealthReason, Operations: append([]string(nil), profile.Operations...), Endpoints: append([]string(nil), profile.Endpoints...)}
		for _, capability := range profile.Capabilities {
			transport.Capabilities = append(transport.Capabilities, &devicesv1.CapabilitySnapshot{Name: capability.Name, Status: capability.Status, Prerequisite: capability.Prerequisite, NextAction: capability.NextAction})
		}
		out.Transports = append(out.Transports, transport)
	}
	return out
}

type strategyConnect struct{ h *handler }

func (c *strategyConnect) ListStrategies(ctx context.Context, _ *connect.Request[strategiesv1.ListStrategiesRequest]) (*connect.Response[strategiesv1.ListStrategiesResponse], error) {
	out := make([]*strategiesv1.Strategy, 0)
	for _, d := range c.h.service.Strategies(ctx) {
		out = append(out, strategyProto(d, c.h.service.ExecutableSteps(d)))
	}
	return connect.NewResponse(&strategiesv1.ListStrategiesResponse{Strategies: out}), nil
}

func (c *strategyConnect) VerifyStrategy(ctx context.Context, req *connect.Request[strategiesv1.VerifyStrategyRequest]) (*connect.Response[strategiesv1.ConformanceReport], error) {
	r, err := c.h.service.Verify(ctx, req.Msg.Id)
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	return connect.NewResponse(&strategiesv1.ConformanceReport{StrategyId: r.StrategyID, Status: r.Status, Passed: r.Passed, Failed: r.Failed, Tiers: r.Tiers, ExecutableStepKinds: r.ExecutableStepKinds, NextActions: r.NextActions, Promotable: r.Promotable, EvidenceClass: r.EvidenceClass, MinimumUsefulFps: r.MinimumUsefulFPS}), nil
}

// ListOperations and ListObservations expose the two declared catalogs to
// Program Runtime, so a program can enumerate what device-control can do and
// observe without a device and without parsing CLI documentation.
func (c *strategyConnect) ListOperations(ctx context.Context, _ *connect.Request[strategiesv1.ListOperationsRequest]) (*connect.Response[strategiesv1.ListOperationsResponse], error) {
	catalog := strategy.OperationCatalog()
	out := make([]*structpb.Struct, 0, len(catalog))
	for _, op := range catalog {
		out = append(out, volumeStruct(op))
	}
	return connect.NewResponse(&strategiesv1.ListOperationsResponse{Operations: out}), nil
}

func (c *strategyConnect) ListObservations(ctx context.Context, _ *connect.Request[strategiesv1.ListObservationsRequest]) (*connect.Response[strategiesv1.ListObservationsResponse], error) {
	catalog := strategy.ObservationCatalog()
	out := make([]*structpb.Struct, 0, len(catalog))
	for _, observation := range catalog {
		out = append(out, volumeStruct(observation))
	}
	return connect.NewResponse(&strategiesv1.ListObservationsResponse{Observations: out}), nil
}

// ListComponents exposes the declared host-component readiness and action
// catalog to Program Runtime. It resolves the host without mutating it unless
// the caller explicitly asks for health verification.
func (c *strategyConnect) ListComponents(ctx context.Context, req *connect.Request[strategiesv1.ListComponentsRequest]) (*connect.Response[strategiesv1.ListComponentsResponse], error) {
	readiness := c.h.service.ComponentReadiness(ctx, req.Msg.GetVerify())
	components := make([]*structpb.Struct, 0, len(readiness))
	for _, component := range readiness {
		components = append(components, volumeStruct(component))
	}
	return connect.NewResponse(&strategiesv1.ListComponentsResponse{
		Components: components,
		Actions:    actionStructs(strategy.Actions()),
	}), nil
}

// ListActions exposes the shared onboarding and component lifecycle catalog.
func (c *strategyConnect) ListActions(context.Context, *connect.Request[strategiesv1.ListActionsRequest]) (*connect.Response[strategiesv1.ListActionsResponse], error) {
	return connect.NewResponse(&strategiesv1.ListActionsResponse{Actions: actionStructs(strategy.Actions())}), nil
}

// RunComponentAction executes one declared lifecycle action over Connect. The
// outcome keeps the REST server's honest guided/installed/verified status.
func (c *strategyConnect) RunComponentAction(ctx context.Context, req *connect.Request[strategiesv1.RunComponentActionRequest]) (*connect.Response[strategiesv1.RunComponentActionResponse], error) {
	outcome, err := c.h.service.RunComponentAction(ctx, req.Msg.GetComponent(), req.Msg.GetAction())
	if err != nil {
		switch {
		case errors.Is(err, internal.ErrComponentUnknown):
			return nil, connect.NewError(connect.CodeNotFound, err)
		case errors.Is(err, internal.ErrComponentActionInvalid):
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		default:
			return nil, connect.NewError(connect.CodeFailedPrecondition, err)
		}
	}
	return connect.NewResponse(&strategiesv1.RunComponentActionResponse{Outcome: volumeStruct(outcome)}), nil
}

func actionStructs(actions []strategy.ActionSpec) []*structpb.Struct {
	out := make([]*structpb.Struct, 0, len(actions))
	for _, action := range actions {
		out = append(out, volumeStruct(action))
	}
	return out
}

func strategyProto(d strategy.Declaration, steps []string) *strategiesv1.Strategy {
	out := &strategiesv1.Strategy{Id: d.StrategyID, Description: d.Description, Status: d.Status, Tiers: d.Tiers, ExecutableStepKinds: steps, NextActions: d.NextActions, Promotable: d.Promotable, EvidenceClass: d.EvidenceClass, MinimumUsefulFps: d.MinimumUsefulFPS}
	for _, c := range d.Capabilities {
		out.Capabilities = append(out.Capabilities, &strategiesv1.Capability{Name: c.Name, Status: c.Status, Prerequisite: c.Prerequisite, NextAction: c.NextAction})
	}
	return out
}

type sessionConnect struct{ h *handler }

func (c *sessionConnect) ListSessions(ctx context.Context, _ *connect.Request[sessionsv1.ListSessionsRequest]) (*connect.Response[sessionsv1.ListSessionsResponse], error) {
	out := make([]*sessionsv1.Session, 0)
	for _, s := range c.h.service.ListLiveSessionsContext(ctx) {
		out = append(out, sessionProto(s, false))
	}
	return connect.NewResponse(&sessionsv1.ListSessionsResponse{Sessions: out}), nil
}

func (c *sessionConnect) AcquireSession(ctx context.Context, req *connect.Request[sessionsv1.AcquireSessionRequest]) (*connect.Response[sessionsv1.SessionResponse], error) {
	s, err := c.h.service.AcquireContext(ctx, req.Msg.DeviceId, req.Msg.Actor, time.Duration(req.Msg.TtlSeconds)*time.Second)
	if err != nil {
		if strings.HasPrefix(err.Error(), "unknown device ") {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		return nil, connect.NewError(connect.CodeAlreadyExists, err)
	}
	return connect.NewResponse(&sessionsv1.SessionResponse{Session: sessionProto(s, true)}), nil
}

func (c *sessionConnect) KillSession(ctx context.Context, req *connect.Request[sessionsv1.KillSessionRequest]) (*connect.Response[sessionsv1.SessionResponse], error) {
	s, err := c.h.service.EndPublicSession(ctx, req.Msg.Id, true)
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	return connect.NewResponse(&sessionsv1.SessionResponse{Session: sessionProto(s, false)}), nil
}

func (c *sessionConnect) ReleaseSession(ctx context.Context, req *connect.Request[sessionsv1.ReleaseSessionRequest]) (*connect.Response[sessionsv1.SessionResponse], error) {
	s, err := c.h.service.EndPublicSession(ctx, req.Msg.Id, false)
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	return connect.NewResponse(&sessionsv1.SessionResponse{Session: sessionProto(s, false)}), nil
}

func sessionProto(s internal.Session, includeToken bool) *sessionsv1.Session {
	out := &sessionsv1.Session{Id: s.ID, DeviceId: s.DeviceID, Actor: s.Actor, State: s.State, ExpiresAt: timestamppb.New(s.ExpiresAt), CreatedAt: timestamppb.New(s.CreatedAt), KillReason: s.KillReason}
	if includeToken {
		out.LeaseToken = s.LeaseToken
	}
	return out
}

type flowConnect struct{ h *handler }

func (c *flowConnect) ValidateFlow(ctx context.Context, req *connect.Request[flowsv1.ValidateFlowRequest]) (*connect.Response[flowsv1.CapabilityGapReport], error) {
	f := flowFromProto(req.Msg.Flow)
	if req.Msg.RequireAssertion {
		if err := internal.ValidatePromotionCandidate(f); err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, err)
		}
	}
	if req.Msg.BaselineId != "" {
		if err := c.h.service.ValidateRepair(ctx, req.Msg.BaselineId, req.Msg.ExpectedVersion, f); err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, err)
		}
	}
	g := c.h.service.Validate(ctx, f, req.Msg.StrategyId)
	return connect.NewResponse(&flowsv1.CapabilityGapReport{Runnable: g.Runnable, Gaps: g.Gaps, Warnings: g.Warnings}), nil
}

func (c *flowConnect) RunFlow(ctx context.Context, req *connect.Request[flowsv1.RunFlowRequest]) (*connect.Response[flowsv1.RunResult], error) {
	result, err := c.h.service.RunWithLeaseConfirmed(ctx, flowFromProto(req.Msg.Flow), req.Msg.DeviceId, req.Msg.Actor, req.Msg.LeaseToken, req.Msg.Confirmed)
	if err != nil {
		if strings.HasPrefix(err.Error(), "unknown device ") {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		if strings.Contains(err.Error(), "lease") || strings.Contains(err.Error(), "held") {
			return nil, connect.NewError(connect.CodeAlreadyExists, err)
		}
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(runResultProto(result)), nil
}

func runResultProto(result internal.RunResult) *flowsv1.RunResult {
	out := &flowsv1.RunResult{
		RunId:            result.RunID,
		Disposition:      result.Disposition,
		Incomplete:       result.Incomplete,
		DisconnectReason: result.DisconnectReason,
		DisconnectStep:   result.DisconnectStep,
		Binding: &flowsv1.RunBinding{
			DeviceId:            result.Binding.DeviceID,
			Transport:           result.Binding.Transport,
			LeaseId:             result.Binding.LeaseID,
			LeaseEpoch:          result.Binding.LeaseEpoch,
			ApplicationId:       result.Binding.ApplicationID,
			ApplicationRevision: result.Binding.ApplicationRevision,
			SavedFlowId:         result.Binding.SavedFlowID,
			SavedFlowVersion:    result.Binding.SavedFlowVersion,
			ContextKey:          result.Binding.ContextKey,
		},
	}
	for _, ch := range result.Chapters {
		chapter := &flowsv1.Chapter{Id: ch.ID, Title: ch.Title, Disposition: ch.Disposition, Message: ch.Message, EvidenceIds: ch.EvidenceIDs, FailureClass: ch.FailureClass, FailureCode: ch.FailureCode, Attempts: int32(ch.Attempts), Outcome: flowOperationOutcomeProto(ch.Outcome)}
		if proof := ch.ArtifactInstall; proof != nil {
			chapter.ArtifactInstall = &flowsv1.ArtifactInstallProof{
				ImmutableRef: proof.ImmutableRef, ArtifactChecksum: proof.ArtifactChecksum, ApkChecksum: proof.APKChecksum,
				PackageName: proof.PackageName, VersionName: proof.VersionName, VersionCode: proof.VersionCode,
				InstallAccepted: proof.InstallAccepted, Installed: proof.Installed, InstalledVersion: proof.InstalledVersion,
				PostInstallVerified: proof.PostInstallVerified, SigningCertificateSha256: proof.SigningCertificateSHA256,
				InstalledSigningCertificateSha256: proof.InstalledSigningCertificateSHA256, InstalledVersionCode: proof.InstalledVersionCode,
				PostErrorReadbackStatus: proof.PostErrorReadbackStatus, Outcome: flowOperationOutcomeProto(proof.Outcome),
			}
		}
		out.Chapters = append(out.Chapters, chapter)
	}
	for _, res := range result.Resolutions {
		out.Resolutions = append(out.Resolutions, &flowsv1.Resolution{Target: res.Target, Rung: res.Rung, Confidence: res.Confidence})
	}
	for _, ref := range result.Evidence {
		out.Evidence = append(out.Evidence, &flowsv1.EvidenceReference{Id: ref.ID, Sha256: ref.SHA256, SizeBytes: ref.SizeBytes, CreatedAt: ref.CreatedAt.Format(time.RFC3339Nano), RedactionVerified: ref.RedactionVerified, RecordingMethod: ref.RecordingMethod, EffectiveFps: ref.EffectiveFPS, Producer: ref.Producer, Kind: ref.Kind, AppliedRules: ref.AppliedRules, OptedOut: ref.OptedOut, ClaimClass: string(ref.ClaimClass), MinimumUsefulFps: ref.MinimumUsefulFPS, Disposition: string(ref.Disposition), DispositionReason: ref.DispositionReason, AudioTrackPresent: ref.AudioTrackPresent, AudioTrackCoverage: ref.AudioTrackCoverage})
	}
	return out
}

func flowFromProto(f *sharedv1.Flow) internal.Flow {
	if f == nil {
		return internal.Flow{}
	}
	out := internal.Flow{ID: f.Id, Name: f.Name, Transport: f.Transport, RequireUnlocked: f.RequireUnlocked, AuthProfileID: f.AuthProfileId, AllowUnredactedCapture: f.AllowUnredactedCapture, RedactSensitiveContent: f.RedactSensitiveContent, MaxDurationMS: f.MaxDurationMs, RetryBudget: int(f.RetryBudget), ApplicationID: f.ApplicationId, ApplicationRevision: f.ApplicationRevision}
	for _, s := range f.Steps {
		args := map[string]any{}
		if s.Arguments != nil {
			args = s.Arguments.AsMap()
		}
		step := internal.Step{ID: s.Id, Kind: s.Kind, RequiredCapabilities: s.RequiredCapabilities, Target: s.Target, TimeoutMS: s.TimeoutMs, Arguments: args, ObservationRequired: s.ObservationRequired, RetryBudget: int(s.RetryBudget), IdempotencyKey: s.IdempotencyKey}
		for _, condition := range s.Preconditions {
			step.Preconditions = append(step.Preconditions, conditionFromProto(condition))
		}
		for _, condition := range s.Postconditions {
			step.Postconditions = append(step.Postconditions, conditionFromProto(condition))
		}
		out.Steps = append(out.Steps, step)
	}
	return out
}

func conditionFromProto(condition *sharedv1.Condition) internal.Condition {
	if condition == nil {
		return internal.Condition{}
	}
	var expected any
	if condition.Expected != nil {
		expected = condition.Expected.AsInterface()
	}
	return internal.Condition{Kind: condition.Kind, Target: condition.Target, Expected: expected}
}

type evidenceConnect struct{ h *handler }

func (c *evidenceConnect) ListAudit(ctx context.Context, req *connect.Request[evidencev1.ListAuditRequest]) (*connect.Response[evidencev1.ListAuditResponse], error) {
	history, err := c.h.service.ListAudit(ctx, req.Msg.GetSessionId(), "")
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, err)
	}
	out := make([]*evidencev1.AuditRecord, 0, len(history.Records))
	for _, a := range history.Records {
		out = append(out, &evidencev1.AuditRecord{Id: a.ID, Actor: a.Actor, DeviceId: a.DeviceID, LeaseId: a.LeaseID, Verb: a.Verb, Outcome: a.Outcome, CreatedAt: timestamppb.New(a.CreatedAt), RedactionVerified: a.RedactionVerified, RedactionOptedOut: a.RedactionOptedOut})
	}
	res := connect.NewResponse(&evidencev1.ListAuditResponse{Records: out})
	if history.LostWrites > 0 {
		res.Header().Set("X-Device-Control-Audit-Gaps", strconv.FormatUint(history.LostWrites, 10))
	}
	return res, nil
}

func savedProto(f internalflows.SavedFlow) *flowsv1.SavedFlow {
	flow := &sharedv1.Flow{Id: f.Flow.ID, Name: f.Flow.Name, Transport: f.Flow.Transport, RequireUnlocked: f.Flow.RequireUnlocked, AuthProfileId: f.Flow.AuthProfileID, AllowUnredactedCapture: f.Flow.AllowUnredactedCapture, RedactSensitiveContent: f.Flow.RedactSensitiveContent, MaxDurationMs: f.Flow.MaxDurationMS, RetryBudget: int32(f.Flow.RetryBudget), ApplicationId: f.Flow.ApplicationID, ApplicationRevision: f.Flow.ApplicationRevision}
	for _, step := range f.Flow.Steps {
		args, _ := structpb.NewStruct(step.Arguments)
		encoded := &sharedv1.Step{Id: step.ID, Kind: step.Kind, Target: step.Target, TimeoutMs: step.TimeoutMS, RequiredCapabilities: step.RequiredCapabilities, Arguments: args, ObservationRequired: step.ObservationRequired, RetryBudget: int32(step.RetryBudget), IdempotencyKey: step.IdempotencyKey}
		for _, condition := range step.Preconditions {
			encoded.Preconditions = append(encoded.Preconditions, conditionToProto(condition))
		}
		for _, condition := range step.Postconditions {
			encoded.Postconditions = append(encoded.Postconditions, conditionToProto(condition))
		}
		flow.Steps = append(flow.Steps, encoded)
	}
	return &flowsv1.SavedFlow{Id: f.ID, Version: f.Version, DeviceId: f.DeviceID, ContextKey: f.ContextKey, SourceRunId: f.SourceRunID, Flow: flow, CreatedAt: f.CreatedAt}
}

func conditionToProto(condition internal.Condition) *sharedv1.Condition {
	encoded := &sharedv1.Condition{Kind: condition.Kind, Target: condition.Target}
	if condition.Expected != nil {
		encoded.Expected, _ = structpb.NewValue(condition.Expected)
	}
	return encoded
}

func (c *flowConnect) ListSavedFlows(ctx context.Context, req *connect.Request[flowsv1.ListSavedFlowsRequest]) (*connect.Response[flowsv1.ListSavedFlowsResponse], error) {
	items, err := c.h.service.ListSavedFlows(ctx, req.Msg.DeviceId, req.Msg.ContextKey)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	out := &flowsv1.ListSavedFlowsResponse{}
	for _, f := range items {
		out.Flows = append(out.Flows, savedProto(f))
	}
	return connect.NewResponse(out), nil
}

func (c *flowConnect) GetSavedFlow(ctx context.Context, req *connect.Request[flowsv1.GetSavedFlowRequest]) (*connect.Response[flowsv1.SavedFlow], error) {
	f, err := c.h.service.GetSavedFlow(ctx, req.Msg.Id, req.Msg.Version)
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	return connect.NewResponse(savedProto(f)), nil
}

func (c *flowConnect) SaveValidatedFlow(ctx context.Context, req *connect.Request[flowsv1.SaveValidatedFlowRequest]) (*connect.Response[flowsv1.SavedFlow], error) {
	f, err := c.h.service.SaveValidatedFlow(ctx, req.Msg.RunId, req.Msg.DeviceId, req.Msg.ContextKey, req.Msg.Id, req.Msg.ExpectedVersion)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(savedProto(f)), nil
}

func (c *flowConnect) RunSavedFlow(ctx context.Context, req *connect.Request[flowsv1.RunSavedFlowRequest]) (*connect.Response[flowsv1.RunResult], error) {
	result, err := c.h.service.RunSavedFlow(ctx, req.Msg.Id, req.Msg.Version, req.Msg.DeviceId, req.Msg.ContextKey, req.Msg.Actor)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(runResultProto(result)), nil
}
