package focus

import (
	"time"

	focusv1 "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/focus"
	"personal-planner/internal/focus"
)

func domainToProto(session focus.Session) *focusv1.FocusSession {
	return &focusv1.FocusSession{
		Id: session.ID, WorkItemId: session.WorkItemID, Title: session.Title,
		Mode: session.Mode, State: session.State, StartedAtUnixSeconds: session.StartedAt.Unix(),
		ActiveStartedAtUnixSeconds: activeStartedUnix(session.ActiveStartedAt),
		EndedAtUnixSeconds:         activeStartedUnix(&session.EndedAt), ActiveSeconds: session.ActiveSeconds,
		WallSeconds: session.WallSeconds, Revision: session.Revision,
		WorkSeconds: session.WorkSeconds, BreakSeconds: session.BreakSeconds, CycleCount: session.CycleCount, CycleIndex: session.CycleIndex,
		Phase: session.Phase, PhaseStartedAtUnixSeconds: activeStartedUnix(session.PhaseStartedAt), PhaseElapsedSeconds: session.PhaseElapsedSeconds,
		ServerNowUnixSeconds: session.ServerNow.Unix(), NeedsActualReview: session.NeedsActualReview, UnconfirmedSeconds: session.UnconfirmedSeconds, ReviewAfterSeconds: session.ReviewAfterSeconds,
	}
}

func activeStartedUnix(value *time.Time) int64 {
	if value == nil || value.IsZero() {
		return 0
	}
	return value.Unix()
}

func actualToProto(actual focus.Actual) *focusv1.Actual {
	return &focusv1.Actual{Id: actual.ID, WorkItemId: actual.WorkItemID, Title: actual.Title, LocalDate: actual.LocalDate, ReportedMinutes: actual.ReportedMinutes, Certainty: actual.Certainty, Note: actual.Note, CreatedAtUnixSeconds: actual.CreatedAt.Unix(), Revision: actual.Revision,
		SessionId: actual.SessionID, OverlapResolution: actual.Attribution, IntervalStartUnixSeconds: activeStartedUnix(actual.IntervalStart),
		IntervalEndUnixSeconds: activeStartedUnix(actual.IntervalEnd)}
}

func optionalTime(unix int64) *time.Time {
	if unix == 0 {
		return nil
	}
	at := time.Unix(unix, 0).UTC()
	return &at
}
