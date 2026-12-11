package focus

import (
	"context"
	"strings"
	"time"

	"github.com/vrooli/api-core/schedule"
)

type Service interface {
	Current(context.Context) (Session, bool, error)
	Start(context.Context, StartInput) (Session, error)
	Transition(context.Context, TransitionInput) (Session, error)
	SaveNote(context.Context, string, string) (SessionNote, error)
	ListNotes(context.Context, string) ([]SessionNote, error)
	RecordPauseEvent(context.Context, string, string) (PauseEvent, error)
	ListPauseEvents(context.Context, string) ([]PauseEvent, error)
	RecordActual(context.Context, RecordActualInput) (Actual, error)
	ListUnconfirmedSessions(context.Context, string) ([]Session, error)
	ListActuals(context.Context, string) ([]Actual, error)
	ListCorrections(context.Context, string, string, int) ([]Correction, error)
	CorrectActual(context.Context, CorrectActualInput) (Actual, error)
}

type service struct {
	repo  Repository
	clock schedule.Clock
}

func NewService(repo Repository, clock schedule.Clock) Service {
	return &service{repo: repo, clock: clock}
}

func (s *service) Current(ctx context.Context) (Session, bool, error) {
	session, found, err := s.repo.Current(ctx)
	return observedSession(session, s.clock.Now()), found, err
}

func (s *service) Start(ctx context.Context, in StartInput) (Session, error) {
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		return Session{}, ErrInvalidFocus{"title", "required"}
	}
	in.Mode = strings.TrimSpace(in.Mode)
	if in.Mode == "" {
		in.Mode = ModeOpen
	}
	if err := validateTimer(&in); err != nil {
		return Session{}, err
	}
	if in.ReviewAfterSeconds == 0 {
		in.ReviewAfterSeconds = DefaultActualReviewSeconds
	}
	if in.ReviewAfterSeconds < 1 || in.ReviewAfterSeconds > 24*3600 {
		return Session{}, ErrInvalidFocus{"review_after_seconds", "must be between 1 and 86400"}
	}
	now := s.clock.Now().UTC().Truncate(time.Second)
	session := Session{WorkItemID: strings.TrimSpace(in.WorkItemID), Title: in.Title, Mode: in.Mode, State: StateRunning,
		StartedAt: now, Revision: 1, WorkSeconds: in.WorkSeconds, BreakSeconds: in.BreakSeconds, CycleCount: in.CycleCount, Phase: PhaseWork, ReviewAfterSeconds: in.ReviewAfterSeconds}
	if in.Mode == ModePomodoro {
		session.CycleIndex = 1
	}
	if in.Mode == ModeUntimed {
		session.Phase = PhaseUnclassified
	}
	openSegment(&session, now)
	saved, err := s.repo.Create(ctx, session, strings.TrimSpace(in.IdempotencyKey))
	return observedSession(saved, now), err
}

func validateTimer(in *StartInput) error {
	switch in.Mode {
	case ModeTimed:
		if in.WorkSeconds == 0 {
			in.WorkSeconds = 45 * 60
		}
		if in.BreakSeconds != 0 || in.CycleCount != 0 {
			return ErrInvalidFocus{"mode", "break and cycle settings require Pomodoro mode"}
		}
	case ModePomodoro:
		if in.WorkSeconds == 0 {
			in.WorkSeconds = 25 * 60
		}
		if in.BreakSeconds == 0 {
			in.BreakSeconds = 5 * 60
		}
		if in.CycleCount == 0 {
			in.CycleCount = 4
		}
		if in.BreakSeconds < 1 || in.BreakSeconds > 3600 || in.CycleCount < 1 || in.CycleCount > 24 {
			return ErrInvalidFocus{"pomodoro", "requires breaks of 1 to 3600 seconds and 1 to 24 cycles"}
		}
	case ModeOpen, ModeUntimed:
		if in.WorkSeconds != 0 || in.BreakSeconds != 0 || in.CycleCount != 0 {
			return ErrInvalidFocus{"mode", "timer settings require Countdown or Pomodoro mode"}
		}
		return nil
	default:
		return ErrInvalidFocus{"mode", "must be open, pomodoro, timed, or untimed"}
	}
	if in.WorkSeconds < 1 || in.WorkSeconds > 8*3600 {
		return ErrInvalidFocus{"work_seconds", "must be between 1 and 28800"}
	}
	return nil
}

func (s *service) Transition(ctx context.Context, in TransitionInput) (Session, error) {
	in.SessionID = strings.TrimSpace(in.SessionID)
	in.IdempotencyKey = strings.TrimSpace(in.IdempotencyKey)
	in.PauseReason = strings.TrimSpace(in.PauseReason)
	if in.SessionID == "" || in.ExpectedRevision <= 0 {
		return Session{}, ErrInvalidFocus{"transition", "requires a session id and positive expected revision"}
	}
	if in.PauseReason != "" && (in.Action != ActionPause || !validPauseReason(in.PauseReason)) {
		return Session{}, ErrInvalidFocus{"pause_reason", "choose interrupted, blocked, distracted, rest, or other when pausing"}
	}
	now := s.clock.Now().UTC().Truncate(time.Second)
	saved, err := s.repo.ApplyTransition(ctx, in, now)
	return observedSession(saved, now), err
}

func (s *service) SaveNote(ctx context.Context, sessionID, note string) (SessionNote, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return SessionNote{}, ErrInvalidFocus{"session_id", "required"}
	}
	note = strings.TrimSpace(note)
	if note == "" {
		return SessionNote{}, ErrInvalidFocus{"note", "required"}
	}
	if len([]rune(note)) > 2000 {
		return SessionNote{}, ErrInvalidFocus{"note", "must be 2000 characters or fewer"}
	}
	session, err := s.repo.Get(ctx, sessionID)
	if err != nil {
		return SessionNote{}, err
	}
	if session.State != StateEnded {
		return SessionNote{}, ErrInvalidFocus{"session_id", "notes are available after ending the session"}
	}
	return s.repo.SaveNote(ctx, SessionNote{SessionID: sessionID, LocalDate: session.StartedAt.In(s.clock.Now().Location()).Format("2006-01-02"), Note: note, UpdatedAt: s.clock.Now().UTC()})
}

func (s *service) ListNotes(ctx context.Context, localDate string) ([]SessionNote, error) {
	if localDate != "" {
		if _, err := time.ParseInLocation("2006-01-02", localDate, s.clock.Now().Location()); err != nil {
			return nil, ErrInvalidFocus{"local_date", "must be YYYY-MM-DD"}
		}
	}
	return s.repo.ListNotes(ctx, localDate)
}

func (s *service) RecordPauseEvent(ctx context.Context, sessionID, reason string) (PauseEvent, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return PauseEvent{}, ErrInvalidFocus{"session_id", "required"}
	}
	reason = strings.TrimSpace(reason)
	if !validPauseReason(reason) {
		return PauseEvent{}, ErrInvalidFocus{"reason", "must be interrupted, blocked, distracted, rest, or other"}
	}
	session, err := s.repo.Get(ctx, sessionID)
	if err != nil {
		return PauseEvent{}, err
	}
	if session.State != StatePaused {
		return PauseEvent{}, ErrInvalidFocus{"session_id", "pause reason requires a paused session"}
	}
	now := s.clock.Now().UTC()
	return s.repo.RecordPauseEvent(ctx, PauseEvent{SessionID: sessionID, LocalDate: now.In(s.clock.Now().Location()).Format("2006-01-02"), Reason: reason, RecordedAt: now})
}

func (s *service) ListPauseEvents(ctx context.Context, localDate string) ([]PauseEvent, error) {
	if localDate != "" {
		if _, err := time.ParseInLocation("2006-01-02", localDate, s.clock.Now().Location()); err != nil {
			return nil, ErrInvalidFocus{"local_date", "must be YYYY-MM-DD"}
		}
	}
	return s.repo.ListPauseEvents(ctx, localDate)
}

func (s *service) RecordActual(ctx context.Context, in RecordActualInput) (Actual, error) {
	in.Title = strings.TrimSpace(in.Title)
	in.WorkItemID = strings.TrimSpace(in.WorkItemID)
	in.SessionID = strings.TrimSpace(in.SessionID)
	in.Note = strings.TrimSpace(in.Note)
	in.IdempotencyKey = strings.TrimSpace(in.IdempotencyKey)
	in.Certainty = strings.TrimSpace(in.Certainty)
	if in.Certainty == "" {
		in.Certainty = "user_reported_approximate"
	}
	if in.Attribution == "" {
		in.Attribution = ActualExclusive
	}
	if in.Title == "" && in.Attribution != ActualReplaceSession {
		return Actual{}, ErrInvalidFocus{"title", "required"}
	}
	if in.ReportedMinutes < 0 || (in.ReportedMinutes == 0 && in.Attribution != ActualReplaceSession) {
		return Actual{}, ErrInvalidFocus{"reported_minutes", "must be positive unless removing attributed session effort"}
	}
	if in.Certainty != "timed_observed" && in.Certainty != "user_reported_approximate" {
		return Actual{}, ErrInvalidFocus{"certainty", "must be timed_observed or user_reported_approximate"}
	}
	if _, err := time.ParseInLocation("2006-01-02", in.LocalDate, s.clock.Now().Location()); err != nil {
		return Actual{}, ErrInvalidFocus{"local_date", "must be YYYY-MM-DD"}
	}
	if (in.IntervalStart == nil) != (in.IntervalEnd == nil) {
		return Actual{}, ErrInvalidFocus{"interval", "provide both start and end, or omit both"}
	}
	if in.IntervalStart != nil && (!in.IntervalEnd.After(*in.IntervalStart) || in.ReportedMinutes > maxSeconds(in.IntervalEnd.Sub(*in.IntervalStart))/60) {
		return Actual{}, ErrInvalidFocus{"interval", "must contain the reported active minutes"}
	}
	switch in.Attribution {
	case ActualExclusive:
		if in.SessionID != "" {
			return Actual{}, ErrInvalidFocus{"session_id", "choose how the report relates to the session"}
		}
	case ActualReplaceSession:
		if in.SessionID == "" || in.ExpectedSessionRevision <= 0 {
			return Actual{}, ErrInvalidFocus{"session_id", "a replacement requires the session and its expected revision"}
		}
	case ActualDuplicate, ActualNonexclusive:
	default:
		return Actual{}, ErrInvalidFocus{"overlap_resolution", "must be replace_session, duplicate, or nonexclusive"}
	}
	actual := Actual{WorkItemID: in.WorkItemID, Title: in.Title, LocalDate: in.LocalDate, AllocationID: strings.TrimSpace(in.AllocationID),
		ReportedMinutes: in.ReportedMinutes, Certainty: in.Certainty, Note: in.Note, CreatedAt: s.clock.Now().UTC(), Revision: 1,
		SessionID: in.SessionID, Attribution: in.Attribution, IntervalStart: in.IntervalStart, IntervalEnd: in.IntervalEnd}
	return s.repo.CreateActual(ctx, actual, in)
}

func (s *service) ListUnconfirmedSessions(ctx context.Context, localDate string) ([]Session, error) {
	if localDate != "" {
		if _, err := time.Parse("2006-01-02", localDate); err != nil {
			return nil, ErrInvalidFocus{"local_date", "must be YYYY-MM-DD"}
		}
	}
	return s.repo.ListUnconfirmedSessions(ctx, localDate)
}

func (s *service) ListActuals(ctx context.Context, localDate string) ([]Actual, error) {
	if localDate != "" {
		if _, err := time.ParseInLocation("2006-01-02", localDate, s.clock.Now().Location()); err != nil {
			return nil, ErrInvalidFocus{"local_date", "must be YYYY-MM-DD"}
		}
	}
	return s.repo.ListActuals(ctx, localDate)
}

func (s *service) ListCorrections(ctx context.Context, actualID, localDate string, limit int) ([]Correction, error) {
	if localDate != "" {
		if _, err := time.ParseInLocation("2006-01-02", localDate, s.clock.Now().Location()); err != nil {
			return nil, ErrInvalidFocus{"local_date", "must be YYYY-MM-DD"}
		}
	}
	if limit <= 0 {
		limit = 100
	}
	if limit > 100 {
		limit = 100
	}
	return s.repo.ListCorrections(ctx, strings.TrimSpace(actualID), localDate, limit)
}

func (s *service) CorrectActual(ctx context.Context, in CorrectActualInput) (Actual, error) {
	if in.ID == "" || in.ReportedMinutes < 0 || in.ExpectedRevision <= 0 {
		return Actual{}, ErrInvalidFocus{"actual", "id, expected revision and a nonnegative minute count are required"}
	}
	certainty := strings.TrimSpace(in.Certainty)
	if certainty == "" {
		certainty = "user_reported_approximate"
	}
	if certainty != "timed_observed" && certainty != "user_reported_approximate" {
		return Actual{}, ErrInvalidFocus{"certainty", "must be timed_observed or user_reported_approximate"}
	}
	return s.repo.CorrectActual(ctx, Actual{ID: in.ID, ReportedMinutes: in.ReportedMinutes, Certainty: certainty, Note: strings.TrimSpace(in.Note)}, in)
}

func validPauseReason(reason string) bool {
	switch reason {
	case PauseInterrupted, PauseBlocked, PauseDistracted, PauseRest, PauseOther:
		return true
	default:
		return false
	}
}

func maxSeconds(duration time.Duration) int64 {
	if duration <= 0 {
		return 0
	}
	return int64(duration / time.Second)
}
