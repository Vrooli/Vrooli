// Package inbox is the read model and triage command over everything that
// needs the owner's decision: work the planner could not place (or the owner
// put off), app time requests that asked first, and Portfolio changes to
// accepted plans. Work without a time, Portfolio actions and app requests
// that place automatically never wait here: the planner places them
// (internal/placement). Items are composed here with the decisions they
// allow; clients only render them. Work decisions live on work, request
// decisions on the request.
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
	KindWork ItemKind = "work"
	// KindSourceRequest is an app's time request waiting for the owner's yes
	// or no; the id is the request id.
	KindSourceRequest ItemKind = "source_request"
	// KindPortfolioChange is Portfolio moving or withdrawing something the
	// owner's plan follows; the id is the Portfolio ref.
	KindPortfolioChange ItemKind = "portfolio_change"
)

// AllKinds lists every item kind.
var AllKinds = []ItemKind{KindWork, KindSourceRequest, KindPortfolioChange}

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
	// ActionPlace lets the planner place it: yes to a request that asked
	// first, or Someday work handed back.
	ActionPlace Action = "place"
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
var AllActions = []Action{ActionPlace, ActionToday, ActionSchedule, ActionGoal, ActionSomeday, ActionDrop,
	ActionKeep, ActionRelease, ActionAccept, ActionMove}

// PlaceActions are the decisions on work waiting in the Inbox.
var PlaceActions = []Action{ActionToday, ActionSchedule, ActionGoal, ActionSomeday, ActionDrop}

// SomedayActions are the decisions on work put off to Someday.
var SomedayActions = []Action{ActionPlace, ActionToday, ActionSchedule, ActionGoal, ActionDrop}

// RequestActions are the owner's answers to an app's request.
var RequestActions = []Action{ActionPlace, ActionDrop}

type View string

const (
	ViewInbox   View = "inbox"
	ViewSomeday View = "someday"
)

// Source ids for items that are not app requests.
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
	// Change is set on Portfolio changes.
	Change *PortfolioChange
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
	ErrKeyConflict     = errors.New("the idempotency key is already bound to a different triage")
	ErrUndoUnavailable = errors.New("this decision can no longer be undone")
)

// legacyDecisions are the decisions earlier versions of the Inbox stored on
// items it no longer lists (Portfolio actions, Content Desk owner work, app
// requests, booked-time reviews). Workspace imports still carry them; the
// time requests that replaced those items adopt them (internal/requests).
var legacyDecisions = map[ItemKind][]string{
	"source_request":     {"someday", "dropped"},
	"owner_work":         {"someday", "dropped"},
	"portfolio_action":   {"someday", "dropped", "converted"},
	"reservation_review": {"kept"},
}

// ValidDecision reports whether a stored decision is one the Inbox writes
// for that kind of item; restores check it.
func ValidDecision(kind, decision string) bool {
	return slices.Contains(legacyDecisions[ItemKind(kind)], decision)
}
