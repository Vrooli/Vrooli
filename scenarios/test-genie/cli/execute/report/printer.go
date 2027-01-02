package report

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/api-core/textutil"
	"github.com/vrooli/vrooli/packages/artifactpaths"

	"test-genie/cli/internal/phases"
	"test-genie/cli/internal/repo"

	execTypes "test-genie/cli/internal/execute"

	catalogphases "test-genie/internal/orchestrator/phases"
)

// Separator line used for phase boundaries (matches legacy output).
const phaseSeparator = "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"

// Printer renders a structured execution report to an io.Writer.
type Printer struct {
	w                    io.Writer
	color                *Color
	scenario             string
	requestedPreset      string
	requestedPhases      []string
	requestedSkip        []string
	failFast             bool
	descriptorMap        map[string]phases.Descriptor
	targetDurationByKey  map[string]time.Duration
	disabled             map[string]execTypes.PhaseToggle
	planPreview          *execTypes.PlanPreview
	planPhaseByKey       map[string]execTypes.PlanPhase
	planWarnings         []string
	streamedObservations bool // true if observations were already streamed via SSE (live output shown)
	scoreRunner          ScoreRunner
}

// New builds a printer instance.
func New(
	w io.Writer,
	scenario,
	requestedPreset string,
	requestedPhases,
	requestedSkip []string,
	failFast bool,
	descriptors []phases.Descriptor,
	toggles map[string]execTypes.PhaseToggle,
) *Printer {
	descMap, targets := phases.MakeDescriptorMaps(descriptors)
	disabled := make(map[string]execTypes.PhaseToggle)
	for name, toggle := range toggles {
		key := phases.NormalizeName(name)
		if key == "" || !toggle.Disabled {
			continue
		}
		disabled[key] = toggle
	}
	return &Printer{
		w:                   w,
		color:               NewColor(w),
		scenario:            scenario,
		requestedPreset:     requestedPreset,
		requestedPhases:     requestedPhases,
		requestedSkip:       requestedSkip,
		failFast:            failFast,
		descriptorMap:       descMap,
		targetDurationByKey: targets,
		disabled:            disabled,
		planPhaseByKey:      map[string]execTypes.PlanPhase{},
	}
}

// SetScoreRunner wires the completeness-supplement subprocess seam. The
// supplement is OFF by default (nil runner) so unit tests stay hermetic;
// the production command path opts in with RunScoreCLI and tests substitute
// a fake.
func (p *Printer) SetScoreRunner(runner ScoreRunner) {
	p.scoreRunner = runner
}

// ScoreRunner returns the completeness loader seam currently configured on the
// printer so callers can build the shared view before rendering it.
func (p *Printer) ScoreRunner() ScoreRunner {
	if p == nil {
		return nil
	}
	return p.scoreRunner
}

// Print renders the full execution report.
func (p *Printer) Print(resp execTypes.Response) {
	p.printHeader(resp)
	p.printPlan(resp.Phases)
	if !p.streamedObservations {
		p.printPhaseProgress(resp.Phases)
	}
	p.printPhaseResults(resp.Phases)
	p.printSummary(resp)
	p.printRequirementsSummary(resp)
	p.printCompletenessSummary()
	p.printTopPriority(nil)
	p.printFailureDigest(resp.Phases)
	p.printArtifacts(resp)
	p.printCampaignNudge(resp)
}

// PrintPreExecution prints the header and test plan BEFORE the API call starts.
// This provides immediate feedback to users while waiting for tests to run.
func (p *Printer) PrintPreExecution(phaseNames []string) {
	p.printPreHeader(phaseNames)
	p.printPrePlan(phaseNames)
}

// SetStreamedObservations marks that observations were already streamed via SSE,
// so printPhaseProgress should skip re-rendering them.
func (p *Printer) SetStreamedObservations(streamed bool) {
	p.streamedObservations = streamed
}

// SetPlanPreview attaches the server-computed execution plan to the report.
func (p *Printer) SetPlanPreview(preview execTypes.PlanPreview) {
	p.planPreview = &preview
	p.planWarnings = append([]string(nil), preview.Warnings...)
	p.planPhaseByKey = make(map[string]execTypes.PlanPhase, len(preview.Phases))
	for _, phase := range preview.Phases {
		key := NormalizeName(phase.Name)
		p.planPhaseByKey[key] = phase
		if phase.Description != "" {
			p.descriptorMap[key] = phases.Descriptor{
				Name:        phase.Name,
				Description: phase.Description,
				Optional:    phase.Optional,
			}
		}
		if phase.EstimatedDurationSeconds > 0 {
			p.targetDurationByKey[key] = time.Duration(phase.EstimatedDurationSeconds) * time.Second
		}
	}
}

// PrintResults prints only the results portion (after API call completes).
// Used in conjunction with PrintPreExecution for streaming-style output.
func (p *Printer) PrintResults(resp execTypes.Response) {
	p.PrintResultsView(execTypes.RunStandingView{
		Success:      resp.Success,
		Verdict:      resp.Verdict,
		Status:       "",
		ExecutionID:  resp.ExecutionID,
		PhaseSummary: resp.PhaseSummary,
		Phases:       resp.Phases,
		Error:        resp.Error,
	})
}

// PrintResultsView prints the terminal portion of a run from the same curated
// payload serialized by --json.
func (p *Printer) PrintResultsView(view execTypes.RunStandingView) {
	resp := execTypes.Response{
		Success:      view.Success,
		Verdict:      view.Verdict,
		ExecutionID:  view.ExecutionID,
		PhaseSummary: view.PhaseSummary,
		Phases:       view.Phases,
		Error:        view.Error,
		RunHandle:    view.RunHandle,
	}
	// If we already streamed observations via SSE, skip the detailed phase replay
	// and go straight to the condensed results.
	if !p.streamedObservations {
		p.printPhaseProgress(view.Phases)
	}
	p.printPhaseResults(view.Phases)
	p.printSummary(resp)
	p.printRequirementsSummary(resp)
	p.PrintCompletenessSummary(view.Completeness)
	p.printTopPriority(view.TopPriority)
	p.printFailureDigest(view.Phases)
	p.printArtifacts(resp)
	p.printCampaignNudge(resp)
}

// printCampaignNudge renders the improvement-campaign steer when the finding
// load exceeded the single-pass threshold. No-op otherwise.
func (p *Printer) printCampaignNudge(resp execTypes.Response) {
	n := resp.CampaignNudge
	if n == nil {
		return
	}
	fmt.Fprintln(p.w)
	fmt.Fprintln(p.w, p.color.Bold("⚠️  Improvement campaign recommended"))
	fmt.Fprintf(p.w, "   %s\n", n.Reason)
	if len(n.BySeverity) > 0 {
		order := []string{"blocker", "error", "warn", "info", "unspecified"}
		var parts []string
		seen := map[string]struct{}{}
		for _, name := range order {
			if c, ok := n.BySeverity[name]; ok && c > 0 {
				parts = append(parts, fmt.Sprintf("%s=%d", name, c))
				seen[name] = struct{}{}
			}
		}
		var extra []string
		for name, c := range n.BySeverity {
			if _, ok := seen[name]; ok || c <= 0 {
				continue
			}
			extra = append(extra, fmt.Sprintf("%s=%d", name, c))
		}
		sort.Strings(extra)
		parts = append(parts, extra...)
		fmt.Fprintf(p.w, "   findings: %s\n", strings.Join(parts, " "))
	}
	if strings.TrimSpace(n.ArtifactPath) != "" {
		fmt.Fprintf(p.w, "   findings artifact: %s\n", n.ArtifactPath)
	}
	fmt.Fprintf(p.w, "   %s\n", p.color.Cyan(n.Command))
}

func (p *Printer) printPreHeader(phaseNames []string) {
	title := fmt.Sprintf("%s COMPREHENSIVE TEST SUITE", strings.ToUpper(p.scenario))
	paths := repo.DiscoverScenarioPaths(p.scenario)
	estimated := p.estimateTotalFromNames(phaseNames)
	timeoutBudget := p.planTimeoutBudget()
	startText := time.Now().Format("15:04:05")
	scenarioPath := p.scenario
	if paths.ScenarioDir != "" {
		scenarioPath = paths.ScenarioDir
	}

	fmt.Fprintln(p.w, p.color.Cyan("╔═══════════════════════════════════════════════════════════════╗"))
	fmt.Fprintf(p.w, "%s  %-61s%s\n", p.color.Cyan("║"), p.color.BoldCyan(title), p.color.Cyan("║"))
	fmt.Fprintln(p.w, p.color.Cyan("╠═══════════════════════════════════════════════════════════════╣"))
	fmt.Fprintf(p.w, "%s  %-61s%s\n", p.color.Cyan("║"), fmt.Sprintf("Scenario: %s", scenarioPath), p.color.Cyan("║"))
	if p.requestedPreset != "" {
		fmt.Fprintf(p.w, "%s  %-61s%s\n", p.color.Cyan("║"), fmt.Sprintf("Preset: %s", p.requestedPreset), p.color.Cyan("║"))
	}
	if len(p.requestedPhases) > 0 {
		fmt.Fprintf(p.w, "%s  %-61s%s\n", p.color.Cyan("║"), fmt.Sprintf("Requested phases: %s", strings.Join(p.requestedPhases, ", ")), p.color.Cyan("║"))
	}
	if len(p.requestedSkip) > 0 {
		fmt.Fprintf(p.w, "%s  %-61s%s\n", p.color.Cyan("║"), fmt.Sprintf("Skip: %s", strings.Join(p.requestedSkip, ", ")), p.color.Cyan("║"))
	}
	if p.failFast {
		fmt.Fprintf(p.w, "%s  %-61s%s\n", p.color.Cyan("║"), "Fail-fast: enabled", p.color.Cyan("║"))
	}
	fmt.Fprintf(p.w, "%s  %-61s%s\n", p.color.Cyan("║"), fmt.Sprintf("Started: %s", startText), p.color.Cyan("║"))
	if estimated != "" {
		fmt.Fprintf(p.w, "%s  %-61s%s\n", p.color.Cyan("║"), fmt.Sprintf("Estimated: ~%s", estimated), p.color.Cyan("║"))
	}
	if timeoutBudget != "" {
		fmt.Fprintf(p.w, "%s  %-61s%s\n", p.color.Cyan("║"), fmt.Sprintf("Timeout budget: %s", timeoutBudget), p.color.Cyan("║"))
	}
	fmt.Fprintf(p.w, "%s  Phases: %-54d%s\n", p.color.Cyan("║"), len(phaseNames), p.color.Cyan("║"))
	fmt.Fprintln(p.w, p.color.Cyan("╚═══════════════════════════════════════════════════════════════╝"))
	fmt.Fprintln(p.w)
}

func (p *Printer) printPrePlan(phaseNames []string) {
	fmt.Fprintln(p.w, p.color.Bold("Test Plan:"))
	if len(phaseNames) == 0 {
		fmt.Fprintln(p.w, "  • (no phases specified)")
		fmt.Fprintln(p.w)
		return
	}
	for idx, name := range phaseNames {
		target := p.targetDuration(name)
		timeout := p.timeoutDuration(name)
		desc := p.lookupPhaseDescription(name)
		doc := p.phaseDocHint(name)
		disabled := p.disabled[phases.NormalizeName(name)]
		targetText := ""
		if target != "" {
			targetText = fmt.Sprintf("(est ~%s", target)
			if timeout != "" {
				targetText += fmt.Sprintf(" / timeout %s", timeout)
			}
			targetText += ")"
		} else if timeout != "" {
			targetText = fmt.Sprintf("(timeout %s)", timeout)
		}
		line := fmt.Sprintf("  [%d/%d] %-14s %-10s", idx+1, len(phaseNames), name, targetText)
		if disabled.Disabled {
			line += " [globally disabled]"
		}
		if note := p.phaseEstimateNote(name); note != "" {
			line += " [" + note + "]"
		}
		if desc != "" {
			line = fmt.Sprintf("%s → %s", line, desc)
		}
		if doc != "" {
			line = fmt.Sprintf("%s (docs: %s)", line, doc)
		}
		fmt.Fprintln(p.w, p.color.Cyan(line))
	}
	fmt.Fprintln(p.w)
	if len(p.planWarnings) > 0 {
		fmt.Fprintln(p.w, p.color.Bold("Plan warnings:"))
		for _, warning := range p.planWarnings {
			fmt.Fprintf(p.w, "  • %s\n", warning)
		}
		fmt.Fprintln(p.w)
	}
	fmt.Fprintln(p.w, p.color.Cyan("Starting execution..."))
	fmt.Fprintln(p.w)
}

func (p *Printer) estimateTotalFromNames(phaseNames []string) string {
	if len(phaseNames) == 0 {
		return ""
	}
	var total time.Duration
	for _, name := range phaseNames {
		if d, ok := p.targetDurationByKey[NormalizeName(name)]; ok && d > 0 {
			total += d
		}
	}
	if total == 0 {
		return ""
	}
	return total.Truncate(time.Second).String()
}

func (p *Printer) printHeader(resp execTypes.Response) {
	title := fmt.Sprintf("%s COMPREHENSIVE TEST SUITE", strings.ToUpper(p.scenario))
	startText := FormatTimestampShort(resp.StartedAt, "unknown")
	finishText := FormatTimestampShort(resp.CompletedAt, "pending")
	duration := FormatRunDuration(resp.PhaseSummary.DurationSeconds, resp.StartedAt, resp.CompletedAt)
	preset := textutil.FirstNonEmpty(resp.PresetUsed, p.requestedPreset)
	paths := repo.DiscoverScenarioPaths(p.scenario)
	estimated := p.estimateTotal(resp.Phases)
	timeoutBudget := p.planTimeoutBudget()
	scenarioPath := p.scenario
	if paths.ScenarioDir != "" {
		scenarioPath = paths.ScenarioDir
	}

	fmt.Fprintln(p.w, p.color.Cyan("╔═══════════════════════════════════════════════════════════════╗"))
	fmt.Fprintf(p.w, "%s  %-61s%s\n", p.color.Cyan("║"), p.color.BoldCyan(title), p.color.Cyan("║"))
	fmt.Fprintln(p.w, p.color.Cyan("╠═══════════════════════════════════════════════════════════════╣"))
	fmt.Fprintf(p.w, "%s  %-61s%s\n", p.color.Cyan("║"), fmt.Sprintf("Scenario: %s", scenarioPath), p.color.Cyan("║"))
	if preset != "" {
		fmt.Fprintf(p.w, "%s  %-61s%s\n", p.color.Cyan("║"), fmt.Sprintf("Preset: %s", preset), p.color.Cyan("║"))
	}
	if len(p.requestedPhases) > 0 {
		fmt.Fprintf(p.w, "%s  %-61s%s\n", p.color.Cyan("║"), fmt.Sprintf("Requested phases: %s", strings.Join(p.requestedPhases, ", ")), p.color.Cyan("║"))
	}
	if len(p.requestedSkip) > 0 {
		fmt.Fprintf(p.w, "%s  %-61s%s\n", p.color.Cyan("║"), fmt.Sprintf("Skip: %s", strings.Join(p.requestedSkip, ", ")), p.color.Cyan("║"))
	}
	if p.failFast {
		fmt.Fprintf(p.w, "%s  %-61s%s\n", p.color.Cyan("║"), "Fail-fast: enabled", p.color.Cyan("║"))
	}
	fmt.Fprintf(p.w, "%s  %-61s%s\n", p.color.Cyan("║"), fmt.Sprintf("Started: %s", startText), p.color.Cyan("║"))
	fmt.Fprintf(p.w, "%s  %-61s%s\n", p.color.Cyan("║"), fmt.Sprintf("Finished: %s", finishText), p.color.Cyan("║"))
	fmt.Fprintf(p.w, "%s  %-61s%s\n", p.color.Cyan("║"), fmt.Sprintf("Duration: %s", duration), p.color.Cyan("║"))
	if estimated != "" {
		fmt.Fprintf(p.w, "%s  %-61s%s\n", p.color.Cyan("║"), fmt.Sprintf("Estimated plan time: %s", estimated), p.color.Cyan("║"))
	}
	if timeoutBudget != "" {
		fmt.Fprintf(p.w, "%s  %-61s%s\n", p.color.Cyan("║"), fmt.Sprintf("Timeout budget: %s", timeoutBudget), p.color.Cyan("║"))
	}
	fmt.Fprintf(p.w, "%s  Phases: %-54d%s\n", p.color.Cyan("║"), len(resp.Phases), p.color.Cyan("║"))
	fmt.Fprintln(p.w, p.color.Cyan("╚═══════════════════════════════════════════════════════════════╝"))
	fmt.Fprintln(p.w)
}

func (p *Printer) printPlan(phasesData []execTypes.Phase) {
	fmt.Fprintln(p.w, p.color.Bold("Test Plan:"))
	if len(phasesData) == 0 {
		fmt.Fprintln(p.w, "  • (planner returned no phases)")
		fmt.Fprintln(p.w)
		return
	}
	for idx, phase := range phasesData {
		target := p.targetDuration(phase.Name)
		desc := p.lookupPhaseDescription(phase.Name)
		doc := p.phaseDocHint(phase.Name)
		// Format: [1/6] structure       (±120s)  → Description
		targetText := ""
		if target != "" {
			targetText = fmt.Sprintf("(±%s)", target)
		}
		line := fmt.Sprintf("  [%d/%d] %-14s %-10s", idx+1, len(phasesData), phase.Name, targetText)
		if desc != "" {
			line = fmt.Sprintf("%s → %s", line, desc)
		}
		if doc != "" {
			line = fmt.Sprintf("%s (docs: %s)", line, doc)
		}
		fmt.Fprintln(p.w, p.color.Cyan(line))
	}
	fmt.Fprintln(p.w)
	fmt.Fprintln(p.w, p.color.Cyan("Starting execution..."))
	fmt.Fprintln(p.w)
}

func (p *Printer) printPhaseProgress(phasesData []execTypes.Phase) {
	if len(phasesData) == 0 {
		return
	}
	total := len(phasesData)
	for idx, phase := range phasesData {
		key := NormalizeName(phase.Name)
		duration := time.Duration(phase.DurationSeconds * float64(time.Second))
		if duration < 0 {
			duration = 0
		}
		durationSec := int(duration.Seconds())
		target := p.targetDuration(key)
		status := strings.ToLower(textutil.FirstNonEmpty(phase.Status, "pending"))
		timestamp := time.Now().Unix()

		// Count observations/tests (estimate based on available data)
		testCount := len(phase.Observations)
		if testCount == 0 {
			testCount = 1 // At minimum, 1 test per phase
		}
		errorCount := 0
		warningCount := 0
		if phase.Error != "" {
			errorCount = 1
		}
		if phase.LogPath != "" {
			warningCount = CountLinesContaining(phase.LogPath, "[WARNING")
		}

		// Machine-parseable marker: PHASE_START
		fmt.Fprintf(p.w, "[PHASE_START:%s:%d/%d:%d]\n", key, idx+1, total, timestamp)

		// Visual separator and header
		fmt.Fprintln(p.w, phaseSeparator)
		targetText := ""
		if target != "" {
			targetText = fmt.Sprintf("Timeout: %s • ", target)
		}
		headerLine := fmt.Sprintf("[%d/%d] %s • %sStarted: %s",
			idx+1, total, strings.ToUpper(key), targetText,
			time.Now().Format("15:04:05"))
		fmt.Fprintln(p.w, p.color.Bold(headerLine))

		// Show log path (like legacy shows script path)
		if phase.LogPath != "" {
			fmt.Fprintf(p.w, "   %s %s\n", p.color.Cyan("Log:"), phase.LogPath)
		}
		fmt.Fprintln(p.w, phaseSeparator)

		// Show any observations from the phase (skip if already streamed via SSE)
		if len(phase.Observations) > 0 && !p.streamedObservations {
			for _, obs := range phase.Observations {
				text := strings.TrimSpace(obs.String())
				if text == "" {
					continue
				}
				if obs.IsSection() {
					// Section headers get a blank line before them for visual grouping
					fmt.Fprintf(p.w, "\n%s\n", text)
				} else if obs.Prefix != "" {
					// Prefixed observations already include status icon via String()
					fmt.Fprintf(p.w, "%s\n", text)
				} else {
					// Plain observations get a checkmark
					fmt.Fprintf(p.w, "%s %s\n", p.color.Green("✅"), text)
				}
			}
		}

		// Machine-parseable marker: PHASE_END
		fmt.Fprintf(p.w, "[PHASE_END:%s:%s:%ds:%dtests:%derrors:%dwarnings]\n",
			key, status, durationSec, testCount, errorCount, warningCount)

		// Visual footer with status
		fmt.Fprintln(p.w, phaseSeparator)
		review := ScorecardEvidence(phase).needsReview(status)
		statusText := fmt.Sprintf("[%d/%d] %s %s • %ds",
			idx+1, total, strings.ToUpper(key), strings.ToUpper(status), durationSec)
		if review {
			statusText += " · see phase results"
		} else if testCount > 0 {
			statusText = fmt.Sprintf("%s (%d tests", statusText, testCount)
			if warningCount > 0 {
				statusText = fmt.Sprintf("%s, %d warnings", statusText, warningCount)
			}
			statusText = statusText + ")"
		}
		fmt.Fprintln(p.w, p.phaseStatusLine(status, statusText, review))
		fmt.Fprintln(p.w, phaseSeparator)
		fmt.Fprintln(p.w)
	}
}

func (p *Printer) phaseStatusLine(status, text string, review bool) string {
	if review {
		return p.color.Yellow("⚠ " + text)
	}
	return p.color.StatusColor(status, StatusIcon(status)+" "+text)
}

func (p *Printer) printPhaseResults(phasesData []execTypes.Phase) {
	// Phase results summary in a box (matches legacy TEST SUITE COMPLETE box)
	passed := 0
	failed := 0
	var totalDuration time.Duration
	for _, phase := range phasesData {
		if strings.EqualFold(phase.Status, "passed") {
			passed++
		} else if strings.EqualFold(phase.Status, "failed") || strings.EqualFold(phase.Status, "error") {
			failed++
		}
		totalDuration += time.Duration(phase.DurationSeconds * float64(time.Second))
	}

	fmt.Fprintln(p.w, p.color.Cyan("╔═══════════════════════════════════════════════════════════════╗"))
	fmt.Fprintf(p.w, "%s  %-61s%s\n", p.color.Cyan("║"), p.color.BoldCyan("TEST SUITE COMPLETE"), p.color.Cyan("║"))
	fmt.Fprintln(p.w, p.color.Cyan("╠═══════════════════════════════════════════════════════════════╣"))
	resultText := fmt.Sprintf("Results: %d passed • %d failed • Duration: %s",
		passed, failed, totalDuration.Truncate(time.Second).String())
	fmt.Fprintf(p.w, "%s  %-61s%s\n", p.color.Cyan("║"), resultText, p.color.Cyan("║"))
	fmt.Fprintln(p.w, p.color.Cyan("╚═══════════════════════════════════════════════════════════════╝"))
	fmt.Fprintln(p.w)

	// Phase results breakdown
	fmt.Fprintln(p.w, p.color.Bold("PHASE RESULTS:"))
	if len(phasesData) == 0 {
		fmt.Fprintln(p.w, "  (no phases recorded)")
		return
	}
	for _, phase := range phasesData {
		status := strings.ToUpper(textutil.FirstNonEmpty(phase.Status, "unknown"))
		durationText := FormatPhaseDuration(phase.DurationSeconds)
		warnings := WarningObservations(phase.Observations, 3)
		evidence := ScorecardEvidence(phase)
		review := evidence.needsReview(status)
		phaseLine := fmt.Sprintf("phase-%-14s •  %-6s", phase.Name, durationText)
		if review {
			phaseLine += " — passed · review details below"
		} else if headline := p.phaseHeadline(phase); status != "PASSED" && headline != "" {
			phaseLine += " — " + headline
		}
		fmt.Fprintln(p.w, "  "+p.phaseStatusLine(phase.Status, phaseLine, review))

		// Always show the log path for quick navigation
		if phase.LogPath != "" {
			fmt.Fprintf(p.w, "     log: %s\n", DescribeLogPath(phase.LogPath))
		}
		if strings.EqualFold(status, "PASSED") && len(warnings) > 0 {
			fmt.Fprintf(p.w, "     warnings: %s\n", strings.Join(warnings, " | "))
		}

		// Failed/error phases get a single-line fix hint and doc pointer
		if !strings.EqualFold(status, "PASSED") {
			if fix := p.phaseFixHint(phase); fix != "" {
				fmt.Fprintf(p.w, "     fix: %s\n", fix)
			}
			if doc := p.phaseDocHint(phase.Name); doc != "" {
				fmt.Fprintf(p.w, "     docs: %s\n", doc)
			}
		}

		// Uniform per-phase maturity scorecard (Phase Capability Contract): every
		// phase with a standing shows more than a status row — its rung, the single
		// next move, and a runnable doc-search topic.
		p.printPhaseStanding(phase, evidence)
	}
	fmt.Fprintln(p.w)
}

func (p *Printer) printSummary(resp execTypes.Response) {
	verdict := strings.ToUpper(strings.TrimSpace(resp.Verdict))
	if verdict == "PARTIAL" {
		p.printPartialSummary(resp)
		return
	}
	if resp.Success {
		review := false
		for _, phase := range resp.Phases {
			if ScorecardEvidence(phase).Summary != "" {
				review = true
				break
			}
		}
		if review {
			fmt.Fprintln(p.w, p.color.Yellow("Run passed. Review the findings or unknowns in the phase results."))
		} else {
			fmt.Fprintln(p.w, p.color.BoldGreen("🎉 All required tests passed!"))
			fmt.Fprintf(p.w, "%s %s testing infrastructure is working correctly\n",
				p.color.Green("✅"), p.scenario)
		}
		if resp.PhaseSummary.Skipped > 0 {
			// Optional phases that the runnability gate could not run in this
			// environment. They do not gate the PASS but are surfaced honestly.
			fmt.Fprintf(p.w, "%s %d optional phase(s) skipped (not runnable here):\n",
				p.color.Yellow("⏭️"), resp.PhaseSummary.Skipped)
			for _, phase := range resp.Phases {
				if !strings.EqualFold(phase.Status, "skipped") {
					continue
				}
				reason := strings.TrimSpace(phase.RunnabilityReason)
				if reason == "" {
					reason = "not runnable in this environment"
				}
				fmt.Fprintf(p.w, "   %s — %s\n", strings.ToUpper(phase.Name), reason)
			}
		}
		if resp.PhaseSummary.NotEvaluated > 0 {
			fmt.Fprintf(p.w, "%s %d phase(s) had no evaluation evidence; this does not count as a pass.\n",
				p.color.Yellow("⚠"), resp.PhaseSummary.NotEvaluated)
		}
		fmt.Fprintln(p.w)
	} else {
		// Failure summary
		total := resp.PhaseSummary.Total
		passed := resp.PhaseSummary.Passed
		failed := resp.PhaseSummary.Failed
		duration := FormatRunDuration(resp.PhaseSummary.DurationSeconds, resp.StartedAt, resp.CompletedAt)

		fmt.Fprintln(p.w)
		fmt.Fprintln(p.w, p.color.Bold("Summary:"))
		results := fmt.Sprintf("  • Results: %s • %s",
			p.color.Green(fmt.Sprintf("%d passed", passed)),
			p.color.Red(fmt.Sprintf("%d failed", failed)))
		if resp.PhaseSummary.Skipped > 0 {
			results += " • " + p.color.Yellow(fmt.Sprintf("%d skipped", resp.PhaseSummary.Skipped))
		}
		if resp.PhaseSummary.NotEvaluated > 0 {
			results += " • " + p.color.Yellow(fmt.Sprintf("%d not evaluated", resp.PhaseSummary.NotEvaluated))
		}
		fmt.Fprintf(p.w, "%s • %d total\n", results, total)
		fmt.Fprintf(p.w, "  • Duration: %s\n", duration)
		if resp.PhaseSummary.ObservationCount != nil && *resp.PhaseSummary.ObservationCount > 0 {
			fmt.Fprintf(p.w, "  • Observations recorded: %d\n", *resp.PhaseSummary.ObservationCount)
		}
		fmt.Fprintf(p.w, "  • Status: %s failures detected (see analysis below)\n", p.color.Yellow("⚠"))
	}
}

// printRequirementsSummary renders PRD operational-target and requirement
// status on EVERY run, regardless of which phases were selected. This is the
// surface that keeps the requirements system discoverable: a full suite shows
// refreshed counts plus this run's promotions/regressions; a partial/targeted
// run shows the last-synced counts flagged stale, with the refresh command.
func (p *Printer) printRequirementsSummary(resp execTypes.Response) {
	r := resp.Requirements
	if r == nil {
		// Scenario has no requirements/ tree — nothing to show.
		return
	}

	fmt.Fprintln(p.w)
	regressions := r.Regressions()
	header := "REQUIREMENTS & OPERATIONAL TARGETS:"
	if len(regressions) > 0 {
		// Loud, non-zero regression signal in the section header itself.
		fmt.Fprintln(p.w, p.color.BoldRed("⛔ "+header+fmt.Sprintf(" %d regressed this run", len(regressions))))
	} else {
		fmt.Fprintln(p.w, p.color.Bold(header))
	}

	// Operational targets line, with per-priority breakdown when available.
	otLine := fmt.Sprintf("  • Operational targets: %s complete",
		p.color.Bold(fmt.Sprintf("%d/%d", r.OTComplete, r.OTTotal)))
	if band := formatOTByPriority(r.OTByPriority); band != "" {
		otLine += "  (" + band + ")"
	}
	fmt.Fprintln(p.w, otLine)

	// Requirements line, with non-complete status breakdown when available.
	reqLine := fmt.Sprintf("  • Requirements: %s complete",
		p.color.Bold(fmt.Sprintf("%d/%d", r.ReqComplete, r.ReqTotal)))
	if breakdown := formatReqRemainder(r.ReqByStatus); breakdown != "" {
		reqLine += "  (" + breakdown + ")"
	}
	fmt.Fprintln(p.w, reqLine)

	if r.Synced {
		p.printRequirementsChanges(r, regressions)
	} else {
		p.printRequirementsStale(r)
	}

	// Docs pointer — self-contained, lives in test-genie's own docs.
	fmt.Fprintf(p.w, "  %s How it works: %s · raise coverage: %s\n",
		p.color.Cyan("📚"),
		"scenarios/test-genie/docs/requirements/STATUS_MODEL.md",
		"scenarios/test-genie/docs/requirements/IMPROVING_COVERAGE.md")
	fmt.Fprintln(p.w)
}

// printRequirementsChanges renders this run's status transitions (fresh sync).
func (p *Printer) printRequirementsChanges(r *execTypes.RequirementsSummary, regressions []execTypes.RequirementChange) {
	promotions := r.Promotions()
	if len(promotions) == 0 && len(regressions) == 0 {
		fmt.Fprintf(p.w, "  • %s\n", p.color.Green("No requirement status changes this run"))
		return
	}
	// Regressions first, escalated — a shipped feature dropping out of complete
	// is the most important thing an agent can learn from this report.
	if len(regressions) > 0 {
		fmt.Fprintf(p.w, "  %s %s\n", p.color.BoldRed("▼"),
			p.color.BoldRed(fmt.Sprintf("%d requirement(s) regressed:", len(regressions))))
		for _, c := range regressions {
			fmt.Fprintf(p.w, "      %s %s%s → %s\n",
				p.color.Red("▼"), c.ID, formatPRDRef(c.PRDRef),
				p.color.Red(fmt.Sprintf("%s → %s", c.From, c.To)))
		}
	}
	if len(promotions) > 0 {
		fmt.Fprintf(p.w, "  %s %d requirement(s) now complete:\n",
			p.color.Green("▲"), len(promotions))
		for _, c := range promotions {
			fmt.Fprintf(p.w, "      %s %s%s %s → %s\n",
				p.color.Green("▲"), c.ID, formatPRDRef(c.PRDRef),
				c.From, p.color.Green(c.To))
		}
	}
}

// printRequirementsStale renders the cached-counts notice for a partial/gated
// run: the counts are real (last persisted), but were not refreshed this run.
func (p *Printer) printRequirementsStale(r *execTypes.RequirementsSummary) {
	reason := strings.TrimSpace(r.SkipReason)
	if reason == "" {
		reason = "this run did not run the full suite"
	}
	fmt.Fprintf(p.w, "  %s %s\n", p.color.Yellow("⚠"),
		p.color.Yellow("Not updated this run — "+reason+"."))
	asOf := formatSyncedDate(r.LastSyncedAt)
	if asOf != "" {
		fmt.Fprintf(p.w, "    Counts are from the last full sync (%s).\n", asOf)
	} else {
		fmt.Fprintln(p.w, "    Counts are from the last full sync.")
	}
	fmt.Fprintf(p.w, "    To refresh: %s\n",
		p.color.Cyan(fmt.Sprintf("test-genie execute %s", p.scenario)))
}

// formatOTByPriority renders "P0 2/2 · P1 1/3 · P2 0/2" in fixed priority order.
func formatOTByPriority(byPriority map[string]execTypes.OTCount) string {
	if len(byPriority) == 0 {
		return ""
	}
	var parts []string
	for _, band := range []string{"P0", "P1", "P2"} {
		if c, ok := byPriority[band]; ok && c.Total > 0 {
			parts = append(parts, fmt.Sprintf("%s %d/%d", band, c.Complete, c.Total))
		}
	}
	return strings.Join(parts, " · ")
}

// formatReqRemainder renders the non-complete requirement status counts, e.g.
// "in_progress 4 · planned 2 · pending 1". Returns "" when all are complete.
func formatReqRemainder(byStatus map[string]int) string {
	if len(byStatus) == 0 {
		return ""
	}
	var parts []string
	for _, status := range []string{"in_progress", "planned", "pending", "not_implemented"} {
		if n, ok := byStatus[status]; ok && n > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", status, n))
		}
	}
	return strings.Join(parts, " · ")
}

// formatPRDRef wraps a non-empty PRD reference for inline display.
func formatPRDRef(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	return " (" + ref + ")"
}

// formatSyncedDate parses an RFC3339 timestamp and returns the date portion.
func formatSyncedDate(ts string) string {
	ts = strings.TrimSpace(ts)
	if ts == "" {
		return ""
	}
	if t, err := time.Parse(time.RFC3339, ts); err == nil {
		return t.Format("2006-01-02")
	}
	// Fall back to whatever prefix looks like a date.
	if len(ts) >= 10 {
		return ts[:10]
	}
	return ts
}

// printPartialSummary renders the PARTIAL verdict: nothing failed, but one or
// more phases could not run in this environment and were skipped with a reason.
// Exit code stays 0 (Success=true); the label is loud so a strict gate can
// still choose to reject a partial run from the machine-readable verdict.
func (p *Printer) printPartialSummary(resp execTypes.Response) {
	total := resp.PhaseSummary.Total
	passed := resp.PhaseSummary.Passed
	skipped := resp.PhaseSummary.Skipped
	duration := FormatRunDuration(resp.PhaseSummary.DurationSeconds, resp.StartedAt, resp.CompletedAt)

	fmt.Fprintln(p.w)
	fmt.Fprintln(p.w, p.color.Bold(p.color.Yellow("◐ PARTIAL — ran what this environment allows; some phases were skipped")))
	fmt.Fprintf(p.w, "  • Results: %s • %s • %d total\n",
		p.color.Green(fmt.Sprintf("%d passed", passed)),
		p.color.Yellow(fmt.Sprintf("%d skipped", skipped)),
		total)
	if resp.PhaseSummary.NotEvaluated > 0 {
		fmt.Fprintf(p.w, "  • %s %d phase(s) had no evaluation evidence\n", p.color.Yellow("Not evaluated:"), resp.PhaseSummary.NotEvaluated)
	}
	fmt.Fprintf(p.w, "  • Duration: %s\n", duration)
	for _, phase := range resp.Phases {
		if !strings.EqualFold(phase.Status, "skipped") {
			continue
		}
		reason := strings.TrimSpace(phase.RunnabilityReason)
		if reason == "" {
			reason = "not runnable in this environment"
		}
		fmt.Fprintf(p.w, "  %s %s — %s\n", p.color.Yellow("⏭️"), strings.ToUpper(phase.Name), reason)
		if rem := strings.TrimSpace(phase.Remediation); rem != "" {
			fmt.Fprintf(p.w, "       %s %s\n", p.color.Cyan("fix:"), rem)
		}
	}
	fmt.Fprintln(p.w)
}

func (p *Printer) printFailureDigest(phasesData []execTypes.Phase) {
	failed := FilterFailedPhases(phasesData)
	if len(failed) == 0 {
		return
	}
	fmt.Fprintln(p.w)
	fmt.Fprintln(p.w, p.color.BoldRed("ERROR DIGEST:"))
	insights := AnalyzePhaseFailures(failed)
	for _, insight := range insights {
		fmt.Fprintf(p.w, "  %s %s\n", p.color.Red("❌"), p.color.BoldRed(strings.ToUpper(insight.Phase)))
		if insight.Cause != "" {
			fmt.Fprintf(p.w, "     %s %s\n", p.color.Red("cause:"), insight.Cause)
		}
		if insight.Detail != "" {
			fmt.Fprintf(p.w, "     detail: %s\n", insight.Detail)
		}
		if len(insight.Impact) > 0 {
			fmt.Fprintf(p.w, "     %s blocks %s\n", p.color.Yellow("impact:"), strings.Join(insight.Impact, ", "))
		}
		if len(insight.Fixes) > 0 {
			fmt.Fprintf(p.w, "     %s\n", p.color.Cyan("quick fixes:"))
			for i, fix := range insight.Fixes {
				fmt.Fprintf(p.w, "       %d) %s\n", i+1, fix)
			}
		}
		if insight.Log != "" {
			fmt.Fprintf(p.w, "     log: %s\n", insight.Log)
		}
		if len(insight.Observations) > 0 {
			fmt.Fprintln(p.w, "     observations:")
			for _, obs := range insight.Observations {
				fmt.Fprintf(p.w, "       • %s\n", obs)
			}
		}
	}

	if cp := SummarizeCriticalPath(insights); cp != nil {
		fmt.Fprintln(p.w)
		fmt.Fprintln(p.w, p.color.Bold("CRITICAL PATH ANALYSIS:"))
		fmt.Fprintf(p.w, "  %s Primary: %s — %s\n",
			p.color.BoldRed("🔴"),
			p.color.Bold(cp.PrimaryPhase),
			cp.PrimaryCause)
		if cp.Detail != "" {
			fmt.Fprintf(p.w, "     Detail: %s\n", cp.Detail)
		}
		if len(cp.BlockedPhases) > 0 {
			fmt.Fprintf(p.w, "     %s %s\n", p.color.Yellow("Blocks:"), strings.Join(cp.BlockedPhases, ", "))
		}
		if len(cp.QuickFixes) > 0 {
			fmt.Fprintf(p.w, "  %s Quick fix guide:\n", p.color.Cyan("🧭"))
			for i, fix := range cp.QuickFixes {
				fmt.Fprintf(p.w, "     %d) %s\n", i+1, fix)
			}
		}
	}
}

func (p *Printer) printQuickFixGuide(phasesData []execTypes.Phase) {
	failed := FilterFailedPhases(phasesData)
	if len(failed) == 0 {
		return
	}
	insights := AnalyzePhaseFailures(failed)
	if len(insights) == 0 {
		return
	}
	fmt.Fprintln(p.w)
	fmt.Fprintln(p.w, p.color.BoldCyan("QUICK FIX GUIDE:"))
	step := 1
	for _, insight := range insights {
		if len(insight.Fixes) == 0 {
			continue
		}
		for _, fix := range insight.Fixes {
			fix = strings.TrimSpace(fix)
			if fix == "" {
				continue
			}
			fmt.Fprintf(p.w, "  %s %s (%s)\n",
				p.color.Cyan(fmt.Sprintf("%d)", step)),
				fix,
				p.color.Yellow(insight.Phase))
			step++
		}
	}
	if step == 1 {
		fmt.Fprintln(p.w, "  (no quick fixes detected; check phase logs)")
	}
}

func (p *Printer) printDebugGuides(phasesData []execTypes.Phase) {
	failed := FilterFailedPhases(phasesData)
	if len(failed) < 2 {
		return
	}
	fmt.Fprintln(p.w)
	fmt.Fprintln(p.w, p.color.BoldYellow("PHASE-SPECIFIC DEBUG GUIDES:"))
	for _, phase := range failed {
		switch NormalizeName(phase.Name) {
		case "unit":
			fmt.Fprintf(p.w, "  • %s: common issues → missing migrations, stale module cache, missing deps\n", p.color.Bold("UNIT"))
			fmt.Fprintln(p.w, p.color.Cyan("    Quick checks: go clean -testcache | reinstall UI deps | rerun go/node tests directly"))
		case "integration":
			fmt.Fprintf(p.w, "  • %s: common issues → scenario not running (API_PORT), stale UI bundle, unavailable Device Control browser\n", p.color.Bold("INTEGRATION"))
			fmt.Fprintln(p.w, p.color.Cyan("    Quick checks: vrooli scenario restart <scenario> | vrooli scenario status <scenario> | device-control status"))
		case "performance":
			fmt.Fprintf(p.w, "  • %s: common issues → Lighthouse scores, bundle too large, slow page load\n", p.color.Bold("PERFORMANCE"))
			fmt.Fprintln(p.w, p.color.Cyan("    Quick checks: open coverage/lighthouse/*.html | pnpm run analyze | inspect ui/dist/assets"))
		case "structure":
			fmt.Fprintf(p.w, "  • %s: common issues → UI smoke failing, missing files, invalid JSON config\n", p.color.Bold("STRUCTURE"))
			fmt.Fprintln(p.w, p.color.Cyan("    Quick checks: tail logs/<scenario>-api.log | validate .vrooli/service.json | restart scenario"))
		case "business":
			fmt.Fprintf(p.w, "  • %s: common issues → API contract changes, CLI drift, websocket issues\n", p.color.Bold("BUSINESS"))
			fmt.Fprintln(p.w, p.color.Cyan("    Quick checks: rerun CLI against API | inspect API logs | rebuild UI bundle"))
		case "dependencies":
			fmt.Fprintf(p.w, "  • %s: common issues → missing resources, install drift, pinned versions outdated\n", p.color.Bold("DEPENDENCIES"))
			fmt.Fprintln(p.w, p.color.Cyan("    Quick checks: verify required resources or SQLite path | reinstall deps | rerun install scripts"))
		}
	}
}

func (p *Printer) printArtifacts(resp execTypes.Response) {
	if len(resp.Links) == 0 && len(resp.Metadata) == 0 {
		paths := CollectArtifactRoots(resp.Phases)
		if len(paths) == 0 {
			return
		}
	}
	fmt.Fprintln(p.w)
	fmt.Fprintln(p.w, p.color.Bold("📊 Test Artifacts Summary"))
	fmt.Fprintln(p.w, "════════════════════════════════════════")

	if paths := repo.DiscoverScenarioPaths(p.scenario); paths.ScenarioDir != "" {
		logsDir := artifactpaths.ScenarioPath(paths.ScenarioDir, artifactpaths.CoverageRoot, "logs")
		if repo.Exists(logsDir) {
			fmt.Fprintf(p.w, "Directory: %s\n", p.color.Cyan(logsDir))
		}
	}

	if artifactLines := DescribeArtifacts(resp.Phases); len(artifactLines) > 0 {
		fmt.Fprintln(p.w)
		for _, line := range artifactLines {
			fmt.Fprintf(p.w, "  • %s\n", line)
		}
	}
	for _, line := range DescribeCoverage(p.scenario, resp.Phases) {
		fmt.Fprintf(p.w, "  • %s\n", line)
	}

	printMap := func(m map[string]any) {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, key := range keys {
			value := fmt.Sprintf("%v", m[key])
			if strings.TrimSpace(value) == "" {
				continue
			}
			fmt.Fprintf(p.w, "  • %s: %s\n", key, value)
		}
	}
	if len(resp.Links) > 0 {
		printMap(resp.Links)
	}
	if len(resp.Metadata) > 0 {
		printMap(resp.Metadata)
	}

	if diag := DiagnoseFailures(resp.Phases); diag != nil {
		fmt.Fprintln(p.w)
		fmt.Fprintln(p.w, p.color.Bold("Root-cause summary:"))
		if diag.Primary != "" {
			fmt.Fprintf(p.w, "  %s Primary blocker: %s\n", p.color.BoldRed("🔴"), diag.Primary)
			if diag.PrimaryPhase != "" {
				fmt.Fprintf(p.w, "     Phase: %s\n", p.color.Bold(diag.PrimaryPhase))
			}
			if diag.Details != "" {
				fmt.Fprintf(p.w, "     Details: %s\n", diag.Details)
			}
			if len(diag.ImpactedPhases) > 0 {
				fmt.Fprintf(p.w, "     %s blocks %s\n", p.color.Yellow("Impact:"), strings.Join(diag.ImpactedPhases, ", "))
			}
		}
		if len(diag.SecondaryIssues) > 0 {
			fmt.Fprintf(p.w, "  %s Secondary issues:\n", p.color.BoldYellow("🟡"))
			for _, issue := range diag.SecondaryIssues {
				fmt.Fprintf(p.w, "     • %s\n", issue)
			}
		}
		if len(diag.QuickFixes) > 0 {
			fmt.Fprintf(p.w, "  %s Quick fixes:\n", p.color.Cyan("🧭"))
			for idx, fix := range diag.QuickFixes {
				fmt.Fprintf(p.w, "     %d) %s\n", idx+1, fix)
			}
		}
	}
}

// phaseDocs resolves a phase's documentation paths from the canonical catalog
// (repo-relative paths derived by convention), keeping the doc surface in
// lockstep with the phase registry instead of a hand-maintained map.
func phaseDocs(name string) []string {
	rawDocs := catalogphases.DocPaths(name)
	if len(rawDocs) == 0 {
		return nil
	}
	resolved := make([]string, 0, len(rawDocs))
	for _, doc := range rawDocs {
		resolved = append(resolved, repo.AbsPath(doc))
	}
	return resolved
}

func (p *Printer) printDocs(phases []execTypes.Phase) {
	// Collect failed phases
	var failedPhases []string
	for _, phase := range phases {
		if phase.Status == "failed" {
			failedPhases = append(failedPhases, strings.ToLower(phase.Name))
		}
	}

	// Only show docs if there are failures
	if len(failedPhases) == 0 {
		return
	}

	// Collect unique docs relevant to failed phases
	docsSet := make(map[string]struct{})
	for _, phaseName := range failedPhases {
		for _, doc := range phaseDocs(phaseName) {
			docsSet[doc] = struct{}{}
		}
	}

	// Convert to sorted slice
	var docs []string
	for doc := range docsSet {
		docs = append(docs, doc)
	}
	sort.Strings(docs)

	if len(docs) == 0 {
		return
	}

	fmt.Fprintln(p.w)
	fmt.Fprintln(p.w, p.color.Bold("📚 DOCUMENTATION:"))
	for _, doc := range docs {
		fmt.Fprintf(p.w, "   • %s\n", p.color.Cyan(doc))
	}
	if paths := repo.DiscoverScenarioPaths(p.scenario); paths.TestDir != "" {
		fmt.Fprintf(p.w, "   • Test files in: %s\n", p.color.Cyan(paths.TestDir))
	}
	fmt.Fprintln(p.w)
}

// phaseHeadline selects a single-line headline for a phase, prioritizing explicit
// errors, then the first interesting line from the log, then classification/remediation.
func (p *Printer) phaseHeadline(phase execTypes.Phase) string {
	if text := strings.TrimSpace(phase.Error); text != "" {
		return firstLine(text)
	}
	if content := ReadLogSnippet(phase.LogPath, 4000); content != "" {
		if line := firstInterestingLine(content); line != "" {
			return line
		}
	}
	if phase.Classification != "" {
		return phase.Classification
	}
	if phase.Remediation != "" {
		return phase.Remediation
	}
	return ""
}

// phaseFixHint returns a concise fix hint for the phase.
func (p *Printer) phaseFixHint(phase execTypes.Phase) string {
	if fix := strings.TrimSpace(phase.Remediation); fix != "" {
		return fix
	}
	if strings.TrimSpace(phase.Error) != "" {
		return "Fix the errors shown above, then rerun execute"
	}
	if phase.Classification != "" {
		return fmt.Sprintf("Resolve %s issue, then rerun execute", phase.Classification)
	}
	return ""
}

// phaseDocHint returns the first doc link for the phase, if any.
func (p *Printer) phaseDocHint(name string) string {
	docs := phaseDocs(name)
	if len(docs) == 0 {
		return ""
	}
	return docs[0]
}

// firstInterestingLine finds the first error-like line in content, falling back to
// the first non-empty line.
func firstInterestingLine(content string) string {
	lines := strings.Split(content, "\n")
	var fallback string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if fallback == "" {
			fallback = trimmed
		}
		lower := strings.ToLower(trimmed)
		if strings.Contains(lower, "error") ||
			strings.Contains(lower, "fail") ||
			strings.Contains(lower, "missing") ||
			strings.Contains(trimmed, "❌") {
			return trimmed
		}
	}
	return fallback
}

// firstLine returns the first non-empty line from a multi-line string.
func firstLine(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func (p *Printer) lookupPhaseDescription(name string) string {
	desc, ok := p.descriptorMap[strings.ToLower(name)]
	if !ok {
		return ""
	}
	return desc.Description
}

func (p *Printer) targetDuration(name string) string {
	if d, ok := p.targetDurationByKey[NormalizeName(name)]; ok && d > 0 {
		return d.Truncate(time.Second).String()
	}
	return ""
}

func (p *Printer) timeoutDuration(name string) string {
	if phase, ok := p.planPhaseByKey[NormalizeName(name)]; ok && phase.TimeoutSeconds > 0 {
		return (time.Duration(phase.TimeoutSeconds) * time.Second).String()
	}
	return ""
}

func (p *Printer) planTimeoutBudget() string {
	if p.planPreview == nil || p.planPreview.Summary.TimeoutSeconds <= 0 {
		return ""
	}
	return (time.Duration(p.planPreview.Summary.TimeoutSeconds) * time.Second).String()
}

func (p *Printer) phaseEstimateNote(name string) string {
	phase, ok := p.planPhaseByKey[NormalizeName(name)]
	if !ok {
		return ""
	}
	switch phase.EstimateSource {
	case "timeout_fallback":
		return "timeout fallback"
	case "global_history":
		return fmt.Sprintf("global %s confidence", phase.EstimateConfidence)
	case "blended_history":
		return fmt.Sprintf("blended %s confidence", phase.EstimateConfidence)
	case "scenario_history":
		if phase.EstimateSampleSize > 0 {
			return fmt.Sprintf("%s confidence from %d runs", phase.EstimateConfidence, phase.EstimateSampleSize)
		}
		return fmt.Sprintf("%s confidence", phase.EstimateConfidence)
	default:
		return ""
	}
}

func (p *Printer) estimateTotal(phasesData []execTypes.Phase) string {
	if len(phasesData) == 0 {
		return ""
	}
	var total time.Duration
	for _, phase := range phasesData {
		if d, ok := p.targetDurationByKey[NormalizeName(phase.Name)]; ok && d > 0 {
			total += d
			continue
		}
		if phase.DurationSeconds > 0 {
			total += time.Duration(phase.DurationSeconds * float64(time.Second))
		}
	}
	if total == 0 {
		return ""
	}
	return total.Truncate(time.Second).String()
}
