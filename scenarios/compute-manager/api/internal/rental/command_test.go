package rental

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"compute-manager/internal/naming"
	"compute-manager/internal/provider"

	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	"google.golang.org/protobuf/types/known/durationpb"
)

// Somebody typed a password into a command and gave the task no name. System
// Monitor then calls the task, and the computer it wants, by that command.
// A computer keeps the name in its rent only when a person surely gave it.
func TestAComputerForTasksKeepsOnlyASureName(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	const asked = "backup --password swordfish"
	named, unnamed := Task{ID: "a", Title: asked}, Task{ID: "a", Title: naming.UnnamedTask, Command: asked}
	for name, c := range map[string]struct {
		tasks *fakeTasks
		ids   []string
		stays bool
	}{
		"a person named the task":            {&fakeTasks{tasks: []Task{named}}, []string{"a"}, true},
		"nobody named the task":              {&fakeTasks{tasks: []Task{unnamed}}, []string{"a"}, false},
		"the task is not saved yet":          {&fakeTasks{}, []string{"a"}, false},
		"one of two is not known":            {&fakeTasks{tasks: []Task{named}}, []string{"a", "b"}, false},
		"System Monitor does not answer":     {&fakeTasks{silent: true, tasks: []Task{named}}, []string{"a"}, false},
		"it was reviewed and is silent then": {&fakeTasks{tasks: []Task{named}}, []string{"a"}, true},
	} {
		w := newWorld(t)
		w.Tasks = c.tasks
		change := rentForTasks(smallOffer, time.Hour, nil, c.ids...)
		change.GetRent().Name = asked
		review, err := w.Review(w.Context(), person, change)
		if err != nil {
			t.Fatal(err)
		}
		c.tasks.silent = c.tasks.silent || strings.HasPrefix(name, "it was reviewed")
		op, err := w.Apply(w.Context(), person, review.Digest, "one press of rent")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := w.get(op.RentalID).Name; (got == asked) != c.stays || got == "" {
			t.Errorf("%s: it is called %q", name, got)
		}
	}
}

// The task is saved a moment after its computer was rented. Then it is known
// who named it.
func TestAComputerGetsTheTitleAPersonGaveItsTask(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	const typed = "backup --password swordfish"
	for name, c := range map[string]struct {
		saved   Task
		renamed string
		want    string
	}{
		"a person named the task":     {Task{ID: "t1", Title: "Voice model"}, "", "Voice model"},
		"nobody named it":             {Task{ID: "t1", Title: naming.UnnamedTask, Command: typed}, "", "2 cores, 4 GB 2"},
		"the computer was named, too": {Task{ID: "t1", Title: "Voice model"}, "Studio", "Studio"},
	} {
		w := newWorld(t)
		tasks := &fakeTasks{}
		w.Tasks = tasks
		first := rentFor(smallOffer, 3*time.Hour)
		first.GetRent().Name = "2 cores, 4 GB"
		w.do(first)
		change := rentForTasks(smallOffer, time.Hour, nil, "t1")
		change.GetRent().Name = cmp.Or(c.saved.Command, c.saved.Title)
		op, _ := w.do(change)
		w.pass(0)
		if got := w.get(op.RentalID).Name; got != "2 cores, 4 GB 2" {
			t.Errorf("%s: before the task is saved it is called %q", name, got)
		}
		if c.renamed != "" {
			if err := w.Rename(w.Context(), op.RentalID, c.renamed); err != nil {
				t.Fatal(err)
			}
		}
		tasks.tasks = []Task{c.saved}
		w.pass(0)
		if got := w.get(op.RentalID).Name; got != c.want {
			t.Errorf("%s: it is called %q", name, got)
		}
	}
}

// However many look, a provider that does not answer is asked once a minute. A
// step that rents still asks at once.
func TestAProviderThatFailsIsLeftAloneForAMinute(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	w := newWorld(t)
	calls := &countedOffers{Fake: w.fake}
	w.Providers = provider.NewRegistry(calls)
	look := func() error {
		_, err := w.Offers(w.Context(), "fake")
		return err
	}
	w.fake.FailWith("offers", provider.ErrFakeOffline)
	left, leave := context.WithCancel(w.Context())
	leave()
	if _, err := w.Offers(left, "fake"); err == nil {
		t.Fatal("somebody who had left got prices")
	}
	before := calls.n.Load()
	var looking sync.WaitGroup
	for range 20 {
		looking.Go(func() {
			if err := look(); !errors.Is(err, provider.ErrFakeOffline) {
				t.Errorf("a look says %v", err)
			}
		})
	}
	looking.Wait()
	if n := calls.n.Load() - before; n != 1 {
		t.Errorf("20 looks asked %d times", n)
	}
	w.fake.FailWith("offers", nil)
	if err := look(); err == nil {
		t.Error("the failure was forgotten at once")
	}
	w.AskAgain("fake")
	if err := look(); err != nil {
		t.Errorf("the key was checked since, and a look says %v", err)
	}
	w.at = w.at.Add(browseAge)
	w.fake.FailWith("offers", provider.ErrFakeOffline)
	if look() == nil {
		t.Fatal("old prices passed as today's")
	}
	w.fake.FailWith("offers", nil)
	if _, _, err := w.offers(w.Context(), "fake", 0); err != nil {
		t.Errorf("a step that rents did not ask: %v", err)
	}
	if err := look(); err != nil {
		t.Errorf("it answered since, and a look says %v", err)
	}
	w.fake.FailWith("offers", provider.ErrFakeOffline)
	w.at = w.at.Add(browseAge)
	if look() == nil {
		t.Fatal("old prices passed as today's")
	}
	w.fake.FailWith("offers", nil)
	w.at = w.at.Add(failedFor)
	if err := look(); err != nil {
		t.Errorf("a minute later: %v", err)
	}
}

type countedOffers struct {
	*provider.Fake
	n atomic.Int32
}

func (c *countedOffers) Offers(ctx context.Context) ([]provider.Offer, error) {
	c.n.Add(1)
	return c.Fake.Offers(ctx)
}

func TestATypedCommandIsSaidAndNeverKept(t *testing.T) { // [REQ:COMPUTEM-P0-009]
	const typed = "backup --password swordfish"
	w := newWorld(t)
	tasks := &fakeTasks{tasks: []Task{{ID: "t1", Title: naming.UnnamedTask, Command: typed, Running: true, EndsAt: w.clock().Add(time.Hour)}}}
	w.Tasks = tasks
	op, _ := w.do(&rentalv1.Change{Action: &rentalv1.Change_Rent{Rent: &rentalv1.Rent{OfferId: smallOffer, Name: typed, Term: &rentalv1.Rent_ForTasks{
		ForTasks: &rentalv1.ForTasks{TaskIds: []string{"t1"}, Expected: durationpb.New(time.Hour), AtMost: durationpb.New(2 * time.Hour)}}}}})
	w.pass(0)
	if r := w.want(op.RentalID, On); r.Name == "" || strings.Contains(r.Name, "swordfish") {
		t.Errorf("the computer is called %q", r.Name)
	}

	review, err := w.Review(w.Context(), person, &rentalv1.Change{ComputerId: ComputerID(op.RentalID), Action: &rentalv1.Change_EndNow{EndNow: &rentalv1.EndNow{}}})
	if err != nil {
		t.Fatal(err)
	}
	said := false
	for _, c := range review.Consequences {
		said = said || c.Subject == typed
	}
	if !said {
		t.Errorf("the person is not told which task ends: %v", review.Consequences)
	}

	tasks.tasks[0].Running, tasks.tasks[0].Finished, tasks.tasks[0].FilesHome, tasks.tasks[0].DoneOn = false, true, true, ComputerID(op.RentalID)
	w.pass(time.Minute)
	w.pass(time.Minute)
	if r := w.want(op.RentalID, Ended); len(r.TaskTitles) != 1 || r.TaskTitles[0] != naming.UnnamedTask {
		t.Errorf("the receipt names %q", r.TaskTitles)
	}
	for _, table := range []string{"rentals", "rental_operations", "rental_reviews"} {
		rows, err := w.DB.Query(`SELECT * FROM ` + table)
		if err != nil {
			t.Fatal(err)
		}
		columns, _ := rows.Columns()
		for rows.Next() {
			values, into := make([]string, len(columns)), make([]any, len(columns))
			for i := range values {
				into[i] = &values[i]
			}
			if err := rows.Scan(into...); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(strings.Join(values, " "), "swordfish") {
				t.Errorf("%s keeps the command: %s", table, values)
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		rows.Close()
	}
}
