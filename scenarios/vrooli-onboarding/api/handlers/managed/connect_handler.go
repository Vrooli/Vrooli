package managedhandler

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	managedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/managed"
	managedv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/managed/managedv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/companionchoice"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/managed"
)

type connectHandler struct {
	managedv1connect.UnimplementedManagedServiceHandler
	service *managed.Service
}

func NewConnectHandler(service *managed.Service) managedv1connect.ManagedServiceHandler {
	return &connectHandler{service: service}
}

func localOnly(target string) error {
	if target != "" && target != "local" {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("the managed connection is for the computer that runs Cepheus"))
	}
	return nil
}

func (h *connectHandler) GetManagedRuntime(ctx context.Context, req *connect.Request[managedv1.GetManagedRuntimeRequest]) (*connect.Response[managedv1.GetManagedRuntimeResponse], error) {
	if err := localOnly(req.Msg.GetTarget()); err != nil {
		return nil, err
	}
	status, err := h.service.Status(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("could not read this account's managed connection"))
	}
	answer := &managedv1.GetManagedRuntimeResponse{
		Computer: h.computer(), State: stateToProto(status.State), Current: versionToProto(status.Current),
		Previous: versionToProto(status.Previous), Supported: status.Supported, TargetOs: status.Platform.OS, TargetArch: status.Platform.Arch,
		Detail: status.Detail, Sources: sourcesToProto(status.Sources), DefaultSourceId: status.DefaultSourceID,
		RollbackAvailable: status.RollbackAvailable, SuggestedVersion: status.SuggestedVersion,
	}
	for _, action := range status.Actions {
		answer.Actions = append(answer.Actions, &managedv1.ManagedAction{Id: action.ID, Available: action.Available, Reason: action.Reason})
	}
	return connect.NewResponse(answer), nil
}

func (h *connectHandler) ReviewManagedRuntime(ctx context.Context, req *connect.Request[managedv1.ReviewManagedRuntimeRequest]) (*connect.Response[managedv1.ReviewManagedRuntimeResponse], error) {
	if err := localOnly(req.Msg.GetTarget()); err != nil {
		return nil, err
	}
	plan, err := h.service.Review(ctx, managed.Request{Version: req.Msg.GetVersion(), Repair: req.Msg.GetRepair(), SourceID: req.Msg.GetSourceId()})
	if err != nil {
		return nil, asConnect(err)
	}
	return connect.NewResponse(&managedv1.ReviewManagedRuntimeResponse{Computer: h.computer(), Plan: planToProto(plan)}), nil
}

func (h *connectHandler) ConfirmManagedRuntime(ctx context.Context, req *connect.Request[managedv1.ConfirmManagedRuntimeRequest]) (*connect.Response[managedv1.ConfirmManagedRuntimeResponse], error) {
	if err := localOnly(req.Msg.GetTarget()); err != nil {
		return nil, err
	}
	outcome, err := h.service.Confirm(ctx, managed.ConfirmRequest{
		Request:      managed.Request{Version: req.Msg.GetVersion(), Repair: req.Msg.GetRepair(), SourceID: req.Msg.GetSourceId()},
		ReviewSHA256: req.Msg.GetReviewSha256(),
	})
	if err != nil {
		return nil, asConnect(err)
	}
	state := managed.StateInstalled
	if outcome.Installed == nil {
		state = managed.StateDamaged
	}
	return connect.NewResponse(&managedv1.ConfirmManagedRuntimeResponse{
		Computer: h.computer(), Plan: planToProto(*outcome.Plan), Installed: versionToProto(outcome.Installed), State: stateToProto(state),
	}), nil
}

func (h *connectHandler) ReviewManagedRollback(ctx context.Context, req *connect.Request[managedv1.ReviewManagedRollbackRequest]) (*connect.Response[managedv1.ReviewManagedRollbackResponse], error) {
	if err := localOnly(req.Msg.GetTarget()); err != nil {
		return nil, err
	}
	plan, err := h.service.ReviewRollback(ctx)
	if err != nil {
		return nil, asConnect(err)
	}
	return connect.NewResponse(&managedv1.ReviewManagedRollbackResponse{
		Computer: h.computer(),
		Plan: &managedv1.ManagedRollbackPlan{
			CurrentVersion: plan.CurrentVersion, CurrentManifestSha256: plan.CurrentManifestSHA256,
			PreviousVersion: plan.PreviousVersion, PreviousManifestSha256: plan.PreviousManifestSHA256,
			ReviewSha256: plan.ReviewSHA256,
		},
	}), nil
}

func (h *connectHandler) ConfirmManagedRollback(ctx context.Context, req *connect.Request[managedv1.ConfirmManagedRollbackRequest]) (*connect.Response[managedv1.ConfirmManagedRollbackResponse], error) {
	if err := localOnly(req.Msg.GetTarget()); err != nil {
		return nil, err
	}
	installed, err := h.service.ConfirmRollback(ctx, managed.RollbackConfirm{
		CurrentManifestSHA256: req.Msg.GetCurrentManifestSha256(), PreviousManifestSHA256: req.Msg.GetPreviousManifestSha256(),
		ReviewSHA256: req.Msg.GetReviewSha256(),
	})
	if err != nil {
		return nil, asConnect(err)
	}
	return connect.NewResponse(&managedv1.ConfirmManagedRollbackResponse{
		Computer: h.computer(), Installed: versionToProto(&installed), State: stateToProto(managed.StateInstalled),
	}), nil
}

func (h *connectHandler) ReviewManagedRemoval(ctx context.Context, req *connect.Request[managedv1.ReviewManagedRemovalRequest]) (*connect.Response[managedv1.ReviewManagedRemovalResponse], error) {
	if err := localOnly(req.Msg.GetTarget()); err != nil {
		return nil, err
	}
	plan, err := h.service.ReviewRemoval(ctx)
	if err != nil {
		return nil, asConnect(err)
	}
	return connect.NewResponse(&managedv1.ReviewManagedRemovalResponse{Computer: h.computer(), Plan: removalPlanToProto(plan)}), nil
}

func (h *connectHandler) ConfirmManagedRemoval(ctx context.Context, req *connect.Request[managedv1.ConfirmManagedRemovalRequest]) (*connect.Response[managedv1.ConfirmManagedRemovalResponse], error) {
	if err := localOnly(req.Msg.GetTarget()); err != nil {
		return nil, err
	}
	outcome, err := h.service.ConfirmRemoval(ctx, managed.RemovalConfirm{
		ReviewSHA256: req.Msg.GetReviewSha256(), ApproveIrreversible: req.Msg.GetApproveIrreversible(),
	})
	if err != nil {
		return nil, asConnect(err)
	}
	return connect.NewResponse(&managedv1.ConfirmManagedRemovalResponse{
		Computer: h.computer(), Plan: removalPlanToProto(outcome.Plan), Complete: outcome.Complete,
		Retryable: !outcome.Complete, Message: outcome.Message,
		Removed: removalItemsToProto(outcome.Removed), Remaining: removalItemsToProto(outcome.Remaining),
		Retained: removalItemsToProto(outcome.Retained),
	}), nil
}

func (h *connectHandler) GetCompanionChoice(ctx context.Context, req *connect.Request[managedv1.GetCompanionChoiceRequest]) (*connect.Response[managedv1.GetCompanionChoiceResponse], error) {
	if err := localOnly(req.Msg.GetTarget()); err != nil {
		return nil, err
	}
	if h.service.Companion == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("the desktop availability choice is not available here"))
	}
	status, err := h.service.Companion.Status(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("could not read this account's desktop availability choice"))
	}
	return connect.NewResponse(&managedv1.GetCompanionChoiceResponse{Computer: h.computer(), Status: choiceStatusToProto(status)}), nil
}

func (h *connectHandler) ReviewCompanionChoice(ctx context.Context, req *connect.Request[managedv1.ReviewCompanionChoiceRequest]) (*connect.Response[managedv1.ReviewCompanionChoiceResponse], error) {
	if err := localOnly(req.Msg.GetTarget()); err != nil {
		return nil, err
	}
	if h.service.Companion == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("the desktop availability choice is not available here"))
	}
	plan, err := h.service.Companion.Review(ctx, req.Msg.GetAvailable())
	if err != nil {
		return nil, choiceError(err)
	}
	return connect.NewResponse(&managedv1.ReviewCompanionChoiceResponse{Computer: h.computer(), Plan: choicePlanToProto(plan)}), nil
}

func (h *connectHandler) ConfirmCompanionChoice(ctx context.Context, req *connect.Request[managedv1.ConfirmCompanionChoiceRequest]) (*connect.Response[managedv1.ConfirmCompanionChoiceResponse], error) {
	if err := localOnly(req.Msg.GetTarget()); err != nil {
		return nil, err
	}
	if h.service.Companion == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("the desktop availability choice is not available here"))
	}
	plan, status, changed, err := h.service.Companion.Confirm(ctx, req.Msg.GetAvailable(), req.Msg.GetReviewSha256())
	if err != nil {
		return nil, choiceError(err)
	}
	return connect.NewResponse(&managedv1.ConfirmCompanionChoiceResponse{
		Computer: h.computer(), Plan: choicePlanToProto(plan), Status: choiceStatusToProto(status), Changed: changed,
	}), nil
}

func choiceError(err error) error {
	var connectErr *connect.Error
	if errors.As(err, &connectErr) {
		return connectErr
	}
	var invalidErr *companionchoice.InvalidError
	if errors.As(err, &invalidErr) {
		return connect.NewError(connect.CodeInvalidArgument, errors.New(invalidErr.Message))
	}
	var refusedErr *companionchoice.RefusedError
	if errors.As(err, &refusedErr) {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New(refusedErr.Message))
	}
	return connect.NewError(connect.CodeFailedPrecondition, err)
}

func choiceStatusToProto(status companionchoice.Status) *managedv1.CompanionChoiceStatus {
	result := &managedv1.CompanionChoiceStatus{
		Supported: status.Supported, State: choiceStateToProto(status.State), Selected: status.Selected,
		PolicyRevision: status.PolicyRevision, CompanionVerified: status.CompanionVerified,
		CompanionVersion: status.CompanionVersion, CompanionSha256: status.CompanionSHA256,
		ReleaseVersion: status.ReleaseVersion, AgentServiceInstalled: status.AgentServiceInstalled,
		AgentServiceRunning: status.AgentServiceRunning, AgentServiceOptedIn: status.AgentServiceOptedIn,
		AgentServiceName: status.AgentServiceName, ManagedConnection: status.ManagedConnection,
		Blockers: choiceBlockersToProto(status.Blockers), CanEnable: status.CanEnable, CanDisable: status.CanDisable,
		RequiresLocalOwnerPrompt: status.RequiresLocalOwnerPrompt, GrantsAccess: status.GrantsAccess, Detail: status.Detail,
	}
	return result
}

func choicePlanToProto(plan companionchoice.Plan) *managedv1.CompanionChoicePlan {
	return &managedv1.CompanionChoicePlan{
		Available: plan.Available, Action: plan.Action, Summary: plan.Summary, State: choiceStateToProto(plan.State),
		Blockers: choiceBlockersToProto(plan.Blockers), ReviewSha256: plan.ReviewSHA256,
		RestartsAgentService: plan.RestartsAgentService, RequiresLocalOwnerPrompt: plan.RequiresLocalOwnerPrompt,
		GrantsAccess: plan.GrantsAccess, CompanionVerified: plan.CompanionVerified,
		CompanionSha256: plan.CompanionSHA256, CompanionVersion: plan.CompanionVersion, PolicyRevision: plan.PolicyRevision,
	}
}

func choiceBlockersToProto(blockers []companionchoice.Blocker) []*managedv1.CompanionBlocker {
	result := make([]*managedv1.CompanionBlocker, 0, len(blockers))
	for _, blocker := range blockers {
		result = append(result, &managedv1.CompanionBlocker{
			Code: blocker.Code, Detail: blocker.Detail, SetupPath: blocker.SetupPath, Retryable: blocker.Retryable,
		})
	}
	return result
}

func choiceStateToProto(state string) managedv1.CompanionChoiceState {
	switch state {
	case companionchoice.StateOff:
		return managedv1.CompanionChoiceState_COMPANION_CHOICE_STATE_OFF
	case companionchoice.StateAvailable:
		return managedv1.CompanionChoiceState_COMPANION_CHOICE_STATE_AVAILABLE
	case companionchoice.StateBlocked:
		return managedv1.CompanionChoiceState_COMPANION_CHOICE_STATE_BLOCKED
	case companionchoice.StateUnsupported:
		return managedv1.CompanionChoiceState_COMPANION_CHOICE_STATE_UNSUPPORTED
	default:
		return managedv1.CompanionChoiceState_COMPANION_CHOICE_STATE_UNSPECIFIED
	}
}

func (h *connectHandler) computer() *libraryv1.Computer {
	if h.service.ThisComputer == nil {
		return nil
	}
	return h.service.ThisComputer()
}

func asConnect(err error) error {
	var connectErr *connect.Error
	if errors.As(err, &connectErr) {
		return connectErr
	}
	var invalidErr *managed.InvalidError
	if errors.As(err, &invalidErr) {
		return connect.NewError(connect.CodeInvalidArgument, errors.New(invalidErr.Message))
	}
	var refusedErr *managed.RefusedError
	if errors.As(err, &refusedErr) {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New(refusedErr.Message))
	}
	return connect.NewError(connect.CodeFailedPrecondition, err)
}

func stateToProto(state string) managedv1.ManagedRuntimeState {
	switch state {
	case managed.StateNone:
		return managedv1.ManagedRuntimeState_MANAGED_RUNTIME_STATE_NONE
	case managed.StateInstalled:
		return managedv1.ManagedRuntimeState_MANAGED_RUNTIME_STATE_INSTALLED
	case managed.StateDamaged:
		return managedv1.ManagedRuntimeState_MANAGED_RUNTIME_STATE_DAMAGED
	case managed.StateExternal:
		return managedv1.ManagedRuntimeState_MANAGED_RUNTIME_STATE_EXTERNAL
	case managed.StateUnsupported:
		return managedv1.ManagedRuntimeState_MANAGED_RUNTIME_STATE_UNSUPPORTED
	default:
		return managedv1.ManagedRuntimeState_MANAGED_RUNTIME_STATE_UNSPECIFIED
	}
}

func versionToProto(version *managed.Version) *managedv1.ManagedVersion {
	if version == nil {
		return nil
	}
	return &managedv1.ManagedVersion{
		Version: version.Version, Revision: version.Revision, ManifestSha256: version.ManifestSHA256,
		InstalledAt: version.InstalledAt, BinaryPath: version.BinaryPath, PreviousSha256: version.PreviousSHA256,
		AgentSha256: version.AgentSHA256,
	}
}

func planToProto(plan managed.Plan) *managedv1.ManagedPlan {
	result := &managedv1.ManagedPlan{
		TargetOs: plan.TargetOS, TargetArch: plan.TargetArch, Profile: plan.Profile, Version: plan.Version,
		Revision: plan.Revision, ManifestSha256: plan.ManifestSHA256, PreviousSha256: plan.PreviousSHA256,
		AcquiredBytes: plan.AcquiredBytes, LocalBytes: plan.LocalBytes, DownloadBytes: plan.DownloadBytes,
		RetainedBytes: plan.RetainedBytes, ReuseBytes: plan.ReuseBytes, Repair: plan.Repair,
		ReviewSha256: plan.ReviewSHA256, InstalledAt: plan.InstalledAt, BinaryPath: plan.BinaryPath,
	}
	for _, volume := range plan.Volumes {
		result.Volumes = append(result.Volumes, &managedv1.ManagedVolume{
			Id: volume.ID, Uses: append([]string(nil), volume.Uses...), Drive: volume.Drive,
			FreeBytes: volume.FreeBytes, PeakBytes: volume.PeakBytes, ReserveBytes: volume.ReserveBytes,
		})
	}
	return result
}

func sourcesToProto(sources []managed.Source) []*managedv1.ManagedReleaseSource {
	result := make([]*managedv1.ManagedReleaseSource, 0, len(sources))
	for _, source := range sources {
		result = append(result, &managedv1.ManagedReleaseSource{Id: source.ID, Name: source.Name, Detail: source.Detail})
	}
	return result
}

func removalItemsToProto(items []managed.RemovalItem) []*managedv1.ManagedRemovalItem {
	result := make([]*managedv1.ManagedRemovalItem, 0, len(items))
	for _, item := range items {
		one := &managedv1.ManagedRemovalItem{Label: item.Label, Detail: item.Detail}
		if item.HasBytes {
			bytes := item.Bytes
			one.Bytes = &bytes
		}
		result = append(result, one)
	}
	return result
}

func removalPlanToProto(plan managed.RemovalPlan) *managedv1.ManagedRemovalPlan {
	return &managedv1.ManagedRemovalPlan{
		Version: plan.Version, Revision: plan.Revision, ManifestSha256: plan.ManifestSHA256,
		PreviousSha256: plan.PreviousSHA256, BinaryPath: plan.BinaryPath, InstallDir: plan.InstallDir,
		PreviousDir: plan.PreviousDir, ReceiptPath: plan.ReceiptPath,
		RemovedBytes: plan.RemovedBytes, RetainedBytes: plan.RetainedBytes,
		Goes: removalItemsToProto(plan.Goes), Retained: removalItemsToProto(plan.Retained),
		ReviewSha256: plan.ReviewSHA256,
	}
}
