package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"time"

	"github.com/google/uuid"
	browser "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/retention"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/landing"
	"github.com/vrooli/vrooli/scenarios/device-control/verification/assets"
)

type checkReport struct {
	Plan        checkPlan               `json:"plan"`
	Items       []checkOutcome          `json:"items,omitempty"`
	Steps       []contracts.JourneyStep `json:"steps,omitempty"`
	Interaction *journeyMetrics         `json:"interaction,omitempty"`
	Lighthouse  *landing.Scores         `json:"lighthouse,omitempty"`
	Visual      *visualResult           `json:"visual,omitempty"`
}

type checkOutcome struct {
	Check  string `json:"check"`
	Mode   string `json:"mode"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

var axeRule = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,90}$`)

func validAxe(a *contracts.AxeObservation) bool {
	if a == nil || a.Version != assets.AxeVersion || a.Passes < 0 || a.Passes > 500 || len(a.Violations)+len(a.Incomplete) > 500 || a.Passes+len(a.Violations) == 0 {
		return false
	}
	for _, v := range a.Violations {
		if !axeRule.MatchString(v.ID) || v.Count < 1 || v.Count > 1e6 {
			return false
		}
	}
	for _, id := range a.Incomplete {
		if !axeRule.MatchString(id) {
			return false
		}
	}
	return true
}

// Project only attested counters for the requested checks. Unexpected fields,
// stale execution IDs, unreviewed node IDs and malformed values cannot become
// evidence or be reflected back as diagnostics.
func (p checkPlan) trusted(id uuid.UUID, def *browser.WorkflowDefinitionV2, obs *contracts.JourneyObservation) bool {
	if obs == nil || obs.ExecutionID != id.String() || len(obs.Steps) < 1 || len(obs.Steps) > 512 {
		return false
	}
	nodes := map[string]bool{}
	for _, node := range def.Nodes {
		nodes[node.Id] = true
	}
	capture := p.capture()
	seen := map[string]bool{}
	observed := map[string]bool{}
	for _, step := range obs.Steps {
		if !nodes[step.NodeID] || len(step.HTTP) > 32 {
			return false
		}
		observed[step.NodeID] = true
		if step.PendingRequests < 0 || step.PendingRequests > step.Requests || step.Retry && !capture.Network || len(step.FocusOrder) > 32 || len(step.FocusOrder) > step.FocusMoves {
			return false
		}
		for _, id := range step.FocusOrder {
			if id < 1 || id > 1e6 {
				return false
			}
		}
		for _, n := range []int{step.Requests, step.Failed, step.ExpectedOffline, step.ConsoleErrors, step.Exceptions, step.Warnings, step.FocusMoves, step.FocusReturns} {
			if n < 0 || n > 1e6 {
				return false
			}
		}
		for _, status := range step.HTTP {
			if status < 400 || status > 599 {
				return false
			}
		}
		if !capture.Console && step.ConsoleErrors+step.Exceptions+step.Warnings != 0 || !capture.Network && len(step.HTTP)+step.Failed+step.ExpectedOffline+step.Requests != 0 || !capture.Interactions && step.FocusMoves+step.FocusReturns != 0 {
			return false
		}
		if step.Axe != nil {
			if seen[step.NodeID] || !slices.Contains(capture.Checkpoints, step.NodeID) || !validAxe(step.Axe) {
				return false
			}
			seen[step.NodeID] = true
		}
	}
	if len(obs.Clicks) > 256 {
		return false
	}
	for _, c := range obs.Clicks {
		if !capture.Interactions || !observed[c.NodeID] {
			return false
		}
	}
	return true
}

// A check may have useful findings even if a later branch failed. A clean
// verdict always requires completion and positive evidence for that category.
func (r *checkReport) record(name, mode string, problem, manual bool, missing string) {
	if mode == "off" {
		return
	}
	item := checkOutcome{Check: name, Mode: mode, Status: "passed", Reason: missing}
	switch {
	case problem:
		item.Status = "findings"
	case missing != "":
		item.Status = "not_evaluated"
	case manual:
		item.Status = "review"
	}
	r.Items = append(r.Items, item)
}

func (r checkReport) status() string {
	status := "passed"
	for _, item := range r.Items {
		switch item.Status {
		case "findings", "not_evaluated":
			if item.Mode == "block" {
				return "blocked"
			}
			if status != "findings" {
				status = item.Status
			}
		case "review":
			status = "findings"
		}
	}
	if len(r.Items) == 0 {
		return "not_evaluated"
	}
	return status
}

func (s *service) assess(ctx context.Context, plan checkPlan, id uuid.UUID, def *browser.WorkflowDefinitionV2, obs *contracts.JourneyObservation, completed bool, expires int64) checkReport {
	r := checkReport{Plan: plan.retained()}
	missing := ""
	if !plan.trusted(id, def, obs) {
		missing = "no_receipt"
	} else {
		r.Steps = obs.Steps
		if plan.capture().Interactions {
			r.Interaction = analyzeJourney(obs)
		}
		if !completed || obs.Incomplete {
			missing = "partial"
		}
	}
	var violations, review, network, console bool
	audits, requests, pending := 0, 0, 0
	for _, step := range r.Steps {
		if step.Axe != nil {
			audits++
			violations = violations || len(step.Axe.Violations) > 0
			review = review || len(step.Axe.Incomplete) > 0
		}
		console = console || step.ConsoleErrors+step.Exceptions+step.Warnings > 0
		requests += step.Requests
		pending += step.PendingRequests
		network = network || step.Failed+len(step.HTTP) > 0
	}
	axeMissing := missing
	if audits != len(plan.Checkpoints) && axeMissing == "" {
		axeMissing = "checkpoint"
	}
	r.record("accessibility", plan.Accessibility, violations, review, axeMissing)
	r.record("console", plan.Console, console, false, missing)
	networkMissing := missing
	if networkMissing == "" && (requests == 0 || pending > 0) {
		networkMissing = "pending_requests"
	}
	r.record("network", plan.Network, network, false, networkMissing)
	effortMissing, predictionMissing := missing, missing
	var overEffort, overDifficulty bool
	if m := r.Interaction; m != nil {
		overEffort = m.Clicks > plan.MaxClicks || m.Distance > float64(plan.MaxDistance)
		overDifficulty = m.Peak != nil && m.Peak.Bits > plan.MaxDifficulty
	}
	if missing == "" {
		if r.Interaction == nil || r.Interaction.Clicks == 0 {
			effortMissing = "no_clicks"
		}
		if r.Interaction == nil || r.Interaction.Peak == nil {
			predictionMissing = "no_pair"
		}
	}
	r.record("effort", plan.Effort, overEffort, false, effortMissing)
	r.record("prediction", plan.Prediction, overDifficulty, false, predictionMissing)
	if plan.Lighthouse != "off" {
		var exceeded, warn bool
		if missing == "" {
			// The browser compiler may resolve URLs in its working copy. Use only
			// the reviewed, immutable first navigation in the authoring snapshot.
			target, ok := reviewedRoute(def)
			if !ok || obs.Steps[0].NodeID != def.Nodes[0].Id {
				missing = "route_unavailable"
			} else {
				r.Lighthouse, missing = s.measurePage(ctx, target, expires)
				if r.Lighthouse != nil {
					for _, limit := range r.Lighthouse.Limits {
						exceeded = exceeded || limit.Severity == "error"
						warn = warn || limit.Severity == "warn"
					}
				}
			}
		}
		r.record("lighthouse", plan.Lighthouse, exceeded, warn, missing)
	}
	return r
}

func (s *service) reviewChecks(owner string, approval approval, checks *checkPlan, def *browser.WorkflowDefinitionV2) *contracts.JourneyReview {
	if checks == nil {
		return nil
	}
	return &contracts.JourneyReview{Capture: checks.capture(), Complete: func(ctx context.Context, id uuid.UUID, obs *contracts.JourneyObservation, completed bool) error {
		if id.String() != approval.ID {
			return errors.New("mismatched browser execution")
		}
		defer retention.BeginEvidenceActivity("execution:" + approval.ID)()
		report := s.assess(ctx, *checks, id, def, obs, completed, approval.ExpiresAt)
		if visual := checks.Visual; visual != nil {
			missing := "partial"
			if completed && obs != nil && !obs.Incomplete && len(report.Steps) > 0 {
				report.Visual, missing = s.compareFrame(ctx, owner, approval, visual)
			}
			report.record("visual", visual.Mode, report.Visual != nil && report.Visual.Fraction > 0, false, missing)
		}
		raw, err := json.Marshal(report)
		if err != nil {
			return err
		}
		// Cancellation ends further browser work. Preserve already collected
		// evidence, even if the operator closed the page during the run.
		save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		result, err := s.db.ExecContext(save, `UPDATE workbench_browser_checks SET status=?,report=? WHERE owner=? AND execution_id=? AND status='pending'`, report.status(), string(raw), owner, approval.ID)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return errors.New("unconfirmed browser check result")
		}
		return nil
	}}
}

func (s *service) checksPermitGuest(ctx context.Context, owner, id string) bool {
	var status string
	err := s.db.QueryRowContext(ctx, "SELECT status FROM workbench_browser_checks WHERE owner=? AND execution_id=?", owner, id).Scan(&status)
	return err == nil && checksPermitContinuation(status)
}

func checksPermitContinuation(status string) bool {
	return status == "passed" || status == "findings" || status == "not_evaluated"
}
