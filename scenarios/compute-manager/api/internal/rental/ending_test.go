package rental

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"compute-manager/internal/limit"
	"compute-manager/internal/plain"
	"compute-manager/internal/provider"

	"connectrpc.com/connect"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	"google.golang.org/protobuf/types/known/durationpb"
)

func TestParkAndBringBack(t *testing.T) { // [REQ:COMPUTEM-P2-002]
	w := newWorld(t)
	w.fake.Set(func(f *provider.Fake) { f.ImageReady = false })
	id := w.rent(smallOffer, 1)
	op, _ := w.do(on(id, &rentalv1.Park{}))
	w.pass(30 * time.Minute)
	if w.want(id, Parking); w.fake.DestroyCalls != 0 {
		t.Fatal("the server ended before its image was ready")
	}
	w.fake.Set(func(f *provider.Fake) { f.ImageReady = true })
	w.pass(5 * time.Minute)
	parked := w.want(id, Parked)
	if left := w.fake.Charging(); len(left) != 1 || left[0].Kind != provider.ResourceImage {
		t.Fatalf("a parked computer costs only its image, got %v", left)
	}
	if got, _ := w.Operation(t.Context(), person, op.ID); got.State != rentalv1.OperationState_OPERATION_STATE_DONE {
		t.Fatalf("operation %v %v", got.State, got.Steps)
	}
	image := parked.Saved.ID
	w.pass(3 * time.Hour)
	w.want(id, Parked)
	w.do(on(id, &rentalv1.BringBack{Duration: durationpb.New(2 * time.Hour)}))
	w.pass(2 * time.Minute)
	w.want(id, On)
	if spec := w.fake.Specs[len(w.fake.Specs)-1]; spec.Image != image {
		t.Fatalf("came back from %q, not from its image", spec.Image)
	}
	w.pass(3 * time.Hour)
	done := w.want(id, Ended)
	if left := w.fake.Charging(); len(left) != 0 {
		t.Fatalf("still charging for %v", left)
	}
	if done.Cost.Micros < 30_000 {
		t.Fatalf("cost %v leaves out one of its two times on", done.Cost)
	}
}

func TestAnImageWhoseAnswerWasLost(t *testing.T) { // [REQ:COMPUTEM-P2-002]
	start := func(t *testing.T) (*world, string, *Operation) {
		w := newWorld(t)
		id := w.rent(smallOffer, 5)
		w.fake.FailWith("image", provider.ErrCreateResponseLost)
		op, _ := w.do(on(id, &rentalv1.Park{}))
		w.pass(0)
		return w, id, op
	}
	images := func(w *world) (n int) {
		for _, r := range w.fake.Charging() {
			if r.Kind == provider.ResourceImage {
				n++
			}
		}
		return n
	}
	t.Run("is found by its name", func(t *testing.T) {
		w, id, op := start(t)
		w.pass(time.Minute)
		w.want(id, Parked)
		if got, _ := w.Operation(t.Context(), person, op.ID); w.fake.ImageCalls != 1 || images(w) != 1 || got.State != rentalv1.OperationState_OPERATION_STATE_DONE {
			t.Fatalf("saved %d times, %d kept, %v", w.fake.ImageCalls, images(w), got)
		}
	})
	t.Run("goes with a rental that ends", func(t *testing.T) {
		w, id, _ := start(t)
		w.do(on(id, &rentalv1.EndNow{}))
		w.pass(2 * time.Minute)
		w.want(id, Ended)
		if left := w.fake.Charging(); len(left) != 0 {
			t.Fatalf("the provider still charges for %v", left)
		}
	})
	t.Run("holds the receipt back, and the end says why", func(t *testing.T) {
		w, id, _ := start(t)
		w.fake.LoseImages()
		op, _ := w.do(on(id, &rentalv1.EndNow{}))
		w.pass(2 * time.Minute)
		w.want(id, Ending)
		if op, _ = w.Operation(t.Context(), person, op.ID); op.State != rentalv1.OperationState_OPERATION_STATE_WORKING || op.Reason == "" {
			t.Fatalf("it waits and does not say why: %v", op)
		}
		w.pass(lostAfter)
		w.want(id, Ended)
		if op, _ = w.Operation(t.Context(), person, op.ID); op.State != rentalv1.OperationState_OPERATION_STATE_DONE || op.Reason != "" {
			t.Fatalf("after the wait: %v", op)
		}
	})
	t.Run("was never made", func(t *testing.T) {
		w, id, op := start(t)
		w.fake.LoseImages()
		w.pass(lostAfter + time.Minute)
		w.want(id, On)
		got, _ := w.Operation(t.Context(), person, op.ID)
		if w.fake.ImageCalls != 1 || got.State != rentalv1.OperationState_OPERATION_STATE_REFUSED || got.Reason == "" {
			t.Fatalf("saved %d times, %v", w.fake.ImageCalls, got)
		}
		due, err := w.Limit.Due(t.Context())
		if err != nil || due.Due.Micros != w.get(id).AtMost.Micros {
			t.Fatalf("%v is counted for a rental of at most %v, %v", due.Due, w.get(id).AtMost, err)
		}
	})
}

// A parked computer costs money every month, so the price is agreed to first
// and the limit holds it.
// What is spent never goes down, whatever becomes of the image that parking
// promised. The limit holds room for it all the while.
func TestSpentNeverGoesDownWhileParking(t *testing.T) { // [REQ:COMPUTEM-P2-002]
	type parking struct {
		*world
		tasks *fakeTasks
		id    string
		last  int64
	}
	spent := func(p *parking) int64 {
		p.Helper()
		total, month, err := p.SoFar(t.Context(), p.get(p.id))
		if err != nil || total.Micros != month.Micros {
			p.Fatalf("spent %v, this month %v, %v", total, month, err)
		}
		return total.Micros
	}
	pass := func(p *parking, d time.Duration) {
		p.Helper()
		for range d / time.Minute {
			p.pass(time.Minute)
			if now := spent(p); now < p.last {
				p.Fatalf("spent went down from %d to %d", p.last, now)
			} else {
				p.last = now
			}
		}
	}
	images := func(p *parking) (cost int64) {
		p.Helper()
		rows, err := p.Limit.Of(t.Context(), p.DB, p.id)
		if err != nil {
			p.Fatal(err)
		}
		for _, row := range rows {
			if strings.HasPrefix(row.ID, "image:") {
				cost += row.SoFar(p.clock()).Micros
			}
		}
		return cost
	}
	for name, then := range map[string]func(*parking){
		"it is not parked after all": func(p *parking) {
			p.do(on(p.id, &rentalv1.Stay{}))
			pass(p, 5*time.Minute)
			p.want(p.id, On)
		},
		"it ends first": func(p *parking) {
			p.do(on(p.id, &rentalv1.EndNow{}))
			pass(p, 5*time.Minute)
			p.want(p.id, Ended)
		},
		"it is parked": func(p *parking) {
			p.tasks.tasks, p.tasks.inQueue = nil, nil
			pass(p, 10*time.Minute)
			p.want(p.id, Parked)
			if images(p) <= 0 {
				p.Errorf("its image cost %d", images(p))
			}
		},
		"the image is lost, and it is parked again": func(p *parking) {
			p.fake.ImageReady = false
			p.tasks.tasks, p.tasks.inQueue = nil, nil
			pass(p, 10*time.Minute)
			p.want(p.id, Parking)
			p.fake.LoseImages()
			pass(p, 2*time.Minute)
			p.want(p.id, On)
			lost := images(p)
			if lost <= 0 {
				p.Fatalf("what the lost image cost is left out: %d", lost)
			}
			p.fake.ImageReady = true
			p.do(on(p.id, &rentalv1.Park{}))
			pass(p, 5*time.Minute)
			p.want(p.id, Parked)
			if images(p) <= lost {
				p.Errorf("both images cost %d, and the lost one alone %d", images(p), lost)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			waiting := Task{ID: "t1", Title: "Render", Running: true}
			p := &parking{world: w, tasks: &fakeTasks{tasks: []Task{waiting}, inQueue: []Task{waiting}}}
			w.Tasks = p.tasks
			p.id = w.rent(smallOffer, 48)
			due := func() int64 {
				check, err := w.Limit.Due(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				return check.Due.Micros
			}
			before := due()
			w.do(on(p.id, &rentalv1.EndAfterTasks{Park: true}))
			if due() <= before {
				t.Error("nothing is held for the image")
			}
			pass(p, 3*time.Hour)
			if w.want(p.id, Leaving); images(p) != 0 {
				t.Errorf("%d is spent on an image that isn't there", images(p))
			}
			then(p)
		})
	}
}

func TestParkingNamesAndCountsItsPrice(t *testing.T) { // [REQ:COMPUTEM-P2-002]
	w := newWorld(t)
	id := w.rent(smallOffer, 3)
	before, _ := w.Limit.Due(t.Context())
	review, err := w.Review(t.Context(), person, on(id, &rentalv1.Park{}))
	if err != nil || review.Monthly.GetMicros() != 40*120_000 {
		t.Fatalf("the review says %v a month, %v", review.GetMonthly(), err)
	}
	if err := w.Limit.SetLimit(t.Context(), limit.Money("USD", before.Due.Micros+1000), "me"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := w.try(person, on(id, &rentalv1.Park{})); !refusedWith(err, rentalv1.Gate_GATE_OVER_LIMIT) {
		t.Fatalf("got %v", err)
	}
}

// plain is a provider with only the four calls.
type plainProvider struct{ provider.Provider }

func TestReviewNeverOffersWhatCannotWork(t *testing.T) {
	w := newWorld(t)
	id := w.rent(smallOffer, 3)
	w.Providers = provider.NewRegistry(plainProvider{w.fake})
	for name, c := range map[string]*rentalv1.Change{
		"park":          on(id, &rentalv1.Park{}),
		"copy and end":  on(id, &rentalv1.EndNow{CopyFiles: true}),
		"park at end":   on(id, &rentalv1.EndAfterTasks{Park: true}),
		"tasks unknown": on(id, &rentalv1.EndAfterTasks{}),
	} {
		_, review, err := w.try(person, c)
		if review.GetGate() != rentalv1.Gate_GATE_CANNOT || review.GetGateReason() == "" || !refusedWith(err, rentalv1.Gate_GATE_CANNOT) {
			t.Errorf("%s: %v, %v", name, review, err)
		}
	}
	w.want(id, On)
}

func TestNothingIsDeletedBeforeTheCopyIsVerified(t *testing.T) { // [REQ:COMPUTEM-P2-002]
	w := newWorld(t)
	copier := &fakeCopier{kept: w.clock().Add(30 * 24 * time.Hour)}
	w.Copier = copier
	id := w.rent(smallOffer, 6)
	w.do(on(id, &rentalv1.EndNow{CopyFiles: true}))
	w.pass(time.Hour)
	if w.want(id, Ending); w.fake.DestroyCalls != 0 {
		t.Fatal("deleted before the copy was read back")
	}
	copier.verified = true
	w.pass(3 * time.Minute)
	w.want(id, Ended)
	receipt, _ := w.Receipt(t.Context(), person, id)
	if receipt.Files.State != "copied" || !receipt.CanBringBack || !receipt.ReallyGone {
		t.Fatalf("receipt %v", receipt)
	}
	w.do(on(id, &rentalv1.BringBack{Duration: durationpb.New(time.Hour)}))
	w.pass(2 * time.Minute)
	if len(copier.keys) != 2 {
		t.Fatalf("copies %v, want one away and one back", copier.keys)
	}
	// Another press would rent a second computer with the same files.
	if receipt, _ = w.Receipt(t.Context(), person, id); receipt.CanBringBack {
		t.Fatal("the receipt offers it again")
	}
	if review, err := w.Review(t.Context(), person, on(id, &rentalv1.BringBack{Duration: durationpb.New(time.Hour)})); err != nil || review.GateCode != "already_back" {
		t.Fatalf("%v %v", review, err)
	}
	// The files are put back once. After that they are the person's to change.
	if w.pass(time.Hour); len(copier.keys) > 3 {
		t.Fatalf("copied over a computer in use: %v", copier.keys)
	}
}

func TestACopyThatNeverCameBackIsOfferedAgain(t *testing.T) { // [REQ:COMPUTEM-P2-002]
	w := newWorld(t)
	copier := &fakeCopier{verified: true, kept: w.clock().Add(30 * 24 * time.Hour)}
	w.Copier = copier
	id := w.rent(smallOffer, 6)
	w.do(on(id, &rentalv1.EndNow{CopyFiles: true}))
	w.pass(3 * time.Minute)
	w.want(id, Ended)
	copier.verified = false
	op, _ := w.do(on(id, &rentalv1.BringBack{Duration: durationpb.New(time.Hour)}))
	w.pass(5 * time.Minute)
	if receipt, _ := w.Receipt(t.Context(), person, id); receipt.CanBringBack {
		t.Fatal("offered while they are on their way")
	}
	w.do(on(op.RentalID, &rentalv1.EndNow{}))
	w.pass(5 * time.Minute)
	w.want(op.RentalID, Ended)
	if receipt, _ := w.Receipt(t.Context(), person, id); !receipt.CanBringBack {
		t.Fatal("the only copy is not offered any more")
	}
}

func TestACopyThatNeverFinishesDoesNotOutliveTheEnd(t *testing.T) {
	w := newWorld(t)
	w.Copier = &fakeCopier{}
	id := w.rent(smallOffer, 2)
	w.do(on(id, &rentalv1.EndNow{CopyFiles: true}))
	w.pass(2 * time.Hour)
	w.want(id, Ended)
	if receipt, _ := w.Receipt(t.Context(), person, id); receipt.Files.State != "lost" || receipt.CanBringBack {
		t.Fatalf("receipt %v", receipt)
	}
}

func TestMoveToSmallerEndsTheOldOneLast(t *testing.T) { // [REQ:COMPUTEM-P2-003]
	w := newWorld(t)
	copier := &fakeCopier{}
	w.Copier, w.Tasks = copier, &fakeTasks{}
	id := w.rent(bigOffer, 1)
	w.do(on(id, &rentalv1.Keep{}))
	w.limitTo(usd(60))
	op, review := w.do(on(id, &rentalv1.MoveToSmaller{OfferId: smallOffer}))
	if review.Monthly.Micros != -45_000_000 {
		t.Fatalf("saves %v each month", review.Monthly)
	}
	w.pass(time.Hour)
	if w.want(id, On); len(w.fake.Instances) != 2 {
		t.Fatalf("%d computers while the files move", len(w.fake.Instances))
	}
	copier.verified = true
	w.pass(5 * time.Minute)
	old := w.want(id, Ended)
	left, _ := w.Rentals(t.Context(), person, false)
	if len(left) != 1 || left[0].Size != "small" || !left[0].Kept || left[0].State != On || old.EndedBy != ByPerson {
		t.Fatalf("left with %+v", left)
	}
	if got, _ := w.Operation(t.Context(), person, op.ID); got.State != rentalv1.OperationState_OPERATION_STATE_DONE {
		t.Fatalf("operation %v %v", got.State, got.Steps)
	}
}

// A program that runs can't be carried along, so what it did there is lost.
func TestMovingSaysWhichTaskStartsOver(t *testing.T) { // [REQ:COMPUTEM-P2-003]
	w := newWorld(t)
	w.Copier, w.Tasks = &fakeCopier{}, &fakeTasks{tasks: []Task{{ID: "1", Title: "Render", Running: true}, {ID: "2", Title: "Sort"}, {ID: "3", Title: "Old", Finished: true}}}
	review, err := w.Review(t.Context(), person, on(w.rent(bigOffer, 48), &rentalv1.MoveToSmaller{OfferId: smallOffer}))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, c := range review.Consequences {
		if strings.HasPrefix(c.Kind, "task") {
			got[c.Subject] = c.Kind
			if c.Destination == "" {
				t.Errorf("%s goes nowhere", c.Subject)
			}
		}
	}
	if want := map[string]string{"Render": "task_starts_over", "Sort": "task_moves"}; !maps.Equal(got, want) {
		t.Fatalf("%v, want %v", got, want)
	}
}

func TestMoveThatCannotStartChangesNothing(t *testing.T) { // [REQ:COMPUTEM-P2-003]
	w := newWorld(t)
	w.Copier, w.Tasks = &fakeCopier{verified: true}, &fakeTasks{}
	id := w.rent(bigOffer, 48)
	before, _ := w.Limit.Due(t.Context())
	w.fake.FailWith("create", provider.ErrSoldOut)
	op, _ := w.do(on(id, &rentalv1.MoveToSmaller{OfferId: smallOffer}))
	w.pass(5 * time.Minute)
	r := w.want(id, On)
	after, _ := w.Limit.Due(t.Context())
	got, _ := w.Operation(t.Context(), person, op.ID)
	if r.MoveTo != "" || after.Due.Micros != before.Due.Micros || got.State != rentalv1.OperationState_OPERATION_STATE_REFUSED {
		t.Fatalf("move to %q, %v then %v, %v", r.MoveTo, before.Due, after.Due, got.State)
	}
}

func TestEndsWithItsTasksOnceFilesAreHome(t *testing.T) { // [REQ:COMPUTEM-P2-001]
	w := newWorld(t)
	tasks := &fakeTasks{tasks: []Task{{ID: "t1", Title: "Render", Running: true}}}
	w.Tasks = tasks
	op, review := w.do(rentForTasks(bigOffer, 4*time.Hour, nil, "t1"))
	if review.EndsAt.AsTime().Equal(review.LatestEndAt.AsTime()) || review.About.Micros >= review.AtMost.Micros {
		t.Fatalf("about %v until %v, at most %v until %v", review.About, review.EndsAt.AsTime(), review.AtMost, review.LatestEndAt.AsTime())
	}
	if spare := review.LatestEndAt.AsTime().Sub(w.clock()); spare < 5*time.Hour {
		t.Fatalf("four hours expected leave only %v", spare)
	}
	w.pass(time.Hour)
	tasks.tasks[0].Finished, tasks.tasks[0].Running = true, false
	w.pass(10 * time.Minute)
	w.want(op.RentalID, On)
	tasks.tasks[0].FilesHome, tasks.tasks[0].FilesState = true, "copied"
	w.pass(3 * time.Minute)
	if r := w.want(op.RentalID, Ended); r.EndedBy != ByTasksDone || r.TaskTitles[0] != "Render" {
		t.Fatalf("%+v", r)
	}
}

func TestSilentSystemMonitorLeavesOnlyTheClock(t *testing.T) { // [REQ:COMPUTEM-P2-001]
	w := newWorld(t)
	w.Tasks = &fakeTasks{silent: true}
	op, _ := w.do(rentForTasks(bigOffer, time.Hour, nil, "t1"))
	w.pass(time.Hour)
	r := w.want(op.RentalID, On)
	w.pass(r.EndsAt.Sub(w.clock()) + time.Minute)
	if r := w.want(op.RentalID, Ended); r.EndedBy != ByEndTime {
		t.Fatalf("ended by %q", r.EndedBy)
	}
}

// System Monitor may answer without an app it asks in turn. The person then reads
// which one, because that is the one to start.
func TestARefusalNamesTheAppThatIsMissing(t *testing.T) {
	w := newWorld(t)
	op, _ := w.do(rentFor(bigOffer, 5*time.Hour))
	w.pass(time.Minute)
	w.want(op.RentalID, On)
	for says, tasks := range map[string]*fakeTasks{
		"System Monitor does not answer, so":                   {silent: true},
		"Work started by Device Control could not be read, so": {partly: true},
	} {
		w.Tasks = tasks
		for _, c := range []*rentalv1.Change{on(op.RentalID, &rentalv1.MoveToSmaller{OfferId: smallOffer}), on(op.RentalID, &rentalv1.EndAfterTasks{})} {
			review, err := w.Review(t.Context(), person, c)
			if err != nil || !strings.HasPrefix(review.GateReason, says) {
				t.Errorf("%q, %v, want %q", review.GetGateReason(), err, says)
			}
		}
	}
}

func TestFilesThatDidNotComeHome(t *testing.T) { // [REQ:COMPUTEM-P2-001]
	for name, tc := range map[string]struct {
		place, state string
		gone         bool
	}{
		"wait at the watcher":         {"Tower", "waiting", false},
		"were still on that computer": {"Harbor", "lost", true},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.Tasks = &fakeTasks{tasks: []Task{{ID: "t1", Title: "Render", Finished: true, FilesState: "waiting", FilesPlace: tc.place}}}
			c := rentForTasks(smallOffer, time.Hour, nil, "t1")
			c.GetRent().Name = "Harbor"
			op, _ := w.do(c)
			w.pass(3 * time.Hour)
			w.want(op.RentalID, Ended)
			receipt, _ := w.Receipt(t.Context(), person, op.RentalID)
			if receipt.ReallyGone != tc.gone || receipt.Files.State != tc.state {
				t.Fatalf("receipt %v", receipt)
			}
		})
	}
}

func TestStayKeepsAComputerThatWasLeaving(t *testing.T) {
	w := newWorld(t)
	tasks := &fakeTasks{tasks: []Task{{ID: "t1", Running: true, EndsAt: w.clock().Add(time.Hour)}}}
	w.Tasks = tasks
	id := w.rent(smallOffer, 6)
	w.do(on(id, &rentalv1.EndAfterTasks{}))
	w.want(id, Leaving)
	w.do(on(id, &rentalv1.Stay{}))
	tasks.tasks = nil
	w.pass(10 * time.Minute)
	w.want(id, On)
	w.do(on(id, &rentalv1.EndAfterTasks{}))
	w.pass(3 * time.Minute)
	w.want(id, Ended)
}

func TestTheWatchersResultsCompleteTheRecord(t *testing.T) {
	w := newWorld(t)
	id := w.rent(smallOffer, 2)
	r := w.get(id)
	at := r.EndsAt.Add(time.Minute)
	result := Result{ID: "r1", RentalID: id, Outcome: OutcomeGone}
	for _, res := range r.remaining() {
		result.Gone = append(result.Gone, GoneResource{res, at})
	}
	result.Gone = append(result.Gone, GoneResource{provider.Resource{Kind: provider.ResourceServer, ID: "not ours"}, at})
	// This computer was off the whole time, and the watcher did the work.
	w.fake.Set(func(f *provider.Fake) { f.Instances = nil })
	w.mu.Lock()
	w.at = at.Add(48 * time.Hour)
	w.mu.Unlock()
	for range 2 {
		taken, err := w.Take(t.Context(), []Result{result, {ID: "r2", RentalID: "unknown"}})
		if err != nil || len(taken) != 2 {
			t.Fatalf("took %v, %v", taken, err)
		}
	}
	done := w.want(id, Ended)
	if done.EndedBy != ByWatcher || !done.EndedAt.Equal(at) || done.Cost.Micros > done.AtMost.Micros || len(done.Resources) != 3 || done.Resources[0].ConfirmedBy != ByWatcher {
		t.Fatalf("%+v", done)
	}
}

func TestAKeptRentalIsNeverOnTheWatchersList(t *testing.T) {
	w := newWorld(t)
	w.rent(smallOffer, 2)
	kept := w.rent(smallOffer, 2)
	before, err := w.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	w.do(on(kept, &rentalv1.Keep{}))
	after, _ := w.List(t.Context())
	if len(before.Entries) != 2 || len(after.Entries) != 1 || after.Version <= before.Version {
		t.Fatalf("%+v then %+v", before, after)
	}
}

type allowance struct {
	verdict Verdict
	err     error
	spent   []Spend
	// heard is what Treasury holds for an ask; told are a person's answers.
	heard Answer
	told  []string
	// during happens while Treasury is thinking.
	during func()
}

func (a *allowance) Check(context.Context, string) (Answer, error) { return a.heard, a.err }

func (a *allowance) Answer(_ context.Context, signIn, approval string, approve bool) error {
	a.told = append(a.told, fmt.Sprint(signIn, " ", approval, " ", approve))
	return a.err
}

func (a *allowance) Spend(_ context.Context, s Spend) (Verdict, error) {
	a.spent = append(a.spent, s)
	if a.during != nil {
		a.during()
	}
	return a.verdict, a.err
}

func TestAgents(t *testing.T) { // [REQ:COMPUTEM-P2-005]
	agent := Actor{Owner: "me", Agent: &Agent{ID: "a1", Name: "Rigel"}}
	t.Run("off until a person allows it", func(t *testing.T) {
		w := newWorld(t)
		if _, _, err := w.try(agent, rentFor(smallOffer, time.Hour)); !refusedWith(err, rentalv1.Gate_GATE_AGENT_MUST_ASK) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("refused when Treasury does not answer", func(t *testing.T) {
		w := newWorld(t)
		w.Allowance = &allowance{err: errors.New("down"), verdict: Verdict{Allowed: true}}
		if _, _, err := w.try(agent, rentFor(smallOffer, time.Hour)); err == nil {
			t.Fatal("an agent rented without Treasury")
		}
	})
	t.Run("inside its allowance", func(t *testing.T) {
		w := newWorld(t)
		a := &allowance{verdict: Verdict{Allowed: true}}
		w.Allowance = a
		op, review, err := w.try(agent, rentFor(smallOffer, time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		w.pass(0)
		if w.want(op.RentalID, On); len(a.spent) != 1 || a.spent[0].Amount.Micros != review.AtMost.Micros || op.AskedBy != "Rigel" {
			t.Fatalf("spent %+v", a.spent)
		}
		others := w.rent(smallOffer, 1)
		if op, _, err := w.try(Actor{Owner: "me", Everything: false, Agent: agent.Agent}, on(others, &rentalv1.EndNow{})); err != nil || op.State != rentalv1.OperationState_OPERATION_STATE_WAITING_FOR_ANSWER {
			t.Fatalf("an agent ended a computer it did not rent: %v %v", op, err)
		}
	})
	t.Run("the same request twice is two spends", func(t *testing.T) {
		w := newWorld(t)
		a := &allowance{verdict: Verdict{Allowed: true}}
		w.Allowance = a
		same := rentFor(smallOffer, time.Hour)
		same.GetRent().Name = "Render"
		first, seen, err := w.try(agent, same)
		if err != nil {
			t.Fatal(err)
		}
		second, again, err := w.try(agent, same)
		if err != nil {
			t.Fatal(err)
		}
		if seen.Digest == again.Digest || first.RentalID == second.RentalID || len(a.spent) != 2 || a.spent[0].OperationID == a.spent[1].OperationID {
			t.Fatalf("%q then %q, and Treasury heard %+v", seen.Digest, again.Digest, a.spent)
		}
		// A second press of the same review is the same spend.
		if op, err := w.Apply(t.Context(), agent, again.Digest, "another press"); err != nil || op.ID != second.ID || len(a.spent) != 2 {
			t.Fatalf("%v, %v, and Treasury heard %d", op, err, len(a.spent))
		}
	})
	t.Run("above what it may spend alone", func(t *testing.T) {
		w := newWorld(t)
		w.Allowance = &allowance{verdict: Verdict{Ask: true, Reason: "Above $5."}}
		ask := func() *Operation {
			op, _, err := w.try(agent, rentFor(bigOffer, 2*time.Hour))
			if err != nil || op.State != rentalv1.OperationState_OPERATION_STATE_WAITING_FOR_ANSWER {
				t.Fatalf("%v %v", op, err)
			}
			return op
		}
		first, second := ask(), ask()
		w.pass(time.Minute)
		if w.fake.CreateCalls != 0 {
			t.Fatal("rented before anyone answered")
		}
		if _, err := w.Answer(t.Context(), agent, first.ID, true, ""); err == nil {
			t.Fatal("an agent answered itself")
		}
		if _, err := w.Answer(t.Context(), person, first.ID, false, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Answer(t.Context(), person, first.ID, true, ""); err == nil {
			t.Fatal("no is final")
		}
		if _, err := w.Answer(t.Context(), person, second.ID, true, smallOffer); err != nil {
			t.Fatal(err)
		}
		w.pass(0)
		if w.fake.CreateCalls != 1 || w.fake.Specs[0].Size != "small" {
			t.Fatalf("rented %+v", w.fake.Specs)
		}
	})
	asked := func(t *testing.T) (*world, *allowance, func() (*Operation, error)) {
		w := newWorld(t)
		a := &allowance{verdict: Verdict{Ask: true, Reason: "Above $5.", Approval: "ask-1"}}
		w.Allowance = a
		c := rentFor(smallOffer, time.Hour)
		review, err := w.Review(t.Context(), agent, c)
		if err != nil {
			t.Fatal(err)
		}
		send := func() (*Operation, error) { return w.Apply(t.Context(), agent, review.Digest, "one-press-1") }
		if op, err := send(); err != nil || op.State != rentalv1.OperationState_OPERATION_STATE_WAITING_FOR_ANSWER {
			t.Fatalf("%v %v", op, err)
		}
		return w, a, send
	}
	t.Run("a yes given elsewhere lets the same request through once", func(t *testing.T) {
		w, a, send := asked(t)
		if op, err := send(); err != nil || op.State != rentalv1.OperationState_OPERATION_STATE_WAITING_FOR_ANSWER {
			t.Fatalf("went on unanswered: %v %v", op, err)
		}
		a.heard = Yes
		first, err := send()
		if err != nil {
			t.Fatal(err)
		}
		again, err := send()
		w.pass(0)
		if err != nil || again.ID != first.ID || w.fake.CreateCalls != 1 || len(a.spent) != 1 {
			t.Fatalf("not once: %v %v, %d rented, %d spends", again, err, w.fake.CreateCalls, len(a.spent))
		}
	})
	t.Run("a no given elsewhere holds", func(t *testing.T) {
		w, a, send := asked(t)
		a.heard = No
		op, err := send()
		w.pass(0)
		if err != nil || op.State != rentalv1.OperationState_OPERATION_STATE_REFUSED || w.fake.CreateCalls != 0 {
			t.Fatalf("%v %v", op, err)
		}
	})
	t.Run("a person's yes is recorded at Treasury first", func(t *testing.T) {
		w, a, send := asked(t)
		op, _ := send()
		signedIn := person
		signedIn.SignIn = "Bearer p"
		a.err = errors.New("down")
		if _, err := w.Answer(t.Context(), signedIn, op.ID, true, ""); err == nil {
			t.Fatal("the agent spent with Treasury away")
		}
		a.err = nil
		if _, err := w.Answer(t.Context(), signedIn, op.ID, true, ""); err != nil {
			t.Fatal(err)
		}
		w.pass(0)
		if w.fake.CreateCalls != 1 || a.told[len(a.told)-1] != "Bearer p ask-1 true" {
			t.Fatalf("%d rented, told %v", w.fake.CreateCalls, a.told)
		}
	})
	t.Run("an ask nobody answers closes itself", func(t *testing.T) {
		w, a, send := asked(t)
		a.heard = Yes
		op, _ := w.OperationByKey(t.Context(), agent, "one-press-1")
		w.pass(24*time.Hour - time.Minute)
		if op, _ = w.Operation(t.Context(), person, op.ID); op.State != rentalv1.OperationState_OPERATION_STATE_WAITING_FOR_ANSWER || op.Proto().AnswerBy == nil {
			t.Fatalf("before its time: %v", op)
		}
		w.pass(time.Minute)
		op, _ = w.Operation(t.Context(), person, op.ID)
		if op.State != rentalv1.OperationState_OPERATION_STATE_REFUSED || op.Reason != "Nobody answered in time." || op.Proto().AnswerBy != nil {
			t.Fatalf("after its time: %v", op)
		}
		if again, err := send(); err != nil || again.State != op.State || w.fake.CreateCalls != 0 {
			t.Fatalf("%v %v", again, err)
		}
	})
	t.Run("a late yes rents nothing", func(t *testing.T) {
		w := newWorld(t)
		a := &allowance{}
		w.Allowance = a
		a.verdict = Verdict{Ask: true, Approval: "ask-1", Until: w.clock().Add(time.Hour)}
		op, _, err := w.try(agent, rentFor(smallOffer, time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		w.mu.Lock()
		w.at = w.at.Add(time.Hour)
		w.mu.Unlock()
		op, err = w.Answer(t.Context(), person, op.ID, true, "")
		if err != nil || op.State != rentalv1.OperationState_OPERATION_STATE_REFUSED || op.Reason != "Nobody answered in time." || len(a.told) != 0 {
			t.Fatalf("%v %v, Treasury heard %v", op, err, a.told)
		}
	})
	t.Run("a yes without a sign-in asks for one", func(t *testing.T) {
		w, a, send := asked(t)
		op, _ := send()
		a.err = &PersonNeeded{Reason: "Sign in."}
		_, err := w.Answer(t.Context(), person, op.ID, true, "")
		if connect.CodeOf(Answered(err)) != connect.CodeUnauthenticated {
			t.Fatalf("got %v", err)
		}
		if op, _ = w.Operation(t.Context(), person, op.ID); op.State != rentalv1.OperationState_OPERATION_STATE_WAITING_FOR_ANSWER {
			t.Fatalf("the ask is gone: %v", op)
		}
	})
}

// A leftover is offered only when deleting it can work: our own, and nothing on
// it that would have to be copied first.
func TestOnlyOurOwnLeftoversWithoutFilesAreDeleted(t *testing.T) {
	w := newWorld(t)
	w.Copier = &fakeCopier{verified: true}
	id := w.rent(smallOffer, 5)
	// The server went on the provider's own site, and the rest stayed.
	r := w.get(id)
	_ = w.fake.Destroy(t.Context(), r.ServerID)
	ours := map[provider.ResourceKind]provider.Resource{}
	for _, res := range r.remaining() {
		ours[res.Kind] = res
	}
	w.fake.Set(func(f *provider.Fake) { f.NextID = 90 })
	stranger, _ := w.fake.Create(t.Context(), provider.Spec{Region: "eu", Size: "small", Tags: map[string]string{}})
	_ = w.fake.Destroy(t.Context(), stranger.ID)
	remove := func(kind provider.ResourceKind, id string) *rentalv1.Change {
		return &rentalv1.Change{Action: &rentalv1.Change_DeleteLeftover{DeleteLeftover: &rentalv1.DeleteLeftover{LeftoverId: "leftover:fake/" + string(kind) + "/" + id}}}
	}
	disk, address := ours[provider.ResourceDisk], ours[provider.ResourceAddress]
	if disk.ID == "" || address.ID == "" {
		t.Fatalf("nothing stayed: %v", ours)
	}
	for why, c := range map[string]*rentalv1.Change{
		"a disk whose files are not copied": remove(disk.Kind, disk.ID),
		"a disk Vrooli never rented":        remove(disk.Kind, "disk-91"),
	} {
		if _, review, err := w.try(person, c); review.GetGate() != rentalv1.Gate_GATE_CANNOT || err == nil {
			t.Errorf("offered to delete %s: %v", why, review)
		}
	}
	op, _ := w.do(remove(address.Kind, address.ID))
	if err := w.workLeftovers(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got, _ := w.Operation(t.Context(), person, op.ID); got.State != rentalv1.OperationState_OPERATION_STATE_DONE || w.fake.ConfirmGone(t.Context(), address) != nil {
		t.Fatalf("our own address is still there: %v", got.Steps)
	}
	if w.fake.ConfirmGone(t.Context(), disk) == nil {
		t.Fatal("the disk went too")
	}
}

func TestALostJoinIsLookedUpAndNotRepeated(t *testing.T) {
	w := newWorld(t)
	w.bridge.loseStart = true
	op, _ := w.do(rentFor(smallOffer, 2*time.Hour))
	w.pass(3 * time.Minute)
	if r := w.want(op.RentalID, On); r.MachineID == "" || w.bridge.starts != 1 {
		t.Fatalf("joined %q after %d starts", r.MachineID, w.bridge.starts)
	}
}

// A refusal is an answer: nothing was started, so it is asked again. Taken for
// a lost answer it would be looked up for ever. A server can need longer than a
// quarter of an hour, so after that it is knocked at less often, and it is said,
// until it joins or the rental ends.
func TestALateServerStillJoins(t *testing.T) { // [REQ:COMPUTEM-P0-004]
	for name, fail := range map[string]func(*fakeBridge, bool){
		"refused": func(b *fakeBridge, on bool) { b.refuse = on },
		"failed": func(b *fakeBridge, on bool) {
			if b.state = ""; on {
				b.state = "ONBOARDING_STATE_FAILED"
			} else {
				b.state = "ONBOARDING_STATE_SUCCEEDED"
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			fail(w.bridge, true)
			op, _ := w.do(rentFor(smallOffer, 30*time.Hour))
			minutes := func(n int) int {
				before := w.bridge.starts
				for range n {
					w.pass(time.Minute)
				}
				return w.bridge.starts - before
			}
			if early := minutes(14); early < 6 || early > 15 {
				t.Fatalf("%d knocks in the first quarter of an hour", early)
			}
			minutes(16)
			if later := minutes(60); later < 2 || later > 5 {
				t.Fatalf("%d knocks in an hour later on", later)
			}
			minutes(120)
			if rarely := minutes(300); rarely < 3 || rarely > 6 {
				t.Fatalf("%d knocks in five hours much later", rarely)
			}
			j, err := w.readJoin(t.Context(), `WHERE rental_id=?`, op.RentalID)
			if err != nil || j.State != JoinWorking {
				t.Fatalf("join %q, %v", j.State, err)
			}
			if got, _ := w.Operation(t.Context(), person, op.ID); !slices.ContainsFunc(got.Steps, func(s Step) bool { return s.Kind == stepJoin && s.State == stepFailed }) {
				t.Fatalf("nobody is told: %v", got.Steps)
			}
			fail(w.bridge, false)
			minutes(61)
			if r := w.want(op.RentalID, On); r.MachineID == "" {
				t.Fatal("it never joined")
			}
			if got, _ := w.Operation(t.Context(), person, op.ID); !slices.ContainsFunc(got.Steps, func(s Step) bool { return s.Kind == stepJoin && s.State == stepDone }) {
				t.Fatalf("%v", got.Steps)
			}
		})
	}
}

// A computer rented only for tasks has nothing to lose, so it does not wait.
func TestAComputerForTasksThatNeverLetsUsInEndsAgain(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	w := newWorld(t)
	w.Tasks = &fakeTasks{tasks: []Task{{ID: "a", Title: "Render"}}}
	w.bridge.refuse = true
	op, _ := w.do(rentForTasks(smallOffer, 4*time.Hour, nil, "a"))
	w.pass(joinWindow + monitorSetup - 3*time.Minute)
	w.want(op.RentalID, On)
	w.pass(6 * time.Minute)
	if r := w.want(op.RentalID, Ended); r.EndedBy != ByNoTasks {
		t.Fatalf("ended by %q", r.EndedBy)
	}
}

// A computer that is gone leaves Bridge, which ends the way back Bridge holds
// to it. The end itself never waits for Bridge.
func TestAnEndedComputerLeavesBridge(t *testing.T) {
	w := newWorld(t)
	w.bridge.state = "ONBOARDING_STATE_PAIRED"
	op, _ := w.do(rentFor(smallOffer, 2*time.Hour))
	w.pass(3 * time.Minute)
	machine := w.want(op.RentalID, On).MachineID
	if len(w.bridge.left) != 0 || w.bridge.asked.Port == 0 && !w.bridge.asked.Rented {
		t.Fatalf("left %v, asked %+v", w.bridge.left, w.bridge.asked)
	}
	var log strings.Builder
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })
	w.bridge.away = true
	w.pass(3 * time.Hour)
	w.want(op.RentalID, Ended)
	if len(w.bridge.left) != 0 {
		t.Fatalf("left %v while Bridge was away", w.bridge.left)
	}
	w.bridge.away = false
	w.pass(time.Minute)
	w.pass(time.Minute)
	if !slices.Equal(w.bridge.left, []string{machine}) {
		t.Fatalf("left %v, want %s once", w.bridge.left, machine)
	}
	// Each change is said once, not at every look.
	if away, back := strings.Count(log.String(), "still entered at Bridge"), strings.Count(log.String(), "has now left Bridge"); away != 1 || back != 1 {
		t.Fatalf("said %d and %d times: %s", away, back, log.String())
	}
}

// A restored database starts at an old number. The watcher only listens to a
// higher one than it already holds.
func TestListNumberPassesTheOneAWatcherHolds(t *testing.T) {
	w := newWorld(t)
	w.rent(smallOffer, 2)
	if err := w.RaiseList(t.Context(), 40); err != nil {
		t.Fatal(err)
	}
	raised, err := w.List(t.Context())
	if err != nil || raised.Version <= 40 || len(raised.Entries) != 1 {
		t.Fatalf("%+v %v", raised, err)
	}
	if err := w.RaiseList(t.Context(), 3); err != nil {
		t.Fatal(err)
	}
	if again, _ := w.List(t.Context()); again.Version <= raised.Version {
		t.Fatalf("went from %d to %d", raised.Version, again.Version)
	}
}

// This computer wakes up after the watcher ended a rental, and asks the
// provider before the watcher could say so.
func TestTheRecordWaitsForTheWatchersWord(t *testing.T) {
	for name, tc := range map[string]struct {
		speaks, person bool
		by             string
	}{
		"it speaks":       {speaks: true, by: ByWatcher},
		"it never does":   {by: ByEndTime},
		"a person did it": {person: true, by: ByPerson},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.Watch = &fakeWatch{chosen: true, awake: true, engine: func() *Engine { return w.Engine }}
			id := w.rent(smallOffer, 2)
			r := w.get(id)
			ended := r.EndsAt.Add(10 * time.Second)
			if tc.person {
				ended = w.clock()
			}
			result := Result{ID: "r1", RentalID: id, Outcome: OutcomeGone}
			for _, res := range r.remaining() {
				result.Gone = append(result.Gone, GoneResource{Resource: res, At: ended})
			}
			for _, res := range r.remaining() {
				if err := w.fake.EndResource(t.Context(), res); err != nil {
					t.Fatal(err)
				}
			}
			if tc.person {
				w.do(on(id, &rentalv1.EndNow{}))
			} else {
				w.sleep(r.EndsAt.Sub(w.clock()) + 30*time.Minute)
			}
			woke := w.clock()
			w.pass(20 * time.Second)
			if !tc.person {
				w.want(id, Ending)
			}
			if tc.speaks {
				if _, err := w.Take(t.Context(), []Result{result}); err != nil {
					t.Fatal(err)
				}
			} else {
				ended = woke
				w.pass(11 * time.Minute)
			}
			done := w.want(id, Ended)
			if done.EndedBy != tc.by || done.EndedAt.Sub(ended).Abs() > 20*time.Second {
				t.Fatalf("ended by %q at %v, want %q at %v", done.EndedBy, done.EndedAt, tc.by, ended)
			}
		})
	}
}

// One app that does not answer must not hide the task everybody can see, and
// what is known must not pass for everything.
func TestAnEndNamesTheTasksItKnows(t *testing.T) { // [REQ:COMPUTEM-P0-004]
	w := newWorld(t)
	tasks := &fakeTasks{partly: true, tasks: []Task{{ID: "t1", Title: "Render", Running: true}}}
	w.Tasks = tasks
	id := w.rent(smallOffer, 6)
	review := func(c *rentalv1.Change) *rentalv1.Review {
		seen, err := w.Review(w.Context(), person, c)
		if err != nil {
			t.Fatal(err)
		}
		return seen
	}
	seen := review(on(id, &rentalv1.EndNow{}))
	said := map[string]string{}
	for _, c := range seen.GetConsequences() {
		said[c.GetKind()] = c.GetSubjectId()
	}
	if _, unknown := said["tasks_unknown"]; said["task_ends"] != "t1" || !unknown {
		t.Errorf("the review says %v", seen.GetConsequences())
	}
	tasks.tasks[0].Finished, tasks.tasks[0].FilesHome = true, true
	if seen := review(on(id, &rentalv1.EndAfterTasks{})); seen.GetGate() == rentalv1.Gate_GATE_UNSPECIFIED {
		t.Error("it may end when its tasks are done, and nobody knows them all")
	}
}

// Only what runs is cut off. What was planned there goes on elsewhere, and the
// person reads where before they press. The press itself asks nobody.
func TestAnEndSaysWherePlannedTasksGo(t *testing.T) { // [REQ:COMPUTEM-P0-004]
	w := newWorld(t)
	id := w.rent(smallOffer, 6)
	at, late := w.clock().Add(time.Hour), w.clock().Add(5*time.Hour)
	tasks := &fakeTasks{
		tasks: []Task{{ID: "runs", Title: "Render", Running: true, EndsAt: late}, {ID: "moves", Title: "Export", EndsAt: late}, {ID: "waits", Title: "Backup", EndsAt: late}, {ID: "site", Title: "Shop", AlwaysOn: true, Running: true}},
		next:  map[string]Spot{"moves": {Name: "Tower", At: at}},
	}
	w.Tasks = tasks
	for name, c := range map[string]struct {
		change *rentalv1.Change
		site   string
	}{
		"ending now":  {on(id, &rentalv1.EndNow{}), "website_offline"},
		"ending soon": {on(id, w.clock().Add(2*time.Hour)), "task_ends"},
	} {
		seen, err := w.Review(w.Context(), person, c.change)
		if err != nil {
			t.Fatal(err)
		}
		said := map[string]*rentalv1.Consequence{}
		for _, one := range seen.GetConsequences() {
			said[one.GetSubjectId()] = one
		}
		if said["runs"].GetKind() != "task_ends" || said["waits"].GetKind() != "task_waits" || said["site"].GetKind() != c.site {
			t.Errorf("%s: %v", name, seen.GetConsequences())
		}
		if m := said["moves"]; m.GetKind() != "task_moves" || m.GetDestination() != "Tower" || !m.GetAt().AsTime().Equal(at) {
			t.Errorf("%s: the one that moves: %v", name, m)
		}
	}
	seen, err := w.Review(w.Context(), person, on(id, &rentalv1.EndNow{}))
	if err != nil {
		t.Fatal(err)
	}
	before := tasks.looked.Load()
	if _, err := w.Apply(w.Context(), person, seen.GetDigest(), "press-end-now"); err != nil {
		t.Fatal(err)
	}
	if tasks.looked.Load() != before {
		t.Error("the press waited for another app")
	}
}

func TestARentalGetsSystemMonitorBeforeItIsReadyForTasks(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	step := func(op *Operation) (string, string) {
		for _, s := range op.Steps {
			if s.Kind == stepMonitor {
				return s.State, s.Detail
			}
		}
		return "", ""
	}
	w := newWorld(t)
	w.setup.is = Program{State: ProgramWorking}
	op, _ := w.do(rentFor(smallOffer, 2*time.Hour))
	w.pass(time.Minute)
	w.want(op.RentalID, On)
	op, _ = w.Operation(t.Context(), person, op.ID)
	if state, _ := step(op); state != stepWorking || op.State != rentalv1.OperationState_OPERATION_STATE_WORKING {
		t.Fatalf("the step is %q and the change %v while it is being built", state, op.State)
	}

	w.setup.is = Program{State: ProgramFailed, Reason: "Bridge has the run's output."}
	w.pass(time.Minute)
	op, _ = w.Operation(t.Context(), person, op.ID)
	if state, why := step(op); state != stepFailed || !strings.Contains(why, "Bridge has the run's output.") || op.State != rentalv1.OperationState_OPERATION_STATE_RETRYING || op.Code != "monitor_failed" {
		t.Fatalf("%q %q %v %q", state, why, op.State, op.Code)
	}

	// Without it, the rental still ends when it was to end.
	w.pass(2 * time.Hour)
	w.want(op.RentalID, Ended)

	w.setup.is = Program{State: ProgramDone}
	op, _ = w.do(rentFor(smallOffer, 2*time.Hour))
	w.pass(time.Minute)
	op, _ = w.Operation(t.Context(), person, op.ID)
	if state, _ := step(op); state != stepDone || op.State != rentalv1.OperationState_OPERATION_STATE_DONE {
		t.Fatalf("%q %v", state, op.State)
	}
	asked := len(w.setup.asked)
	w.pass(time.Minute)
	if len(w.setup.asked) != asked {
		t.Fatal("it is asked for again after it started")
	}
}

func TestALimitOnAComputerIsNotForced(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	w := newWorld(t)
	w.setup.is = Program{State: ProgramLimited}
	op, _ := w.do(rentFor(smallOffer, time.Hour))
	w.pass(time.Minute)
	op, _ = w.Operation(t.Context(), person, op.ID)
	if op.State != rentalv1.OperationState_OPERATION_STATE_DONE || op.Code != "monitor_limited" || op.Reason == "" {
		t.Fatalf("%v %q %q: the rental works, and the person hears what is missing", op.State, op.Code, op.Reason)
	}
}

func TestNothingIsRentedForATaskItCannotRun(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	w := newWorld(t)
	w.Tasks, w.setup.cannot = &fakeTasks{}, "There is no System Monitor for arm64."
	c := rentForTasks(smallOffer, time.Hour, nil, "a")
	_, review, err := w.try(person, c)
	if review.GetGateCode() != "no_tasks_yet" || review.GetGateDetail() != w.setup.cannot || !refusedWith(err, rentalv1.Gate_GATE_CANNOT) || w.fake.CreateCalls != 0 {
		t.Fatalf("%v %v, asked the provider %d times", review, err, w.fake.CreateCalls)
	}
	offers, err := w.ListOffers(t.Context(), OfferQuery{ForTasks: c.GetRent().GetForTasks()})
	if err != nil || len(offers.Offers) == 0 {
		t.Fatalf("%v %v", offers, err)
	}
	for _, o := range offers.Offers {
		if o.Gate != rentalv1.Gate_GATE_CANNOT {
			t.Errorf("%s is offered for a task", o.Id)
		}
	}
	// A computer for oneself needs none of it.
	w.want(w.rent(smallOffer, 1), On)
}

func TestARentalThatCannotTakeItsTasksEndsAgain(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	ran := Task{ID: "a", Title: "Render", Finished: true, FilesState: "waiting"}
	for name, c := range map[string]struct {
		change  *rentalv1.Change
		program Program
		bridge  string
		tasks   *fakeTasks
		ends    bool
		detail  string
	}{
		"for its tasks only":        {rentForTasks(smallOffer, 4*time.Hour, nil, "a"), Program{State: ProgramFailed, Reason: "The disk is full."}, "", &fakeTasks{tasks: []Task{{ID: "a", Title: "Render"}}}, true, "The disk is full."},
		"limited by somebody":       {rentForTasks(smallOffer, 4*time.Hour, nil, "a"), Program{State: ProgramLimited}, "", &fakeTasks{tasks: []Task{{ID: "a"}}}, true, ""},
		"it never joined":           {rentForTasks(smallOffer, 4*time.Hour, nil, "a"), Program{State: ProgramFailed}, "ONBOARDING_STATE_CANCELLED", &fakeTasks{tasks: []Task{{ID: "a"}}}, true, ""},
		"it runs tasks":             {rentForTasks(smallOffer, 4*time.Hour, nil, "a"), Program{State: ProgramDone}, "", &fakeTasks{tasks: []Task{{ID: "a"}}}, false, ""},
		"something ran there":       {rentForTasks(smallOffer, 4*time.Hour, nil, "a"), Program{State: ProgramFailed}, "", &fakeTasks{tasks: []Task{ran}}, false, ""},
		"nobody knows what it runs": {rentForTasks(smallOffer, 4*time.Hour, nil, "a"), Program{State: ProgramFailed}, "", &fakeTasks{silent: true}, false, ""},
		"for a person":              {rentFor(smallOffer, 4*time.Hour), Program{State: ProgramFailed}, "", &fakeTasks{}, false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.Tasks, w.setup.is = c.tasks, c.program
			if c.bridge != "" {
				w.bridge.state = c.bridge
			}
			op, review := w.do(c.change)
			warned := slices.ContainsFunc(review.Consequences, func(c *rentalv1.Consequence) bool {
				return c.Kind == "ends_without_tasks" && c.Takes.AsDuration() == monitorSetup
			})
			if warned != (c.change.GetRent().GetForTasks() != nil) {
				t.Fatalf("the review says %v", review.Consequences)
			}
			w.pass(monitorSetup - 3*time.Minute)
			w.want(op.RentalID, On)
			w.Engine = w.restart(w.DB)
			w.pass(15 * time.Minute)
			if !c.ends {
				w.want(op.RentalID, On)
				return
			}
			r := w.want(op.RentalID, Ended)
			receipt, err := w.Receipt(t.Context(), person, r.ID)
			if err != nil || receipt.EndedBy != ByNoTasks || !receipt.ReallyGone || receipt.Cost.GetMicros() <= 0 || receipt.Files.State != "none" {
				t.Fatalf("%v %v", receipt, err)
			}
			got, _ := w.Operation(t.Context(), person, op.ID)
			state, code := rentalv1.OperationState_OPERATION_STATE_REFUSED, "took_no_tasks"
			if c.program.State == ProgramLimited {
				// The rental itself worked, and what was missing was said then.
				state, code = rentalv1.OperationState_OPERATION_STATE_DONE, "monitor_limited"
			}
			if got.State != state || got.Code != code || got.Detail != c.detail {
				t.Fatalf("%v %q %q", got.State, got.Code, got.Detail)
			}
			story, _ := w.Story(t.Context(), w.clock().Add(-24*time.Hour))
			ends := slices.DeleteFunc(story, func(h Happened) bool { return h.Kind == "rented" })
			if len(ends) != 1 || ends[0].Reason != ByNoTasks {
				t.Fatalf("told as %+v", ends)
			}
			w.pass(4 * time.Hour)
			if w.fake.CreateCalls != 1 {
				t.Fatalf("rented %d times", w.fake.CreateCalls)
			}
		})
	}
}

// Whether it joined is Bridge's answer. When its tasks are over is not.
func TestTasksThatAreOverEndAComputerThatHasNotJoined(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	w := newWorld(t)
	w.Tasks = &fakeTasks{tasks: []Task{{ID: "a", Title: "Render", Finished: true, FilesHome: true, FilesState: "none"}}}
	w.bridge.state = "ONBOARDING_STATE_BOOTSTRAPPING"
	op, _ := w.do(rentForTasks(smallOffer, 4*time.Hour, nil, "a"))
	w.pass(5 * time.Minute)
	if r := w.want(op.RentalID, Ended); r.EndedBy != ByTasksDone {
		t.Fatalf("ended by %q", r.EndedBy)
	}
}

func TestAMoveWaitsUntilTheNewComputerCanRunTasks(t *testing.T) { // [REQ:COMPUTEM-P2-003]
	w := newWorld(t)
	w.Copier, w.Tasks = &fakeCopier{verified: true}, &fakeTasks{}
	id := w.rent(bigOffer, 48)
	w.setup.has, w.setup.is = w.get(id).ComputerID(), Program{State: ProgramWorking}
	w.do(on(id, &rentalv1.MoveToSmaller{OfferId: smallOffer}))
	w.pass(time.Hour)
	w.want(id, On)
	w.setup.is = Program{State: ProgramDone}
	w.pass(10 * time.Minute)
	w.want(id, Ended)
}

func TestTheTimeUntilATaskCanStartIsInTheMostItCosts(t *testing.T) { // [REQ:COMPUTEM-P0-006]
	w := newWorld(t)
	w.Tasks = &fakeTasks{}
	op, _ := w.do(rentForTasks(smallOffer, time.Hour, nil, "a"))
	r := w.get(op.RentalID)
	if least := r.StartsAt.Add(setupTime(r.Offer) + monitorSetup + withSlack(time.Hour) + finishReserve); r.EndsAt.Before(least) {
		t.Fatalf("it ends at %v, before the task could have had its time (%v)", r.EndsAt, least)
	}
	if r.AtMost.GetMicros() < r.commitment().Whole().GetMicros() {
		t.Fatal("the most it costs leaves out some of that time")
	}
}

func TestAChangeTwoRentalsWorkOnLosesNoStep(t *testing.T) { // [REQ:COMPUTEM-P2-003]
	w := newWorld(t)
	op, _ := w.do(rentFor(smallOffer, time.Hour))
	one, _ := w.Operation(t.Context(), person, op.ID)
	other, _ := w.Operation(t.Context(), person, op.ID)
	save := func(o *Operation) error {
		return w.write(t.Context(), func(tx txn) error { return w.saveOperation(t.Context(), tx, o) })
	}
	one.mark(stepCreate, stepDone, Why{}, w.clock())
	other.mark(stepJoin, stepDone, Why{}, w.clock())
	if err := save(one); err != nil {
		t.Fatal(err)
	}
	if err := save(other); !errors.Is(err, errChanged) {
		t.Fatalf("the first one's step is written over: %v", err)
	}
}

func TestAComputerThatJoinedIsNeverForgotten(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	w := newWorld(t)
	op, _ := w.do(rentFor(smallOffer, time.Hour))
	// This computer cannot write down that the step is done, once.
	if _, err := w.DB.Exec(`CREATE TRIGGER full BEFORE UPDATE ON rentals WHEN new.bridge_machine_id<>'' BEGIN SELECT RAISE(ABORT,'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	w.pass(time.Minute)
	if r := w.get(op.RentalID); r.MachineID != "" {
		t.Fatal("the write was to fail")
	}
	if _, err := w.DB.Exec(`DROP TRIGGER full`); err != nil {
		t.Fatal(err)
	}
	w.pass(time.Minute)
	if r := w.get(op.RentalID); r.MachineID == "" {
		t.Fatal("it joined, and its rental does not know")
	}
}

// An image with tasks in its queue would run them twice: on the server that
// still ends, and again on the computer that comes back.
func TestAnImageIsOnlySavedWithoutTasksInItsQueue(t *testing.T) { // [REQ:COMPUTEM-P2-002]
	for name, c := range map[string]struct {
		inQueue []Task
		noRest  error
		code    string
	}{
		"a task saves its work":     {inQueue: []Task{{ID: "t1", Title: "Render"}}, code: "tasks_ending"},
		"the computer is not heard": {noRest: plain.New("That computer does not answer"), code: "tasks_not_off"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			tasks := &fakeTasks{inQueue: c.inQueue, noRest: c.noRest}
			w.Tasks = tasks
			id := w.rent(smallOffer, 48)
			op, _ := w.do(on(id, &rentalv1.Park{}))
			w.pass(10 * time.Minute)
			w.want(id, Parking)
			if op, _ = w.Operation(t.Context(), person, op.ID); op.Code != c.code || w.fake.ImageCalls != 0 {
				t.Fatalf("%q, after %d images", op.Code, w.fake.ImageCalls)
			}

			tasks.inQueue, tasks.noRest = nil, nil
			w.pass(5 * time.Minute)
			w.want(id, Parked)
			if op, _ = w.Operation(t.Context(), person, op.ID); op.State != rentalv1.OperationState_OPERATION_STATE_DONE || op.Code != "" {
				t.Fatalf("%v %q %v", op.State, op.Code, op.Steps)
			}

			w.do(on(id, &rentalv1.BringBack{Duration: durationpb.New(48 * time.Hour)}))
			w.pass(5 * time.Minute)
			w.want(id, On)
			tasks.inQueue, tasks.noRest = c.inQueue, c.noRest
			images := w.fake.ImageCalls
			op, _ = w.do(on(id, &rentalv1.Park{}))
			w.pass(restTime + 5*time.Minute)
			w.want(id, On)
			if op, _ = w.Operation(t.Context(), person, op.ID); op.State != rentalv1.OperationState_OPERATION_STATE_REFUSED || op.Code != "park_gave_up" || w.fake.ImageCalls != images {
				t.Fatalf("%v %q after %d images: it stays on, and says why", op.State, op.Code, w.fake.ImageCalls-images)
			}
		})
	}
}

// Parking is what saves money, so a computer that never had what runs tasks may
// not wait for it. One that has it and is silent may hide a task.
func TestOnlyAComputerThatCanHaveTasksIsAskedToLetThemGo(t *testing.T) { // [REQ:COMPUTEM-P2-002]
	put, never := Program{State: ProgramDone}, Program{State: ProgramNone}
	for name, c := range map[string]struct {
		join              Program
		there, mute, bare bool
	}{
		"nothing was ever put there":            {join: never, bare: true},
		"it was put there and is silent":        {join: put},
		"it could not be put there":             {join: Program{State: ProgramFailed}, bare: true},
		"it is being put there":                 {join: Program{State: ProgramWorking}},
		"a person put it there by hand":         {join: never, there: true},
		"the computer does not say what it has": {join: never, mute: true},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.setup.is, w.setup.there, w.setup.mute = c.join, c.there, c.mute
			w.Tasks = &fakeTasks{unread: true}
			id := w.rent(smallOffer, 48)
			said := func(change *rentalv1.Change, kind string) bool {
				t.Helper()
				review, err := w.Review(t.Context(), person, change)
				if err != nil {
					t.Fatal(err)
				}
				return slices.ContainsFunc(review.GetConsequences(), func(one *rentalv1.Consequence) bool { return one.GetKind() == kind })
			}
			park, end := on(id, &rentalv1.Park{}), on(id, &rentalv1.EndNow{})
			if said(park, "no_tasks") != c.bare || said(park, "tasks_unknown") == c.bare || said(end, "tasks_unknown") == c.bare || said(end, "no_tasks") {
				t.Fatalf("a review says something else than bare=%v", c.bare)
			}
			for _, change := range []*rentalv1.Change{on(id, &rentalv1.EndAfterTasks{}), on(id, &rentalv1.MoveToSmaller{OfferId: smallOffer})} {
				review, err := w.Review(t.Context(), person, change)
				if err != nil {
					t.Fatal(err)
				}
				if refused := strings.HasPrefix(review.GetGateReason(), "Its own tasks could not be read"); refused == c.bare {
					t.Errorf("%T: %q", change.GetAction(), review.GetGateReason())
				}
			}
			op, _ := w.do(park)
			if op.has(stepRest) == c.bare {
				t.Errorf("steps %v", op.Steps)
			}
			w.pass(5 * time.Minute)
			if c.bare {
				w.want(id, Parked)
				return
			}
			w.want(id, Parking)
			w.pass(restTime)
			w.want(id, On)
			if op, _ = w.Operation(t.Context(), person, op.ID); op.Code != "park_gave_up" || w.fake.ImageCalls != 0 {
				t.Errorf("%q after %d images", op.Code, w.fake.ImageCalls)
			}
		})
	}
}

// A computer is on and costs money before it has joined, and also when it never
// does. That System Monitor is still to come there is no reason to wait for it.
func TestAComputerThatNeverJoinedParksAtOnce(t *testing.T) { // [REQ:COMPUTEM-P2-002]
	for name, tasks := range map[string]*fakeTasks{
		"System Monitor answers here":      {},
		"System Monitor does not run here": {silent: true, noRest: plain.New("System Monitor is not running")},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.bridge.state = "ONBOARDING_STATE_RUNNING"
			w.Tasks = tasks
			id := w.rent(smallOffer, 48)
			if r := w.want(id, On); r.MachineID != "" {
				t.Fatal("it was not to join")
			}
			op, _ := w.do(on(id, &rentalv1.Park{}))
			w.pass(5 * time.Minute)
			w.want(id, Parked)
			if op.has(stepRest) || tasks.rested.Load() != 0 || w.setup.looked.Load() != 0 {
				t.Errorf("steps %v, its queue asked %d times, its apps %d times", op.Steps, tasks.rested.Load(), w.setup.looked.Load())
			}
		})
	}
}

// Another app runs a website, and it is in no queue. System Monitor's silence
// about a queue that never was must not keep its computer from parking.
func TestAWebsitesComputerParksWithoutSystemMonitor(t *testing.T) { // [REQ:COMPUTEM-P2-002]
	for name, purpose := range map[string]Purpose{"a person's own computer": ForPerson, "one a deployment rented": ForDeployment} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.setup.is = Program{State: ProgramNone}
			silent := plain.New("That computer does not answer")
			tasks := &fakeTasks{unread: true, noRest: silent, tasks: []Task{{ID: "site", Title: "Shop", AlwaysOn: true, Running: true, Outside: true}}}
			w.Tasks = tasks
			id := w.rent(smallOffer, 48)
			if _, err := w.DB.Exec(`UPDATE rentals SET purpose=? WHERE id=?`, purpose, id); err != nil {
				t.Fatal(err)
			}
			op, review := w.do(on(id, &rentalv1.Park{}))
			var said []string
			for _, one := range review.GetConsequences() {
				said = append(said, one.GetKind())
			}
			if !slices.Contains(said, "website_offline") || slices.Contains(said, "tasks_unknown") || slices.Contains(said, "no_tasks") || op.has(stepRest) {
				t.Errorf("it says %v, with the steps %v", said, op.Steps)
			}
			w.pass(5 * time.Minute)
			w.want(id, Parked)
			if tasks.rested.Load() != 0 {
				t.Error("a queue that is not there was asked to let go")
			}
		})
	}
}

// What the rental's record knows is not asked again, and an image keeps System
// Monitor for the next server.
func TestARentalRemembersThatItHadSystemMonitor(t *testing.T) { // [REQ:COMPUTEM-P2-002]
	w := newWorld(t)
	w.setup.is = Program{State: ProgramDone}
	w.Tasks = &fakeTasks{}
	id := w.rent(smallOffer, 48)
	w.do(on(id, &rentalv1.Park{}))
	w.pass(5 * time.Minute)
	w.want(id, Parked)
	w.setup.is = Program{State: ProgramWorking}
	w.do(on(id, &rentalv1.BringBack{Duration: durationpb.New(48 * time.Hour)}))
	w.pass(5 * time.Minute)
	w.want(id, On)
	w.Tasks = &fakeTasks{unread: true}
	if op, _ := w.do(on(id, &rentalv1.Park{})); !op.has(stepRest) || w.setup.looked.Load() != 0 {
		t.Errorf("steps %v, asked %d times", op.Steps, w.setup.looked.Load())
	}
}

func TestParkingNamesWhatWaitsForTheComputer(t *testing.T) { // [REQ:COMPUTEM-P2-002]
	w := newWorld(t)
	at := w.clock().Add(5 * time.Hour)
	w.Tasks = &fakeTasks{tasks: []Task{
		{ID: "t1", Title: "Render", Running: true}, {ID: "t2", Title: "Sort"}, {ID: "t3", Title: "Nightly", At: at},
		{ID: "t4", Title: "Shop", AlwaysOn: true, Running: true}, {ID: "t5", Title: "Old", Finished: true},
		{ID: "t6", Title: "Backup", Itself: true},
	}}
	id := w.rent(smallOffer, 48)
	review, err := w.Review(t.Context(), person, on(id, &rentalv1.Park{}))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, c := range review.Consequences {
		got[c.Subject] = c.Kind
		if c.At.IsValid() != (c.Subject == "Nightly") || c.Subject == "Nightly" && !c.At.AsTime().Equal(at) {
			t.Errorf("%s at %v", c.Subject, c.At)
		}
	}
	want := map[string]string{"Render": "task_starts_over", "Sort": "task_stays", "Nightly": "task_misses", "Shop": "website_offline", "Backup": "task_may_repeat", w.get(id).Address: "address_changes"}
	if !maps.Equal(got, want) {
		t.Fatalf("%v, want %v", got, want)
	}
	// The website's visitors wait longer than the computer itself needs.
	site := review.BackIn.AsDuration()
	w.Tasks = &fakeTasks{}
	if review, err = w.Review(t.Context(), person, on(id, &rentalv1.Park{})); err != nil || site != review.BackIn.AsDuration()+websiteBack {
		t.Fatalf("back in %v with a website, %v without, %v", site, review.GetBackIn().AsDuration(), err)
	}
}

// Bridge ends a join that was asked to install nothing further as "paired".
func TestAPairedComputerHasJoined(t *testing.T) {
	w := newWorld(t)
	w.bridge.state = "ONBOARDING_STATE_PAIRED"
	op, _ := w.do(rentFor(smallOffer, 2*time.Hour))
	w.pass(3 * time.Minute)
	if r := w.want(op.RentalID, On); r.MachineID == "" || w.bridge.starts != 1 {
		t.Fatalf("joined %q after %d starts", r.MachineID, w.bridge.starts)
	}
}

// pagedProvider has a page on its own site for each server.
type pagedProvider struct{ provider.Provider }

func (pagedProvider) ServerPage(id string) string { return "https://pages.example/servers/" + id }

// "Still charging" leads to that server, where the provider has such a page.
func TestOnlyAProviderWithServerPagesGivesOne(t *testing.T) { // [REQ:COMPUTEM-P0-004]
	w := newWorld(t)
	name := w.fake.Name()
	if got := w.ServerPage(name, "17"); got != "" {
		t.Fatalf("a provider without pages gave %q", got)
	}
	w.Providers = provider.NewRegistry(pagedProvider{w.fake})
	if got := w.ServerPage(name, "17"); got != "https://pages.example/servers/17" {
		t.Fatalf("got %q", got)
	}
	if got := w.ServerPage(name, ""); got != "" {
		t.Fatalf("a page for no server: %q", got)
	}
}

// "At most" is the price of the time. Traffic has no most, so it is said before
// renting that it is not in it, unless the provider charges none.
func TestItIsSaidBeforeRentingThatTrafficIsNotInThePrice(t *testing.T) { // [REQ:COMPUTEM-P0-005]
	w := newWorld(t)
	said := func() *rentalv1.Consequence {
		t.Helper()
		review, err := w.Review(t.Context(), person, rentFor(smallOffer, time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		return consequenceOf(review, "traffic_extra")
	}
	if got := said(); got == nil || got.Subject == "" {
		t.Fatalf("traffic is not mentioned: %v", got)
	}
	w.fake.Set(func(f *provider.Fake) {
		for i := range f.Sells {
			f.Sells[i].TrafficFree = true
		}
	})
	w.Engine = w.restart(w.DB)
	if got := said(); got != nil {
		t.Fatalf("free traffic is warned about: %v", got)
	}
}

// Nothing keeps an address, so parking and coming back say that it changes.
func TestParkingAndComingBackSayTheAddressChanges(t *testing.T) { // [REQ:COMPUTEM-P2-002]
	w := newWorld(t)
	id := w.rent(smallOffer, 3)
	old := w.get(id).Address
	if old == "" {
		t.Fatal("it has no address")
	}
	park, review := w.do(on(id, &rentalv1.Park{}))
	if got := consequenceOf(review, "address_changes"); got == nil || got.Subject != old {
		t.Fatalf("parking says %v", review.Consequences)
	}
	w.pass(10 * time.Minute)
	w.want(park.RentalID, Parked)
	review, err := w.Review(t.Context(), person, on(id, &rentalv1.BringBack{Duration: durationpb.New(time.Hour)}))
	if got := consequenceOf(review, "address_changes"); err != nil || got == nil || got.Subject != old {
		t.Fatalf("coming back says %v, %v", review.GetConsequences(), err)
	}
}

func consequenceOf(review *rentalv1.Review, kind string) *rentalv1.Consequence {
	i := slices.IndexFunc(review.GetConsequences(), func(c *rentalv1.Consequence) bool { return c.Kind == kind })
	if i < 0 {
		return nil
	}
	return review.Consequences[i]
}

// Letting go of a provider puts more out of sight than its computers: what is
// planned on them, what they keep watch over, and the nights still to be rented
// there.
func TestLettingGoOfAProviderNamesTasksAndPlans(t *testing.T) { // [REQ:COMPUTEM-P0-011]
	n := everyNight(t, 3)
	n.live(20 * time.Minute)
	on, err := n.rentals(t.Context(), n.DB, `WHERE state='on'`)
	if err != nil || len(on) != 1 {
		t.Fatalf("%v %v", on, err)
	}
	n.Tasks = &fakeTasks{tasks: []Task{{ID: "t1", Title: "Checks"}, {ID: "t2", Title: "Done", Finished: true}}}
	n.Watch = &fakeWatch{chosen: true, awake: true, engine: func() *Engine { return n.Engine }}
	said := func(extra ...string) map[string]string {
		t.Helper()
		got, err := n.OutOfSight(t.Context(), n.fake.Name(), extra)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, c := range got {
			out[c.Kind+" "+c.Subject] = c.Kind
		}
		return out
	}
	got := said()
	if len(got) != 2 || got["task_unseen Checks"] == "" || !slices.ContainsFunc(slices.Collect(maps.Values(got)), func(kind string) bool { return kind == "rounds_stop" }) {
		t.Fatalf("%v", got)
	}
	// The computer that keeps watch is one of them.
	if got := said("node:tower"); got["watcher_lost "] == "" {
		t.Fatalf("%v says nothing of the watcher", got)
	}
}
