package activity

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"compute-manager/internal/accounts"
	"compute-manager/internal/activity"
	"compute-manager/internal/limit"
	"compute-manager/internal/provider"
	"compute-manager/internal/reconcile"
	"compute-manager/internal/rental"

	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	costsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/costs"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

// Each source reads one domain's state. What a person is told leaves the list
// as soon as that state changes.

// Asks lists an agent's requests that wait for a person.
func Asks(engine interface {
	Operations(ctx context.Context, actor rental.Actor, open bool, rentalID string) ([]*rental.Operation, error)
},
) activity.Source {
	return source("agent requests", func(ctx context.Context) ([]activity.Entry, error) {
		operations, err := engine.Operations(ctx, rental.Actor{Everything: true}, true, "")
		var out []activity.Entry
		for _, o := range operations {
			if o.State != rentalv1.OperationState_OPERATION_STATE_WAITING_FOR_ANSWER {
				continue
			}
			entry := activity.Entry{Kind: "agent_asks", SubjectID: o.ID, SubjectName: o.AskedBy, Amount: o.AtMost, At: o.CreatedAt, Detail: o.Reason, By: o.AskedBy, OperationID: o.ID}
			if o.RentalID != "" {
				entry.SubjectID = rental.ComputerID(o.RentalID)
			}
			out = append(out, entry)
		}
		return out, err
	})
}

// Rounds lists repeating tasks that got no computer, and those that need a yes
// before they rent again next month.
func Rounds(engine interface {
	MissedRounds(ctx context.Context) ([]*rental.Operation, error)
	AskToGoOn(ctx context.Context) ([]rental.GoOn, error)
},
) activity.Source {
	return source("repeating tasks", func(ctx context.Context) ([]activity.Entry, error) {
		missed, err := engine.MissedRounds(ctx)
		var out []activity.Entry
		for _, o := range missed {
			rent := o.Change.GetRent()
			out = append(out, activity.Entry{Kind: activity.RoundMissed, SubjectID: strings.Join(rent.GetForTasks().GetTaskIds(), ","), SubjectName: rent.GetName(), At: o.Round.At, OperationID: o.ID,
				Detail: "Nothing was rented on " + o.Round.At.Local().Format("2 January at 15:04") + ", and nothing was spent. " + o.Reason})
		}
		asks, askErr := engine.AskToGoOn(ctx)
		for _, a := range asks {
			// The round it is about sits in the month that needs the yes.
			n, each := len(a.Rounds.GetAt()), a.Rounds.GetAtMostEach()
			detail := fmt.Sprintf("Say whether it goes on in %s: %d more times", a.Month.Start.Format("January"), n)
			if n == 1 {
				detail = fmt.Sprintf("Say whether it goes on in %s: once more", a.Month.Start.Format("January"))
			}
			if each != nil {
				detail += fmt.Sprintf(", at most %.2f %s each", float64(each.Micros)/1e6, each.Currency)
			}
			out = append(out, activity.Entry{Kind: activity.RoundsEnd, SubjectID: a.TaskID, SubjectName: a.Name, Amount: a.Rounds.GetAtMost(), At: a.AskedFrom, OperationID: a.Approval,
				Detail: strings.TrimSpace(detail + ". Without a yes, nothing is rented then. " + a.Reason)})
		}
		return out, errors.Join(err, askErr)
	})
}

// Files lists ended computers whose files are not home yet.
func Files(engine interface {
	Rentals(ctx context.Context, actor rental.Actor, ended bool) ([]*rental.Rental, error)
},
) activity.Source {
	return source("rentals", func(ctx context.Context) ([]activity.Entry, error) {
		rentals, err := engine.Rentals(ctx, rental.Actor{Everything: true}, true)
		var out []activity.Entry
		for _, r := range rentals {
			if r.Files.State == "waiting" {
				out = append(out, activity.Entry{Kind: activity.FilesWaiting, SubjectID: r.ComputerID(), SubjectName: r.Name, ProviderName: accounts.Name(r.Provider), At: r.EndedAt, Detail: "Its files wait at " + r.Files.Place + "."})
			}
		}
		return out, err
	})
}

// FilesAtRisk lists rentals whose copy will not be done by their end time, or
// does not work.
func FilesAtRisk(engine interface {
	Rentals(ctx context.Context, actor rental.Actor, ended bool) ([]*rental.Rental, error)
	FilesPlan(r *rental.Rental) *computersv1.FilesPlan
},
) activity.Source {
	return source("copies of files", func(ctx context.Context) ([]activity.Entry, error) {
		rentals, err := engine.Rentals(ctx, rental.Actor{Everything: true}, false)
		var out []activity.Entry
		for _, r := range rentals {
			plan := engine.FilesPlan(r)
			if plan.GetRisk() == "" || r.Kept {
				continue
			}
			e := activity.Entry{Kind: activity.FilesAtRisk, SubjectID: r.ComputerID(), SubjectName: r.Name, ProviderName: accounts.Name(r.Provider), Which: plan.GetRisk(), Detail: plan.GetRiskDetail()}
			if plan.GetEnoughUntil() != nil {
				e.At = plan.GetEnoughUntil().AsTime()
			}
			out = append(out, e)
		}
		return out, err
	})
}

// Limit says when this month is over the chosen limit. Nothing is ended for
// it, so it says what is still there and what a person can do.
func Limit(gate interface {
	Due(ctx context.Context) (limit.Check, error)
}, engine interface {
	Rentals(ctx context.Context, actor rental.Actor, ended bool) ([]*rental.Rental, error)
},
) activity.Source {
	return source("monthly limit", func(ctx context.Context) ([]activity.Entry, error) {
		check, err := gate.Due(ctx)
		if err != nil || check.OverBy == nil {
			return nil, err
		}
		rentals, err := engine.Rentals(ctx, rental.Actor{Everything: true}, false)
		if err != nil {
			return nil, err
		}
		amount := func(m *sharedv1.Money) string { return fmt.Sprintf("%.2f %s", float64(m.Micros)/1e6, m.Currency) }
		detail := fmt.Sprintf("The limit for %s is %s, and the month comes to %s. ", check.Month.Start.Format("January"), amount(check.Limit), amount(check.Due))
		there := make([]string, 0, len(rentals))
		for _, r := range rentals {
			until := "until you end it"
			if !r.EndsAt.IsZero() {
				until = "until " + r.EndsAt.Local().Format("2 January at 15:04")
			}
			if r.State == rental.Parked {
				until = "parked " + until
			}
			there = append(there, r.Name+", "+until)
		}
		if len(there) > 0 {
			detail += "Still there: " + strings.Join(there, "; ") + ". "
		}
		detail += "Nothing is ended because of the limit, and nothing new can be rented. End or park one, or raise the limit."
		return []activity.Entry{{Kind: activity.OverLimit, Amount: check.OverBy, Limit: check.Limit, Due: check.Due, At: check.Month.Start, Detail: detail}}, nil
	})
}

// Keys lists providers that refuse the stored key.
func Keys(service interface {
	List(ctx context.Context) ([]*accountsv1.Account, error)
},
) activity.Source {
	return source("accounts", func(ctx context.Context) ([]activity.Entry, error) {
		list, err := service.List(ctx)
		var out []activity.Entry
		for _, a := range list {
			if a.GetKeyState() == "refused" && a.GetPermission() > accountsv1.Permission_PERMISSION_NONE {
				out = append(out, activity.Entry{Kind: activity.KeyRefused, SubjectID: a.GetProviderId(), ProviderName: a.GetProviderName(), Detail: a.GetProblem()})
			}
		}
		return out, err
	})
}

// Leftovers lists disks, addresses and images that cost money with no server.
func Leftovers(found interface {
	Found(ctx context.Context, providerID string) ([]reconcile.Found, error)
},
) activity.Source {
	return source("found in your accounts", func(ctx context.Context) ([]activity.Entry, error) {
		list, err := found.Found(ctx, "")
		var out []activity.Entry
		for _, f := range list {
			if f.Kind == provider.ResourceServer || !f.GoneAt.IsZero() {
				continue
			}
			name := strings.TrimSpace(f.Name)
			if name == "" {
				name = accounts.Name(f.Provider) + " " + string(f.Kind)
			}
			out = append(out, activity.Entry{Kind: activity.LeftoverFound, SubjectID: f.PublicID(), SubjectName: name, ProviderName: accounts.Name(f.Provider), Amount: f.Monthly, At: f.FirstSeenAt, Detail: "A " + string(f.Kind) + " with no server still costs money."})
		}
		return out, err
	})
}

// Savings lists this month's ways to pay less.
func Savings(costs interface {
	Month(ctx context.Context, month string) (*costsv1.GetMonthResponse, error)
},
) activity.Source {
	return source("costs", func(ctx context.Context) ([]activity.Entry, error) {
		month, err := costs.Month(ctx, "")
		var out []activity.Entry
		for _, s := range month.GetSavings() {
			// A leftover is already listed as itself.
			if s.GetKind() == "leftover" {
				continue
			}
			out = append(out, activity.Entry{Kind: activity.Saving, SubjectID: s.GetId(), SubjectName: s.GetSubjectName(), Amount: s.GetMonthly(), Detail: fmt.Sprintf("Saves about %.2f %s a month.", float64(s.GetMonthly().GetMicros())/1e6, s.GetMonthly().GetCurrency())})
		}
		return out, err
	})
}

func source(name string, open func(context.Context) ([]activity.Entry, error)) activity.Source {
	return activity.Source{Name: name, Open: func(ctx context.Context) ([]activity.Entry, []activity.Problem, error) {
		entries, err := open(ctx)
		return entries, nil, err
	}}
}
