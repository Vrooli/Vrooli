package focus

import (
	"fmt"
	"time"
)

const (
	StateRunning        = "running"
	StatePaused         = "paused"
	StateEnded          = "ended"
	ModeOpen            = "open"
	ModePomodoro        = "pomodoro"
	ModeTimed           = "timed"
	ModeUntimed         = "untimed"
	PauseInterrupted    = "interrupted"
	PauseBlocked        = "blocked"
	PauseDistracted     = "distracted"
	PauseRest           = "rest"
	PauseOther          = "other"
	PhaseWork           = "work"
	PhaseBreak          = "break"
	PhaseAwaitingResume = "awaiting_resume"
	PhaseUnclassified   = "unclassified"
	ActionPause         = "pause"
	ActionResume        = "resume"
	ActionStartBreak    = "start_break"
	ActionEnd           = "end"
)

type Session struct {
	ID, WorkItemID, Title, Mode, State                string
	StartedAt, EndedAt                                time.Time
	ActiveStartedAt                                   *time.Time
	ActiveSeconds, WallSeconds                        int64
	Revision                                          int64
	WorkSeconds, BreakSeconds, CycleCount, CycleIndex int64
	Phase                                             string
	PhaseStartedAt                                    *time.Time
	PhaseElapsedSeconds                               int64
	ServerNow                                         time.Time
	ReviewAfterSeconds, UnconfirmedSeconds            int64
	NeedsActualReview                                 bool
}

type SessionNote struct {
	SessionID string    `json:"session_id"`
	LocalDate string    `json:"local_date"`
	Note      string    `json:"note"`
	UpdatedAt time.Time `json:"updated_at"`
}

type PauseEvent struct {
	ID         string    `json:"id"`
	SessionID  string    `json:"session_id"`
	LocalDate  string    `json:"local_date"`
	Reason     string    `json:"reason"`
	RecordedAt time.Time `json:"recorded_at"`
}

type Actual struct {
	ID, WorkItemID, Title, LocalDate, Certainty, Note, AllocationID string
	ReportedMinutes, Revision                                       int64
	CreatedAt                                                       time.Time
	IntervalStart, IntervalEnd                                      *time.Time
	Attribution, SessionID                                          string
}

type Correction struct {
	ID, ActualID, PreviousCertainty, NewCertainty, Reason string
	PreviousMinutes, NewMinutes                           int64
	CreatedAt                                             time.Time
}

type RecordActualInput struct {
	WorkItemID, Title, LocalDate, Certainty, Note, AllocationID string
	SessionID, Attribution, IdempotencyKey                      string
	IntervalStart, IntervalEnd                                  *time.Time
	ReportedMinutes, ExpectedSessionRevision                    int64
}

type CorrectActualInput struct {
	ID, Certainty, Note, IdempotencyKey string
	ReportedMinutes                     int64
	ExpectedRevision                    int64
}

type StartInput struct {
	WorkItemID, Title, Mode, IdempotencyKey                   string
	WorkSeconds, BreakSeconds, CycleCount, ReviewAfterSeconds int64
}

type TransitionInput struct {
	SessionID, Action, IdempotencyKey, PauseReason string
	ExpectedRevision                               int64
}

type ErrInvalidFocus struct{ Field, Reason string }

func (e ErrInvalidFocus) Error() string { return fmt.Sprintf("%s: %s", e.Field, e.Reason) }

type ErrSessionNotFound struct{ ID string }

func (e ErrSessionNotFound) Error() string { return fmt.Sprintf("focus session %q not found", e.ID) }

type ErrSessionConflict struct{ Reason string }

func (e ErrSessionConflict) Error() string {
	return fmt.Sprintf("focus session conflict: %s", e.Reason)
}

type ErrInvalidTransition struct{ State, Action string }

func (e ErrInvalidTransition) Error() string {
	return fmt.Sprintf("cannot %s a %s session", e.Action, e.State)
}

type ErrRevisionConflict struct{ ID string }

func (e ErrRevisionConflict) Error() string {
	return fmt.Sprintf("focus session %q changed; refresh before retrying", e.ID)
}

type ErrActualNotFound struct{ ID string }

func (e ErrActualNotFound) Error() string { return fmt.Sprintf("actual %q not found", e.ID) }

const (
	DefaultActualReviewSeconds = 3 * 60 * 60
	ActualExclusive            = "exclusive"
	ActualReplaceSession       = "replace_session"
	ActualDuplicate            = "duplicate"
	ActualNonexclusive         = "nonexclusive"
)

type OverlapCandidate struct {
	SessionID string
	Revision  int64
}

type ErrActualOverlap struct {
	Sessions []OverlapCandidate
}

func (e ErrActualOverlap) Error() string {
	return "this interval overlaps recorded activity; choose session replacement, duplicate, or nonexclusive"
}
