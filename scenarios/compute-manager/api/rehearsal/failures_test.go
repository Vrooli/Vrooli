//go:build rehearsal && linux

package rehearsal

import (
	"sync"
	"testing"
	"time"

	"compute-manager/internal/pretend"

	"connectrpc.com/connect"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"

	"github.com/google/uuid"
)

const hetzner = "hetzner"

// The end comes while Compute Manager is not running, and nothing keeps watch.
func TestKilledWhileARentalRuns(real *testing.T) {
	p := ready(real)
	id := p.rented(small, "Graphics box", time.Hour)
	p.do(until(id, time.Now().Add(3*time.Second)))
	p.manager.kill()
	time.Sleep(4 * time.Second)
	if n := len(p.cloud(hetzner).Machines); n != 1 {
		p.Fatalf("%d servers with nothing to end them", n)
	}
	p.startManager()
	if r := p.receipt(id, 30*time.Second); r.GetEndedBy() != "end_time" {
		p.Errorf("ended by %q", r.GetEndedBy())
	}
	p.agree()
}

func TestTheWatcherEndsItOnTime(real *testing.T) { // [REQ:COMPUTEM-P0-004]
	p := ready(real)
	p.watched()
	id := p.rented(small, "Graphics box", time.Hour)
	end := time.Now().Add(12 * time.Second)
	p.do(until(id, end))
	time.Sleep(time.Second)
	p.listed()
	p.restartWatcher()
	p.manager.kill()
	p.until("the watcher to end it", 60*time.Second, func() bool { return len(p.cloud(hetzner).Machines) == 0 })
	if time.Now().Before(end) {
		p.Errorf("it ended before its time")
	}
	p.startManager()
	if r := p.receipt(id, 60*time.Second); r.GetEndedBy() != "watcher" {
		p.Errorf("ended by %q: %v", r.GetEndedBy(), r.GetGone())
	}
	p.agree()
}

func TestLostCreateReply(real *testing.T) { // [REQ:COMPUTEM-P0-002]
	p := ready(real)
	p.tell(pretend.Control{Provider: hetzner, Fault: &pretend.Fault{Method: "POST", Path: "/servers", Times: 1, LoseReply: true}})
	id := p.rented(small, "Graphics box", time.Hour)
	time.Sleep(3 * time.Second)
	if n := len(p.cloud(hetzner).Charges); n != 2 {
		p.Errorf("%d things were made, not one server and its address", n)
	}
	p.do(endNow(id))
	p.receipt(id, 30*time.Second)
	p.agree()
}

func TestSoldOut(real *testing.T) {
	p := ready(real)
	seen := must[*rentalv1.Review](p)(p.review(rent(small, "Graphics box", time.Hour)))
	p.tell(pretend.Control{Provider: hetzner, SoldOut: map[string]bool{"cx23@fsn1": true}})
	done, err := p.apply(seen.GetDigest(), uuid.NewString())
	if err != nil {
		p.Fatal(err)
	}
	p.until("a plain no, with the next best", 30*time.Second, func() bool {
		done = p.operation(done.GetId())
		return done.GetState() == rentalv1.OperationState_OPERATION_STATE_REFUSED
	})
	if done.GetNextBest().GetId() == "" || done.GetNextBest().GetId() == small {
		p.Errorf("the next best is %v", done.GetNextBest())
	}
	if n := len(p.cloud(hetzner).Charges); n != 0 {
		p.Errorf("%d things were made", n)
	}
	p.agree()
}

// The price list a person looked at may be minutes old when they press.
func TestPriceGoesUpBeforeThePress(real *testing.T) { // [REQ:COMPUTEM-P0-009]
	p := ready(real)
	seen := must[*rentalv1.Review](p)(p.review(rent(small, "Graphics box", time.Hour)))
	p.tell(pretend.Control{Provider: hetzner, Price: &pretend.Price{Size: "cx23", Hourly: "0.9000000000", Monthly: "400.0000000000"}})
	if done, err := p.apply(seen.GetDigest(), uuid.NewString()); err == nil {
		time.Sleep(3 * time.Second)
		if n := len(p.cloud(hetzner).Machines); n != 0 {
			p.Errorf("a server was rented at 100 times the price that was agreed to")
			p.do(endNow(done.GetComputerId()))
			p.receipt(done.GetComputerId(), 30*time.Second)
		}
	}
	p.agree()
}

func TestTheLimitDropsBeforeThePress(real *testing.T) {
	p := ready(real)
	seen := must[*rentalv1.Review](p)(p.review(rent(small, "Graphics box", time.Hour)))
	p.setLimit("EUR", 0.001)
	if _, err := p.apply(seen.GetDigest(), uuid.NewString()); err == nil {
		p.Errorf("it went past the limit")
	}
	time.Sleep(2 * time.Second)
	if n := len(p.cloud(hetzner).Charges); n != 0 {
		p.Errorf("%d things were made", n)
	}
	p.agree()
}

func TestProviderDown(real *testing.T) { // [REQ:COMPUTEM-P0-007]
	p := ready(real)
	id := p.rented(small, "Graphics box", time.Hour)
	p.tell(pretend.Control{Provider: hetzner, Fault: &pretend.Fault{Status: 503}})
	time.Sleep(4 * time.Second)
	if c := p.computer(id); c == nil {
		p.Errorf("a rental went from the list because its provider does not answer")
	}
	p.do(endNow(id))
	p.until("it to say that it still charges", 30*time.Second, func() bool {
		return p.computer(id).GetState() == computersv1.ComputerState_COMPUTER_STATE_STILL_CHARGING
	})
	stuck := p.computer(id).GetStillCharging()
	if stuck.GetReason() == "" || !stuck.GetNextTryAt().IsValid() {
		p.Errorf("it does not say why, or when it tries again: %v", stuck)
	}
	p.tell(pretend.Control{Provider: hetzner, ClearFaults: true})
	// "Try now" is the same press again.
	p.do(endNow(id))
	p.receipt(id, 30*time.Second)
	p.agree()
}

func TestAnEndThatFailsAndThenWorks(real *testing.T) { // [REQ:COMPUTEM-P0-007]
	p := ready(real)
	id := p.rented(small, "Graphics box", time.Hour)
	p.tell(pretend.Control{Provider: hetzner, Fault: &pretend.Fault{Method: "DELETE", Path: "/servers", Times: 2, Status: 500}})
	p.do(endNow(id))
	// Nobody presses anything again.
	if r := p.receipt(id, 4*time.Minute); r.GetEndedBy() != "person" {
		p.Errorf("ended by %q", r.GetEndedBy())
	}
	p.agree()
}

func TestTwoTabsPressTheSameButton(real *testing.T) { // [REQ:COMPUTEM-P0-002]
	p := ready(real)
	want := rent(small, "Graphics box", time.Hour)
	digests := []string{must[*rentalv1.Review](p)(p.review(want)).GetDigest(), must[*rentalv1.Review](p)(p.review(want)).GetDigest()}
	press := func(presses ...[2]string) (made map[string]bool) {
		var group sync.WaitGroup
		var mu sync.Mutex
		made = map[string]bool{}
		for _, one := range presses {
			group.Go(func() {
				done, err := p.apply(one[0], one[1])
				mu.Lock()
				defer mu.Unlock()
				if err == nil {
					made[done.GetComputerId()] = true
				} else {
					p.Logf("a press is refused: %v", err)
					if code := connect.CodeOf(err); code == connect.CodeUnknown || code == connect.CodeInternal {
						p.Errorf("a second press breaks")
					}
				}
			})
		}
		group.Wait()
		return made
	}
	// One tab that sends twice, and another tab with its own key.
	tab := uuid.NewString()
	made := press([2]string{digests[0], tab}, [2]string{digests[0], tab}, [2]string{digests[0], uuid.NewString()})
	if len(made) != 1 {
		p.Errorf("one agreed price made %d rentals", len(made))
	}
	time.Sleep(3 * time.Second)
	if n := len(p.cloud(hetzner).Machines); n != len(made) {
		p.Errorf("%d servers for %d rentals", n, len(made))
	}
	for id := range made {
		p.until("it to be known as started", 20*time.Second, func() bool { return p.computer(id).GetRental().GetStartedAt().IsValid() })
		end := must[*rentalv1.Review](p)(p.review(endNow(id))).GetDigest()
		press([2]string{end, uuid.NewString()}, [2]string{end, uuid.NewString()})
		p.receipt(id, 30*time.Second)
	}
	p.agree()
}
