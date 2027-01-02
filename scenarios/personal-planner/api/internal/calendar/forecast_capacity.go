package calendar

import (
	"context"
	"personal-planner/internal/placement"
	"sort"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
)

// AvailabilityDraft applies only to a caller's hypothetical calendar read.
type AvailabilityDraft struct {
	StartMinute, EndMinute int
	Protected              bool
}

type ForecastReservation struct {
	Allocation
	Feasible bool
}

type ForecastDay struct {
	Date, Timezone, ProviderFreshness                               string
	AvailableMinutes, FreeMinutes, FixedFreeMinutes, ReserveMinutes int
	Reservations                                                    []ForecastReservation
}

// ReadForecastDay uses the same accepted work, protection, and busy rules as
// placement. The caller supplies an executor from its read snapshot.
func ReadForecastDay(ctx context.Context, db database.SQLExecutor, clock schedule.Clock, date string, draft *AvailabilityDraft) (ForecastDay, error) {
	return ReadForecastDayForOwner(ctx, db, clock, eventOwnerSubject(ctx), date, draft)
}

// ReadForecastDayForOwner takes the verified storage owner supplied by the
// caller that opened the private workspace. It does not infer ownership from
// a viewer's request principal.
func ReadForecastDayForOwner(ctx context.Context, db database.SQLExecutor, clock schedule.Clock, owner, date string, draft *AvailabilityDraft) (ForecastDay, error) {
	r := sqliteRepository{clock: clock}
	day, err := r.buildDaySchedule(ctx, db, owner, date, "", draft, nil)
	if err != nil {
		return ForecastDay{}, err
	}
	day = day.remaining(elapsedMinutes(date, clock.Now().In(day.location)))
	fixed := day
	fixed.occupied, fixed.timed, fixed.dated = nil, 0, 0
	result := ForecastDay{Date: date, Timezone: day.location.String(), ProviderFreshness: day.external.freshness,
		AvailableMinutes: day.available, FreeMinutes: day.breathingRoom(), FixedFreeMinutes: fixed.breathingRoom(), ReserveMinutes: day.reserveMinutes}
	// A fixed block appearing after acceptance can invalidate a reservation.
	// Accepted intervals remain reserved while conflict resolution is pending.
	// Hours do not: the owner may reserve time outside them.
	taken := day.fixedBusy()
	for _, allocation := range day.allocations {
		start, end := allocation.StartMinutes, allocation.StartMinutes+allocation.DurationMinutes+allocation.SetupMinutes
		feasible := allocation.Dated || start >= 0 && end <= 1440 && !placement.Overlaps(taken, start, end)
		result.Reservations = append(result.Reservations, ForecastReservation{Allocation: allocation, Feasible: feasible})
		if feasible && !allocation.Dated {
			taken = append(taken, capacityInterval{Start: start, End: end})
		}
	}
	sort.SliceStable(result.Reservations, func(i, j int) bool { return !result.Reservations[i].Dated && result.Reservations[j].Dated })
	return result, nil
}

func (d daySchedule) remaining(elapsed int) daySchedule {
	elapsedWindow := []capacityInterval{{Start: 0, End: elapsed}}
	remaining := d
	remaining.availability = placement.Subtract(d.availability, elapsedWindow)
	remaining.unprotected = placement.Subtract(d.unprotected, elapsedWindow)
	remaining.windows = placement.Subtract(d.windows, elapsedWindow)
	remaining.allocations, remaining.occupied = nil, nil
	remaining.timed, remaining.dated, remaining.elapsedOccupied = 0, 0, 0
	for _, allocation := range d.allocations {
		if allocation.Dated {
			if allocation.WorkCompleted {
				continue
			}
		} else {
			// Report elapsed accepted time; the remaining windows already
			// exclude it. An elapsed reservation does not establish progress.
			setupEnd := allocation.StartMinutes + allocation.SetupMinutes
			end := setupEnd + allocation.DurationMinutes
			remaining.elapsedOccupied += max(0, min(elapsed, end)-allocation.StartMinutes)
			if end <= elapsed {
				continue
			}
			allocation.DurationMinutes = end - max(setupEnd, elapsed)
			allocation.SetupMinutes = max(0, setupEnd-max(elapsed, allocation.StartMinutes))
			allocation.StartMinutes = max(allocation.StartMinutes, elapsed)
		}
		remaining.allocations = append(remaining.allocations, allocation)
		remaining.reserve(allocation)
	}
	remaining.applyBudget()
	return remaining
}

func elapsedMinutes(date string, now time.Time) int {
	today := now.Format(civilDayLayout)
	switch {
	case date < today:
		return 1440
	case date > today:
		return 0
	default:
		elapsed := now.Hour()*60 + now.Minute()
		if now.Second() != 0 || now.Nanosecond() != 0 {
			elapsed++
		}
		return elapsed
	}
}

// ReadLaterReservationEffort reports accepted demand outside the modeled
// horizon without expanding distant calendar weeks.
func ReadLaterReservationEffort(ctx context.Context, db database.SQLExecutor, lastDate string) (map[string]int64, error) {
	rows, err := db.QueryContext(ctx, `SELECT work_item_id,SUM(duration_minutes) FROM calendar_allocations
		WHERE local_date>? AND state='accepted' GROUP BY work_item_id`, lastDate)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]int64)
	for rows.Next() {
		var id string
		var duration int64
		if err := rows.Scan(&id, &duration); err != nil {
			return nil, err
		}
		out[id] = duration
	}
	return out, rows.Err()
}
