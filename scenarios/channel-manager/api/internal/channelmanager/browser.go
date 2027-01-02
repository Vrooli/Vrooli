package channelmanager

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Lookup must use a read-only operation. It is never safe to interpret a
// missing execution as permission to send a second workflow.
type BrowserLookup interface {
	Lookup(context.Context, string) (string, error)
}

var ErrReconcile = errors.New("The outcome is unknown. Check the original attempt before taking any further action.")

// BeginBrowser records a conservative hold before allowing any I/O. Only the
// process that committed this transition may make the corresponding request.
func (s *Service) BeginBrowser(actionID string) (AutomationAssignment, error) {
	a := s.Actions[actionID]
	if a == nil || a.Kind == "publish" {
		return AutomationAssignment{}, errors.New("browser dispatch requires a non-publication action")
	}
	if !a.pending() {
		return AutomationAssignment{}, ErrReconcile
	}
	assignment, ok := s.Automation[a.IdentityID]
	if !ok || !slices.Contains(assignment.EnabledKinds, a.Kind) {
		return AutomationAssignment{}, errors.New("browser automation is not enabled for this action")
	}
	if _, _, err := PinnedWorkflow(assignment.WorkflowRef); err != nil {
		return AutomationAssignment{}, err
	}
	if err := s.authorizeBrowser(a.IdentityID, assignment.ProfileKey, []string{a.Kind}); err != nil {
		return AutomationAssignment{}, err
	}
	now := s.clock.Now()
	if !a.ready(now) {
		return AutomationAssignment{}, errors.New("browser action is not due yet")
	}
	if err := s.beginAction(a); err != nil {
		return AutomationAssignment{}, err
	}
	a.Executor = "browser"
	a.FailureClass = "reconciliation_required"
	a.ExecutionError = ErrReconcile.Error()
	a.AttemptCount++
	s.appendActivity(ActivityEvent{EventType: "browser.dispatch_started", OccurredAt: now, IdentityID: a.IdentityID, ActionID: a.ID, ActorType: "operator", ExecutorType: "browser", CorrelationID: a.IdempotencyKey})
	return assignment, nil
}

func (s *Service) RecordBrowserExecution(actionID, executionID string, artifacts []string) error {
	a := s.Actions[actionID]
	if a == nil || a.Status != Executing || a.Executor != "browser" || strings.TrimSpace(executionID) == "" {
		return ErrReconcile
	}
	if a.ExecutionID != "" {
		if a.ExecutionID == executionID {
			return nil
		}
		return errors.New("execution conflicts with original receipt")
	}
	a.ExecutionID = executionID
	a.ExecutionError = ""
	a.FailureClass = ""
	s.appendActivity(ActivityEvent{EventType: "browser.dispatched", OccurredAt: s.clock.Now().UTC(), IdentityID: a.IdentityID, ActionID: a.ID, ExecutionID: executionID, ActorType: "operator", ExecutorType: "browser", CorrelationID: a.IdempotencyKey, ArtifactRefs: artifacts})
	return nil
}

func PinnedWorkflow(ref string) (string, int32, error) {
	workflow, rawVersion, ok := strings.Cut(ref, "@")
	version, err := strconv.ParseInt(rawVersion, 10, 32)
	if !ok || err != nil || version <= 0 || workflow == "" {
		return "", 0, errors.New("use a pinned workflow ID and version, such as workflow-id@3")
	}
	return workflow, int32(version), nil
}

func (a *Action) ready(now time.Time) bool {
	return !a.Window.After(now) && !a.NextAttemptAt.After(now)
}
