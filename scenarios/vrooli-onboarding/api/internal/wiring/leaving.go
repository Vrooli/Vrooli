package wiring

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/managed"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/setup"
)

const desktopLeavingBlocked = "Use your computer's settings to remove the Vrooli app. That removes the app you open, not the Vrooli platform. No separately owned managed Vrooli runtime is installed for this account to remove here."

// leaving reads the installation ownership record and plans through the
// cliinstall owner. Reads and planning never construct a remover; managed
// execution uses the explicitly approved managed seam.
type leaving struct{}

// managedRemover is the production remover seam for the managed path. Tests
// replace it with a recorder so no test deletes host state.
var managedRemover = func(home string) cliinstall.Remover { return cliinstall.NewFileRemover(home) }

func liveHostname() string {
	name, err := os.Hostname()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(name)
}

// leavingRunningHost keeps the currently running shell/process out of any
// managed removal, even when the ownership record lists its path.
func leavingRunningHost() string {
	executable, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, resolveErr := filepath.EvalSymlinks(executable); resolveErr == nil {
		return filepath.Clean(resolved)
	}
	return filepath.Clean(executable)
}

func leavingEnvironment() (root, home, hostname string, desktop bool, blocked string, err error) {
	hostname = liveHostname()
	pinned := appinstall.DesktopPin() != "" || (strings.TrimSpace(os.Getenv("VROOLI_ROOT")) == "" && strings.TrimSpace(os.Getenv("BUNDLE_ROOT")) != "")
	if pinned {
		home, err = config.HomeDir()
		if err != nil {
			return "", "", hostname, true, "", err
		}
		return "", home, hostname, true, "", nil
	}
	root = strings.TrimSpace(os.Getenv("VROOLI_ROOT"))
	if root == "" {
		roots, resolveErr := installation.ResolveRoots()
		if resolveErr != nil {
			return "", "", hostname, false, "This copy of Vrooli cannot prepare a removal plan: " + resolveErr.Error(), nil
		}
		root = strings.TrimSpace(roots.RepoRoot)
	}
	if root == "" {
		home, err = config.HomeDir()
		if err != nil {
			return "", "", hostname, true, "", err
		}
		return "", home, hostname, true, desktopLeavingBlocked, nil
	}
	home, err = config.HomeDir()
	if err != nil {
		return "", "", hostname, false, "", err
	}
	return root, home, hostname, false, "", nil
}

func leavingAccess() (cliinstall.UninstallPlanner, string, bool, string, error) {
	root, home, hostname, desktop, blocked, err := leavingEnvironment()
	if err != nil || desktop || blocked != "" {
		return nil, hostname, desktop, blocked, err
	}
	planner, err := cliinstall.NewUninstallPlanner(root, home)
	if err != nil {
		return nil, hostname, false, "This copy of Vrooli cannot prepare a removal plan: " + err.Error(), nil
	}
	return planner, hostname, false, "", nil
}

func leavingManaged() (cliinstall.ManagedUninstaller, string, bool, string, error) {
	root, home, hostname, desktop, blocked, err := leavingEnvironment()
	if err != nil || desktop || blocked != "" {
		return nil, hostname, desktop, blocked, err
	}
	managed, err := cliinstall.NewManagedUninstaller(root, home, managedRemover(home))
	if err != nil {
		return nil, hostname, false, "This copy of Vrooli cannot prepare a removal plan: " + err.Error(), nil
	}
	return managed, hostname, false, "", nil
}

type managedRemoval interface {
	ReviewRemoval(context.Context) (managed.RemovalPlan, error)
	ConfirmRemoval(context.Context, managed.RemovalConfirm) (managed.RemovalOutcome, error)
	VerifyRemoval(context.Context, string) (managed.RemovalVerification, error)
}

// managedRemovalForLeaving is the managed runtime removal owner for packaged
// desktop Cepheus. Tests replace it with a disposable fixture service.
var managedRemovalForLeaving = func() managedRemoval { return Managed(nil) }

func desktopManagedFallback(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "no managed runtime selection") ||
		strings.Contains(msg, "different installation") ||
		strings.Contains(msg, "source installation") ||
		strings.Contains(msg, "windows x64")
}

func leavingManagedFailure(err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "changed") || strings.Contains(lower, "review the removal again") || strings.Contains(lower, "stale") || strings.Contains(lower, "review the exact"):
		return fmt.Errorf("%w: %s. Make a new plan and review it again", setup.ErrLeavingStale, msg)
	case strings.Contains(lower, "approval"):
		return fmt.Errorf("%w: %s", setup.ErrLeavingInvalid, msg)
	case strings.Contains(lower, "no managed runtime selection") || strings.Contains(lower, "different installation") || strings.Contains(lower, "source installation") || strings.Contains(lower, "windows x64"):
		return fmt.Errorf("%w: %s", setup.ErrLeavingBlocked, msg)
	default:
		return fmt.Errorf("%w: %s", setup.ErrLeavingRefused, msg)
	}
}

func managedLeavingItems(items []managed.RemovalItem) []setup.LeavingItem {
	result := make([]setup.LeavingItem, 0, len(items))
	for _, item := range items {
		result = append(result, setup.LeavingItem{Label: item.Label, Detail: item.Detail, Bytes: item.Bytes, HasBytes: item.HasBytes})
	}
	return result
}

func managedProtectedDesktop() []setup.LeavingItem {
	return []setup.LeavingItem{{
		Label:  "The Vrooli desktop app itself",
		Detail: "Kept. Remove the app you open with your computer's settings; Cepheus removes only the verified separately owned managed runtime.",
	}}
}

func managedRetainedDecisions(items []managed.RemovalItem) []cliinstall.UninstallDecision {
	result := make([]cliinstall.UninstallDecision, 0, len(items))
	for _, item := range items {
		result = append(result, cliinstall.UninstallDecision{
			InstallEntry: cliinstall.InstallEntry{Kind: cliinstall.EntryDirectory, Path: item.Detail},
			Reason:       "app data stays outside the verified managed runtime",
			Bytes:        item.Bytes,
		})
	}
	return result
}

func managedGuidance(plan managed.RemovalPlan) ([]setup.LeavingItem, []setup.LeavingItem) {
	folder, _ := config.VrooliHome()
	if folder == "" {
		folder = "the Vrooli folder in your home folder"
	}
	recovery := []setup.LeavingItem{
		{Label: "Close apps using the runtime", Detail: "Close apps or stop services that use the managed runtime. Do not delete the Vrooli desktop app; only the separately owned runtime and its receipt are removed."},
		{Label: "Keep your recovery sheet and keys", Detail: "Removal keeps your app data, keys and backups. Keep the recovery sheet you made before you leave."},
		{Label: "If removal stops partway", Detail: "Review what remains and try the same removal again. The same reviewed plan can be retried after closing programs that use it."},
	}
	reinstall := []setup.LeavingItem{
		{Label: "Install Vrooli or the runtime again", Detail: "Download Vrooli again from vrooli.com, or install the managed runtime again from Platform."},
		{Label: "Find the work that stayed", Detail: "Your work, keys and backups stay in " + folder + ". Open the app in Vrooli to use them again."},
		{Label: "Use your recovery sheet", Detail: "If you move to another computer, open the keys with the recovery sheet you kept."},
	}
	if len(plan.Retained) > 0 {
		var paths []string
		for _, item := range plan.Retained {
			paths = append(paths, item.Detail)
		}
		reinstall = append(reinstall, setup.LeavingItem{Label: "Kept folders", Detail: strings.Join(paths, ", ")})
	}
	return recovery, reinstall
}

func managedLeavingPlan(plan managed.RemovalPlan, hostname, scope string, keepData bool, recheck string) setup.LeavingPlan {
	recovery, reinstall := managedGuidance(plan)
	retained := managedLeavingItems(plan.Retained)
	return setup.LeavingPlan{
		ID: plan.ReviewSHA256, Hash: plan.ManifestSHA256, ReviewVersion: plan.ReviewSHA256,
		Hostname: hostname, Scope: scope, KeepData: keepData,
		Goes: managedLeavingItems(plan.Goes), Stays: retained,
		Unsupported: managedProtectedDesktop(), Recovery: recovery, Reinstall: reinstall,
		ReclaimableBytes: plan.RemovedBytes, RetainedBytes: plan.RetainedBytes,
		Recheck: recheck,
	}
}

func managedRunOf(hostname string, request setup.LeavingRunRequest, plan managed.RemovalPlan, complete bool, removed, remaining, retained []managed.RemovalItem, message string) setup.LeavingRun {
	recovery, reinstall := managedGuidance(plan)
	retainedItems := managedLeavingItems(retained)
	if len(retainedItems) == 0 {
		retainedItems = managedLeavingItems(plan.Retained)
	}
	outcome := "partial"
	if complete {
		outcome = "removed"
	}
	return setup.LeavingRun{
		PlanID: request.PlanID, PlanHash: plan.ManifestSHA256, ReviewVersion: request.ReviewVersion,
		Hostname: hostname, Scope: request.Scope, KeepData: request.KeepData,
		Complete: complete, Retryable: !complete, Outcome: outcome, Message: message,
		Removed: managedLeavingItems(removed), Remaining: managedLeavingItems(remaining),
		Retained: retainedItems, Stays: retainedItems, Unsupported: managedProtectedDesktop(),
		Recovery: recovery, Reinstall: reinstall,
		ReclaimableBytes: plan.RemovedBytes, RetainedBytes: plan.RetainedBytes,
	}
}

func managedResumeOf(plan managed.RemovalPlan, verification managed.RemovalVerification) *setup.LeavingResume {
	recovery, reinstall := managedGuidance(plan)
	removed, remaining := managedLeavingItems(verification.Removed), managedLeavingItems(verification.Remaining)
	retained := managedLeavingItems(verification.Retained)
	if len(retained) == 0 {
		retained = managedLeavingItems(plan.Retained)
	}
	return &setup.LeavingResume{
		PlanID: plan.ReviewSHA256, ReviewVersion: plan.ReviewSHA256, PlanHash: plan.ManifestSHA256,
		Hostname: "", Scope: "all", KeepData: true, Partial: !verification.Complete, Retryable: true,
		Goes: managedLeavingItems(plan.Goes), Removed: removed, Remaining: remaining,
		Retained: retained, Recovery: recovery, Reinstall: reinstall,
		ReclaimableBytes: plan.RemovedBytes, RetainedBytes: plan.RetainedBytes,
		Note: "A previous managed runtime removal stopped before every reviewed path was observed gone. Continue the same plan to retry it without discovering new paths.",
	}
}

func (leaving) Command() string {
	name := liveHostname()
	if name == "" {
		name = "<name of this computer>"
	}
	_, _, desktop, blocked, _ := leavingAccess()
	if desktop || blocked != "" {
		return ""
	}
	return "vrooli uninstall --plan --scope all --confirm-target " + quoteCommandArg(name)
}

func (leaving) Installed(context.Context) (setup.Installed, error) {
	home, err := config.HomeDir()
	if err != nil {
		return setup.Installed{}, err
	}
	folder, err := config.VrooliHome()
	if err != nil {
		return setup.Installed{}, err
	}
	record, err := cliinstall.LoadInstallRecord(home)
	if err != nil {
		return setup.Installed{}, err
	}
	there := setup.Installed{DataFolder: folder}
	for _, entry := range record.Entries {
		switch entry.Kind {
		case cliinstall.EntryBinary:
			there.Programs++
		case cliinstall.EntryFile:
			there.Files++
		case cliinstall.EntryDirectory:
			there.Folders++
		case cliinstall.EntryService:
			there.Services++
		default:
			name := entry.Provenance.PackageName
			if name == "" {
				name = filepath.Base(entry.Path)
			}
			// The command removes only what Vrooli itself put on an empty place.
			if from := entry.Provenance; from.Attributable && !from.Shared && from.Action == cliinstall.ActionInstalled && from.ObservedBefore == cliinstall.ObservedAbsent {
				there.Packages = append(there.Packages, name)
			} else {
				there.Kept = append(there.Kept, name)
			}
		}
	}
	slices.Sort(there.Packages)
	slices.Sort(there.Kept)
	there.Packages, there.Kept = slices.Compact(there.Packages), slices.Compact(there.Kept)
	return there, nil
}

func (leaving) State(ctx context.Context) (setup.LeavingState, error) {
	planner, hostname, desktop, blocked, err := leavingAccess()
	if err != nil {
		return setup.LeavingState{}, err
	}
	state := setup.LeavingState{DesktopOnly: desktop, Blocked: blocked, Hostname: hostname, Scope: "all"}
	state.Recovery, state.Reinstall = leavingGuidance("", nil)
	if desktop {
		home, _ := config.HomeDir()
		identity, idErr := desktopFullIdentityForLeaving(ctx, home)
		if idErr != nil {
			state.DesktopOnly, state.Blocked = false, "We could not read the full Vrooli installation identity: "+idErr.Error()
			return state, nil
		}
		if identity.Present {
			return desktopFullState(ctx, identity, home, hostname)
		}
		plan, reviewErr := managedRemovalForLeaving().ReviewRemoval(ctx)
		if reviewErr != nil {
			if desktopManagedFallback(reviewErr) {
				state.DesktopOnly, state.Blocked = true, desktopLeavingBlocked
			} else {
				state.DesktopOnly, state.Blocked = false, "The managed runtime cannot be removed safely right now: "+reviewErr.Error()
			}
			return state, nil
		}
		state.DesktopOnly, state.Blocked = false, ""
		state.Goes = managedLeavingItems(plan.Goes)
		state.Retained = managedLeavingItems(plan.Retained)
		state.Unsupported = managedProtectedDesktop()
		state.ReclaimableBytes, state.RetainedBytes = plan.RemovedBytes, plan.RetainedBytes
		state.Recovery, state.Reinstall = managedGuidance(plan)
		if resume, resumeErr := (leaving{}).Resume(ctx); resumeErr == nil && resume != nil {
			resume.Hostname = hostname
			state.Resume = resume
		}
		return state, nil
	}
	if blocked != "" {
		return state, nil
	}
	if hostname == "" {
		state.Blocked = "We could not read the name of this computer, so a removal plan cannot be confirmed here."
		return state, nil
	}
	plan, err := planner.Preview(cliinstall.UninstallRequest{
		Mode: cliinstall.UninstallPlanMode, Scope: cliinstall.ScopeAll, ConfirmTarget: hostname,
		RunningHostPath: leavingRunningHost(),
	})
	if err != nil {
		state.Blocked = "The recorded installation cannot be planned safely: " + leavingReason(err)
		return state, nil
	}
	state.Retained = decisionItems(plan.Retained, true)
	state.Unsupported = decisionItems(plan.CannotAttribute, false)
	state.ReclaimableBytes, state.RetainedBytes = plan.ReclaimableBytes, plan.RetainedBytes
	folder, _ := config.VrooliHome()
	state.Recovery, state.Reinstall = leavingGuidance(folder, plan.Retained)
	if resume, resumeErr := (leaving{}).Resume(ctx); resumeErr == nil {
		state.Resume = resume
	}
	_ = ctx
	return state, nil
}

func (leaving) Plan(ctx context.Context, scope string, keepData bool) (setup.LeavingPlan, error) {
	planner, hostname, desktop, blocked, err := leavingAccess()
	if err != nil {
		return setup.LeavingPlan{}, err
	}
	if desktop {
		home, _ := config.HomeDir()
		identity, idErr := desktopFullIdentityForLeaving(ctx, home)
		if idErr != nil {
			return setup.LeavingPlan{}, fmt.Errorf("%w: %s", setup.ErrLeavingBlocked, idErr.Error())
		}
		if identity.Present {
			return (leaving{}).desktopFullPlan(ctx, identity, home, scope, keepData)
		}
		if !keepData {
			return setup.LeavingPlan{}, fmt.Errorf("%w: the managed runtime removal keeps app data; leave keep-data on", setup.ErrLeavingInvalid)
		}
		plan, reviewErr := managedRemovalForLeaving().ReviewRemoval(ctx)
		if reviewErr != nil {
			if desktopManagedFallback(reviewErr) {
				return setup.LeavingPlan{DesktopOnly: true, Blocked: desktopLeavingBlocked, Hostname: hostname, Scope: scope, KeepData: keepData}, nil
			}
			return setup.LeavingPlan{}, leavingManagedFailure(reviewErr)
		}
		if hostname == "" {
			return setup.LeavingPlan{}, fmt.Errorf("%w: we could not read the name of this computer", setup.ErrLeavingBlocked)
		}
		out := managedLeavingPlan(plan, hostname, scope, keepData, "")
		if scope == string(cliinstall.ScopeAgent) {
			out.Blocked = "The managed runtime is not a coding agent piece. Choose all or runtime."
		}
		return out, nil
	}
	if blocked != "" {
		return setup.LeavingPlan{DesktopOnly: desktop, Blocked: blocked, Hostname: hostname, Scope: scope, KeepData: keepData}, nil
	}
	if hostname == "" {
		return setup.LeavingPlan{}, fmt.Errorf("%w: we could not read the name of this computer", setup.ErrLeavingBlocked)
	}
	request := cliinstall.UninstallRequest{
		Mode: cliinstall.UninstallPlanMode, Scope: cliinstall.InstallScope(scope),
		ConfirmTarget: hostname, KeepData: keepData, RunningHostPath: leavingRunningHost(),
	}
	plan, err := planner.Plan(request)
	if err != nil {
		return setup.LeavingPlan{}, leavingError(err)
	}
	_ = ctx
	return leavingPlanOf(plan), nil
}

func (leaving) Confirm(ctx context.Context, planID, reviewVersion, confirmName string, keepData bool) (setup.LeavingPlan, error) {
	planner, hostname, desktop, blocked, err := leavingAccess()
	if err != nil {
		return setup.LeavingPlan{}, err
	}
	if desktop {
		home, _ := config.HomeDir()
		identity, idErr := desktopFullIdentityForLeaving(ctx, home)
		if idErr != nil {
			return setup.LeavingPlan{}, fmt.Errorf("%w: %s", setup.ErrLeavingBlocked, idErr.Error())
		}
		if identity.Present {
			return (leaving{}).desktopFullConfirm(ctx, identity, home, planID, reviewVersion, confirmName, keepData)
		}
		if hostname == "" {
			return setup.LeavingPlan{}, fmt.Errorf("%w: we could not read the name of this computer", setup.ErrLeavingBlocked)
		}
		if !keepData {
			return setup.LeavingPlan{}, fmt.Errorf("%w: the managed runtime removal keeps app data; leave keep-data on", setup.ErrLeavingInvalid)
		}
		plan, reviewErr := managedRemovalForLeaving().ReviewRemoval(ctx)
		if reviewErr != nil {
			if desktopManagedFallback(reviewErr) {
				return setup.LeavingPlan{}, fmt.Errorf("%w: %s", setup.ErrLeavingBlocked, desktopLeavingBlocked)
			}
			return setup.LeavingPlan{}, leavingManagedFailure(reviewErr)
		}
		if !strings.EqualFold(strings.TrimSpace(confirmName), hostname) {
			return setup.LeavingPlan{}, fmt.Errorf("%w: the computer name did not match the live hostname", setup.ErrLeavingRefused)
		}
		if strings.TrimSpace(planID) != plan.ReviewSHA256 || strings.TrimSpace(reviewVersion) != plan.ReviewSHA256 {
			return setup.LeavingPlan{}, fmt.Errorf("%w: the reviewed version does not match this frozen plan. Make a new plan and review it again", setup.ErrLeavingStale)
		}
		return managedLeavingPlan(plan, hostname, "all", keepData, "The managed runtime, its receipt, retained predecessor and in-use guards still match."), nil
	}
	if blocked != "" {
		return setup.LeavingPlan{}, fmt.Errorf("%w: %s", setup.ErrLeavingBlocked, blocked)
	}
	request := cliinstall.UninstallRequest{
		Mode: cliinstall.UninstallRecheckMode, PlanID: strings.TrimSpace(planID),
		ConfirmTarget: strings.TrimSpace(confirmName), KeepData: keepData, RunningHostPath: leavingRunningHost(),
	}
	plan, err := planner.Recheck(request)
	if err != nil {
		return setup.LeavingPlan{}, leavingError(err)
	}
	if reviewVersion != reviewVersionOf(plan) {
		return setup.LeavingPlan{}, fmt.Errorf("%w: the reviewed version does not match this frozen plan. Make a new plan and review it again", setup.ErrLeavingStale)
	}
	_ = ctx
	out := leavingPlanOf(plan)
	out.Recheck = "The plan, ownership record, disk state and options still match."
	return out, nil
}

func leavingPlanOf(plan cliinstall.UninstallPlan) setup.LeavingPlan {
	apply, verify := leavingCommands(plan)
	folder, _ := config.VrooliHome()
	recovery, reinstall := leavingGuidance(folder, plan.Retained)
	return setup.LeavingPlan{
		ID: plan.ID, Hash: plan.PlanHash, ReviewVersion: reviewVersionOf(plan),
		Hostname: plan.Target, Scope: string(plan.Scope), KeepData: plan.KeepData,
		Goes: removalItems(plan.Remove), PutBack: decisionItems(plan.Keep, false),
		Stays: decisionItems(plan.Retained, true), Unsupported: decisionItems(plan.CannotAttribute, false),
		Recovery: recovery, Reinstall: reinstall,
		ReclaimableBytes: plan.ReclaimableBytes, RetainedBytes: plan.RetainedBytes,
		ApplyCommand: apply, VerifyCommand: verify,
	}
}

func reviewVersionOf(plan cliinstall.UninstallPlan) string {
	return cliinstall.ReviewVersion(plan)
}

// Execute performs the separately approved irreversible removal and then
// independently observes what remains. A partial failure returns the observed
// state and can be retried with the same plan and review version.
func (leaving) Execute(ctx context.Context, request setup.LeavingRunRequest) (setup.LeavingRun, error) {
	if _, home, hostname, desktop, _, envErr := leavingEnvironment(); envErr != nil {
		return setup.LeavingRun{}, envErr
	} else if desktop {
		identity, idErr := desktopFullIdentityForLeaving(ctx, home)
		if idErr != nil {
			return setup.LeavingRun{}, fmt.Errorf("%w: %s", setup.ErrLeavingBlocked, idErr.Error())
		}
		if identity.Present {
			return (leaving{}).desktopFullExecute(ctx, identity, home, hostname, request)
		}
	}
	owner, hostname, desktop, blocked, err := leavingManaged()
	if err != nil {
		return setup.LeavingRun{}, err
	}
	if desktop {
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
			return setup.LeavingRun{}, fmt.Errorf("%w: the managed runtime removal keeps app data; leave keep-data on", setup.ErrLeavingInvalid)
		}
		if planID := strings.TrimSpace(request.PlanID); planID != "" && planID != strings.TrimSpace(request.ReviewVersion) {
			return setup.LeavingRun{}, fmt.Errorf("%w: the approved plan does not match the reviewed version", setup.ErrLeavingStale)
		}
		outcome, confirmErr := managedRemovalForLeaving().ConfirmRemoval(ctx, managed.RemovalConfirm{
			ReviewSHA256: strings.TrimSpace(request.ReviewVersion), ApproveIrreversible: request.ApproveIrreversible,
		})
		if confirmErr != nil {
			return setup.LeavingRun{}, leavingManagedFailure(confirmErr)
		}
		return managedRunOf(hostname, request, outcome.Plan, outcome.Complete, outcome.Removed, outcome.Remaining, outcome.Retained, outcome.Message), nil
	}
	if blocked != "" {
		return setup.LeavingRun{
			PlanID: request.PlanID, ReviewVersion: request.ReviewVersion, Hostname: hostname,
			Scope: request.Scope, KeepData: request.KeepData, Outcome: "blocked",
			Message: firstNonEmpty(blocked, desktopLeavingBlocked), DesktopOnly: desktop, Blocked: firstNonEmpty(blocked, desktopLeavingBlocked),
		}, nil
	}
	if hostname == "" {
		return setup.LeavingRun{}, fmt.Errorf("%w: we could not read the name of this computer", setup.ErrLeavingBlocked)
	}
	folder, _ := config.VrooliHome()
	apply := cliinstall.UninstallRequest{
		Mode: cliinstall.UninstallApplyMode, PlanID: strings.TrimSpace(request.PlanID),
		Scope:         cliinstall.InstallScope(strings.TrimSpace(request.Scope)),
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
	run := leavingRunOf(verification, folder)
	run.ReviewVersion = strings.TrimSpace(request.ReviewVersion)
	run.Hostname = strings.TrimSpace(request.ConfirmName)
	run.Retryable = !run.Complete
	if applyErr == nil && verification.Complete {
		run.Outcome = "removed"
		run.Message = "Removal finished. Every frozen entry was observed gone and your kept items remain."
	} else {
		run.Outcome = "partial"
		run.Retryable = true
		run.Message = "Removal stopped before every frozen entry was observed gone. Review what remains, then try the same plan again."
		if applyErr != nil {
			run.Message += " " + leavingReason(applyErr)
		}
	}
	// Terminal lines are only a fallback when an entry class cannot be checked
	// through the managed path.
	if len(verification.NotChecked) > 0 || applyErr != nil {
		plan := cliinstall.UninstallPlan{ID: verification.PlanID, Target: verification.Target, Scope: verification.Scope, KeepData: verification.KeepData}
		run.ApplyCommand, run.VerifyCommand = leavingCommands(plan)
	}
	_ = receipt
	_ = ctx
	return run, nil
}

// Verify observes a frozen plan without removing anything.
func (leaving) Verify(ctx context.Context, request setup.LeavingRunRequest) (setup.LeavingRun, error) {
	if _, home, hostname, desktop, _, envErr := leavingEnvironment(); envErr != nil {
		return setup.LeavingRun{}, envErr
	} else if desktop {
		identity, idErr := desktopFullIdentityForLeaving(ctx, home)
		if idErr != nil {
			return setup.LeavingRun{}, fmt.Errorf("%w: %s", setup.ErrLeavingBlocked, idErr.Error())
		}
		if identity.Present {
			return (leaving{}).desktopFullVerify(ctx, identity, home, hostname, request)
		}
		if strings.TrimSpace(identity.State) == "absent" {
			run, err := (leaving{}).desktopFullVerifyRemoved(ctx, home, hostname, request)
			if err == nil || !errors.Is(err, errNoDesktopFullRemovalPlan) {
				return run, err
			}
		}
	}
	owner, hostname, desktop, blocked, err := leavingManaged()
	if err != nil {
		return setup.LeavingRun{}, err
	}
	if desktop {
		if hostname == "" {
			return setup.LeavingRun{}, fmt.Errorf("%w: we could not read the name of this computer", setup.ErrLeavingBlocked)
		}
		verification, verifyErr := managedRemovalForLeaving().VerifyRemoval(ctx, strings.TrimSpace(request.ReviewVersion))
		if verifyErr != nil {
			return setup.LeavingRun{}, leavingManagedFailure(verifyErr)
		}
		plan := managed.RemovalPlan{Retained: verification.Retained}
		if currentPlan, planErr := managedRemovalForLeaving().ReviewRemoval(ctx); planErr == nil {
			plan = currentPlan
		}
		return managedRunOf(hostname, request, plan, verification.Complete, verification.Removed, verification.Remaining, verification.Retained, verification.Message), nil
	}
	if blocked != "" {
		return setup.LeavingRun{
			PlanID: request.PlanID, ReviewVersion: request.ReviewVersion, Hostname: hostname,
			Scope: request.Scope, KeepData: request.KeepData, Outcome: "blocked",
			Message: firstNonEmpty(blocked, desktopLeavingBlocked), DesktopOnly: desktop, Blocked: firstNonEmpty(blocked, desktopLeavingBlocked),
		}, nil
	}
	if hostname == "" {
		return setup.LeavingRun{}, fmt.Errorf("%w: we could not read the name of this computer", setup.ErrLeavingBlocked)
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
	run := leavingRunOf(verification, folder)
	run.ReviewVersion = strings.TrimSpace(request.ReviewVersion)
	run.Hostname = hostname
	run.Retryable = !run.Complete
	if run.Complete {
		run.Message = "Every frozen entry was observed gone."
	} else {
		run.Message = "Some frozen entries remain or could not be checked. The same plan can be retried with its approval."
	}
	_ = ctx
	return run, nil
}

// Resume finds a started frozen plan that did not finish so a person can
// verify and retry the same plan without discovering new removal targets.
func (leaving) Resume(ctx context.Context) (*setup.LeavingResume, error) {
	if _, home, hostname, desktop, _, accessErr := leavingEnvironment(); accessErr == nil && desktop {
		if identity, idErr := desktopFullIdentityForLeaving(ctx, home); idErr == nil && identity.Present {
			return (leaving{}).desktopFullResume(ctx, identity, home, hostname)
		}
		plan, reviewErr := managedRemovalForLeaving().ReviewRemoval(ctx)
		if reviewErr != nil || !plan.InProgress {
			return nil, nil
		}
		verification, verifyErr := managedRemovalForLeaving().VerifyRemoval(ctx, plan.ReviewSHA256)
		if verifyErr != nil {
			return nil, nil
		}
		resume := managedResumeOf(plan, verification)
		resume.Hostname = hostname
		resume.Scope = "all"
		resume.KeepData = true
		return resume, nil
	}
	owner, hostname, desktop, blocked, err := leavingManaged()
	if err != nil || desktop || blocked != "" || hostname == "" {
		if err != nil {
			return nil, err
		}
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
	recovery, reinstall := leavingGuidance(folder, verification.Retained)
	return &setup.LeavingResume{
		PlanID: plan.ID, ReviewVersion: cliinstall.ReviewVersion(plan), PlanHash: plan.PlanHash,
		Hostname: plan.Target, Scope: string(plan.Scope), KeepData: plan.KeepData,
		Partial: !verification.Complete, Retryable: true,
		Goes: removalItems(plan.Remove), Removed: receiptItems(verification.Removed),
		Remaining: receiptItems(verification.Remaining), NotChecked: receiptItems(verification.NotChecked),
		Retained: decisionItems(verification.Retained, true), Recovery: recovery, Reinstall: reinstall,
		ReclaimableBytes: verification.ReclaimableBytes, RetainedBytes: verification.RetainedBytes,
		Note: "A previous removal stopped before every frozen entry was observed gone. Review what remains and retry the same plan with its review version.",
	}, nil
}

func leavingRunOf(verification cliinstall.UninstallVerification, folder string) setup.LeavingRun {
	folderForGuidance := folder
	recovery, reinstall := leavingGuidance(folderForGuidance, verification.Retained)
	return setup.LeavingRun{
		PlanID: verification.PlanID, PlanHash: verification.PlanHash,
		Hostname: verification.Target, Scope: string(verification.Scope), KeepData: verification.KeepData,
		Complete: verification.Complete,
		Removed:  receiptItems(verification.Removed), Remaining: receiptItems(verification.Remaining),
		NotChecked: receiptItems(verification.NotChecked),
		Retained:   decisionItems(verification.Retained, true), Stays: decisionItems(verification.Preserved, false),
		Unsupported: decisionItems(verification.CannotAttribute, false), Recovery: recovery, Reinstall: reinstall,
		ReclaimableBytes: verification.ReclaimableBytes, RetainedBytes: verification.RetainedBytes,
	}
}

func receiptItems(entries []cliinstall.RemovalReceiptEntry) []setup.LeavingItem {
	items := make([]setup.LeavingItem, 0, len(entries))
	for _, entry := range entries {
		items = append(items, setup.LeavingItem{Label: string(entry.Kind) + " " + filepath.Base(entry.Path), Detail: entry.Path})
	}
	return items
}

func leavingCommands(plan cliinstall.UninstallPlan) (string, string) {
	host, scope := quoteCommandArg(plan.Target), string(plan.Scope)
	apply := "vrooli uninstall --apply " + plan.ID + " --scope " + scope
	if plan.KeepData {
		apply += " --keep-data"
	}
	apply += " --confirm-target " + host + " --break-glass-token-stdin"
	verify := "vrooli uninstall --verify " + plan.ID + " --scope " + scope + " --confirm-target " + host
	return apply, verify
}

func quoteCommandArg(value string) string {
	if value == "" {
		return "''"
	}
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || strings.ContainsRune("._:-@+/,=", r) {
			continue
		}
		return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
	}
	return value
}

func removalItems(entries []cliinstall.InstallEntry) []setup.LeavingItem {
	items := make([]setup.LeavingItem, 0, len(entries))
	for _, entry := range entries {
		name := entry.Provenance.PackageName
		if name == "" {
			name = filepath.Base(entry.Path)
		}
		switch entry.Kind {
		case cliinstall.EntryPackage:
			manager := entry.Provenance.PackageManager
			detail := "Installed by Vrooli"
			if manager != "" {
				detail += " with " + manager
			}
			items = append(items, setup.LeavingItem{Label: "Package " + name, Detail: detail})
		case cliinstall.EntryService:
			items = append(items, setup.LeavingItem{Label: "Startup entry " + name, Detail: entry.Path})
		case cliinstall.EntryBinary:
			items = append(items, setup.LeavingItem{Label: "Vrooli program " + name, Detail: entry.Path})
		case cliinstall.EntryDirectory:
			items = append(items, setup.LeavingItem{Label: "Folder " + name, Detail: entry.Path})
		case cliinstall.EntryFile:
			items = append(items, setup.LeavingItem{Label: "File " + name, Detail: entry.Path})
		default:
			items = append(items, setup.LeavingItem{Label: string(entry.Kind) + " " + name, Detail: entry.Path})
		}
	}
	return items
}

func decisionItems(decisions []cliinstall.UninstallDecision, retained bool) []setup.LeavingItem {
	items := make([]setup.LeavingItem, 0, len(decisions))
	for _, decision := range decisions {
		name := decision.Provenance.PackageName
		if name == "" {
			name = filepath.Base(decision.Path)
		}
		label := "Left in place " + name
		if retained {
			label = "Your work " + name
		}
		detail := decision.Path
		if decision.Reason != "" {
			detail += ". " + decision.Reason
		}
		item := setup.LeavingItem{Label: label, Detail: detail}
		if decision.Bytes > 0 || retained {
			item.Bytes, item.HasBytes = decision.Bytes, true
		}
		items = append(items, item)
	}
	return items
}

func leavingGuidance(dataFolder string, retained []cliinstall.UninstallDecision) ([]setup.LeavingItem, []setup.LeavingItem) {
	work := dataFolder
	if work == "" {
		work = "the Vrooli folder in your home folder"
	}
	recovery := []setup.LeavingItem{
		{Label: "Close Vrooli and every app", Detail: "Close the apps and terminals that use Vrooli before running the apply line. Files still open can stop the removal partway."},
		{Label: "Keep your recovery sheet and keys", Detail: "Removal never makes a new copy and never mints a credential. Keep the recovery sheet you made before you leave."},
		{Label: "If removal stops partway", Detail: "Run the verify line. The frozen plan records what is already gone, so the same apply line can be resumed with its break-glass token."},
		{Label: "Changes to this computer", Detail: "Settings Vrooli changed on this computer are listed as cannot be undone. They are not put back automatically."},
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

func leavingError(err error) error {
	var safety *cliinstall.SafetyError
	if !errors.As(err, &safety) {
		return err
	}
	switch safety.Code {
	case "invalid_scope", "invalid_plan_id", "target_required":
		return fmt.Errorf("%w: %s", setup.ErrLeavingInvalid, leavingReason(err))
	case "plan_stale", "plan_unavailable", "plan_invalid":
		return fmt.Errorf("%w: %s. Make a new plan and review it again", setup.ErrLeavingStale, leavingReason(err))
	case "target_mismatch", "target_unavailable":
		return fmt.Errorf("%w: the computer name did not match the live hostname", setup.ErrLeavingRefused)
	default:
		return fmt.Errorf("%w: %s", setup.ErrLeavingRefused, leavingReason(err))
	}
}

func leavingReason(err error) string {
	var safety *cliinstall.SafetyError
	if errors.As(err, &safety) {
		if safety.Detail != "" {
			return safety.Detail
		}
		if safety.Code != "" {
			return safety.Code
		}
	}
	return err.Error()
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
