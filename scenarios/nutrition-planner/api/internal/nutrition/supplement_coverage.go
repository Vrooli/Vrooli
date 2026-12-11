package nutrition

import (
	"context"
	"time"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/supplement"
)

func (s CoverageService) activeSupplementIntakes(ctx context.Context, workspace, from, to string) (map[string][]supplement.Intake, error) {
	byDate := map[string][]supplement.Intake{}
	if s.SupplementIntakes == nil {
		return byDate, nil
	}
	items, err := s.SupplementIntakes.List(ctx, workspace, from, to)
	if err != nil {
		return nil, err
	}
	replaced := make(map[string]bool, len(items))
	for _, item := range items {
		replaced[item.CorrectionOf] = true
	}
	for _, item := range items {
		if !replaced[item.ID] {
			byDate[item.Date] = append(byDate[item.Date], item)
		}
	}
	return byDate, nil
}

func (r *coverageRead) supplementCoverage(day time.Time, current, localTime string, schedules []supplement.Schedule, intakes []supplement.Intake) (planned, recorded, expected []contributor, err error) {
	type occurrence struct{ scheduleID, localTime string }
	consumed := make(map[occurrence]bool, len(intakes))
	for _, item := range intakes {
		fact, err := r.supplementFact(item.ProductRevisionID, "Recorded supplement", item.Quantity, item.Unit)
		if err != nil {
			return nil, nil, nil, err
		}
		if fact.product != nil {
			fact.product.entry.ScheduledLocalTime = item.ScheduledLocalTime
		}
		recorded = append(recorded, fact)
		expected = append(expected, fact)
		consumed[occurrence{item.ScheduleID, item.ScheduledLocalTime}] = true
	}
	date := day.Format(LocalDateLayout)
	for _, schedule := range schedules {
		if !supplement.AppliesOn(schedule, day) {
			continue
		}
		for _, at := range supplement.OccurrenceTimes(schedule.LocalTimes) {
			label := "Scheduled supplement"
			if at != "" {
				label += " · " + at
			}
			fact, err := r.supplementFact(schedule.ProductRevisionID, label, schedule.Dose, schedule.DoseUnit)
			if err != nil {
				return nil, nil, nil, err
			}
			if fact.product != nil {
				fact.product.entry.Scheduled = true
				fact.product.entry.ScheduledLocalTime = at
			}
			planned = append(planned, fact)
			if consumed[occurrence{schedule.ID, at}] {
				continue
			}
			if date < current || date == current && at != "" && localTime != "" && at < localTime {
				expected = append(expected, contributor{label: label, gap: "past dose has no linked intake record"})
				continue
			}
			expected = append(expected, fact)
		}
	}
	return planned, recorded, expected, nil
}

func (r *coverageRead) supplementFact(ref, label string, quantity decimalx.Decimal, unit string) (contributor, error) {
	id, revision, ok := supplement.CatalogPin(ref)
	if !ok {
		return contributor{label: label, gap: "product is not linked to a catalog revision"}, nil
	}
	result, err := r.food(id, revision, label, quantity, unit)
	result.limited = true
	return result, err
}
