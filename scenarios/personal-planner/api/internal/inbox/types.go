// Package inbox is the read model and triage command over everything that
// needs the owner's decision: work captured without a day, requests from every
// registered source app, Content Desk owner work, actionable Portfolio rows,
// booked source time whose request changed, and Portfolio changes to accepted
// plans. Items are composed here with the decisions they allow; clients only
// render them. It owns only the owner's decisions on records it does not own;
// work decisions live on work.
package inbox

import (
	"errors"
	"slices"
	"time"

	"personal-planner/internal/calendar"
	"personal-planner/internal/portfolioread"
	"personal-planner/internal/work"
)

type ItemKind string

const (
	KindWork            ItemKind = "work"
	KindSourceRequest   ItemKind = "source_request"
	KindPortfolioAction ItemKind = "portfolio_action"
	// KindOwnerWork is open Content Desk owner work Planner has not taken in
	// yet; the id is Content Desk's work id.
	KindOwnerWork ItemKind = "owner_work"
	// KindReservationReview is held source time whose request changed after
	// the owner booked it; the id is the source intent id.
	KindReservationReview ItemKind = "reservation_review"
	// KindPortfolioChange is Portfolio moving or withdrawing something the
	// owner's plan follows; the id is the Portfolio ref.
	KindPortfolioChange ItemKind = "portfolio_change"
)

// AllKinds lists every item kind.
var AllKinds = []ItemKind{KindWork, KindSourceRequest, KindPortfolioAction, KindOwnerWork, KindReservationReview, KindPortfolioChange}

type Ref struct {
	Kind ItemKind `json:"kind"`
	ID   string   `json:"id"`
}

type Action string

const (
	ActionToday    Action = "today"
	ActionSchedule Action = "schedule"
	ActionGoal     Action = "goal"
	ActionSomeday  Action = "someday"
	ActionDrop     Action = "drop"
	// ActionEstimate records how long a request of unknown length takes.
	ActionEstimate Action = "estimate"
	// ActionKeep keeps the owner's booked time or promised dates as they are.
	ActionKeep Action = "keep"
	// ActionRelease frees held time, or stops following withdrawn Portfolio work.
	ActionRelease Action = "release"
	// ActionAccept adopts Portfolio's new facts into the plan and its promises.
	ActionAccept Action = "accept"
	// ActionMove applies a previewed move of a block Portfolio's change affects.
	ActionMove Action = "move"
)

// AllActions is every decision, in the order the Inbox offers them.
var AllActions = []Action{ActionToday, ActionSchedule, ActionGoal, ActionSomeday, ActionDrop,
	ActionEstimate, ActionKeep, ActionRelease, ActionAccept, ActionMove}

// PlaceActions are the decisions on captured work and Portfolio actions.
var PlaceActions = []Action{ActionToday, ActionSchedule, ActionGoal, ActionSomeday, ActionDrop}

type View string

const (
	ViewInbox   View = "inbox"
	ViewSomeday View = "someday"
)

// Source ids for items that are not registered source requests.
const (
	SourcePlanner   = "planner"
	SourcePortfolio = calendar.PortfolioApp
)

type Item struct {
	Ref         Ref
	Title       string
	SourceID    string
	SourceLabel string
	// CalendarSourceID is the calendar source row (planner.tasks or
	// app:<id>) whose colour, mute and kind the item wears.
	CalendarSourceID string
	Line, Note       string
	EstimateMinutes  *int
	Date             string
	Late             bool
	StartMinutes     *int
	OwnerRoute       string
	// OwnerApp is the registered source app whose interface owns OwnerRoute;
	// empty when no app does (Planner's own work).
	OwnerApp           string
	PortfolioLine      string
	PortfolioMilestone string
	ReceivedAt         time.Time
	WorkKind           work.Kind
	GoalID, DueDate    string
	SourceState        string
	Allowed            []Action
	// Review is set on reservation reviews.
	Review *ReservationReview
	// Change is set on Portfolio changes.
	Change *PortfolioChange
}

// Why booked source time needs a look.
const (
	ReviewChanged   = "changed"
	ReviewWithdrawn = "withdrawn"
	ReviewExpired   = "expired"
)

// ReservationReview is the time the owner holds for a source request that
// changed after it was booked.
type ReservationReview struct {
	Reason                string
	LocalDate             string
	StartMinutes, Minutes int
	AllocationRevision    int64
}

// PortfolioChange is Portfolio's newer fact about a ref the owner's plan
// follows: an accepted baseline, promises, or both.
type PortfolioChange struct {
	// Kind is changed, withdrawn or omitted.
	Kind string
	// The accepted (or promised) target date and Portfolio's current one.
	BeforeTargetDate, AfterTargetDate string
	Reason                            string
	// BaselineAccepted is true when the owner accepted Portfolio's facts for
	// this ref and they have changed since.
	BaselineAccepted bool
	Promises         []FollowingPromise
	// Affected are booked blocks of work linked to the following promises
	// that land after Portfolio's target (or anywhere ahead, when withdrawn).
	Affected []AffectedBlock
}

type FollowingPromise struct {
	ID, Result, PromisedDate string
	Revision                 int64
}

type AffectedBlock struct {
	AllocationID, WorkItemID, Title, LocalDate string
	StartMinutes, Minutes                      int
	Revision                                   int64
}

// MovePreview is a checked proposal to move one affected block.
type MovePreview struct {
	ProposalID   string
	BaseRevision int64
	Feasible     bool
	Reason       string
	Before       AffectedBlock
	// After is the proposed placement.
	LocalDate             string
	StartMinutes, Minutes int
}

type MovePreviewInput struct {
	Ref          Ref
	AllocationID string
	LocalDate    string
	StartMinutes int
}

type List struct {
	Items []Item
	// Portfolio is how current the Portfolio rows are.
	Portfolio portfolioread.SyncStatus
}

type TriageInput struct {
	Ref    Ref
	Action Action
	// SCHEDULE: the day and optional start.
	LocalDate    string
	StartMinutes *int
	// GOAL.
	GoalID string
	// Portfolio actions without a published estimate, and ESTIMATE.
	EstimateMinutes *int
	// MOVE: the previewed proposal and the schedule revision it was made at.
	ProposalID               string
	ExpectedScheduleRevision int64
	IdempotencyKey           string
}

type TriageResult struct {
	// UndoToken is empty when the decision cannot be undone here: answering a
	// promise's Portfolio change revises the promise, which keeps its history.
	UndoToken   string            `json:"undoToken"`
	WorkItemID  string            `json:"workItemId,omitempty"`
	Reservation *work.Reservation `json:"reservation,omitempty"`
}

// ErrInvalid is a request the Inbox cannot interpret.
type ErrInvalid struct{ Field, Reason string }

func (e ErrInvalid) Error() string { return e.Field + ": " + e.Reason }

var (
	ErrNotFound        = errors.New("this inbox item is no longer waiting for a decision")
	ErrNotAllowed      = errors.New("this decision does not apply to this item")
	ErrNoFreeTime      = errors.New("there is no free time left on that day for this request")
	ErrKeyConflict     = errors.New("the idempotency key is already bound to a different triage")
	ErrUndoUnavailable = errors.New("this decision can no longer be undone")
)

// decisionsByKind are the decisions the Inbox stores for each kind it does
// not own (work keeps its own decision).
var decisionsByKind = map[ItemKind][]string{
	KindSourceRequest:     {string(ActionSomeday), decisionDropped},
	KindOwnerWork:         {string(ActionSomeday), decisionDropped},
	KindPortfolioAction:   {string(ActionSomeday), decisionDropped, decisionConverted},
	KindReservationReview: {decisionKept},
}

// ValidDecision reports whether a stored decision is one the Inbox writes
// for that kind of item; restores check it.
func ValidDecision(kind, decision string) bool {
	return slices.Contains(decisionsByKind[ItemKind(kind)], decision)
}
