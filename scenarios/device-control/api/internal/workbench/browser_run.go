package workbench

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/workflows"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	basexecution "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/execution"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	browser "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	common "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/retention"
	workflowservice "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/workflow"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/execution"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// BrowserRunner exposes the same admission, validator and durable execution
// owner as a local Studio test. It has no API for choosing a personal tab,
// session profile, project, agent grant or system credential.
type BrowserRunner interface {
	workflowservice.ExecutionReserver
	PrivateStudio(*http.Request) bool
	ValidateDefinition(context.Context, *browser.WorkflowDefinitionV2) *basapi.WorkflowValidationResult
	ExecuteAdhocWorkflowAPIWithOptions(context.Context, *basexecution.ExecuteAdhocRequest, *workflowservice.ExecuteOptions) (*basexecution.ExecuteAdhocResponse, error)
	GetExecution(context.Context, uuid.UUID) (*database.ExecutionIndex, error)
	WaitForExecution(context.Context, uuid.UUID) (*database.ExecutionIndex, error)
	GetExecutionTimelineProto(context.Context, uuid.UUID) (*timeline.ExecutionTimeline, error)
	StopExecution(context.Context, uuid.UUID) error
}

type browserOptions struct {
	Validation  *checkPlan          `json:"validation,omitempty"`
	Environment *browserEnvironment `json:"environment,omitempty"`
	Profile     string              `json:"profile"`
	Screenshots bool                `json:"collectScreenshots,omitempty"`
	Console     bool                `json:"collectConsoleLogs,omitempty"`
	Network     bool                `json:"collectNetworkEvents,omitempty"`
	Extracted   bool                `json:"collectExtractedData,omitempty"`
	After       *guestCheck         `json:"after,omitempty"`
}

func (o browserOptions) artifacts() (*basexecution.ArtifactCollectionConfig, error) {
	config := &basexecution.ArtifactCollectionConfig{Profile: proto.String(o.Profile)}
	switch o.Profile {
	case "none":
		if o.After != nil {
			return nil, invalid("Keep browser step evidence to verify completion before Android starts.")
		}
	case "standard", "validation", "minimal":
	case "custom":
		config.CollectScreenshots = &o.Screenshots
		config.CollectConsoleLogs = &o.Console
		config.CollectNetworkEvents = &o.Network
		config.CollectExtractedData = &o.Extracted
		config.CollectAssertions = proto.Bool(true)
		config.CollectDomSnapshots = proto.Bool(false)
		config.CollectCursorTrails = proto.Bool(false)
		config.CollectTelemetry = proto.Bool(false)
		return config, nil
	default:
		return nil, invalid("Choose a browser evidence profile.")
	}
	if o.Screenshots || o.Console || o.Network || o.Extracted {
		return nil, invalid("Use custom evidence for individual collection settings.")
	}
	return config, nil
}

type browserPlan struct {
	request *basexecution.ExecuteAdhocRequest
	options workflowservice.ExecuteOptions
	report  execution.GapReport
	guest   *guestPlan
}

var inputNames = regexp.MustCompile(`\{\{([a-zA-Z][a-zA-Z0-9_]{0,63})\}\}`)
var privateBrowser = problem{403, "private_browser", "Only the local operator can run a browser program from this draft."}

func (s *service) browserPlan(r *http.Request, owner, id string, req launch) (*browserPlan, error) {
	ctx := r.Context()
	if s.browser == nil || coredb.IsTestMode(ctx) || !s.browser.PrivateStudio(r) {
		return nil, privateBrowser
	}
	if req.DeviceID != "" || req.Version <= 0 {
		return nil, invalid("Choose a saved browser revision.")
	}
	config, err := req.Browser.artifacts()
	if err != nil {
		return nil, err
	}
	p, err := s.revision(ctx, owner, id, req.Version)
	if err != nil {
		return nil, err
	}
	var def browser.WorkflowDefinitionV2
	if p.Kind != "browser" || protojson.Unmarshal(p.Definition, &def) != nil || len(def.Nodes) == 0 {
		return nil, invalid("Choose a browser program with at least one step.")
	}
	if err := workflows.CheckGraph(&def); err != nil {
		return nil, invalid(err.Error())
	}
	profile := def.GetSettings().GetBrowserProfile()
	if profile.GetProxy() != nil || len(profile.GetExtraHeaders()) > 0 {
		return nil, invalid("Remove custom proxies and headers before testing this isolated draft.")
	}
	for _, node := range def.Nodes {
		if node.GetAction().GetInput().GetIsSensitive() {
			return nil, invalid("Use a human-controlled session for sensitive inputs.")
		}
	}
	if err := req.Browser.Validation.validate(&def); err != nil {
		return nil, err
	}
	if checks := req.Browser.Validation; checks != nil && checks.Visual != nil {
		if err := s.validateVisual(ctx, owner, id, req.Version, &def, req.Browser); err != nil {
			return nil, err
		}
	}
	environment, err := req.Browser.Environment.apply(&def)
	if err != nil {
		return nil, err
	}
	params := &basexecution.ExecutionParameters{ArtifactConfig: config, BrowserProfile: environment, InitialStore: map[string]*common.JsonValue{}}
	for _, match := range inputNames.FindAllSubmatch(p.Definition, -1) {
		key := string(match[1])
		value := req.Inputs[key]
		if value == "" || len(value) > 4096 {
			return nil, invalid("Fill in every requested browser input using test data.")
		}
		params.InitialStore[key] = &common.JsonValue{Kind: &common.JsonValue_StringValue{StringValue: value}}
	}
	if len(params.InitialStore) != len(req.Inputs) {
		return nil, invalid("Only supply the requested program inputs.")
	}
	reviewed := s.browser.ValidateDefinition(ctx, &def)
	report := execution.GapReport{Runnable: reviewed.GetValid() && len(reviewed.GetErrors()) == 0}
	for _, issue := range reviewed.GetErrors() {
		message := issue.GetMessage()
		if issue.GetNodeId() != "" {
			message = issue.GetNodeId() + " · " + message
		}
		if issue.GetHint() != "" {
			message += " · " + issue.GetHint()
		}
		report.Gaps = append(report.Gaps, strings.TrimSpace(message))
	}
	// Studio already supplies localized step names when optional labels
	// are absent. Preserve every other distinct warning for review.
	seenWarnings := map[string]bool{}
	for _, issue := range reviewed.GetWarnings() {
		if issue.GetCode() == "WF_NODE_LABEL_MISSING" || seenWarnings[issue.GetMessage()] {
			continue
		}
		seenWarnings[issue.GetMessage()] = true
		report.Warnings = append(report.Warnings, issue.GetMessage())
	}
	if !report.Runnable && len(report.Gaps) == 0 {
		report.Gaps = []string{"The browser owner could not validate these steps. Reopen the draft and try again."}
	}
	plan := &browserPlan{report: report, request: &basexecution.ExecuteAdhocRequest{FlowDefinition: &def,
		Metadata: &basexecution.ExecutionMetadata{Name: p.Name}, Parameters: params}}
	if after := req.Browser.After; after != nil {
		plan.guest, err = s.guestPlan(ctx, owner, *after)
		if err != nil {
			return nil, err
		}
		plan.report.Warnings = append(plan.report.Warnings, plan.guest.warnings...)
	}
	return plan, nil
}

func (s *service) runBrowser(r *http.Request, owner, id string, req confirmation) (any, error) {
	ctx := r.Context()
	executionID, err := uuid.Parse(req.Approval.ID)
	if err != nil || executionID == uuid.Nil {
		return nil, invalid("Validate the program again.")
	}
	plan, err := s.browserPlan(r, owner, id, req.launch)
	if err != nil {
		return nil, err
	}
	if !plan.report.Runnable || s.now().UnixMilli() >= req.Approval.ExpiresAt {
		return nil, conflict("Validate this saved revision again before running.")
	}
	// Reserve identity AND attribution together. The response may be lost,
	// but the same review must never run another browser or Android action.
	link := origin{ExecutionID: req.Approval.ID, ProgramID: id, Version: req.Version}
	claimed, err := s.claimBrowserRun(ctx, owner, link, req.Browser, req.Approval.ExpiresAt)
	if err != nil {
		return nil, err
	}
	if !claimed {
		// A lost response is safe to recover only after the execution
		// owner has persisted this exact run. A reservation is not proof.
		prior, readErr := s.browser.GetExecution(ctx, executionID)
		if readErr != nil || prior == nil || prior.ID != executionID {
			return nil, conflict("This review is already in use. Check Runs before trying again.")
		}
		return link, nil
	}
	// A guest continuation and its receipt belong to this same dispatch.
	defer retention.BeginEvidenceActivity("execution:" + link.ExecutionID)()
	if err := s.admitBrowser(ctx, owner, req.Approval, executionID, plan, req.Browser); err != nil {
		if plan.guest != nil {
			if saveErr := s.finishGuest(ctx, owner, link.ExecutionID, "browser_unconfirmed", ""); saveErr != nil {
				return nil, saveErr
			}
		}
		return nil, err
	}
	if after := req.Browser.After; after != nil {
		status, runID := s.afterBrowser(ctx, owner, req.Approval, executionID, plan.request.FlowDefinition, *after, req.Browser.Validation != nil)
		if err := s.finishGuest(ctx, owner, link.ExecutionID, status, runID); err != nil {
			return nil, err
		}
	}
	return link, nil
}

func (s *service) admitBrowser(ctx context.Context, owner string, a approval, executionID uuid.UUID, plan *browserPlan, settings *browserOptions) error {
	options := plan.options
	options.ExecutionID = &executionID
	if checks := settings.Validation; checks != nil {
		def := proto.CloneOf(plan.request.FlowDefinition)
		options.Journey = s.reviewChecks(owner, a, checks, def)
	}
	accepted, err := s.browser.ExecuteAdhocWorkflowAPIWithOptions(ctx, plan.request, &options)
	if err != nil || accepted.GetExecutionId() != a.ID {
		if errors.Is(err, workflowservice.ErrWorkflowExecutionCapacity) {
			return problem{429, "browser_busy", "All browser workers are busy. Wait for another run to finish, then validate again."}
		}
		return problem{502, "browser_unconfirmed", "The browser did not confirm this run. Check Runs before trying again."}
	}
	return nil
}

// A terminal label alone is insufficient. Require the exact execution,
// policy decision, path and successful assertions before a handoff.
func (s *service) browserEvidence(wait context.Context, owner string, id uuid.UUID, def *browser.WorkflowDefinitionV2, checks bool) string {
	outcome, err := s.browser.WaitForExecution(wait, id)
	if wait.Err() != nil || err != nil || outcome == nil || outcome.ID != id || !database.IsTerminalStatus(outcome.Status) {
		// A failed wait can leave the original runner active. Stop only the
		// reserved execution. Never follow an unrelated returned identifier.
		cleanup, stop := context.WithTimeout(context.WithoutCancel(wait), 5*time.Second)
		defer stop()
		_ = s.browser.StopExecution(cleanup, id)
		if wait.Err() != nil {
			return "interrupted"
		}
		return "browser_unconfirmed"
	}
	if outcome.Status == database.ExecutionStatusCancelled {
		return "interrupted"
	}
	if outcome.Status != database.ExecutionStatusCompleted {
		return "browser_failed"
	}
	if checks && !s.checksPermitGuest(wait, owner, id.String()) {
		return "checks_blocked"
	}
	result, err := s.browser.GetExecutionTimelineProto(wait, id)
	if err != nil || workflows.CheckCompletion(def, id.String(), result) != nil {
		return "browser_incomplete"
	}
	return "passed"
}

func (s *service) afterBrowser(ctx context.Context, owner string, receipt approval, id uuid.UUID, def *browser.WorkflowDefinitionV2, after guestCheck, checks bool) (string, string) {
	wait, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	if status := s.browserEvidence(wait, owner, id, def, checks); status != "passed" {
		return status, ""
	}
	// Never hold a device turn while the browser runs. Check that the
	// selected guest still belongs to this operator and is free right now.
	guest, err := s.guestPlan(wait, owner, after)
	if err != nil {
		return "guest_unavailable", ""
	}
	if wait.Err() != nil || receipt.ExpiresAt <= s.now().UnixMilli() {
		return "interrupted", ""
	}
	receipt.ID = uuid.NewString()
	native, done := context.WithTimeout(ctx, time.Duration(guest.flow.MaxDurationMS)*time.Millisecond)
	defer done()
	run, err := s.executeNative(native, owner, after.ProgramID, confirmation{launch: after.launch(), Approval: receipt, Confirmed: true}, guest.flow, guest.runner)
	if err != nil {
		return "not_evaluated", ""
	}
	return run.Status, run.ID
}
