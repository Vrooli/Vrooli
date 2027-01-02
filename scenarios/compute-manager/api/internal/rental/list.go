package rental

import (
	"context"
	"errors"
	"slices"
	"strings"

	"compute-manager/internal/provider"

	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// List is the whole list a watcher should hold now. A later end that waits
// for the watcher is already in it, so the watcher's yes covers it.
func (e *Engine) List(ctx context.Context) (List, error) {
	var list List
	// The number is read first. A change in between gives a newer list under an
	// older number, and the next number follows at once.
	if err := e.DB.QueryRowContext(ctx, `SELECT COALESCE((SELECT version FROM rental_list WHERE id=1),0)`).Scan(&list.Version); err != nil {
		return List{}, err
	}
	rentals, err := e.rentals(ctx, e.DB, `WHERE server_id<>'' AND state NOT IN ('ended','never_started','parked') ORDER BY ends_at,id`)
	if err != nil {
		return List{}, err
	}
	for _, r := range rentals {
		at, kept := r.EndsAt, r.Kept
		if r.Pending != nil {
			at, kept = r.Pending.EndsAt, r.Pending.Kept
		}
		if left := r.remaining(); !kept && len(left) > 0 && r.Mark != "" {
			list.Entries = append(list.Entries, Entry{RentalID: r.ID, Provider: r.Provider, Mark: r.Mark, Account: r.Account, Resources: left, EndsAt: at})
		}
	}
	return list, nil
}

// RaiseList makes the list's next number higher than one a watcher already
// holds. A restored database starts again at an old number, and the watcher
// would refuse everything after it.
func (e *Engine) RaiseList(ctx context.Context, above int64) error {
	return e.write(ctx, func(tx txn) error {
		_, err := tx.ExecContext(ctx, `UPDATE rental_list SET version=max(version,?)+1 WHERE id=1`, above)
		return err
	})
}

// Results a watcher reports, as its contract names them.
const OutcomeGone = "gone"

// Take settles what a watcher did while this computer was away. It returns the
// ids that are written down, so the watcher may forget them.
func (e *Engine) Take(ctx context.Context, results []Result) ([]string, error) {
	var taken []string
	var failures []error
	for _, result := range results {
		if err := e.take(ctx, result); err != nil {
			failures = append(failures, err)
			continue
		}
		taken = append(taken, result.ID)
	}
	if len(taken) > 0 {
		e.nudge()
	}
	return taken, errors.Join(failures...)
}

func (e *Engine) take(ctx context.Context, result Result) error {
	defer e.lock(result.RentalID)()
	r, err := e.load(ctx, e.DB, result.RentalID)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil || r.State.Over() || r.State == Parked {
		return err
	}
	var changed bool
	for _, gone := range result.Gone {
		// Only what this rental was given counts, by exact id.
		owned := r.owns(gone.Resource)
		if owned == nil || !owned.GoneAt.IsZero() || gone.At.IsZero() || gone.At.Before(r.from()) {
			continue
		}
		owned.GoneAt, owned.ConfirmedBy = gone.At.UTC(), ByWatcher
		changed = true
	}
	if !changed {
		return nil
	}
	serverGone := slices.ContainsFunc(r.Resources, func(o Owned) bool {
		return o.Kind == provider.ResourceServer && o.Resource.ID == r.ServerID && !o.GoneAt.IsZero()
	})
	if !serverGone {
		return e.commit(ctx, r, change{listed: true})
	}
	j, err := e.journal(ctx, r)
	if err != nil {
		return err
	}
	if r.State != Ending && r.State != StillCharging {
		j.refuse(whyWatcherEndedIt, nil)
		j = append(j, e.ownOperation(r, "end", ByWatcher))
		if r.Files.State == "" && len(r.TaskIDs) > 0 {
			r.Files.State = "lost"
			if tasks, err := e.tasksOn(ctx, r); err == nil {
				r.Files.State = ""
				r.keepTaskFacts(tasks)
			}
		}
		if r.copies() {
			r.EndedBy = ByWatcher
			e.settleCopy(ctx, r)
		}
		e.beginEnd(r, ByWatcher, false)
	} else if r.EndedBy == ByEndTime && !r.AskedEnd {
		r.EndedBy = ByWatcher
	}
	r.NextTryAt = e.now()
	if len(r.remaining()) == 0 {
		return e.gone(ctx, r, j)
	}
	return e.commit(ctx, r, change{listed: true, ops: j})
}

// ServerPage is where a person finds this one server on the provider's own
// site. It is empty where the provider gives a server no page of its own.
func (e *Engine) ServerPage(providerID, serverID string) string {
	from, err := e.provider(providerID)
	pages, ok := from.(provider.Pages)
	if err != nil || !ok || serverID == "" {
		return ""
	}
	return pages.ServerPage(serverID)
}

// OutOfSight is what letting go of a provider hides besides the computers
// themselves: the tasks that run or wait on them, the later rounds of repeating
// tasks that would have rented there, and the watcher when one of them keeps
// watch. others are computers there that were not rented here.
func (e *Engine) OutOfSight(ctx context.Context, providerID string, others []string) ([]*rentalv1.Consequence, error) {
	there, err := e.rentals(ctx, e.DB, `WHERE provider=? AND state NOT IN ('ended','never_started','held') ORDER BY created_at,id`, providerID)
	if err != nil {
		return nil, err
	}
	p := &proposal{}
	computers, unknown := slices.Clone(others), false
	for _, r := range there {
		computers = append(computers, r.ComputerID())
		tasks, err := e.tasksOn(ctx, r)
		unknown = unknown || err != nil
		for _, task := range tasks {
			if !task.Finished && !task.Outside {
				p.say("task_unseen", func(c *rentalv1.Consequence) { c.Subject, c.SubjectId, c.Destination = task.typed(), task.ID, r.Name })
			}
		}
	}
	if unknown {
		p.say("tasks_unknown", nil)
	}
	held, err := e.heldRents(ctx, e.DB, func(o *Operation) bool {
		from, _, _, err := splitOffer(o.Change.GetRent().GetOfferId())
		return err == nil && from == providerID && o.unrented()
	})
	if err != nil {
		return nil, err
	}
	e.nameRounds(ctx, held)
	said := map[string]bool{}
	for _, o := range held {
		// Soonest first, so one line for each task says when it first misses.
		if id := strings.Join(o.Change.GetRent().GetForTasks().GetTaskIds(), ","); !said[id] {
			said[id] = true
			p.say("rounds_stop", func(c *rentalv1.Consequence) {
				c.Subject, c.SubjectId, c.At = o.Change.GetRent().GetName(), o.ID, timestamppb.New(o.roundAt())
			})
		}
	}
	if w := e.watching(ctx); w.Chosen && slices.Contains(computers, w.ComputerID) {
		p.say("watcher_lost", func(c *rentalv1.Consequence) { c.SubjectId = w.ComputerID })
	}
	return p.says, nil
}
