package calendar

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

const civilDayLayout = "2006-01-02"

// An older binary can still read a range proposal's legacy header. Make its
// one-day validation reject these previews, rather than letting it count
// every placement against the first day's availability.
const rangeProposalLegacyDigest = "requires-range-proposal-validation"

type proposalHorizonDay struct {
	date        string
	schedule    *daySchedule
	freeMinutes int
	digest      string
}

func (r *sqliteRepository) proposalHorizon(ctx context.Context, tx *sql.Tx, owner string, in SchedulePreviewInput) ([]proposalHorizonDay, error) {
	first, err := time.Parse(civilDayLayout, in.LocalDate)
	if err != nil {
		return nil, ErrInvalidAllocation{"local_date", "must be YYYY-MM-DD"}
	}
	count := max(1, in.HorizonDays)
	horizon := make([]proposalHorizonDay, 0, count)
	for index := range count {
		date := first.AddDate(0, 0, index).Format(civilDayLayout)
		schedule, err := r.buildDaySchedule(ctx, tx, owner, date, "", nil, nil)
		if err != nil {
			return nil, err
		}
		horizon = append(horizon, proposalHorizonDay{date: date, schedule: &schedule, freeMinutes: schedule.breathingRoom(), digest: proposalDayDigest(schedule)})
	}
	return horizon, nil
}

func findHorizonPlacement(horizon []proposalHorizonDay, placement ProposedPlacement, requested, remaining int, release time.Time) ProposedPlacement {
	duration := min(remaining, 90)
	if duration <= 0 {
		placement.Reason = "There is no unassigned effort with a known estimate."
		return placement
	}
	for index := range horizon {
		day := &horizon[index]
		start := 0
		if index == 0 {
			start = requested
		}
		if len(horizon) > 1 && duration > day.freeMinutes {
			continue
		}
		state, start, reason := previewPlacementAfter(*day.schedule, day.date, start, duration, remaining, true, release)
		placement.Reason = reason
		if state != "feasible" {
			continue
		}
		placement.State, placement.LocalDate, placement.StartMinutes, placement.DurationMinutes = state, day.date, start, duration
		if index > 0 {
			placement.Reason = "First feasible session on a later day in the proposal range."
		}
		day.schedule.reserve(Allocation{StartMinutes: start, DurationMinutes: duration})
		day.freeMinutes -= duration
		return placement
	}
	if len(horizon) > 1 {
		end := horizon[len(horizon)-1]
		if release.In(end.schedule.location).Format(civilDayLayout) > end.date {
			placement.Reason = fmt.Sprintf("A prerequisite releases after this proposal ends on %s.", end.date)
		} else {
			placement.Reason = fmt.Sprintf("No feasible %d-minute session found through %s.", duration, end.date)
		}
	}
	return placement
}

func recordScheduleHorizon(ctx context.Context, tx *sql.Tx, proposalID string, horizon []proposalHorizonDay) error {
	digest := horizon[0].digest
	if len(horizon) > 1 {
		digest = rangeProposalLegacyDigest
	}
	if err := insertProposalDayDigest(ctx, tx, proposalID, digest); err != nil {
		return err
	}
	if len(horizon) == 1 {
		return nil
	}
	for _, day := range horizon {
		if _, err := tx.ExecContext(ctx, `INSERT INTO calendar_schedule_proposal_days(proposal_id,local_date,constraint_digest) VALUES(?,?,?)`, proposalID, day.date, day.digest); err != nil {
			return err
		}
	}
	return nil
}

func loadScheduleHorizonDigests(ctx context.Context, tx *sql.Tx, proposalID string) ([]proposalHorizonDay, error) {
	rows, err := tx.QueryContext(ctx, `SELECT local_date,constraint_digest FROM calendar_schedule_proposal_days WHERE proposal_id=? ORDER BY local_date`, proposalID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var days []proposalHorizonDay
	for rows.Next() {
		var day proposalHorizonDay
		if err := rows.Scan(&day.date, &day.digest); err != nil {
			return nil, err
		}
		days = append(days, day)
	}
	return days, rows.Err()
}

func (r *sqliteRepository) checkScheduleHorizon(ctx context.Context, tx *sql.Tx, proposalID, originalDate string) (map[string]*daySchedule, error) {
	horizon, err := loadScheduleHorizonDigests(ctx, tx, proposalID)
	if err != nil {
		return nil, err
	}
	if len(horizon) == 0 {
		day, err := r.daySchedule(ctx, tx, originalDate, "")
		if err != nil {
			return nil, err
		}
		if err = checkProposalDay(ctx, tx, proposalID, originalDate, day); err != nil {
			return nil, err
		}
		return map[string]*daySchedule{originalDate: &day}, nil
	}
	days := make(map[string]*daySchedule, len(horizon))
	for _, snapshot := range horizon {
		day, err := r.daySchedule(ctx, tx, snapshot.date, "")
		if err != nil {
			return nil, err
		}
		if proposalDayDigest(day) != snapshot.digest {
			return nil, ErrStaleProposalConstraints{snapshot.date}
		}
		days[snapshot.date] = &day
	}
	return days, nil
}
