package rental

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"compute-manager/internal/plain"
	"compute-manager/internal/provider"

	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	"google.golang.org/protobuf/proto"
)

// carried is a world whose files take this long to copy.
func carried(t *testing.T, takes time.Duration) (*world, *fakeCopier) {
	w := newWorld(t)
	c := &fakeCopier{verified: true, holds: 5 << 30, speed: takes, now: w.clock, kept: w.clock().Add(30 * 24 * time.Hour), off: WhileOff{Where: "watcher", Place: "Attic"}}
	w.Copier = c
	return w, c
}

func (w *world) receiptOf(id string) *rentalv1.Receipt {
	w.Helper()
	receipt, err := w.Receipt(w.Context(), person, id)
	if err != nil {
		w.Fatal(err)
	}
	return receipt
}

// until lets time go by up to a moment, and reports what ended by then.
func (w *world) until(at time.Time) { w.Helper(); w.pass(at.Sub(w.clock())) }

func TestAPlainEndKeepsACopyByDefault(t *testing.T) { // [REQ:COMPUTEM-P1-007]
	w, copier := carried(t, 40*time.Minute)
	id := w.rent(smallOffer, 6)
	end := w.get(id).EndsAt
	w.until(end.Add(-62 * time.Minute))
	if len(copier.begun) != 0 {
		t.Fatal("it was copied long before the end, so what is made meanwhile is missing")
	}
	w.until(end.Add(-58 * time.Minute))
	if len(copier.begun) != 1 {
		t.Fatal("a copy of 40 minutes has not begun an hour before the end")
	}
	w.until(end.Add(-time.Minute))
	if r := w.want(id, On); r.Copying.Made == nil || r.Copying.Risk != "" {
		t.Fatalf("not done with time to spare: %+v", r.Copying)
	}
	w.pass(3 * time.Minute)
	r, receipt := w.want(id, Ended), w.receiptOf(id)
	if r.EndedAt.After(end.Add(time.Minute)) {
		t.Fatalf("ended %v, and its end was %v", r.EndedAt, end)
	}
	f := receipt.Files
	if f.State != "copied" || f.Place != "Tower" || f.Reason != "" || !receipt.ReallyGone || !receipt.CanBringBack {
		t.Fatalf("receipt %v", receipt)
	}
	if !slices.Equal(f.Folders, []string{"~/Files"}) || !slices.Contains(f.LeftOut, "databases") || !slices.Contains(f.LeftOut, "system") {
		t.Fatalf("the receipt does not say what was copied and what was not: %v", f)
	}
}

func TestASmallCopyStillGetsTenMinutes(t *testing.T) {
	w, copier := carried(t, 0)
	id := w.rent(smallOffer, 3)
	end := w.get(id).EndsAt
	if w.until(end.Add(-11 * time.Minute)); len(copier.begun) != 0 {
		t.Fatal("too early")
	}
	if w.until(end.Add(-10*time.Minute + time.Minute)); len(copier.begun) != 1 {
		t.Fatal("less than ten minutes are left and it has not begun")
	}
}

func TestTheEndTimeWinsOverACopyThatIsTooSlow(t *testing.T) { // [REQ:COMPUTEM-P2-004]
	w, copier := carried(t, 20*time.Minute)
	id := w.rent(smallOffer, 6)
	end := w.get(id).EndsAt
	w.until(end.Add(-29 * time.Minute))
	copier.set(func(f *fakeCopier) { f.speed = 3 * time.Hour }) // The line got slow.
	w.pass(time.Minute)
	plan := w.FilesPlan(w.get(id))
	if plan.Risk != "too_late" || !plan.EnoughUntil.AsTime().After(end) {
		t.Fatalf("nobody is told in time, or not what would help: %v", plan)
	}
	w.pass(5 * time.Minute)
	if again := w.FilesPlan(w.get(id)); !again.EnoughUntil.AsTime().Equal(plan.EnoughUntil.AsTime()) {
		t.Fatalf("the same warning would come again: %v, then %v", plan.EnoughUntil, again.EnoughUntil)
	}
	w.until(end.Add(2 * time.Minute))
	w.want(id, Ended)
	receipt := w.receiptOf(id)
	if receipt.Files.State != "lost" || receipt.Files.Reason == "" || receipt.CanBringBack || !receipt.ReallyGone || len(copier.dropped) != 1 {
		t.Fatalf("receipt %v, called off %v", receipt, copier.dropped)
	}
}

func TestALongerEndSavesACopyThatWasTooSlow(t *testing.T) {
	w, copier := carried(t, 20*time.Minute)
	id := w.rent(smallOffer, 6)
	w.until(w.get(id).EndsAt.Add(-29 * time.Minute))
	copier.set(func(f *fakeCopier) { f.speed = 80 * time.Minute })
	w.pass(time.Minute)
	later := w.FilesPlan(w.get(id)).EnoughUntil.AsTime().Add(time.Hour)
	if _, review := w.do(on(id, later)); review.Files.GetWhat() != "copy" {
		t.Fatalf("review %v", review.Files)
	}
	w.until(later.Add(2 * time.Minute))
	w.want(id, Ended)
	// It began before the longer end was known, so the receipt says from when
	// it is.
	if receipt := w.receiptOf(id); receipt.Files.State != "copied" || !strings.Contains(receipt.Files.Reason, "The copy is from 10 Mar") || !receipt.CanBringBack {
		t.Fatalf("receipt %v", receipt)
	}
}

// A full disk names a folder of this computer. A person reads that it did not
// work, and nothing of the program's own words, wherever the reason shows up.
func TestAFullDiskHereIsNotReadOutOnThePage(t *testing.T) { // [REQ:COMPUTEM-P1-007]
	full := fmt.Errorf("save the copy: %w", &fs.PathError{Op: "mkdir", Path: "/home/someone/files", Err: syscall.ENOSPC})
	w, copier := carried(t, time.Minute)
	copier.broken = full
	id := w.rent(smallOffer, 6)
	end := w.get(id).EndsAt
	w.until(end.Add(-8 * time.Minute))
	plan := w.FilesPlan(w.get(id))
	if plan.Risk != "failing" || plan.RiskDetail != plain.Fault {
		t.Errorf("before the end: %v", plan)
	}
	w.until(end.Add(30 * time.Minute))
	list, err := w.Operations(w.Context(), person, false, id)
	if err != nil {
		t.Fatal(err)
	}
	shown := []string{w.receiptOf(id).String()}
	for _, o := range list {
		shown = append(shown, o.Proto().String())
	}
	if len(shown) < 2 {
		t.Fatalf("nothing was shown: %v", shown)
	}
	for _, text := range shown {
		if strings.Contains(text, "mkdir") || strings.Contains(text, "someone") || strings.Contains(text, "no space") {
			t.Errorf("a person reads %s", text)
		}
	}
}

func TestADamagedCopyIsNeverCalledACopy(t *testing.T) { // [REQ:COMPUTEM-P1-007]
	w, copier := carried(t, time.Minute)
	copier.broken = plain.New("what arrived is not what left")
	id := w.rent(smallOffer, 6)
	end := w.get(id).EndsAt
	w.until(end.Add(-8 * time.Minute))
	if plan := w.FilesPlan(w.get(id)); plan.Risk != "failing" || !strings.Contains(plan.RiskDetail, "not what left") || plan.EnoughUntil == nil {
		t.Fatalf("plan %v", plan)
	}
	w.until(end.Add(2 * time.Minute))
	w.want(id, Ended)
	if f := w.receiptOf(id).Files; f.State != "lost" || !strings.Contains(f.Reason, "not what left") {
		t.Fatalf("receipt %v", f)
	}
}

func TestARetryStillRunningDoesNotSayTheFilesAreSafe(t *testing.T) { // [REQ:COMPUTEM-P1-007]
	w, copier := carried(t, 20*time.Minute)
	copier.broken = plain.New("the line broke")
	id := w.rent(smallOffer, 6)
	end := w.get(id).EndsAt
	w.until(end.Add(-25 * time.Minute))
	failed := w.FilesPlan(w.get(id))
	if failed.Risk != "failing" {
		t.Fatalf("plan %v", failed)
	}
	copier.set(func(f *fakeCopier) { f.broken = nil }) // It runs, with nothing to show yet.
	w.pass(3 * time.Minute)
	if plan := w.FilesPlan(w.get(id)); plan.Risk != "failing" || plan.RiskDetail != failed.RiskDetail || !plan.EnoughUntil.AsTime().Equal(failed.EnoughUntil.AsTime()) {
		t.Fatalf("nothing was copied, and the warning is %v", plan)
	}
	w.until(end.Add(-2 * time.Minute))
	if r := w.want(id, On); r.Copying.Made == nil || r.Copying.Risk != "" {
		t.Fatalf("it was copied, and the warning is %+v", r.Copying)
	}
}

func TestARetryForACopyFirstEndKeepsTheWarningUntilItIsDone(t *testing.T) { // [REQ:COMPUTEM-P1-007]
	w, copier := carried(t, 20*time.Minute)
	id := w.rent(smallOffer, 6)
	w.pass(time.Minute)
	copier.set(func(f *fakeCopier) { f.broken = plain.New("the line broke") })
	w.do(on(id, &rentalv1.EndNow{CopyFiles: true}))
	w.pass(2 * time.Minute)
	if r := w.get(id); r.Copying.Risk != "failing" {
		t.Fatalf("%+v", r.Copying)
	}
	copier.set(func(f *fakeCopier) { f.broken = nil })
	w.pass(3 * time.Minute)
	if plan := w.FilesPlan(w.get(id)); plan.GetRisk() != "failing" {
		t.Fatalf("nothing was copied, and the warning is %v", plan)
	}
	w.pass(30 * time.Minute)
	if r := w.want(id, Ended); r.Copying.Risk != "" || r.Files.State != "copied" || r.Files.Reason != "" {
		t.Fatalf("%+v %+v", r.Copying, r.Files)
	}
}

func TestATryThatFailsLeavesCannotAsItIs(t *testing.T) { // [REQ:COMPUTEM-P1-008]
	w, copier := carried(t, 20*time.Minute)
	copier.cannot, copier.broken = "they cannot be copied", plain.New("the line broke")
	id := w.rent(smallOffer, 6)
	w.until(w.get(id).EndsAt.Add(-25 * time.Minute))
	if r := w.want(id, On); r.Copying.Risk != "cannot" || r.Copying.Why != "they cannot be copied" {
		t.Fatalf("%+v", r.Copying)
	}
}

// Not being able to reach the computer is an error and keeps the warning. Away
// is something else: the files were read back off it.
func TestFilesReadBackOffTheComputerEndAFailingWarning(t *testing.T) { // [REQ:COMPUTEM-P1-007]
	w, copier := carried(t, 20*time.Minute)
	copier.broken = plain.New("the line broke")
	id := w.rent(smallOffer, 6)
	w.until(w.get(id).EndsAt.Add(-25 * time.Minute))
	copier.set(func(f *fakeCopier) { f.broken, f.away = nil, true })
	w.pass(3 * time.Minute)
	if r := w.want(id, On); r.Copying.Risk != "" {
		t.Fatalf("%+v", r.Copying)
	}
}

func TestASwitchedOffCopyIsNotMade(t *testing.T) {
	w, copier := carried(t, 5*time.Minute)
	rent := rentFor(smallOffer, 6*time.Hour)
	rent.GetRent().CopyFiles = proto.Bool(false)
	op, review := w.do(rent)
	if review.Files.What != "erase" || len(review.Files.Folders) != 0 {
		t.Fatalf("review %v", review.Files)
	}
	other := w.rent(smallOffer, 6)
	w.pass(time.Minute)
	if len(copier.orders) != 1 {
		t.Fatalf("prepared %v, want one", copier.orders)
	}
	// The same switch when the end is changed, and by itself.
	end := w.get(other).EndsAt
	c := on(other, end.Add(time.Hour))
	c.GetChangeEnd().CopyFiles = proto.Bool(false)
	w.do(c)
	w.pass(time.Minute)
	if len(copier.orders) != 0 {
		t.Fatalf("still prepared: %v", copier.orders)
	}
	alone := &rentalv1.Change{ComputerId: ComputerID(other), Action: &rentalv1.Change_ChangeEnd{ChangeEnd: &rentalv1.ChangeEnd{CopyFiles: proto.Bool(true)}}}
	if _, review := w.do(alone); review.Files.What != "copy" || !review.EndsAt.AsTime().Equal(end.Add(time.Hour)) {
		t.Fatalf("review %v", review)
	}
	// A changed end alone leaves the switch as it is.
	w.do(on(op.RentalID, w.get(op.RentalID).EndsAt.Add(time.Hour)))
	w.until(end.Add(2 * time.Hour))
	w.want(op.RentalID, Ended)
	w.want(other, Ended)
	if f := w.receiptOf(op.RentalID).Files; f.State != "erased" {
		t.Fatalf("receipt %v", f)
	}
	if f := w.receiptOf(other).Files; f.State != "copied" {
		t.Fatalf("receipt %v", f)
	}
}

// watcherEnds is what a watcher reports after it ended a rental by itself.
func (w *world) watcherEnds(id string, at time.Time) {
	w.Helper()
	r := w.get(id)
	result := Result{ID: "x", RentalID: id, Outcome: "ended"}
	for _, res := range r.remaining() {
		if owner, ok := any(w.fake).(provider.ResourceOwner); ok {
			_ = owner.EndResource(w.Context(), res)
		}
		result.Gone = append(result.Gone, GoneResource{Resource: res, At: at})
	}
	if err := w.take(w.Context(), result); err != nil {
		w.Fatal(err)
	}
}

func (w *world) sleep(d time.Duration) { w.mu.Lock(); w.at = w.at.Add(d); w.mu.Unlock() }

func TestFilesWaitOnTheWatcherWhileThisComputerIsOff(t *testing.T) { // [REQ:COMPUTEM-P2-004]
	for name, arrive := range map[string]bool{"and come home": true, "and never do": false} {
		t.Run(name, func(t *testing.T) {
			w, copier := carried(t, 10*time.Minute)
			id := w.rent(smallOffer, 6)
			end := w.get(id).EndsAt
			w.pass(10 * time.Minute)
			var at time.Time
			for _, at = range copier.orders {
			}
			if len(copier.orders) != 1 || at.After(end.Add(-10*time.Minute)) {
				t.Fatalf("the computer does not know when to send its files: %v", copier.orders)
			}
			// Off from here until long after the end. The watcher ended it.
			w.sleep(20 * time.Hour)
			copier.set(func(f *fakeCopier) { f.speed = 1000 * time.Hour })
			w.watcherEnds(id, end)
			w.pass(2 * time.Minute)
			w.want(id, Ended)
			if receipt := w.receiptOf(id); receipt.Files.State != "waiting" || receipt.Files.Place != "Attic" || receipt.ReallyGone {
				t.Fatalf("receipt %v", receipt)
			}
			if !arrive {
				if w.pass(7*24*time.Hour + time.Hour); w.receiptOf(id).Files.State != "lost" {
					t.Fatalf("nobody has them: %v", w.receiptOf(id).Files)
				}
				return
			}
			copier.set(func(f *fakeCopier) { f.away = true })
			w.pass(48 * time.Hour)
			if f := w.receiptOf(id).Files; f.State != "waiting" {
				t.Fatalf("they are there and not given up: %v", f)
			}
			copier.set(func(f *fakeCopier) { f.away, f.speed = false, 0 })
			w.pass(5 * time.Minute)
			if receipt := w.receiptOf(id); receipt.Files.State != "copied" || receipt.Files.Reason != "" || !receipt.ReallyGone {
				t.Fatalf("receipt %v", receipt)
			}
		})
	}
}

func TestFilesThatLeftInTimeAreNotLost(t *testing.T) {
	w, copier := carried(t, 5*time.Minute)
	id := w.rent(smallOffer, 6)
	end := w.get(id).EndsAt
	copier.set(func(f *fakeCopier) { f.away = true }) // Home, and not on the backup drive yet.
	w.until(end.Add(2 * time.Minute))
	w.want(id, Ended)
	if f := w.receiptOf(id).Files; f.State != "waiting" {
		t.Fatalf("receipt %v", f)
	}
	copier.set(func(f *fakeCopier) { f.away = false })
	if w.pass(5 * time.Minute); w.receiptOf(id).Files.State != "copied" {
		t.Fatalf("receipt %v", w.receiptOf(id).Files)
	}
}

func TestTheRentReviewSaysWhereFilesGo(t *testing.T) {
	w, copier := carried(t, 0)
	copier.off = WhileOff{Where: "lost", Why: "no other computer is chosen to keep watch"}
	review, err := w.Review(t.Context(), person, rentFor(smallOffer, 6*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	f := review.Files
	if f.What != "copy" || f.Place != "Tower" || f.Bytes != nil || f.WhileOff.Where != "lost" || f.WhileOff.Reason == "" {
		t.Fatalf("files %v", f)
	}
	if left := review.EndsAt.AsTime().Sub(f.StartsAt.AsTime()); left < 10*time.Minute {
		t.Fatalf("only %v for the copy", left)
	}
	copier.cannot = "no backup drive can be reached"
	if review, err = w.Review(t.Context(), person, rentFor(smallOffer, 6*time.Hour)); err != nil || review.Files.What != "lost" || review.Files.RiskDetail != copier.cannot || review.Gate != 0 {
		t.Fatalf("a person may still rent, knowing it: %v %v", review.GetFiles(), err)
	}
}

func TestTasksWaitForTheRestOfTheFilesOnlySoLong(t *testing.T) {
	for name, x := range map[string]struct {
		holds int64
		speed time.Duration
		state string
		by    time.Duration
	}{
		"nothing else there": {0, 5 * time.Minute, "none", 2 * time.Minute},
		"copied":             {1 << 30, 5 * time.Minute, "copied", 8 * time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			w, copier := carried(t, x.speed)
			copier.holds = x.holds
			tasks := &fakeTasks{tasks: []Task{{ID: "t1", Title: "Render", Running: true}}}
			w.Tasks = tasks
			op, _ := w.do(rentForTasks(bigOffer, 4*time.Hour, nil, "t1"))
			w.pass(time.Hour)
			tasks.tasks = []Task{{ID: "t1", Title: "Render", Finished: true, FilesHome: true, FilesState: "none"}}
			w.pass(x.by)
			w.want(op.RentalID, Ended)
			if f := w.receiptOf(op.RentalID).Files; f.State != x.state {
				t.Fatalf("receipt %v", f)
			}
		})
	}
	w, copier := carried(t, 5*time.Minute)
	tasks := &fakeTasks{tasks: []Task{{ID: "t1", Title: "Render", Running: true}}}
	w.Tasks = tasks
	op, _ := w.do(rentForTasks(bigOffer, 4*time.Hour, nil, "t1"))
	w.pass(time.Hour)
	copier.set(func(f *fakeCopier) { f.broken = errors.New("no") })
	tasks.tasks = []Task{{ID: "t1", Title: "Render", Finished: true, FilesHome: true, FilesState: "none"}}
	w.pass(12 * time.Minute)
	w.want(op.RentalID, Ended)
	if f := w.receiptOf(op.RentalID).Files; f.State != "lost" || f.Reason == "" {
		t.Fatalf("receipt %v", f)
	}
}

func TestAPersonsOwnDiskIsNamedAndLeft(t *testing.T) {
	w, _ := carried(t, 0)
	id := w.rent(smallOffer, 3)
	w.pass(time.Minute)
	mine := provider.Resource{Kind: provider.ResourceDisk, ID: "disk-of-mine"}
	w.fake.Attach(w.get(id).ServerID, mine)
	for name, c := range map[string]*rentalv1.Change{"end": on(id, &rentalv1.EndNow{}), "park": on(id, &rentalv1.Park{})} {
		review, err := w.Review(t.Context(), person, c)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(review.Consequences, func(c *rentalv1.Consequence) bool { return c.Kind == "stays_yours" })
		if i < 0 || review.Consequences[i].Subject != mine.ID || review.Consequences[i].Monthly.GetMicros() != 1_000_000 {
			t.Fatalf("before %s it says %v", name, review.Consequences)
		}
	}
	w.until(w.get(id).EndsAt.Add(5 * time.Minute))
	receipt := w.receiptOf(id)
	if left := receipt.Files.Disks; len(left) != 1 || left[0].Id != mine.ID || left[0].Kind != "disk" || left[0].Monthly.GetMicros() != 1_000_000 {
		t.Fatalf("receipt %v", receipt.Files)
	}
	if slices.ContainsFunc(receipt.Gone, func(g *rentalv1.GoneFact) bool { return g.ProviderResourceId == mine.ID }) {
		t.Fatal("a person's own disk was deleted")
	}
}

func TestFilesThatAreHomeAreNotCopiedAgain(t *testing.T) {
	home := []Task{{ID: "t1", Title: "Render", Finished: true, FilesHome: true, FilesState: "copied", FilesBytes: 7}}
	for name, x := range map[string]struct {
		holds       int64
		home, empty bool
		place       string
		reason      bool
		by          time.Duration
	}{
		// Measured before the files came home, and there is nothing after all.
		"measured too early":              {5 << 30, true, true, "", false, 3 * time.Minute},
		"nothing else is there":           {0, true, true, "", false, 2 * time.Minute},
		"something else is there as well": {1 << 30, true, false, "Tower", true, 4 * time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			w, copier := carried(t, 0)
			copier.holds, copier.home, copier.empty = x.holds, x.home, x.empty
			tasks := &fakeTasks{tasks: []Task{{ID: "t1", Title: "Render", Running: true}}}
			w.Tasks = tasks
			op, _ := w.do(rentForTasks(bigOffer, 4*time.Hour, nil, "t1"))
			w.pass(time.Hour)
			tasks.tasks = home
			w.pass(x.by)
			w.want(op.RentalID, Ended)
			receipt := w.receiptOf(op.RentalID)
			if f := receipt.Files; f.State != "copied" || f.Place != x.place || (f.Reason != "") != x.reason {
				t.Fatalf("receipt %v", f)
			}
			if x.holds == 0 && len(copier.keys) != 0 {
				t.Fatal("it was copied, and there was nothing to copy")
			}
			if receipt.CanBringBack == x.empty {
				t.Fatalf("there is a copy to bring back: %v", receipt.CanBringBack)
			}
		})
	}
}

func TestAtItsEndTimeACopyOfNothingIsNoLoss(t *testing.T) {
	for name, x := range map[string]struct {
		home         bool
		state, place string
	}{"tasks brought all of it home": {true, "copied", "this computer"}, "nobody made a file": {false, "none", ""}} {
		t.Run(name, func(t *testing.T) {
			w, copier := carried(t, 0)
			copier.holds, copier.empty, copier.home = 0, true, x.home
			id := w.rent(smallOffer, 3)
			w.until(w.get(id).EndsAt.Add(2 * time.Minute))
			w.want(id, Ended)
			if f := w.receiptOf(id).Files; f.State != x.state || f.Place != x.place || f.Reason != "" {
				t.Fatalf("receipt %v", f)
			}
		})
	}
}
