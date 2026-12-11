package focus

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/vrooli/api-core/database"
)

// CurrentBoundary returns the owner record and next timer boundary without
// advancing a timer or starting a new phase.
func CurrentBoundary(ctx context.Context, db database.SQLExecutor) (Session, time.Time, error) {
	session, err := scanSession(db.QueryRowContext(ctx, sessionSelect+`WHERE s.state='running' ORDER BY s.started_at DESC,s.id LIMIT 1`))
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, time.Time{}, nil
	}
	if err != nil || session.PhaseStartedAt == nil {
		return session, time.Time{}, err
	}
	seconds, bounded := session.phaseDuration()
	if !bounded {
		return session, time.Time{}, nil
	}
	return session, session.PhaseStartedAt.Add(seconds), nil
}

func (session Session) phaseDuration() (time.Duration, bool) {
	switch {
	case session.Phase == PhaseBreak:
		return time.Duration(session.BreakSeconds) * time.Second, true
	case session.Phase == PhaseWork && session.WorkSeconds > 0:
		return time.Duration(max(0, session.WorkSeconds-session.PhaseElapsedSeconds)) * time.Second, true
	default:
		return 0, false
	}
}
