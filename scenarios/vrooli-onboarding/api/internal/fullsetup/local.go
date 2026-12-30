package fullsetup

import (
	"context"
	"runtime"
	"strings"

	installtrust "github.com/vrooli/vrooli/install"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/releaseinstall"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
)

// LocalDriver owns the real current-account signed full setup through
// internal/releaseinstall. The browser never supplies a path, URL, key or flag.
type LocalDriver struct {
	Home     string
	Release  []Source
	Platform Target

	// Test seams keep every test on disposable fixtures. Production leaves
	// these empty and uses the releaseinstall owner and compiled release anchor.
	Anchor            func() []byte
	ReviewFn          func(context.Context, releaseinstall.FullSetupRequest) (releaseinstall.FullSetupPlan, error)
	ConfirmFn         func(context.Context, releaseinstall.FullSetupRequest, string) (releaseinstall.FullSetupOutcome, error)
	VerifyFn          func(context.Context, string) (releaseinstall.FullSetupReadiness, error)
	ReviewUpgradeFn   func(context.Context, releaseinstall.FullSetupRequest) (releaseinstall.FullSetupTransitionPlan, error)
	ConfirmUpgradeFn  func(context.Context, releaseinstall.FullSetupRequest, string) (releaseinstall.FullSetupTransitionOutcome, error)
	ReviewRollbackFn  func(context.Context, string) (releaseinstall.FullSetupTransitionPlan, error)
	ConfirmRollbackFn func(context.Context, string, string) (releaseinstall.FullSetupTransitionOutcome, error)
}

func (d *LocalDriver) platform() Target {
	if d.Platform.OS != "" || d.Platform.Arch != "" {
		return d.Platform
	}
	return Target{OS: runtime.GOOS, Arch: runtime.GOARCH}
}

func (d *LocalDriver) home() (string, error) {
	if strings.TrimSpace(d.Home) != "" {
		return d.Home, nil
	}
	return config.HomeDir()
}

func (d *LocalDriver) anchor() ([]byte, error) {
	if d.Anchor != nil {
		key := d.Anchor()
		if len(strings.TrimSpace(string(key))) == 0 {
			return nil, &UnavailableError{Message: "This build has no genuine compiled release authority, so signed full setup is unavailable."}
		}
		return key, nil
	}
	key := installtrust.ReleasePublicKey()
	if len(strings.TrimSpace(string(key))) == 0 {
		return nil, &UnavailableError{Message: "This build has no genuine compiled release authority, so signed full setup is unavailable."}
	}
	return key, nil
}

func (d *LocalDriver) Sources() []Source {
	result := make([]Source, 0, len(d.Release))
	for _, source := range d.Release {
		result = append(result, source)
	}
	return result
}

func (d *LocalDriver) source(id string) (Source, error) {
	for _, source := range d.Release {
		if source.ID == id {
			return source, nil
		}
	}
	return Source{}, invalid("Choose a signed release location from the server-configured list.")
}

func releaseAddress(base, version string) string {
	if strings.TrimSpace(base) == "" {
		return ""
	}
	return strings.TrimRight(strings.TrimSpace(base), "/") + "/" + version
}

func (d *LocalDriver) request(request Request) (releaseinstall.FullSetupRequest, error) {
	home, err := d.home()
	if err != nil {
		return releaseinstall.FullSetupRequest{}, err
	}
	source, err := d.source(request.SourceID)
	if err != nil {
		return releaseinstall.FullSetupRequest{}, err
	}
	return releaseinstall.FullSetupRequest{
		Source: releaseinstall.FullSetupSource{
			ID: source.ID, ReleaseURL: releaseAddress(source.ReleaseURL, request.Version), Files: source.Files,
		},
		Version: request.Version, Revision: request.Revision, Publisher: request.Publisher,
		Profile: request.Profile, Home: home, NoResources: request.NoResources, RunSetup: request.RunSetup,
	}, nil
}

func (d *LocalDriver) Inspect(ctx context.Context) (Inspection, error) {
	target := d.platform()
	inspection := Inspection{Supported: publicbundle.Supported(publicbundle.Target{OS: target.OS, Arch: target.Arch}), Target: target}
	home, err := d.home()
	if err != nil {
		return inspection, err
	}
	verify := d.VerifyFn
	if verify == nil {
		verify = releaseinstall.VerifyFullSetup
	}
	readiness, err := verify(ctx, home)
	if err != nil {
		return inspection, err
	}
	recovery, err := releaseinstall.InspectFullSetupRecoveryStatus(ctx, home)
	if err != nil {
		return inspection, err
	}
	inspection.Readiness = readinessFromRelease(readiness)
	inspection.Recovery = recoveryFromRelease(recovery)
	inspection.Detail = readiness.Message
	return inspection, nil
}

func (d *LocalDriver) Review(ctx context.Context, request Request) (Plan, error) {
	if _, err := d.anchor(); err != nil {
		return Plan{}, err
	}
	prepared, err := d.request(request)
	if err != nil {
		return Plan{}, err
	}
	review := d.ReviewFn
	if review == nil {
		review = releaseinstall.ReviewFullSetup
	}
	plan, err := review(ctx, prepared)
	if err != nil {
		return Plan{}, err
	}
	return planFromRelease(plan), nil
}

func (d *LocalDriver) Confirm(ctx context.Context, request Request, reviewSHA256 string) (Outcome, error) {
	if _, err := d.anchor(); err != nil {
		return Outcome{}, err
	}
	prepared, err := d.request(request)
	if err != nil {
		return Outcome{}, err
	}
	confirm := d.ConfirmFn
	if confirm == nil {
		confirm = releaseinstall.ConfirmFullSetup
	}
	outcome, err := confirm(ctx, prepared, reviewSHA256)
	if err != nil {
		if outcome.Message != "" && outcome.Verification.SchemaVersion != 0 {
			mapped := outcomeFromRelease(outcome)
			mapped.Complete = false
			return mapped, nil
		}
		return Outcome{}, err
	}
	return outcomeFromRelease(outcome), nil
}

func (d *LocalDriver) ReviewUpgrade(ctx context.Context, request Request) (TransitionPlan, error) {
	if _, err := d.anchor(); err != nil {
		return TransitionPlan{}, err
	}
	prepared, err := d.request(request)
	if err != nil {
		return TransitionPlan{}, err
	}
	review := d.ReviewUpgradeFn
	if review == nil {
		review = releaseinstall.ReviewFullSetupUpgrade
	}
	plan, err := review(ctx, prepared)
	if err != nil {
		return TransitionPlan{}, err
	}
	return transitionPlanFromRelease(plan), nil
}

func (d *LocalDriver) ConfirmUpgrade(ctx context.Context, request Request, reviewSHA256 string) (TransitionOutcome, error) {
	if _, err := d.anchor(); err != nil {
		return TransitionOutcome{}, err
	}
	prepared, err := d.request(request)
	if err != nil {
		return TransitionOutcome{}, err
	}
	confirm := d.ConfirmUpgradeFn
	if confirm == nil {
		confirm = releaseinstall.ConfirmFullSetupUpgrade
	}
	outcome, err := confirm(ctx, prepared, reviewSHA256)
	if err != nil {
		mapped := transitionOutcomeFromRelease(outcome)
		if mapped.Message != "" && mapped.Verification.SchemaVersion != 0 {
			mapped.Complete = false
			return mapped, nil
		}
		return TransitionOutcome{}, err
	}
	return transitionOutcomeFromRelease(outcome), nil
}

func (d *LocalDriver) ReviewRollback(ctx context.Context) (TransitionPlan, error) {
	if _, err := d.anchor(); err != nil {
		return TransitionPlan{}, err
	}
	home, err := d.home()
	if err != nil {
		return TransitionPlan{}, err
	}
	review := d.ReviewRollbackFn
	if review == nil {
		review = releaseinstall.ReviewFullSetupRollback
	}
	plan, err := review(ctx, home)
	if err != nil {
		return TransitionPlan{}, err
	}
	return transitionPlanFromRelease(plan), nil
}

func (d *LocalDriver) ConfirmRollback(ctx context.Context, reviewSHA256 string) (TransitionOutcome, error) {
	if _, err := d.anchor(); err != nil {
		return TransitionOutcome{}, err
	}
	home, err := d.home()
	if err != nil {
		return TransitionOutcome{}, err
	}
	confirm := d.ConfirmRollbackFn
	if confirm == nil {
		confirm = releaseinstall.ConfirmFullSetupRollback
	}
	outcome, err := confirm(ctx, home, reviewSHA256)
	if err != nil {
		mapped := transitionOutcomeFromRelease(outcome)
		if mapped.Message != "" && mapped.Verification.SchemaVersion != 0 {
			mapped.Complete = false
			return mapped, nil
		}
		return TransitionOutcome{}, err
	}
	return transitionOutcomeFromRelease(outcome), nil
}

func generationRefFromRelease(ref releaseinstall.FullSetupGenerationRef) GenerationRef {
	return GenerationRef{
		ManifestSHA256: ref.ManifestSHA256, Version: ref.Version, Revision: ref.Revision,
		Channel: ref.Channel, SourceDigest: ref.SourceDigest, Publisher: ref.Publisher,
		Profile: ref.Profile, Target: Target{OS: ref.Target.OS, Arch: ref.Target.Arch},
		SourceTreeDigest: ref.SourceTreeDigest, Bytes: ref.Bytes, SnapshotSHA256: ref.SnapshotSHA256,
	}
}

func transitionPlanFromRelease(plan releaseinstall.FullSetupTransitionPlan) TransitionPlan {
	result := TransitionPlan{
		SchemaVersion: plan.SchemaVersion, Operation: plan.Operation, Supported: plan.Supported,
		State: plan.State, From: releaseFromRelease(plan.From), Release: releaseFromRelease(plan.Release),
		Target:  Target{OS: plan.Target.OS, Arch: plan.Target.Arch},
		Account: plan.Account, Profile: plan.Profile.Name,
		Location: Location{
			SourceID: plan.Location.SourceID, ReleaseURL: plan.Location.ReleaseURL, Files: plan.Location.Files,
			InstallDir: plan.Location.InstallDir, SourceDir: plan.Location.SourceDir,
		},
		Selection: Selection{
			Profile: plan.Selection.Profile, Environment: plan.Selection.Environment,
			InstallSource: plan.Selection.InstallSource, InstallNodeBundle: plan.Selection.InstallNodeBundle,
			ResourceArtifacts: plan.Selection.ResourceArtifacts, RunSetup: plan.Selection.RunSetup,
			BootstrapTools:        append([]string(nil), plan.Selection.BootstrapTools...),
			SkipGeneratedPackages: plan.Selection.SkipGeneratedPackages, SkipScenarioCLIs: plan.Selection.SkipScenarioCLIs,
			SkipResourceArtifacts: plan.Profile.SkipResourceArtifacts,
		},
		Acquisition: Acquisition{
			AcquiredBytes: plan.Acquisition.AcquiredBytes, DownloadBytes: plan.Acquisition.DownloadBytes,
			LocalBytes: plan.Acquisition.LocalBytes, ReuseBytes: plan.Acquisition.ReuseBytes, TotalBytes: plan.Acquisition.TotalBytes,
		},
		Footprint: Footprint{
			SourceArchiveBytes: plan.Footprint.SourceArchiveBytes, SourceExpandedBytes: plan.Footprint.SourceExpandedBytes,
			InstalledBytes: plan.Footprint.InstalledBytes, ReserveBytes: plan.Footprint.ReserveBytes,
			Volumes: volumesFromRelease(plan.Footprint.Volumes),
		},
		Dependencies:       dependenciesFromRelease(plan.Dependencies),
		ApprovalBoundaries: approvalBoundariesFromRelease(plan.ApprovalBoundaries),
		CurrentGeneration:  generationRefFromRelease(plan.CurrentGeneration),
		RetainedGeneration: generationRefFromRelease(plan.RetainedGeneration),
		Blockers:           blockersFromRelease(plan.Blockers),
		ReviewSHA256:       plan.ReviewSHA256,
	}
	for _, unknown := range plan.Footprint.Unknowns {
		result.Footprint.Unknowns = append(result.Footprint.Unknowns, Unknown{Item: unknown.Item, Why: unknown.Why})
	}
	return result
}

func transitionOutcomeFromRelease(outcome releaseinstall.FullSetupTransitionOutcome) TransitionOutcome {
	plan := transitionPlanFromRelease(outcome.Plan)
	return TransitionOutcome{
		Plan: plan,
		Result: Result{
			InstallDir: outcome.Result.InstallDir, BinaryPath: outcome.Result.BinaryPath,
			SourceRoot: outcome.Result.SourceRoot, ReceiptPath: outcome.Result.ReceiptPath,
			Release: plan.Release,
		},
		ReceiptPath:  outcome.ReceiptPath,
		Verification: readinessFromRelease(outcome.Verification),
		Complete:     outcome.Complete, Message: outcome.Message,
	}
}

func (d *LocalDriver) Verify(ctx context.Context) (Readiness, error) {
	if _, err := d.anchor(); err != nil {
		return Readiness{}, err
	}
	home, err := d.home()
	if err != nil {
		return Readiness{}, err
	}
	verify := d.VerifyFn
	if verify == nil {
		verify = releaseinstall.VerifyFullSetup
	}
	readiness, err := verify(ctx, home)
	if err != nil {
		return Readiness{}, err
	}
	return readinessFromRelease(readiness), nil
}

func releaseFromRelease(release releaseinstall.FullSetupRelease) Release {
	return Release{
		Version: release.Version, Revision: release.Revision, Channel: release.Channel, Dirty: release.Dirty,
		BuiltAt: release.BuiltAt, SourceDigest: release.SourceDigest, Publisher: release.Publisher,
		ManifestSHA256: release.ManifestSHA256, Targets: append([]string(nil), release.Targets...),
	}
}

func dependenciesFromRelease(dependencies []releaseinstall.FullSetupDependency) []Dependency {
	result := make([]Dependency, 0, len(dependencies))
	for _, dependency := range dependencies {
		result = append(result, Dependency{
			Name: dependency.Name, RequiredBy: dependency.RequiredBy,
			Present: dependency.Present, Detail: dependency.Detail,
			RequiredVersion: dependency.RequiredVersion,
		})
	}
	return result
}

func approvalBoundariesFromRelease(boundaries []releaseinstall.FullSetupApprovalBoundary) []ApprovalBoundary {
	result := make([]ApprovalBoundary, 0, len(boundaries))
	for _, boundary := range boundaries {
		result = append(result, ApprovalBoundary{
			Code: boundary.Code, Scope: boundary.Scope, Detail: boundary.Detail,
			Included: boundary.Included, RequiresSeparateApproval: boundary.RequiresSeparateApproval,
		})
	}
	return result
}

func blockersFromRelease(blockers []releaseinstall.FullSetupBlocker) []Blocker {
	result := make([]Blocker, 0, len(blockers))
	for _, blocker := range blockers {
		result = append(result, Blocker{
			Code: blocker.Code, Detail: blocker.Detail, Owner: blocker.Owner, Recoverable: blocker.Recoverable,
		})
	}
	return result
}

func volumesFromRelease(volumes []releaseinstall.FullSetupVolume) []Volume {
	result := make([]Volume, 0, len(volumes))
	for _, volume := range volumes {
		result = append(result, Volume{
			ID: volume.ID, Uses: append([]string(nil), volume.Uses...), Drive: volume.Drive,
			FreeBytes: volume.FreeBytes, PeakBytes: volume.PeakBytes, ReserveBytes: volume.ReserveBytes,
		})
	}
	return result
}

func planFromRelease(plan releaseinstall.FullSetupPlan) Plan {
	selection := plan.Selection
	result := Plan{
		SchemaVersion: plan.SchemaVersion, Operation: plan.Operation, Supported: plan.Supported,
		Release: releaseFromRelease(plan.Release),
		Target:  Target{OS: plan.Target.OS, Arch: plan.Target.Arch},
		Account: plan.Account, Profile: plan.Profile.Name,
		Location: Location{
			SourceID: plan.Location.SourceID, ReleaseURL: plan.Location.ReleaseURL, Files: plan.Location.Files,
			InstallDir: plan.Location.InstallDir, SourceDir: plan.Location.SourceDir,
		},
		Selection: Selection{
			Profile: selection.Profile, Environment: selection.Environment,
			InstallSource: selection.InstallSource, InstallNodeBundle: selection.InstallNodeBundle,
			ResourceArtifacts: selection.ResourceArtifacts, RunSetup: selection.RunSetup,
			BootstrapTools:        append([]string(nil), selection.BootstrapTools...),
			SkipGeneratedPackages: selection.SkipGeneratedPackages, SkipScenarioCLIs: selection.SkipScenarioCLIs,
			SkipResourceArtifacts: plan.Profile.SkipResourceArtifacts,
		},
		Acquisition: Acquisition{
			AcquiredBytes: plan.Acquisition.AcquiredBytes, DownloadBytes: plan.Acquisition.DownloadBytes,
			LocalBytes: plan.Acquisition.LocalBytes, ReuseBytes: plan.Acquisition.ReuseBytes, TotalBytes: plan.Acquisition.TotalBytes,
		},
		Footprint: Footprint{
			SourceArchiveBytes: plan.Footprint.SourceArchiveBytes, SourceExpandedBytes: plan.Footprint.SourceExpandedBytes,
			InstalledBytes: plan.Footprint.InstalledBytes, ReserveBytes: plan.Footprint.ReserveBytes,
			Volumes: volumesFromRelease(plan.Footprint.Volumes),
		},
		Dependencies:       dependenciesFromRelease(plan.Dependencies),
		ApprovalBoundaries: approvalBoundariesFromRelease(plan.ApprovalBoundaries),
		Removal: Removal{
			Owner: plan.Removal.Owner, Detail: plan.Removal.Detail,
			SeparateApproval: plan.Removal.SeparateApproval, KeepsAppData: plan.Removal.KeepsAppData,
		},
		State:        plan.State,
		Blockers:     blockersFromRelease(plan.Blockers),
		ReviewSHA256: plan.ReviewSHA256,
	}
	for _, unknown := range plan.Footprint.Unknowns {
		result.Footprint.Unknowns = append(result.Footprint.Unknowns, Unknown{Item: unknown.Item, Why: unknown.Why})
	}
	return result
}

func readinessFromRelease(readiness releaseinstall.FullSetupReadiness) Readiness {
	result := Readiness{
		SchemaVersion: readiness.SchemaVersion, State: readiness.State,
		FullHost: readiness.FullHost, Ready: readiness.Ready, Account: readiness.Account,
		Version: readiness.Version, Revision: readiness.Revision, Channel: readiness.Channel,
		SourceDigest: readiness.SourceDigest, Profile: readiness.Profile,
		InstallDir: readiness.InstallDir, BinaryPath: readiness.BinaryPath,
		SourceRoot: readiness.SourceRoot, ReceiptPath: readiness.ReceiptPath,
		Dependencies:        dependenciesFromRelease(readiness.Dependencies),
		MissingDependencies: append([]string(nil), readiness.MissingDependencies...),
		ApprovalBoundaries:  approvalBoundariesFromRelease(readiness.ApprovalBoundaries),
		Removal: Removal{
			Owner: readiness.Removal.Owner, Compatible: readiness.Removal.Compatible,
			MissingOwnership: append([]string(nil), readiness.Removal.MissingOwnership...),
			Detail:           readiness.Removal.Detail,
		},
		Blockers: blockersFromRelease(readiness.Blockers),
		Message:  readiness.Message,
	}
	for _, check := range readiness.Checks {
		result.Checks = append(result.Checks, Check{
			ID: check.ID, Label: check.Label, Required: check.Required, OK: check.OK, Detail: check.Detail,
		})
	}
	return result
}

func outcomeFromRelease(outcome releaseinstall.FullSetupOutcome) Outcome {
	plan := planFromRelease(outcome.Plan)
	return Outcome{
		Plan: plan,
		Result: Result{
			InstallDir: outcome.Result.InstallDir, BinaryPath: outcome.Result.BinaryPath,
			SourceRoot: outcome.Result.SourceRoot, ReceiptPath: outcome.Result.ReceiptPath,
			Release: plan.Release,
		},
		ReceiptPath: outcome.ReceiptPath, SetupRan: outcome.SetupRan,
		SetupExitCode: outcome.SetupExitCode,
		Verification:  readinessFromRelease(outcome.Verification),
		Complete:      outcome.Complete, Message: outcome.Message,
	}
}

func recoveryFromRelease(status releaseinstall.FullSetupRecoveryStatus) RecoveryStatus {
	return RecoveryStatus{
		SchemaVersion: status.SchemaVersion, State: status.State,
		Pending: status.Pending, PendingOperation: status.PendingOperation,
		RollbackAvailable: status.RollbackAvailable, Problem: status.Problem,
	}
}
