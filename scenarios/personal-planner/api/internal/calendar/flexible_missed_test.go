package calendar

import (
	"testing"
	"time"
)

// A flexible block whose time passed with its work still open is kept as
// "missed" history instead of being moved forward, so Today and the Calendar
// can show what slipped and where it went. The pass never counts a miss.
func TestPassedFlexibleBlockIsKeptAsMissedHistory(t *testing.T) {
	db, _, _ := setupScheduleTest(t)
	ctx := t.Context()
	if _, err := db.Exec(`INSERT INTO calendar_allocations(id,work_item_id,local_date,start_minutes,duration_minutes,state,created_at)
		VALUES('past','work-1','2026-11-28',600,90,'accepted','2026-11-27T12:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO calendar_flexible_blocks(allocation_id,work_item_id,local_date,start_minutes,duration_minutes)
		VALUES('past','work-1','2026-11-28',600,90)`); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 11, 30, 8, 0, 0, 0, time.UTC)
	horizon, err := ReadHorizon(ctx, db, "owner", now, 3)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(horizon.Missed["work-1"]); got != 1 {
		t.Fatalf("missed blocks = %d, want 1", got)
	}
	if got := len(horizon.Blocks["work-1"]); got != 0 {
		t.Fatalf("re-placeable blocks = %d, want 0", got)
	}

	tx, err := ScheduleWrite(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyFlexiblePlan(ctx, tx, now, FlexiblePlan{Horizon: horizon}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	var state string
	if err := db.QueryRow(`SELECT state FROM calendar_allocations WHERE id='past'`).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "missed" {
		t.Fatalf("state = %q, want missed", state)
	}
	// A miss no longer holds time or gets placed again.
	blocks, err := flexibleBlocks(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 0 {
		t.Fatalf("flexible blocks after a miss = %d, want 0", len(blocks))
	}
}

// A block whose time has not come is still the placer's to move: the missed
// case is only for work that is genuinely past.
func TestFutureFlexibleBlockStaysRePlaceable(t *testing.T) {
	db, _, _ := setupScheduleTest(t)
	ctx := t.Context()
	if _, err := db.Exec(`INSERT INTO calendar_allocations(id,work_item_id,local_date,start_minutes,duration_minutes,state,created_at)
		VALUES('future','work-1','2026-12-02',600,90,'accepted','2026-11-30T09:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO calendar_flexible_blocks(allocation_id,work_item_id,local_date,start_minutes,duration_minutes)
		VALUES('future','work-1','2026-12-02',600,90)`); err != nil {
		t.Fatal(err)
	}

	horizon, err := ReadHorizon(ctx, db, "owner", time.Date(2026, 11, 30, 8, 0, 0, 0, time.UTC), 5)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(horizon.Missed["work-1"]); got != 0 {
		t.Fatalf("missed blocks = %d, want 0", got)
	}
	if got := len(horizon.Blocks["work-1"]); got != 1 {
		t.Fatalf("re-placeable blocks = %d, want 1", got)
	}
}
