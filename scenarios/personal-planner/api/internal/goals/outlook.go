package goals

import (
	"math"
	"sort"
	"time"

	"personal-planner/internal/estimates"
)

// Outlook states and bases.
const (
	OutlookOnTrack  = "on_track"
	OutlookAtRisk   = "at_risk"
	OutlookNoTarget = "no_target"
	OutlookUnknown  = "unknown"
	OutlookFinished = "finished"

	BasisHours      = "hours"
	BasisMilestones = "milestones"
	BasisNone       = "none"
)

// Cautious pace model: slower weeks deliver the lower quartile of the share
// of pace achieved in completed weeks, within [min, max]. Until three weeks
// of evidence exist, slower weeks deliver the default share.
const (
	DefaultCautiousShareBP = 7500
	MinCautiousShareBP     = 4000
	MaxCautiousShareBP     = 9000
	minCautiousWeeks       = 3
	// Moves smaller than this many minutes of work are noise, not a reason.
	minMoveMinutes = 15
	maxMoves       = 20
)

type (
	// LinkedWork is one work item linked to the goal (work_items.goal_id).
	LinkedWork struct {
		ID, Title, Status                  string
		CreatedDate, CompletedDate         string
		OriginalEstimate, Estimate, Actual int64
		// ActualSinceEstimate is the actual minutes recorded after the last
		// re-estimate (all of them when never re-estimated).
		ActualSinceEstimate int64
	}
	EstimateChange struct {
		WorkItemID, LocalDate string
		Previous, New         int64
	}
	PaceChange struct {
		LocalDate         string
		Previous, Minutes int64
	}
	OutlookMilestone struct {
		Title, DueDate, CompletedDate, Status string
	}
	// OutlookInput is everything the engine needs; it does no I/O.
	OutlookInput struct {
		Goal            Goal
		CreatedDate     string
		Today           time.Time
		WeekStart       time.Weekday
		PaceOverride    *int64
		Work            []LinkedWork
		EstimateChanges []EstimateChange
		PaceChanges     []PaceChange
		TargetChanges   []TargetDateHistory
		Milestones      []OutlookMilestone
		// WeeklyMinutes maps a week's first date to recorded minutes on linked work.
		WeeklyMinutes map[string]int64
		WithMoves     bool
	}
	Outlook struct {
		GoalID, Basis, State                     string
		PaceMinutesPerWeek, RemainingMinutes     int64
		UnestimatedWorkCount                     int64
		WeeksRemaining                           float64
		LikelyFinish, CautiousFinish, TargetDate string
		DaysEarly                                int64
		CautiousAfterTarget                      bool
		CautiousPaceBasisPoints                  int64
		WeekMinutes, WeekFinishedCount           int64
		WeekStartLocalDate, AsOfLocalDate        string
		RemainingMilestones                      int64
		Moves                                    []OutlookMove
	}
	OutlookMove struct {
		LocalDate, Reason, Subject     string
		ShiftDays                      float64
		PreviousFinish, Finish         string
		PreviousMinutes, Minutes       int64
		PreviousTargetDate, TargetDate string
	}
)

func isOpen(status string) bool {
	switch status {
	case "complete", "cancelled", "archived", "source_released":
		return false
	}
	return true
}

func countsTowardGoal(status string) bool { return status != "cancelled" && status != "archived" }

// BuildOutlook computes a goal's landing from its linked work, pace and
// milestones. Hours goals land at today + remaining/pace weeks; milestone
// goals land at their completion rate.
func BuildOutlook(in OutlookInput) Outlook {
	today := civil(in.Today)
	weekStart := estimates.WeekStartOf(today, in.WeekStart)
	out := Outlook{GoalID: in.Goal.ID, TargetDate: in.Goal.TargetDate, AsOfLocalDate: date(today),
		WeekStartLocalDate: date(weekStart), PaceMinutesPerWeek: in.Goal.PaceMinutesPerWeek,
		WeekMinutes: in.WeeklyMinutes[date(weekStart)], CautiousPaceBasisPoints: DefaultCautiousShareBP}
	if in.PaceOverride != nil {
		out.PaceMinutesPerWeek = *in.PaceOverride
	}
	open := 0
	for _, w := range in.Work {
		if isOpen(w.Status) {
			open++
			if w.Estimate <= 0 && w.OriginalEstimate <= 0 {
				out.UnestimatedWorkCount++
			}
			out.RemainingMinutes += max(0, w.Estimate-w.ActualSinceEstimate)
		} else if w.Status == "complete" && w.CompletedDate >= out.WeekStartLocalDate {
			out.WeekFinishedCount++
		}
	}
	for _, m := range in.Milestones {
		if m.Status != MilestoneDone {
			out.RemainingMilestones++
		}
	}
	switch {
	case in.Goal.Status == StatusComplete:
		out.Basis, out.State = BasisNone, OutlookFinished
		out.LikelyFinish, out.CautiousFinish = in.Goal.CompletedDate, in.Goal.CompletedDate
		return out
	case out.RemainingMinutes > 0 && out.PaceMinutesPerWeek > 0:
		out.Basis = BasisHours
		out.CautiousPaceBasisPoints = cautiousShare(in, weekStart)
		weeks := float64(out.RemainingMinutes) / float64(out.PaceMinutesPerWeek)
		out.WeeksRemaining = math.Round(weeks*10) / 10
		out.LikelyFinish = date(today.AddDate(0, 0, int(math.Ceil(weeks*7))))
		out.CautiousFinish = date(today.AddDate(0, 0, int(math.Ceil(weeks*7*10000/float64(out.CautiousPaceBasisPoints)))))
	case in.Goal.ProgressMethod == ProgressMilestones && out.RemainingMilestones > 0:
		out.Basis = BasisMilestones
		likely, cautious, ok := milestoneLanding(in, today)
		if !ok {
			out.State = OutlookUnknown
			return withMoves(out, in, today)
		}
		out.LikelyFinish, out.CautiousFinish = date(likely), date(cautious)
		out.WeeksRemaining = math.Round(likely.Sub(today).Hours()/24/7*10) / 10
	default:
		out.Basis, out.State = BasisNone, OutlookUnknown
		if open == 0 && len(in.Work) > 0 && in.Goal.ProgressMethod == ProgressHours {
			out.State = OutlookFinished
		}
		return withMoves(out, in, today)
	}
	out.State = OutlookNoTarget
	if target, err := time.Parse(time.DateOnly, out.TargetDate); err == nil {
		likely, _ := time.Parse(time.DateOnly, out.LikelyFinish)
		out.DaysEarly = int64(math.Round(target.Sub(likely).Hours() / 24))
		out.CautiousAfterTarget = out.CautiousFinish > out.TargetDate
		out.State = OutlookOnTrack
		if out.DaysEarly < 0 {
			out.State = OutlookAtRisk
		}
	}
	return withMoves(out, in, today)
}

// cautiousShare is the lower quartile of the achieved share of pace in
// completed weeks since the current pace was set.
func cautiousShare(in OutlookInput, currentWeek time.Time) int64 {
	pace := in.Goal.PaceMinutesPerWeek
	if pace <= 0 {
		return DefaultCautiousShareBP
	}
	since := in.CreatedDate
	for _, change := range in.PaceChanges {
		since = max(since, change.LocalDate)
	}
	first, err := time.Parse(time.DateOnly, since)
	if err != nil {
		return DefaultCautiousShareBP
	}
	// Only whole weeks after the pace took effect are evidence.
	var shares []float64
	for week := estimates.WeekStartOf(first, in.WeekStart).AddDate(0, 0, 7); week.Before(currentWeek); week = week.AddDate(0, 0, 7) {
		shares = append(shares, float64(in.WeeklyMinutes[date(week)])/float64(pace))
	}
	if len(shares) < minCautiousWeeks {
		return DefaultCautiousShareBP
	}
	sort.Float64s(shares)
	q := shares[int(math.Floor(0.25*float64(len(shares)-1)))]
	return min(max(int64(math.Round(q*10000)), MinCautiousShareBP), MaxCautiousShareBP)
}

// milestoneLanding projects open milestones at the observed completion rate;
// with none finished yet it uses the latest open due date as the plan.
func milestoneLanding(in OutlookInput, today time.Time) (time.Time, time.Time, bool) {
	done := 0
	latestDue := ""
	for _, m := range in.Milestones {
		if m.Status == MilestoneDone {
			done++
		} else {
			latestDue = max(latestDue, m.DueDate)
		}
	}
	remaining := len(in.Milestones) - done
	created, err := time.Parse(time.DateOnly, in.CreatedDate)
	if done > 0 && err == nil {
		perMilestone := math.Max(1, today.Sub(created).Hours()/24/float64(done))
		days := perMilestone * float64(remaining)
		return today.AddDate(0, 0, int(math.Ceil(days))), today.AddDate(0, 0, int(math.Ceil(days*10000/DefaultCautiousShareBP))), true
	}
	due, err := time.Parse(time.DateOnly, latestDue)
	if err != nil || due.Before(today) {
		return time.Time{}, time.Time{}, false
	}
	span := due.Sub(today).Hours() / 24
	return due, today.AddDate(0, 0, int(math.Ceil(span*10000/DefaultCautiousShareBP))), true
}

type rawMove struct {
	OutlookMove
	order         int
	workMinutes   int64
	explicitShift bool
}

// withMoves explains the likely finish as a chain of dated causes. Each
// cause shifts the landing by its minutes of work at the pace then in
// effect; walking back from today's likely finish gives each move's before
// and after dates, ending at the first forecast.
func withMoves(out Outlook, in OutlookInput, today time.Time) Outlook {
	if !in.WithMoves {
		return out
	}
	var moves []rawMove
	add := func(m OutlookMove, minutes int64) {
		moves = append(moves, rawMove{OutlookMove: m, order: len(moves), workMinutes: minutes})
	}
	created := in.CreatedDate
	estimateOf := map[string]int64{}
	for _, w := range in.Work {
		estimateOf[w.ID] = w.OriginalEstimate
		if w.CreatedDate > created && countsTowardGoal(w.Status) && w.OriginalEstimate >= minMoveMinutes {
			add(OutlookMove{LocalDate: w.CreatedDate, Reason: "scope_added", Subject: w.Title, Minutes: w.OriginalEstimate}, w.OriginalEstimate)
		}
	}
	titles := map[string]string{}
	for _, w := range in.Work {
		titles[w.ID] = w.Title
	}
	for _, change := range in.EstimateChanges {
		estimateOf[change.WorkItemID] = change.New
		delta := change.New - change.Previous
		if abs(delta) >= minMoveMinutes {
			add(OutlookMove{LocalDate: change.LocalDate, Reason: "estimate_changed", Subject: titles[change.WorkItemID], PreviousMinutes: change.Previous, Minutes: change.New}, delta)
		}
	}
	for _, w := range in.Work {
		if w.Status != "complete" || w.CompletedDate == "" {
			continue
		}
		delta := w.Actual - estimateOf[w.ID]
		reason := "finished_over"
		if delta < 0 {
			reason = "finished_under"
		}
		if abs(delta) >= minMoveMinutes {
			add(OutlookMove{LocalDate: w.CompletedDate, Reason: reason, Subject: w.Title, PreviousMinutes: estimateOf[w.ID], Minutes: w.Actual}, delta)
		}
	}
	pace := in.Goal.PaceMinutesPerWeek
	for _, change := range in.PaceChanges {
		m := OutlookMove{LocalDate: change.LocalDate, Reason: "pace_changed", PreviousMinutes: change.Previous, Minutes: change.Minutes}
		if change.Previous > 0 && change.Minutes > 0 && out.RemainingMinutes > 0 {
			m.ShiftDays = float64(out.RemainingMinutes) * 7 * (1/float64(change.Minutes) - 1/float64(change.Previous))
		}
		moves = append(moves, rawMove{OutlookMove: m, order: len(moves), explicitShift: true})
	}
	if pace > 0 {
		currentWeek := estimates.WeekStartOf(today, in.WeekStart)
		since := in.CreatedDate
		for _, change := range in.PaceChanges {
			if change.Minutes > 0 && change.Previous == 0 {
				since = max(since, change.LocalDate)
			}
		}
		if first, err := time.Parse(time.DateOnly, since); err == nil {
			for week := estimates.WeekStartOf(first, in.WeekStart).AddDate(0, 0, 7); week.Before(currentWeek); week = week.AddDate(0, 0, 7) {
				weekPace := paceOn(in, date(week))
				delivered := in.WeeklyMinutes[date(week)]
				delta := weekPace - delivered
				if weekPace <= 0 || abs(delta) < minMoveMinutes {
					continue
				}
				reason := "slow_week"
				if delta < 0 {
					reason = "fast_week"
				}
				add(OutlookMove{LocalDate: date(week.AddDate(0, 0, 6)), Reason: reason, PreviousMinutes: weekPace, Minutes: delivered}, delta)
			}
		}
	}
	for _, change := range in.TargetChanges {
		at, err := time.Parse(time.RFC3339Nano, change.ChangedAt)
		if err != nil {
			continue
		}
		moves = append(moves, rawMove{OutlookMove: OutlookMove{LocalDate: date(at.In(in.Today.Location())), Reason: "target_moved",
			PreviousTargetDate: change.PreviousTargetDate, TargetDate: change.TargetDate}, order: len(moves), explicitShift: true})
	}
	if out.Basis == BasisMilestones {
		for _, m := range in.Milestones {
			if m.Status != MilestoneDone || m.DueDate == "" || m.CompletedDate == "" {
				continue
			}
			due, err1 := time.Parse(time.DateOnly, m.DueDate)
			done, err2 := time.Parse(time.DateOnly, m.CompletedDate)
			if err1 != nil || err2 != nil || due.Equal(done) {
				continue
			}
			reason := "milestone_late"
			if done.Before(due) {
				reason = "milestone_early"
			}
			moves = append(moves, rawMove{OutlookMove: OutlookMove{LocalDate: m.CompletedDate, Reason: reason, Subject: m.Title,
				ShiftDays: done.Sub(due).Hours() / 24}, order: len(moves), explicitShift: true})
		}
	}
	for i := range moves {
		if moves[i].explicitShift {
			continue
		}
		if p := paceOn(in, moves[i].LocalDate); p > 0 {
			moves[i].ShiftDays = float64(moves[i].workMinutes) * 7 / float64(p)
		}
	}
	sort.SliceStable(moves, func(i, j int) bool {
		if moves[i].LocalDate != moves[j].LocalDate {
			return moves[i].LocalDate < moves[j].LocalDate
		}
		return moves[i].order < moves[j].order
	})
	likely, chained := time.Parse(time.DateOnly, out.LikelyFinish)
	offset := 0.0
	result := make([]OutlookMove, 0, len(moves)+1)
	for i := len(moves) - 1; i >= 0; i-- {
		m := moves[i].OutlookMove
		m.ShiftDays = math.Round(m.ShiftDays*10) / 10
		if chained == nil && m.Reason != "target_moved" {
			m.Finish = date(likely.AddDate(0, 0, -int(math.Round(offset))))
			offset += moves[i].ShiftDays
			m.PreviousFinish = date(likely.AddDate(0, 0, -int(math.Round(offset))))
		}
		if m.Reason == "target_moved" || math.Abs(m.ShiftDays) >= 0.5 || m.Reason == "pace_changed" {
			result = append(result, m)
		}
	}
	start := OutlookMove{LocalDate: created, Reason: "started"}
	if chained == nil {
		start.Finish = date(likely.AddDate(0, 0, -int(math.Round(offset))))
	}
	if len(result) >= maxMoves {
		result = result[:maxMoves-1]
	}
	out.Moves = append(result, start)
	return out
}

// paceOn is the pace in effect on a local date.
func paceOn(in OutlookInput, day string) int64 {
	pace := in.Goal.PaceMinutesPerWeek
	for i := len(in.PaceChanges) - 1; i >= 0; i-- {
		change := in.PaceChanges[i]
		if change.LocalDate > day {
			pace = change.Previous
		}
	}
	return pace
}

func civil(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func date(t time.Time) string { return t.Format(time.DateOnly) }

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
