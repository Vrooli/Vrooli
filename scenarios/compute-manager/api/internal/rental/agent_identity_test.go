package rental

import (
	"testing"
	"time"

	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestOneAgentCannotChangeOrEndWhatAnotherRented(t *testing.T) {
	as := func(id string) Actor {
		return Actor{Owner: id, Everything: true, Agent: &Agent{ID: id, Name: id}}
	}
	for _, pair := range [][2]string{{"claude-code", "sessions:claude-code"}, {"sessions:claude-code", "claude-code"}} {
		renter, other := as(pair[0]), as(pair[1])
		w := newWorld(t)
		w.Allowance = &allowance{verdict: Verdict{Allowed: true}}
		op, _, err := w.try(renter, rentFor(smallOffer, time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		w.pass(0)
		if got := w.get(op.RentalID).RentedBy; got != renter.Agent.ID {
			t.Fatalf("rented by %q", got)
		}
		for _, change := range []*rentalv1.Change{on(op.RentalID, &rentalv1.EndNow{}), {ComputerId: ComputerID(op.RentalID), Action: &rentalv1.Change_ChangeEnd{ChangeEnd: &rentalv1.ChangeEnd{EndsAt: timestamppb.New(w.clock().Add(2 * time.Hour))}}}} {
			got, _, err := w.try(other, change)
			if err != nil || got.State != rentalv1.OperationState_OPERATION_STATE_WAITING_FOR_ANSWER {
				t.Fatalf("%s acted on what %s rented: %v %v", pair[1], pair[0], got, err)
			}
		}
		w.want(op.RentalID, On)
	}
}
