// Package kept keeps one folder for a number of days, because its original is
// about to go, and gives it back.
//
// A copy counts as kept only after it was restored to scratch and compared
// with the original's own hashes, so whoever deletes the original can rely on
// that one word.
package kept

import (
	"fmt"
	"time"

	"github.com/vrooli/api-core/folders"
)

type State string

const (
	Copying  State = "copying"
	Checking State = "checking"
	Kept     State = "kept"
	Failed   State = "failed"
	// Ending copies are past their day and still have to leave their
	// destination, which may be unplugged.
	Ending State = "ending"
	Gone   State = "gone"
)

// ReasonNoDestination joins the reasons a folder cannot be carried.
const (
	ReasonNoDestination folders.Reason = "no_destination"
	ReasonDestination   folders.Reason = "destination"
)

type Copy struct {
	ID, Key, Name, Folder string
	Days                  int
	State                 State
	Reason                folders.Reason
	Detail                string
	Description           folders.Description
	LeftOut               int64
	DestinationID         string
	DestinationName       string
	SnapshotID            string
	CreatedAt             time.Time
	VerifiedAt, KeepUntil time.Time
}

type RestoreState string

const (
	Working       RestoreState = "working"
	Restored      RestoreState = "restored"
	RestoreFailed RestoreState = "failed"
)

type Restore struct {
	ID, Key, CopyID, To   string
	State                 RestoreState
	Reason                folders.Reason
	Detail                string
	CreatedAt, FinishedAt time.Time
}

// Room is whether a folder of some size could be kept now, and where.
type Room struct {
	Usable          bool
	Reason          folders.Reason
	DestinationID   string
	DestinationName string
	Needs, Has      int64
}

type ErrInvalid struct{ Field, Why string }

func (e ErrInvalid) Error() string { return fmt.Sprintf("%s: %s", e.Field, e.Why) }

type ErrNotFound struct{ ID string }

func (e ErrNotFound) Error() string { return fmt.Sprintf("kept copy or restore %q is not known", e.ID) }

// ErrNotKept refuses to restore, or let go of, a copy in the wrong state.
type ErrNotKept struct {
	ID    string
	State State
}

func (e ErrNotKept) Error() string { return fmt.Sprintf("copy %s is %s, not kept", e.ID, e.State) }

// ErrInUse refuses to let go of a copy that is being restored.
type ErrInUse struct{ ID string }

func (e ErrInUse) Error() string { return fmt.Sprintf("copy %s is being restored", e.ID) }
