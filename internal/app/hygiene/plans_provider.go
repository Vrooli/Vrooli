package hygiene

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/vrooli/api-core/demand"
	"github.com/vrooli/vrooli/internal/tuning"

	plansapp "github.com/vrooli/vrooli/internal/app/plans"
)

const plansProviderID = "plans"

// PlanReconciler is the Plan Manager authority seam for plan hygiene. The
// default implementation calls Plan Manager's ReconcilePlans RPC; tests can
// substitute a fake, and offline fallback remains read-only.
type PlanReconciler interface {
	ReconcilePlans(ctx context.Context, req PlanReconcileRequest) (PlanReconcileReport, error)
}

type PlanReconcileRequest struct {
	DryRun          bool
	RepairMirrors   bool
	SourceIntake    bool
	RetireSources   bool
	SkipExisting    bool
	IncludeArchived bool
	WorkspaceRoot   string
}

type PlanReconcileReport struct {
	DryRun bool
	Items  []PlanReconcileItem
}

type PlanReconcileItem struct {
	Action                  string
	PlanID                  string
	Slug                    string
	Title                   string
	SourcePath              string
	MirrorPath              string
	MirrorStatus            string
	SourceUntouched         bool
	SourceRetirementPlanned bool
	SourceRemoved           bool
	Error                   string
}

type plansProvider struct {
	root           string
	reconciler     PlanReconciler
	statusSnapshot *gitStatusSnapshot
	demandClient   demand.LeaseClient
}

func (p plansProvider) ID() string { return plansProviderID }

func (p plansProvider) Budget() time.Duration { return tuning.HygienePlanProviderBudget() }

func (p plansProvider) Run(ctx context.Context, req Request, report *Report) error {
	reconciler := p.reconciler
	if reconciler == nil {
		var err error
		reconciler, err = NewDefaultPlanReconciler(ctx, p.demandClient)
		if err != nil {
			p.runStaticFallback(ctx, report, req.RequirePlanProvider, err.Error())
			return nil
		}
	}
	runReq := PlanReconcileRequest{
		DryRun:          !(req.FixSafe && req.Plans),
		RepairMirrors:   true,
		SourceIntake:    true,
		RetireSources:   true,
		SkipExisting:    true,
		IncludeArchived: false,
		WorkspaceRoot:   p.root,
	}
	reconcile, err := reconciler.ReconcilePlans(ctx, runReq)
	if err != nil {
		if planManagerDegraded(err) {
			p.runStaticFallback(ctx, report, req.RequirePlanProvider, err.Error())
			return nil
		}
		p.reportCanonicalFailure(report, err)
		return nil
	}
	p.applyReconcile(report, req, reconcile)
	return nil
}

func planManagerDegraded(err error) bool {
	return errors.Is(err, plansapp.ErrPlanManagerUnavailable) || errors.Is(err, plansapp.ErrPlanManagerTimeout)
}

func (p plansProvider) reportCanonicalFailure(report *Report, err error) {
	message := fmt.Sprintf("plan-manager canonical reconcile failed: %v", err)
	action := Action{
		Code:       "inspect_plan_manager_reconcile",
		Message:    "Inspect the Plan Manager reconcile error and rerun hygiene after correcting the canonical failure.",
		Command:    "plan-manager plans reconcile --dry-run",
		Fixability: FixabilityGuided,
	}
	report.addFinding(Finding{
		Severity:    SeverityError,
		Code:        "plan_manager_reconcile_failed",
		Message:     message,
		Why:         "Plan Manager is reachable enough to return an authoritative failure; root hygiene must not replace that result with a static markdown scan.",
		Fixability:  FixabilityGuided,
		NextActions: []Action{action},
	})
	report.Actions = append(report.Actions, action)
	report.addCheck("plan_manager_reconcile", false, SeverityError, message)
}

func (p plansProvider) applyReconcile(report *Report, _ Request, reconcile PlanReconcileReport) {
	groups := p.classifyReconcileItems(report, reconcile.Items)
	reportPlanReconcileFixes(report, groups.fixes)
	reportAutomaticPlanReconcile(report, groups.automatic)
	reportInvalidPlanSources(report, groups.invalidSources, p.root)
	p.addEmptyReconcileResult(report, groups.automatic, groups.invalidSources)
}

type planReconcileGroups struct {
	automatic      []PlanReconcileItem
	invalidSources []PlanReconcileItem
	fixes          []PlanFix
}

func (p plansProvider) classifyReconcileItems(report *Report, items []PlanReconcileItem) planReconcileGroups {
	var groups planReconcileGroups
	for _, item := range items {
		report.PlanReconcileOutcomes = append(report.PlanReconcileOutcomes, planOutcomeFromReconcile(item))
		groups.add(p.root, report, item)
	}
	return groups
}

func (groups *planReconcileGroups) add(root string, report *Report, item PlanReconcileItem) {
	if item.SourceRetirementPlanned {
		groups.automatic = append(groups.automatic, item)
		groups.addCandidate(root, report, item, "source_retirement_planned", "plan-manager reconcile reports the source is proven canonical/imported/duplicate and can be retired")
	} else {
		groups.addActionCandidate(root, report, item)
	}
	if item.Action == "imported" || item.Action == "mirror_repaired" {
		groups.fixes = append(groups.fixes, planFixFromReconcile(item))
	}
	if item.SourceRemoved {
		groups.fixes = append(groups.fixes, planFixFromReconcile(item))
	}
}

func (groups *planReconcileGroups) addActionCandidate(root string, report *Report, item PlanReconcileItem) {
	switch item.Action {
	case "import_planned", "mirror_repair_needed":
		groups.automatic = append(groups.automatic, item)
		groups.addCandidate(root, report, item, item.Action, "plan-manager reconcile reports source intake or mirror repair is needed")
	case "parse_failed", "conflict":
		groups.invalidSources = append(groups.invalidSources, item)
		groups.addCandidate(root, report, item, item.Action, invalidSourceReason(item))
	case planmanagerReconcilerImported, planmanagerReconcilerMirrorRepaired, "already_canonical", planmanagerReconcilerSkippedDuplicate:
		if item.Error != "" {
			groups.invalidSources = append(groups.invalidSources, item)
		}
	}
}

func (groups *planReconcileGroups) addCandidate(root string, report *Report, item PlanReconcileItem, status, reason string) {
	if item.SourcePath == "" {
		return
	}
	report.PlanCandidates = append(report.PlanCandidates, PlanCandidate{Path: relPath(root, item.SourcePath), Status: status, Reason: reason})
}

func reportPlanReconcileFixes(report *Report, fixes []PlanFix) {
	if len(fixes) == 0 {
		return
	}
	report.FixesApplied = append(report.FixesApplied, fixes...)
	report.addCheck("plan_manager_reconcile", true, SeverityInfo, fmt.Sprintf("reconciled %d plan item(s)", len(fixes)))
}

func reportAutomaticPlanReconcile(report *Report, items []PlanReconcileItem) {
	if len(items) == 0 {
		return
	}
	message := fmt.Sprintf("%d plan hygiene item(s) can be reconciled automatically", len(items))
	action := Action{
		Code:       "reconcile_plan_manager_plans",
		Message:    "Ask Plan Manager to repair rendered mirrors, canonicalize parseable plan source files, and retire proven sources.",
		Command:    "vrooli hygiene --fix-safe --plans",
		Fixability: FixabilityAutomatic,
	}
	report.addFinding(Finding{
		Severity: SeverityWarning, Code: "plan_manager_reconcile", Message: message,
		Why:       "Plan Manager is the canonical plan authority; parseable markdown sources should be canonicalized into structured records, stale mirrors should be repaired from SQLite, and proven sources can be retired.",
		Locations: reconcileLocations(items), Fixability: FixabilityAutomatic, NextActions: []Action{action},
	})
	report.Actions = append(report.Actions, action)
	report.addCheck("plan_manager_reconcile", true, SeverityWarning, message)
}

func reportInvalidPlanSources(report *Report, items []PlanReconcileItem, root string) {
	if len(items) == 0 {
		return
	}
	message := fmt.Sprintf("%d invalid plan source(s) need guided remediation", len(items))
	actions := []Action{
		{Code: "inspect_invalid_plan_sources", Message: "List invalid plan source files and the Plan Manager parser or conflict reason.", Command: "vrooli hygiene --plans-only --details", Fixability: FixabilityGuided},
		{Code: "preview_plan_manager_reconcile", Message: "Preview Plan Manager's authoritative reconcile report before and after repairing plan source markdown.", Command: reconcileDryRunCommand(root), Fixability: FixabilityGuided},
		{Code: "repair_invalid_plan_sources", Message: "Repair each parse_failed file into importable plan markdown or move non-plan notes out of plan source locations, then rerun hygiene; safe-fix will only retire sources after Plan Manager can import or prove them canonical.", Fixability: FixabilityGuided},
	}
	report.addFinding(Finding{
		Severity: SeverityWarning, Code: "invalid_plan_sources", Message: message,
		Why:       "Plan Manager leaves parse failures and conflicts untouched so automatic cleanup cannot delete unimportable or ambiguous plan source files.",
		Locations: reconcileLocations(items), Fixability: FixabilityGuided, NextActions: actions,
	})
	report.Actions = append(report.Actions, actions...)
	report.addCheck("plan_manager_invalid_sources", true, SeverityWarning, message)
}

func (p plansProvider) addEmptyReconcileResult(report *Report, automatic, invalidSources []PlanReconcileItem) {
	if len(automatic) == 0 && len(invalidSources) == 0 {
		report.addCheck("plan_manager_reconcile", true, SeverityInfo, "plan-manager reports no misplaced or stale plans")
	}
}

func (p plansProvider) runStaticFallback(ctx context.Context, report *Report, required bool, reason string) {
	var candidates []PlanCandidate
	var err error
	if p.statusSnapshot != nil {
		var statuses map[string]string
		statuses, err = p.statusSnapshot.entries(ctx)
		if err == nil {
			candidates = detectPlanCandidates(p.root, statuses)
		}
	} else {
		candidates, err = DetectPlanCandidates(p.root)
	}
	if err != nil {
		reason = fmt.Sprintf("%s; static candidate scan failed: %v", reason, err)
	} else {
		report.PlanCandidates = candidates
	}
	message := "plan-manager unavailable; canonical plan hygiene verification was skipped"
	if err != nil {
		message = "plan-manager unavailable; static candidate scan also failed"
	} else if len(candidates) > 0 {
		message = fmt.Sprintf("plan-manager unavailable; static scan found %d likely scratch plan candidates", len(candidates))
	}
	action := Action{
		Code:       "rerun_plan_manager_reconcile",
		Message:    "Start Plan Manager and rerun hygiene so it can verify and canonicalize plan sources without creating markdown-only truth.",
		Command:    "vrooli scenario start plan-manager && vrooli hygiene --plans-only",
		Fixability: FixabilityGuided,
	}
	severity := SeverityWarning
	code := "plan_candidates"
	if required {
		severity = SeverityError
		code = "plan_manager_unavailable"
	}
	report.addFinding(Finding{
		Severity:   severity,
		Code:       code,
		Message:    message,
		Why:        "Static hygiene can spot likely misplaced plan files, but only Plan Manager can verify canonical mirrors, already-imported sources, duplicates, and parse failures. " + reason,
		Fixability: FixabilityGuided,
		NextActions: []Action{
			action,
			{
				Code:       "preview_plan_manager_reconcile",
				Message:    "Preview Plan Manager's authoritative source-intake and mirror-repair report.",
				Command:    "plan-manager plans reconcile --dry-run",
				Fixability: FixabilityGuided,
			},
		},
	})
	report.Actions = append(report.Actions, action)
	report.addCheck("plan_manager_reconcile", false, severity, message)
}

func planFixFromReconcile(item PlanReconcileItem) PlanFix {
	action := item.Action
	if item.SourceRemoved {
		action = "source_removed"
	}
	return PlanFix{
		Source: item.SourcePath,
		Action: action,
		Plan: HygienePlan{
			ID:     item.PlanID,
			Title:  item.Title,
			Slug:   item.Slug,
			Path:   item.MirrorPath,
			Source: item.SourcePath,
		},
		Mirror: HygieneMirror{Path: item.MirrorPath, Status: item.MirrorStatus},
	}
}

func planOutcomeFromReconcile(item PlanReconcileItem) PlanReconcileOutcome {
	return PlanReconcileOutcome{
		Source: item.SourcePath,
		Action: item.Action,
		Plan: HygienePlan{
			ID:     item.PlanID,
			Title:  item.Title,
			Slug:   item.Slug,
			Path:   item.MirrorPath,
			Source: item.SourcePath,
		},
		Mirror:                  HygieneMirror{Path: item.MirrorPath, Status: item.MirrorStatus},
		SourceUntouched:         item.SourceUntouched,
		SourceRetirementPlanned: item.SourceRetirementPlanned,
		SourceRemoved:           item.SourceRemoved,
		Error:                   item.Error,
	}
}

func invalidSourceReason(item PlanReconcileItem) string {
	if item.Error != "" {
		return item.Error
	}
	switch item.Action {
	case "parse_failed":
		return "plan-manager could not parse this plan source markdown"
	case "conflict":
		return "plan-manager found a conflict that needs manual review"
	default:
		return "plan-manager reported an invalid plan source"
	}
}

func reconcileDryRunCommand(root string) string {
	if root == "" {
		return "plan-manager plans reconcile --dry-run"
	}
	return fmt.Sprintf("plan-manager plans reconcile --dry-run --workspace %q", root)
}

func reconcileLocations(items []PlanReconcileItem) []string {
	seen := map[string]bool{}
	var out []string
	for _, item := range items {
		loc := item.SourcePath
		if loc == "" {
			loc = item.MirrorPath
		}
		if loc == "" || seen[loc] {
			continue
		}
		seen[loc] = true
		out = append(out, loc)
	}
	return out
}

func relPath(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." || rel == "" || rel[0] == '.' {
		return filepath.ToSlash(path)
	}
	return filepath.ToSlash(rel)
}
