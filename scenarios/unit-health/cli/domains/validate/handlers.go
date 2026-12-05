package validate

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	maturityreport "github.com/vrooli/maturity-go/report"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/unit-health/v1/validation"
	validationconnect "github.com/vrooli/vrooli/packages/proto/gen/go/unit-health/v1/validation/validation_v1connect"
)

type handlers struct {
	core   *cliapp.ScenarioApp
	client validationconnect.ValidationServiceClient
}

func newHandlers(core *cliapp.ScenarioApp) *handlers {
	return &handlers{core: core}
}

func (h *handlers) validateScenario(ctx cliapp.RunContext) error {
	scenario := ctx.Positional("scenario")
	client := h.client
	if client == nil {
		httpClient, baseURL := cliapp.NewConnectHTTPClientWithTimeout(h.core, 0)
		client = validationconnect.NewValidationServiceClient(httpClient, baseURL)
	}
	reviewedObservationCount := uint32(0)
	if value := firstFlag(ctx.FlagValues("reviewed-observation-count")); value != "" {
		parsed, err := strconv.ParseUint(value, 10, 32)
		if err != nil {
			return fmt.Errorf("reviewed-observation-count: %w", err)
		}
		reviewedObservationCount = uint32(parsed)
	}
	resp, err := client.ValidateScenario(context.Background(), connect.NewRequest(&validationv1.ValidateScenarioRequest{
		Scenario:         scenario,
		Path:             firstFlag(ctx.FlagValues("path")),
		Workspaces:       splitCSV(ctx.FlagValues("workspace")),
		IncludeExecution: ctx.BoolFlag("execution"),
		// An executed read must produce a fresh receipt. Plan-only reads may
		// reuse the stable discovery/cache view, but a cached execution would
		// make the evidence stage report historical state as current.
		UseCache:         !ctx.BoolFlag("execution"),
		FastTestOnly:     ctx.BoolFlag("fast-test-only"),
		ReviewedCohortId: firstFlag(ctx.FlagValues("reviewed-cohort")), ReviewedSourceIdentity: firstFlag(ctx.FlagValues("reviewed-source-identity")), ReviewedObservationCount: reviewedObservationCount,
	}))
	if err != nil {
		return cliapp.WrapAPIError(fmt.Sprintf("validate scenario %q", scenario), err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return fmt.Errorf("server returned no validation response")
	}
	msg := resp.Msg

	recommendedSkills := recommendedSkillsByFindingCode(msg.GetAssessment())
	results := findingLinesWithRecommendations(msg.GetFindings(), recommendedSkills)
	if len(results) == 0 {
		results = append(results, "No active test-maturity findings; this is not evidence of executed passing tests.")
	}
	results = append(results, suppressedFindingLinesWithRecommendations(msg.GetSuppressedFindings(), recommendedSkills)...)

	summary := []string{validationSummaryLine(msg)}
	if reason := strings.TrimSpace(msg.GetDegradedReason()); reason != "" {
		summary = append(summary, "Degraded: "+reason)
	}
	summary = append(summary, workspaceLines(msg.GetWorkspaces())...)
	summary = append(summary, evidenceStageLines(msg.GetEvidenceStages())...)
	summary = append(summary, planLines(msg.GetPlan())...)
	summary = append(summary, projectionLines(msg.GetProjectionChecks())...)
	summary = append(summary, executionLines(msg.GetCommandResults())...)
	summary = append(summary, coverageLines(msg.GetCoverage())...)
	summary = append(summary, diagnosticLines(msg.GetDiagnostics())...)
	summary = append(summary, qualityLines(msg.GetTestQuality())...)
	summary = append(summary, traceabilityLines(msg.GetTraceability())...)

	human := cliapp.ListReport{
		Summary:        summary,
		ResultsHeading: "Findings",
		Results:        results,
		RetrievalHints: msg.GetNextSteps(),
	}
	if maturity := maturityreport.BuildMaturityListReport(msg.GetAssessment()); maturity.Summary != nil {
		human.Summary = append(human.Summary, maturity.Summary...)
		human.RetrievalHints = append(human.RetrievalHints, maturity.RetrievalHints...)
	}
	if err := cliapp.RenderProtoList(ctx, msg, human); err != nil {
		return err
	}
	if msg.GetStatus() == "failed" || msg.GetCounts().GetErrors() > 0 {
		return fmt.Errorf("unit-health validation failed with %d error finding(s)", msg.GetCounts().GetErrors())
	}
	return nil
}

func (h *handlers) readTestBody(ctx cliapp.RunContext) error {
	client := h.client
	if client == nil {
		httpClient, baseURL := cliapp.NewConnectHTTPClient(h.core)
		client = validationconnect.NewValidationServiceClient(httpClient, baseURL)
	}
	maxBytes := uint32(0)
	if value := firstFlag(ctx.FlagValues("max-bytes")); value != "" {
		parsed, err := strconv.ParseUint(value, 10, 32)
		if err != nil {
			return fmt.Errorf("max-bytes: %w", err)
		}
		maxBytes = uint32(parsed)
	}
	resp, err := client.ReadTestBody(context.Background(), connect.NewRequest(&validationv1.ReadTestBodyRequest{
		Scenario: ctx.Positional("scenario"), Workspace: ctx.Positional("workspace"), File: ctx.Positional("file"), TestId: ctx.Positional("test-id"), MaxBytes: maxBytes,
	}))
	if err != nil {
		return cliapp.WrapAPIError("read test body", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return fmt.Errorf("server returned no test-body response")
	}
	msg := resp.Msg
	result := []string{fmt.Sprintf("%s bytes=%d redactions=%d refused=%t", msg.GetTestIdentity(), msg.GetBodyBytes(), msg.GetRedactions(), msg.GetRefused())}
	if msg.GetRefused() {
		result = append(result, "refusal_reason: "+msg.GetRefusalReason())
	} else {
		result = append(result, msg.GetBodyExcerpt())
	}
	return cliapp.RenderProtoList(ctx, msg, cliapp.ListReport{Summary: result, ResultsHeading: "Test body", Results: result})
}

// findingLines keeps the first line scan-friendly while preserving the
// policy/projection evidence operators need for remediation.
func validationSummaryLine(msg *validationv1.ValidateScenarioResponse) string {
	counts := "counts unknown (not supplied)"
	if c := msg.GetCounts(); c != nil {
		counts = fmt.Sprintf("%d error(s), %d warning(s), %d info(s) across %d workspace(s)", c.GetErrors(), c.GetWarnings(), c.GetInfos(), c.GetWorkspaces())
	}
	maturity := msg.GetMaturity().GetLabel()
	if maturity == "" {
		maturity = "unknown"
	}
	return fmt.Sprintf("%s (%s): %s; maturity %s", msg.GetScenario(), msg.GetStatus(), counts, maturity)
}

func findingLinesWithRecommendations(findings []*validationv1.ValidationFinding, recommendations map[string][]string) []string {
	results := make([]string, 0, len(findings))
	for _, f := range findings {
		results = append(results, fmt.Sprintf("[%s] %s %s: %s", f.GetSeverity(), f.GetCode(), f.GetFilePath(), f.GetMessage()))
		for _, line := range findingDetailLines(f) {
			results = append(results, "  "+line)
		}
		for _, skill := range recommendations[f.GetCode()] {
			results = append(results, fmt.Sprintf("  recommended skill: %s · read: prompt-manager skill read %s", skill, skill))
		}
	}
	return results
}

func recommendedSkillsByFindingCode(assessment *commonv1.MaturityAssessment) map[string][]string {
	result := make(map[string][]string)
	if assessment == nil {
		return result
	}
	sets := make(map[string]map[string]struct{})
	for _, finding := range assessment.GetFindings() {
		if finding == nil || finding.GetMaturity() == nil || strings.TrimSpace(finding.GetCode()) == "" {
			continue
		}
		code := finding.GetCode()
		if sets[code] == nil {
			sets[code] = make(map[string]struct{})
		}
		for _, skill := range finding.GetMaturity().GetRecommendedSkillIds() {
			if skill = strings.TrimSpace(skill); skill != "" {
				sets[code][skill] = struct{}{}
			}
		}
	}
	for code, skills := range sets {
		for skill := range skills {
			result[code] = append(result[code], skill)
		}
		sort.Strings(result[code])
	}
	return result
}

func suppressedFindingLinesWithRecommendations(findings []*validationv1.ValidationFinding, recommendations map[string][]string) []string {
	lines := []string{fmt.Sprintf("Suppressed findings: %d (excluded from active failures, not resolved).", len(findings))}
	for _, finding := range findings {
		lines = append(lines, findingLinesWithRecommendations([]*validationv1.ValidationFinding{finding}, recommendations)...)
		if len(finding.GetSuppressionReasons()) == 0 {
			lines = append(lines, "  exception details: unknown (not supplied by historical response)")
		}
		for _, reason := range finding.GetSuppressionReasons() {
			lines = append(lines, fmt.Sprintf("  exception: reason=%q owner=%q evidence=%q expires_at=%q revisit=%q", reason.GetReason(), reason.GetOwner(), reason.GetEvidence(), reason.GetExpiresAt(), reason.GetRevisit()))
		}
	}
	return lines
}

func findingDetailLines(f *validationv1.ValidationFinding) []string {
	if f == nil {
		return nil
	}
	details := []struct {
		label string
		value string
	}{
		{"evidence", f.GetEvidence()},
		{"expected", f.GetExpected()},
		{"observed", f.GetObserved()},
		{"why", f.GetWhyItMatters()},
		{"remediation", f.GetRemediation()},
		{"source", f.GetSourceCommand()},
	}
	lines := make([]string, 0, len(details))
	for _, detail := range details {
		value := strings.TrimSpace(detail.value)
		if value == "" {
			continue
		}
		lines = append(lines, detail.label+": "+value)
	}
	return lines
}

// workspaceLines renders the discovered testable workspaces, their canonical
// framework, and their readiness so operators see what would run and why.
func workspaceLines(workspaces []*validationv1.TestWorkspace) []string {
	if len(workspaces) == 0 {
		return nil
	}
	lines := []string{fmt.Sprintf("Workspaces (%d):", len(workspaces))}
	for _, w := range workspaces {
		line := fmt.Sprintf("  • %s [%s] %s — %s", w.GetId(), w.GetLanguage(), w.GetCanonicalFramework(), w.GetStatus())
		if reason := strings.TrimSpace(w.GetDegradedReason()); reason != "" {
			line += " (" + reason + ")"
		}
		lines = append(lines, line)
	}
	return lines
}

// planLines renders the dry-run execution plan: the bounded commands Unit
// Health would run for each workspace.
func planLines(plan *validationv1.ExecutionPlan) []string {
	if plan == nil {
		return nil
	}
	var lines []string
	if len(plan.GetCommands()) > 0 {
		lines = append(lines, fmt.Sprintf("Test plan (%d command(s)):", len(plan.GetCommands())))
		for _, c := range plan.GetCommands() {
			lines = append(lines, fmt.Sprintf("  • %s: %s (cwd=%s, timeout=%ds)",
				c.GetName(), c.GetCommand(), c.GetWorkingDirectory(), c.GetTimeoutSeconds()))
		}
	}
	if notes := strings.TrimSpace(plan.GetNotes()); notes != "" {
		lines = append(lines, "Plan notes: "+notes)
	}
	return lines
}

// projectionLines renders policy-vs-native unit-infrastructure checks so
// operators can see healthy projections as well as drift findings.
func projectionLines(checks []*validationv1.ProjectionCheck) []string {
	if len(checks) == 0 {
		return nil
	}
	lines := []string{fmt.Sprintf("Unit infrastructure projections (%d):", len(checks))}
	for _, c := range checks {
		line := fmt.Sprintf("  • [%s] %s %s", c.GetStatus(), c.GetWorkspaceId(), c.GetKey())
		if owner := strings.TrimSpace(c.GetOwner()); owner != "" {
			line += " (" + owner + ")"
		}
		lines = append(lines, line)
		if file := strings.TrimSpace(c.GetFilePath()); file != "" {
			lines = append(lines, "    file: "+file)
		}
		lines = append(lines, "    policy: "+orEmpty(c.GetPolicyValue()))
		lines = append(lines, "    native: "+orEmpty(c.GetNativeValue()))
		if remediation := strings.TrimSpace(c.GetRemediation()); remediation != "" {
			lines = append(lines, "    remediation: "+remediation)
		}
	}
	return lines
}

func orEmpty(value string) string {
	if strings.TrimSpace(value) == "" {
		return "<empty>"
	}
	return value
}

// executionLines renders the outcome of any executed test commands so failing,
// hanging, or unrunnable workspaces are visible in human output.
func executionLines(results []*validationv1.CommandResult) []string {
	if len(results) == 0 {
		return []string{"Execution: no command outcomes supplied; this is not evidence of passing tests."}
	}
	lines := []string{fmt.Sprintf("Execution (%d command(s)):", len(results))}
	for _, r := range results {
		line := fmt.Sprintf("  • %s: %s (exit=%d, %dms)", r.GetName(), r.GetStatus(), r.GetExitCode(), r.GetDurationMs())
		if class := strings.TrimSpace(r.GetFailureClass()); class != "" {
			line += " [" + class + "]"
		}
		lines = append(lines, line)
	}
	return lines
}

// coverageLines renders a per-surface coverage roll-up (covered/total units and
// percent) so operators see hardening depth without a per-file dump.
func coverageLines(targets []*validationv1.CoverageTarget) []string {
	if len(targets) == 0 {
		return nil
	}
	type agg struct {
		covered, total int64
		threshold      float64
	}
	order := []string{}
	bySurface := map[string]*agg{}
	for _, t := range targets {
		key := t.GetSurfaceId()
		if key == "" {
			key = t.GetLanguage()
		}
		a, ok := bySurface[key]
		if !ok {
			a = &agg{threshold: t.GetThreshold()}
			bySurface[key] = a
			order = append(order, key)
		}
		a.covered += t.GetCoveredLines()
		a.total += t.GetTotalLines()
	}
	lines := []string{fmt.Sprintf("Coverage (%d file target(s)):", len(targets))}
	for _, key := range order {
		a := bySurface[key]
		pct := 0.0
		if a.total > 0 {
			pct = float64(a.covered) / float64(a.total) * 100
		}
		line := fmt.Sprintf("  • %s: %.1f%% (%d/%d units)", key, pct, a.covered, a.total)
		if a.threshold > 0 {
			line += fmt.Sprintf(", threshold %.0f%%", a.threshold)
		}
		lines = append(lines, line)
	}
	return lines
}

// diagnosticLines renders flake/runtime/hang diagnostics so operators see the
// likely culprit behind a slow or hung suite.
func diagnosticLines(diagnostics []*validationv1.Diagnostic) []string {
	if len(diagnostics) == 0 {
		return nil
	}
	lines := []string{fmt.Sprintf("Diagnostics (%d):", len(diagnostics))}
	for _, d := range diagnostics {
		line := fmt.Sprintf("  • [%s] %s", d.GetKind(), d.GetMessage())
		if ws := strings.TrimSpace(d.GetWorkspaceId()); ws != "" {
			line += " (" + ws + ")"
		}
		lines = append(lines, line)
		if evidence := strings.TrimSpace(d.GetEvidence()); evidence != "" {
			lines = append(lines, "    "+evidence)
		}
		if r := d.GetReliability(); r != nil {
			state := r.GetState()
			switch state {
			case "unknown", "insufficient_samples", "comparable_observations", "suspected_instability":
			default:
				state = "unknown"
			}
			lines = append(lines, fmt.Sprintf("    reliability=%s scope=%s samples=%d passed=%d failed=%d excluded_infrastructure_or_unclassified=%d excluded_incompatible=%d cohort=%s", state, r.GetScope(), r.GetSampleCount(), r.GetPassed(), r.GetFailed(), r.GetExcludedInfrastructure(), r.GetExcludedIncompatible(), r.GetCohortDigest()))
			if r.Seed != nil {
				lines = append(lines, fmt.Sprintf("    seed=%q", r.GetSeed()))
			}
			if r.RetryOrdinal != nil {
				lines = append(lines, fmt.Sprintf("    retry_ordinal=%d", r.GetRetryOrdinal()))
			}
		}
	}
	return lines
}

func firstFlag(values []string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func splitCSV(values []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			part = strings.TrimSpace(part)
			if part == "" || seen[part] {
				continue
			}
			seen[part] = true
			out = append(out, part)
		}
	}
	return out
}
