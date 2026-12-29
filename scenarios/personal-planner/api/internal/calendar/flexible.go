package calendar

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/placement"
	"personal-planner/internal/workspace"
)

// Flexible work is placed by internal/placement. Calendar keeps what it
// placed: the blocks it owns (calendar_flexible_blocks), how each item fared
// (calendar_flexible_work) and the placer's bookkeeping. These functions are
// the placer's only way in; it never writes allocation rows itself.

// flexibleAllocation is true while an allocation sits exactly where the
// placer put it.
const flexibleAllocation = `EXISTS(SELECT 1 FROM calendar_flexible_blocks f WHERE f.allocation_id=a.id
	AND f.local_date=a.local_date AND f.start_minutes=a.start_minutes AND f.duration_minutes=a.duration_minutes)`

// Placement outcomes stored per flexible work item.
const (
	FlexiblePlaced   = "placed"
	FlexibleLate     = "late"
	FlexibleUnplaced = "unplaced"
)

func markFlexible(ctx context.Context, db database.SQLExecutor, a Allocation) error {
	_, err := db.ExecContext(ctx, `INSERT INTO calendar_flexible_blocks(allocation_id,work_item_id,local_date,start_minutes,duration_minutes) VALUES(?,?,?,?,?)
		ON CONFLICT(allocation_id) DO UPDATE SET local_date=excluded.local_date,start_minutes=excluded.start_minutes,duration_minutes=excluded.duration_minutes`,
		a.ID, a.WorkItemID, a.LocalDate, a.StartMinutes, a.DurationMinutes)
	return err
}

// unmarkFlexible pins an allocation where it is.
func unmarkFlexible(ctx context.Context, db database.SQLExecutor, allocationID string) error {
	_, err := db.ExecContext(ctx, `DELETE FROM calendar_flexible_blocks WHERE allocation_id=?`, allocationID)
	return err
}

// FlexibleBlock is an accepted block the placer owns.
type FlexibleBlock struct {
	AllocationID, WorkItemID, LocalDate string
	StartMinutes, DurationMinutes       int
	// WorkOpen is true while the block's work is still open, so a block whose
	// time has passed is a miss worth keeping, not a demand to re-place.
	WorkOpen bool
}

func (b FlexibleBlock) end() int { return b.StartMinutes + b.DurationMinutes }

// Horizon is what the placer sees: the owner's days from today, with every
// flexible block that has not started left out so it can be placed again.
type Horizon struct {
	Today     string
	NowMinute int
	Days      []placement.Day
	// Blocks are the flexible blocks still owned by the placer, by work item.
	Blocks map[string][]FlexibleBlock
	// Missed are flexible blocks whose time has passed with their work still
	// open, by work item. They are kept as history (state "missed") instead
	// of being moved forward, so Today and the Calendar can show what slipped.
	Missed map[string][]FlexibleBlock
	// Committed is, per work item, the minutes on blocks that stay where
	// they are from now on: blocks the owner placed (pinned) and flexible
	// blocks already under way.
	Committed map[string]int
}

// UnderWay reports whether a block has started and not ended at the horizon's now.
func (h Horizon) UnderWay(b FlexibleBlock) bool {
	return b.LocalDate == h.Today && b.StartMinutes < h.NowMinute && b.end() > h.NowMinute
}

// passed reports whether a block's time is entirely in the past at the
// horizon's now: an earlier day, or a block that ended by now today.
func (h Horizon) passed(b FlexibleBlock) bool {
	return b.LocalDate < h.Today || (b.LocalDate == h.Today && b.end() <= h.NowMinute)
}

// startStep keeps placed starts on the quarter hour after now.
const startStep = 15

// ReadHorizon builds the placer's view of count days from today in the
// owner's timezone. Free time is the day's working hours less everything
// that needs the owner (calendar_sources "me" kinds), blocks the owner
// placed and blocks under way; today starts at the next quarter hour.
func ReadHorizon(ctx context.Context, db database.SQLExecutor, owner string, now time.Time, count int) (Horizon, error) {
	location, err := workspace.ReadTimezone(ctx, db, owner)
	if err != nil {
		return Horizon{}, err
	}
	local := now.In(location)
	out := Horizon{Today: local.Format(time.DateOnly), NowMinute: local.Hour()*60 + local.Minute(),
		Blocks: map[string][]FlexibleBlock{}, Missed: map[string][]FlexibleBlock{}, Committed: map[string]int{}}
	blocks, err := flexibleBlocks(ctx, db)
	if err != nil {
		return Horizon{}, err
	}
	// Blocks under way stay where they are. A block whose time has passed
	// while its work is still open is a miss: it is kept as history rather
	// than placed again. Every other flexible block is the placer's to place.
	owned := map[string]bool{}
	for _, block := range blocks {
		switch {
		case out.UnderWay(block):
			out.Committed[block.WorkItemID] += block.DurationMinutes
		case block.WorkOpen && out.passed(block):
			out.Missed[block.WorkItemID] = append(out.Missed[block.WorkItemID], block)
		default:
			owned[block.AllocationID] = true
			out.Blocks[block.WorkItemID] = append(out.Blocks[block.WorkItemID], block)
		}
	}
	// The day reads judge freshness and "now" at the pass's instant.
	r := &sqliteRepository{db: db, clock: passClock{Clock: schedule.System(), now: now}}
	first, _ := time.Parse(time.DateOnly, out.Today)
	for offset := range count {
		date := first.AddDate(0, 0, offset).Format(time.DateOnly)
		day, err := r.buildDaySchedule(ctx, db, owner, date, "", nil, func(a Allocation) bool { return owned[a.ID] })
		if err != nil {
			return Horizon{}, err
		}
		for _, a := range day.allocations {
			ended := date == out.Today && !a.Dated && a.StartMinutes+a.SetupMinutes+a.DurationMinutes <= out.NowMinute
			if a.Flexible || owned[a.ID] || a.WorkCompleted || ended {
				continue
			}
			out.Committed[a.WorkItemID] += a.DurationMinutes
		}
		free := day.freeIntervals(1)
		if offset == 0 {
			from := (out.NowMinute + startStep - 1) / startStep * startStep
			free = placement.Subtract(free, []placement.Interval{{Start: 0, End: from}})
		}
		civil, _ := time.Parse(time.DateOnly, date)
		out.Days = append(out.Days, placement.Day{Date: date, Weekday: (int(civil.Weekday())+6)%7 + 1, Free: free, Budget: day.breathingRoom()})
	}
	return out, nil
}

func flexibleBlocks(ctx context.Context, db database.SQLExecutor) ([]FlexibleBlock, error) {
	rows, err := db.QueryContext(ctx, `SELECT f.allocation_id,f.work_item_id,f.local_date,f.start_minutes,f.duration_minutes,
		w.status IN ('open','in_progress')
		FROM calendar_flexible_blocks f JOIN calendar_allocations a ON a.id=f.allocation_id
		JOIN work_items w ON w.id=f.work_item_id
		WHERE a.state='accepted' AND a.local_date=f.local_date AND a.start_minutes=f.start_minutes AND a.duration_minutes=f.duration_minutes
		AND NOT EXISTS(SELECT 1 FROM calendar_allocation_locks l WHERE l.allocation_id=a.id)
		ORDER BY f.work_item_id,f.local_date,f.start_minutes,f.allocation_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FlexibleBlock
	for rows.Next() {
		var b FlexibleBlock
		if err := rows.Scan(&b.AllocationID, &b.WorkItemID, &b.LocalDate, &b.StartMinutes, &b.DurationMinutes, &b.WorkOpen); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// FlexiblePlan is one placer pass: where each flexible item goes. Items not
// listed are no longer flexible; their future flexible blocks are freed.
type FlexiblePlan struct {
	Horizon Horizon
	Items   []FlexiblePlacement
}

// FlexiblePlacement is where one work item goes and how it fared.
type FlexiblePlacement struct {
	WorkItemID, Outcome, DueDate string
	Blocks                       []placement.Block
}

// ApplyFlexiblePlan moves the placer's blocks to the plan inside the
// caller's schedule write (ScheduleWrite), reusing allocation rows so a block
// keeps its identity as it moves. It reports whether anything on the calendar
// changed; an unchanged plan writes nothing and leaves the schedule revision
// alone.
func ApplyFlexiblePlan(ctx context.Context, tx *sql.Tx, now time.Time, plan FlexiblePlan) (bool, error) {
	changed, err := applyFlexiblePlan(ctx, tx, now, plan)
	if err != nil || !changed {
		return changed, err
	}
	return true, bumpScheduleRevision(ctx, tx)
}

func applyFlexiblePlan(ctx context.Context, tx *sql.Tx, now time.Time, plan FlexiblePlan) (bool, error) {
	changed := false
	listed := map[string]bool{}
	stamp := now.UTC().Format(time.RFC3339Nano)
	for _, item := range plan.Items {
		listed[item.WorkItemID] = true
		moved, err := placeFlexibleItem(ctx, tx, now, plan.Horizon.Blocks[item.WorkItemID], item.WorkItemID, item.Blocks)
		if err != nil {
			return false, err
		}
		changed = changed || moved
		if _, err := tx.ExecContext(ctx, `INSERT INTO calendar_flexible_work(work_item_id,outcome,due_date,updated_at) VALUES(?,?,?,?)
			ON CONFLICT(work_item_id) DO UPDATE SET outcome=excluded.outcome,due_date=excluded.due_date,updated_at=excluded.updated_at
			WHERE outcome<>excluded.outcome OR due_date<>excluded.due_date`, item.WorkItemID, item.Outcome, item.DueDate, stamp); err != nil {
			return false, err
		}
	}
	for workID, blocks := range plan.Horizon.Blocks {
		if listed[workID] {
			continue
		}
		moved, err := placeFlexibleItem(ctx, tx, now, blocks, workID, nil)
		if err != nil {
			return false, err
		}
		changed = changed || moved
	}
	rows, err := tx.QueryContext(ctx, `SELECT work_item_id FROM calendar_flexible_work`)
	if err != nil {
		return false, err
	}
	var stale []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return false, errors.Join(err, rows.Close())
		}
		if !listed[id] {
			stale = append(stale, id)
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return false, err
	}
	for _, id := range stale {
		if _, err := tx.ExecContext(ctx, `DELETE FROM calendar_flexible_work WHERE work_item_id=?`, id); err != nil {
			return false, err
		}
	}
	// Blocks whose time has passed with their work still open are kept as
	// honest history: they stop counting and stop being placed, but they stay
	// on their original day so Today and the Calendar can show the miss.
	for _, blocks := range plan.Horizon.Missed {
		for _, block := range blocks {
			result, err := tx.ExecContext(ctx, `UPDATE calendar_allocations SET state='missed' WHERE id=? AND state='accepted'`, block.AllocationID)
			if err != nil {
				return false, err
			}
			if n, err := result.RowsAffected(); err == nil && n > 0 {
				changed = true
			}
		}
	}
	// Rows for blocks the owner moved, or that ended or were canceled, are
	// dropped so they can never match again by coincidence.
	_, err = tx.ExecContext(ctx, `DELETE FROM calendar_flexible_blocks WHERE allocation_id NOT IN (
		SELECT a.id FROM calendar_allocations a JOIN calendar_flexible_blocks f ON f.allocation_id=a.id
		WHERE a.state='accepted' AND a.local_date=f.local_date AND a.start_minutes=f.start_minutes AND a.duration_minutes=f.duration_minutes)`)
	return changed, err
}

// placeFlexibleItem turns the item's current flexible blocks into want:
// existing rows move in order, extra rows are canceled, missing ones added.
func placeFlexibleItem(ctx context.Context, tx *sql.Tx, now time.Time, current []FlexibleBlock, workID string, want []placement.Block) (bool, error) {
	changed := false
	for i, block := range want {
		if i < len(current) {
			a, err := loadAllocation(ctx, tx, current[i].AllocationID)
			if err != nil {
				return false, err
			}
			if a.LocalDate == block.Date && a.StartMinutes == block.Start && a.DurationMinutes == block.Minutes {
				continue
			}
			a.LocalDate, a.StartMinutes, a.DurationMinutes = block.Date, block.Start, block.Minutes
			if err := updateAllocation(ctx, tx, &a); err != nil {
				return false, err
			}
			if err := markFlexible(ctx, tx, a); err != nil {
				return false, err
			}
			changed = true
			continue
		}
		a := Allocation{ID: uuid.NewString(), WorkItemID: workID, LocalDate: block.Date, StartMinutes: block.Start,
			DurationMinutes: block.Minutes, State: "accepted", CreatedAt: now.UTC(), Revision: 1}
		if err := insertAllocation(ctx, tx, a); err != nil {
			return false, err
		}
		if err := markFlexible(ctx, tx, a); err != nil {
			return false, err
		}
		changed = true
	}
	for i := len(want); i < len(current); i++ {
		a, err := loadAllocation(ctx, tx, current[i].AllocationID)
		if err != nil {
			return false, err
		}
		a.State = "canceled"
		if err := updateAllocation(ctx, tx, &a); err != nil {
			return false, err
		}
		changed = true
	}
	return changed, nil
}

// FlexibleStanding is how the placer last fared with one work item.
type FlexibleStanding struct{ Outcome, DueDate string }

// FlexibleStandings maps work item ids to their stored placement standing.
func FlexibleStandings(ctx context.Context, db database.SQLExecutor, workIDs []string) (map[string]FlexibleStanding, error) {
	out := map[string]FlexibleStanding{}
	if len(workIDs) == 0 {
		return out, nil
	}
	args := make([]any, len(workIDs))
	for i, id := range workIDs {
		args[i] = id
	}
	rows, err := db.QueryContext(ctx, `SELECT work_item_id,outcome,due_date FROM calendar_flexible_work WHERE work_item_id IN (?`+strings.Repeat(",?", len(workIDs)-1)+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var standing FlexibleStanding
		if err := rows.Scan(&id, &standing.Outcome, &standing.DueDate); err != nil {
			return nil, err
		}
		out[id] = standing
	}
	return out, rows.Err()
}

// PlacementState is the placer's bookkeeping for one workspace.
type PlacementState struct {
	OwnerSubject, Fingerprint, PlacedDay string
	PlacedAt                             time.Time
}

// ReadPlacementState returns the zero state before the first pass.
func ReadPlacementState(ctx context.Context, db database.SQLExecutor) (PlacementState, error) {
	var state PlacementState
	var placedAt string
	err := db.QueryRowContext(ctx, `SELECT owner_subject,fingerprint,placed_day,placed_at FROM calendar_placement_state WHERE id='default'`).
		Scan(&state.OwnerSubject, &state.Fingerprint, &state.PlacedDay, &placedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return PlacementState{}, nil
	}
	if err != nil {
		return PlacementState{}, err
	}
	if placedAt != "" {
		if state.PlacedAt, err = time.Parse(time.RFC3339Nano, placedAt); err != nil {
			return PlacementState{}, ErrInvalidCalendarData{Field: "placement time"}
		}
	}
	return state, nil
}

// SavePlacementState records a finished pass.
func SavePlacementState(ctx context.Context, db database.SQLExecutor, state PlacementState) error {
	_, err := db.ExecContext(ctx, `INSERT INTO calendar_placement_state(id,owner_subject,fingerprint,placed_day,placed_at) VALUES('default',?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET owner_subject=excluded.owner_subject,fingerprint=excluded.fingerprint,placed_day=excluded.placed_day,placed_at=excluded.placed_at`,
		state.OwnerSubject, state.Fingerprint, state.PlacedDay, state.PlacedAt.UTC().Format(time.RFC3339Nano))
	return err
}

// PlacementFingerprint summarizes every input that can change where flexible
// work goes: the schedule, work, events, routines, hours, profile, imported
// calendars, source kinds and time requests. Equal fingerprints mean a pass
// would change nothing (until the day or the clock moves on).
func PlacementFingerprint(ctx context.Context, db database.SQLExecutor) (string, error) {
	var parts []string
	for _, query := range fingerprintQueries {
		var value sql.NullString
		err := db.QueryRowContext(ctx, query).Scan(&value)
		if err != nil && !strings.Contains(err.Error(), "no such table") {
			return "", fmt.Errorf("placement fingerprint: %w", err)
		}
		parts = append(parts, value.String)
	}
	return strings.Join(parts, "|"), nil
}

var fingerprintQueries = []string{
	`SELECT revision FROM calendar_schedule_state WHERE id='default'`,
	`SELECT COUNT(*)||':'||COALESCE(MAX(updated_at),'')||':'||COALESCE(SUM(revision),0) FROM work_items`,
	`SELECT COUNT(*)||':'||COALESCE(SUM(revision),0) FROM work_session_policies`,
	`SELECT COUNT(*)||':'||COALESCE(MAX(updated_at),'')||':'||COALESCE(SUM(revision),0) FROM calendar_events`,
	`SELECT COUNT(*) FROM calendar_event_cancellations`,
	`SELECT COUNT(*)||':'||COALESCE(SUM(revision),0) FROM routines`,
	`SELECT COUNT(*)||':'||COALESCE(SUM(revision),0) FROM routine_occurrence_overrides`,
	`SELECT COUNT(*)||':'||COALESCE(SUM(revision),0) FROM routine_occurrence_reschedules`,
	`SELECT COUNT(*)||':'||COALESCE(SUM(revision),0) FROM actor_planning_profiles`,
	`SELECT COUNT(*)||':'||COALESCE(MAX(set_at),'') FROM actor_weekly_hours_state`,
	`SELECT COUNT(*)||':'||COALESCE(SUM(revision),0) FROM actor_availability_rules`,
	`SELECT COUNT(*)||':'||COALESCE(SUM(revision),0) FROM actor_availability_exceptions`,
	`SELECT COUNT(*)||':'||COALESCE(MAX(updated_at),'') FROM imported_events`,
	`SELECT COUNT(*)||':'||COALESCE(SUM(revision),0) FROM calendar_source_settings`,
	`SELECT COUNT(*)||':'||COALESCE(SUM(minutes),0) FROM actor_flexible_defaults`,
	`SELECT COUNT(*)||':'||COALESCE(MAX(revision),0) FROM time_requests`,
	`SELECT GROUP_CONCAT(app_id||'='||policy) FROM request_app_policies`,
	// Reminder settings decide each placed request's planner_reminds.
	`SELECT COALESCE(SUM(revision),0) FROM reminder_preferences`,
	// Portfolio's actions and operator time join the pass as requests.
	`SELECT COALESCE(MAX(json_extract(last_good_json,'$.revision')),'') FROM portfolio_schedule_state`,
}

// WorkBlocks lists each work item's accepted blocks on or after from, in time
// order. Flexible tells the planner's blocks from those the owner placed.
func WorkBlocks(ctx context.Context, db database.SQLExecutor, workIDs []string, from string) (map[string][]Allocation, error) {
	out := map[string][]Allocation{}
	if len(workIDs) == 0 {
		return out, nil
	}
	args := []any{from}
	for _, id := range workIDs {
		args = append(args, id)
	}
	rows, err := db.QueryContext(ctx, `SELECT `+allocationColumns+allocationJoins+`WHERE a.state='accepted' AND a.local_date>=?
		AND a.work_item_id IN (?`+strings.Repeat(",?", len(workIDs)-1)+`) ORDER BY a.local_date,a.start_minutes,a.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		a, err := scanAllocation(rows)
		if err != nil {
			return nil, err
		}
		out[a.WorkItemID] = append(out[a.WorkItemID], a)
	}
	return out, rows.Err()
}

// passClock reads one pass's instant as now.
type passClock struct {
	schedule.Clock
	now time.Time
}

func (c passClock) Now() time.Time { return c.now }
