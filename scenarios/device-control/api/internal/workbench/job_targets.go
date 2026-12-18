package workbench

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/vrooli/api-core/workflows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/execution"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
)

// Native execution already owns device identity, leases, deadlines, evidence
// and independent agent assertions. Do not turn a timer into an agent grant.
type scheduledDevice interface {
	DeviceRunner
	NativeSurface(ctx context.Context, id, owner string) (control.NativeSurface, error)
	StartAgentWithPlanningMode(context.Context, string, string, string, bool, bool, flows.AgentPolicy, bool, control.AgentOutcomeAssertions, control.AgentPlanningMode) (control.AgentRun, error)
}

type jobPlan struct {
	browser                *browserPlan
	origin                 string
	device                 scheduledDevice
	flow                   execution.Flow
	descriptions           []string
	scenario, root, digest string
	paths                  []string
	routes                 []string
	caseDigests            []string
}

func (s *service) suitePlan(ctx context.Context, owner string, spec jobSpec) (jobPlan, error) {
	item, err := readSuite(s.db.QueryRowContext(ctx, "SELECT "+suiteCols+" FROM workbench_suites WHERE owner=? AND id=?", owner, spec.AssetID))
	if err != nil {
		return jobPlan{}, err
	}
	if item.Version != spec.Version || len(item.Cases) > spec.Steps || !scenarioArg.MatchString(item.Scenario) || s.catalog.root == "" {
		return jobPlan{}, invalidAsset
	}
	sources, catalog, err := s.catalog.scenario(item.Scenario)
	if err != nil {
		return jobPlan{}, unavailable
	}
	snap := &catalogSnapshot{sources: make(map[string]indexedSource, len(sources))}
	for _, src := range sources {
		snap.sources[src.item.ID] = src
	}
	paths, err := item.paths(snap)
	if err != nil {
		return jobPlan{}, invalidAsset
	}
	for _, id := range item.Cases {
		if !snap.sources[id].item.Eligible {
			return jobPlan{}, invalidAsset
		}
	}
	digest, err := workflows.ObserverSelectionDigest(catalog, paths)
	if err != nil || (spec.Digest != "" && digest != spec.Digest) {
		return jobPlan{}, invalidAsset
	}
	plan := jobPlan{scenario: item.Scenario, root: filepath.Join(s.catalog.root, item.Scenario), paths: paths, digest: digest}
	if spec.Approval == monitorMode || spec.Priority != "" {
		for _, path := range paths {
			route, err := monitorRoute(plan.root, plan.scenario, catalog, path)
			if err != nil {
				return jobPlan{}, err
			}
			plan.routes = append(plan.routes, route)
		}
	}
	if spec.Priority != "" {
		if _, err := priorityInput(spec.Priority, plan.routes); err != nil {
			return jobPlan{}, problem{400, "unsupported_priority", "Choose 2–8 local visibility checks with distinct page paths. Use only letters, hyphens, slashes and underscores."}
		}
		for _, candidate := range paths {
			digest, err := workflows.ObserverSelectionDigest(catalog, []string{candidate})
			if err != nil {
				return jobPlan{}, invalidAsset
			}
			plan.caseDigests = append(plan.caseDigests, digest)
		}
	}
	return plan, nil
}

func (s *service) observerPlan(ctx context.Context, owner string, spec jobSpec) (jobPlan, error) {
	switch spec.Kind {
	case "suite":
		return s.suitePlan(ctx, owner, spec)
	case "browser":
		return s.scheduledBrowser(ctx, owner, spec)
	default:
		return jobPlan{}, invalidAsset
	}
}

func (s *service) pinAsset(ctx context.Context, owner string, spec *jobSpec) error {
	if spec.observer() {
		plan, err := s.observerPlan(ctx, owner, *spec)
		if err == nil {
			spec.Digest = plan.digest
		}
		return err
	}
	_, err := s.devicePlan(ctx, owner, *spec)
	return err
}

func (s *service) verifyAsset(ctx context.Context, owner string, spec jobSpec) error {
	if err := spec.check(s.now()); err != nil {
		return err
	}
	if spec.observer() && spec.Digest == "" {
		return invalidAsset
	}
	return s.pinAsset(ctx, owner, &spec)
}

// A scheduled program is a pinned, bounded subset of the same native flow
// used by Test program. No typed text, coordinates, app mutations, hidden
// retries, agent-provided arguments or saved sessions are carried over.
func (s *service) devicePlan(ctx context.Context, owner string, spec jobSpec) (jobPlan, error) {
	ms := int64(spec.Seconds) * 1000
	flow := execution.Flow{Name: spec.Name, RedactSensitiveContent: true, MaxDurationMS: ms}
	switch spec.Kind {
	case "device":
		saved, err := s.revision(ctx, owner, spec.AssetID, spec.Version)
		if err != nil {
			return jobPlan{}, err
		}
		if saved.Kind != "device" || decodeRaw(saved.Definition, &flow) != nil || len(flow.Steps) == 0 || len(flow.Steps) > spec.Steps ||
			flow.Transport != "" || flow.AuthProfileID != "" || flow.SuppressActuation || flow.AllowUnredactedCapture || !flow.RedactSensitiveContent ||
			flow.ApplicationID != "" || flow.ApplicationRevision != "" || flow.RetryBudget != 0 {
			return jobPlan{}, invalidAsset
		}
		if flow.MaxDurationMS <= 0 || flow.MaxDurationMS > ms {
			flow.MaxDurationMS = ms
		}
	case "action":
		step := execution.Step{ID: "action", Kind: "observe", TimeoutMS: ms}
		if spec.Action != "screenshot" {
			step.Kind = "key"
			step.Target = "KEYCODE_" + strings.ToUpper(spec.Action)
		}
		flow.Steps = []execution.Step{step}
	case "goal":
		return jobPlan{descriptions: []string{spec.Goal, spec.Expected}}, nil
	default:
		return jobPlan{}, invalidAsset
	}
	descriptions := make([]string, 0, len(flow.Steps))
	for _, step := range flow.Steps {
		if step.RetryBudget != 0 || step.IdempotencyKey != "" || len(step.Preconditions)+len(step.Postconditions) > 0 ||
			len(step.Arguments) > 0 && step.Kind != "wait" {
			return jobPlan{}, invalidAsset
		}
		switch step.Kind {
		case "key":
			if step.Target != "KEYCODE_HOME" && step.Target != "KEYCODE_BACK" {
				return jobPlan{}, invalidAsset
			}
			descriptions = append(descriptions, strings.ToLower(strings.TrimPrefix(step.Target, "KEYCODE_")))
		case "observe":
			if step.Target != "" {
				return jobPlan{}, invalidAsset
			}
			descriptions = append(descriptions, "screenshot")
		case "assert-foreground":
			if !androidPackage.MatchString(step.Target) {
				return jobPlan{}, invalidAsset
			}
			descriptions = append(descriptions, step.Target)
		case "wait":
			delay, ok := step.Arguments["settle_ms"].(float64)
			if !ok || step.Target != "" || len(step.Arguments) != 1 || delay <= 0 || delay > float64(flow.MaxDurationMS) {
				return jobPlan{}, invalidAsset
			}
			descriptions = append(descriptions, "wait")
		default:
			return jobPlan{}, invalidAsset
		}
	}
	return jobPlan{flow: flow, descriptions: descriptions}, nil
}

func (s *service) prepareScheduled(ctx context.Context, owner string, spec jobSpec) (jobPlan, string) {
	if err := spec.check(s.now()); err != nil {
		return jobPlan{}, "source_changed"
	}
	if spec.observer() {
		if spec.Kind == "suite" && !s.validation.available(ctx) {
			return jobPlan{}, "workflow_health"
		}
		plan, err := s.observerPlan(ctx, owner, spec)
		if err != nil || spec.Digest == "" {
			return jobPlan{}, "source_changed"
		}
		return plan, ""
	}
	plan, err := s.devicePlan(ctx, owner, spec)
	if err != nil {
		return jobPlan{}, "source_changed"
	}
	runner, ok := s.device(owner, spec.DeviceID)
	if !ok {
		return jobPlan{}, "offline"
	}
	device, ok := runner.(scheduledDevice)
	if !ok {
		return jobPlan{}, "unsupported"
	}
	live, err := device.NativeSurface(ctx, spec.DeviceID, owner)
	if err != nil || live.ID != spec.DeviceID || live.Availability != "ready" {
		return jobPlan{}, "offline"
	}
	if live.Driver != "idle" {
		return jobPlan{}, "busy"
	}
	if spec.Kind == "goal" {
		if !live.Android || !live.CanControl {
			return jobPlan{}, "unsupported"
		}
	} else {
		for _, step := range plan.flow.Steps {
			if (step.Kind == "key" && (!live.CanControl || !live.Android)) || (step.Kind == "observe" && !live.CanObserve) {
				return jobPlan{}, "unsupported"
			}
		}
		report := device.Validate(ctx, plan.flow, spec.DeviceID)
		if !report.Runnable || len(report.Gaps) != 0 {
			return jobPlan{}, "unsupported"
		}
	}
	plan.device = device
	return plan, ""
}

func (s *service) dispatchScheduled(ctx context.Context, owner string, run jobRun, opts dispatchOptions) (string, jobResult) {
	plan, reason := s.prepareScheduled(ctx, owner, run.Spec)
	if reason != "" {
		return "skipped", jobResult{Reason: reason}
	}
	if ctx.Err() != nil {
		return "skipped", jobResult{Reason: "timeout"}
	}
	actor := "workbench:" + owner
	spec := run.Spec
	switch spec.Kind {
	case "browser":
		return s.dispatchBrowserCheck(ctx, owner, run, plan)
	case "suite":
		if spec.Approval == monitorMode && !s.monitorCurrent(ctx, owner, run, plan) {
			return "skipped", jobResult{Reason: "approval_ended", Cases: plan.paths}
		}
		if spec.Priority != "" && !opts.allCases {
			if opts.planner == nil {
				return "skipped", jobResult{Reason: "planner_human"}
			}
			return s.priorityRun(ctx, owner, run, plan, opts.planner)
		}
		return s.validation.run(ctx, plan, run.ID)
	case "goal":
		policy, err := flows.AgentPolicyWithRunBounds(spec.Steps, spec.Seconds*1000)
		if err != nil || !opts.skillAvailable {
			return "skipped", jobResult{Reason: "unsupported"}
		}
		policy.AllowExternalEffects, policy.AllowCredentialOperations, policy.AllowPermissionChanges = false, false, false
		policy.AllowDestructiveActions, policy.AllowIrreversibleActions = false, false
		policy.ObservationPreference = flows.ObservationSemanticOnly
		// Direct mode never calls an inference provider. Approval of this exact
		// local goal is not confirmation of a higher-risk agent operation.
		agent, err := plan.device.StartAgentWithPlanningMode(ctx, spec.Goal, spec.DeviceID, actor, opts.skillAvailable, false, policy, false,
			control.AgentOutcomeAssertions{ForegroundPackage: spec.Expected}, control.AgentPlanningDirect)
		result := jobResult{ExecutionID: agent.ID, Attempts: agent.ActionAttempts}
		if ctx.Err() != nil {
			result.Reason = "timeout"
			return "unconfirmed", result
		}
		if err != nil || agent.ID == "" || agent.Goal != spec.Goal || agent.Actor != actor || agent.PlanningMode != control.AgentPlanningDirect ||
			agent.Result.RunID == "" || agent.Result.Incomplete || agent.State != "completed" || agent.Result.Disposition != "passed" || !agent.GoalVerified ||
			agent.ExpectedForegroundPackage != spec.Expected || agent.DeviceID != spec.DeviceID || agent.DryRun || agent.ActionAttempts > spec.Steps ||
			agent.PlannerCalls != 0 || len(agent.InferenceCalls) > 0 {
			result.Reason = "goal_unverified"
			return "failed", result
		}
		result.Verified = true
		return "passed", result
	default:
		outcome, err := plan.device.RunWithLeaseConfirmed(ctx, plan.flow, spec.DeviceID, actor, "", true)
		if outcome.Binding.DeviceID != "" && outcome.Binding.DeviceID != spec.DeviceID ||
			outcome.Disposition == "passed" && outcome.Binding.DeviceID == "" {
			return "unconfirmed", jobResult{Reason: "wrong_device"}
		}
		summary, status := summarize(plan.flow.Steps, outcome, err)
		result := jobResult{ExecutionID: outcome.RunID, Summary: &summary}
		if ctx.Err() != nil {
			result.Reason = "timeout"
			return "unconfirmed", result
		}
		if status == "not_evaluated" || status == "cancelled" || outcome.Incomplete {
			return "unconfirmed", jobResult{Reason: "interrupted", ExecutionID: outcome.RunID}
		}
		if status == "passed" && !captureProof(summary) {
			return "failed", jobResult{Reason: "capture_unverified", ExecutionID: outcome.RunID}
		}
		if status != "passed" {
			result.Reason = "dispatch"
			return "failed", result
		}
		return "passed", result
	}
}

// A checked-off capture needs its own verified redacted image. An unrelated
// artifact or a successful transport acknowledgement does not prove a capture.
func captureProof(summary runSummary) bool {
	for _, step := range summary.Steps {
		if step.Kind != "observe" {
			continue
		}
		found := false
		for _, id := range step.EvidenceIDs {
			for _, entry := range summary.Evidence {
				if id != "" && entry.ID == id && entry.Redacted && entry.Kind == "image" {
					found = true
				}
			}
		}
		if !found {
			return false
		}
	}
	return true
}
