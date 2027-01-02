//go:build rehearsal && linux

package rehearsal

import (
	"testing"
	"time"

	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// rentedNow are the rented computers that are not over. A computer rented only
// for tasks nobody has named goes by its size.
func (t *town) rentedNow() (ids []string) {
	t.Helper()
	for _, c := range t.list() {
		if c.GetRental() != nil && c.GetRental().GetStartedAt().IsValid() {
			ids = append(ids, c.GetId())
		}
	}
	return ids
}

// Seven nights agreed to with one yes rent seven computers, one at a time. No
// program here can be given another date, so the nights are minutes apart, and
// each is ended by hand as its task would.
func TestSevenNightsRentOnceEachAndOneAtATime(real *testing.T) { // [REQ:COMPUTEM-P0-006]
	p := ready(real)
	const nights = 7
	change := rent(small, "Nightly checks", 0)
	change.GetRent().Term = &rentalv1.Rent_ForTasks{ForTasks: &rentalv1.ForTasks{TaskIds: []string{uuid.NewString()}, Expected: durationpb.New(10 * time.Minute), Repeats: true}}
	for night := 1; night < nights; night++ {
		change.GetRent().Rounds = append(change.GetRent().Rounds, timestamppb.New(time.Now().Add(time.Duration(night)*time.Minute)))
	}
	seen := must[*rentalv1.Review](p)(p.review(change))
	if n := len(seen.GetRounds().GetAt()); n != nights-1 {
		p.Fatalf("the yes covers %d later rounds: %v %q", n, seen.GetGate(), seen.GetGateReason())
	}
	must[*rentalv1.Operation](p)(p.apply(seen.GetDigest(), uuid.NewString()))
	rented := map[string]bool{}
	for night := range nights {
		var id string
		p.until("a computer for the next night", 90*time.Second, func() bool {
			all := p.rentedNow()
			if len(all) != 1 || rented[all[0]] {
				return false
			}
			id = all[0]
			return true
		})
		rented[id] = true
		// The next one waits for this one.
		time.Sleep(3 * time.Second)
		if n := len(p.cloud(hetzner).Machines); n != 1 {
			p.Fatalf("night %d: %d servers at once", night+1, n)
		}
		p.do(endNow(id))
		r := p.receipt(id, time.Minute)
		if r.GetCost().GetMicros() <= 0 || r.GetCost().GetMicros() > r.GetAtMost().GetMicros() {
			p.Errorf("night %d cost %v of at most %v", night+1, r.GetCost(), r.GetAtMost())
		}
	}
	time.Sleep(5 * time.Second)
	if n := len(p.cloud(hetzner).Machines); n != 0 || len(rented) != nights {
		p.Errorf("%d nights rented %d computers, and %d are left", nights, len(rented), n)
	}
	p.agree()
}

// Letting a repeating task go on renting next month is a paid action like the
// others.
func TestGoingOnIntoTheNextMonthStopsAtTheLimit(real *testing.T) { // [REQ:COMPUTEM-P0-008]
	p := ready(real)
	p.startMonitor()
	p.studio()
	daily := hour("Check ten browsers", &tasksv1.When{Start: &tasksv1.When_Now{Now: true}})
	daily.Repeat = &tasksv1.Repeat{Rule: tasksv1.RepeatRule_REPEAT_RULE_DAILY, TimeZone: "America/New_York"}
	var rounds *rentalv1.Review
	for _, place := range p.places(daily) {
		if place.GetOffer().GetProviderId() == hetzner && place.GetFits() {
			rounds = must[*rentalv1.Review](p)(p.review(place.GetRentalChange()))
			break
		}
	}
	task := p.plan(&tasksv1.PlanTaskRequest{Spec: daily, RentalDigest: rounds.GetDigest()})
	db := p.database("compute-manager")
	defer db.Close()
	var approval string
	p.until("the yes to be on record", 30*time.Second, func() bool {
		return db.QueryRow(`SELECT o.id FROM rental_operations o JOIN rentals r ON r.id=o.rental_id WHERE o.kind='rent' AND 'rental:'||r.id=?`, task.GetComputerId()).Scan(&approval) == nil
	})
	held := func() (n int) {
		check(p, db.QueryRow(`SELECT COUNT(*) FROM rental_operations WHERE kind='rent' AND json_extract(detail_json,'$.round.approval')=?`, approval).Scan(&n))
		return n
	}
	year, month, _ := time.Now().Date()
	first := time.Date(year, month+1, 1, 12, 0, 0, 0, time.Local)
	on := &rentalv1.ChangeRounds{ApprovalId: approval}
	for day := range 7 {
		on.Add = append(on.Add, timestamppb.New(first.AddDate(0, 0, day)))
	}
	goOn := &rentalv1.Change{Action: &rentalv1.Change_ChangeRounds{ChangeRounds: on}}
	// Inside the limit it can be agreed to, so what refuses it below is the limit.
	if inside := must[*rentalv1.Review](p)(p.review(goOn)); inside.GetGate() != rentalv1.Gate_GATE_UNSPECIFIED || len(inside.GetRounds().GetAt()) < 7 {
		p.Fatalf("going on says %v %q for %v", inside.GetGate(), inside.GetGateReason(), inside.GetRounds())
	}
	// Tonight's computer is made first, so that nothing else writes meanwhile.
	p.until("tonight's computer", time.Minute, func() bool {
		return p.computer(task.GetComputerId()).GetRental().GetStartedAt().IsValid()
	})
	time.Sleep(3 * time.Second)
	before, writes := held(), len(p.cloud(hetzner).Writes)
	p.setLimit("EUR", 0.001)
	p.refused("going on into the next month", goOn, rentalv1.Gate_GATE_OVER_LIMIT)
	if now := held(); now != before || len(p.cloud(hetzner).Writes) != writes {
		p.Errorf("a refused yes left %d rounds where %d were", now, before)
	}
	p.setLimit("EUR", 50)
	stop := uuid.NewString()
	p.until("the repeating to stop", 30*time.Second, func() bool {
		_, err := p.tasks.UpdateTask(p.Context(), connect.NewRequest(&tasksv1.UpdateTaskRequest{Id: task.GetId(), IdempotencyKey: stop, Action: &tasksv1.UpdateTaskRequest_StopRepeating{StopRepeating: true}}))
		return err == nil
	})
	// Its task may be done already, and then its computer ends by itself.
	// Otherwise a person ends it, and looks again when something changed.
	p.until("the end to be taken", 30*time.Second, func() bool {
		seen, err := p.review(endNow(task.GetComputerId()))
		if err == nil {
			_, err = p.apply(seen.GetDigest(), uuid.NewString())
		}
		return err == nil || len(p.cloud(hetzner).Machines) == 0
	})
	p.receipt(task.GetComputerId(), time.Minute)
	p.agree()
}

// Letting go of a provider says which repeating task would get no more
// computers there, and connecting it again brings them back.
func TestLettingGoOfAProviderStopsRoundsUntilItIsBack(real *testing.T) { // [REQ:COMPUTEM-P1-004]
	p := ready(real)
	change := rent(small, "Night render", 0)
	change.GetRent().Term = &rentalv1.Rent_ForTasks{ForTasks: &rentalv1.ForTasks{TaskIds: []string{uuid.NewString()}, Expected: durationpb.New(10 * time.Minute), Repeats: true}}
	missed, due := time.Now().Add(90*time.Second), time.Now().Add(4*time.Minute)
	change.GetRent().Rounds = []*timestamppb.Timestamp{timestamppb.New(missed), timestamppb.New(due)}
	seen := must[*rentalv1.Review](p)(p.review(change))
	must[*rentalv1.Operation](p)(p.apply(seen.GetDigest(), uuid.NewString()))
	var id string
	p.until("the first computer", 90*time.Second, func() bool {
		all := p.rentedNow()
		if len(all) == 1 {
			id = all[0]
		}
		return id != ""
	})
	name := p.computer(id).GetName()
	p.do(endNow(id))
	p.receipt(id, time.Minute)

	leaving := must[*connect.Response[accountsv1.ReviewDisconnectResponse]](p)(p.accounts.ReviewDisconnect(p.Context(), connect.NewRequest(&accountsv1.ReviewDisconnectRequest{ProviderId: hetzner}))).Msg
	if said := says(&rentalv1.Review{Consequences: leaving.GetConsequences()}, "rounds_stop"); said == nil || said.GetSubject() != name {
		p.Errorf("letting go does not say that %q gets no more computers: %v", name, leaving.GetConsequences())
	}
	_, err := p.accounts.Disconnect(p.Context(), connect.NewRequest(&accountsv1.DisconnectRequest{ProviderId: hetzner}))
	check(p, err)
	time.Sleep(time.Until(missed.Add(30 * time.Second)))
	if n := len(p.cloud(hetzner).Machines); n != 0 {
		p.Fatalf("%d server(s) rented at a provider that was let go of", n)
	}
	p.allow(hetzner, accountsv1.Permission_PERMISSION_RENT)
	p.until("the next computer, once the provider is connected again", time.Until(due)+2*time.Minute, func() bool {
		return len(p.rentedNow()) == 1
	})
}
