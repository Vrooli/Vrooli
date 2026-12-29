package wiring

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/setup"
)

const desktopLeavingBlocked = "This packaged Vrooli app removes itself from your computer's apps and settings. Cepheus does not prepare a platform removal plan for it."

// leaving reads the installation ownership record and plans through the
// read-only uninstall planner. Nothing here applies a plan or runs a command.
type leaving struct{}

func liveHostname() string {
	name, err := os.Hostname()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(name)
}

func leavingAccess() (cliinstall.UninstallPlanner, string, bool, string, error) {
	hostname := liveHostname()
	if appinstall.DesktopPin() != "" || (strings.TrimSpace(os.Getenv("VROOLI_ROOT")) == "" && strings.TrimSpace(os.Getenv("BUNDLE_ROOT")) != "") {
		return nil, hostname, true, desktopLeavingBlocked, nil
	}
	root := strings.TrimSpace(os.Getenv("VROOLI_ROOT"))
	if root == "" {
		roots, err := installation.ResolveRoots()
		if err != nil {
			return nil, hostname, false, "This copy of Vrooli cannot prepare a removal plan: " + err.Error(), nil
		}
		root = strings.TrimSpace(roots.RepoRoot)
	}
	if root == "" {
		return nil, hostname, true, desktopLeavingBlocked, nil
	}
	home, err := config.HomeDir()
	if err != nil {
		return nil, hostname, false, "", err
	}
	planner, err := cliinstall.NewUninstallPlanner(root, home)
	if err != nil {
		return nil, hostname, false, "This copy of Vrooli cannot prepare a removal plan: " + err.Error(), nil
	}
	return planner, hostname, false, "", nil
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
	if desktop || blocked != "" {
		return state, nil
	}
	if hostname == "" {
		state.Blocked = "We could not read the name of this computer, so a removal plan cannot be confirmed here."
		return state, nil
	}
	plan, err := planner.Preview(cliinstall.UninstallRequest{Mode: cliinstall.UninstallPlanMode, Scope: cliinstall.ScopeAll, ConfirmTarget: hostname})
	if err != nil {
		state.Blocked = "The recorded installation cannot be planned safely: " + leavingReason(err)
		return state, nil
	}
	state.Retained = decisionItems(plan.Retained, true)
	state.Unsupported = decisionItems(plan.CannotAttribute, false)
	state.ReclaimableBytes, state.RetainedBytes = plan.ReclaimableBytes, plan.RetainedBytes
	folder, _ := config.VrooliHome()
	state.Recovery, state.Reinstall = leavingGuidance(folder, plan.Retained)
	_ = ctx
	return state, nil
}

func (leaving) Plan(ctx context.Context, scope string, keepData bool) (setup.LeavingPlan, error) {
	planner, hostname, desktop, blocked, err := leavingAccess()
	if err != nil {
		return setup.LeavingPlan{}, err
	}
	if desktop || blocked != "" {
		return setup.LeavingPlan{DesktopOnly: desktop, Blocked: blocked, Hostname: hostname, Scope: scope, KeepData: keepData}, nil
	}
	if hostname == "" {
		return setup.LeavingPlan{}, fmt.Errorf("%w: we could not read the name of this computer", setup.ErrLeavingBlocked)
	}
	request := cliinstall.UninstallRequest{
		Mode: cliinstall.UninstallPlanMode, Scope: cliinstall.InstallScope(scope),
		ConfirmTarget: hostname, KeepData: keepData,
	}
	plan, err := planner.Plan(request)
	if err != nil {
		return setup.LeavingPlan{}, leavingError(err)
	}
	_ = ctx
	return leavingPlanOf(plan), nil
}

func (leaving) Confirm(ctx context.Context, planID, reviewVersion, confirmName string, keepData bool) (setup.LeavingPlan, error) {
	planner, _, desktop, blocked, err := leavingAccess()
	if err != nil {
		return setup.LeavingPlan{}, err
	}
	if desktop || blocked != "" {
		return setup.LeavingPlan{}, fmt.Errorf("%w: %s", setup.ErrLeavingBlocked, firstNonEmpty(blocked, desktopLeavingBlocked))
	}
	request := cliinstall.UninstallRequest{
		Mode: cliinstall.UninstallRecheckMode, PlanID: strings.TrimSpace(planID),
		ConfirmTarget: strings.TrimSpace(confirmName), KeepData: keepData,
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
	parts := []string{plan.ID, plan.PlanHash, plan.RecordDigest, plan.Target, string(plan.Scope), fmt.Sprintf("%t", plan.KeepData), plan.RunningHostPath}
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(sum[:16])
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
