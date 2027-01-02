package fullsetuphandler

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	managedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/managed"
	managedv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/managed/managedv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/fullsetup"
)

type connectHandler struct {
	managedv1connect.UnimplementedFullSetupServiceHandler
	service *fullsetup.Service
}

func NewConnectHandler(service *fullsetup.Service) managedv1connect.FullSetupServiceHandler {
	return &connectHandler{service: service}
}

func localOnly(target string) error {
	if target != "" && target != "local" {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("the signed full local setup is only for the computer that runs Cepheus"))
	}
	return nil
}

func asConnect(err error) error {
	var connectErr *connect.Error
	if errors.As(err, &connectErr) {
		return connectErr
	}
	var invalidErr *fullsetup.InvalidError
	if errors.As(err, &invalidErr) {
		return connect.NewError(connect.CodeInvalidArgument, errors.New(invalidErr.Message))
	}
	var unavailableErr *fullsetup.UnavailableError
	if errors.As(err, &unavailableErr) {
		return connect.NewError(connect.CodeUnavailable, errors.New(unavailableErr.Message))
	}
	var refusedErr *fullsetup.RefusedError
	if errors.As(err, &refusedErr) {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New(refusedErr.Message))
	}
	return connect.NewError(connect.CodeFailedPrecondition, err)
}

func (h *connectHandler) GetFullSetup(ctx context.Context, req *connect.Request[managedv1.GetFullSetupRequest]) (*connect.Response[managedv1.GetFullSetupResponse], error) {
	if err := localOnly(req.Msg.GetTarget()); err != nil {
		return nil, err
	}
	status, err := h.service.Status(ctx)
	if err != nil {
		return nil, asConnect(err)
	}
	response := &managedv1.GetFullSetupResponse{
		Computer: h.computer(), Readiness: readinessToProto(status.Readiness),
		Supported: status.Supported, TargetOs: status.Target.OS, TargetArch: status.Target.Arch,
		DefaultSourceId: status.DefaultSourceID, Profiles: append([]string(nil), status.Profiles...),
		SuggestedVersion: status.SuggestedVersion, Detail: status.Detail,
		Recovery: recoveryToProto(status.Recovery),
	}
	for _, source := range status.Sources {
		response.Sources = append(response.Sources, &managedv1.FullSetupReleaseSource{Id: source.ID, Name: source.Name, Detail: source.Detail})
	}
	return connect.NewResponse(response), nil
}

func (h *connectHandler) ReviewFullSetup(ctx context.Context, req *connect.Request[managedv1.ReviewFullSetupRequest]) (*connect.Response[managedv1.ReviewFullSetupResponse], error) {
	if err := localOnly(req.Msg.GetTarget()); err != nil {
		return nil, err
	}
	plan, err := h.service.Review(ctx, requestFrom(req.Msg.GetSourceId(), req.Msg.GetVersion(), req.Msg.GetRevision(), req.Msg.GetPublisher(), req.Msg.GetProfile(), req.Msg.GetNoResources(), req.Msg.GetRunSetup()))
	if err != nil {
		return nil, asConnect(err)
	}
	return connect.NewResponse(&managedv1.ReviewFullSetupResponse{Computer: h.computer(), Plan: planToProto(plan)}), nil
}

func (h *connectHandler) ConfirmFullSetup(ctx context.Context, req *connect.Request[managedv1.ConfirmFullSetupRequest]) (*connect.Response[managedv1.ConfirmFullSetupResponse], error) {
	if err := localOnly(req.Msg.GetTarget()); err != nil {
		return nil, err
	}
	outcome, err := h.service.Confirm(ctx, fullsetup.ConfirmRequest{
		Request:      requestFrom(req.Msg.GetSourceId(), req.Msg.GetVersion(), req.Msg.GetRevision(), req.Msg.GetPublisher(), req.Msg.GetProfile(), req.Msg.GetNoResources(), req.Msg.GetRunSetup()),
		ReviewSHA256: req.Msg.GetReviewSha256(),
	})
	if err != nil {
		return nil, asConnect(err)
	}
	return connect.NewResponse(&managedv1.ConfirmFullSetupResponse{Computer: h.computer(), Outcome: outcomeToProto(outcome)}), nil
}

func (h *connectHandler) VerifyFullSetup(ctx context.Context, req *connect.Request[managedv1.VerifyFullSetupRequest]) (*connect.Response[managedv1.VerifyFullSetupResponse], error) {
	if err := localOnly(req.Msg.GetTarget()); err != nil {
		return nil, err
	}
	readiness, err := h.service.Verify(ctx)
	if err != nil {
		return nil, asConnect(err)
	}
	return connect.NewResponse(&managedv1.VerifyFullSetupResponse{Computer: h.computer(), Readiness: readinessToProto(readiness)}), nil
}

func (h *connectHandler) ReviewFullSetupUpgrade(ctx context.Context, req *connect.Request[managedv1.ReviewFullSetupRequest]) (*connect.Response[managedv1.ReviewFullSetupUpgradeResponse], error) {
	if err := localOnly(req.Msg.GetTarget()); err != nil {
		return nil, err
	}
	plan, err := h.service.ReviewUpgrade(ctx, requestFrom(req.Msg.GetSourceId(), req.Msg.GetVersion(), req.Msg.GetRevision(), req.Msg.GetPublisher(), req.Msg.GetProfile(), req.Msg.GetNoResources(), req.Msg.GetRunSetup()))
	if err != nil {
		return nil, asConnect(err)
	}
	return connect.NewResponse(&managedv1.ReviewFullSetupUpgradeResponse{Computer: h.computer(), Plan: transitionPlanToProto(plan)}), nil
}

func (h *connectHandler) ConfirmFullSetupUpgrade(ctx context.Context, req *connect.Request[managedv1.ConfirmFullSetupRequest]) (*connect.Response[managedv1.ConfirmFullSetupUpgradeResponse], error) {
	if err := localOnly(req.Msg.GetTarget()); err != nil {
		return nil, err
	}
	outcome, err := h.service.ConfirmUpgrade(ctx, fullsetup.ConfirmRequest{
		Request:      requestFrom(req.Msg.GetSourceId(), req.Msg.GetVersion(), req.Msg.GetRevision(), req.Msg.GetPublisher(), req.Msg.GetProfile(), req.Msg.GetNoResources(), req.Msg.GetRunSetup()),
		ReviewSHA256: req.Msg.GetReviewSha256(),
	})
	if err != nil {
		return nil, asConnect(err)
	}
	return connect.NewResponse(&managedv1.ConfirmFullSetupUpgradeResponse{Computer: h.computer(), Outcome: transitionOutcomeToProto(outcome)}), nil
}

func (h *connectHandler) ReviewFullSetupRollback(ctx context.Context, req *connect.Request[managedv1.ReviewFullSetupRollbackRequest]) (*connect.Response[managedv1.ReviewFullSetupRollbackResponse], error) {
	if err := localOnly(req.Msg.GetTarget()); err != nil {
		return nil, err
	}
	plan, err := h.service.ReviewRollback(ctx)
	if err != nil {
		return nil, asConnect(err)
	}
	return connect.NewResponse(&managedv1.ReviewFullSetupRollbackResponse{Computer: h.computer(), Plan: transitionPlanToProto(plan)}), nil
}

func (h *connectHandler) ConfirmFullSetupRollback(ctx context.Context, req *connect.Request[managedv1.ConfirmFullSetupRollbackRequest]) (*connect.Response[managedv1.ConfirmFullSetupRollbackResponse], error) {
	if err := localOnly(req.Msg.GetTarget()); err != nil {
		return nil, err
	}
	outcome, err := h.service.ConfirmRollback(ctx, fullsetup.TransitionConfirmRequest{ReviewSHA256: req.Msg.GetReviewSha256()})
	if err != nil {
		return nil, asConnect(err)
	}
	return connect.NewResponse(&managedv1.ConfirmFullSetupRollbackResponse{Computer: h.computer(), Outcome: transitionOutcomeToProto(outcome)}), nil
}

func requestFrom(source, version, revision, publisher, profile string, noResources, runSetup bool) fullsetup.Request {
	return fullsetup.Request{SourceID: source, Version: version, Revision: revision, Publisher: publisher, Profile: profile, NoResources: noResources, RunSetup: runSetup}
}

func (h *connectHandler) computer() *libraryv1.Computer {
	if h.service == nil || h.service.ThisComputer == nil {
		return nil
	}
	return h.service.ThisComputer()
}

func releaseToProto(release fullsetup.Release) *managedv1.FullSetupRelease {
	return &managedv1.FullSetupRelease{
		Version: release.Version, Revision: release.Revision, Channel: release.Channel, Dirty: release.Dirty,
		BuiltAt: release.BuiltAt, SourceDigest: release.SourceDigest, Publisher: release.Publisher,
		ManifestSha256: release.ManifestSHA256, Targets: append([]string(nil), release.Targets...),
	}
}

func volumeToProto(volume fullsetup.Volume) *managedv1.ManagedVolume {
	return &managedv1.ManagedVolume{
		Id: volume.ID, Uses: append([]string(nil), volume.Uses...), Drive: volume.Drive,
		FreeBytes: volume.FreeBytes, PeakBytes: volume.PeakBytes, ReserveBytes: volume.ReserveBytes,
	}
}

func dependencyToProto(dependency fullsetup.Dependency) *managedv1.FullSetupDependency {
	return &managedv1.FullSetupDependency{
		Name: dependency.Name, RequiredBy: dependency.RequiredBy,
		Present: dependency.Present, Detail: dependency.Detail,
		RequiredVersion: dependency.RequiredVersion,
	}
}

func dependenciesToProto(dependencies []fullsetup.Dependency) []*managedv1.FullSetupDependency {
	result := make([]*managedv1.FullSetupDependency, 0, len(dependencies))
	for _, dependency := range dependencies {
		result = append(result, dependencyToProto(dependency))
	}
	return result
}

func approvalBoundariesToProto(boundaries []fullsetup.ApprovalBoundary) []*managedv1.FullSetupApprovalBoundary {
	result := make([]*managedv1.FullSetupApprovalBoundary, 0, len(boundaries))
	for _, boundary := range boundaries {
		result = append(result, &managedv1.FullSetupApprovalBoundary{
			Code: boundary.Code, Scope: boundary.Scope, Detail: boundary.Detail,
			Included: boundary.Included, RequiresSeparateApproval: boundary.RequiresSeparateApproval,
		})
	}
	return result
}

func removalToProto(removal fullsetup.Removal) *managedv1.FullSetupRemoval {
	return &managedv1.FullSetupRemoval{
		Owner: removal.Owner, Compatible: removal.Compatible,
		MissingOwnership: append([]string(nil), removal.MissingOwnership...), Detail: removal.Detail,
		SeparateApproval: removal.SeparateApproval, KeepsAppData: removal.KeepsAppData,
	}
}

func blockersToProto(blockers []fullsetup.Blocker) []*managedv1.FullSetupBlocker {
	result := make([]*managedv1.FullSetupBlocker, 0, len(blockers))
	for _, blocker := range blockers {
		result = append(result, &managedv1.FullSetupBlocker{
			Code: blocker.Code, Detail: blocker.Detail, Owner: blocker.Owner, Recoverable: blocker.Recoverable,
		})
	}
	return result
}

func planToProto(plan fullsetup.Plan) *managedv1.FullSetupPlan {
	result := &managedv1.FullSetupPlan{
		SchemaVersion: int32(plan.SchemaVersion), Operation: plan.Operation, Supported: plan.Supported,
		Release: releaseToProto(plan.Release),
		Target:  &managedv1.FullSetupTarget{Os: plan.Target.OS, Arch: plan.Target.Arch},
		Account: plan.Account, Profile: plan.Profile,
		Location: &managedv1.FullSetupLocation{
			SourceId: plan.Location.SourceID, ReleaseUrl: plan.Location.ReleaseURL, Files: plan.Location.Files,
			InstallDir: plan.Location.InstallDir, SourceDir: plan.Location.SourceDir,
		},
		Selection: &managedv1.FullSetupSelection{
			Profile: plan.Selection.Profile, Environment: plan.Selection.Environment,
			InstallSource: plan.Selection.InstallSource, InstallNodeBundle: plan.Selection.InstallNodeBundle,
			ResourceArtifacts: plan.Selection.ResourceArtifacts, RunSetup: plan.Selection.RunSetup,
			BootstrapTools:        append([]string(nil), plan.Selection.BootstrapTools...),
			SkipGeneratedPackages: plan.Selection.SkipGeneratedPackages, SkipScenarioClis: plan.Selection.SkipScenarioCLIs,
			SkipResourceArtifacts: plan.Selection.SkipResourceArtifacts,
		},
		Acquisition: &managedv1.FullSetupAcquisition{
			AcquiredBytes: plan.Acquisition.AcquiredBytes, DownloadBytes: plan.Acquisition.DownloadBytes,
			LocalBytes: plan.Acquisition.LocalBytes, ReuseBytes: plan.Acquisition.ReuseBytes, TotalBytes: plan.Acquisition.TotalBytes,
		},
		Footprint: &managedv1.FullSetupFootprint{
			SourceArchiveBytes: plan.Footprint.SourceArchiveBytes, SourceExpandedBytes: plan.Footprint.SourceExpandedBytes,
			InstalledBytes: plan.Footprint.InstalledBytes, ReserveBytes: plan.Footprint.ReserveBytes,
		},
		Dependencies:       dependenciesToProto(plan.Dependencies),
		ApprovalBoundaries: approvalBoundariesToProto(plan.ApprovalBoundaries),
		Removal:            removalToProto(plan.Removal),
		State:              plan.State,
		Blockers:           blockersToProto(plan.Blockers),
		ReviewSha256:       plan.ReviewSHA256,
	}
	for _, volume := range plan.Footprint.Volumes {
		result.Footprint.Volumes = append(result.Footprint.Volumes, volumeToProto(volume))
	}
	for _, unknown := range plan.Footprint.Unknowns {
		result.Footprint.Unknowns = append(result.Footprint.Unknowns, &managedv1.FullSetupUnknown{Item: unknown.Item, Why: unknown.Why})
	}
	return result
}

func readinessToProto(readiness fullsetup.Readiness) *managedv1.FullSetupReadiness {
	result := &managedv1.FullSetupReadiness{
		SchemaVersion: int32(readiness.SchemaVersion), State: readiness.State,
		FullHost: readiness.FullHost, Ready: readiness.Ready, Account: readiness.Account,
		Version: readiness.Version, Revision: readiness.Revision, Channel: readiness.Channel,
		SourceDigest: readiness.SourceDigest, Profile: readiness.Profile,
		InstallDir: readiness.InstallDir, BinaryPath: readiness.BinaryPath,
		SourceRoot: readiness.SourceRoot, ReceiptPath: readiness.ReceiptPath,
		Dependencies:        dependenciesToProto(readiness.Dependencies),
		MissingDependencies: append([]string(nil), readiness.MissingDependencies...),
		ApprovalBoundaries:  approvalBoundariesToProto(readiness.ApprovalBoundaries),
		Removal:             removalToProto(readiness.Removal),
		Blockers:            blockersToProto(readiness.Blockers),
		Message:             readiness.Message,
	}
	for _, check := range readiness.Checks {
		result.Checks = append(result.Checks, &managedv1.FullSetupCheck{
			Id: check.ID, Label: check.Label, Required: check.Required, Ok: check.OK, Detail: check.Detail,
		})
	}
	return result
}

func outcomeToProto(outcome fullsetup.Outcome) *managedv1.FullSetupOutcome {
	return &managedv1.FullSetupOutcome{
		Plan: planToProto(outcome.Plan),
		Result: &managedv1.FullSetupResult{
			InstallDir: outcome.Result.InstallDir, BinaryPath: outcome.Result.BinaryPath,
			SourceRoot: outcome.Result.SourceRoot, ReceiptPath: outcome.Result.ReceiptPath,
			Release: releaseToProto(outcome.Result.Release),
		},
		ReceiptPath: outcome.ReceiptPath, SetupRan: outcome.SetupRan,
		SetupExitCode: int32(outcome.SetupExitCode),
		Verification:  readinessToProto(outcome.Verification),
		Complete:      outcome.Complete, Message: outcome.Message,
	}
}

func generationRefToProto(ref fullsetup.GenerationRef) *managedv1.FullSetupGenerationRef {
	return &managedv1.FullSetupGenerationRef{
		ManifestSha256: ref.ManifestSHA256, Version: ref.Version, Revision: ref.Revision,
		Channel: ref.Channel, SourceDigest: ref.SourceDigest, Publisher: ref.Publisher,
		Profile: ref.Profile, Target: &managedv1.FullSetupTarget{Os: ref.Target.OS, Arch: ref.Target.Arch},
		SourceTreeDigest: ref.SourceTreeDigest, Bytes: ref.Bytes, SnapshotSha256: ref.SnapshotSHA256,
	}
}

func transitionPlanToProto(plan fullsetup.TransitionPlan) *managedv1.FullSetupTransitionPlan {
	result := &managedv1.FullSetupTransitionPlan{
		SchemaVersion: int32(plan.SchemaVersion), Operation: plan.Operation, Supported: plan.Supported,
		State: plan.State, From: releaseToProto(plan.From), Release: releaseToProto(plan.Release),
		Target:  &managedv1.FullSetupTarget{Os: plan.Target.OS, Arch: plan.Target.Arch},
		Account: plan.Account, Profile: plan.Profile,
		Location: &managedv1.FullSetupLocation{
			SourceId: plan.Location.SourceID, ReleaseUrl: plan.Location.ReleaseURL, Files: plan.Location.Files,
			InstallDir: plan.Location.InstallDir, SourceDir: plan.Location.SourceDir,
		},
		Selection: &managedv1.FullSetupSelection{
			Profile: plan.Selection.Profile, Environment: plan.Selection.Environment,
			InstallSource: plan.Selection.InstallSource, InstallNodeBundle: plan.Selection.InstallNodeBundle,
			ResourceArtifacts: plan.Selection.ResourceArtifacts, RunSetup: plan.Selection.RunSetup,
			BootstrapTools:        append([]string(nil), plan.Selection.BootstrapTools...),
			SkipGeneratedPackages: plan.Selection.SkipGeneratedPackages, SkipScenarioClis: plan.Selection.SkipScenarioCLIs,
			SkipResourceArtifacts: plan.Selection.SkipResourceArtifacts,
		},
		Acquisition: &managedv1.FullSetupAcquisition{
			AcquiredBytes: plan.Acquisition.AcquiredBytes, DownloadBytes: plan.Acquisition.DownloadBytes,
			LocalBytes: plan.Acquisition.LocalBytes, ReuseBytes: plan.Acquisition.ReuseBytes, TotalBytes: plan.Acquisition.TotalBytes,
		},
		Footprint: &managedv1.FullSetupFootprint{
			SourceArchiveBytes: plan.Footprint.SourceArchiveBytes, SourceExpandedBytes: plan.Footprint.SourceExpandedBytes,
			InstalledBytes: plan.Footprint.InstalledBytes, ReserveBytes: plan.Footprint.ReserveBytes,
		},
		Dependencies:       dependenciesToProto(plan.Dependencies),
		ApprovalBoundaries: approvalBoundariesToProto(plan.ApprovalBoundaries),
		CurrentGeneration:  generationRefToProto(plan.CurrentGeneration),
		RetainedGeneration: generationRefToProto(plan.RetainedGeneration),
		Blockers:           blockersToProto(plan.Blockers),
		ReviewSha256:       plan.ReviewSHA256,
	}
	for _, volume := range plan.Footprint.Volumes {
		result.Footprint.Volumes = append(result.Footprint.Volumes, volumeToProto(volume))
	}
	for _, unknown := range plan.Footprint.Unknowns {
		result.Footprint.Unknowns = append(result.Footprint.Unknowns, &managedv1.FullSetupUnknown{Item: unknown.Item, Why: unknown.Why})
	}
	return result
}

func transitionOutcomeToProto(outcome fullsetup.TransitionOutcome) *managedv1.FullSetupTransitionOutcome {
	return &managedv1.FullSetupTransitionOutcome{
		Plan: transitionPlanToProto(outcome.Plan),
		Result: &managedv1.FullSetupResult{
			InstallDir: outcome.Result.InstallDir, BinaryPath: outcome.Result.BinaryPath,
			SourceRoot: outcome.Result.SourceRoot, ReceiptPath: outcome.Result.ReceiptPath,
			Release: releaseToProto(outcome.Result.Release),
		},
		ReceiptPath:  outcome.ReceiptPath,
		Verification: readinessToProto(outcome.Verification),
		Complete:     outcome.Complete, Message: outcome.Message,
	}
}

func recoveryToProto(status fullsetup.RecoveryStatus) *managedv1.FullSetupRecoveryStatus {
	state := managedv1.FullSetupRecoveryState_FULL_SETUP_RECOVERY_STATE_UNSPECIFIED
	switch status.State {
	case fullsetup.RecoveryStateNone:
		state = managedv1.FullSetupRecoveryState_FULL_SETUP_RECOVERY_STATE_NONE
	case fullsetup.RecoveryStateRetained:
		state = managedv1.FullSetupRecoveryState_FULL_SETUP_RECOVERY_STATE_RETAINED
	case fullsetup.RecoveryStatePending:
		state = managedv1.FullSetupRecoveryState_FULL_SETUP_RECOVERY_STATE_PENDING
	case fullsetup.RecoveryStateProblem:
		state = managedv1.FullSetupRecoveryState_FULL_SETUP_RECOVERY_STATE_PROBLEM
	}
	return &managedv1.FullSetupRecoveryStatus{
		State: state, Pending: status.Pending, PendingOperation: status.PendingOperation,
		RollbackAvailable: status.RollbackAvailable, Problem: status.Problem,
	}
}
