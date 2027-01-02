package cooking

import (
	"context"
	"errors"
	"fmt"
	"time"
)

type Timer struct {
	ID                      string    `json:"id"`
	StepID                  string    `json:"step_id"`
	DurationSeconds         int64     `json:"duration_seconds"`
	OriginalDurationSeconds int64     `json:"original_duration_seconds,omitempty"`
	StartedAt               time.Time `json:"started_at"`
	PausedAt                time.Time `json:"paused_at,omitempty"`
	ExpiredAt               time.Time `json:"expired_at,omitzero"`
	ElapsedSeconds          int64     `json:"elapsed_seconds"`
}

func (t Timer) SameRun(other Timer) bool {
	return t.ID == other.ID && t.StepID == other.StepID && t.DurationSeconds == other.DurationSeconds &&
		t.ElapsedSeconds == other.ElapsedSeconds && t.StartedAt.Equal(other.StartedAt) && t.PausedAt.Equal(other.PausedAt)
}

// PersistExpiry records the deadline of a running timer once the server clock reaches it.
func (t *Timer) PersistExpiry(now time.Time) bool {
	if !t.ExpiredAt.IsZero() || !t.PausedAt.IsZero() || now.Before(t.StartedAt) {
		return false
	}
	remaining := max(0, t.DurationSeconds-t.ElapsedSeconds)
	if remaining > int64(now.Sub(t.StartedAt)/time.Second) {
		return false
	}
	t.ExpiredAt = t.StartedAt.Add(time.Duration(remaining) * time.Second)
	return true
}

type Session struct {
	ID, WorkspaceID, RecipeID, MethodID string
	RecipeRevision                      int64
	Scale                               string
	CurrentStepIndex                    int
	CompletedSteps                      []string
	Timers                              []Timer
	Status                              string
	ActualYield, YieldUnit              string
	Version                             int64
	StartedAt, UpdatedAt, FinishedAt    time.Time
}

type Repository interface {
	Create(context.Context, Session) (Session, error)
	Get(context.Context, string, string) (Session, error)
	List(context.Context, string) ([]Session, error)
	Save(context.Context, string, string, string, Session, int64) (Session, error)
}

type ErrNotFound struct{ ID string }

func (e ErrNotFound) Error() string { return fmt.Sprintf("cooking session %q not found", e.ID) }

type ErrConflict struct{ ID string }

func (e ErrConflict) Error() string {
	return fmt.Sprintf("cooking session %q changed or is already finished", e.ID)
}

var ErrInvalid = errors.New("invalid cooking session")
