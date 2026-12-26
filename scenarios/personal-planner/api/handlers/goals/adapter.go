package goals

import (
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/goals"
	g "personal-planner/internal/goals"
)

func toProto(x g.Goal) *v.Goal {
	goal := &v.Goal{Id: x.ID, Title: x.Title, Purpose: x.Purpose, Status: x.Status, ProgressMethod: x.ProgressMethod, TargetBasisPoints: x.TargetBasisPoints,
		Revision: x.Revision, TargetDate: x.TargetDate, CreatedAtUnixSeconds: x.CreatedAt, UpdatedAtUnixSeconds: x.UpdatedAt,
		PaceMinutesPerWeek: x.PaceMinutesPerWeek, ColorToken: x.ColorToken, DoneMinutes: x.DoneMinutes, TotalMinutes: x.TotalMinutes,
		CompletedDate: x.CompletedDate, Lesson: x.Lesson}
	if x.Measure != nil {
		goal.Measure = &v.GoalMeasure{Unit: x.Measure.Unit, TargetAmountMinor: x.Measure.TargetAmountMinor, CurrencyCode: x.Measure.CurrencyCode, Basis: x.Measure.Basis, Recurrence: x.Measure.Recurrence, Period: x.Measure.Period}
		goal.ProgressState = "unknown"
	} else {
		goal.ProgressBasisPoints = &x.ProgressBasisPoints
	}
	if days, ok := x.FinishVarianceDays(); ok {
		goal.FinishVarianceDays = &days
	}
	return goal
}

func outlookToProto(x g.Outlook) *v.GoalOutlook {
	out := &v.GoalOutlook{GoalId: x.GoalID, Basis: x.Basis, State: x.State, PaceMinutesPerWeek: x.PaceMinutesPerWeek,
		RemainingMinutes: x.RemainingMinutes, UnestimatedWorkCount: x.UnestimatedWorkCount, WeeksRemaining: x.WeeksRemaining,
		LikelyFinish: x.LikelyFinish, CautiousFinish: x.CautiousFinish, TargetDate: x.TargetDate, DaysEarly: x.DaysEarly,
		CautiousAfterTarget: x.CautiousAfterTarget, CautiousPaceBasisPoints: x.CautiousPaceBasisPoints, WeekMinutes: x.WeekMinutes,
		WeekFinishedCount: x.WeekFinishedCount, WeekStartLocalDate: x.WeekStartLocalDate, RemainingMilestones: x.RemainingMilestones,
		AsOfLocalDate: x.AsOfLocalDate}
	for _, m := range x.Moves {
		out.Moves = append(out.Moves, &v.GoalOutlookMove{LocalDate: m.LocalDate, Reason: m.Reason, Subject: m.Subject, ShiftDays: m.ShiftDays,
			PreviousFinish: m.PreviousFinish, Finish: m.Finish, PreviousMinutes: m.PreviousMinutes, Minutes: m.Minutes,
			PreviousTargetDate: m.PreviousTargetDate, TargetDate: m.TargetDate})
	}
	return out
}

func targetChangeToProto(x g.TargetDateHistory) *v.GoalTargetDateChange {
	return &v.GoalTargetDateChange{GoalId: x.GoalID, PreviousTargetDate: x.PreviousTargetDate, TargetDate: x.TargetDate, Reason: x.Reason, ChangedAt: x.ChangedAt, Revision: x.Revision}
}
