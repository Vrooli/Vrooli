package channelmanager

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// BrowserDispatch is the minimum browser adapter contract. Implementations receive
// a profile reference and durable action ID only; they must never receive or
// return browser cookies, passwords, or other credential material.
type BrowserDispatch interface {
	Dispatch(context.Context, string, string, string) (executionID string, artifacts []string, err error)
}

// BrowserExecution is the bounded review projection Channel Manager may obtain
// from Device Control. It deliberately contains no storage state, credentials, or raw
// evidence bytes: artifact identifiers are resolved only by Device Control's own access
// policy.
type BrowserExecution struct {
	ExecutionID  string   `json:"execution_id"`
	Status       string   `json:"status"`
	Failure      string   `json:"failure,omitempty"`
	ArtifactRefs []string `json:"artifact_refs,omitempty"`
}

// BrowserInspector is optional so the durable dispatch boundary remains small.
// A missing inspector never changes an action's state; manual verification is
// still the only path that records platform completion.
type BrowserInspector interface {
	Inspect(context.Context, string) (BrowserExecution, error)
}

type AutomationAssignment struct {
	ProfileKey   string   `json:"profile_key"`
	ProfileRef   string   `json:"profile_ref"`
	WorkflowRef  string   `json:"workflow_ref"`
	EnabledKinds []string `json:"enabled_kinds"`
	OperatorNote string   `json:"operator_note"`
}

// Recheck live policy at dispatch because a queued assignment can outlast
// a declaration, a platform permission or the operator's approval.
func (s *Service) authorizeBrowser(identityID, profileKey string, enabledKinds []string) error {
	account := s.Identities[identityID]
	if account == nil {
		return errors.New("browser assignment requires a known identity")
	}
	if err := account.checkActionAccess(); err != nil {
		return err
	}
	if _, declared := s.BrowserProfiles[profileKey]; !declared {
		return fmt.Errorf("browser profile key %q is not declared for Channel Manager", profileKey)
	}
	if !account.operatorGated() {
		return errors.New("browser automation requires D-009 acceptance and operator-gated mode")
	}
	platform := s.platformFor(account)
	if platform.ManualHandoffOnly || account.Purpose == "personal" || slices.Contains(enabledKinds, "publish") {
		return errors.New("platform is configured for manual handoff only")
	}
	for _, kind := range enabledKinds {
		if !slices.Contains(platform.ActionKinds, kind) {
			return fmt.Errorf("automation kind %q is not supported", kind)
		}
	}
	return nil
}

// AssignAutomation records one browser session-profile reference for an identity.
// Reassignment is explicit and scopes which action kinds an operator accepts
// for automation; absent or disabled assignments always retain manual work.
func (s *Service) AssignAutomation(identityID, profileKey, profileRef, workflowRef string, enabledKinds []string, note string) error {
	if profileKey == "" || profileRef == "" || len(enabledKinds) == 0 {
		return errors.New("automation assignment requires known identity, declared profile key, profile reference, workflow reference, and enabled action kinds")
	}
	if _, _, err := PinnedWorkflow(workflowRef); err != nil {
		return err
	}
	if err := s.authorizeBrowser(identityID, profileKey, enabledKinds); err != nil {
		return err
	}
	for otherIdentityID, assignment := range s.Automation {
		if otherIdentityID != identityID && (assignment.ProfileRef == profileRef || assignment.ProfileKey == profileKey) {
			return errors.New("browser profile reference or declared profile key is already bound to another identity")
		}
	}
	s.Automation[identityID] = AutomationAssignment{ProfileKey: profileKey, ProfileRef: profileRef, WorkflowRef: workflowRef, EnabledKinds: append([]string(nil), enabledKinds...), OperatorNote: note}
	s.appendActivity(ActivityEvent{EventType: "automation.assigned", OccurredAt: s.clock.Now().UTC(), IdentityID: identityID, ActorType: "operator", Details: map[string]string{"profile_key": profileKey, "workflow_ref": workflowRef, "enabled_kinds": strings.Join(enabledKinds, ",")}})
	return nil
}

// RecordExecutionFailure classifies a platform outcome using the selected
// platform descriptor. Only declared transient codes are retried, and every
// retry remains a durable queued action with a bounded next-attempt time.
func (s *Service) RecordExecutionFailure(actionID, code string, at time.Time) error {
	a := s.Actions[actionID]
	if a == nil {
		return errors.New("action not found")
	}
	if a.Kind == "publish" || !a.pending() {
		return errors.New("action cannot accept execution failure")
	}
	policy := s.platformFor(s.Identities[a.IdentityID]).Retry
	a.ExecutionError = code
	a.AttemptCount++
	if slices.Contains(policy.RetryableCodes, code) && a.AttemptCount <= policy.MaxAttempts {
		a.FailureClass = "retryable"
		a.NextAttemptAt = at.Add(time.Duration(policy.BackoffMinutes*a.AttemptCount) * time.Minute)
		a.Status = Scheduled
		s.appendActivity(ActivityEvent{EventType: "action.retry_scheduled", OccurredAt: at, IdentityID: a.IdentityID, ActionID: a.ID, ExecutionID: a.ExecutionID, ActorType: "system", ExecutorType: "browser", CorrelationID: a.IdempotencyKey, Details: map[string]string{"failure_class": a.FailureClass, "attempt": fmt.Sprintf("%d", a.AttemptCount)}})
		return nil
	}
	a.FailureClass = "terminal"
	if err := s.beginAction(a); err != nil {
		return err
	}
	if err := s.transitionAction(a, ActionFail); err != nil {
		return err
	}
	s.appendActivity(ActivityEvent{EventType: "action.failed", OccurredAt: at, IdentityID: a.IdentityID, ActionID: a.ID, ExecutionID: a.ExecutionID, ActorType: "system", ExecutorType: "browser", CorrelationID: a.IdempotencyKey, Details: map[string]string{"failure_class": a.FailureClass}})
	return nil
}

func (i *Identity) operatorGated() bool {
	return strings.TrimSpace(i.D009AcceptanceRef) != "" && i.AutomationMode == "operator-gated"
}
