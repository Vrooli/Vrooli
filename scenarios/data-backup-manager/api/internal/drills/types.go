package drills

import (
	"fmt"
	"time"
)

type Status string

const (
	StatusRequested Status = "requested"
	StatusRunning   Status = "running"
	StatusVerified  Status = "verified"
	StatusFailed    Status = "failed"
	// StatusNotTested ended without a result. It says nothing about whether the
	// backup is good; Error says why there is none.
	StatusNotTested Status = "not_tested"
)

type Drill struct {
	ID                 string
	PlanID             string
	TargetID           string
	DestinationID      string
	SnapshotID         string
	RestoreID          string
	Status             Status
	Scheduled          bool
	Error              string
	NextAction         string
	RequestedAt        time.Time
	StartedAt          time.Time
	FinishedAt         time.Time
	IdempotencyKey     string
	NotificationState  NotificationState
	NotificationSentAt time.Time
	RetiredAt          time.Time
	RetirementReason   string
}

type DrillPage struct {
	Drills        []Drill
	NextPageToken string
}

type NotificationState string

const (
	NotificationNone      NotificationState = ""
	NotificationPending   NotificationState = "pending"
	NotificationSent      NotificationState = "sent"
	NotificationUntracked NotificationState = "not_replayed"
)

type Plan struct {
	ID             string
	TargetIDs      []string
	DestinationIDs []string
	Enabled        bool
	DrillSchedule  string
}

type Snapshot struct {
	ID          string
	CompletedAt time.Time
}

type Restore struct {
	ID     string
	Status string
	Error  string
	// Limit is how long it may run once its turn has come.
	Limit time.Duration
	// CutOff is set on a failed restore that was ended without a result.
	CutOff bool
	// Interrupted is set when that was because the server stopped or a backup
	// came first. The next try need not wait for the plan's next date.
	Interrupted bool
	// NoRoom is set when backups came first every time: this copy can't be
	// tested in the time between them.
	NoRoom bool
}

// ErrNotTestable says why a copy can't be tested at all. Nothing was started.
type ErrNotTestable struct{ Why string }

func (e ErrNotTestable) Error() string { return e.Why }

type Preview struct {
	Eligible      bool
	PlanID        string
	TargetID      string
	DestinationID string
	SnapshotID    string
	Warnings      []string
	Reason        string
}

type ErrNotFound struct{ ID string }

func (e ErrNotFound) Error() string { return fmt.Sprintf("drill %q not found", e.ID) }

type ErrInvalid struct {
	Field  string
	Reason string
}

func (e ErrInvalid) Error() string { return fmt.Sprintf("%s: %s", e.Field, e.Reason) }

type ErrAlreadyActive struct{ ID string }

func (e ErrAlreadyActive) Error() string { return fmt.Sprintf("drill already active: %s", e.ID) }
