package computers

import (
	"context"

	"compute-manager/internal/accounts"
	"compute-manager/internal/rental"

	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

// Engine is what this list needs from the rental engine.
type Engine interface {
	Rentals(ctx context.Context, actor rental.Actor, ended bool) ([]*rental.Rental, error)
	SoFar(ctx context.Context, r *rental.Rental) (total, month *sharedv1.Money, err error)
	FilesPlan(r *rental.Rental) *computersv1.FilesPlan
	ServerPage(providerID, serverID string) string
}

// Rented reads every rental from the engine's record.
type Rented struct{ From Engine }

var rentalStates = map[rental.State]computersv1.ComputerState{
	rental.Held:          computersv1.ComputerState_COMPUTER_STATE_PLANNED,
	rental.Starting:      computersv1.ComputerState_COMPUTER_STATE_STARTING,
	rental.On:            computersv1.ComputerState_COMPUTER_STATE_ON,
	rental.Leaving:       computersv1.ComputerState_COMPUTER_STATE_LEAVING,
	rental.Ending:        computersv1.ComputerState_COMPUTER_STATE_ENDING,
	rental.StillCharging: computersv1.ComputerState_COMPUTER_STATE_STILL_CHARGING,
	rental.Parking:       computersv1.ComputerState_COMPUTER_STATE_PARKING,
	rental.Parked:        computersv1.ComputerState_COMPUTER_STATE_PARKED,
	rental.Returning:     computersv1.ComputerState_COMPUTER_STATE_RETURNING,
	rental.NeverStarted:  computersv1.ComputerState_COMPUTER_STATE_NEVER_STARTED,
	rental.Ended:         computersv1.ComputerState_COMPUTER_STATE_ENDED,
}

// Rentals describes every rental there is or was.
func (a Rented) Rentals(ctx context.Context) ([]Rental, error) {
	all, err := a.From.Rentals(ctx, rental.Actor{Everything: true}, true)
	if err != nil {
		return nil, err
	}
	out := make([]Rental, 0, len(all))
	for _, r := range all {
		if r.State == rental.NeverStarted && (r.Failure == "" || r.Dismissed) {
			// A person took it back before it began, or dismissed a rental the
			// provider refused. Either way there is nothing to tell.
			continue
		}
		total, _, err := a.From.SoFar(ctx, r)
		if err != nil {
			return nil, err
		}
		one := rentalOf(r, total)
		one.Files = a.From.FilesPlan(r)
		if page := a.From.ServerPage(r.Provider, r.ServerID); page != "" {
			one.ProviderURL = page
		}
		out = append(out, one)
	}
	return out, nil
}

func rentalOf(r *rental.Rental, total *sharedv1.Money) Rental {
	hardware := r.Hardware()
	out := Rental{
		ID: r.ID, Owner: r.Owner, Name: r.Name, Shared: r.Purpose != rental.ForPerson,
		Provider: r.Provider, ProviderName: accounts.Name(r.Provider), ProviderURL: console(r.Provider),
		Region: r.Region, Payer: r.Payer, State: rentalStates[r.State], Kept: r.Kept, Price: rental.PriceProto(r.Offer),
		StartsAt: r.StartsAt, StartedAt: r.StartedAt, EndedAt: r.EndedAt,
		SoFar: total, AtMost: r.AtMost,
		Deployment: r.Deployment, MachineID: r.MachineID, ServerID: r.ServerID, Address: r.Address,
		OS: hardware.GetOs(), Arch: hardware.GetArch(), Cores: hardware.GetCores(), GPUName: hardware.GetGpuName(),
		MemoryBytes: hardware.GetMemoryBytes(), DiskBytes: hardware.GetDiskBytes(), GPUMemoryBytes: hardware.GetGpuMemoryBytes(),
	}
	if r.MovedTo != "" {
		out.MovedTo = rental.ComputerID(r.MovedTo)
	}
	if !r.Kept {
		out.EndsAt, out.LatestEndAt = r.EndsAt, r.EndsAt
		// Every rental with an end has an expected one. Waiting for tasks is
		// what makes it differ from a time somebody chose.
		if !r.AboutEndAt.IsZero() {
			out.EndsAt = r.AboutEndAt
		}
		out.EndsWhenTasksFinish = len(r.TaskIDs) > 0 || r.State == rental.Leaving
		out.Watchable = r.Pending == nil && !r.State.Over() && r.State != rental.Parked && r.State != rental.Held
	}
	switch r.State {
	case rental.StillCharging:
		out.StillCharging = &computersv1.StillCharging{
			Since: stamp(r.EndingSince), LastTryAt: stamp(r.LastTryAt), NextTryAt: stamp(r.NextTryAt),
			Tries: int32(r.Tries), Reason: r.Failure, ReasonCode: r.FailureCode, Remaining: r.Remaining(),
		}
	case rental.Leaving:
		how := "end"
		if r.Then == "park" {
			how = r.Then
		}
		out.Leaving = &computersv1.Leaving{How: how, WaitsFor: r.TaskTitles, AboutAt: stamp(r.AboutEndAt)}
	}
	return out
}

func console(providerID string) string {
	for _, p := range accounts.Catalogue() {
		if p.ID == providerID {
			return p.ConsoleURL
		}
	}
	return ""
}
