package managed

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/releaseinstall"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
	setupcontract "github.com/vrooli/vrooli/packages/setup-contract"
)

// ReleaseSource is one server-trusted signed release location. Either Files
// names an absolute local media folder configured by the operator, or BaseURL
// is a credential-free HTTPS release address for the fixed version.
type ReleaseSource struct {
	ID      string
	Name    string
	Detail  string
	BaseURL string
	Files   string
}

// LocalDriver owns the real current-account install, repair, update and
// rollback through internal/releaseinstall. The browser never supplies a path,
// command or environment value.
type LocalDriver struct {
	Home        string
	InstallDir  string
	Platform    Platform
	Release     []ReleaseSource
	GOOS        string
	GOARCH      string
	Prepare     func(context.Context, releaseinstall.PrepareRuntimeOptions) (releaseinstall.PreparedRuntime, error)
	Installed   func(context.Context, releaseinstall.Options) (releaseinstall.Result, error)
	ReadReceipt func(string) (releaseinstall.Receipt, bool, error)
	Verify      func(context.Context, string) (releaseinstall.RuntimeIdentity, bool, error)
	Retained    func(context.Context, string) (releaseinstall.RetainedRuntime, bool, error)
	Recover     func(context.Context, string, string, string) (releaseinstall.Result, error)
	// Removal hooks keep removal tests on disposable fixtures. Production uses
	// the releaseinstall owner's authenticated review and removal.
	RemovalAvailable func(context.Context, string) (bool, string, error)
	ReviewRemovalFn  func(context.Context, string) (releaseinstall.RuntimeRemovalPlan, error)
	ConfirmRemovalFn func(context.Context, string, string) (releaseinstall.RuntimeRemovalResult, error)
	VerifyRemovalFn  func(context.Context, string, string) (releaseinstall.RuntimeRemovalResult, error)
}

func (d *LocalDriver) platform() Platform {
	if d.Platform.OS != "" || d.Platform.Arch != "" {
		return d.Platform
	}
	goos, goarch := runtime.GOOS, runtime.GOARCH
	if d.GOOS != "" {
		goos = d.GOOS
	}
	if d.GOARCH != "" {
		goarch = d.GOARCH
	}
	return Platform{OS: goos, Arch: goarch}
}

func (d *LocalDriver) home() (string, error) {
	if strings.TrimSpace(d.Home) != "" {
		return d.Home, nil
	}
	return config.HomeDir()
}

func (d *LocalDriver) installDir(home string) string {
	if strings.TrimSpace(d.InstallDir) != "" {
		return d.InstallDir
	}
	return publicbundle.RuntimeBinDir(home)
}

func (d *LocalDriver) readReceipt(home string) (releaseinstall.Receipt, bool, error) {
	if d.ReadReceipt != nil {
		return d.ReadReceipt(home)
	}
	return releaseinstall.ReadReceipt(home)
}

func (d *LocalDriver) verify(ctx context.Context, home string) (releaseinstall.RuntimeIdentity, bool, error) {
	if d.Verify != nil {
		return d.Verify(ctx, home)
	}
	return releaseinstall.VerifiedRuntime(ctx, home)
}

func (d *LocalDriver) retained(ctx context.Context, home string) (releaseinstall.RetainedRuntime, bool, error) {
	if d.Retained != nil {
		return d.Retained(ctx, home)
	}
	return releaseinstall.VerifiedPreviousRuntime(ctx, home)
}

func (d *LocalDriver) prepare(ctx context.Context, options releaseinstall.PrepareRuntimeOptions) (releaseinstall.PreparedRuntime, error) {
	if d.Prepare != nil {
		return d.Prepare(ctx, options)
	}
	return releaseinstall.PrepareRuntime(ctx, options)
}

func (d *LocalDriver) installed(ctx context.Context, options releaseinstall.Options) (releaseinstall.Result, error) {
	if d.Installed != nil {
		return d.Installed(ctx, options)
	}
	return releaseinstall.Install(ctx, options)
}

func (d *LocalDriver) recover(ctx context.Context, home, current, previous string) (releaseinstall.Result, error) {
	if d.Recover != nil {
		return d.Recover(ctx, home, current, previous)
	}
	return releaseinstall.RecoverRuntime(ctx, home, current, previous)
}

func (d *LocalDriver) removalAvailable(ctx context.Context, home string) (bool, string, error) {
	if d.RemovalAvailable != nil {
		return d.RemovalAvailable(ctx, home)
	}
	return releaseinstall.RuntimeRemovalAvailable(ctx, home)
}

func (d *LocalDriver) removalSupported() error {
	platform := d.platform()
	if platform.OS != "windows" || platform.Arch != "amd64" {
		return errors.New("the managed connection is for Windows x64. Apps that work offline keep working without it.")
	}
	return nil
}

func (d *LocalDriver) Sources() []Source {
	result := make([]Source, 0, len(d.Release))
	for _, source := range d.Release {
		result = append(result, Source{ID: source.ID, Name: source.Name, Detail: source.Detail})
	}
	return result
}

func (d *LocalDriver) source(id string) (ReleaseSource, error) {
	for _, source := range d.Release {
		if source.ID == id {
			return source, nil
		}
	}
	return ReleaseSource{}, fmt.Errorf("choose a release location from the available list")
}

func (d *LocalDriver) address(source ReleaseSource, version string) string {
	if source.BaseURL == "" {
		return ""
	}
	return strings.TrimRight(source.BaseURL, "/") + "/" + version
}

func (d *LocalDriver) Inspect(ctx context.Context) (Inspection, error) {
	platform := d.platform()
	inspection := Inspection{Platform: platform, Supported: platform.OS == "windows" && platform.Arch == "amd64"}
	if !inspection.Supported {
		inspection.SupportedReason = "The managed connection is for Windows x64. Apps that work offline keep working without it."
		return inspection, nil
	}
	home, err := d.home()
	if err != nil {
		return inspection, err
	}
	receipt, found, err := d.readReceipt(home)
	if err != nil {
		return inspection, err
	}
	if _, err := os.Lstat(repocontract.SourceRootPointerPath(home)); err == nil {
		inspection.External, inspection.ExternalReason = true, "This account already has a source installation. Keep it separate from the managed connection."
		return inspection, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return inspection, err
	}
	if !found {
		return inspection, nil
	}
	if receipt.Runtime == nil {
		inspection.External, inspection.ExternalReason = true, "This account already has a different installation. The managed connection keeps it separate and does not replace it."
		return inspection, nil
	}
	current := versionFromReceipt(receipt)
	inspection.Managed, inspection.Current = true, current
	identity, verified, verifyErr := d.verify(ctx, home)
	if verifyErr == nil && verified {
		current.AgentSHA256 = identity.AgentSHA256
		inspection.Verified = true
		available, reason, removalErr := d.removalAvailable(ctx, home)
		if removalErr != nil {
			inspection.RemovalReason = "The managed runtime removal could not be checked safely: " + removalErr.Error()
		} else {
			inspection.RemovalAvailable, inspection.RemovalReason = available, reason
		}
	} else {
		inspection.Damage = "The installed release is missing or damaged. Repair it or go back to the release kept before it."
		available, reason, removalErr := d.removalAvailable(ctx, home)
		if removalErr != nil {
			inspection.RemovalReason = "The managed runtime removal could not be checked safely: " + removalErr.Error()
		} else {
			inspection.RemovalAvailable, inspection.RemovalReason = available, reason
		}
	}
	previous, hasPrevious, previousErr := d.retained(ctx, home)
	switch {
	case previousErr != nil:
		if hasPrevious {
			inspection.PreviousProblem = "The earlier release is not intact. Install a fixed release to restore a tested copy."
		}
	case hasPrevious:
		inspection.Previous = &Version{
			Version: previous.Version, Revision: previous.Revision, ManifestSHA256: previous.ManifestSHA256,
			BinaryPath: previous.BinaryPath, AgentSHA256: previous.AgentSHA256,
		}
	}
	return inspection, nil
}

func versionFromReceipt(receipt releaseinstall.Receipt) *Version {
	version := &Version{
		Version: receipt.Version, Revision: receipt.Revision, InstalledAt: receipt.InstalledAt, BinaryPath: receipt.BinaryPath,
	}
	if receipt.Runtime != nil {
		version.ManifestSHA256 = receipt.Runtime.ManifestSHA256
		version.PreviousSHA256 = receipt.Runtime.PreviousSHA256
	}
	return version
}

func (d *LocalDriver) Review(ctx context.Context, request Request) (Plan, error) {
	_, _, options, cleanup, err := d.selection(ctx, request, true)
	if err != nil {
		return Plan{}, err
	}
	defer cleanup()
	result, err := d.installed(ctx, options)
	if err != nil {
		return Plan{}, err
	}
	if result.Plan == nil {
		return Plan{}, errors.New("the release installer did not describe this release")
	}
	return fromRuntimePlan(*result.Plan), nil
}

func (d *LocalDriver) Confirm(ctx context.Context, request ConfirmRequest) (Outcome, error) {
	home, _, options, cleanup, err := d.selection(ctx, request.Request, false)
	if err != nil {
		return Outcome{}, err
	}
	defer cleanup()
	options.Runtime.ReviewedSHA256 = request.ReviewSHA256
	result, err := d.installed(ctx, options)
	if err != nil {
		return Outcome{}, err
	}
	if result.BinaryPath == "" || result.Plan == nil {
		return Outcome{}, errors.New("the release installer did not confirm the connection")
	}
	identity, verified, err := d.verify(ctx, home)
	if err != nil || !verified {
		return Outcome{}, errors.New("the release was recorded but could not be verified. Review it and try again")
	}
	installed := versionFromReceipt(identity.Receipt)
	installed.AgentSHA256 = identity.AgentSHA256
	return Outcome{Plan: ptrPlan(fromRuntimePlan(*result.Plan)), Installed: installed}, nil
}

func (d *LocalDriver) selection(ctx context.Context, request Request, review bool) (string, ReleaseSource, releaseinstall.Options, func(), error) {
	platform := d.platform()
	if platform.OS != "windows" || platform.Arch != "amd64" {
		return "", ReleaseSource{}, releaseinstall.Options{}, nil, errors.New("The managed connection is for Windows x64. Apps that work offline keep working without it.")
	}
	home, err := d.home()
	if err != nil {
		return "", ReleaseSource{}, releaseinstall.Options{}, nil, err
	}
	source, err := d.source(request.SourceID)
	if err != nil {
		return "", ReleaseSource{}, releaseinstall.Options{}, nil, err
	}
	target := publicbundle.Target{OS: platform.OS, Arch: platform.Arch}
	address := d.address(source, request.Version)
	prepared, err := d.prepare(ctx, releaseinstall.PrepareRuntimeOptions{Target: target, Version: request.Version, ReleaseBaseURL: address, Files: source.Files})
	if err != nil {
		if source.Files != "" {
			return "", ReleaseSource{}, releaseinstall.Options{}, nil, fmt.Errorf("the signed release files on this computer do not offer the matching signed release %s. Add the matching signed release files or choose another release location: %w", request.Version, err)
		}
		return "", ReleaseSource{}, releaseinstall.Options{}, nil, err
	}
	cleanup := prepared.Close
	options := releaseinstall.Options{
		ReleaseBaseURL: address, ManifestPath: prepared.ManifestPath, SignaturePath: prepared.SignaturePath,
		PublicKeyPath: prepared.PublicKeyPath, BinaryPath: prepared.BinaryPath, SidecarPath: prepared.SidecarPath,
		Home: home, InstallDir: d.installDir(home), InstallSource: false, NoPathUpdate: true,
		Profile: setupcontract.ProfileMinimal, GOOS: platform.OS, GOARCH: platform.Arch,
		Runtime: &releaseinstall.RuntimeSelection{
			Target: target, Version: request.Version, Files: source.Files, ReviewOnly: review,
			ReviewedSHA256: "", Repair: request.Repair,
		},
	}
	return home, source, options, cleanup, nil
}

func (d *LocalDriver) ReviewRollback(ctx context.Context) (RollbackPlan, error) {
	home, receipt, err := d.accountReceipt()
	if err != nil {
		return RollbackPlan{}, err
	}
	previous, found, err := d.retained(ctx, home)
	if err != nil || !found {
		if found {
			return RollbackPlan{}, errors.New("the earlier release is not intact. Install a fixed release to restore a tested copy")
		}
		return RollbackPlan{}, errors.New("no earlier release is kept on this account")
	}
	plan := RollbackPlan{
		CurrentVersion: receipt.Version, CurrentManifestSHA256: receipt.Runtime.ManifestSHA256,
		PreviousVersion: previous.Version, PreviousManifestSHA256: previous.ManifestSHA256,
	}
	digest, err := rollbackDigest(receipt.Runtime.Binding, plan)
	if err != nil {
		return RollbackPlan{}, err
	}
	plan.ReviewSHA256 = digest
	return plan, nil
}

func (d *LocalDriver) ConfirmRollback(ctx context.Context, request RollbackConfirm) (Version, error) {
	home, _, err := d.accountReceipt()
	if err != nil {
		return Version{}, err
	}
	fresh, err := d.ReviewRollback(ctx)
	if err != nil {
		return Version{}, err
	}
	if fresh.ReviewSHA256 != request.ReviewSHA256 || fresh.CurrentManifestSHA256 != request.CurrentManifestSHA256 || fresh.PreviousManifestSHA256 != request.PreviousManifestSHA256 {
		return Version{}, errors.New("the reviewed release or its recovery copy changed. Review it again")
	}
	if _, err := d.recover(ctx, home, request.CurrentManifestSHA256, request.PreviousManifestSHA256); err != nil {
		return Version{}, err
	}
	identity, verified, err := d.verify(ctx, home)
	if err != nil || !verified {
		return Version{}, errors.New("the earlier release was selected but could not be verified. Review it and try again")
	}
	version := versionFromReceipt(identity.Receipt)
	version.AgentSHA256 = identity.AgentSHA256
	return *version, nil
}

func (d *LocalDriver) ReviewRemoval(ctx context.Context) (RemovalPlan, error) {
	if err := d.removalSupported(); err != nil {
		return RemovalPlan{}, err
	}
	home, err := d.home()
	if err != nil {
		return RemovalPlan{}, err
	}
	var plan releaseinstall.RuntimeRemovalPlan
	if d.ReviewRemovalFn != nil {
		plan, err = d.ReviewRemovalFn(ctx, home)
	} else {
		plan, err = releaseinstall.ReviewRuntimeRemoval(ctx, home)
	}
	if err != nil {
		return RemovalPlan{}, err
	}
	return removalPlanFromRuntime(plan), nil
}

func (d *LocalDriver) ConfirmRemoval(ctx context.Context, request RemovalConfirm) (RemovalOutcome, error) {
	if err := d.removalSupported(); err != nil {
		return RemovalOutcome{}, err
	}
	home, err := d.home()
	if err != nil {
		return RemovalOutcome{}, err
	}
	var result releaseinstall.RuntimeRemovalResult
	if d.ConfirmRemovalFn != nil {
		result, err = d.ConfirmRemovalFn(ctx, home, request.ReviewSHA256)
	} else {
		result, err = releaseinstall.ConfirmRuntimeRemoval(ctx, home, request.ReviewSHA256)
	}
	if err != nil {
		return RemovalOutcome{}, err
	}
	return removalOutcomeFromRuntime(result), nil
}

func (d *LocalDriver) VerifyRemoval(ctx context.Context, review string) (RemovalVerification, error) {
	if err := d.removalSupported(); err != nil {
		return RemovalVerification{}, err
	}
	home, err := d.home()
	if err != nil {
		return RemovalVerification{}, err
	}
	if d.VerifyRemovalFn != nil {
		result, verifyErr := d.VerifyRemovalFn(ctx, home, review)
		if verifyErr != nil {
			return RemovalVerification{}, verifyErr
		}
		return removalVerificationFromRuntime(result), nil
	}
	receipt, found, err := d.readReceipt(home)
	if err != nil {
		return RemovalVerification{}, err
	}
	if found && receipt.Runtime == nil {
		return RemovalVerification{}, errors.New("this account has a different installation. Keep it separate from the managed connection.")
	}
	plan, err := releaseinstall.ReviewRuntimeRemoval(ctx, home)
	if err != nil {
		if !found && strings.Contains(err.Error(), "no managed runtime selection") {
			return RemovalVerification{Complete: true, Removed: []RemovalItem{}, Remaining: []RemovalItem{}, Retained: []RemovalItem{}, Message: "No managed runtime remains."}, nil
		}
		return RemovalVerification{}, err
	}
	if plan.ReviewSHA256 != review {
		return RemovalVerification{}, errors.New("the managed runtime removal review is stale. Review it again.")
	}
	result, err := releaseinstall.VerifyRuntimeRemoval(ctx, home, plan)
	if err != nil {
		return RemovalVerification{}, err
	}
	return removalVerificationFromRuntime(result), nil
}

func removalItemFromRuntime(item releaseinstall.RuntimeRemovalItem) RemovalItem {
	return RemovalItem{Label: item.Label, Detail: item.Detail, Bytes: item.Bytes, HasBytes: item.HasBytes}
}

func removalItemsFromRuntime(items []releaseinstall.RuntimeRemovalItem) []RemovalItem {
	result := make([]RemovalItem, 0, len(items))
	for _, item := range items {
		result = append(result, removalItemFromRuntime(item))
	}
	return result
}

func removalPlanFromRuntime(plan releaseinstall.RuntimeRemovalPlan) RemovalPlan {
	return RemovalPlan{
		Version: plan.Version, Revision: plan.Revision, ManifestSHA256: plan.ManifestSHA256,
		PreviousSHA256: plan.PreviousSHA256, BinaryPath: plan.BinaryPath, InstallDir: plan.InstallDir,
		PreviousDir: plan.PreviousDir, ReceiptPath: plan.ReceiptPath,
		RemovedBytes: plan.RemovedBytes, RetainedBytes: plan.RetainedBytes,
		Goes: removalItemsFromRuntime(plan.Goes), Retained: removalItemsFromRuntime(plan.Retained),
		ReviewSHA256: plan.ReviewSHA256, InProgress: plan.InProgress,
	}
}

func removalOutcomeFromRuntime(result releaseinstall.RuntimeRemovalResult) RemovalOutcome {
	return RemovalOutcome{
		Plan: removalPlanFromRuntime(result.Plan), Removed: removalItemsFromRuntime(result.Removed),
		Remaining: removalItemsFromRuntime(result.Remaining), Retained: removalItemsFromRuntime(result.Plan.Retained),
		Complete: result.Complete, Message: result.Message,
	}
}

func removalVerificationFromRuntime(result releaseinstall.RuntimeRemovalResult) RemovalVerification {
	return RemovalVerification{
		Complete: result.Complete, Removed: removalItemsFromRuntime(result.Removed),
		Remaining: removalItemsFromRuntime(result.Remaining), Retained: removalItemsFromRuntime(result.Plan.Retained),
		Message: result.Message,
	}
}

func (d *LocalDriver) accountReceipt() (string, releaseinstall.Receipt, error) {
	home, err := d.home()
	if err != nil {
		return "", releaseinstall.Receipt{}, err
	}
	receipt, found, err := d.readReceipt(home)
	if err != nil {
		return "", receipt, err
	}
	if !found || receipt.Runtime == nil {
		return "", receipt, errors.New("this account has no managed connection to recover")
	}
	return home, receipt, nil
}

func rollbackDigest(binding string, plan RollbackPlan) (string, error) {
	raw, err := json.Marshal([]string{
		"managed-rollback-v1", binding, plan.CurrentVersion, plan.CurrentManifestSHA256,
		plan.PreviousVersion, plan.PreviousManifestSHA256,
	})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func fromRuntimePlan(plan releaseinstall.RuntimePlan) Plan {
	result := Plan{
		TargetOS: plan.Target.OS, TargetArch: plan.Target.Arch, Profile: plan.Profile,
		Version: plan.Version, Revision: plan.Revision, ManifestSHA256: plan.ManifestSHA256,
		PreviousSHA256: plan.PreviousSHA256, AcquiredBytes: plan.AcquiredBytes,
		LocalBytes: plan.LocalBytes, DownloadBytes: plan.DownloadBytes,
		RetainedBytes: plan.RetainedBytes, ReuseBytes: plan.ReuseBytes, Repair: plan.Repair,
		ReviewSHA256: plan.ReviewSHA256,
	}
	for _, volume := range plan.Volumes {
		result.Volumes = append(result.Volumes, Volume{
			ID: volume.ID, Uses: append([]string(nil), volume.Uses...), Drive: volume.Drive,
			FreeBytes: volume.FreeBytes, PeakBytes: volume.PeakBytes, ReserveBytes: volume.ReserveBytes,
		})
	}
	return result
}

func ptrPlan(plan Plan) *Plan { return &plan }
