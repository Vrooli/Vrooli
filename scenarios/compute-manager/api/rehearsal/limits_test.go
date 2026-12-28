//go:build rehearsal && linux

package rehearsal

import (
	"database/sql"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"compute-manager/internal/pretend"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	activityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/activity"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// spentUp leaves a tenth of a cent in the month. What it returns checks that
// nothing after it reached the provider or was promised.
func (p person) spentUp() (untouched func(what string)) {
	p.Helper()
	due := p.due().GetDue().GetMicros()
	p.setLimit("EUR", float64(due)/1e6+0.001)
	was := p.cloud(hetzner)
	return func(what string) {
		p.Helper()
		now := p.cloud(hetzner)
		if len(now.Writes) != len(was.Writes) || len(now.Machines) != len(was.Machines) || len(now.Images) != len(was.Images) {
			p.Errorf("%s was refused, and the provider was asked for %v", what, now.Writes[min(len(was.Writes), len(now.Writes)):])
		}
		if after := p.due().GetDue().GetMicros(); after > due {
			p.Errorf("%s was refused, and %d is promised, not %d", what, after, due)
		}
	}
}

// busy is a joined rental for an hour, with a task running on it.
func (p person) busy(expected time.Duration) (id string, task *tasksv1.Task) {
	p.Helper()
	p.startMonitor()
	p.otherApps()
	p.studio()
	p.install.works.Store(true)
	id = p.rented(small, "Test runner", time.Hour)
	p.joined(id)
	spec := command("Website tests", little(), "/bin/sleep", "900")
	spec.Need.Expected = durationpb.New(expected)
	p.until("the rental to be offered", 30*time.Second, func() bool { return p.placeOn(id, spec).GetFits() })
	task = p.plan(&tasksv1.PlanTaskRequest{Spec: spec, ComputerId: id})
	p.becomes(task.GetId(), tasksv1.TaskState_TASK_STATE_RUNNING, 90*time.Second)
	return id, task
}

// placeOn is how one computer is offered for a task.
func (t *town) placeOn(id string, spec *tasksv1.TaskSpec) *tasksv1.Placement {
	t.Helper()
	all := t.places(spec)
	if at := slices.IndexFunc(all, func(one *tasksv1.Placement) bool { return one.GetId() == id }); at >= 0 {
		return all[at]
	}
	return nil
}

func (p person) ends(id string) time.Time {
	p.Helper()
	return p.computer(id).GetRental().GetEndsAt().AsTime()
}

// Its task needs nearly the whole hour, so ending after it can take longer than
// it is rented for. That time costs money too.
func TestEndingAfterTasksStopsAtTheLimit(real *testing.T) { // [REQ:COMPUTEM-P0-008]
	p := ready(real)
	id, _ := p.busy(55 * time.Minute)
	ends := p.ends(id)
	untouched := p.spentUp()
	for what, then := range map[string]*rentalv1.EndAfterTasks{"ending when its tasks are done": {}, "parking when its tasks are done": {Park: true}} {
		c := &rentalv1.Change{ComputerId: id, Action: &rentalv1.Change_EndAfterTasks{EndAfterTasks: then}}
		p.until("its tasks to be readable", 30*time.Second, func() bool {
			return must[*rentalv1.Review](p)(p.review(c)).GetGate() != rentalv1.Gate_GATE_CANNOT
		})
		p.refused(what, c, rentalv1.Gate_GATE_OVER_LIMIT)
		untouched(what)
	}
	if now := p.ends(id); !now.Equal(ends) {
		p.Errorf("it ended at %v and now at %v", ends, now)
	}
	p.do(endNow(id))
	p.receipt(id, time.Minute)
	p.agree()
}

// A task that needs longer than the rental has left makes it longer.
func TestALongerTaskStopsAtTheLimit(real *testing.T) { // [REQ:COMPUTEM-P0-008]
	p := ready(real)
	id, _ := p.busy(time.Minute)
	ends := p.ends(id)
	long := command("Train the voice model", little(), "/bin/true")
	long.Need.Expected = durationpb.New(3 * time.Hour)
	var change *rentalv1.Change
	p.until("the rental to be offered for longer", 30*time.Second, func() bool {
		change = p.placeOn(id, long).GetRentalChange()
		return change != nil
	})
	if change.GetComputerId() != id {
		p.Fatalf("it should make the rental longer, and it would %v", change)
	}
	untouched := p.spentUp()
	seen := must[*rentalv1.Review](p)(p.review(change))
	if seen.GetGate() != rentalv1.Gate_GATE_OVER_LIMIT || seen.GetGateReason() == "" {
		p.Errorf("a longer task says %v %q", seen.GetGate(), seen.GetGateReason())
	}
	made, err := p.tasks.PlanTask(p.Context(), connect.NewRequest(&tasksv1.PlanTaskRequest{IdempotencyKey: uuid.NewString(), Spec: long, ComputerId: id, RentalDigest: seen.GetDigest()}))
	if err == nil {
		p.Errorf("it was planned past the limit: %v", made.Msg.GetTask())
	}
	if all := p.planned(); slices.ContainsFunc(all, func(t *tasksv1.Task) bool { return t.GetSpec().GetTitle() == long.GetTitle() }) {
		p.Errorf("a refused plan left %v", all)
	}
	untouched("a longer task")
	if now := p.ends(id); !now.Equal(ends) {
		p.Errorf("it ended at %v and now at %v", ends, now)
	}
	p.do(endNow(id))
	p.receipt(id, time.Minute)
	p.agree()
}

// A computer rented for one task goes with it. When the task is slow, its own
// button keeps both for longer.
func TestKeepingForASlowTaskStopsAtTheLimit(real *testing.T) { // [REQ:COMPUTEM-P0-008]
	p := ready(real)
	p.startMonitor()
	p.studio()
	p.install.works.Store(true)
	slow := command("Website tests", little(), "/bin/sleep", "900")
	task, _ := p.rentFor(slow)
	p.becomes(task.GetId(), tasksv1.TaskState_TASK_STATE_RUNNING, 90*time.Second)
	id := task.GetComputerId()
	ends := p.ends(id)
	longer := durationpb.New(2 * time.Hour)
	find := &tasksv1.FindRentalChangeRequest{TaskId: task.GetId(), Wish: &tasksv1.FindRentalChangeRequest_KeepGoing{KeepGoing: longer}}
	change := must[*connect.Response[tasksv1.FindRentalChangeResponse]](p)(p.tasks.FindRentalChange(p.Context(), connect.NewRequest(find))).Msg.GetRentalChange()
	if change.GetComputerId() != id {
		p.Fatalf("two hours more should keep its computer longer, and it would %v", change)
	}
	untouched := p.spentUp()
	seen := must[*rentalv1.Review](p)(p.review(change))
	if seen.GetGate() != rentalv1.Gate_GATE_OVER_LIMIT || seen.GetGateReason() == "" {
		p.Errorf("keeping it for a slow task says %v %q", seen.GetGate(), seen.GetGateReason())
	}
	before := p.task(task.GetId())
	press := &tasksv1.UpdateTaskRequest{Id: task.GetId(), IdempotencyKey: uuid.NewString(), RentalDigest: seen.GetDigest(), Action: &tasksv1.UpdateTaskRequest_KeepGoing{KeepGoing: longer}}
	if _, err := p.tasks.UpdateTask(p.Context(), connect.NewRequest(press)); err == nil {
		p.Error("the button worked past the limit")
	}
	untouched("keeping it for a slow task")
	after := p.task(task.GetId())
	if after.GetState() != tasksv1.TaskState_TASK_STATE_RUNNING || !after.GetEndsAt().AsTime().Equal(before.GetEndsAt().AsTime()) {
		p.Errorf("a refused press changed the task from %v to %v", before, after)
	}
	if now := p.ends(id); !now.Equal(ends) {
		p.Errorf("its computer ended at %v and now at %v", ends, now)
	}
	p.do(endNow(id))
	p.receipt(id, time.Minute)
	p.agree()
}

// Bringing back an ended rental rents a new computer. Refused, it can still be
// brought back later.
func TestBringingBackAnEndedOneStopsAtTheLimit(real *testing.T) { // [REQ:COMPUTEM-P0-008]
	p := ready(real)
	p.startMonitor()
	p.startKeeper()
	p.install.works.Store(true)
	id := p.rented(small, "Graphics box", 2*time.Hour)
	awkward(p, p.files(p.joined(id)))
	p.do(&rentalv1.Change{ComputerId: id, Action: &rentalv1.Change_EndNow{EndNow: &rentalv1.EndNow{CopyFiles: true}}})
	if r := p.receipt(id, 3*time.Minute); !r.GetCanBringBack() {
		p.Fatalf("it cannot be brought back: %v", r)
	}
	untouched := p.spentUp()
	p.refused("bringing back an ended one", &rentalv1.Change{ComputerId: id, Action: &rentalv1.Change_BringBack{BringBack: &rentalv1.BringBack{Duration: durationpb.New(5 * time.Hour)}}}, rentalv1.Gate_GATE_OVER_LIMIT)
	untouched("bringing back an ended one")
	if r := p.receipt(id, time.Minute); !r.GetCanBringBack() {
		p.Errorf("a refused press used it up: %v", r)
	}
	p.agree()
}

// Both are paid for while the files move, so it can cost more before it saves.
func TestMovingToASmallerOneStopsAtTheLimit(real *testing.T) { // [REQ:COMPUTEM-P0-008]
	p := ready(real)
	p.startMonitor()
	p.otherApps()
	p.studio()
	p.install.works.Store(true)
	big := p.rented("hetzner/fsn1/ccx23", "Large", 5*time.Hour)
	p.joined(big)
	move := &rentalv1.Change{ComputerId: big, Action: &rentalv1.Change_MoveToSmaller{MoveToSmaller: &rentalv1.MoveToSmaller{OfferId: small, StartAt: timestamppb.Now()}}}
	p.until("the move to be possible", 30*time.Second, func() bool {
		return must[*rentalv1.Review](p)(p.review(move)).GetGate() == rentalv1.Gate_GATE_UNSPECIFIED
	})
	ends := p.ends(big)
	untouched := p.spentUp()
	p.refused("moving to a smaller one", move, rentalv1.Gate_GATE_OVER_LIMIT)
	untouched("moving to a smaller one")
	if now := p.ends(big); !now.Equal(ends) || p.computer(big).GetState() != computersv1.ComputerState_COMPUTER_STATE_ON {
		p.Errorf("a refused move changed it: %v", p.computer(big))
	}
	p.do(endNow(big))
	p.receipt(big, time.Minute)
	p.agree()
}

// began makes a rental, and everything the provider has, as old as if it had
// begun then. No program here can be given another date.
func (p person) began(id string, then time.Time) {
	p.Helper()
	by := p.computer(id).GetRental().GetStartedAt().AsTime().Sub(then).Truncate(time.Second)
	p.manager.kill()
	db := p.database("compute-manager")
	defer db.Close()
	for _, column := range []string{"rentals.starts_at", "rentals.started_at", "rentals.created_at", "rental_resources.created_at", "rental_operations.created_at", "spending_commitments.from_at"} {
		table, name, _ := strings.Cut(column, ".")
		rows := must[*sql.Rows](p)(db.Query("SELECT rowid," + name + " FROM " + table + " WHERE " + name + "<>''"))
		older := map[int64]string{}
		for rows.Next() {
			var row int64
			var at string
			check(p, rows.Scan(&row, &at))
			older[row] = must[time.Time](p)(time.Parse(time.RFC3339Nano, at)).Add(-by).Format(time.RFC3339Nano)
		}
		check(p, rows.Err())
		if len(older) == 0 {
			p.Fatalf("there is nothing in %s", column)
		}
		for row, at := range older {
			_, err := db.Exec("UPDATE "+table+" SET "+name+"=? WHERE rowid=?", at, row)
			check(p, err)
		}
	}
	p.tell(pretend.Control{Provider: hetzner, Age: int64(by / time.Second)})
	p.startManager()
}

// A new month counts from its first day, and nobody pressed anything. What is
// on stays on, also over the limit, and nothing new is rented.
func TestAComputerThatStaysOnIntoTheNextMonth(real *testing.T) { // [REQ:COMPUTEM-P0-008]
	p := person{town: buildTown(real, true)}
	p.hands = byAPI{p.town}
	p.connect(hetzner)
	p.setLimit("EUR", 50)
	told := p.startHub()
	p.startMonitor()
	p.otherApps()
	p.startKeeper()
	review := must[*rentalv1.Review](p)(p.review(keep(small, "Shop")))
	shop := must[*rentalv1.Operation](p)(p.apply(review.GetDigest(), uuid.NewString())).GetComputerId()
	p.until("the shop's server to exist", 20*time.Second, func() bool { return p.computer(shop).GetState() == computersv1.ComputerState_COMPUTER_STATE_ON })
	// Enough for what is left of the month it was rented in.
	p.setLimit("EUR", float64(p.due().GetDue().GetMicros())/1e6+0.001)
	writes := len(p.cloud(hetzner).Writes)

	const days = 3
	now := time.Now().In(must[*time.Location](p)(time.LoadLocation("America/New_York")))
	p.began(shop, time.Date(now.Year(), now.Month(), 1-days, 0, 0, 0, 0, now.Location()))
	if due, whole := p.due().GetDue().GetMicros(), review.GetMonthly().GetMicros(); due != whole {
		p.Errorf("a month was said to cost %d, and the new one counts %d", whole, due)
	}
	p.refused("a second one in a month that is full", rent(small, "Another", time.Hour), rentalv1.Gate_GATE_OVER_LIMIT)
	// The engine looks at every rental each second.
	time.Sleep(5 * time.Second)
	if c := p.computer(shop); c.GetState() != computersv1.ComputerState_COMPUTER_STATE_ON {
		p.Errorf("over the limit it did not stay on: %v", c)
	}
	if all := p.cloud(hetzner).Writes; len(all) != writes {
		p.Errorf("nobody pressed anything, and the provider was asked for %v", all[writes:])
	}

	// While something can't be read, the app forgets nothing it has told.
	var unread string
	defer func() {
		if p.Failed() {
			p.Logf("last not readable: %s", unread)
		}
	}()
	p.until("everything to be readable", 60*time.Second, func() bool {
		seen := must[*connect.Response[activityv1.ListActivityResponse]](p)(p.activity.ListActivity(p.Context(), connect.NewRequest(&activityv1.ListActivityRequest{})))
		unread = fmt.Sprint(seen.Msg.GetProblems())
		return len(seen.Msg.GetProblems()) == 0
	})
	const over = "This month is over your limit"
	due := p.due()
	p.until("the notice", 90*time.Second, func() bool { return len(told.about(over)) > 0 })
	time.Sleep(65 * time.Second) // Compute Manager looks once a minute.
	says := fmt.Sprintf("the month comes to %.2f EUR. Still there: Shop, until you end it.", float64(due.GetDue().GetMicros())/1e6)
	if all := told.about(over); len(all) != 1 || !strings.Contains(all[0], says) {
		p.Errorf("the person should be told once that %q, and was told %q", says, all)
	}
	// Room for a while, and then the same limit again.
	p.setLimit("EUR", 50)
	time.Sleep(65 * time.Second)
	p.setLimit("EUR", (float64(due.GetMonthly().GetMicros())+0.5)/1e6)
	time.Sleep(65 * time.Second)
	if !p.noticesWork() {
		p.Error("the app says that its notices do not work")
	}
	if all := told.about(over); len(all) != 1 {
		p.Errorf("the same limit within the hour, and the person was told %q", all)
	}

	p.do(endNow(shop))
	receipt := p.receipt(shop, time.Minute)
	charged := 0.0
	for _, c := range p.cloud(hetzner).Charges {
		if charged += c.Amount; c.GoneAt.IsZero() {
			p.Errorf("Hetzner still has %s %s", c.Kind, c.ID)
		}
	}
	so := float64(p.month().GetSoFar().GetMicros()) / 1e6
	// A provider's month begins at midnight UTC, some hours from ours. Each of
	// them costs less than a cent here.
	const hours = 0.06
	if cost := float64(receipt.GetCost().GetMicros()) / 1e6; math.Abs(cost-charged) > hours {
		p.Errorf("the receipt says %.4f, and Hetzner charged %.4f", cost, charged)
	}
	before := days * 24 * (0.0080 + 0.0008) // The server, and its address.
	if math.Abs(so-(charged-before)) > hours {
		p.Errorf("this month says %.4f, and Hetzner charged %.4f since it began", so, charged-before)
	}
}
