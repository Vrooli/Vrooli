package calendar

import (
	"context"
	"fmt"
	"time"

	"personal-planner/internal/workdeps"

	"github.com/vrooli/api-core/database"
)

type ErrPlacementDependency struct{ Reason string }

func (e ErrPlacementDependency) Error() string { return e.Reason }

func placementReadiness(ctx context.Context, db database.SQLExecutor, workID string) (time.Time, string, error) {
	edges, err := workdeps.Read(ctx, db, workID)
	if err != nil {
		return time.Time{}, "", err
	}
	after, reason := workdeps.AuthoritativeReadiness(edges)
	return after, reason, nil
}

func placementInstant(date string, minute int, zone *time.Location) time.Time {
	day, _ := time.ParseInLocation("2006-01-02", date, zone)
	return time.Date(day.Year(), day.Month(), day.Day(), minute/60, minute%60, 0, 0, zone)
}

func checkPlacementReadiness(ctx context.Context, db database.SQLExecutor, day daySchedule, a Allocation) error {
	after, reason, err := placementReadiness(ctx, db, a.WorkItemID)
	if err != nil {
		return err
	}
	if reason != "" {
		return ErrPlacementDependency{reason}
	}
	start := a.StartMinutes
	if a.Dated {
		start = 0
	}
	if !after.IsZero() && placementInstant(a.LocalDate, start, day.location).Before(after) {
		return ErrPlacementDependency{fmt.Sprintf("A prerequisite releases at %s.", after.In(day.location).Format(time.RFC3339))}
	}
	return nil
}

func previewReadyPlacement(ctx context.Context, db database.SQLExecutor, day daySchedule, date, id string, requested, duration, remaining int, known bool) (string, int, string, error) {
	after, reason, err := placementReadiness(ctx, db, id)
	if err != nil {
		return "", 0, "", err
	}
	if reason != "" {
		return "blocked", requested, reason, nil
	}
	state, start, explanation := previewPlacementAfter(day, date, requested, duration, remaining, known, after)
	return state, start, explanation, nil
}

func previewPlacementAfter(day daySchedule, date string, requested, duration, remaining int, known bool, after time.Time) (string, int, string) {
	first := requested
	if !after.IsZero() {
		if after.In(day.location).Format("2006-01-02") > date {
			return "blocked", requested, fmt.Sprintf("A prerequisite releases at %s.", after.In(day.location).Format(time.RFC3339))
		}
		for first < 1440 && placementInstant(date, first, day.location).Before(after) {
			first += 15
		}
		if first >= 1440 {
			return "blocked", requested, fmt.Sprintf("A prerequisite releases at %s.", after.In(day.location).Format(time.RFC3339))
		}
	}
	state, start, explanation := previewPlacement(day, first, duration, remaining, known)
	if state == "feasible" && first != requested {
		explanation = "First feasible session after the prerequisite releases."
	}
	return state, start, explanation
}
