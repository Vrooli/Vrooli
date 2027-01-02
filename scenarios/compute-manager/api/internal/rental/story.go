package rental

import (
	"context"
	"time"

	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

// Happened is one thing worth telling a person about a rental.
type Happened struct {
	// ID is the same each time the same event is read, so that a reader that
	// asks twice can leave out what it has.
	ID          string
	Kind        string
	RentalID    string
	OperationID string
	Name        string
	Provider    string
	Amount      *sharedv1.Money
	At          time.Time
	// By is person, watcher, this_computer, provider, or an agent's name.
	By     string
	Reason string
}

// told maps an operation to what a person reads. A computer is rented from the
// moment it costs money, even if it ends before it has joined. Everything else
// has happened when its operation is finished. Ending and parking are told from
// the rental itself, because the clock or its tasks can decide them.
var told = map[string]string{
	"rent": "rented", "change_end": "end_changed", "stay": "end_changed", "end_after_tasks": "end_changed",
	"keep": "kept", "bring_back": "brought_back", "move_to_smaller": "moved",
}

var endedBy = map[string]string{ByPerson: "person", ByEndTime: "this_computer", ByTasksDone: "this_computer", ByNoTasks: "this_computer", ByWatcher: "watcher", ByOutside: "provider"}

// Story is what happened to rentals that were last touched since a moment. It
// is read from the record itself, so nothing is lost when this program stops
// halfway. What another app does with its own computers is left out.
func (e *Engine) Story(ctx context.Context, since time.Time) ([]Happened, error) {
	operations, err := e.operations(ctx, e.DB, `WHERE julianday(updated_at)>=julianday(?) AND (state=? OR kind='rent') ORDER BY updated_at,id`, stamp(since), rentalv1.OperationState_OPERATION_STATE_DONE)
	if err != nil {
		return nil, err
	}
	rentals, err := e.rentals(ctx, e.DB, `WHERE id IN (SELECT rental_id FROM rental_operations WHERE julianday(updated_at)>=julianday(?1)) OR julianday(updated_at)>=julianday(?1) ORDER BY updated_at,id`, stamp(since))
	if err != nil {
		return nil, err
	}
	byID := map[string]*Rental{}
	for _, r := range rentals {
		byID[r.ID] = r
	}
	var out []Happened
	for _, o := range operations {
		r, kind := byID[o.RentalID], told[o.Kind]
		if r == nil || kind == "" || r.Purpose == ForService {
			continue
		}
		at := o.UpdatedAt
		if o.Kind == "rent" {
			if at = r.StartedAt; at.IsZero() {
				continue
			}
		}
		by := "person"
		if o.Agent != nil {
			by = o.Agent.Name
		}
		out = append(out, Happened{ID: "operation:" + o.ID, Kind: kind, RentalID: r.ID, OperationID: o.ID, Name: r.Name, Provider: r.Provider, Amount: o.AtMost, At: at, By: by})
	}
	for _, r := range rentals {
		one := Happened{RentalID: r.ID, Name: r.Name, Provider: r.Provider, By: endedBy[r.EndedBy], Reason: r.EndedBy}
		switch {
		case r.Purpose == ForService:
			continue
		case r.State == Ended:
			one.ID, one.Kind, one.At, one.Amount = "ended:"+r.ID, "ended", r.EndedAt, r.Cost
		case r.State == Parked && r.Saved != nil:
			one.ID, one.Kind, one.At = "parked:"+r.ID+":"+r.Saved.Name, "parked", r.UpdatedAt
		default:
			continue
		}
		out = append(out, one)
	}
	return out, nil
}
