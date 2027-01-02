package calendar

import (
	"context"
	"fmt"
	"personal-planner/internal/placement"
	"time"
)

// maxRangeDays bounds range reads (a month view plus its leading and
// trailing weeks fits comfortably).
const maxRangeDays = 62

// minFreeIntervalMinutes is the shortest gap offered as free time.
const minFreeIntervalMinutes = 15

type MinuteInterval struct{ Start, End int }

type DayCapacity struct {
	LocalDate                                string
	WholeDay                                 CapacityTotals
	RemainingToday                           *CapacityTotals
	WorkingWindows, FreeIntervals            []MinuteInterval
	CountedBusyMinutes, UncountedBusyMinutes int
	OverByMinutes                            int
	DayOff                                   bool
}

type DayCapacityRange struct {
	Timezone, ExternalFreshness string
	Days                        []DayCapacity
}

// civilRange validates an inclusive civil-date range and returns its dates.
func civilRange(start, end string) ([]string, error) {
	first, err := time.Parse(time.DateOnly, start)
	if err != nil {
		return nil, ErrInvalidAllocation{"start_local_date", "must be YYYY-MM-DD"}
	}
	last, err := time.Parse(time.DateOnly, end)
	if err != nil || last.Before(first) {
		return nil, ErrInvalidAllocation{"end_local_date", "must be a YYYY-MM-DD date on or after the start"}
	}
	days := int(last.Sub(first).Hours()/24) + 1
	if days > maxRangeDays {
		return nil, ErrInvalidAllocation{"date_range", fmt.Sprintf("must span at most %d days", maxRangeDays)}
	}
	dates := make([]string, 0, days)
	for day := first; !day.After(last); day = day.AddDate(0, 0, 1) {
		dates = append(dates, day.Format(time.DateOnly))
	}
	return dates, nil
}

func (r *sqliteRepository) ListDayCapacity(ctx context.Context, start, end string) (DayCapacityRange, error) {
	dates, err := civilRange(start, end)
	if err != nil {
		return DayCapacityRange{}, err
	}
	out := DayCapacityRange{Days: make([]DayCapacity, 0, len(dates))}
	now := r.clock.Now()
	for _, date := range dates {
		day, err := r.daySchedule(ctx, r.db, date, "")
		if err != nil {
			return DayCapacityRange{}, err
		}
		out.Timezone = day.location.String()
		out.ExternalFreshness = mergeFreshness(out.ExternalFreshness, day.external.freshness)
		capacity := day.dayCapacity(date)
		if localNow := now.In(day.location); date == localNow.Format(civilDayLayout) {
			remaining := day.remaining(elapsedMinutes(date, localNow)).capacityTotals()
			capacity.RemainingToday = &remaining
		}
		out.Days = append(out.Days, capacity)
	}
	return out, nil
}

// mergeFreshness keeps the least reassuring freshness across days.
func mergeFreshness(current, next string) string {
	rank := map[string]int{"": 0, "fresh": 1, "stale": 2, "disconnected": 3}
	if rank[next] > rank[current] {
		return next
	}
	return current
}

func (d daySchedule) dayCapacity(date string) DayCapacity {
	totals := d.capacityTotals()
	return DayCapacity{
		LocalDate: date, WholeDay: totals,
		WorkingWindows:       minuteIntervals(d.unprotected),
		FreeIntervals:        minuteIntervals(d.freeIntervals(minFreeIntervalMinutes)),
		CountedBusyMinutes:   totals.FixedBusyMinutes,
		UncountedBusyMinutes: intersectionMinutes(d.uncounted, d.unprotected),
		OverByMinutes:        max(0, totals.PlannedOccupancyMinutes-totals.AllocatableBudgetMinutes),
		DayOff:               len(d.availability) == 0,
	}
}

// freeIntervals is working time not taken by counted busy time or timed
// work, keeping gaps of at least minimum minutes.
func (d daySchedule) freeIntervals(minimum int) []capacityInterval {
	var out []capacityInterval
	for _, gap := range placement.Subtract(d.windows, d.occupied) {
		if gap.End-gap.Start >= minimum {
			out = append(out, gap)
		}
	}
	return out
}

func minuteIntervals(items []capacityInterval) []MinuteInterval {
	out := make([]MinuteInterval, 0, len(items))
	for _, item := range placement.Merge(items) {
		out = append(out, MinuteInterval{item.Start, item.End})
	}
	return out
}
