package neighbours

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	rentedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	rentedconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers/computers_v1connect"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	rentalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental/rental_v1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/computers"
)

// Rentals asks the app that rents computers. What costs or ends something is
// asked in the name of the person, with their own proof.
type Rentals struct {
	App
	Auth func() authn.Config
	// SetUp says that the app is in use on this computer.
	SetUp func(ctx context.Context, id string) bool
}

func (r Rentals) InUse(ctx context.Context) bool { return r.SetUp(ctx, r.ID) }

func (r Rentals) all(ctx context.Context) ([]*rentedv1.Computer, error) {
	base, err := r.base(ctx)
	if err != nil {
		return nil, err
	}
	answer, err := rentedconnect.NewComputersServiceClient(r.client(), base).ListComputers(ctx, connect.NewRequest(&rentedv1.ListComputersRequest{}))
	if err != nil {
		return nil, errors.Join(ErrSilent, err)
	}
	return answer.Msg.GetComputers(), nil
}

// List answers with every computer that costs money, also one whose end was
// asked for and is not confirmed.
func (r Rentals) List(ctx context.Context) ([]computers.Rented, error) {
	all, err := r.all(ctx)
	if err != nil {
		return nil, err
	}
	var rented []computers.Rented
	for _, one := range all {
		terms := one.GetRental()
		if terms.GetRentalId() == "" || one.GetState() == rentedv1.ComputerState_COMPUTER_STATE_ENDED {
			continue
		}
		bill := computers.Rented{
			ID: one.GetId(), NodeID: one.GetNodeId(), RentalID: terms.GetRentalId(), Name: one.GetName(), System: system(one.GetHardware().GetOs()), Provider: terms.GetProviderName(),
			PerHour: money(terms.GetPrice().GetHourly()), SoFar: money(terms.GetSoFar()),
			// Only a watcher that knows the end time deletes it. Without one it is
			// switched off at best, and that ends no bill.
			CostsWhenOff: one.GetStillCharging() != nil || !terms.GetWatched(),
			On:           one.GetState() == rentedv1.ComputerState_COMPUTER_STATE_ON,
		}
		if terms.GetEndsAt() != nil {
			bill.SwitchesOff = terms.GetEndsAt().AsTime()
		}
		rented = append(rented, bill)
	}
	return rented, nil
}

func money(m interface {
	GetCurrency() string
	GetMicros() int64
}) computers.Money {
	return computers.Money{Currency: m.GetCurrency(), Micros: m.GetMicros()}
}

// named returns a client that asks in the name of the person.
func (r Rentals) named(ctx context.Context, procedure string) (rentalconnect.RentalServiceClient, error) {
	client, err := r.inTheNameOfThePerson(ctx, r.Auth, procedure, r.ID+":write")
	switch {
	case errors.Is(err, authn.ErrHumanRequired):
		return nil, sayNo(computers.NeedsPerson, "Ending a rental needs your sign-in. Sign in, or end it in Compute Manager.")
	case errors.Is(err, authn.ErrCapability):
		return nil, sayNo(computers.NeedsPerson, "Only the owner can end a rental.")
	case err != nil:
		slog.Warn("the app that rents computers cannot be asked", "error", err)
		return nil, errRentalsSilent
	}
	return rentalconnect.NewRentalServiceClient(client, client.BaseURL()), nil
}

var errRentalsSilent = sayNo(computers.Silent, "Compute Manager does not answer now, so nothing was given back. The bill still runs.")

func rentalsSaid(err error) error {
	slog.Warn("ending a rental did not work", "error", err)
	switch connect.CodeOf(err) {
	case connect.CodeUnauthenticated, connect.CodePermissionDenied:
		return sayNo(computers.NeedsPerson, "Ending a rental needs your sign-in. Sign in, or end it in Compute Manager.")
	case connect.CodeFailedPrecondition, connect.CodeInvalidArgument, connect.CodeNotFound, connect.CodeAborted:
		return sayNo(computers.NotNow, "Compute Manager did not end it. Open Compute Manager to see why. The bill still runs.")
	}
	return errRentalsSilent
}

// End asks for the deletion. Its files are copied first, as Compute Manager does
// when nobody says otherwise.
func (r Rentals) End(ctx context.Context, id, key string) error {
	client, err := r.named(ctx, rentalconnect.RentalServiceReviewChangeProcedure)
	if err != nil {
		return err
	}
	review, err := client.ReviewChange(ctx, connect.NewRequest(&rentalv1.ReviewChangeRequest{Change: &rentalv1.Change{ComputerId: id, Action: &rentalv1.Change_EndNow{EndNow: &rentalv1.EndNow{CopyFiles: true}}}}))
	if err != nil {
		return rentalsSaid(err)
	}
	if found := review.Msg.GetReview(); found.GetGate() != rentalv1.Gate_GATE_UNSPECIFIED {
		return sayNo(computers.NotNow, cmp.Or(found.GetGateReason(), "Compute Manager cannot end it now."))
	}
	if client, err = r.named(ctx, rentalconnect.RentalServiceApplyChangeProcedure); err != nil {
		return err
	}
	if _, err := client.ApplyChange(ctx, connect.NewRequest(&rentalv1.ApplyChangeRequest{Digest: review.Msg.GetReview().GetDigest(), IdempotencyKey: key})); err != nil {
		return rentalsSaid(err)
	}
	return nil
}

// Receipt says what is known about a rental that ends or has ended.
func (r Rentals) Receipt(ctx context.Context, rentalID string) (computers.Receipt, error) {
	base, err := r.base(ctx)
	if err != nil {
		return computers.Receipt{}, err
	}
	answer, err := rentalconnect.NewRentalServiceClient(r.client(), base).GetReceipt(ctx, connect.NewRequest(&rentalv1.GetReceiptRequest{RentalId: rentalID}))
	if err != nil && connect.CodeOf(err) != connect.CodeNotFound {
		return computers.Receipt{}, errors.Join(ErrSilent, err)
	}
	var said *rentalv1.Receipt
	if err == nil {
		said = answer.Msg.GetReceipt()
	}
	receipt := computers.Receipt{Gone: said.GetReallyGone(), Cost: money(said.GetCost()), Files: filesSay(said.GetFiles())}
	if receipt.Gone {
		if said.GetEndedAt() != nil {
			receipt.GoneAt = said.GetEndedAt().AsTime()
		}
		return receipt, nil
	}
	if all, err := r.all(ctx); err == nil {
		at := slices.IndexFunc(all, func(one *rentedv1.Computer) bool { return one.GetRental().GetRentalId() == rentalID })
		if at >= 0 {
			receipt.Trouble = all[at].GetStillCharging().GetReason()
		}
	}
	return receipt, nil
}

func filesSay(files *rentalv1.FilesFact) string {
	switch files.GetState() {
	case "copied":
		if place := files.GetPlace(); place != "" {
			return "Its files were copied to " + place + "."
		}
		return "Its files were copied."
	case "waiting":
		return "Its files are not copied yet."
	case "erased":
		return "Its files were deleted, as you chose."
	case "lost":
		return "Its files are lost."
	case "none":
		return "It had no files of yours."
	}
	return ""
}
