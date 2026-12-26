package workbench

import (
	"bytes"
	"context"
	"crypto/hmac"
	"encoding/hex"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	browser "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/execution"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/landing"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/recordings"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

var (
	releaseWebLimit   = problem{400, "release_browser_steps", "Use a linear browser program with an opening page, no retries and input placeholders for test data."}
	releasePhoneLimit = problem{400, "release_device_steps", "Use a short Android program with recorded gestures, navigation, test inputs or assertions. Remove retries and account actions."}
	releaseTarget     = problem{409, "release_target", "Choose an idle temporary Android guest or connected Android test phone. Release live control first."}
	releaseInvalid    = problem{428, "review_required", "Review the saved check, selected Android target and fresh test inputs."}
)

// A single reviewed journey is a finite sequence. No dynamic expressions in
// destinations, branches, implicit retry, personal profile or privileged action.
func releaseBrowserSteps(def *browser.WorkflowDefinitionV2) error {
	if len(def.Nodes) < 1 || len(def.Nodes) > 64 || len(def.Edges) != len(def.Nodes)-1 ||
		def.GetSettings().GetBrowserProfile() != nil || def.GetSettings().GetFakeMedia() != nil || def.Nodes[0].GetAction().GetNavigate() == nil {
		return releaseWebLimit
	}
	checked := proto.CloneOf(def)
	for i, n := range checked.Nodes {
		if n.GetExecutionSettings().GetContinueOnError() || n.GetExecutionSettings().GetResilience() != nil {
			return releaseWebLimit
		}
		if i > 0 {
			e := checked.Edges[i-1]
			if e.GetSource() != checked.Nodes[i-1].Id || e.GetTarget() != n.Id || e.GetSourceHandle() != "" || e.GetTargetHandle() != "" || e.GetLabel() != "" {
				return releaseWebLimit
			}
		}
		a := n.GetAction()
		switch {
		case a.GetNavigate() != nil && a.GetType() == actions.ActionType_ACTION_TYPE_NAVIGATE:
			nav := a.GetNavigate()
			if nav.GetDestinationType() == actions.NavigateDestinationType_NAVIGATE_DESTINATION_TYPE_SCENARIO {
				path := nav.GetScenarioPath()
				if path == "" {
					path = "/"
				}
				if _, ok := landing.OpeningRoute(nav.GetScenario(), path); !ok || nav.GetUrl() != "" {
					return releaseWebLimit
				}
			} else if page := recordings.NavigationEvent(nav.GetUrl()); page.Redacted || page.URL != nav.GetUrl() || nav.GetScenario() != "" || nav.GetScenarioPath() != "" {
				return releaseWebLimit
			}
		case a.GetInput() != nil && a.GetType() == actions.ActionType_ACTION_TYPE_INPUT:
			input := a.GetInput()
			if input.GetIsSensitive() || !inputRef.MatchString(input.Value) {
				return releaseWebLimit
			}
			input.Value = ""
		case a.GetKeyboard() != nil && a.GetType() == actions.ActionType_ACTION_TYPE_KEYBOARD:
			k := a.GetKeyboard()
			if len(k.Keys)+len(k.Modifiers) != 0 || !slices.Contains([]string{"Enter", "Escape", "Tab", "ArrowUp", "ArrowDown", "ArrowLeft", "ArrowRight", "Space", "Backspace"}, k.GetKey()) {
				return releaseWebLimit
			}
		case a.GetFrameSwitch() != nil && a.GetType() == actions.ActionType_ACTION_TYPE_FRAME_SWITCH:
			f := a.GetFrameSwitch()
			if f.FrameUrl != nil || f.FrameId != nil ||
				!(f.Action == actions.FrameSwitchAction_FRAME_SWITCH_ACTION_ENTER && f.GetSelector() != "" ||
					f.Action == actions.FrameSwitchAction_FRAME_SWITCH_ACTION_PARENT && f.Selector == nil) {
				return releaseWebLimit
			}
		case a.GetDragDrop() != nil && a.GetType() == actions.ActionType_ACTION_TYPE_DRAG_DROP:
			d := a.GetDragDrop()
			if d.GetSourceSelector() == "" || d.GetTargetSelector() == "" || d.OffsetX != nil || d.OffsetY != nil ||
				d.GetSteps() > 100 || d.GetDelayMs() > 100 || d.GetTargetOffsetX() < -8192 || d.GetTargetOffsetX() > 8192 ||
				d.GetTargetOffsetY() < -8192 || d.GetTargetOffsetY() > 8192 {
				return releaseWebLimit
			}
		case a.GetGesture() != nil && a.GetType() == actions.ActionType_ACTION_TYPE_GESTURE:
			g := a.GetGesture()
			if g.GetSelector() == "" || g.GetDurationMs() > 4000 || g.GetSteps() > 100 || g.StepDelayMs != nil {
				return releaseWebLimit
			}
			switch g.GestureType {
			case actions.GestureType_GESTURE_TYPE_LONG_PRESS:
				if g.GetDurationMs() < 500 {
					return releaseWebLimit
				}
			case actions.GestureType_GESTURE_TYPE_SWIPE:
				if g.GetDistance() <= 0 || g.GetDistance() > 8192 || g.GetDirection() == actions.SwipeDirection_SWIPE_DIRECTION_UNSPECIFIED {
					return releaseWebLimit
				}
			case actions.GestureType_GESTURE_TYPE_DOUBLE_TAP:
			default:
				return releaseWebLimit
			}
		case a.GetWait() != nil && a.GetType() == actions.ActionType_ACTION_TYPE_WAIT,
			a.GetAssert() != nil && a.GetType() == actions.ActionType_ACTION_TYPE_ASSERT,
			a.GetClick() != nil && a.GetType() == actions.ActionType_ACTION_TYPE_CLICK,
			a.GetScroll() != nil && a.GetType() == actions.ActionType_ACTION_TYPE_SCROLL,
			a.GetHover() != nil && a.GetType() == actions.ActionType_ACTION_TYPE_HOVER:
		default:
			return releaseWebLimit
		}
	}
	// Input values are the only permitted substitutions. Never turn a hidden
	// store lookup into a URL, selector, assertion or device parameter.
	raw, err := protojson.Marshal(checked)
	if err != nil {
		return releaseWebLimit
	}
	for _, prefix := range []string{"{{", "@store/", "@params/", "@env/", "@fixture/"} {
		if bytes.Contains(raw, []byte(prefix)) {
			return releaseWebLimit
		}
	}
	return nil
}

const releaseDeviceBudget = 60 * time.Second

func releaseDeviceSteps(flow *execution.Flow) error {
	if len(flow.Steps) == 0 || len(flow.Steps) > 32 || flow.RetryBudget != 0 || flow.AuthProfileID != "" || flow.Transport != "" || flow.ApplicationID != "" || flow.ApplicationRevision != "" ||
		flow.SuppressActuation || flow.AllowUnredactedCapture || !flow.RedactSensitiveContent || flow.MaxDurationMS < 0 || flow.MaxDurationMS > releaseDeviceBudget.Milliseconds() {
		return releasePhoneLimit
	}
	for _, step := range flow.Steps {
		if step.IdempotencyKey != "" || step.RetryBudget != 0 || step.ObservationRequired || step.TimeoutMS < 0 || step.TimeoutMS > releaseDeviceBudget.Milliseconds() ||
			len(step.Preconditions)+len(step.Postconditions) != 0 {
			return releasePhoneLimit
		}
		switch step.Kind {
		case "key":
			if !slices.Contains([]string{"KEYCODE_HOME", "KEYCODE_BACK", "KEYCODE_ENTER", "KEYCODE_TAB"}, step.Target) || len(step.Arguments) > 0 {
				return releasePhoneLimit
			}
		case "controller": // control.ValidateControllerStep and the live profile own this shape.
		case "tap", "swipe":
			w, _ := step.Arguments["width"].(float64)
			h, _ := step.Arguments["height"].(float64)
			if w < 1 || h < 1 || step.Target != "" {
				return releasePhoneLimit
			}
		case "wait":
			ms, _ := step.Arguments["settle_ms"].(float64)
			if len(step.Arguments) != 1 || ms <= 0 || ms > 10000 || step.Target != "" {
				return releasePhoneLimit
			}
		case "launch", "assert-foreground":
			if !androidPackage.MatchString(step.Target) || len(step.Arguments) > 0 {
				return releasePhoneLimit
			}
		case "semantic-assert":
			expected, _ := step.Arguments["expected"].(string)
			if strings.TrimSpace(step.Target) == "" || len(step.Arguments) != 1 ||
				step.Arguments["selected"] != true && strings.TrimSpace(expected) == "" {
				return releasePhoneLimit
			}
		case "text":
			if step.Target == "" || len(step.Arguments) > 0 {
				return releasePhoneLimit
			}
		default:
			return releasePhoneLimit
		}
	}
	return nil
}

// Use the exact same session and capability owners as Studio. No generic
// fallback when the selected guest, route, actor or idle generation changes.
type releaseRunner interface {
	guestRunner
	AcquireReviewLease(context.Context, string, string, string, time.Duration) (control.Session, error)
	ValidateLease(context.Context, string, string) error
	ReleaseContext(context.Context, string) (control.Session, error)
	RunReviewedWithLease(context.Context, execution.Flow, string, string, string) (execution.RunResult, error)
}

type releaseRequest struct {
	Version       int               `json:"version"`
	DeviceID      string            `json:"device_id"`
	Temporary     bool              `json:"temporary"`
	BrowserInputs map[string]string `json:"browser_inputs,omitempty"`
	DeviceInputs  map[string]string `json:"device_inputs,omitempty"`
	Screenshots   bool              `json:"screenshots,omitempty"`
	PreviousID    string            `json:"previous_id,omitempty"`
}

type releaseSubject struct {
	releaseRequest
	Scope string `json:"scope"`
}
type releaseConfirmation struct {
	releaseSubject
	Approval       approval `json:"approval"`
	Confirmed      bool     `json:"confirmed"`
	PhoneConfirmed bool     `json:"phone_confirmed"`
	Reconciled     bool     `json:"reconciled"`
}

type releasePlan struct {
	check            releaseCheck
	web              *browserPlan
	options          *browserOptions
	flow             execution.Flow
	runner           releaseRunner
	idleID, identity string
	reconcile        bool
}

func (s *service) selectedAndroid(ctx context.Context, owner string, req releaseRequest, held bool) (releaseRunner, control.NativeSurface, error) {
	var provider DeviceRunner
	var ok bool
	if req.Temporary {
		if s.guest != nil {
			provider, ok = s.guest(owner, req.DeviceID)
		}
	} else if s.device != nil {
		provider, ok = s.device(owner, req.DeviceID)
	}
	runner, capable := provider.(releaseRunner)
	if !ok || !capable || req.DeviceID == "" || len(req.DeviceID) > 512 {
		return nil, control.NativeSurface{}, releaseTarget
	}
	v, err := runner.NativeSurface(ctx, req.DeviceID, owner)
	if err != nil || !v.Android || !v.CanControl || v.ID != req.DeviceID || v.Device.ID != req.DeviceID || v.Device.StrategyID != "android-adb" || v.Availability != "ready" ||
		v.DeviceClass == "tv" || v.LockState == "locked" || !held && (v.Driver != "idle" || v.ControlID == "") ||
		req.Temporary && v.Device.Kind != "emulator" || !req.Temporary && v.Device.Kind != "physical" {
		return nil, control.NativeSurface{}, releaseTarget
	}
	return runner, v, nil
}

// The binding is opaque even to the browser. Raw routes, device serials and
// controller data never go into approvals, persisted results or logs.
func (s *service) androidIdentity(owner string, v control.NativeSurface) string {
	d := v.Device
	return hex.EncodeToString(s.sign(owner, "release:target", []any{d.ID, d.IdentityKey, d.Kind, d.HostNodeID, d.Serial, d.Endpoint, d.Transport, d.StrategyID, v.ControllerProfile}, approval{}))
}

func (s *service) prepareRelease(r *http.Request, owner, id string, req releaseRequest) (*releasePlan, error) {
	ctx := r.Context()
	c, err := s.release(ctx, owner, id, req.Version)
	if err != nil {
		return nil, err
	}
	reconcile := false
	if req.PreviousID != "" {
		prior, err := s.readReleaseRun(ctx, owner, req.PreviousID)
		if err != nil || prior.Check.ID != id || prior.FinishedAt == nil {
			return nil, missing
		}
		// A failure can mean the target took an action but its receipt
		// never arrived. Require reconciliation on linked rechecks.
		reconcile = prior.Status != "passed" && prior.Status != "findings" && (prior.ExecutionID != "" || prior.RunID != "")
	}
	// An app may mirror phone input on the page. Protect the transcript
	// and disable image collection whenever either surface takes a value.
	hasInputs := len(req.BrowserInputs)+len(req.DeviceInputs) > 0
	if req.Screenshots && hasInputs {
		return nil, invalid("Turn off screenshots to keep typed input out of retained evidence.")
	}
	options := &browserOptions{Profile: "custom", Validation: c.Settings.Validation, Environment: c.Settings.Environment, Screenshots: req.Screenshots}
	web, err := s.browserPlan(r, owner, c.Browser.ID, launch{Version: c.Browser.Version, Browser: options, Inputs: req.BrowserInputs})
	if err != nil {
		return nil, err
	}
	if err := releaseBrowserSteps(web.request.FlowDefinition); err != nil {
		return nil, err
	}
	if !web.report.Runnable || len(web.report.Gaps) > 0 {
		return nil, releaseWebLimit
	}
	web.options.EphemeralInputs = hasInputs
	flow, err := s.resolve(ctx, owner, c.Device.ID, launch{Version: c.Device.Version, DeviceID: req.DeviceID, Inputs: req.DeviceInputs})
	if err != nil {
		return nil, err
	}
	if err := releaseDeviceSteps(&flow); err != nil {
		return nil, err
	}
	runner, target, err := s.selectedAndroid(ctx, owner, req, false)
	if err != nil {
		return nil, err
	}
	if flow.MaxDurationMS == 0 {
		flow.MaxDurationMS = releaseDeviceBudget.Milliseconds()
	}
	if !req.Temporary {
		flow.RequireUnlocked = true
	}
	flow.Transport = target.Device.Transport
	report := runner.Validate(ctx, flow, req.DeviceID)
	if !report.Runnable || len(report.Gaps) > 0 {
		return nil, problem{409, "release_capability", "The selected Android target cannot perform every step of this revision."}
	}
	return &releasePlan{check: c, web: web, options: options, flow: flow, runner: runner, idleID: target.ControlID,
		identity: s.androidIdentity(owner, target), reconcile: reconcile}, nil
}

func (s *service) releaseScope(owner string, p *releasePlan, a approval) string {
	return hex.EncodeToString(s.sign(owner, "release:scope", []any{p.check, p.identity, p.idleID, p.reconcile}, a))
}

func (s *service) reviewRelease(r *http.Request, owner string) (any, error) {
	var req releaseRequest
	if err := decode(r.Body, &req); err != nil {
		return nil, err
	}
	id := mux.Vars(r)["id"]
	p, err := s.prepareRelease(r, owner, id, req)
	if err != nil {
		return nil, err
	}
	a := approval{ID: uuid.NewString(), ExpiresAt: s.now().Add(5 * time.Minute).UnixMilli()}
	scope := s.releaseScope(owner, p, a)
	a.Signature = hex.EncodeToString(s.sign(owner, "release:"+id, releaseSubject{req, scope}, a))
	return map[string]any{"check": p.check, "approval": a, "scope": scope, "reconcile_previous": p.reconcile, "device_seconds": (p.flow.MaxDurationMS + 999) / 1000,
		"browser_steps": len(p.web.request.FlowDefinition.Nodes), "device_steps": len(p.flow.Steps), "warnings": p.web.report.Warnings}, nil
}

func (s *service) approvedRelease(owner, id string, req releaseConfirmation) bool {
	a := req.Approval
	sig, err := hex.DecodeString(a.Signature)
	if err != nil || !req.Confirmed || (!req.Temporary && !req.PhoneConfirmed) || uuid.Validate(a.ID) != nil ||
		a.ExpiresAt <= s.now().UnixMilli() || strings.TrimSpace(req.Scope) == "" {
		return false
	}
	return hmac.Equal(sig, s.sign(owner, "release:"+id, req.releaseSubject, a))
}
