package calendar

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"personal-planner/internal/sessionpolicy"
	"personal-planner/internal/workdeps"
	"personal-planner/internal/workspace"

	"github.com/vrooli/api-core/schedule"
)

const (
	tuesday   = "2026-12-01"
	wednesday = "2026-12-02"
)

func setupScheduleTest(t *testing.T) (*sql.DB, Service, EventService) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(t.TempDir(), "schedule.sqlite")+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(4)
	workSchema, err := os.ReadFile("../work/schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, schema := range []string{string(workSchema), workspace.Schema(), calendarWithWorkPolicySchema(), workdeps.Schema()} {
		if _, err := db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO work_items(id,title,remaining_minutes,original_estimate_minutes,created_at,updated_at)
		VALUES('work-1','Draft',90,90,'2026-11-30T09:00:00Z','2026-11-30T09:00:00Z'),
		('work-2','Review',40,40,'2026-11-30T09:00:00Z','2026-11-30T09:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLiteRepository(db, schedule.NewFake(time.Date(2026, 11, 30, 8, 0, 0, 0, time.UTC)))
	return db, NewService(repo), NewEventService(repo.(EventRepository))
}

func calendarWithWorkPolicySchema() string { return Schema() + sessionpolicy.Schema() }

func assertDaySchedule(t *testing.T, svc Service, ctx context.Context, date string, effort, dated, timed, breathing int) {
	t.Helper()
	day, err := svc.ListToday(ctx, date)
	if err != nil {
		t.Fatal(err)
	}
	if day.PlannedMinutes != effort || day.DatedDemandMinutes != dated || day.TimedOccupancyMinutes != timed || day.BreathingRoomMinutes != breathing {
		t.Fatalf("%s totals = effort %d, dated %d, timed occupancy %d, breathing room %d", date, day.PlannedMinutes, day.DatedDemandMinutes, day.TimedOccupancyMinutes, day.BreathingRoomMinutes)
	}
}

func TestAllocationCommandDoesNotRecordReceiptWhenUpdateSkipsRow(t *testing.T) {
	db, svc, _ := setupScheduleTest(t)
	ctx := t.Context()
	accepted, err := svc.Create(ctx, CreateInput{WorkItemID: "work-1", LocalDate: tuesday, StartMinutes: 540, DurationMinutes: 30})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TRIGGER skip_allocation_update BEFORE UPDATE ON calendar_allocations
		BEGIN SELECT RAISE(IGNORE); END;`); err != nil {
		t.Fatal(err)
	}
	change := ChangeAllocationInput{AllocationID: accepted.ID, ExpectedRevision: accepted.Revision, IdempotencyKey: "cancel-skipped", Cancel: true}
	if _, err := svc.ChangeAllocation(ctx, change); !errors.As(err, new(ErrAllocationRevisionConflict)) {
		t.Fatalf("skipped update should return a revision conflict, got %v", err)
	}
	day, err := svc.ListToday(ctx, tuesday)
	if err != nil || len(day.Allocations) != 1 || day.Allocations[0].Revision != accepted.Revision {
		t.Fatalf("skipped update changed allocation state: %#v, %v", day.Allocations, err)
	}
	if _, err := db.Exec("DROP TRIGGER skip_allocation_update"); err != nil {
		t.Fatal(err)
	}
	canceled, err := svc.ChangeAllocation(ctx, change)
	if err != nil || len(canceled) != 1 || canceled[0].State != "canceled" || canceled[0].Revision != accepted.Revision+1 {
		t.Fatalf("same command should apply once after recovery: %#v, %v", canceled, err)
	}
}

// [REQ:PLAN-P0-003] F02/T04 conserves demand across split, move, cancel and retry.
func TestScheduleDatedDemandSplitMoveCancelConservesEffort(t *testing.T) {
	db, svc, _ := setupScheduleTest(t)
	ctx := eventOwnerContext("owner")
	create := CreateInput{WorkItemID: "work-1", LocalDate: tuesday, DurationMinutes: 90, Dated: true, IdempotencyKey: "assign-tuesday"}
	dated, err := svc.Create(ctx, create)
	if err != nil || !dated.Dated || dated.Revision != 1 {
		t.Fatalf("assign = %#v, %v", dated, err)
	}
	assertDaySchedule(t, svc, ctx, tuesday, 90, 90, 0, 390)

	split := ChangeAllocationInput{AllocationID: dated.ID, ExpectedRevision: dated.Revision, IdempotencyKey: "split-session",
		Split: &AllocationSplit{LocalDate: tuesday, StartMinutes: 600, DurationMinutes: 30, SetupMinutes: 5}}
	// An injected receipt failure must roll back both allocation edits.
	if _, err := db.Exec(`CREATE TRIGGER reject_split_receipt BEFORE INSERT ON calendar_schedule_commands
		WHEN NEW.idempotency_key='split-session' BEGIN SELECT RAISE(ABORT,'planted receipt failure'); END;`); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ChangeAllocation(ctx, split); err == nil {
		t.Fatal("expected planted failure")
	}
	assertDaySchedule(t, svc, ctx, tuesday, 90, 90, 0, 390)
	if _, err := db.Exec("DROP TRIGGER reject_split_receipt"); err != nil {
		t.Fatal(err)
	}
	parts, err := svc.ChangeAllocation(ctx, split)
	if err != nil || len(parts) != 2 || parts[0].ID != dated.ID || parts[0].Revision != 2 || parts[1].ParentAllocationID != dated.ID {
		t.Fatalf("split = %#v, %v", parts, err)
	}
	assertDaySchedule(t, svc, ctx, tuesday, 90, 60, 35, 385)
	replay, err := svc.ChangeAllocation(ctx, split)
	if err != nil || len(replay) != 2 || replay[1].ID != parts[1].ID {
		t.Fatalf("split retry = %#v, %v", replay, err)
	}
	session := parts[1]
	move := ChangeAllocationInput{AllocationID: session.ID, ExpectedRevision: session.Revision, IdempotencyKey: "move-session",
		Move: &AllocationMove{LocalDate: wednesday, StartMinutes: 630}}
	moved, err := svc.ChangeAllocation(ctx, move)
	if err != nil || len(moved) != 1 || moved[0].ID != session.ID || moved[0].ParentAllocationID != dated.ID || moved[0].Revision != 2 {
		t.Fatalf("move = %#v, %v", moved, err)
	}
	assertDaySchedule(t, svc, ctx, tuesday, 60, 60, 0, 420)
	assertDaySchedule(t, svc, ctx, wednesday, 30, 0, 35, 445)
	t.Log("F02: Tuesday 90 dated becomes 60 dated + 30 timed with 5 setup (90 active, 95 occupied); moving keeps Tuesday 60 and Wednesday 35 occupied on the same Work item and parent")
	if _, err := svc.Create(ctx, CreateInput{WorkItemID: "work-1", LocalDate: wednesday, StartMinutes: 720, DurationMinutes: 1}); !errors.As(err, new(ErrDemandExceeded)) {
		t.Fatalf("duplicate assignment was not refused: %v", err)
	}
	canceled, err := svc.ChangeAllocation(ctx, ChangeAllocationInput{AllocationID: session.ID, ExpectedRevision: 2, IdempotencyKey: "cancel-session", Cancel: true})
	if err != nil || len(canceled) != 1 || canceled[0].ParentAllocationID != dated.ID || canceled[0].State != "canceled" {
		t.Fatalf("cancel = %#v, %v", canceled, err)
	}
	assertDaySchedule(t, svc, ctx, wednesday, 0, 0, 0, 480)
	p, err := svc.Preview(ctx, PreviewInput{WorkItemID: "work-1", LocalDate: wednesday, StartMinutes: 720, DurationMinutes: 30})
	if err != nil || p.State != "feasible" {
		t.Fatalf("canceled effort should return to unscheduled demand: %#v, %v", p, err)
	}
	replayedCreate, err := svc.Create(ctx, create)
	if err != nil || replayedCreate.ID != dated.ID || replayedCreate.DurationMinutes != 90 || replayedCreate.Revision != 1 {
		t.Fatalf("create receipt drifted after split: %#v, %v", replayedCreate, err)
	}
	assertDaySchedule(t, svc, ctx, tuesday, 60, 60, 0, 420)
}

// [REQ:PLAN-P1-002]
func TestScheduleProposalSnapshotAndPartialApply(t *testing.T) {
	db, svc, events := setupScheduleTest(t)
	ctx := eventOwnerContext("owner")
	if _, err := db.Exec(`INSERT INTO actor_availability_rules VALUES('owner','wednesday',3,540,1020,'UTC','','',0,1);
		INSERT INTO actor_availability_exceptions VALUES('owner','protected','2026-12-02',540,600,'protected','Focus',1);`); err != nil {
		t.Fatal(err)
	}
	e, err := events.Create(ctx, CreateEventInput{IdempotencyKey: "busy", Event: Event{Title: "Appointment", Timezone: "UTC", Availability: "busy", StartAt: "2026-12-02T10:00:00Z", EndAt: "2026-12-02T11:00:00Z"}})
	if err != nil {
		t.Fatal(err)
	}
	p, err := svc.PreviewSchedule(ctx, SchedulePreviewInput{LocalDate: wednesday, StartMinutes: 540, WorkItemIDs: []string{"work-1", "work-2"}})
	if err != nil || len(p.Placements) != 2 || p.Placements[0].StartMinutes != 660 || p.Placements[1].StartMinutes != 750 {
		t.Fatalf("proposal used native busy or protected time: %#v, %v", p, err)
	}
	assertDaySchedule(t, svc, ctx, wednesday, 0, 0, 0, 300)
	apply := ApplyScheduleProposalInput{ProposalID: p.ID, ExpectedRevision: p.BaseRevision, IdempotencyKey: "partial", SelectedWorkItemIDs: []string{"work-2"}}

	// A change outside the selected sessions still changes the allocation day's
	// available budget and must be reviewed before using the old proposal.
	if _, err := events.SetCanceled(ctx, e.ID, e.Revision, true); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ApplyScheduleProposal(ctx, apply); !errors.As(err, new(ErrStaleProposalConstraints)) {
		t.Fatalf("wanted stale day after changing native busy time, got %v", err)
	}
	p, err = svc.PreviewSchedule(ctx, SchedulePreviewInput{LocalDate: wednesday, StartMinutes: 540, WorkItemIDs: []string{"work-1", "work-2"}})
	if err != nil {
		t.Fatal(err)
	}
	apply.ProposalID, apply.ExpectedRevision = p.ID, p.BaseRevision
	if _, err := db.Exec(`UPDATE work_items SET remaining_minutes=41 WHERE id='work-2'`); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ApplyScheduleProposal(ctx, apply); !errors.As(err, new(ErrStaleProposalDemand)) {
		t.Fatalf("wanted stale demand after changed effort, got %v", err)
	}
	if _, err := db.Exec(`UPDATE work_items SET remaining_minutes=40 WHERE id='work-2'`); err != nil {
		t.Fatal(err)
	}
	allocations, err := svc.ApplyScheduleProposal(ctx, apply)
	if err != nil || len(allocations) != 1 || allocations[0].WorkItemID != "work-2" {
		t.Fatalf("partial apply = %#v, %v", allocations, err)
	}
	replay, err := svc.ApplyScheduleProposal(ctx, apply)
	if err != nil || len(replay) != 1 || replay[0].ID != allocations[0].ID {
		t.Fatalf("partial replay = %#v, %v", replay, err)
	}
	apply.SelectedWorkItemIDs = []string{"work-1"}
	if _, err := svc.ApplyScheduleProposal(ctx, apply); !errors.As(err, new(ErrScheduleCommandConflict)) {
		t.Fatalf("changed retry payload = %v", err)
	}
}

// [REQ:PLAN-P1-002]
func TestScheduleConcurrentApplyAndConditionalUndo(t *testing.T) {
	_, svc, _ := setupScheduleTest(t)
	ctx := context.Background()
	input := PreviewInput{WorkItemID: "work-1", LocalDate: wednesday, StartMinutes: 600, DurationMinutes: 30}
	p, err := svc.Preview(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	stale, err := svc.Preview(ctx, PreviewInput{WorkItemID: "work-2", LocalDate: wednesday, StartMinutes: 700, DurationMinutes: 10})
	if err != nil {
		t.Fatal(err)
	}
	apply := ApplyProposalInput{ProposalID: p.ID, ExpectedRevision: p.BaseRevision, IdempotencyKey: "uncertain-command"}
	type outcome struct {
		a   Allocation
		err error
	}
	var team sync.WaitGroup
	results := make(chan outcome, 8)
	for i := 0; i < cap(results); i++ {
		team.Add(1)
		go func() {
			defer team.Done()
			a, err := svc.ApplyProposal(ctx, apply)
			results <- outcome{a, err}
		}()
	}
	team.Wait()
	close(results)
	var first Allocation
	for result := range results {
		if result.err != nil || first.ID != "" && first.ID != result.a.ID {
			t.Fatalf("concurrent apply = %#v, %v", result.a, result.err)
		}
		first = result.a
	}
	assertDaySchedule(t, svc, ctx, wednesday, 30, 0, 30, 450)
	if _, err := svc.ApplyProposal(ctx, ApplyProposalInput{ProposalID: stale.ID, ExpectedRevision: stale.BaseRevision + 1, IdempotencyKey: "stale"}); !errors.As(err, new(ErrScheduleRevisionConflict)) {
		t.Fatalf("newer expected revision revived stale proposal: %v", err)
	}
	undo := UndoProposalInput{ProposalID: p.ID, IdempotencyKey: "undo"}
	out, err := svc.UndoProposal(ctx, undo)
	if err != nil || len(out.Allocations) != 1 || out.Allocations[0].ID != first.ID || out.Allocations[0].State != "canceled" {
		t.Fatalf("direct undo = %#v, %v", out, err)
	}
	replay, err := svc.UndoProposal(ctx, undo)
	if err != nil || len(replay.Allocations) != 1 || replay.Allocations[0].Revision != out.Allocations[0].Revision {
		t.Fatalf("undo retry = %#v, %v", replay, err)
	}
	assertDaySchedule(t, svc, ctx, wednesday, 0, 0, 0, 480)
	accepted, err := svc.ApplyProposal(ctx, apply)
	if err != nil || accepted.ID != first.ID || accepted.State != "accepted" || accepted.Revision != 1 {
		t.Fatalf("original apply receipt should survive undo: %#v, %v", accepted, err)
	}

	p, err = svc.Preview(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	apply = ApplyProposalInput{ProposalID: p.ID, ExpectedRevision: p.BaseRevision, IdempotencyKey: "second"}
	second, err := svc.ApplyProposal(ctx, apply)
	if err != nil {
		t.Fatal(err)
	}
	moved, err := svc.ChangeAllocation(ctx, ChangeAllocationInput{AllocationID: second.ID, ExpectedRevision: second.Revision,
		IdempotencyKey: "intervening-move", Move: &AllocationMove{LocalDate: tuesday, StartMinutes: 800}})
	if err != nil || len(moved) != 1 {
		t.Fatalf("intervening move = %#v, %v", moved, err)
	}
	out, err = svc.UndoProposal(ctx, UndoProposalInput{ProposalID: p.ID, IdempotencyKey: "review-move"})
	if err != nil || len(out.Allocations) != 0 || len(out.ReversePreview) != 1 || out.ReversePreview[0].LocalDate != tuesday || out.ReversePreview[0].Revision != moved[0].Revision {
		t.Fatalf("expected reverse preview after intervening move: %#v, %v", out, err)
	}
	assertDaySchedule(t, svc, ctx, tuesday, 30, 0, 30, 450)
}
