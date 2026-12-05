package focus

import "time"

func observedSession(session Session, now time.Time) Session {
	session.ServerNow = now
	session.NeedsActualReview = session.UnconfirmedSeconds > 0 || session.State == "needs_review"
	if session.State == StateRunning && session.Phase == PhaseWork && session.PhaseStartedAt != nil && session.ReviewAfterSeconds > 0 &&
		maxSeconds(segmentEnd(session, now).Sub(*session.PhaseStartedAt)) > session.ReviewAfterSeconds {
		session.NeedsActualReview = true
	}
	if readyForResume(session, now) {
		session.Phase = PhaseAwaitingResume
	}
	return session
}

func readyForResume(s Session, now time.Time) bool {
	return s.State == StateRunning && s.Phase == PhaseBreak && s.PhaseStartedAt != nil &&
		maxSeconds(now.Sub(*s.PhaseStartedAt)) >= s.BreakSeconds
}

func openSegment(s *Session, now time.Time) {
	s.PhaseStartedAt = &now
	s.ActiveStartedAt = nil
	if s.Phase == PhaseWork {
		s.ActiveStartedAt = &now
	}
}

func segmentEnd(s Session, now time.Time) time.Time {
	start := *s.PhaseStartedAt
	if now.Before(start) {
		return start
	}
	duration, bounded := s.phaseDuration()
	if !bounded {
		return now
	}
	cap := start.Add(duration)
	if now.After(cap) {
		return cap
	}
	return now
}

type segmentClosure struct {
	Kind       string
	Start, End time.Time
}

func changeSession(current Session, in TransitionInput, now time.Time) (Session, *segmentClosure, error) {
	if current.Revision != in.ExpectedRevision {
		return Session{}, nil, ErrRevisionConflict{current.ID}
	}
	lastTransition := current.StartedAt.Add(time.Duration(current.WallSeconds) * time.Second)
	if now.Before(lastTransition) {
		now = lastTransition
	}
	if current.PhaseStartedAt != nil && now.Before(*current.PhaseStartedAt) {
		now = *current.PhaseStartedAt
	}
	// Phase dates are observations. A backward time correction must not
	// decrease this session's already persisted wall time.
	current.WallSeconds = max(current.WallSeconds, maxSeconds(now.Sub(current.StartedAt)))
	var closure *segmentClosure
	if current.PhaseStartedAt != nil {
		end := segmentEnd(current, now)
		closure = &segmentClosure{Kind: current.Phase, Start: *current.PhaseStartedAt, End: end}
	}
	next := current
	// The session's state and phase are independent. In particular a running
	// session on break has no active work interval.
	if in.Action == ActionResume {
		switch {
		case readyForResume(current, now):
			next.Phase, next.PhaseElapsedSeconds = PhaseWork, 0
			next.CycleIndex++
		case current.State != StatePaused || current.Phase == PhaseBreak:
			return Session{}, nil, ErrInvalidTransition{current.State, ActionResume}
		case current.WorkSeconds > 0 && current.PhaseElapsedSeconds >= current.WorkSeconds:
			return Session{}, nil, ErrInvalidTransition{"elapsed work interval", ActionResume}
		}
		next.State = StateRunning
		openSegment(&next, now)
		return next, closure, nil
	}

	if closure != nil && closure.Kind == PhaseWork {
		elapsed := maxSeconds(closure.End.Sub(closure.Start))
		next.ActiveSeconds += elapsed
		next.PhaseElapsedSeconds += elapsed
	}
	next.PhaseStartedAt, next.ActiveStartedAt = nil, nil
	switch in.Action {
	case ActionPause:
		if current.State != StateRunning || current.Phase == PhaseBreak {
			return Session{}, nil, ErrInvalidTransition{current.State, ActionPause}
		}
		next.State = StatePaused
	case ActionStartBreak:
		if current.Mode != ModePomodoro || current.CycleIndex < 1 || current.CycleIndex >= current.CycleCount || current.Phase != PhaseWork || (current.State != StateRunning && current.State != StatePaused) {
			return Session{}, nil, ErrInvalidTransition{current.State, ActionStartBreak}
		}
		next.State, next.Phase, next.PhaseElapsedSeconds = StateRunning, PhaseBreak, 0
		openSegment(&next, now)
	case ActionEnd:
		if current.State != StateRunning && current.State != StatePaused {
			return Session{}, nil, ErrInvalidTransition{current.State, ActionEnd}
		}
		next.State, next.EndedAt = StateEnded, now
	default:
		return Session{}, nil, ErrInvalidFocus{"action", "unsupported focus transition"}
	}
	return next, closure, nil
}
