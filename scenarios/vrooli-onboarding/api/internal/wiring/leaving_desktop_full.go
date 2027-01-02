package wiring

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/releaseinstall"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/setup"
)

// desktopFullInstall is the read-only owner identity of the separately
// installed full local Vrooli platform on a packaged desktop host. The desktop
// shell itself is never part of this identity.
type desktopFullInstall struct {
	Present     bool
	State       string
	Blocked     string
	Root        string
	Version     string
	InstallDir  string
	SourceRoot  string
	ReceiptPath string
}

// desktopFullIdentityForLeaving reads the releaseinstall owner identity.
// Tests replace it with a disposable fixture identity so production wiring can
// still run against real cliinstall planning and removal.
var desktopFullIdentityForLeaving = productionDesktopFullIdentity

// desktopFullUninstallerFor uses the same approved cliinstall owner and
// frozen-plan contract as the standard uninstall path, with the packaged
// desktop's accounting remover seam.
var desktopFullUninstallerFor = func(root, home string) (cliinstall.ManagedUninstaller, error) {
	return cliinstall.NewManagedUninstaller(root, home, managedRemover(home))
}

// errNoDesktopFullRemovalPlan tells Verify that the requested id is not a
// cliinstall frozen plan (for example a managed-runtime review digest), so the
// existing managed-runtime verification path may handle it.
var errNoDesktopFullRemovalPlan = errors.New("no frozen desktop full-setup removal plan")

func productionDesktopFullIdentity(ctx context.Context, home string) (desktopFullInstall, error) {
	identity, err := releaseinstall.IdentifyFullSetupInstallation(ctx, home)
	if err != nil {
		return desktopFullInstall{}, err
	}
	return classifyDesktopFullIdentity(identity, home), nil
}

// fullSetupContractRoot derives only the repository-contract location needed
// by cliinstall for its layout and protected work paths from the owner's
// verified source digest. It reads no receipt or source pointer and never
// supplies removal targets; every target still comes from the cliinstall
// ownership ledger after the releaseinstall identity has verified the install.
func fullSetupContractRoot(home, sourceDigest string) (string, error) {
	sourceDigest = strings.TrimSpace(sourceDigest)
	if sourceDigest == "" || strings.ContainsAny(sourceDigest, `/\`) {
		return "", fmt.Errorf("installed source digest is unavailable")
	}
	root := filepath.Clean(repocontract.SourceRootInCache(home, sourceDigest))
	if !pathWithinPath(root, repocontract.SourceCacheRoot(home)) {
		return "", fmt.Errorf("source is outside the managed source cache")
	}
	if _, err := os.Stat(filepath.Join(root, ".vrooli", "repo-contract.json")); err != nil {
		return "", fmt.Errorf("installed source contract is unavailable")
	}
	return root, nil
}

func classifyDesktopFullIdentity(identity releaseinstall.FullSetupInstallationIdentity, home string) desktopFullInstall {
	present := identity.Present || (identity.State != "" && identity.State != "absent" && identity.State != "managed-minimal")
	out := desktopFullInstall{
		Present: present, State: identity.State, Version: identity.Version,
	}
	if !present {
		return out
	}
	switch identity.State {
	case "ready", "installed", "setup-failed":
	default:
		out.Blocked = "This full Vrooli installation is partial, damaged or changed. Vrooli will not remove it automatically. Keep it and repair or review the installation first."
		return out
	}
	if !identity.RemovalCompatible {
		out.Blocked = "Some installed paths are not recorded as owned by Vrooli, so this full Vrooli installation will not be removed automatically."
		return out
	}
	if !identity.Managed {
		out.Blocked = "This full Vrooli installation has an interrupted setup or has not passed every removal check. Vrooli will not remove it automatically."
		return out
	}
	root, err := fullSetupContractRoot(home, identity.SourceDigest)
	if err != nil {
		out.Blocked = "The Vrooli source is a checkout or lies outside Vrooli's own source cache. Vrooli will not remove it automatically; the source stays on this computer."
		return out
	}
	out.Root = root
	out.SourceRoot = root
	return out
}

func pathWithinPath(path, root string) bool {
	path, root = filepath.Clean(strings.TrimSpace(path)), filepath.Clean(strings.TrimSpace(root))
	if path == "" || root == "" || path == "." || root == "." {
		return false
	}
	if path == root {
		return true
	}
	return strings.HasPrefix(path, root+string(filepath.Separator))
}

func pathOverlapsPath(a, b string) bool {
	a, b = filepath.Clean(strings.TrimSpace(a)), filepath.Clean(strings.TrimSpace(b))
	if a == "" || b == "" || a == "." || b == "." {
		return false
	}
	return pathWithinPath(a, b) || pathWithinPath(b, a)
}

// desktopProtectedPaths are things the packaged desktop Leaving path must
// never touch, even if a ledger or fixture erroneously lists them.
func desktopProtectedPaths() []string {
	var roots []string
	if bundle := strings.TrimSpace(os.Getenv("BUNDLE_ROOT")); bundle != "" {
		roots = append(roots, filepath.Clean(bundle))
	}
	if running := leavingRunningHost(); running != "" {
		roots = append(roots, running)
	}
	return roots
}

func desktopShellOverlap(entries []cliinstall.InstallEntry) error {
	roots := desktopProtectedPaths()
	for _, entry := range entries {
		for _, root := range roots {
			if pathOverlapsPath(entry.Path, root) {
				return fmt.Errorf("the planned removal touches the Vrooli desktop app or its bundle, so it will not run automatically; the desktop app stays")
			}
		}
	}
	return nil
}

func desktopProtectedItem() setup.LeavingItem {
	return setup.LeavingItem{
		Label:  "The Vrooli desktop app itself",
		Detail: "Kept. This removes only the separately recorded Vrooli platform installation. The desktop app you open stays and is not changed.",
	}
}

func desktopFullGuidance(dataFolder string, retained []cliinstall.UninstallDecision) ([]setup.LeavingItem, []setup.LeavingItem) {
	work := dataFolder
	if work == "" {
		work = "the Vrooli folder in your home folder"
	}
	recovery := []setup.LeavingItem{
		{Label: "Close Vrooli and every app", Detail: "Close the apps and terminals that use this Vrooli installation before approving removal. Open files can stop the removal partway."},
		{Label: "Keep your recovery sheet and keys", Detail: "Removal never makes a new copy and never mints a credential. Keep the recovery sheet you made before you leave. Your work, keys and backups stay."},
		{Label: "If removal stops partway", Detail: "Review what remains and try the same reviewed plan again. Only the frozen entries are retried; no new paths are discovered."},
		{Label: "The desktop app stays", Detail: "The Vrooli desktop app is not removed or changed. Remove the app itself with your computer's settings if you want it gone."},
	}
	reinstall := []setup.LeavingItem{
		{Label: "Install Vrooli again", Detail: "Download Vrooli again from vrooli.com, install it and open it."},
		{Label: "Find the work that stayed", Detail: "Your work, keys and backups stay in " + work + ". Open the app in Vrooli to use them again."},
		{Label: "Use your recovery sheet", Detail: "If you move to another computer, open the keys with the recovery sheet you kept."},
	}
	if len(retained) > 0 {
		var paths []string
		for _, item := range retained {
			paths = append(paths, item.Path)
		}
		reinstall = append(reinstall, setup.LeavingItem{Label: "Kept folders", Detail: strings.Join(paths, ", ")})
	}
	return recovery, reinstall
}

func desktopFullPlanOf(plan cliinstall.UninstallPlan) setup.LeavingPlan {
	out := leavingPlanOf(plan)
	folder, _ := config.VrooliHome()
	out.Recovery, out.Reinstall = desktopFullGuidance(folder, plan.Retained)
	out.Unsupported = append(out.Unsupported, desktopProtectedItem())
	out.ApplyCommand, out.VerifyCommand = "", ""
	return out
}

func desktopFullRunOf(verification cliinstall.UninstallVerification, folder string) setup.LeavingRun {
	out := leavingRunOf(verification, folder)
	out.Recovery, out.Reinstall = desktopFullGuidance(folder, verification.Retained)
	out.Unsupported = append(out.Unsupported, desktopProtectedItem())
	out.ApplyCommand, out.VerifyCommand = "", ""
	return out
}

func desktopFullState(ctx context.Context, identity desktopFullInstall, home, hostname string) (setup.LeavingState, error) {
	state := setup.LeavingState{Hostname: hostname, Scope: "all"}
	folder, _ := config.VrooliHome()
	state.Recovery, state.Reinstall = desktopFullGuidance(folder, nil)
	state.Unsupported = []setup.LeavingItem{desktopProtectedItem()}
	if identity.Blocked != "" {
		state.Blocked = identity.Blocked
		return state, nil
	}
	if hostname == "" {
		state.Blocked = "We could not read the name of this computer, so a removal plan cannot be confirmed here."
		return state, nil
	}
	owner, err := desktopFullUninstallerFor(identity.Root, home)
	if err != nil {
		state.Blocked = "The recorded full Vrooli installation cannot be planned safely: " + err.Error()
		return state, nil
	}
	plan, err := owner.Preview(cliinstall.UninstallRequest{
		Mode: cliinstall.UninstallPlanMode, Scope: cliinstall.ScopeAll, ConfirmTarget: hostname,
		KeepData: true, RunningHostPath: leavingRunningHost(),
	})
	if err != nil {
		state.Blocked = "The recorded full Vrooli installation cannot be planned safely: " + leavingReason(err)
		return state, nil
	}
	if err := desktopShellOverlap(plan.Remove); err != nil {
		state.Blocked = err.Error()
		return state, nil
	}
	state.Goes = removalItems(plan.Remove)
	state.Retained = decisionItems(plan.Retained, true)
	state.Unsupported = append(state.Unsupported, decisionItems(plan.CannotAttribute, false)...)
	state.ReclaimableBytes, state.RetainedBytes = plan.ReclaimableBytes, plan.RetainedBytes
	state.Recovery, state.Reinstall = desktopFullGuidance(folder, plan.Retained)
	if resume, resumeErr := (leaving{}).desktopFullResume(ctx, identity, home, hostname); resumeErr == nil && resume != nil {
		state.Resume = resume
	}
	return state, nil
}

func (leaving) desktopFullPlan(ctx context.Context, identity desktopFullInstall, home, scope string, keepData bool) (setup.LeavingPlan, error) {
	hostname := liveHostname()
	if identity.Blocked != "" {
		return setup.LeavingPlan{Blocked: identity.Blocked, Hostname: hostname, Scope: scope, KeepData: keepData}, nil
	}
	if !keepData {
		return setup.LeavingPlan{}, fmt.Errorf("%w: the desktop full platform removal keeps app data; leave keep-data on", setup.ErrLeavingInvalid)
	}
	if hostname == "" {
		return setup.LeavingPlan{}, fmt.Errorf("%w: we could not read the name of this computer", setup.ErrLeavingBlocked)
	}
	owner, err := desktopFullUninstallerFor(identity.Root, home)
	if err != nil {
		return setup.LeavingPlan{}, fmt.Errorf("%w: %s", setup.ErrLeavingBlocked, err.Error())
	}
	plan, err := owner.Plan(cliinstall.UninstallRequest{
		Mode: cliinstall.UninstallPlanMode, Scope: cliinstall.InstallScope(scope),
		ConfirmTarget: hostname, KeepData: keepData, RunningHostPath: leavingRunningHost(),
	})
	if err != nil {
		return setup.LeavingPlan{}, leavingError(err)
	}
	if err := desktopShellOverlap(plan.Remove); err != nil {
		return setup.LeavingPlan{}, fmt.Errorf("%w: %s", setup.ErrLeavingBlocked, err.Error())
	}
	return desktopFullPlanOf(plan), nil
}

func (leaving) desktopFullConfirm(ctx context.Context, identity desktopFullInstall, home, planID, reviewVersion, confirmName string, keepData bool) (setup.LeavingPlan, error) {
	hostname := liveHostname()
	if identity.Blocked != "" {
		return setup.LeavingPlan{}, fmt.Errorf("%w: %s", setup.ErrLeavingBlocked, identity.Blocked)
	}
	if !keepData {
		return setup.LeavingPlan{}, fmt.Errorf("%w: the desktop full platform removal keeps app data; leave keep-data on", setup.ErrLeavingInvalid)
	}
	if hostname == "" {
		return setup.LeavingPlan{}, fmt.Errorf("%w: we could not read the name of this computer", setup.ErrLeavingBlocked)
	}
	if !strings.EqualFold(strings.TrimSpace(confirmName), hostname) {
		return setup.LeavingPlan{}, fmt.Errorf("%w: the computer name did not match the live hostname", setup.ErrLeavingRefused)
	}
	owner, err := desktopFullUninstallerFor(identity.Root, home)
	if err != nil {
		return setup.LeavingPlan{}, fmt.Errorf("%w: %s", setup.ErrLeavingBlocked, err.Error())
	}
	plan, err := owner.Recheck(cliinstall.UninstallRequest{
		Mode: cliinstall.UninstallRecheckMode, PlanID: strings.TrimSpace(planID),
		ConfirmTarget: strings.TrimSpace(confirmName), KeepData: keepData, RunningHostPath: leavingRunningHost(),
	})
	if err != nil {
		return setup.LeavingPlan{}, leavingError(err)
	}
	if err := desktopShellOverlap(plan.Remove); err != nil {
		return setup.LeavingPlan{}, fmt.Errorf("%w: %s", setup.ErrLeavingBlocked, err.Error())
	}
	if reviewVersion != reviewVersionOf(plan) {
		return setup.LeavingPlan{}, fmt.Errorf("%w: the reviewed version does not match this frozen plan. Make a new plan and review it again", setup.ErrLeavingStale)
	}
	out := desktopFullPlanOf(plan)
	out.Recheck = "The plan, ownership record, disk state and options still match."
	return out, nil
}

func (leaving) desktopFullExecute(ctx context.Context, identity desktopFullInstall, home, hostname string, request setup.LeavingRunRequest) (setup.LeavingRun, error) {
	if identity.Blocked != "" {
		return setup.LeavingRun{
			PlanID: request.PlanID, ReviewVersion: request.ReviewVersion, Hostname: hostname,
			Scope: request.Scope, KeepData: request.KeepData, Outcome: "blocked",
			Message: identity.Blocked, Blocked: identity.Blocked,
		}, nil
	}
	if hostname == "" {
		return setup.LeavingRun{}, fmt.Errorf("%w: we could not read the name of this computer", setup.ErrLeavingBlocked)
	}
	if !strings.EqualFold(strings.TrimSpace(request.ConfirmName), hostname) {
		return setup.LeavingRun{}, fmt.Errorf("%w: the computer name did not match the live hostname", setup.ErrLeavingRefused)
	}
	if !request.ApproveIrreversible {
		return setup.LeavingRun{}, fmt.Errorf("%w: separate approval of irreversible removal is required", setup.ErrLeavingInvalid)
	}
	if !request.KeepData {
		return setup.LeavingRun{}, fmt.Errorf("%w: the desktop full platform removal keeps app data; leave keep-data on", setup.ErrLeavingInvalid)
	}
	owner, err := desktopFullUninstallerFor(identity.Root, home)
	if err != nil {
		return setup.LeavingRun{}, fmt.Errorf("%w: %s", setup.ErrLeavingBlocked, err.Error())
	}
	scope := cliinstall.InstallScope(strings.TrimSpace(request.Scope))
	if scope == "" {
		scope = cliinstall.ScopeAll
	}
	rechecked, err := owner.Recheck(cliinstall.UninstallRequest{
		Mode: cliinstall.UninstallRecheckMode, PlanID: strings.TrimSpace(request.PlanID),
		ConfirmTarget: strings.TrimSpace(request.ConfirmName), KeepData: request.KeepData,
		RunningHostPath: leavingRunningHost(),
	})
	if err != nil {
		return setup.LeavingRun{}, leavingError(err)
	}
	if err := desktopShellOverlap(rechecked.Remove); err != nil {
		return setup.LeavingRun{}, fmt.Errorf("%w: %s", setup.ErrLeavingBlocked, err.Error())
	}
	if strings.TrimSpace(request.ReviewVersion) != reviewVersionOf(rechecked) {
		return setup.LeavingRun{}, fmt.Errorf("%w: the reviewed version does not match this frozen plan. Make a new plan and review it again", setup.ErrLeavingStale)
	}
	apply := cliinstall.UninstallRequest{
		Mode: cliinstall.UninstallApplyMode, PlanID: strings.TrimSpace(request.PlanID),
		Scope:         scope,
		ConfirmTarget: strings.TrimSpace(request.ConfirmName), KeepData: request.KeepData,
		ReviewVersion: strings.TrimSpace(request.ReviewVersion), ExplicitlyApproved: request.ApproveIrreversible,
		RunningHostPath: leavingRunningHost(),
	}
	receipt, applyErr := owner.ApplyApproved(apply)
	if applyErr != nil && receipt.PlanID == "" {
		return setup.LeavingRun{}, leavingError(applyErr)
	}
	verifyReq := cliinstall.UninstallRequest{
		Mode: cliinstall.UninstallVerifyMode, PlanID: apply.PlanID,
		Scope: apply.Scope, ConfirmTarget: strings.TrimSpace(request.ConfirmName),
		ReviewVersion: apply.ReviewVersion, KeepData: request.KeepData,
	}
	verification, verifyErr := owner.Verify(verifyReq)
	if verifyErr != nil {
		if applyErr != nil {
			return setup.LeavingRun{}, leavingError(applyErr)
		}
		return setup.LeavingRun{}, leavingError(verifyErr)
	}
	folder, _ := config.VrooliHome()
	run := desktopFullRunOf(verification, folder)
	run.ReviewVersion = strings.TrimSpace(request.ReviewVersion)
	run.Hostname = strings.TrimSpace(request.ConfirmName)
	run.Retryable = !run.Complete
	if applyErr == nil && verification.Complete {
		run.Outcome = "removed"
		run.Message = "Removal finished. Every frozen entry was observed gone, your kept items remain, and the desktop app stays."
	} else {
		run.Outcome = "partial"
		run.Retryable = true
		run.Message = "Removal stopped before every frozen entry was observed gone. Review what remains, then try the same plan again."
		if applyErr != nil {
			run.Message += " " + leavingReason(applyErr)
		}
	}
	return run, nil
}

func (leaving) desktopFullVerify(ctx context.Context, identity desktopFullInstall, home, hostname string, request setup.LeavingRunRequest) (setup.LeavingRun, error) {
	if identity.Blocked != "" {
		return setup.LeavingRun{
			PlanID: request.PlanID, ReviewVersion: request.ReviewVersion, Hostname: hostname,
			Scope: request.Scope, KeepData: request.KeepData, Outcome: "blocked",
			Message: identity.Blocked, Blocked: identity.Blocked,
		}, nil
	}
	if hostname == "" {
		return setup.LeavingRun{}, fmt.Errorf("%w: we could not read the name of this computer", setup.ErrLeavingBlocked)
	}
	owner, err := desktopFullUninstallerFor(identity.Root, home)
	if err != nil {
		return setup.LeavingRun{}, fmt.Errorf("%w: %s", setup.ErrLeavingBlocked, err.Error())
	}
	verification, err := owner.Verify(cliinstall.UninstallRequest{
		Mode: cliinstall.UninstallVerifyMode, PlanID: strings.TrimSpace(request.PlanID),
		Scope: cliinstall.InstallScope(strings.TrimSpace(request.Scope)), ConfirmTarget: hostname,
		ReviewVersion: strings.TrimSpace(request.ReviewVersion), KeepData: request.KeepData,
	})
	if err != nil {
		return setup.LeavingRun{}, leavingError(err)
	}
	folder, _ := config.VrooliHome()
	run := desktopFullRunOf(verification, folder)
	run.ReviewVersion = strings.TrimSpace(request.ReviewVersion)
	run.Hostname = hostname
	run.Retryable = !run.Complete
	if run.Complete {
		run.Message = "Every frozen entry was observed gone; the desktop app stays."
	} else {
		run.Message = "Some frozen entries remain or could not be checked. The same plan can be retried with its approval."
	}
	return run, nil
}

// desktopFullVerifyRemoved verifies the exact previously authorized full-setup
// removal plan after the releaseinstall identity is gone. It recovers only the
// cliinstall frozen plan from account state, checks that the plan carries the
// canonical full-setup removal footprint, and then observes it through the same
// cliinstall owner. Client inputs are identifiers only; all removal paths come
// from the authenticated frozen plan.
func (leaving) desktopFullVerifyRemoved(ctx context.Context, home, hostname string, request setup.LeavingRunRequest) (setup.LeavingRun, error) {
	if hostname == "" {
		return setup.LeavingRun{}, fmt.Errorf("%w: we could not read the name of this computer", setup.ErrLeavingBlocked)
	}
	planID := strings.TrimSpace(request.PlanID)
	reviewVersion := strings.TrimSpace(request.ReviewVersion)
	if planID == "" || reviewVersion == "" {
		return setup.LeavingRun{}, fmt.Errorf("%w: a plan id and its review version are required", setup.ErrLeavingInvalid)
	}
	if !request.KeepData {
		return setup.LeavingRun{}, fmt.Errorf("%w: the desktop full platform removal keeps app data; leave keep-data on", setup.ErrLeavingInvalid)
	}
	verifyRequest := cliinstall.UninstallRequest{
		Mode: cliinstall.UninstallVerifyMode, PlanID: planID,
		Scope: cliinstall.InstallScope(strings.TrimSpace(request.Scope)), ConfirmTarget: hostname,
		ReviewVersion: reviewVersion, KeepData: request.KeepData,
	}
	plan, err := cliinstall.LoadManagedUninstallPlan(home, verifyRequest)
	if err != nil {
		var safety *cliinstall.SafetyError
		if errors.As(err, &safety) && safety.Code == "plan_required" {
			return setup.LeavingRun{}, errNoDesktopFullRemovalPlan
		}
		return setup.LeavingRun{}, leavingError(err)
	}
	if !releaseinstall.FullSetupRemovalPlanMatches(home, plan) {
		return setup.LeavingRun{}, fmt.Errorf("%w: the frozen removal plan does not belong to this full Vrooli installation", setup.ErrLeavingRefused)
	}
	verification, err := cliinstall.VerifyManagedUninstallPlan(home, verifyRequest)
	if err != nil {
		return setup.LeavingRun{}, leavingError(err)
	}
	folder, _ := config.VrooliHome()
	run := desktopFullRunOf(verification, folder)
	run.ReviewVersion = reviewVersion
	run.Hostname = hostname
	run.Retryable = !run.Complete
	if run.Complete {
		run.Message = "Every frozen entry was observed gone; the desktop app stays."
	} else {
		run.Message = "Some frozen entries remain or could not be checked. The same plan can be retried with its approval."
	}
	_ = ctx
	return run, nil
}

func (leaving) desktopFullResume(ctx context.Context, identity desktopFullInstall, home, hostname string) (*setup.LeavingResume, error) {
	if identity.Blocked != "" {
		return nil, nil
	}
	if hostname == "" {
		return nil, nil
	}
	owner, err := desktopFullUninstallerFor(identity.Root, home)
	if err != nil {
		return nil, nil
	}
	plan, found, err := owner.IncompletePlan()
	if err != nil || !found {
		return nil, err
	}
	verification, err := owner.Verify(cliinstall.UninstallRequest{
		Mode: cliinstall.UninstallVerifyMode, PlanID: plan.ID,
		ConfirmTarget: hostname, ReviewVersion: cliinstall.ReviewVersion(plan), KeepData: plan.KeepData,
	})
	if err != nil {
		return nil, nil
	}
	folder, _ := config.VrooliHome()
	recovery, reinstall := desktopFullGuidance(folder, verification.Retained)
	return &setup.LeavingResume{
		PlanID: plan.ID, ReviewVersion: cliinstall.ReviewVersion(plan), PlanHash: plan.PlanHash,
		Hostname: plan.Target, Scope: string(plan.Scope), KeepData: plan.KeepData,
		Partial: !verification.Complete, Retryable: true,
		Goes: removalItems(plan.Remove), Removed: receiptItems(verification.Removed),
		Remaining: receiptItems(verification.Remaining), NotChecked: receiptItems(verification.NotChecked),
		Retained: decisionItems(verification.Retained, true), Recovery: recovery, Reinstall: reinstall,
		ReclaimableBytes: verification.ReclaimableBytes, RetainedBytes: verification.RetainedBytes,
		Note: "A previous desktop removal stopped before every frozen entry was observed gone. Review what remains and retry the same plan with its review version; the desktop app stays.",
	}, nil
}
