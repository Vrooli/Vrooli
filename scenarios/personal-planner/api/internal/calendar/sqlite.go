package calendar

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/temporal"
)

type sqliteRepository struct {
	db    database.SQLExecutor
	clock schedule.Clock
	id    func() string
}

func NewSQLiteRepository(db database.SQLExecutor, clock schedule.Clock) Repository {
	return &sqliteRepository{db: db, clock: clock, id: uuid.NewString}
}

func (r *sqliteRepository) WorkItem(ctx context.Context, id string) (Allocation, error) {
	return workItem(ctx, r.db, id)
}

func workItem(ctx context.Context, db database.SQLExecutor, id string) (Allocation, error) {
	var a Allocation
	var status string
	err := db.QueryRowContext(ctx, `SELECT id,title,source_label,status FROM work_items WHERE id=? AND status<>'archived'`, id).Scan(&a.WorkItemID, &a.Title, &a.SourceLabel, &status)
	if err == nil && (status == SourceReleasedWorkStatus || status == SourceManagedWorkStatus && !mayScheduleSource(ctx)) {
		return Allocation{}, ErrWorkItemNotFound{id}
	}
	if errors.Is(err, sql.ErrNoRows) {
		return Allocation{}, ErrWorkItemNotFound{id}
	}
	return a, err
}

func (r *sqliteRepository) remainingSchedulableMinutesOn(ctx context.Context, db database.SQLExecutor, workItemID string) (int, bool, error) {
	var remaining int
	err := db.QueryRowContext(ctx, `SELECT remaining_minutes FROM work_items WHERE id=? AND status NOT IN ('archived','source_released') AND (status<>'source_managed' OR ?)`, workItemID, mayScheduleSource(ctx)).Scan(&remaining)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, ErrWorkItemNotFound{workItemID}
	}
	if err != nil && strings.Contains(err.Error(), "no such column") {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	var scheduled int
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(SUM(duration_minutes),0) FROM calendar_allocations WHERE work_item_id=? AND state='accepted'`, workItemID).Scan(&scheduled); err != nil {
		return 0, false, err
	}
	remaining -= scheduled
	if remaining < 0 {
		remaining = 0
	}
	return remaining, true, nil
}

func overlapsAny(items []capacityInterval, start, end int) bool {
	for _, item := range items {
		if start < item.end && end > item.start {
			return true
		}
	}
	return false
}

func clockLabel(minutes int) string { return fmt.Sprintf("%02d:%02d", minutes/60, minutes%60) }

// routineBusy turns generated local routine demand into capacity intervals.
// Routines remain distinct from accepted work allocations, but they still
// consume the time in which a proposal may be placed. Older focused fixtures
// predate the routine tables, so their absence is treated as no routine demand.
func (r *sqliteRepository) routineBusyOn(ctx context.Context, db database.SQLExecutor, date string, location *time.Location) ([]capacityInterval, error) {
	civil, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return nil, err
	}
	// A routine can start on a neighboring civil date in another zone.
	first, last := civil.AddDate(0, 0, -2), civil.AddDate(0, 0, 2)
	occurrences, err := r.listRoutineOccurrencesOn(ctx, db, first.Format(time.DateOnly), last.Format(time.DateOnly))
	if err != nil {
		if strings.Contains(err.Error(), "no such table") {
			return nil, nil
		}
		return nil, err
	}
	intervals := make([]capacityInterval, 0, len(occurrences))
	for _, occurrence := range occurrences {
		end := occurrence.StartAt.Add(time.Duration(occurrence.DurationMinutes) * time.Minute)
		for _, span := range temporal.WallSpans(occurrence.StartAt, end, location) {
			if span.Date == date {
				intervals = append(intervals, capacityInterval{span.StartMinute, span.EndMinute})
			}
		}
	}
	return intervals, nil
}

type capacityInterval struct{ start, end int }

func intervalUnionMinutes(items []capacityInterval) int {
	if len(items) == 0 {
		return 0
	}
	sort.Slice(items, func(i, j int) bool { return items[i].start < items[j].start })
	start, end, total := items[0].start, items[0].end, 0
	for _, item := range items[1:] {
		if item.start > end {
			total += end - start
			start, end = item.start, item.end
		} else if item.end > end {
			end = item.end
		}
	}
	return total + end - start
}

func (r *sqliteRepository) CarryForward(ctx context.Context, in CarryForwardInput) (Allocation, error) {
	// One carry can succeed for a source allocation. Bind its receipt to the
	// original request so a different date or reason cannot masquerade as a retry.
	return runScheduleCommand(ctx, r.db, "carry forward allocation", in.AllocationID, "once", in, func(tx *sql.Tx) (Allocation, error) {
		source, err := loadAllocation(ctx, tx, in.AllocationID)
		if err != nil {
			return Allocation{}, err
		}
		if source.State != "accepted" {
			// Older records have a lineage link and target date without a command receipt.
			var carriedID, targetDate string
			err := tx.QueryRowContext(ctx, `SELECT carried_allocation_id,target_local_date FROM allocation_carry_forwards WHERE source_allocation_id=?`, source.ID).Scan(&carriedID, &targetDate)
			if errors.Is(err, sql.ErrNoRows) || (err == nil && targetDate != in.TargetLocalDate) {
				return Allocation{}, ErrAllocationAlreadyCarried{source.ID}
			}
			if err != nil {
				return Allocation{}, err
			}
			carried, err := loadAllocation(ctx, tx, carriedID)
			if err != nil {
				return Allocation{}, err
			}
			carried.CarriedFromID = source.ID
			return carried, nil
		}
		if source.WorkCompleted {
			return Allocation{}, ErrCompletedWorkPlacement{source.WorkItemID}
		}
		if source.Locked {
			return Allocation{}, ErrAllocationLocked{source.ID}
		}
		if _, err := workItem(ctx, tx, source.WorkItemID); err != nil {
			return Allocation{}, err
		}
		carried := source
		carried.ID, carried.LocalDate, carried.StartMinutes = r.id(), in.TargetLocalDate, in.StartMinutes
		carried.CarriedFromID, carried.CreatedAt, carried.Revision = source.ID, r.clock.Now().UTC(), 1
		if carried.Dated {
			carried.StartMinutes = 0
		}
		if err := r.checkExistingSession(ctx, tx, &carried, source.DurationMinutes, false); err != nil {
			return Allocation{}, err
		}
		if err := r.validatePlacement(ctx, tx, carried, source.ID, 0); err != nil {
			return Allocation{}, err
		}
		source.State = "carried_forward"
		if err := updateAllocation(ctx, tx, &source); err != nil {
			return Allocation{}, err
		}
		if err := insertAllocation(ctx, tx, carried); err != nil {
			return Allocation{}, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO allocation_carry_forwards (source_allocation_id,carried_allocation_id,target_local_date,created_at) VALUES (?,?,?,?)`, source.ID, carried.ID, carried.LocalDate, carried.CreatedAt.Format(time.RFC3339Nano)); err != nil {
			return Allocation{}, fmt.Errorf("record carry-forward: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO reschedule_history (id,allocation_id,from_date,to_date,reason_code,rescheduled_at) VALUES (?,?,?,?,?,?)`, r.id(), source.ID, source.LocalDate, carried.LocalDate, in.ReasonCode, carried.CreatedAt.Format(time.RFC3339Nano)); err != nil {
			return Allocation{}, fmt.Errorf("record reschedule history: %w", err)
		}
		return carried, bumpScheduleRevision(ctx, tx)
	})
}

func (r *sqliteRepository) ListRoutines(ctx context.Context) ([]Routine, error) {
	return r.listRoutinesOn(ctx, r.db)
}

func (r *sqliteRepository) listRoutinesOn(ctx context.Context, db database.SQLExecutor) ([]Routine, error) {
	rows, err := db.QueryContext(ctx, `SELECT id,title,kind,timezone,start_date,end_date,weekdays,start_minute,duration_minutes,frequency_per_week,revision,active FROM routines WHERE active=1 ORDER BY start_date,title,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Routine
	for rows.Next() {
		var routine Routine
		var weekdayText string
		var startMinute, durationMinutes, frequencyPerWeek int64
		var active int
		if err := rows.Scan(&routine.ID, &routine.Title, &routine.Kind, &routine.Timezone, &routine.StartDate, &routine.EndDate, &weekdayText, &startMinute, &durationMinutes, &frequencyPerWeek, &routine.Revision, &active); err != nil {
			return nil, err
		}
		weekdays, err := parseWeekdays(weekdayText)
		if err != nil {
			return nil, err
		}
		switch {
		case !validRoutineStartMinute(startMinute):
			return nil, ErrInvalidCalendarData{Field: "routine start minute"}
		case durationMinutes <= 0 || durationMinutes > 1440-startMinute:
			return nil, ErrInvalidCalendarData{Field: "routine duration"}
		case frequencyPerWeek < 1 || frequencyPerWeek > int64(len(weekdays)):
			return nil, ErrInvalidCalendarData{Field: "routine frequency"}
		case routine.Revision < 1:
			return nil, ErrInvalidCalendarData{Field: "routine revision"}
		}
		routine.Weekdays = weekdays
		routine.StartMinute = int(startMinute)
		routine.DurationMinutes = int(durationMinutes)
		routine.FrequencyPerWeek = int(frequencyPerWeek)
		routine.Active = active == 1
		out = append(out, routine)
	}
	return out, rows.Err()
}

func (r *sqliteRepository) CreateRoutine(ctx context.Context, in CreateRoutineInput) (Routine, error) {
	routine := Routine{ID: r.id(), Title: in.Title, Kind: in.Kind, Timezone: in.Timezone, StartDate: in.StartDate, EndDate: in.EndDate, Weekdays: append([]int(nil), in.Weekdays...), StartMinute: in.StartMinute, DurationMinutes: in.DurationMinutes, FrequencyPerWeek: in.FrequencyPerWeek, Revision: 1, Active: true}
	_, err := r.db.ExecContext(ctx, `INSERT INTO routines (id,title,kind,timezone,start_date,end_date,weekdays,start_minute,duration_minutes,frequency_per_week,revision,active,created_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`, routine.ID, routine.Title, routine.Kind, routine.Timezone, routine.StartDate, routine.EndDate, formatWeekdays(routine.Weekdays), routine.StartMinute, routine.DurationMinutes, routine.FrequencyPerWeek, routine.Revision, 1, r.clock.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return Routine{}, fmt.Errorf("insert routine: %w", err)
	}
	return routine, nil
}

func (r *sqliteRepository) ListRoutineOccurrences(ctx context.Context, start, end string) ([]RoutineOccurrence, error) {
	return r.listRoutineOccurrencesOn(ctx, r.db, start, end)
}

func (r *sqliteRepository) listRoutineOccurrencesOn(ctx context.Context, db database.SQLExecutor, start, end string) ([]RoutineOccurrence, error) {
	routines, err := r.listRoutinesOn(ctx, db)
	if err != nil {
		return nil, err
	}
	skippedRows, err := db.QueryContext(ctx, `SELECT routine_id,local_date FROM routine_occurrence_overrides WHERE status='skipped' AND local_date>=? AND local_date<=?`, start, end)
	if err != nil {
		return nil, err
	}
	defer skippedRows.Close()
	skipped := map[string]bool{}
	for skippedRows.Next() {
		var routineID, localDate string
		if err := skippedRows.Scan(&routineID, &localDate); err != nil {
			return nil, errors.Join(err, skippedRows.Close())
		}
		skipped[routineID+"/"+localDate] = true
	}
	if err := errors.Join(skippedRows.Err(), skippedRows.Close()); err != nil {
		return nil, err
	}
	rescheduledRows, err := db.QueryContext(ctx, `SELECT routine_id,local_date,start_minute FROM routine_occurrence_reschedules WHERE local_date>=? AND local_date<=?`, start, end)
	if err != nil {
		return nil, err
	}
	defer rescheduledRows.Close()
	rescheduled := map[string]int64{}
	for rescheduledRows.Next() {
		var routineID, localDate string
		var startMinute int64
		if err := rescheduledRows.Scan(&routineID, &localDate, &startMinute); err != nil {
			return nil, errors.Join(err, rescheduledRows.Close())
		}
		rescheduled[routineID+"/"+localDate] = startMinute
	}
	if err := errors.Join(rescheduledRows.Err(), rescheduledRows.Close()); err != nil {
		return nil, err
	}
	startDate, _ := time.Parse("2006-01-02", start)
	endDate, _ := time.Parse("2006-01-02", end)
	var out []RoutineOccurrence
	for _, routine := range routines {
		location, err := time.LoadLocation(routine.Timezone)
		if err != nil {
			return nil, err
		}
		first, _ := time.Parse("2006-01-02", routine.StartDate)
		last := endDate
		if routine.EndDate != "" {
			if candidate, parseErr := time.Parse("2006-01-02", routine.EndDate); parseErr == nil && candidate.Before(last) {
				last = candidate
			}
		}
		if first.After(last) {
			continue
		}
		rangeStart := startDate
		if first.After(rangeStart) {
			rangeStart = first
		}
		for date := rangeStart; !date.After(last); date = date.AddDate(0, 0, 1) {
			localDate := date.Format("2006-01-02")
			if skipped[routine.ID+"/"+localDate] {
				continue
			}
			day := (int(date.Weekday())+6)%7 + 1
			eligible := containsWeekday(routine.Weekdays, day)
			if !eligible {
				continue
			}
			if routine.Kind == "flexible" && !isFirstFlexibleDay(routine, date) {
				continue
			}
			startMinute := routine.StartMinute
			if moved, ok := rescheduled[routine.ID+"/"+localDate]; ok {
				if !validRoutineStartMinute(moved) {
					return nil, ErrInvalidCalendarData{Field: "rescheduled routine start minute"}
				}
				startMinute = int(moved)
			}
			startAt, adjustment := temporal.ResolveMinute(date, startMinute, location)
			out = append(out, RoutineOccurrence{
				RoutineID: routine.ID, Title: routine.Title, LocalDate: localDate, Kind: routine.Kind,
				StartMinute: startAt.Hour()*60 + startAt.Minute(), DurationMinutes: routine.DurationMinutes, Generated: true,
				StartAt: startAt, TemporalAdjustment: string(adjustment),
			})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].LocalDate != out[j].LocalDate {
			return out[i].LocalDate < out[j].LocalDate
		}
		return out[i].StartMinute < out[j].StartMinute
	})
	return out, nil
}

func (r *sqliteRepository) SkipRoutineOccurrence(ctx context.Context, routineID, localDate string, expectedRevision int64) error {
	var currentRevision int64
	err := r.db.QueryRowContext(ctx, `SELECT revision FROM routines WHERE id=? AND active=1`, routineID).Scan(&currentRevision)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrRoutineNotFound{routineID}
	}
	if err != nil {
		return err
	}
	if currentRevision != expectedRevision {
		return ErrRoutineRevisionConflict{routineID}
	}
	now := r.clock.Now().UTC().Format(time.RFC3339Nano)
	if _, err := r.db.ExecContext(ctx, `UPDATE routines SET revision=revision+1 WHERE id=? AND revision=?`, routineID, expectedRevision); err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `INSERT INTO routine_occurrence_overrides (routine_id,local_date,status,revision,updated_at) VALUES (?,?,?,?,?) ON CONFLICT(routine_id,local_date) DO UPDATE SET status=excluded.status,revision=excluded.revision,updated_at=excluded.updated_at`, routineID, localDate, "skipped", expectedRevision+1, now)
	return err
}

func (r *sqliteRepository) RescheduleRoutineOccurrence(ctx context.Context, routineID, localDate string, startMinute int, expectedRevision int64) error {
	var currentRevision int64
	err := r.db.QueryRowContext(ctx, `SELECT revision FROM routines WHERE id=? AND active=1`, routineID).Scan(&currentRevision)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrRoutineNotFound{routineID}
	}
	if err != nil {
		return err
	}
	if currentRevision != expectedRevision {
		return ErrRoutineRevisionConflict{routineID}
	}
	if _, err := r.db.ExecContext(ctx, `UPDATE routines SET revision=revision+1 WHERE id=? AND revision=?`, routineID, expectedRevision); err != nil {
		return err
	}
	_, err = r.db.ExecContext(ctx, `INSERT INTO routine_occurrence_reschedules (routine_id,local_date,start_minute,revision,updated_at) VALUES (?,?,?,?,?) ON CONFLICT(routine_id,local_date) DO UPDATE SET start_minute=excluded.start_minute,revision=excluded.revision,updated_at=excluded.updated_at`, routineID, localDate, startMinute, expectedRevision+1, r.clock.Now().UTC().Format(time.RFC3339Nano))
	return err
}

func formatWeekdays(days []int) string {
	parts := make([]string, len(days))
	for i, day := range days {
		parts[i] = strconv.Itoa(day)
	}
	return strings.Join(parts, ",")
}

func parseWeekdays(value string) ([]int, error) {
	parts := strings.SplitN(value, ",", 8)
	if len(parts) > 7 {
		return nil, ErrInvalidCalendarData{Field: "routine weekdays"}
	}
	out := make([]int, 0, len(parts))
	var seen [8]bool
	for _, part := range parts {
		day, err := strconv.Atoi(part)
		if err != nil || day < 1 || day > 7 || seen[day] {
			return nil, ErrInvalidCalendarData{Field: "routine weekdays"}
		}
		seen[day] = true
		out = append(out, day)
	}
	return out, nil
}

func containsWeekday(days []int, wanted int) bool {
	for _, day := range days {
		if day == wanted {
			return true
		}
	}
	return false
}

func isFirstFlexibleDay(routine Routine, date time.Time) bool {
	count := 0
	monday := date.AddDate(0, 0, -((int(date.Weekday()) + 6) % 7))
	for day := monday; !day.After(date); day = day.AddDate(0, 0, 1) {
		candidate := (int(day.Weekday())+6)%7 + 1
		if containsWeekday(routine.Weekdays, candidate) {
			count++
		}
	}
	return count <= routine.FrequencyPerWeek
}
