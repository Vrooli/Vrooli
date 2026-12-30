package rental

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"compute-manager/internal/provider"
)

// tend looks after a computer that is on.
func (e *Engine) tend(ctx context.Context, r *Rental) error {
	now := e.now()
	// The clock comes first. Nothing below may hold back a due end.
	if !r.Kept && !now.Before(r.EndsAt) {
		return e.startEnd(ctx, r, ByEndTime, false)
	}
	if err := e.tellEnd(ctx, r, r.EndsAt); err != nil {
		slog.Warn("the provider did not take an end time", "rental", r.ID, "error", err)
	} else if !r.ToldEnd.Equal(r.EndsAt) {
		r.ToldEnd = r.EndsAt
		return e.commit(ctx, r, change{})
	}
	if !r.ResourcesKnown {
		if err := e.learnResources(ctx, r); err != nil {
			slog.Warn("what came with a rental is not known yet", "rental", r.ID, "error", err)
		} else if r.ResourcesKnown {
			return e.commit(ctx, r, change{listed: true})
		}
	}
	if err := e.refreshCredit(ctx, r); err != nil {
		slog.Warn("a credit hold was not renewed", "rental", r.ID, "error", err)
	}
	if due(r, now) {
		if done, err := e.look(ctx, r); done || err != nil {
			return err
		}
	}
	if r.Saved != nil && r.Saved.Dropping {
		if done, err := e.dropImage(ctx, r); done {
			return err
		}
	}
	joined, moved, err := e.join(ctx, r)
	if err != nil || moved {
		return err
	}
	if joined {
		if changed, err := e.startMonitor(ctx, r); changed || err != nil {
			return err
		}
	}
	if ended, err := e.endUnused(ctx, r); ended || err != nil {
		return err
	}
	if joined && r.FilesFrom != "" && r.FilesBackAt.IsZero() {
		return e.restore(ctx, r)
	}
	if joined {
		if saved, err := e.keepCopy(ctx, r); saved || err != nil {
			return err
		}
	}
	if r.MovedFrom != "" {
		// It only exists to take over. When the old one ended first, there is
		// nothing left to take.
		if old, err := e.load(ctx, e.DB, r.MovedFrom); err == nil && !old.State.Running() {
			return e.startEnd(ctx, r, ByPerson, false)
		}
	}
	if r.MoveTo != "" {
		before := r.Version
		if err := e.move(ctx, r); err != nil || r.Version != before {
			return err
		}
	}
	if r.State == Leaving || len(r.TaskIDs) > 0 && r.State == On {
		return e.endWithTasks(ctx, r)
	}
	return nil
}

// endWithTasks ends a computer whose tasks are done and whose files are home.
// When nobody can tell, the clock is the only limit.
func (e *Engine) endWithTasks(ctx context.Context, r *Rental) error {
	if e.Tasks == nil {
		return nil
	}
	var tasks []Task
	var err error
	if r.State == Leaving {
		var bare bool
		if tasks, bare, err = e.onIt(ctx, r); bare && err == nil && len(r.TaskIDs) > 0 {
			err = errors.New("what it was rented for may still come")
		}
	} else {
		tasks, err = e.Tasks.Get(ctx, r.TaskIDs)
		if err == nil && len(tasks) < len(r.TaskIDs) {
			err = errors.New("System Monitor does not know every task")
		}
	}
	if err != nil {
		slog.Warn("tasks cannot be read, so only the end time counts", "rental", r.ID, "error", err)
		return nil
	}
	if slices.ContainsFunc(tasks, func(t Task) bool { return t.DoneOn != r.ComputerID() && (!t.Finished || !t.FilesHome) }) {
		return nil
	}
	r.keepTaskFacts(tasks)
	if r.Then == thenPark {
		r.State, r.EndedBy = Parking, ByTasksDone
		return e.commit(ctx, r, change{})
	}
	return e.startEnd(ctx, r, ByTasksDone, r.Then == thenCopy || e.restIsCopied(ctx, r))
}

func (r *Rental) keepTaskFacts(tasks []Task) {
	r.TaskTitles = titles(tasks)
	for _, t := range tasks {
		r.Files.Bytes += t.FilesBytes
		// The worst answer wins: a receipt must not call waiting files home.
		if rank(t.FilesState) > rank(r.Files.State) {
			r.Files.State, r.Files.Place = t.FilesState, t.FilesPlace
		}
	}
}

func rank(filesState string) int {
	return slices.Index([]string{"", "none", "copied", "waiting", "lost"}, filesState)
}

// due says whether it is time to read the server's own record again. A rental
// whose provider did not give its address with the create is read back soon and
// often, because the join cannot happen without a host to reach; a settled one
// is read rarely, only to notice a server ended elsewhere.
func due(r *Rental, now time.Time) bool {
	if r.Address == "" {
		return !now.Before(r.SeenAt.Add(retryEvery))
	}
	return now.Sub(r.SeenAt) >= seenEvery
}

// look checks that the server still exists. Someone may have ended it on the
// provider's own site.
func (e *Engine) look(ctx context.Context, r *Rental) (ended bool, err error) {
	from, err := e.provider(r.Provider)
	if err != nil {
		return false, err
	}
	server, err := from.Describe(ctx, r.ServerID)
	r.SeenAt = e.now()
	switch {
	case errors.Is(err, provider.ErrInstanceNotFound):
		if err := e.sameAccount(ctx, r, from); err != nil {
			return false, err
		}
		return true, e.startEnd(ctx, r, ByOutside, false)
	case err != nil:
		slog.Warn("a rental could not be looked at", "rental", r.ID, "error", err)
		return false, nil
	}
	if server.Address != "" {
		r.Address = server.Address
	}
	e.learnTheirs(ctx, r, from)
	return true, e.commit(ctx, r, change{})
}

// startEnd begins an end the clock, the tasks or the provider decided.
func (e *Engine) startEnd(ctx context.Context, r *Rental, by string, copyFirst bool) error {
	if by == ByEndTime && r.Files.State == "" {
		if tasks, err := e.tasksOn(ctx, r); err == nil {
			tasks = slices.DeleteFunc(tasks, func(t Task) bool { return !t.Running && !slices.Contains(r.TaskIDs, t.ID) })
			for i := range tasks {
				// Files that wait on the computer itself go with it.
				here := tasks[i].FilesPlace == "" || tasks[i].FilesPlace == r.Name
				if !tasks[i].FilesHome && (tasks[i].FilesState != "waiting" || here) {
					tasks[i].FilesState, tasks[i].FilesPlace = "lost", ""
				}
			}
			r.keepTaskFacts(tasks)
		}
	}
	if (by == ByEndTime || by == ByOutside) && r.copies() {
		// The copy is of the whole folder, so it also answers for its tasks.
		r.EndedBy = by
		e.settleCopy(ctx, r)
	}
	j, err := e.journal(ctx, r)
	if err != nil {
		return err
	}
	switch by {
	case ByTasksDone:
		j.refuse(whyEndedFirst, nil, "rent", "bring_back")
	case ByNoTasks:
		why := whyTookNoTasks
		if i := slices.IndexFunc(j, func(op *Operation) bool { return op.has(stepMonitor) && op.Detail != "" }); i >= 0 {
			why = why.said(j[i].Detail)
		}
		j.refuse(why, nil)
	default:
		j.refuse(whyEndedFirst, nil)
	}
	// The person's own request carries the steps when there is one.
	if !slices.ContainsFunc(j, func(op *Operation) bool { return op.Open() && op.has(stepConfirmGone) }) {
		j = append(j, e.ownOperation(r, "end", by))
	}
	e.beginEnd(r, by, copyFirst)
	return e.commit(ctx, r, change{edit: e.shortened(r), listed: true, ops: j})
}

// takesTasks says whether a computer like this could run a task.
func (e *Engine) takesTasks(ctx context.Context, o provider.Offer) (Why, bool) {
	if e.Programs == nil {
		return whyNoTasksYet, false
	}
	can, why := e.Programs.TakesTasks(ctx, "linux", o.Arch)
	if can {
		return Why{}, true
	}
	if why == "" {
		return whyNoTasksYet, false
	}
	return whyNoTasksYet.said(why), false
}

// endUnused ends a computer that was rented only for tasks when none can run
// there some minutes after it joined, or could not join in the time a server
// usually needs. It has nothing to lose
// and only costs. Where anything ran, and where anything is not known, the end
// time stands.
func (e *Engine) endUnused(ctx context.Context, r *Rental) (bool, error) {
	if len(r.TaskIDs) == 0 || r.Kept || r.State != On || r.Purpose != ForPerson || e.Tasks == nil {
		return false, nil
	}
	j, err := e.readJoin(ctx, `WHERE run_id=?`, r.runID())
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var since time.Time
	switch {
	case j.State == JoinReady || j.State == JoinBlocked:
		since = j.UpdatedAt
	case j.State == JoinWorking && j.knockFailed():
		since = r.StartedAt.Add(joinWindow)
	default:
		return false, nil
	}
	if e.now().Before(since.Add(monitorSetup)) {
		return false, nil
	}
	steps, err := e.monitorSteps(ctx, r)
	// Once it ran there, something may have come of it.
	if err != nil || len(steps) == 0 || slices.ContainsFunc(steps, func(s Step) bool { return s.State == stepDone }) {
		return false, err
	}
	tasks, err := e.Tasks.Get(ctx, r.TaskIDs)
	if err != nil {
		slog.Warn("tasks cannot be read, so only the end time counts", "rental", r.ID, "error", err)
		return false, nil
	}
	// Its queue may be silent, but what is known to have run there counts.
	there, _ := e.tasksOn(ctx, r)
	if slices.ContainsFunc(append(tasks, there...), func(t Task) bool { return t.Running || t.Finished || t.DoneOn == r.ComputerID() }) {
		return false, nil
	}
	r.Files.State = "none"
	return true, e.startEnd(ctx, r, ByNoTasks, false)
}
