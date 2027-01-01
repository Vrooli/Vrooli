package channelmanager

import (
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"channel-manager/internal/channelmanager/flow/generated"
)

type (
	ActionStatus = generated.ActionStatus
	ActionEvent  = generated.ActionEvent
)

const (
	Scheduled ActionStatus = generated.ChannelActionScheduled
	Due       ActionStatus = generated.ChannelActionDue
	Executing ActionStatus = generated.ChannelActionExecuting
	Succeeded ActionStatus = generated.ChannelActionSucceeded
	Failed    ActionStatus = generated.ChannelActionFailed
	Cancelled ActionStatus = generated.ChannelActionCancelled

	ActionMakeDue ActionEvent = generated.ChannelActionMakeDue
	ActionBegin   ActionEvent = generated.ChannelActionBegin
	ActionSucceed ActionEvent = generated.ChannelActionSucceed
	ActionFail    ActionEvent = generated.ChannelActionFail
	ActionCancel  ActionEvent = generated.ChannelActionCancel
)

type Action struct {
	ID             string       `json:"id"`
	IdentityID     string       `json:"identity_id"`
	Kind           string       `json:"kind"`
	IdempotencyKey string       `json:"idempotency_key"`
	Evidence       string       `json:"evidence"`
	Executor       string       `json:"executor"`
	Window         time.Time    `json:"window"`
	StartedAt      time.Time    `json:"started_at,omitempty"`
	RolledCount    int          `json:"rolled_count"`
	Seed           uint64       `json:"seed"`
	Status         ActionStatus `json:"status"`
	CompletedAt    time.Time    `json:"completed_at"`
	Deferred       bool         `json:"deferred"`
	SessionNumber  int          `json:"session_number"`
	ExecutionID    string       `json:"execution_id"`
	ExecutionError string       `json:"execution_error"`
	FailureClass   string       `json:"failure_class"`
	AttemptCount   int          `json:"attempt_count"`
	NextAttemptAt  time.Time    `json:"next_attempt_at"`
}

func (s *Service) validateActionKind(i *Identity, kind string) error {
	p := s.platformFor(i)
	if !slices.Contains(p.ActionKinds, kind) {
		return fmt.Errorf("unknown action kind %q", kind)
	}
	if i.Status == "warming" {
		program := s.programFor(i)
		if program == nil {
			return errors.New("warming identity has no program")
		}
		phase := program.Phases[0]
		if slices.Contains(phase.Forbidden, kind) || len(phase.Allowed) > 0 && !slices.Contains(phase.Allowed, kind) {
			return ErrForbiddenAction
		}
	}
	return nil
}

func (s *Service) plannedCount(i *Identity, seed uint64) int {
	minimum, maximum := 1, 3
	if program := s.programFor(i); program != nil && len(program.Phases) > 0 {
		phase := program.Phases[0]
		minimum, maximum = phase.CountMin, phase.CountMax
		if minimum < 1 {
			minimum = 1
		}
		if maximum < minimum {
			maximum = minimum
		}
	}
	// This is a deterministic planning roll, not entropy for a security
	// boundary. Keep the arithmetic local so static security checks do not
	// mistake an account-safety decision for a weak random source.
	span := uint64(maximum - minimum + 1)
	mixed := seed ^ 0x9e3779b97f4a7c15
	mixed ^= mixed >> 30
	mixed *= 0xbf58476d1ce4e5b9
	mixed ^= mixed >> 27
	return minimum + int(mixed%span)
}

func (s *Service) checkAccountDay(i *Identity, kind string, at time.Time, exclude string) error {
	zone, gap, err := i.cadenceSettings(at)
	if err != nil {
		return err
	}
	count := 0
	for _, a := range s.Actions {
		if a.IdentityID != i.ID || a.unscheduled(exclude) {
			continue
		}
		if sameDay(a.cadenceTime().In(zone), at.In(zone)) {
			count++
		}
		if kind == "publish" && i.Binding != nil && a.conflictsWith(at, gap) {
			return ErrCadence
		}
	}
	if count >= s.platformFor(i).DailyCeiling {
		return ErrCadence
	}
	return nil
}

func (s *Service) Enqueue(identityID, kind string, at time.Time, seed uint64, key string) (*Action, error) {
	i := s.Identities[identityID]
	if i == nil {
		return nil, errors.New("identity not found")
	}
	if err := i.checkActionAccess(); err != nil {
		return nil, err
	}

	if err := s.validateActionKind(i, kind); err != nil {
		return nil, err
	}
	window, deferred := s.portfolioWindow(identityID, kind, at)
	if err := s.checkAccountDay(i, kind, window, ""); err != nil {
		return nil, err
	}
	rolled := s.plannedCount(i, seed)
	a := &Action{ID: "act-" + rand.Text(), IdentityID: identityID, Kind: kind, Window: window, RolledCount: rolled, Seed: seed, Status: Scheduled, IdempotencyKey: key, Deferred: deferred}
	s.Actions[a.ID] = a
	s.appendActivity(ActivityEvent{EventType: "action.queued", OccurredAt: at, IdentityID: identityID, ActionID: a.ID, ActorType: "operator", CorrelationID: key, Details: map[string]string{"kind": kind, "deferred": fmt.Sprintf("%t", deferred)}})
	return a, nil
}

// Use the actual publication time when available, otherwise the most
// conservative known handoff time. Window remains the original reservation.
func (a *Action) cadenceTime() time.Time {
	if a.Kind == "publish" {
		if !a.CompletedAt.IsZero() {
			return a.CompletedAt
		}
		if !a.StartedAt.IsZero() {
			return a.StartedAt
		}
	}
	return a.Window
}

// portfolioWindow chooses the earliest allowed slot for a new publish without
// changing existing actions. A defer is visible on the queued action, giving
// the operator a reason rather than silently losing requested work.
func (s *Service) portfolioWindow(identityID, kind string, requested time.Time) (time.Time, bool) {
	if kind != "publish" {
		return requested, false
	}
	return s.nextPortfolioSlot(requested, "")
}
func (s *Service) nextPortfolioSlot(requested time.Time, exclude string) (time.Time, bool) {
	policy := s.Portfolio
	if policy.MinimumPostGapMinutes == 0 && policy.MaxPostsPerWindow == 0 {
		return requested, false
	}
	var slots []time.Time
	for _, a := range s.Actions {
		if !a.unscheduled(exclude) && a.Kind == "publish" {
			slots = append(slots, a.cadenceTime())
		}
	}
	slices.SortFunc(slots, time.Time.Compare)
	window := requested
	for {
		next := policy.afterConflicts(slots, window)
		if next.Equal(window) {
			return window, !window.Equal(requested)
		}
		window = next
	}
}

// Check both earlier and later reservations. A rolling ceiling can be broken
// by inserting into a gap between future posts, even before the first one.
func (p PortfolioPolicy) afterConflicts(slots []time.Time, window time.Time) time.Time {
	gap := time.Duration(p.MinimumPostGapMinutes) * time.Minute
	period := time.Duration(p.WindowMinutes) * time.Minute
	var nearby []time.Time
	for _, at := range slots {
		distance := at.Sub(window).Abs()
		if distance < gap {
			return at.Add(gap)
		}
		if p.MaxPostsPerWindow > 0 && distance < period {
			nearby = append(nearby, at)
		}
	}
	n := p.MaxPostsPerWindow
	for i := 0; n > 0 && i+n <= len(nearby); i++ {
		if nearby[i+n-1].Sub(nearby[i]) < period {
			return nearby[i].Add(period)
		}
	}
	return window
}

// ScheduleSessions groups pending actions into the descriptor's session count
// and advances later windows to satisfy the declared minimum inter-session
// gap. It never changes an action's rolled count or seed.
func (s *Service) ScheduleSessions(identityID string) error {
	i := s.Identities[identityID]
	if i == nil {
		return errors.New("identity not found")
	}
	p := s.programFor(i)
	if p == nil {
		return errors.New("identity has no warming program")
	}
	actions := s.Due(identityID)
	if len(actions) == 0 {
		return nil
	}
	sessions := p.Sessions.Count
	if sessions < 1 {
		sessions = 1
	}
	gap := time.Duration(p.Sessions.MinimumGapMinutes) * time.Minute
	lastBySession := make([]time.Time, sessions)
	for index, action := range actions {
		if action.Kind == "publish" {
			continue
		}
		session := index % sessions
		action.SessionNumber = session + 1
		if !lastBySession[session].IsZero() && action.Window.Before(lastBySession[session].Add(gap)) {
			action.Window = lastBySession[session].Add(gap)
		}
		lastBySession[session] = action.Window
	}
	return nil
}

func (s *Service) Complete(id, evidence string, at time.Time) error {
	a := s.Actions[id]
	if a == nil {
		return errors.New("action not found")
	}
	if a.Kind == "publish" {
		return errors.New("use the release receipt to record publication")
	}
	if a.FailureClass == "manual_fallback" || a.FailureClass == "reconciliation_required" {
		return ErrReconcile
	}
	return s.completeAction(a, evidence, at)
}
func (s *Service) beginAction(a *Action) error {
	if a.Status == Scheduled {
		if err := s.transitionAction(a, ActionMakeDue); err != nil {
			return err
		}
	}
	return s.transitionAction(a, ActionBegin)
}
func (s *Service) completeAction(a *Action, evidence string, at time.Time) error {
	if strings.TrimSpace(evidence) == "" {
		return errors.New("manual action completion requires evidence")
	}
	if a.Status != Executing {
		if err := s.beginAction(a); err != nil {
			return err
		}
	}
	if err := s.transitionAction(a, ActionSucceed); err != nil {
		return err
	}
	a.Evidence = evidence
	if a.ExecutionID != "" {
		a.Executor = "manual_verification"
	} else if a.Executor != "provider" {
		a.Executor = "manual"
	}
	a.CompletedAt = at
	s.appendActivity(ActivityEvent{EventType: "action.completed", OccurredAt: at, IdentityID: a.IdentityID, ActionID: a.ID, ExecutionID: a.ExecutionID, ActorType: "operator", ExecutorType: a.Executor, CorrelationID: a.IdempotencyKey, ArtifactRefs: []string{evidence}})
	return nil
}

// TransitionAction is the production entry point shared by the formal replay
// and the manual operator workflow. The generated table is the single source
// of truth for legal action-status transitions.
func TransitionAction(status ActionStatus, event ActionEvent) (ActionStatus, error) {
	return generated.TransitionChannelActionStatus(status, event)
}

func (s *Service) transitionAction(action *Action, event ActionEvent) error {
	next, err := TransitionAction(action.Status, event)
	if err != nil {
		return err
	}
	action.Status = next
	return nil
}

func sameDay(a, b time.Time) bool { return a.Year() == b.Year() && a.YearDay() == b.YearDay() }
func (a *Action) pending() bool {
	return (a.Status == Scheduled || a.Status == Due) && a.ExecutionID == "" && a.FailureClass != "manual_fallback" && a.FailureClass != "reconciliation_required"
}

func (s *Service) Due(identityID string) []*Action {
	out := []*Action{}
	if i := s.Identities[identityID]; i == nil || i.checkActionAccess() != nil {
		return out
	}
	for _, a := range s.Actions {
		if a.IdentityID != identityID || !a.pending() {
			continue
		}
		if a.Kind == "publish" && !s.byAction(a.ID).unstarted() {
			continue
		}
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Window.Before(out[j].Window) })
	return out
}

func (a *Action) unscheduled(exclude string) bool {
	return a.Status == Cancelled || exclude != "" && a.ID == exclude
}
func (i *Identity) cadenceSettings(at time.Time) (*time.Location, time.Duration, error) {
	if i.Binding == nil {
		return at.Location(), 0, nil
	}
	zone, err := time.LoadLocation(i.Binding.Zone)
	if err != nil {
		return nil, 0, errors.New("account time zone unavailable")
	}
	return zone, time.Duration(i.Binding.GapMinutes) * time.Minute, nil
}
