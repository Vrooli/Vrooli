package computers

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers"
	"google.golang.org/protobuf/types/known/timestamppb"
)

//go:embed apps.json
var appsFile []byte

// RentingApp is the app that rents computers.
func RentingApp() string {
	var apps struct {
		Rents string `json:"rents"`
	}
	if err := json.Unmarshal(appsFile, &apps); err != nil {
		panic(err)
	}
	return apps.Rents
}

// Money is an amount in millionths of a currency's unit.
type Money struct {
	Currency string `json:"currency"`
	Micros   int64  `json:"micros"`
}

var signs = map[string]string{"USD": "$", "EUR": "€", "GBP": "£"}

// String writes "$1.80". A cent that is not whole is shown: small machines cost
// less than a cent an hour. Without a currency the amount is not known.
func (m Money) String() string {
	if m.Currency == "" {
		return ""
	}
	minus, micros := "", m.Micros
	if micros < 0 {
		minus, micros = "-", -micros
	}
	amount := fmt.Sprintf("%d.%06d", micros/1_000_000, micros%1_000_000)
	for strings.HasSuffix(amount, "0") && len(amount)-strings.Index(amount, ".") > 3 {
		amount = amount[:len(amount)-1]
	}
	if sign, ok := signs[strings.ToUpper(m.Currency)]; ok {
		return minus + sign + amount
	}
	return minus + amount + " " + strings.ToUpper(m.Currency)
}

// Rented is a computer that costs money while it exists.
type Rented struct {
	// ID is what the app that rents it calls it, and NodeID what Vrooli Bridge
	// does. NodeID is empty until it joins.
	ID, NodeID, RentalID   string
	Name, System, Provider string
	PerHour, SoFar         Money
	SwitchesOff            time.Time
	CostsWhenOff, On       bool
}

func (r Rented) target() string {
	if r.NodeID != "" {
		return r.NodeID
	}
	return r.ID
}

func (r Rented) wire() *computersv1.Rental {
	rental := &computersv1.Rental{Provider: r.Provider, RentalId: r.RentalID, CostPerHour: r.PerHour.String(), CostSoFar: r.SoFar.String(), StillCostsWhenOff: r.CostsWhenOff}
	if !r.SwitchesOff.IsZero() {
		rental.SwitchesOffAt = timestamppb.New(r.SwitchesOff)
	}
	return rental
}

// Receipt is what is known about a rental that was given back.
type Receipt struct {
	// Gone is true only after the provider confirmed that everything is deleted.
	Gone   bool
	GoneAt time.Time
	Cost   Money
	Files  string
	// Trouble says why it is not gone yet.
	Trouble string
}

// Rentals asks the app that rents computers.
type Rentals interface {
	// InUse is false where nothing is ever rented. Then nobody is told that costs
	// are not known.
	InUse(ctx context.Context) bool
	List(ctx context.Context) ([]Rented, error)
	// End asks for the deletion. The same key asks once.
	End(ctx context.Context, id, key string) error
	Receipt(ctx context.Context, rentalID string) (Receipt, error)
}

func (s *Service) costs(ctx context.Context) ([]Rented, string) {
	rented, err := s.Rentals.List(ctx)
	if err == nil {
		return rented, ""
	}
	if !s.Rentals.InUse(ctx) {
		return nil, ""
	}
	slog.Warn("costs are not known", "error", err)
	return nil, "We cannot see now which computers cost money."
}

// given is a rented computer that a person gave back. It is kept, because the
// computer leaves the list before the bill has ended.
type given struct {
	Target   string    `json:"target"`
	ID       string    `json:"id"`
	RentalID string    `json:"rental_id"`
	Name     string    `json:"name"`
	Provider string    `json:"provider"`
	Key      string    `json:"key"`
	Asked    time.Time `json:"asked,omitzero"`
}

const keepGiven = 100

// GiveBack deletes a rented computer. It is asked again to follow it: a second
// call never deletes twice, and needs no name.
func (s *Service) GiveBack(ctx context.Context, target, name string) (*computersv1.GiveBackResponse, error) {
	all, err := s.given.read(ctx)
	if err != nil {
		return nil, err
	}
	at := slices.IndexFunc(all, func(one given) bool { return one.Target == target })
	if at < 0 || all[at].Asked.IsZero() {
		rented, unknown := s.costs(ctx)
		if unknown != "" {
			return nil, no(Silent, unknown+" Nothing was given back. Try again later.")
		}
		found := slices.IndexFunc(rented, func(one Rented) bool { return one.target() == target })
		if found < 0 {
			return nil, no(NotFound, "This computer is not rented, so there is nothing to give back.")
		}
		bill := rented[found]
		if !sameName(name, bill.Name) {
			return nil, no(NotNow, "Give the name of this computer to say yes. It is deleted for good.")
		}
		one := given{Target: target, ID: bill.ID, RentalID: bill.RentalID, Name: bill.Name, Provider: bill.Provider, Key: "give-back-" + bill.RentalID}
		// Kept before asking: whatever happens next, the bill can be followed.
		if err := s.keepGiven(ctx, one); err != nil {
			return nil, err
		}
		if err := s.Rentals.End(ctx, one.ID, one.Key); err != nil {
			return nil, err
		}
		one.Asked = s.Now()
		if err := s.keepGiven(ctx, one); err != nil {
			return nil, err
		}
		all, at = []given{one}, 0
	}
	return s.bill(ctx, all[at]), nil
}

func (s *Service) keepGiven(ctx context.Context, one given) error {
	return s.given.change(ctx, func(all *[]given) error {
		*all = slices.DeleteFunc(*all, func(old given) bool { return old.Target == one.Target })
		*all = append(*all, one)
		if extra := len(*all) - keepGiven; extra > 0 {
			*all = slices.Delete(*all, 0, extra)
		}
		return nil
	})
}

// bill says how the deletion goes. Only the provider's own yes ends it.
func (s *Service) bill(ctx context.Context, one given) *computersv1.GiveBackResponse {
	provider := one.Provider
	if provider == "" {
		provider = "The provider"
	}
	receipt, err := s.Rentals.Receipt(ctx, one.RentalID)
	switch {
	case err != nil:
		slog.Warn("a bill is not known", "error", err)
		return &computersv1.GiveBackResponse{Status: "We asked for it to be deleted, and cannot see now whether it is gone. The bill may still run."}
	case !receipt.Gone:
		status := provider + " has not confirmed yet that it is gone. The bill may still run."
		if receipt.Trouble != "" {
			status += " " + receipt.Trouble
		}
		return &computersv1.GiveBackResponse{Status: status, Cost: receipt.Cost.String(), Files: receipt.Files}
	}
	answer := &computersv1.GiveBackResponse{ProviderConfirmed: true, Status: "It is gone. Nothing more will come.", Cost: receipt.Cost.String(), Files: receipt.Files}
	if answer.Cost != "" {
		answer.Status = "It is gone. " + answer.Cost + " in all. Nothing more will come."
	}
	if !receipt.GoneAt.IsZero() {
		answer.GoneAt = timestamppb.New(receipt.GoneAt)
	}
	return answer
}
