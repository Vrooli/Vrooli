// Package plannerlink asks Personal Planner for prep and cook time through
// its Time Requests contract (personal-planner.v1.requests.TimeRequestService)
// and keeps what the planner answered.
//
// The app never calls back into itself from the planner: it upserts a
// request whenever the saved plan changes what it needs, withdraws requests
// the plan no longer needs, and pulls ListTimeRequests on every pass to see
// where the owner (or the planner's placer) moved a block. The single bit an
// app reads to decide whether to send its own reminder is PlannerReminds.
package plannerlink

import (
	"context"
	"errors"
)

// ErrPlannerUnavailable means Personal Planner could not be reached or did
// not accept this app's identity. Requests stay queued and the app reminds
// the person itself until a later pass succeeds.
var ErrPlannerUnavailable = errors.New("personal planner is unavailable")

// Hint tells the planner whether it may place the block without asking.
type Hint string

const (
	HintAuto Hint = "AUTO"
	HintAsk  Hint = "ASK"
)

// State is the planner's view of a request, plus three app-side states:
// requested (not answered yet), refused (the planner rejected this request)
// and planner_unreachable.
type State string

const (
	StateRequested          State = "requested"
	StatePlaced             State = "placed"
	StateWaitingForOwner    State = "waiting_for_owner"
	StateUnplaceable        State = "unplaceable"
	StateDeclined           State = "declined"
	StateDone               State = "done"
	StateWithdrawn          State = "withdrawn"
	StatePlannerUnreachable State = "planner_unreachable"
	StateRefused            State = "refused"
)

// Preferred is a soft time-of-day window on the given ISO weekdays
// (1=Monday … 7=Sunday). Strength (0–1) says how much the app trusts it.
type Preferred struct {
	Weekdays    []int
	StartMinute int
	EndMinute   int
	Strength    float64
}

// Request is one block of the owner's time the app asks for.
type Request struct {
	ExternalID     string
	SourceRevision string
	Title          string
	Note           string
	OpenURL        string
	Kind           string
	Minutes        int
	EarliestDate   string
	DueDate        string
	Preferred      []Preferred
	NeedsMe        bool
	Hint           Hint
}

// Placement is where the planner put the block.
type Placement struct {
	Date        string
	StartMinute int
	Minutes     int
}

// View is the planner's answer for one request.
type View struct {
	ExternalID     string
	State          State
	Placement      *Placement
	PlannerReminds bool
	Revision       int64
}

// Client is the narrow seam to Personal Planner. The production adapter
// wraps the generated Connect client; tests use a fake.
type Client interface {
	Upsert(ctx context.Context, request Request) (View, error)
	Withdraw(ctx context.Context, externalID string) (View, error)
	// List returns this app's requests changed after sinceRevision.
	List(ctx context.Context, sinceRevision int64) ([]View, error)
}

// Unavailable is the client used before Personal Planner's contract is
// wired or discoverable: every call reports ErrPlannerUnavailable so the app
// keeps its own reminders.
type Unavailable struct{ Reason string }

func (u Unavailable) err() error {
	if u.Reason == "" {
		return ErrPlannerUnavailable
	}
	return errors.Join(ErrPlannerUnavailable, errors.New(u.Reason))
}

func (u Unavailable) Upsert(context.Context, Request) (View, error)  { return View{}, u.err() }
func (u Unavailable) Withdraw(context.Context, string) (View, error) { return View{}, u.err() }
func (u Unavailable) List(context.Context, int64) ([]View, error)    { return nil, u.err() }
