package calendar

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"

	"personal-planner/internal/temporal"
	"personal-planner/internal/workdeps"
	"personal-planner/internal/workspace"
)

// daySchedule is one civil day's capacity. Capacity follows the day's own
// working hours; busy time from "just so I know" sources is kept apart in
// uncounted and never reduces it.
type daySchedule struct {
	allocations                                  []Allocation
	external                                     externalBusyResult
	native                                       []DayHold
	routines                                     []DayHold
	uncounted                                    []capacityInterval
	availability, unprotected, windows, occupied []capacityInterval
	configuredReserve, reserveMinutes            int
	available, timed, dated, elapsedOccupied     int
	location                                     *time.Location
}

func (r *sqliteRepository) ListToday(ctx context.Context, date string) (Today, error) {
	now := r.clock.Now()
	if date == "" {
		location := time.UTC
		owner := eventOwnerSubject(ctx)
		if owner != "" {
			var err error
			location, err = workspace.ReadTimezone(ctx, r.db, owner)
			if err != nil {
				return Today{}, err
			}
		}
		date = now.In(location).Format(civilDayLayout)
	}
	day, err := r.daySchedule(ctx, r.db, date, "")
	if err != nil {
		return Today{}, err
	}
	workIDs := make([]string, 0, len(day.allocations))
	for _, allocation := range day.allocations {
		if !allocation.WorkCompleted {
			workIDs = append(workIDs, allocation.WorkItemID)
		}
	}
	readiness, err := workdeps.ReadReadiness(ctx, r.db, workIDs)
	if err != nil {
		return Today{}, err
	}
	legacyPotential := intervalUnionMinutes(day.unprotected)
	today := Today{Allocations: day.allocations, WorkReadiness: readiness, Holds: day.holds(), LocalDate: date, Timezone: day.location.String(),
		AvailableMinutes:   max(0, legacyPotential-day.configuredReserve),
		DatedDemandMinutes: day.dated, TimedOccupancyMinutes: day.timed, WholeDay: day.capacityTotals(),
		ExternalBusyMinutes: day.external.minutes, ExternalEventCount: day.external.events, ExternalFreshness: day.external.freshness}
	for _, a := range day.allocations {
		today.PlannedMinutes += a.DurationMinutes
	}
	today.BreathingRoomMinutes = max(0, today.AvailableMinutes-day.dated-intersectionMinutes(day.occupied, day.unprotected))
	localNow := now.In(day.location)
	if date == localNow.Format(civilDayLayout) {
		remaining := day.remaining(elapsedMinutes(date, localNow)).capacityTotals()
		today.RemainingToday = &remaining
	}
	return today, nil
}

func intersectionMinutes(items, windows []capacityInterval) int {
	var occupied []capacityInterval
	for _, item := range items {
		for _, window := range windows {
			if start, end := max(item.start, window.start), min(item.end, window.end); start < end {
				occupied = append(occupied, capacityInterval{start, end})
			}
		}
	}
	return intervalUnionMinutes(occupied)
}

func (d *daySchedule) applyBudget() {
	potential := intervalUnionMinutes(d.windows)
	d.reserveMinutes = min(d.configuredReserve, potential)
	d.available = potential - d.reserveMinutes
}

func (d daySchedule) capacityTotals() CapacityTotals {
	availability := intervalUnionMinutes(d.availability)
	unprotected := intervalUnionMinutes(d.unprotected)
	potential := d.available + d.reserveMinutes
	planned := d.timed + d.dated
	return CapacityTotals{
		AvailabilityMinutes: availability, ProtectedMinutes: availability - unprotected,
		FixedBusyMinutes:         unprotected - intervalUnionMinutes(d.windows),
		PotentialCapacityMinutes: potential, ReserveMinutes: d.reserveMinutes, AllocatableBudgetMinutes: d.available,
		PlannedOccupancyMinutes: planned, SafeSpareMinutes: d.breathingRoom(), UnallocatedRoomMinutes: max(0, potential-planned),
		TimedOccupancyMinutes: d.timed, DatedDemandMinutes: d.dated, ElapsedOccupancyMinutes: d.elapsedOccupied,
	}
}

func (d daySchedule) breathingRoom() int {
	return max(0, d.available-d.dated-d.timed)
}

func (d daySchedule) fits(start, duration int) bool {
	end := start + duration
	if start < 0 || end > 1440 || overlapsAny(d.occupied, start, end) {
		return false
	}
	for _, window := range d.windows {
		if start >= window.start && end <= window.end {
			return true
		}
	}
	return false
}

func (r *sqliteRepository) daySchedule(ctx context.Context, db database.SQLExecutor, date, excludeID string) (daySchedule, error) {
	return r.buildDaySchedule(ctx, db, eventOwnerSubject(ctx), date, excludeID, nil)
}

func (r *sqliteRepository) buildDaySchedule(ctx context.Context, db database.SQLExecutor, owner, date, excludeID string, draft *AvailabilityDraft) (daySchedule, error) {
	day, err := readAvailability(ctx, db, owner, date, draft)
	if err != nil {
		return daySchedule{}, err
	}
	day.allocations, err = listAllocations(ctx, db, date, date)
	if err != nil {
		return daySchedule{}, err
	}
	for _, a := range day.allocations {
		if a.ID == excludeID {
			continue
		}
		day.reserve(a)
	}
	kinds, err := loadSourceKinds(ctx, db)
	if err != nil {
		return daySchedule{}, err
	}
	day.external, err = r.externalBusyOn(ctx, db, date, kinds)
	if err != nil {
		return daySchedule{}, err
	}
	day.uncounted = append(day.uncounted, day.external.uncounted...)
	routines, err := r.routineBusyOn(ctx, db, date, day.location)
	if err != nil {
		return daySchedule{}, err
	}
	if kinds.counts(SourcePlannerRoutines) {
		day.routines = routines
	} else {
		day.uncounted = append(day.uncounted, dayHoldIntervals(routines)...)
	}
	native, err := nativeBusy(ctx, db, owner, date, day.location)
	if err != nil {
		return daySchedule{}, err
	}
	for _, hold := range native {
		if kinds.counts(hold.source) {
			day.native = append(day.native, hold.DayHold)
		} else {
			day.uncounted = append(day.uncounted, capacityInterval{hold.Start, hold.End})
		}
	}
	fixed := day.fixedBusy()
	day.windows = subtractIntervals(day.unprotected, fixed)
	day.occupied = append(day.occupied, fixed...)
	day.applyBudget()
	return day, nil
}

// fixedBusy is the day's counted fixed obligations: busy calendar events,
// routines and Planner events.
func (d daySchedule) fixedBusy() []capacityInterval {
	return append(append(append([]capacityInterval(nil), d.external.intervals...), dayHoldIntervals(d.routines)...), dayHoldIntervals(d.native)...)
}

func (d *daySchedule) reserve(a Allocation) {
	if a.Dated {
		d.dated += a.DurationMinutes
	} else {
		duration := a.DurationMinutes + a.SetupMinutes
		d.occupied = append(d.occupied, capacityInterval{a.StartMinutes, a.StartMinutes + duration})
		d.timed += duration
	}
}

// Placements have two origins. Hours and breathing room drive what Planner
// proposes, so a proposed placement must still fit them when it is applied.
// They never veto a time the owner chose: an owner placement is refused only
// when it overlaps time that is already taken or the day cannot hold it.
type placementOrigin int

const (
	ownerPlacement placementOrigin = iota
	proposedPlacement
)

// validatePlacement checks a placement the owner chose.
func (r *sqliteRepository) validatePlacement(ctx context.Context, db database.SQLExecutor, a Allocation, excludeID string) error {
	day, err := r.daySchedule(ctx, db, a.LocalDate, excludeID)
	if err != nil {
		return err
	}
	if err := checkPlacementReadiness(ctx, db, day, a); err != nil {
		return err
	}
	return day.validatePlacement(a, ownerPlacement)
}

func (day daySchedule) validatePlacement(a Allocation, origin placementOrigin) error {
	occupancy := a.DurationMinutes + a.SetupMinutes
	end := a.StartMinutes + occupancy
	if !a.Dated && (a.StartMinutes < 0 || end > 1440) {
		return ErrInvalidAllocation{"start_minutes", "the session must start and end within its day"}
	}
	if !a.Dated && overlapsAny(day.occupied, a.StartMinutes, end) {
		return ErrAllocationConflict{}
	}
	// Even the owner cannot reserve more time than the day holds.
	if left := 1440 - intervalUnionMinutes(append([]capacityInterval(nil), day.occupied...)) - day.dated; occupancy > left {
		return ErrAllocationConflict{Reason: fmt.Sprintf("allocation needs %d minutes but %s has %d minutes left", occupancy, a.LocalDate, max(0, left))}
	}
	if origin == ownerPlacement {
		return nil
	}
	if !a.Dated && !day.fits(a.StartMinutes, occupancy) {
		if len(day.windows) == 0 {
			return ErrAllocationConflict{Reason: fmt.Sprintf("%s has no working hours", a.LocalDate)}
		}
		return ErrAllocationConflict{Reason: "allocation falls outside the day's working hours"}
	}
	if room := day.breathingRoom(); occupancy > room {
		return ErrAllocationConflict{Reason: fmt.Sprintf("allocation needs %d minutes but %s has %d minutes of breathing room", occupancy, a.LocalDate, room)}
	}
	return nil
}

func readAvailability(ctx context.Context, db database.SQLExecutor, owner, date string, draft *AvailabilityDraft) (daySchedule, error) {
	reserve, timezone := 60, "UTC"
	profileTable, exceptionsTable, ownerClause := "planning_profiles", "availability_exceptions", ""
	var ownerArgs []any
	if owner != "" {
		profileTable, exceptionsTable, ownerClause = "actor_planning_profiles", "actor_availability_exceptions", "owner_subject=? AND "
		ownerArgs = []any{owner}
	}
	reserveColumn := "reserve_minutes"
	profileArgs := ownerArgs
	if owner != "" {
		reserveColumn = `COALESCE((SELECT h.previous_reserve_minutes FROM actor_planning_reserve_adjustments h
			WHERE h.owner_subject=? AND h.effective_from>? ORDER BY h.effective_from,h.profile_revision LIMIT 1),reserve_minutes)`
		profileArgs = []any{owner, date, owner}
	}
	err := db.QueryRowContext(ctx, `SELECT `+reserveColumn+`,timezone FROM `+profileTable+` WHERE `+ownerClause+`id='default'`, profileArgs...).Scan(&reserve, &timezone)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return daySchedule{}, err
	}
	// An effective reserve from an older profile may exceed today's hours.
	// It still has to describe a quantity within one civil day.
	if reserve < 0 || reserve > 1440 {
		return daySchedule{}, ErrInvalidCalendarData{Field: "daily reserve"}
	}
	location, err := time.LoadLocation(timezone)
	if err != nil {
		return daySchedule{}, err
	}
	day, err := time.ParseInLocation("2006-01-02", date, location)
	if err != nil {
		return daySchedule{}, ErrInvalidAllocation{"local_date", "must be YYYY-MM-DD"}
	}
	weekday := (int(day.Weekday())+6)%7 + 1
	week, err := weeklyHours(ctx, db, owner, timezone)
	if err != nil {
		return daySchedule{}, err
	}
	// A weekday without hours is a day off; the default week applies until
	// the owner saves hours (workspace.ReadWeeklyHours).
	var windows []capacityInterval
	for _, rule := range week {
		if rule.Weekday != weekday || rule.EffectiveStartDate != "" && rule.EffectiveStartDate > date || rule.EffectiveEndDate != "" && rule.EffectiveEndDate < date {
			continue
		}
		if rule.StartMinute < 0 || rule.EndMinute > 1440 || rule.StartMinute >= rule.EndMinute {
			return daySchedule{}, ErrInvalidCalendarData{Field: "availability interval"}
		}
		windows = append(windows, capacityInterval{rule.StartMinute, rule.EndMinute})
	}
	rows, err := db.QueryContext(ctx, `SELECT start_minute,end_minute,kind FROM `+exceptionsTable+` WHERE `+ownerClause+`date=?`, append(ownerArgs, date)...)
	if err != nil {
		return daySchedule{}, err
	}
	defer rows.Close()
	var protected []capacityInterval
	for rows.Next() {
		var i capacityInterval
		var kind string
		if err := rows.Scan(&i.start, &i.end, &kind); err != nil {
			return daySchedule{}, err
		}
		if i.start < 0 || i.end > 1440 || i.start >= i.end {
			return daySchedule{}, ErrInvalidCalendarData{Field: "availability exception interval"}
		}
		if kind == "extra" {
			windows = append(windows, i)
		} else if kind == "protected" {
			protected = append(protected, i)
		}
	}
	if err := rows.Err(); err != nil {
		return daySchedule{}, err
	}
	if draft != nil {
		windows = nil
		if !draft.Protected {
			windows = []capacityInterval{{draft.StartMinute, draft.EndMinute}}
		}
	}
	windows = mergeIntervals(windows)
	return daySchedule{configuredReserve: reserve, availability: windows,
		unprotected: subtractIntervals(windows, protected), location: location}, nil
}

// weeklyHours reads the owner's effective week. The ownerless legacy tables
// have no "hours set" marker, so there an empty table means the default week.
func weeklyHours(ctx context.Context, db database.SQLExecutor, owner, timezone string) ([]workspace.AvailabilityWindow, error) {
	if owner != "" {
		hours, err := workspace.ReadWeeklyHours(ctx, db, owner)
		return hours.Windows, err
	}
	rows, err := db.QueryContext(ctx, `SELECT weekday,start_minute,end_minute,effective_start_date,effective_end_date FROM availability_rules`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var week []workspace.AvailabilityWindow
	for rows.Next() {
		var rule workspace.AvailabilityWindow
		if err := rows.Scan(&rule.Weekday, &rule.StartMinute, &rule.EndMinute, &rule.EffectiveStartDate, &rule.EffectiveEndDate); err != nil {
			return nil, err
		}
		week = append(week, rule)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(week) == 0 {
		week = workspace.DefaultWeeklyHours(timezone)
	}
	return week, nil
}

func mergeIntervals(items []capacityInterval) []capacityInterval {
	items = append([]capacityInterval(nil), items...)
	sort.Slice(items, func(i, j int) bool { return items[i].start < items[j].start })
	var merged []capacityInterval
	for _, item := range items {
		if item.start >= item.end {
			continue
		}
		if last := len(merged) - 1; last >= 0 && item.start <= merged[last].end {
			merged[last].end = max(merged[last].end, item.end)
		} else {
			merged = append(merged, item)
		}
	}
	return merged
}

func subtractIntervals(windows, protected []capacityInterval) []capacityInterval {
	protected = mergeIntervals(protected)
	var usable []capacityInterval
	for _, window := range mergeIntervals(windows) {
		for _, exclusion := range protected {
			if exclusion.end <= window.start {
				continue
			}
			if exclusion.start >= window.end {
				break
			}
			if window.start < exclusion.start {
				usable = append(usable, capacityInterval{window.start, exclusion.start})
			}
			window.start = exclusion.end
		}
		if window.start < window.end {
			usable = append(usable, window)
		}
	}
	return usable
}

// sourcedHold is a busy interval with the calendar source it belongs to.
type sourcedHold struct {
	DayHold
	source string
}

// nativeEventSource attributes a native event to the app that created it,
// or to Planner's own row, "Your tasks & blocks", which holds everything the
// owner plans in Planner (v4). It is the SQL form of nativeEventSourceID.
const nativeEventSource = `CASE WHEN EXISTS(SELECT 1 FROM calendar_event_nutrition_origins n WHERE n.event_id=e.id)
	OR EXISTS(SELECT 1 FROM calendar_event_meal_origins m WHERE m.event_id=e.id) THEN '` + appSourcePrefix + NutritionPlannerApp + `' ELSE '` + SourcePlannerTasks + `' END`

// nativeEventSourceID attributes a native event to the app that created it,
// or to Planner's own tasks-and-blocks row.
func nativeEventSourceID(e Event) string {
	if e.NutritionOrigin != nil || e.MealOrigin != nil {
		return AppSourceID(NutritionPlannerApp)
	}
	return SourcePlannerTasks
}

func nativeBusy(ctx context.Context, db database.SQLExecutor, owner, date string, location *time.Location) ([]sourcedHold, error) {
	if owner == "" {
		return nil, nil
	}
	civil, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return nil, err
	}
	dayStart, dayEnd := temporal.DayBounds(civil, location)
	rows, err := db.QueryContext(ctx, `SELECT e.id,e.title,e.all_day,e.start_date,e.end_date_exclusive,e.start_at,e.end_at,`+nativeEventSource+` FROM calendar_events e
		JOIN calendar_event_owners o ON o.event_id=e.id WHERE o.owner_subject=? AND e.range_start<=date(?, '+2 days')
		AND e.range_end>date(?, '-2 days') AND e.availability='busy' AND NOT `+eventCancellation, owner, date, date)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []sourcedHold
	for rows.Next() {
		hold := sourcedHold{DayHold: DayHold{Kind: "native"}}
		var first, last, start, end string
		if err := rows.Scan(&hold.ID, &hold.Title, &hold.AllDay, &first, &last, &start, &end, &hold.source); err != nil {
			return nil, err
		}
		if hold.AllDay {
			if first <= date && date < last {
				hold.End = 1440
				result = append(result, hold)
			}
			continue
		}
		eventStart, err := time.Parse(time.RFC3339Nano, start)
		if err != nil {
			return nil, err
		}
		eventEnd, err := time.Parse(time.RFC3339Nano, end)
		if err != nil {
			return nil, err
		}
		if eventStart.Before(dayStart) {
			eventStart = dayStart
		}
		if eventEnd.After(dayEnd) {
			eventEnd = dayEnd
		}
		var spans []capacityInterval
		for _, span := range temporal.WallSpans(eventStart, eventEnd, location) {
			spans = append(spans, capacityInterval{span.StartMinute, span.EndMinute})
		}
		for _, span := range mergeIntervals(spans) {
			hold.Start, hold.End = span.start, span.end
			result = append(result, hold)
		}
	}
	return result, rows.Err()
}

const allocationColumns = `a.id,a.work_item_id,w.title,w.source_label,a.local_date,a.start_minutes,a.duration_minutes,a.state,a.created_at,COALESCE(d.setup_minutes,0),COALESCE(d.revision,1),COALESCE(d.parent_allocation_id,''),COALESCE(c.source_allocation_id,''),w.status='complete',l.allocation_id IS NOT NULL`
const allocationJoins = ` FROM calendar_allocations a JOIN work_items w ON w.id=a.work_item_id
	LEFT JOIN calendar_allocation_details d ON d.allocation_id=a.id LEFT JOIN allocation_carry_forwards c ON c.carried_allocation_id=a.id
	LEFT JOIN calendar_allocation_locks l ON l.allocation_id=a.id `

func scanAllocation(row interface{ Scan(...any) error }) (Allocation, error) {
	var a Allocation
	var created string
	err := row.Scan(&a.ID, &a.WorkItemID, &a.Title, &a.SourceLabel, &a.LocalDate, &a.StartMinutes, &a.DurationMinutes, &a.State, &created, &a.SetupMinutes, &a.Revision, &a.ParentAllocationID, &a.CarriedFromID, &a.WorkCompleted, &a.Locked)
	if err != nil {
		return Allocation{}, err
	}
	if a.StartMinutes < dateOnlyStart || a.StartMinutes >= 1440 ||
		a.DurationMinutes <= 0 || a.DurationMinutes > 1440 ||
		a.SetupMinutes < 0 || a.SetupMinutes > 1440 ||
		a.StartMinutes != dateOnlyStart && a.StartMinutes+a.DurationMinutes+a.SetupMinutes > 1440 {
		return Allocation{}, ErrInvalidCalendarData{Field: "allocation interval"}
	}
	a.CreatedAt, err = time.Parse(time.RFC3339Nano, created)
	if a.StartMinutes == dateOnlyStart {
		a.Dated = true
		a.StartMinutes = 0
	}
	return a, err
}

func loadAllocation(ctx context.Context, db database.SQLExecutor, id string) (Allocation, error) {
	a, err := scanAllocation(db.QueryRowContext(ctx, `SELECT `+allocationColumns+allocationJoins+`WHERE a.id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Allocation{}, ErrAllocationNotFound{id}
	}
	return a, err
}

func listAllocations(ctx context.Context, db database.SQLExecutor, start, end string) ([]Allocation, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+allocationColumns+allocationJoins+`WHERE a.local_date>=? AND a.local_date<=? AND a.state='accepted' ORDER BY a.local_date,a.start_minutes,a.id`, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Allocation{}
	for rows.Next() {
		a, err := scanAllocation(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, a)
	}
	return result, rows.Err()
}

func (r *sqliteRepository) ListRange(ctx context.Context, start, end string) (DateRange, error) {
	allocations, err := listAllocations(ctx, r.db, start, end)
	return DateRange{Allocations: allocations}, err
}

func (r *sqliteRepository) Create(ctx context.Context, in CreateInput) (Allocation, error) {
	return runScheduleCommand(ctx, r.db, "create allocation", "", in.IdempotencyKey, in, func(tx *sql.Tx) (Allocation, error) {
		day, err := r.daySchedule(ctx, tx, in.LocalDate, "")
		if err != nil {
			return Allocation{}, err
		}
		a := Allocation{WorkItemID: in.WorkItemID, LocalDate: in.LocalDate, StartMinutes: in.StartMinutes, DurationMinutes: in.DurationMinutes, Dated: in.Dated}
		allocation, err := r.acceptPlacement(ctx, tx, &day, a, "")
		if err != nil {
			return Allocation{}, err
		}
		return allocation, bumpScheduleRevision(ctx, tx)
	})
}

func scheduleRevision(ctx context.Context, db database.SQLExecutor) (int64, error) {
	var revision int64
	err := db.QueryRowContext(ctx, `SELECT revision FROM calendar_schedule_state WHERE id='default'`).Scan(&revision)
	return revision, err
}
func bumpScheduleRevision(ctx context.Context, db database.SQLExecutor) error {
	_, err := db.ExecContext(ctx, `UPDATE calendar_schedule_state SET revision=revision+1 WHERE id='default'`)
	return err
}

func staleBusyReason(reason string, day daySchedule) string {
	if day.external.freshness == "stale" && !strings.Contains(reason, "stale") {
		return reason + " Calendar coverage is stale. Last-known busy time is reserved."
	}
	return reason
}
