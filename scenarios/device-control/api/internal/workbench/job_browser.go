package workbench

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"path"
	"strings"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/workflows"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	actions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	browser "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	workflowservice "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/workflow"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/recordings"
)

type projectSource interface {
	GetWorkflow(context.Context, uuid.UUID) (*basapi.WorkflowSummary, error)
}

var browserCheckRequired = problem{400, "unsupported_browser_check", "Choose one page followed by visible-element checks using #id or data-testid. Leave inputs, profiles, custom headers and retries out of scheduled checks."}

// Project edits invalidate a schedule. Studio revisions are immutable. Neither
// path may let a caller use the schedule as access to another user's project.
func (s *service) checkDefinition(ctx context.Context, owner string, spec jobSpec) (*browser.WorkflowDefinitionV2, error) {
	if s.browser == nil || s.monitorOwner == nil || !s.monitorOwner(owner) {
		return nil, privateBrowser
	}
	switch spec.Source {
	case "program":
		p, err := s.revision(ctx, owner, spec.AssetID, spec.Version)
		var def browser.WorkflowDefinitionV2
		if err != nil || p.Kind != "browser" || protojson.Unmarshal(p.Definition, &def) != nil {
			return nil, invalidAsset
		}
		return &def, nil
	case "project":
		id, err := uuid.Parse(spec.AssetID)
		if err != nil || s.projects == nil {
			return nil, invalidAsset
		}
		p, err := s.projects.GetWorkflow(ctx, id)
		if err != nil || p.GetId() != spec.AssetID || int(p.GetVersion()) != spec.Version || p.GetFlowDefinition() == nil {
			return nil, invalidAsset
		}
		return proto.CloneOf(p.FlowDefinition), nil
	default:
		return nil, invalidAsset
	}
}

// An automatic decision names a local scenario, never a raw port that may
// belong to another app tomorrow. Literal web URLs need a fresh human decision.
func (plan *jobPlan) browserRoute(def *browser.WorkflowDefinitionV2, automatic bool) error {
	nav := def.Nodes[0].GetAction().GetNavigate()
	if nav.GetDestinationType() == actions.NavigateDestinationType_NAVIGATE_DESTINATION_TYPE_SCENARIO {
		route, ok := reviewedRoute(def)
		if !ok || workflows.CheckLocalNavigation(def, nav.GetScenario()) != nil || !localRoute.MatchString(route.Path) ||
			recordings.NavigationEvent("http://localhost"+route.Path).Redacted {
			return unsupportedMonitor
		}
		plan.origin = route.Scenario
		workflows.BindInstanceNavigation(def, route.Scenario)
		if nav.GetScenario() != route.Scenario {
			return unsupportedMonitor
		}
		plan.routes = []string{route.Path}
		return nil
	}
	if automatic {
		return unsupportedMonitor
	}
	address := nav.GetUrl()
	u, err := url.Parse(address)
	safe := recordings.NavigationEvent(address)
	if err != nil || len(address) > 512 || safe.Redacted || safe.URL != address || strings.ContainsAny(address, "{}\\") ||
		nav.GetScenario() != "" || nav.GetScenarioPath() != "" || (nav.GetDestinationType() != 0 && nav.GetDestinationType() != actions.NavigateDestinationType_NAVIGATE_DESTINATION_TYPE_URL) ||
		(u.Path != "" && (!localRoute.MatchString(u.Path) || path.Clean(u.Path) != u.Path || u.RawPath != "")) {
		return browserCheckRequired
	}
	plan.origin = u.Scheme + "://" + u.Host
	plan.routes = []string{u.Path}
	return nil
}

func (s *service) scheduledBrowser(ctx context.Context, owner string, spec jobSpec) (jobPlan, error) {
	def, err := s.checkDefinition(ctx, owner, spec)
	if err != nil {
		return jobPlan{}, err
	}
	selectors, err := visibilitySteps(def)
	if err != nil || len(def.Nodes) > spec.Steps {
		return jobPlan{}, browserCheckRequired
	}
	for _, selector := range selectors {
		// Studio ad-hoc execution has no implicit project filesystem context.
		if strings.HasPrefix(selector, "@selector/") {
			return jobPlan{}, browserCheckRequired
		}
	}
	plan := jobPlan{descriptions: selectors}
	if err := plan.browserRoute(def, spec.Approval == monitorMode); err != nil {
		return jobPlan{}, err
	}
	encoded, err := (proto.MarshalOptions{Deterministic: true}).Marshal(def)
	if err != nil {
		return jobPlan{}, invalidAsset
	}
	sum := sha256.Sum256(encoded)
	plan.digest = hex.EncodeToString(sum[:])
	if spec.Digest != "" && spec.Digest != plan.digest {
		return jobPlan{}, invalidAsset
	}
	reviewed := s.browser.ValidateDefinition(ctx, proto.CloneOf(def))
	if !reviewed.GetValid() || len(reviewed.GetErrors()) != 0 {
		return jobPlan{}, browserCheckRequired
	}
	// Keep only step outcomes and assertion proof. No profile, user storage,
	// screenshots, network events, extracted content or slow replay checkpoints.
	artifacts, err := (browserOptions{Profile: "custom"}).artifacts()
	if err != nil {
		return jobPlan{}, err
	}
	plan.browser = &browserPlan{request: &basexecution.ExecuteAdhocRequest{
		FlowDefinition: def, Metadata: &basexecution.ExecutionMetadata{Name: spec.Name},
		Parameters: &basexecution.ExecutionParameters{ArtifactConfig: artifacts},
	}, options: workflowservice.ExecuteOptions{EphemeralInputs: true}}
	return plan, nil
}

func (s *service) dispatchBrowserCheck(ctx context.Context, owner string, run jobRun, plan jobPlan) (string, jobResult) {
	id, err := uuid.Parse(run.ID)
	scheduleID, scheduleErr := uuid.Parse(run.JobID)
	if err != nil || scheduleErr != nil || scheduleID == uuid.Nil || id == uuid.Nil || plan.browser == nil {
		return "skipped", jobResult{Reason: "source_changed"}
	}
	result := jobResult{Target: plan.target(), Routes: plan.routes}
	lease, release, err := s.browser.ReserveAdhocExecution(ctx, id)
	if err != nil {
		result.Reason = "browser_unavailable"
		if errors.Is(err, workflowservice.ErrWorkflowExecutionCapacity) {
			result.Reason = "busy"
		}
		return "skipped", result
	}
	defer release()
	if lease.Err() != nil || (run.Spec.Approval == monitorMode && !s.monitorCurrent(lease, owner, run, plan)) {
		result.Reason = "approval_ended"
		return "skipped", result
	}
	plan.browser.options.ScheduleID = scheduleID
	err = s.admitBrowser(lease, owner, approval{ID: run.ID}, id, plan.browser, &browserOptions{})
	if err != nil {
		result.Reason = "browser_unconfirmed"
		return "unconfirmed", result
	}
	result.ExecutionID = run.ID
	state := s.browserEvidence(lease, owner, id, plan.browser.request.FlowDefinition, false)
	switch state {
	case "passed":
		result.Verified = true
		return "passed", result
	case "browser_failed", "browser_incomplete":
		result.Reason = state
		return "failed", result
	default:
		result.Reason = state
		return "unconfirmed", result
	}
}
