//go:build rehearsal && linux

package rehearsal

import (
	"testing"
	"time"

	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"

	"github.com/google/uuid"
)

const small = "hetzner/fsn1/cx23"

func TestEndingARental(real *testing.T) { // [REQ:COMPUTEM-P0-006] [REQ:COMPUTEM-P1-007]
	eachWay(real, func(p person) {
		id := p.rented(small, "Graphics box", 2*time.Hour)

		p.do(endNow(id))
		r := p.receipt(id, 30*time.Second)
		if r.GetEndedBy() != "person" || r.GetComputerName() != "Graphics box" || len(r.GetGone()) != 2 {
			p.Errorf("the receipt says %v", r)
		}
		for _, g := range r.GetGone() {
			if g.GetConfirmedBy() != "this_computer" || !g.GetConfirmedGoneAt().IsValid() {
				p.Errorf("no proof that it's gone: %v", g)
			}
		}
		p.agree()
	})
}

func TestRentalTime(real *testing.T) { // [REQ:COMPUTEM-P0-010]
	eachWay(real, func(p person) {
		id := p.rented(small, "Graphics box", 90*time.Minute)
		first := p.computer(id).GetRental()
		later := first.GetEndsAt().AsTime().Add(time.Hour)
		seen := must[*rentalv1.Review](p)(p.review(until(id, later)))
		if seen.GetAtMost().GetMicros() <= 0 {
			p.Errorf("an hour more has no price: %v", seen)
		}
		if now := p.computer(id).GetRental(); !now.GetEndsAt().AsTime().Equal(first.GetEndsAt().AsTime()) {
			p.Errorf("looking at a later end changed it to %v", now.GetEndsAt().AsTime())
		}
		p.do(until(id, later))
		if now := p.computer(id).GetRental().GetEndsAt().AsTime(); now.Before(first.GetEndsAt().AsTime().Add(50 * time.Minute)) {
			p.Errorf("it still ends %v", now)
		}
		sooner := must[*rentalv1.Review](p)(p.review(until(id, first.GetEndsAt().AsTime())))
		if sooner.GetAtMost().GetMicros() >= 0 {
			p.Errorf("an hour less saves nothing: %v", sooner)
		}
		// Its time comes.
		p.do(until(id, time.Now().Add(4*time.Second)))
		if r := p.receipt(id, 40*time.Second); r.GetEndedBy() != "end_time" {
			p.Errorf("ended by %q", r.GetEndedBy())
		}
		p.agree()
	})
}

func TestLimitsHold(real *testing.T) { // [REQ:COMPUTEM-P0-008]
	eachWay(real, func(p person) {
		id := p.rented(small, "Graphics box", time.Hour)
		p.setLimit("EUR", 0.03)
		refused := func(what string, c *rentalv1.Change) {
			p.Helper()
			seen := must[*rentalv1.Review](p)(p.review(c))
			if seen.GetGate() != rentalv1.Gate_GATE_OVER_LIMIT || seen.GetLimit().GetOverBy().GetMicros() <= 0 || seen.GetGateReason() == "" {
				p.Errorf("%s past the limit: %v %q", what, seen.GetGate(), seen.GetGateReason())
			}
			if _, err := p.apply(seen.GetDigest(), uuid.NewString()); err == nil {
				p.Errorf("%s went past the limit", what)
			}
		}
		refused("renting another", rent("hetzner/fsn1/ccx23", "Second", 5*time.Hour))
		refused("keeping it longer", until(id, time.Now().Add(9*time.Hour)))
		refused("keeping it on", &rentalv1.Change{ComputerId: id, Action: &rentalv1.Change_Keep{Keep: &rentalv1.Keep{}}})
		if n := len(p.cloud("hetzner").Machines); n != 1 {
			p.Errorf("%d servers exist", n)
		}
		// Ending is never stopped by the limit.
		p.do(endNow(id))
		p.receipt(id, 30*time.Second)
		p.agree()
		if c := p.computer(id); c.GetState() != computersv1.ComputerState_COMPUTER_STATE_UNSPECIFIED {
			p.Errorf("still there: %v", c)
		}
	})
}
