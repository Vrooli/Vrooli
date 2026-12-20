package workspace

import (
	"errors"
	"fmt"
	"time"
)

const profileID = "default"

var ErrUnverifiedWorkspacePrincipal = errors.New("verified workspace principal required")

type Profile struct {
	ID        string
	Timezone  string
	WeekStart string
	// DailyCapacityMinutes is derived, never set: the longest day in the
	// effective weekly hours, 0 when every day is off (D2). It is stored only so
	// v1 backups and readers keep a consistent value.
	DailyCapacityMinutes int
	ReserveMinutes       int
	FocusSessionMinutes  int
	// DefaultFlexibleMinutes is the length the planner gives flexible work
	// that has no estimate.
	DefaultFlexibleMinutes int
	Revision               int64
	UpdatedAt              time.Time
}

// DefaultFlexibleMinutes applies until the owner chooses another length.
const DefaultFlexibleMinutes = 30

type UpdateInput struct {
	Timezone            string
	WeekStart           string
	ReserveMinutes      int
	FocusSessionMinutes int
	// DefaultFlexibleMinutes 0 keeps the current length.
	DefaultFlexibleMinutes int
	ExpectedRevision       int64
}

type ErrInvalidProfile struct{ Field, Reason string }

func (e ErrInvalidProfile) Error() string { return fmt.Sprintf("%s: %s", e.Field, e.Reason) }

type ErrRevisionConflict struct{}

func (ErrRevisionConflict) Error() string { return "planning profile changed; reload before updating" }

type AvailabilityWindow struct {
	ID, Timezone, EffectiveStartDate, EffectiveEndDate string
	Weekday, StartMinute, EndMinute, Priority          int
	Revision                                           int64
}

type AvailabilityException struct {
	ID, Date, Kind, Reason string
	StartMinute, EndMinute int
	Revision               int64
}

type Availability struct {
	Windows    []AvailabilityWindow
	Exceptions []AvailabilityException
	Revision   int64
	// DefaultHours is true while the owner has never saved hours and
	// Windows are DefaultWeeklyHours.
	DefaultHours bool
}

type AvailabilityInput struct {
	Windows          []AvailabilityWindow
	Exceptions       []AvailabilityException
	ExpectedRevision int64
}

type ErrInvalidAvailability struct{ Field, Reason string }

func (e ErrInvalidAvailability) Error() string { return fmt.Sprintf("%s: %s", e.Field, e.Reason) }
