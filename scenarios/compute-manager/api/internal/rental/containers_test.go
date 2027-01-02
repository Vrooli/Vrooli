package rental

import (
	"testing"
	"time"

	"compute-manager/internal/provider"

	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
)

type containers struct{ *provider.Fake }

func (containers) RentsContainers() {}
func (containers) CannotJoin()      {}

// Bridge installs a service on what it joins, and a rented container runs none.
// So a rental there is refused before anything is bought, and its offers say so.
func TestNoContainerIsRentedToBeJoined(t *testing.T) { // [REQ:COMPUTEM-P0-002]
	w := newWorld(t)
	w.Providers = provider.NewRegistry(containers{w.fake})
	_, review, err := w.try(person, rentFor(smallOffer, 6*time.Hour))
	if err == nil || review.GetGate() != rentalv1.Gate_GATE_CANNOT || review.GetGateCode() != whyUnjoinable.Code {
		t.Fatalf("review says %v %q, %v", review.GetGate(), review.GetGateReason(), err)
	}
	listed, err := w.ListOffers(t.Context(), OfferQuery{Duration: time.Hour})
	if err != nil || len(listed.Offers) == 0 {
		t.Fatalf("offers %v, %v", listed, err)
	}
	for _, offer := range listed.Offers {
		if offer.GetGate() != rentalv1.Gate_GATE_CANNOT {
			t.Errorf("%s is offered with %v against it", offer.GetId(), offer.GetGate())
		}
	}
}
