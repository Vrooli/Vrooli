// Package requests is the Time Requests contract: any registered app asks
// for some of the owner's time ("45 minutes of meal prep by Friday, ideally
// in the evening") and the planner fits it into free time. The app reads
// where its requests stand; Planner never calls it back. Requests that need
// the owner become flexible work items (origin "<app>:<external id>") the
// placer places like the owner's own; requests that do not are placed beside
// them without taking time. See docs/operations/TIME-REQUESTS.md.
package requests

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/vrooli/api-core/database"

	"personal-planner/internal/apps"
	"personal-planner/internal/placement"
)

// Input is one upsert from an app.
type Input struct {
	ExternalID, SourceRevision, Title, Note string
	// OpenRoute is where the owner continues in the app: an in-app path or
	// an absolute http(s) address.
	OpenRoute string
	Kind      string
	// Minutes 0 uses the kind's default length.
	Minutes               int
	EarliestDate, DueDate string
	Preferred             []Window
	NeedsMe               *bool
	Hint                  string
	NotBefore, NotAfter   int
}

// Reminds reports whether Planner itself will reach the owner about app's
// placed requests in the workspace db (review.AppRemindersCovered). It is the
// one rule behind a view's PlannerReminds; nil means Planner never reminds.
// Use the same Reminds for every store and placer of an installation, or
// request revisions churn as their answer flips.
type Reminds func(ctx context.Context, db database.SQLExecutor, app string) (bool, error)

// Window is a soft time-of-day preference (stored as JSON).
type Window struct {
	Weekdays    []int   `json:"weekdays,omitempty"`
	StartMinute int     `json:"start"`
	EndMinute   int     `json:"end"`
	Strength    float64 `json:"strength"`
}

func (w Window) placement() placement.Window {
	return placement.Window{Weekdays: w.Weekdays, StartMinute: w.StartMinute, EndMinute: w.EndMinute, Strength: w.Strength}
}

// Request states, as apps see them.
const (
	StatePlaced      = "placed"
	StateWaiting     = "waiting_for_owner"
	StateUnplaceable = "unplaceable"
	StateDeclined    = "declined"
	StateDone        = "done"
	StateWithdrawn   = "withdrawn"
)

// Owner policies per app; "" means the owner has not chosen.
const (
	PolicyAuto = apps.PlaceAuto
	PolicyAsk  = apps.PlaceAsk
	PolicyOff  = "off"
)

// Block is one placed stretch of a request.
type Block struct {
	LocalDate            string
	StartMinute, Minutes int
	// Pinned blocks were placed or moved by the owner.
	Pinned bool
}

// View is where one request stands.
type View struct {
	ID, AppID, ExternalID, SourceRevision string
	Title, Note, Kind, OpenRoute          string
	Minutes                               int
	State                                 string
	Blocks                                []Block
	// PlannerReminds is true when Planner reminds the owner at the placed
	// time; otherwise the app sends its own reminder if it wants one.
	PlannerReminds bool
	NeedsMe        bool
	DueDate        string
	// UnfitReason explains a late or unplaceable request in the owner's words.
	UnfitReason string
	WorkItemID  string
	Revision    int64
	UpdatedAt   time.Time
}

// AppView is one registered app with the owner's policy.
type AppView struct {
	apps.App
	// Policy is the owner's choice ("" when none); Effective is what applies.
	Policy, Effective string
	OpenRequests      int
}

// ErrInvalid refuses a malformed request.
type ErrInvalid struct{ Field, Reason string }

func (e ErrInvalid) Error() string { return fmt.Sprintf("%s: %s", e.Field, e.Reason) }

var (
	// ErrNotFound is an unknown request.
	ErrNotFound = errors.New("time request not found")
	// ErrUnknownApp is a caller that is not a registered requesting app.
	ErrUnknownApp = errors.New("this app is not registered to request time")
	// ErrNotWaiting refuses an owner decision on a request that is not waiting.
	ErrNotWaiting = errors.New("this request is not waiting for you")
)
