package rental

import (
	"testing"
	"time"

	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestStoryTellsWhatHappenedOnce(t *testing.T) { // [REQ:COMPUTEM-P1-008]
	w := newWorld(t)
	from := w.clock()
	short, kept := w.rent(smallOffer, 1), w.rent(smallOffer, 3)
	w.do(on(kept, &rentalv1.Park{}))
	w.pass(2 * time.Hour)
	w.want(short, Ended)
	w.want(kept, Parked)

	read := func(since time.Time) map[string]Happened {
		t.Helper()
		story, err := w.Story(t.Context(), since)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]Happened{}
		for _, h := range story {
			if _, twice := out[h.ID]; twice || h.At.IsZero() || h.Name == "" {
				t.Fatalf("%+v", h)
			}
			out[h.ID] = h
		}
		return out
	}
	story := read(from)
	kinds := map[string]int{}
	for id, h := range story {
		kinds[h.Kind]++
		if again := read(from)[id]; again.At != h.At {
			t.Fatalf("%s was at %v and then at %v", id, h.At, again.At)
		}
	}
	if len(story) != 4 || kinds["rented"] != 2 || kinds["ended"] != 1 || kinds["parked"] != 1 {
		t.Fatalf("%v", kinds)
	}
	if end := story["ended:"+short]; end.By != "this_computer" || end.Amount == nil {
		t.Fatalf("%+v", end)
	}
	if later := read(w.clock().Add(time.Hour)); len(later) != 0 {
		t.Fatalf("nothing happened since, but %v", later)
	}
}

func TestStoryTellsOfAServerThatEndedBeforeItJoined(t *testing.T) {
	w := newWorld(t)
	from := w.clock()
	w.bridge.state = "ONBOARDING_STATE_RUNNING"
	id := w.rent(smallOffer, 2)
	held, _ := w.do(&rentalv1.Change{Action: &rentalv1.Change_Rent{Rent: &rentalv1.Rent{OfferId: smallOffer, Name: "later", Term: &rentalv1.Rent_Duration{Duration: durationpb.New(time.Hour)}, StartAt: timestamppb.New(w.clock().Add(time.Hour))}}})
	w.do(on(id, &rentalv1.EndNow{}))
	w.pass(time.Minute)
	w.want(id, Ended)
	story, err := w.Story(t.Context(), from)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]int{}
	for _, h := range story {
		if h.RentalID == held.RentalID {
			t.Fatalf("told of a rental that has not started: %+v", h)
		}
		kinds[h.Kind]++
	}
	if len(story) != 2 || kinds["rented"] != 1 || kinds["ended"] != 1 {
		t.Fatalf("%v", kinds)
	}
}
