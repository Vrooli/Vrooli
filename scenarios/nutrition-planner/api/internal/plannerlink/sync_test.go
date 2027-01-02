package plannerlink

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/timing"
)

type fakePlanner struct {
	down      bool
	refuse    string
	reminds   bool
	revision  int64
	upserts   []Request
	withdrawn []string
	placed    map[string]View
	changes   []View
}

func (f *fakePlanner) Upsert(_ context.Context, request Request) (View, error) {
	if f.down {
		return View{}, errors.Join(ErrPlannerUnavailable, errors.New("connection refused"))
	}
	f.upserts = append(f.upserts, request)
	if request.Kind == f.refuse {
		return View{}, errors.Join(ErrRefused, errors.New("unknown kind"))
	}
	f.revision++
	view := View{ExternalID: request.ExternalID, State: StatePlaced, PlannerReminds: f.reminds, Revision: f.revision,
		Placement: &Placement{Date: request.DueDate, StartMinute: request.Preferred[0].StartMinute, Minutes: request.Minutes}}
	if f.placed == nil {
		f.placed = map[string]View{}
	}
	f.placed[request.ExternalID] = view
	return view, nil
}

func (f *fakePlanner) Withdraw(_ context.Context, id string) (View, error) {
	if f.down {
		return View{}, ErrPlannerUnavailable
	}
	f.withdrawn = append(f.withdrawn, id)
	f.revision++
	return View{ExternalID: id, State: StateWithdrawn, Revision: f.revision}, nil
}

func (f *fakePlanner) List(_ context.Context, since int64) ([]View, error) {
	if f.down {
		return nil, ErrPlannerUnavailable
	}
	var result []View
	for _, view := range f.changes {
		if view.Revision > since {
			result = append(result, view)
		}
	}
	return result, nil
}

func openStore(t *testing.T) Store {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	return NewStore(db)
}

// workload is a Monday dinner cooked fresh (25 min hands-on, 55 min in all)
// and a Tuesday lunch batch whose leftovers feed Wednesday.
func workload() planning.PrepWorkload {
	return planning.PrepWorkload{Days: []planning.PrepDay{
		{Date: "2026-12-21", Meals: []planning.PrepMeal{{SlotName: "dinner", RecipeName: "Lentil soup", RecipeID: "r1", Revision: 2}},
			Tasks: []planning.PrepTask{{SlotName: "dinner", StartMinute: 0, ActiveMinutes: 15}, {SlotName: "dinner", StartMinute: 15, ActiveMinutes: 10, PassiveMinutes: 30}}},
		{Date: "2026-12-22", Meals: []planning.PrepMeal{{SlotName: "lunch", RecipeName: "Chili", RecipeID: "r2", Revision: 1, BatchYield: "6"}},
			Tasks: []planning.PrepTask{{SlotName: "lunch", StartMinute: 0, ActiveMinutes: 40}}},
		{Date: "2026-12-23", Meals: []planning.PrepMeal{
			{SlotName: "lunch", RecipeName: "Chili", RecipeID: "r2", Revision: 1, LeftoverFrom: &planning.PrepSlot{Date: "2026-12-22", SlotName: "lunch"}},
			{SlotName: "dinner", RecipeName: "Mystery", RecipeID: "r3", Revision: 1, Unknown: "missing_timing"},
		}},
	}}
}

func TestBuildRequestsPrepAndCookWithLearnedWindows(t *testing.T) {
	desired := Build("ws", workload(), timing.Learn(nil, "2026-12-19"), "2026-12-19", "2027-01-02", "http://nooch.test/")
	if len(desired) != 2 {
		t.Fatalf("only the fresh dinner and the batch need the owner: %+v", desired)
	}
	cook, prep := desired[0], desired[1]
	if cook.Kind != KindCook || cook.Minutes != 25 || cook.Title != "Cook Lentil soup" || !cook.NeedsMe || cook.Hint != HintAuto ||
		cook.EarliestDate != "2026-12-21" || cook.DueDate != "2026-12-21" {
		t.Fatalf("cook request = %+v", cook.Request)
	}
	// Dinner defaults to 18:00–19:30; the soup takes 55 minutes from start to table.
	if got := cook.Preferred[0]; got.StartMinute != 18*60-55 || got.EndMinute != 19*60+30-55 || len(got.Weekdays) != 5 {
		t.Fatalf("cook window should finish by dinner: %+v", got)
	}
	if prep.Kind != KindPrep || prep.Title != "Prep Chili" || prep.Minutes != 40 {
		t.Fatalf("batch should be prep: %+v", prep.Request)
	}
	if cook.OpenURL != "http://nooch.test/week?date=2026-12-21&range=day&start=2026-12-21&view=time-cost#week-meal-2026-12-21-dinner" {
		t.Fatalf("open url = %s", cook.OpenURL)
	}
	again := Build("ws", workload(), timing.Learn(nil, "2026-12-19"), "2026-12-19", "2027-01-02", "")
	if again[0].SourceRevision != cook.SourceRevision || again[0].ExternalID != cook.ExternalID {
		t.Fatalf("an unchanged plan must keep its identity and revision")
	}
	if other := Build("ws2", workload(), timing.Learn(nil, "2026-12-19"), "2026-12-19", "2027-01-02", ""); other[0].ExternalID == cook.ExternalID {
		t.Fatalf("external ids must be workspace scoped")
	}
}

func TestSyncDeliversOnceWithdrawsAndPullsMoves(t *testing.T) {
	ctx := context.Background()
	store := openStore(t)
	planner := &fakePlanner{reminds: true}
	syncer := Syncer{Store: store, Client: planner}
	now := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	desired := Build("ws", workload(), timing.Learn(nil, "2026-12-19"), "2026-12-19", "2027-01-02", "")

	if err := syncer.Sync(ctx, "ws", desired, "2026-12-19", now); err != nil {
		t.Fatal(err)
	}
	if err := syncer.Sync(ctx, "ws", desired, "2026-12-19", now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if len(planner.upserts) != 2 {
		t.Fatalf("unchanged requests must be delivered once: %d upserts", len(planner.upserts))
	}
	blocks, _ := store.Blocks(ctx, "ws", "2026-12-19", "2027-01-02")
	if len(blocks) != 2 || blocks[0].State != StatePlaced || !blocks[0].PlannerReminds || blocks[0].Placement == nil {
		t.Fatalf("blocks = %+v", blocks)
	}

	// The owner drags the dinner block to 17:00 in the planner.
	moved := planner.placed[desired[0].ExternalID]
	planner.revision++
	moved.Revision, moved.Placement = planner.revision, &Placement{Date: "2026-12-21", StartMinute: 17 * 60, Minutes: 25}
	planner.changes = append(planner.changes, moved)
	// The plan drops the batch.
	if err := syncer.Sync(ctx, "ws", desired[:1], "2026-12-19", now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if len(planner.withdrawn) != 1 || planner.withdrawn[0] != desired[1].ExternalID {
		t.Fatalf("dropped batch should be withdrawn: %v", planner.withdrawn)
	}
	blocks, _ = store.Blocks(ctx, "ws", "2026-12-19", "2027-01-02")
	if blocks[0].Placement.StartMinute != 17*60 || blocks[1].State != StateWithdrawn || blocks[1].Wanted {
		t.Fatalf("after pull and withdraw: %+v", blocks)
	}
	connection, _ := store.Connection(ctx, "ws")
	if connection.State() != "connected" || connection.ListRevision != moved.Revision {
		t.Fatalf("connection = %+v", connection)
	}
}

func TestSyncMarksBlocksUnreachableAndRetries(t *testing.T) {
	ctx := context.Background()
	store := openStore(t)
	planner := &fakePlanner{down: true}
	syncer := Syncer{Store: store, Client: planner}
	now := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	desired := Build("ws", workload(), timing.Learn(nil, "2026-12-19"), "2026-12-19", "2027-01-02", "")

	if err := syncer.Sync(ctx, "ws", desired, "2026-12-19", now); err != nil {
		t.Fatalf("an outage is a state, not a failure: %v", err)
	}
	blocks, _ := store.Blocks(ctx, "ws", "2026-12-19", "2027-01-02")
	for _, block := range blocks {
		if block.State != StatePlannerUnreachable || block.PlannerReminds {
			t.Fatalf("undelivered blocks should be unreachable: %+v", block)
		}
	}
	connection, _ := store.Connection(ctx, "ws")
	if connection.State() != "unreachable" || connection.LastError == "" {
		t.Fatalf("connection = %+v", connection)
	}

	planner.down = false
	if err := syncer.Sync(ctx, "ws", desired, "2026-12-19", now.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	blocks, _ = store.Blocks(ctx, "ws", "2026-12-19", "2027-01-02")
	if len(planner.upserts) != 2 || blocks[0].State != StatePlaced {
		t.Fatalf("recovery should deliver the queued requests: %d %+v", len(planner.upserts), blocks)
	}
	if connection, _ := store.Connection(ctx, "ws"); connection.State() != "connected" {
		t.Fatalf("connection should recover: %+v", connection)
	}
}

// A prep or cook block whose meal day has passed must be retired, not kept
// wanted. While the request stays wanted the planner keeps the work open and
// re-places the missed block as its time passes, so a skipped or missed meal
// fills the calendar with repeats. Retiring a block is one bounded
// withdrawal; it must happen once and must not be revived by later passes.
func TestMissedBlockIsRetiredInsteadOfRescheduledForever(t *testing.T) {
	ctx := context.Background()
	store := openStore(t)
	planner := &fakePlanner{reminds: true}
	syncer := Syncer{Store: store, Client: planner}
	const monday, tuesday, wednesday = "2026-12-21", "2026-12-22", "2026-12-23"

	mondayDesired := Build("ws", workload(), timing.Learn(nil, monday), monday, monday, "")
	if len(mondayDesired) != 1 {
		t.Fatalf("fixture should need exactly Monday's dinner: %+v", mondayDesired)
	}
	if err := syncer.Sync(ctx, "ws", mondayDesired, monday, time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}

	// The next day the dinner is in the past and no longer part of what the
	// plan needs. A skipped or missed block lands here.
	tuesdayDesired := Build("ws", workload(), timing.Learn(nil, tuesday), tuesday, tuesday, "")
	if err := syncer.Sync(ctx, "ws", tuesdayDesired, tuesday, time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	blocks, err := store.Blocks(ctx, "ws", monday, wednesday)
	if err != nil {
		t.Fatal(err)
	}
	var past *Block
	for i := range blocks {
		if blocks[i].Date == monday {
			past = &blocks[i]
		}
	}
	if past == nil {
		t.Fatal("Monday's block should still be recorded as history")
	}
	if past.Wanted {
		t.Fatalf("a block past its meal day must stop being wanted, not be rescheduled: %+v", *past)
	}
	if past.State != StateWithdrawn {
		t.Fatalf("a retired block should be withdrawn: %+v", *past)
	}
	if got := countID(planner.withdrawn, mondayDesired[0].ExternalID); got != 1 {
		t.Fatalf("the missed block must be withdrawn exactly once, got %d: %v", got, planner.withdrawn)
	}
	if got := countRequest(planner.upserts, mondayDesired[0].ExternalID); got != 1 {
		t.Fatalf("retiring a block must not re-request it, got %d requests", got)
	}

	// A later pass must not revive, re-request, or re-withdraw the same block.
	if err := syncer.Sync(ctx, "ws", nil, wednesday, time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if got := countID(planner.withdrawn, mondayDesired[0].ExternalID); got != 1 {
		t.Fatalf("a retired block must not be withdrawn again, got %d: %v", got, planner.withdrawn)
	}
	if got := countRequest(planner.upserts, mondayDesired[0].ExternalID); got != 1 {
		t.Fatalf("a retired block must not be re-requested, got %d requests", got)
	}
}

func countID(ids []string, want string) int {
	count := 0
	for _, id := range ids {
		if id == want {
			count++
		}
	}
	return count
}

func countRequest(requests []Request, externalID string) int {
	count := 0
	for _, request := range requests {
		if request.ExternalID == externalID {
			count++
		}
	}
	return count
}

func TestUnavailableClientReportsThePlannerUnavailable(t *testing.T) {
	_, err := Unavailable{Reason: "not wired"}.Upsert(context.Background(), Request{})
	if !errors.Is(err, ErrPlannerUnavailable) {
		t.Fatalf("err = %v", err)
	}
}

func TestSyncKeepsARefusedRequestAndDeliversTheRest(t *testing.T) {
	ctx := context.Background()
	store := openStore(t)
	planner := &fakePlanner{refuse: KindPrep, reminds: true}
	syncer := Syncer{Store: store, Client: planner}
	now := time.Date(2026, 12, 19, 9, 0, 0, 0, time.UTC)
	desired := Build("ws", workload(), timing.Learn(nil, "2026-12-19"), "2026-12-19", "2027-01-02", "")

	if err := syncer.Sync(ctx, "ws", desired, "2026-12-19", now); err != nil {
		t.Fatalf("a refusal is a state, not a failure: %v", err)
	}
	blocks, _ := store.Blocks(ctx, "ws", "2026-12-19", "2027-01-02")
	states := map[string]State{}
	for _, block := range blocks {
		states[block.Kind] = block.State
	}
	if states[KindPrep] != StateRefused || states[KindCook] != StatePlaced {
		t.Fatalf("states = %v", states)
	}
	connection, _ := store.Connection(ctx, "ws")
	if connection.State() != "connected" || connection.LastError == "" {
		t.Fatalf("the planner answered, so it is connected and the refusal is kept: %+v", connection)
	}
	if err := syncer.Sync(ctx, "ws", desired, "2026-12-19", now.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if len(planner.upserts) != 2 {
		t.Fatalf("the same refused facts are not resent: %d upserts", len(planner.upserts))
	}
}

func TestWithdrawAfterLostUpsertReply(t *testing.T) {
	ctx := context.Background()
	planner := &fakePlanner{down: true}
	s := Syncer{Store: openStore(t), Client: planner}
	today := "2026-12-19"
	desired := Build("ws", workload(), timing.Learn(nil, today), today, "2027-01-02", "")
	if err := s.Sync(ctx, "ws", desired, today, time.Now()); err != nil {
		t.Fatal(err)
	}
	planner.down = false
	if err := s.Sync(ctx, "ws", nil, today, time.Now()); err != nil {
		t.Fatal(err)
	}
	if len(planner.withdrawn) != 2 {
		t.Fatalf("unconfirmed requests still need withdrawal: %v", planner.withdrawn)
	}
}

func TestRetryWithdrawalAfterMidnight(t *testing.T) {
	ctx := context.Background()
	planner := &fakePlanner{}
	s := Syncer{Store: openStore(t), Client: planner}
	today := "2026-12-21"
	desired := Build("ws", workload(), timing.Learn(nil, today), today, "2027-01-02", "")
	run := func(day string, items []Desired) {
		t.Helper()
		if err := s.Sync(ctx, "ws", items, day, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	run(today, desired)
	planner.down = true
	run(today, desired[1:])
	planner.down = false
	run("2026-12-22", desired[1:])
	if len(planner.withdrawn) != 1 || planner.withdrawn[0] != desired[0].ExternalID {
		t.Fatalf("lost pending withdrawal: %v", planner.withdrawn)
	}
}
