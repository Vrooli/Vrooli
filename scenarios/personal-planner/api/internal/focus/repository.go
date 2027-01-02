package focus

import (
	"context"
	"time"
)

type Repository interface {
	Create(context.Context, Session, string) (Session, error)
	Current(context.Context) (Session, bool, error)
	Get(context.Context, string) (Session, error)
	ApplyTransition(context.Context, TransitionInput, time.Time) (Session, error)
	SaveNote(context.Context, SessionNote) (SessionNote, error)
	ListNotes(context.Context, string) ([]SessionNote, error)
	RecordPauseEvent(context.Context, PauseEvent) (PauseEvent, error)
	ListPauseEvents(context.Context, string) ([]PauseEvent, error)
	CreateActual(context.Context, Actual, RecordActualInput) (Actual, error)
	ListUnconfirmedSessions(context.Context, string) ([]Session, error)
	ListActuals(context.Context, string) ([]Actual, error)
	ListCorrections(context.Context, string, string, int) ([]Correction, error)
	CorrectActual(context.Context, Actual, CorrectActualInput) (Actual, error)
}
