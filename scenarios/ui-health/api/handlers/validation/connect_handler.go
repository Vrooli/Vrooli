// Package validation hosts the shared ScenarioValidationService handler for
// ui-health. The handler delegates to the manifestvalidation service and
// returns the common scenario-validation response shape.
package validation

import (
	"context"
	"fmt"
	"log"
	"strings"

	"connectrpc.com/connect"

	"ui-health/internal/codefacts"
	"ui-health/internal/presentation"
	"ui-health/internal/services/manifestvalidation"
	"ui-health/internal/uiruntime"

	"github.com/vrooli/api-core/metrics"
	"github.com/vrooli/maturity-go/assessment"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	scenariovalidationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
)

// Deps wires the seams the Connect validation handler needs.
type Deps struct {
	Logger       *log.Logger
	Validator    Validator
	MaturitySpec *assessment.Spec
	// Fixer drives the deterministic auto-fix RPCs (PreviewFix/ApplyFix) and
	// supplies the per-finding AutofixAvailable signal. nil disables fixing
	// (PreviewFix/ApplyFix return Unimplemented; findings report no autofix).
	Fixer FixProvider
	// RepoRoot is the repository root used to resolve a scenario's directory for
	// fix operations and the runtime AutofixAvailable check.
	RepoRoot string
	// CodeFacts answers "does this scenario have a UI surface, and what
	// framework" via the Code Facts authority (degrading to a filesystem probe).
	// nil is safe — the handler falls back to a default client.
	CodeFacts codefacts.Describer
	// Freshness backs the static UI-bundle freshness group (the canonical
	// content-hash engine via the typed vrooli CLI). nil is safe — the handler
	// falls back to a default client.
	Freshness freshnessClient
	// Runtime runs the browser runtime/render group when execution is
	// requested (include_execution=true) and the scenario has a UI. nil disables
	// the runtime group (static checks only).
	Runtime uiruntime.Checker
	// Environment is the host CaptureEnvironment captured once at module init
	// (os/arch/cpu/mem/present-GPUs). nil is safe — the metrics collector
	// backfills os/arch/num_cpu from the stdlib.
	Environment *commonv1.CaptureEnvironment
}

// Validator is the slice of manifestvalidation.Service the handler exercises.
type Validator interface {
	ValidateScenario(ctx context.Context, scenario string) (manifestvalidation.Report, error)
}

type connectHandler struct {
	deps Deps
}

func NewConnectHandler(d Deps) *connectHandler {
	if d.Logger == nil {
		d.Logger = log.Default()
	}
	return &connectHandler{deps: d}
}

type validationReportGroup struct {
	name string
	run  func() []manifestvalidation.Finding
}

func (h *connectHandler) reportGroups(ctx context.Context, scenario, root string, staticOnly bool) []validationReportGroup {
	return []validationReportGroup{
		{name: "static-presentation", run: func() []manifestvalidation.Finding {
			var findings []manifestvalidation.Finding
			if root == "" {
				return nil
			}
			for _, f := range presentation.ScanScenario(scenario, root).Findings {
				findings = append(findings, manifestvalidation.Finding{Code: f.RuleID, Location: f.FilePath, Severity: manifestvalidation.Severity(f.Severity), Message: f.Title + " — " + f.Description, Suggestion: f.RecommendedRemediation})
			}
			return findings
		}},
		{
			name: "static-interop",
			run: func() []manifestvalidation.Finding {
				return runInteropFindings(root, scenario)
			},
		},
		{
			name: "static-freshness",
			run: func() []manifestvalidation.Finding {
				// Static freshness group: the canonical content-hash engine flags
				// a stale UI bundle as a gating ERROR (restart remediation). It
				// runs during static-only validation because it needs no Device Control.
				return h.freshnessFindings(ctx, scenario, root)
			},
		},
		{
			name: "runtime-render",
			run: func() []manifestvalidation.Finding {
				// Runtime/render group runs only when execution was requested and
				// the scenario has a UI. Infra absence degrades to skipped findings.
				return h.runtimeFindings(ctx, scenario, root, staticOnly)
			},
		},
	}
}

func (h *connectHandler) composeReport(ctx context.Context, collector *metrics.Collector, scenario, root string, staticOnly bool) []manifestvalidation.Finding {
	var findings []manifestvalidation.Finding
	for _, group := range h.reportGroups(ctx, scenario, root, staticOnly) {
		stage := collector.Stage(group.name)
		groupFindings := group.run()
		stage.Gauge("findings", float64(len(groupFindings))).End()
		findings = append(findings, groupFindings...)
	}
	return findings
}

func (h *connectHandler) ValidateScenario(ctx context.Context, req *connect.Request[scenariovalidationv1.ValidateScenarioRequest]) (*connect.Response[scenariovalidationv1.ValidateScenarioResponse], error) {
	if h.deps.Validator == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, fmt.Errorf("validation.ValidateScenario: validator not wired"))
	}
	if endpoint := strings.TrimSpace(req.Header().Get("X-Vrooli-Experience-Test-BAS-Unavailable")); endpoint != "" {
		if req.Msg.GetPhase() != "experience" || !req.Msg.GetIncludeExecution() {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("test-only Device Control override is restricted to executed experience validation"))
		}
		var err error
		ctx, err = uiruntime.WithTestBrowserUnavailableEndpoint(ctx, endpoint)
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
	}
	// When the caller resolved an explicit scenario path (e.g. Test Genie running
	// deep template validation against a temp scenario outside the repo
	// scenarios/ tree), thread it so the validator reads from that directory.
	validateCtx := manifestvalidation.WithScenarioPath(ctx, req.Msg.GetPath())
	collector := metrics.Start(metrics.WithEnvironment(h.deps.Environment))
	report, err := h.deps.Validator.ValidateScenario(manifestvalidation.WithMetrics(validateCtx, collector), req.Msg.GetScenario())
	if err != nil {
		collector.Stop()
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	// Compose the static UI-interop check group into the same report (ui-health
	// is the single authority for these rules), then enrich every finding with
	// its fix classification and the live AutofixAvailable signal before the
	// assessment is built, so the maturity finding and the conformance rollup
	// carry an honest autofix flag.
	root := h.resolveScenarioRoot(req.Msg.GetScenario(), req.Msg.GetPath())
	report.Findings = append(report.Findings, h.composeReport(ctx, collector, req.Msg.GetScenario(), root, !req.Msg.GetIncludeExecution())...)
	enrichAutofix(&report, h.deps.Fixer, root)
	maturityAssessment, err := buildMaturityAssessment(report, h.deps.MaturitySpec)
	if err != nil {
		collector.Stop()
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("build maturity assessment: %w", err))
	}
	execMetrics := collector.Stop()
	resp, err := assessment.BuildValidationResponse(report.Scenario, maturityAssessment, nil, execMetrics, assessment.WithValidationStatus(h.sharedStatus(report.Findings)))
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("build shared validation response: %w", err))
	}
	return connect.NewResponse(resp), nil
}

// sharedStatus reports provider truth independently from Test Genie's gate
// policy. Runtime infrastructure/incomplete evidence is degraded rather than a
// source failure, but it must never be rendered as a clean validation pass.
func (h *connectHandler) sharedStatus(findings []manifestvalidation.Finding) scenariovalidationv1.ValidationStatus {
	notEvaluated := false
	hasFailure := false
	for _, finding := range findings {
		if finding.Severity == manifestvalidation.SeverityError {
			hasFailure = true
		}
		if assessment.IncompleteExperienceEvidence(finding.Code) {
			notEvaluated = true
		}
	}
	status := assessment.ObservedValidationStatus(hasFailure, notEvaluated)
	if status != scenariovalidationv1.ValidationStatus_VALIDATION_STATUS_UNSPECIFIED {
		return status
	}
	return scenariovalidationv1.ValidationStatus_VALIDATION_STATUS_PASSED
}

func buildMaturityAssessment(rep manifestvalidation.Report, spec *assessment.Spec) (*commonv1.MaturityAssessment, error) {
	if spec == nil {
		return nil, nil
	}
	findings := make([]assessment.Finding, 0, len(rep.Findings))
	for _, f := range rep.Findings {
		findings = append(findings, assessment.Finding{
			Code:             f.Code,
			Severity:         manifestvalidation.SeverityToken(f.Severity),
			Message:          f.Message,
			Location:         f.Location,
			Remediation:      f.Suggestion,
			Phase:            spec.Phase,
			FixClass:         f.FixClass,
			AutofixAvailable: f.AutofixAvailable,
			Evidence:         f.Evidence,
		})
	}
	return assessment.BuildProtoAssessment(assessment.BuildInput{
		Scenario: rep.Scenario,
		Spec:     *spec,
		Findings: findings,
	})
}
