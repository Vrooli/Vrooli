package review

import (
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/review"
	"personal-planner/internal/estimates"
	r "personal-planner/internal/review"
)

func toProto(x r.DailySummary) *v.DailySummary {
	return &v.DailySummary{
		FocusMinutes: x.FocusMinutes, LoggedMinutes: x.LoggedMinutes, OverPlanMinutes: x.OverPlanMinutes, ClosedAt: x.ClosedAt, DayState: x.DayState,
		LocalDate: x.LocalDate, PlannedMinutes: x.PlannedMinutes, RecordedActiveMinutes: x.RecordedActiveMinutes,
		FocusSessionCount: x.FocusSessionCount, ActiveGoalCount: x.ActiveGoalCount,
		UnrecordedMinutes: x.UnrecordedMinutes, CoverageNote: x.CoverageNote,
		Coverage: &v.DailyCoverage{
			UnconfirmedSecondsOnDay:                    x.UnconfirmedSecondsOnDay,
			UnconfirmedSecondsFromSessionsStartedOnDay: x.UnconfirmedSecondsFromSessionsStartedOnDay,
		},
	}
}

func weeklyToProto(x r.WeeklySummary) *v.WeeklySummary {
	out := &v.WeeklySummary{WeekStartLocalDate: x.WeekStartLocalDate, PlannedMinutes: x.PlannedMinutes, RecordedActiveMinutes: x.RecordedActiveMinutes, FocusSessionCount: x.FocusSessionCount, ActiveGoalCount: x.ActiveGoalCount, CoverageNote: x.CoverageNote,
		FocusMinutes: x.FocusMinutes, LoggedMinutes: x.LoggedMinutes, PlanDoneBasisPoints: x.PlanDoneBasisPoints, AverageRecordedMinutesPerDay: x.AverageRecordedMinutesPerDay,
		OverPlanDayCount: x.OverPlanDayCount, UnattributedMinutes: x.UnattributedMinutes}
	for _, day := range x.Days {
		out.Days = append(out.Days, toProto(day))
	}
	for _, g := range x.GoalTime {
		out.GoalTime = append(out.GoalTime, &v.GoalTime{GoalId: g.GoalID, Title: g.Title, ColorToken: g.ColorToken, Minutes: g.Minutes, FinishedCount: g.FinishedCount,
			PaceMinutesPerWeek: g.PaceMinutesPerWeek, OutlookState: g.OutlookState, DaysEarly: g.DaysEarly})
	}
	for _, k := range x.UnlinkedTime {
		out.UnlinkedTime = append(out.UnlinkedTime, &v.KindTime{Kind: k.Kind, Minutes: k.Minutes})
	}
	return out
}

func reflectionToProto(x r.ReviewReflection) *v.ReviewReflection {
	return &v.ReviewReflection{LocalDate: x.LocalDate, Text: x.Text, UpdatedAt: x.UpdatedAt}
}

func ratiosToProto(report estimates.Report, offer *estimates.PaddingKind) *v.ListEstimateRatiosResponse {
	out := &v.ListEstimateRatiosResponse{StartDate: report.StartDate, EndDate: report.EndDate, ToleranceBasisPoints: estimates.ToleranceBasisPoints,
		SampleCount: int32(report.SampleCount), WithinBasisPoints: report.WithinBasisPoints}
	for _, x := range report.Ratios {
		out.Ratios = append(out.Ratios, &v.EstimateRatio{WorkItemId: x.WorkItemID, Title: x.Title, Kind: x.Kind, LocalDate: x.LocalDate,
			EstimateMinutes: x.EstimateMinutes, ActualMinutes: x.ActualMinutes, Ratio: x.Ratio})
	}
	for _, k := range report.Kinds {
		out.Kinds = append(out.Kinds, &v.EstimateKindSummary{Kind: k.Kind, Count: int32(k.Count), MedianRatio: k.Median, LowerQuartileRatio: k.Q1,
			UpperQuartileRatio: k.Q3, WithinBasisPoints: k.WithinBasisPoints, EnoughEvidence: k.EnoughEvidence})
	}
	for _, w := range report.Weeks {
		out.Weeks = append(out.Weeks, &v.EstimateWeek{WeekStartLocalDate: w.WeekStart, SampleCount: int32(w.SampleCount), WithinBasisPoints: w.WithinBasisPoints})
	}
	if offer != nil {
		out.Offer = paddingKindToProto(*offer)
	}
	return out
}

func paddingKindToProto(k estimates.PaddingKind) *v.EstimatePaddingKind {
	return &v.EstimatePaddingKind{Kind: k.Kind, Enabled: k.Enabled, MultiplierBasisPoints: k.MultiplierBasisPoints, SampleCount: int32(k.SampleCount), EnoughEvidence: k.EnoughEvidence,
		OfferDismissed: k.OfferDismissed}
}

func paddingToProto(p estimates.Padding) *v.EstimatePadding {
	out := &v.EstimatePadding{Revision: p.Revision}
	for _, k := range p.Kinds {
		out.Kinds = append(out.Kinds, paddingKindToProto(k))
	}
	return out
}

func prioritiesToProto(p r.WeeklyPriorities) *v.WeeklyPriorities {
	out := &v.WeeklyPriorities{WeekStartLocalDate: p.WeekStart, Revision: p.Revision}
	for _, item := range p.Items {
		out.Items = append(out.Items, &v.WeeklyPriority{Kind: item.Kind, Id: item.ID, Title: item.Title})
	}
	return out
}
