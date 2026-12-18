package setup

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/vrooli/vrooli/internal/hostreqkit"
	vrooliruntime "github.com/vrooli/vrooli/internal/runtime"
	valuespkg "github.com/vrooli/vrooli/internal/values"
)

const (
	requirementsReportParameterA = 200
)

var vrooliExecutableFn = os.Executable

// vrooliInvocation returns the current executable so remediation commands
// keep working when the CLI is not on PATH.
func vrooliInvocation() string {
	exe, err := vrooliExecutableFn()
	if err != nil || strings.TrimSpace(exe) == "" {
		return setupOwnerVrooli
	}
	return exe
}

// renderMode controls which printer style renderSetupRequirementResult uses.
type renderMode int

const (
	renderModeGrouped renderMode = iota
	renderModeVerbose
)

func renderSetupRequirementResult(w io.Writer, opts Options, report vrooliruntime.Report) {
	if w == nil {
		return
	}

	label := "result"
	if opts.DryRun {
		label = "dry-run result"
	}
	_, _ = fmt.Fprintf(
		w,
		"[INFO]    Host requirements %s (environment=%s)\n",
		label,
		displaySelection(report.Environment, displaySelection(opts.Environment, defaultEnvironment)),
	)
	_, _ = fmt.Fprintf(
		w,
		"[INFO]    Selection: resources=%s scenarios=%s\n",
		displaySelection(opts.Resources, "enabled"),
		displaySelection(opts.Scenarios, "none"),
	)
	mode := renderModeGrouped
	if opts.Verbose {
		mode = renderModeVerbose
	}
	renderSetupRequirementOverview(w, report, true, mode)
}

func renderSetupRequirementOverview(w io.Writer, report vrooliruntime.Report, executed bool, mode renderMode) {
	items := appendRequirementItems(nil, report.Tools)
	items = appendRequirementItems(items, report.Safeguards)
	if len(items) == 0 {
		_, _ = fmt.Fprintln(w, "[INFO]    No declared host requirements selected")
		return
	}

	if hostSummary := summarizeHost(report.Host); hostSummary != "" {
		_, _ = fmt.Fprintf(w, "[INFO]    Host: %s\n", hostSummary)
	}

	if mode == renderModeVerbose {
		_, _ = fmt.Fprintf(w, "[INFO]    Summary: %s\n", summarizeExecutionStates(items, executed))
		renderRequirementVerboseSection(w, "Tools", report.Tools, executed)
		renderRequirementVerboseSection(w, "Safeguards", report.Safeguards, executed)
		return
	}

	renderGrouped(w, report)
}

// renderGrouped prints a status-grouped, scannable summary. Failures and
// pending operator-action items appear at the top with one line per item;
// already-present and not-applicable groups collapse to a single line each.
//
// Render order: action block → Failed → NeedsSudo → NeedsOperatorInput →
// Optional → Applied → AlreadyPresent → NotApplicable → Unsupported → Δ.
func renderGrouped(w io.Writer, report vrooliruntime.Report) {
	items := appendRequirementItems(nil, report.Tools)
	items = appendRequirementItems(items, report.Safeguards)
	groups := groupItemsByOutcome(items)
	cmd := vrooliInvocation()

	renderActionBlock(w, groups, cmd)

	if len(groups.Failed) > 0 {
		_, _ = fmt.Fprintf(w, "Failed (%d):\n", len(groups.Failed))
		for _, item := range groups.Failed {
			renderGroupedItem(w, "✗", item, true)
		}
	}

	if len(groups.NeedsSudo) > 0 {
		// The in-flow command prompts here and leaves the rest of setup unelevated.
		_, _ = fmt.Fprintf(w, "Needs privilege — re-run with `%s setup --sudo-mode=ask` (%d):\n", cmd, len(groups.NeedsSudo))
		for _, item := range groups.NeedsSudo {
			renderGroupedItem(w, "✗", item, true)
		}
	}

	if len(groups.NeedsOperatorInput) > 0 {
		_, _ = fmt.Fprintf(w, "Needs operator input (%d):\n", len(groups.NeedsOperatorInput))
		for _, item := range groups.NeedsOperatorInput {
			renderGroupedItem(w, "•", item, false)
		}
	}

	if len(groups.Optional) > 0 {
		_, _ = fmt.Fprintf(w, "Optional — opt in with `%s setup --include-optional` (%d): %s\n",
			cmd, len(groups.Optional), itemNames(groups.Optional))
	}

	if len(groups.Applied) > 0 {
		_, _ = fmt.Fprintf(w, "Applied (%d):\n", len(groups.Applied))
		for _, item := range groups.Applied {
			renderGroupedItem(w, "✓", item, false)
		}
	}

	if len(groups.AlreadyPresent) > 0 {
		_, _ = fmt.Fprintf(w, "Already present (%d): %s\n",
			len(groups.AlreadyPresent), itemNames(groups.AlreadyPresent))
	}

	if len(groups.NotApplicable) > 0 {
		_, _ = fmt.Fprintf(w, "Not applicable (%d):\n", len(groups.NotApplicable))
		for _, item := range groups.NotApplicable {
			renderGroupedItem(w, "–", item, true)
		}
	}

	if len(groups.Unsupported) > 0 {
		_, _ = fmt.Fprintf(w, "Unsupported (%d): %s\n",
			len(groups.Unsupported), itemNames(groups.Unsupported))
	}

	_, _ = fmt.Fprintf(w, "Δ %s\n", deltaSummary(groups))
	_, _ = fmt.Fprintln(w, "Run 'vrooli setup explain <name>' for reasons / notes / declarer.")
}

// renderActionBlock prints a top-of-output summary of the exact commands the
// operator should run to clear the actionable groups. It is the headline UX
// win of the grouped renderer: tells the user what to do without making them
// scan the whole report. Suppressed when nothing is actionable.
func renderActionBlock(w io.Writer, groups outcomeGroups, cmd string) {
	type action struct {
		hint    string
		command string
	}
	var actions []action

	if needsSudo := len(groups.NeedsSudo); needsSudo > 0 {
		actions = append(actions, action{
			hint:    fmt.Sprintf("Install %d item(s) that need privilege:", needsSudo),
			command: cmd + " setup --sudo-mode=ask",
		})
	}
	if optional := len(groups.Optional); optional > 0 {
		actions = append(actions, action{
			hint:    fmt.Sprintf("Apply %d optional safeguard(s):", optional),
			command: cmd + " setup --include-optional",
		})
	}
	if needsInput := len(groups.NeedsOperatorInput); needsInput > 0 {
		actions = append(actions, action{
			hint:    fmt.Sprintf("Resolve %d item(s) waiting on operator input:", needsInput),
			command: cmd + " setup explain <name>",
		})
	}

	if len(actions) == 0 {
		return
	}
	_, _ = fmt.Fprintln(w, "To finish setup:")
	for _, a := range actions {
		_, _ = fmt.Fprintf(w, "  → %-52s %s\n", a.hint, a.command)
	}
	_, _ = fmt.Fprintln(w)
}

func renderGroupedItem(w io.Writer, marker string, item vrooliruntime.ItemStatus, attachDetail bool) {
	headline := primaryNote(item)
	if headline == "" {
		headline = operatorChoiceNote(item)
	}
	if headline == "" {
		headline = strings.TrimSpace(strings.Join(valuespkg.UniqueStringsOrdered(item.Reasons), "; "))
	}
	if headline != "" {
		_, _ = fmt.Fprintf(w, "  %s %-28s %s\n", marker, item.Name, truncateLine(headline, requirementsReportParameterA))
	} else {
		_, _ = fmt.Fprintf(w, "  %s %s\n", marker, item.Name)
	}
	if !attachDetail {
		if choice := operatorChoiceLabel(item.OperatorChoice); choice != "" {
			_, _ = fmt.Fprintf(w, "       operator choice: %s\n", choice)
		}
		return
	}
	if detail := failureDetail(item); detail != "" {
		for _, line := range strings.Split(detail, "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			_, _ = fmt.Fprintf(w, "       %s\n", line)
		}
	}
	if choice := operatorChoiceLabel(item.OperatorChoice); choice != "" {
		_, _ = fmt.Fprintf(w, "       operator choice: %s\n", choice)
	}
}

// outcomeGroups partitions items into the buckets the grouped printer renders.
//
// The renderer's design assumes the operator's first question is "what
// should I do next?", so we split the formerly-monolithic Pending bucket
// along its action axis: NeedsSudo (re-run with sudo), Optional (opt in
// with --include-optional), NeedsOperatorInput (configure something or
// reboot). Each carries a different action-block command in
// renderActionBlock.
type outcomeGroups struct {
	Failed             []vrooliruntime.ItemStatus
	NeedsSudo          []vrooliruntime.ItemStatus
	NeedsOperatorInput []vrooliruntime.ItemStatus
	Optional           []vrooliruntime.ItemStatus
	Applied            []vrooliruntime.ItemStatus
	AlreadyPresent     []vrooliruntime.ItemStatus
	NotApplicable      []vrooliruntime.ItemStatus
	Unsupported        []vrooliruntime.ItemStatus
}

func groupItemsByOutcome(items []vrooliruntime.ItemStatus) outcomeGroups {
	var groups outcomeGroups
	for _, item := range items {
		// BlockingReason takes precedence over ExecutionState for routing —
		// a Failed item with reason=needs_sudo belongs in NeedsSudo, not in
		// the generic Failed bucket. This is what lets the action block
		// generate accurate copy-pasteable next-step commands.
		switch item.BlockingReason {
		case hostreqkit.BlockingNeedsSudo:
			groups.NeedsSudo = append(groups.NeedsSudo, item)
			continue
		case hostreqkit.BlockingOptionalSkipped:
			groups.Optional = append(groups.Optional, item)
			continue
		case hostreqkit.BlockingNeedsReboot, hostreqkit.BlockingManual, hostreqkit.BlockingNeedsEnv,
			hostreqkit.BlockingOperatorChoiceMissing, hostreqkit.BlockingOperatorDeclined,
			hostreqkit.BlockingInvalidParameter, hostreqkit.BlockingCredentialStoreLocked,
			hostreqkit.BlockingCredentialStoreUnresponsive, hostreqkit.BlockingCredentialStoreUnavailable,
			hostreqkit.BlockingCredentialStoreEmpty, hostreqkit.BlockingPrerequisiteMissing:
			groups.NeedsOperatorInput = append(groups.NeedsOperatorInput, item)
			continue
		}

		switch item.ExecutionState {
		case vrooliruntime.ExecutionFailed:
			groups.Failed = append(groups.Failed, item)
		case vrooliruntime.ExecutionRebootRequired,
			vrooliruntime.ExecutionManualActionRequired:
			groups.NeedsOperatorInput = append(groups.NeedsOperatorInput, item)
		case vrooliruntime.ExecutionPending,
			vrooliruntime.ExecutionWouldInstall,
			vrooliruntime.ExecutionWouldApply:
			groups.NeedsOperatorInput = append(groups.NeedsOperatorInput, item)
		case vrooliruntime.ExecutionInstalled, vrooliruntime.ExecutionApplied:
			groups.Applied = append(groups.Applied, item)
		case vrooliruntime.ExecutionAlreadyPresent:
			groups.AlreadyPresent = append(groups.AlreadyPresent, item)
		case vrooliruntime.ExecutionNotApplicable:
			groups.NotApplicable = append(groups.NotApplicable, item)
		case vrooliruntime.ExecutionUnsupported:
			groups.Unsupported = append(groups.Unsupported, item)
		default:
			groups.NeedsOperatorInput = append(groups.NeedsOperatorInput, item)
		}
	}
	sortByName(groups.Failed)
	sortByName(groups.NeedsSudo)
	sortByName(groups.NeedsOperatorInput)
	sortByName(groups.Optional)
	sortByName(groups.Applied)
	sortByName(groups.AlreadyPresent)
	sortByName(groups.NotApplicable)
	sortByName(groups.Unsupported)
	return groups
}

func sortByName(items []vrooliruntime.ItemStatus) {
	sort.SliceStable(items, func(i, j int) bool { return items[i].Name < items[j].Name })
}

func itemNames(items []vrooliruntime.ItemStatus) string {
	names := make([]string, 0, len(items))
	for _, item := range items {
		names = append(names, item.Name)
	}
	return strings.Join(names, ", ")
}

func deltaSummary(groups outcomeGroups) string {
	installed := 0
	applied := 0
	for _, item := range groups.Applied {
		switch item.ExecutionState {
		case vrooliruntime.ExecutionInstalled:
			installed++
		case vrooliruntime.ExecutionApplied:
			applied++
		default:
			// would_install / would_apply / pending counted as planned.
		}
	}
	pending := len(groups.NeedsSudo) + len(groups.NeedsOperatorInput) + len(groups.Optional)
	return fmt.Sprintf(
		"installed=%d  applied=%d  failed=%d  pending=%d  unchanged=%d",
		installed,
		applied,
		len(groups.Failed),
		pending,
		len(groups.AlreadyPresent)+len(groups.NotApplicable)+len(groups.Unsupported),
	)
}

// primaryNote picks the most operator-relevant single line from item.Notes.
// Notes are accumulated across Inspect/Apply, so the last entry is usually
// the most recent and most actionable.
func primaryNote(item vrooliruntime.ItemStatus) string {
	notes := valuespkg.UniqueStringsOrdered(item.Notes)
	if len(notes) == 0 {
		return ""
	}
	return notes[len(notes)-1]
}

// failureDetail returns multi-line failure context for the indented detail
// block under a Failed item. It surfaces all distinct notes since they often
// include the captured stderr tail and the install-command resolution error.
func failureDetail(item vrooliruntime.ItemStatus) string {
	notes := valuespkg.UniqueStringsOrdered(item.Notes)
	if len(notes) <= 1 {
		return ""
	}
	return strings.Join(notes[:len(notes)-1], "\n")
}

func truncateLine(value string, max int) string {
	value = strings.TrimSpace(value)
	if max <= 0 || len(value) <= max {
		return value
	}
	return value[:max-1] + "…"
}
