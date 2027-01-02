package runs

import (
	"context"
	"fmt"

	"data-backup-manager/internal/engine"
)

// Unit is one target at one destination.
type Unit struct{ TargetID, DestinationID string }

// Attempts is what became of a plan since its last planned run, that is, in
// that run and in the retries that followed it.
type Attempts struct {
	// Runs is how many there were.
	Runs int
	// Done are the units that got their backup.
	Done map[Unit]bool
	// Blocked is in how many of the runs nothing was written for a unit.
	Blocked map[Unit]int
}

// units is what a run backs up. A retry leaves out what the planned run or an
// earlier retry already backed up: another snapshot of it would be a second one
// of the same day, and would push one of an earlier day out of the plan's
// retention.
func (p PlanForRun) units(earlier Attempts) []Unit {
	units := make([]Unit, 0, len(p.TargetIDs)*len(p.DestinationIDs))
	for _, targetID := range p.TargetIDs {
		for _, destinationID := range p.DestinationIDs {
			if u := (Unit{TargetID: targetID, DestinationID: destinationID}); !earlier.Done[u] {
				units = append(units, u)
			}
		}
	}
	return units
}

// narrowed returns the plan with only the targets and destinations of units.
func (p PlanForRun) narrowed(units []Unit) PlanForRun {
	targets, destinations := map[string]bool{}, map[string]bool{}
	for _, u := range units {
		targets[u.TargetID], destinations[u.DestinationID] = true, true
	}
	only := func(ids []string, wanted map[string]bool) []string {
		var out []string
		for _, id := range ids {
			if wanted[id] {
				out = append(out, id)
			}
		}
		return out
	}
	p.TargetIDs, p.DestinationIDs = only(p.TargetIDs, targets), only(p.DestinationIDs, destinations)
	return p
}

// retention is how many snapshots of a unit stay.
type retention struct {
	engine.RetentionPolicy
	// wider numbers than the plan's have to be in force before the snapshot is
	// made: kopia removes old ones while it makes a new one.
	wider bool
}

// retention gives each earlier try room for one more snapshot, because it may
// have written one without its run seeing that. The next planned run goes back
// to the plan's own numbers.
func (p PlanForRun) retention(u Unit, earlier Attempts) retention {
	tries := max(earlier.Runs-earlier.Blocked[u], 0)
	policy := engine.RetentionPolicy{KeepLatest: p.KeepLatest, KeepHourly: p.KeepHourly, KeepDaily: p.KeepDaily, KeepWeekly: p.KeepWeekly, KeepMonthly: p.KeepMonthly, KeepAnnual: p.KeepAnnual}
	for _, keep := range []*int{&policy.KeepLatest, &policy.KeepHourly, &policy.KeepDaily, &policy.KeepWeekly, &policy.KeepMonthly, &policy.KeepAnnual} {
		if *keep > 0 {
			*keep += tries
		}
	}
	return retention{RetentionPolicy: policy, wider: tries > 0}
}

// earlierAttempts is empty for anything but a retry. runID is the retry itself,
// or empty before there is one.
func (s *service) earlierAttempts(ctx context.Context, planID, runID string, trigger TriggerSource) (Attempts, error) {
	if trigger != TriggerRetry {
		return Attempts{}, nil
	}
	earlier, err := s.deps.Repo.AttemptsSincePlanned(ctx, planID, runID)
	if err != nil {
		return Attempts{}, fmt.Errorf("read what earlier runs backed up: %w", err)
	}
	return earlier, nil
}
