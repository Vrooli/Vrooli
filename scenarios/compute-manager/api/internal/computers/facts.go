package computers

import (
	"context"
	"fmt"
	"strings"

	"compute-manager/internal/activity"

	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
)

// NeedsYou computes what the computers themselves say needs a person: an end
// that is not confirmed, a rental that never started, a paid or working
// computer that stopped answering, and rentals nothing else would end.
func (s *Service) NeedsYou() activity.Source {
	return activity.Source{Name: "computers", Open: s.open}
}

func (s *Service) open(ctx context.Context) ([]activity.Entry, []activity.Problem, error) {
	view, err := s.List(ctx, Viewer{})
	if err != nil {
		return nil, nil, err
	}
	var problems []activity.Problem
	for _, p := range view.Problems {
		problems = append(problems, activity.Problem{Source: p.Source, Reason: p.Reason})
	}
	var out []activity.Entry
	var unwatched []string
	for _, c := range view.Computers {
		rented := c.Rental.GetRentalId() != ""
		entry := activity.Entry{SubjectID: c.Id, SubjectName: c.Name, ProviderName: c.Rental.GetProviderName()}
		switch c.State {
		case computersv1.ComputerState_COMPUTER_STATE_STILL_CHARGING:
			entry.Kind, entry.Amount = activity.StillCharging, c.Rental.GetSoFar()
			entry.At = c.StillCharging.GetSince().AsTime()
			entry.Detail = fmt.Sprintf("Not confirmed gone: %s. %s", strings.Join(c.StillCharging.GetRemaining(), ", "), c.StillCharging.GetReason())
		case computersv1.ComputerState_COMPUTER_STATE_NEVER_STARTED:
			entry.Kind, entry.At = activity.NeverStarted, c.Rental.GetStartsAt().AsTime()
			entry.Detail = "It was not charged. Choose the next best, or leave it."
		case computersv1.ComputerState_COMPUTER_STATE_NOT_ANSWERING:
			// A computer you own may sleep. It matters when work waits on it.
			if !rented && len(unfinished(c.Tasks)) == 0 {
				continue
			}
			entry.Kind, entry.At = activity.NotAnswering, c.LastSeenAt.AsTime()
			if c.LastSeenAt == nil {
				entry.At = c.Rental.GetStartedAt().AsTime()
			}
			entry.Detail = "Last heard from " + entry.At.Format("2 Jan 15:04 UTC") + "."
		}
		if entry.Kind != "" {
			out = append(out, entry)
		}
		if rented && c.Tenure == computersv1.Tenure_TENURE_UNTIL && !c.Rental.GetWatched() && c.State == computersv1.ComputerState_COMPUTER_STATE_ON {
			unwatched = append(unwatched, c.Name)
		}
	}
	// One fact, however many rentals it touches.
	if len(unwatched) > 0 {
		out = append(out, activity.Entry{Kind: activity.NothingWatching, Detail: "Nothing else would end " + strings.Join(unwatched, ", ") + " if this computer is off."})
	}
	return out, problems, nil
}
