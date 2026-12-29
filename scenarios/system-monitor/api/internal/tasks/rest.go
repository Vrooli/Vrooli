package tasks

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/capacity/schedule"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	capacityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
)

// stillSaving is how long a command that was asked to end may go on: its queue
// says at once that it was cancelled, and forces it after this.
const stillSaving = schedule.DefaultKillGrace + 5*time.Second

// restPatience bounds one look, so that whoever parks a computer hears in time
// that it does not answer.
const restPatience = 15 * time.Second

// Rest takes the tasks of a rented computer out of its queue before it is
// parked, and says what its queue has left. Its server goes on after its image
// is saved, so work that is in the image would run there and once more when the
// computer is back. The tasks stay with their computer: what waited goes on
// waiting here, and what ran starts over in the same folder.
func (s *Service) Rest(ctx context.Context, who Caller, computerID string) (*tasksv1.RestTasksResponse, error) {
	if who.agent() {
		return nil, denied("agents cannot park a computer")
	}
	if !rentedID(computerID) || s.compute == nil {
		return nil, invalid("name a rented computer")
	}
	ctx, stop := context.WithTimeout(ctx, restPatience)
	defer stop()
	// Compute Manager checked that the owner wants this computer parked. Asking
	// it keeps anyone else who can reach this app from emptying a queue.
	c, err := s.compute.Computer(ctx, Caller{}, computerID)
	if err != nil {
		return nil, away("Compute Manager did not say whether this computer is being parked")
	}
	if c.GetState() != computersv1.ComputerState_COMPUTER_STATE_PARKING {
		return nil, cannot("this computer is not being parked, so its tasks stay in its queue")
	}
	if err := s.db.rest(ctx, computerID, c.GetNodeId(), s.now()); err != nil {
		return nil, err
	}
	open, err := s.runsOn(ctx, computerID)
	if err != nil {
		return nil, err
	}
	for _, seen := range open {
		// A send that is on its way finishes first. The next one finds that the
		// computer rests.
		mu := s.lock(seen.TaskID)
		mu.Lock()
		err = errors.Join(err, s.asItIs(ctx, seen, func(t *task, r *run) error { return s.rest(ctx, t, r) }))
		mu.Unlock()
	}
	if err != nil {
		return nil, noRest(err)
	}
	out, err := s.whatRests(ctx, computerID, Place{ComputerID: computerID, Name: c.GetName(), NodeID: c.GetNodeId()})
	return out, noRest(err)
}

func noRest(err error) error {
	if errors.Is(err, errAway) {
		return away("it does not answer, so its tasks cannot be taken off it. Parked like this, they could run twice")
	}
	return err
}

// whatRests reads back what a computer's queue has left. Only that says that its
// tasks are out: an answer to a request can be lost, and so can what this app
// remembers.
func (s *Service) whatRests(ctx context.Context, computerID string, p Place) (*tasksv1.RestTasksResponse, error) {
	open, err := s.runsOn(ctx, computerID)
	if err != nil {
		return nil, err
	}
	out := &tasksv1.RestTasksResponse{}
	named := map[string]bool{}
	name := func(list *[]*tasksv1.RestingTask, id string, spec *tasksv1.TaskSpec) {
		if !named[id] {
			named[id] = true
			*list = append(*list, &tasksv1.RestingTask{Id: id, Title: spec.GetTitle()})
		}
	}
	var over []*task
	for _, r := range open {
		t, err := s.db.task(ctx, r.TaskID)
		if err != nil {
			return nil, err
		}
		if r.Phase == settled || r.mayBeThere() {
			// A queue is done with a run before its program is.
			name(&out.Ending, t.ID, t.Spec)
			continue
		}
		broken, err := s.interrupted(ctx, r)
		if err != nil {
			return nil, err
		}
		if broken {
			over = append(over, t)
		}
	}
	trials, err := s.db.trialsSince(ctx, s.now().Add(-inFlight))
	if err != nil {
		return nil, err
	}
	for _, tr := range trials {
		if tr.Job == nil && (tr.Place.ComputerID == computerID || s.computerID(tr.Place) == computerID) {
			name(&out.Ending, tr.ID, tr.Spec) // It may still arrive.
		}
	}
	queue := &capacityv1.GetCapacityQueueResponse{}
	if p.joined() {
		if queue, err = s.read(ctx, p, nil); err != nil {
			return nil, errAway
		}
	}
	for _, job := range slices.Concat(queue.GetRunning(), queue.GetWaiting()) {
		id, spec, err := s.sentAs(ctx, job.GetId())
		if err != nil {
			return nil, err
		}
		if id == "" {
			name(&out.Staying, foreignID(p, job), &tasksv1.TaskSpec{Title: workOf(job)})
			continue
		}
		// A trial, or a run this app took for over.
		name(&out.Ending, id, spec)
		if slices.ContainsFunc(open, func(r *run) bool { return r.ID == job.GetId() }) {
			continue
		}
		if _, err := s.control(ctx, p, &capacityv1.ControlJobRequest{Id: job.GetId(), Action: "cancel"}); err != nil {
			var refused *Refusal
			if !errors.As(err, &refused) {
				return nil, errAway
			}
		}
	}
	for _, t := range over {
		name(&out.StartsOver, t.ID, t.Spec)
	}
	out.Resting = len(out.Ending) == 0
	return out, nil
}

// sentAs finds the task or trial that a job was sent for, or nothing when it
// was not sent from here.
func (s *Service) sentAs(ctx context.Context, jobID string) (string, *tasksv1.TaskSpec, error) {
	taskID, _, _ := strings.Cut(jobID, ".")
	t, err := s.db.task(ctx, taskID)
	if err == nil {
		return t.ID, t.Spec, nil
	}
	if !errors.Is(err, errNotFound) {
		return "", nil, err
	}
	tr, err := s.db.trialWhere(ctx, "id", jobID)
	if errors.Is(err, errNotFound) {
		return "", nil, nil
	}
	if err != nil {
		return "", nil, err
	}
	return tr.ID, tr.Spec, nil
}

// runsOn are the runs a computer may still be busy with, under any id it has.
func (s *Service) runsOn(ctx context.Context, computerID string) ([]*run, error) {
	runs, err := s.db.runsWhere(ctx, `phase <> 'settled' OR wanted IN (?, ?, ?) AND observed_at > ?`, startOver, cancel, superseded, unix(s.now().Add(-stillSaving)))
	if err != nil {
		return nil, err
	}
	var out []*run
	for _, r := range runs {
		if r.Place.ComputerID == computerID || s.computerID(r.Place) == computerID {
			out = append(out, r)
		}
	}
	return out, nil
}

// rest takes one run off a computer that is about to be parked.
func (s *Service) rest(ctx context.Context, t *task, r *run) error {
	switch r.Wanted {
	case superseded:
		return s.endReplaced(ctx, t, r)
	case cancel:
		return s.callOff(ctx, t, r)
	case startOver:
		return s.interrupt(ctx, t, r)
	}
	if !r.mayBeThere() {
		// A folder that is half way there would be missing from the image.
		f, err := s.db.folder(ctx, r.ID)
		if errors.Is(err, errNotFound) || err == nil && f.Dir != "" {
			return nil
		}
		if err != nil {
			return err
		}
		r.Phase, r.Wanted = settled, withdraw
		return s.db.save(ctx, s.now(), s.again(t, r, saving{runs: []*run{r}}))
	}
	switch err := s.pull(ctx, t, r); {
	case err == nil:
		return s.db.save(ctx, s.now(), s.again(t, r, saving{runs: []*run{r}}))
	case errors.Is(err, errBegan):
		return s.interrupt(ctx, t, r)
	case errors.Is(err, errAway):
		return errAway
	case errors.Is(err, errMaybe):
		return nil // Its last send may still arrive. The next look knows.
	default:
		return err
	}
}

// interrupt ends a run that began, to start it over later.
func (s *Service) interrupt(ctx context.Context, t *task, r *run) error {
	if r.Phase == settled {
		return nil
	}
	r.Wanted = startOver
	if err := s.db.save(ctx, s.now(), saving{runs: []*run{r}}); err != nil {
		return err
	}
	job, err := s.control(ctx, r.Place, &capacityv1.ControlJobRequest{Id: r.ID, Action: "cancel"})
	var refused *Refusal
	switch {
	case err == nil:
		return s.db.save(ctx, s.now(), s.observe(t, r, job))
	case errors.As(err, &refused):
		s.fresh(ctx, t, r) // It ended by itself just now.
		return nil
	}
	return errAway
}

// cutShort says a run was ended to start it over, and did not finish before.
func (r *run) cutShort() bool {
	return r.Wanted == startOver && (r.Job.GetState() == string(schedule.StateCanceled) || r.Job.GetFailureKind() == string(schedule.FailureLeaseLost))
}

// interrupted says a run is to go on with what another began in its folder.
func (s *Service) interrupted(ctx context.Context, r *run) (bool, error) {
	before, err := s.db.runsWhere(ctx, `task_id = ? AND seq < ? ORDER BY seq DESC`, r.TaskID, r.Seq)
	for _, b := range before {
		if b.cutShort() && b.Place.same(r.Place) {
			return true, err
		}
		if !b.withdrawn() || !b.Place.same(r.Place) {
			break
		}
	}
	return false, err
}

// again gives a run that left its computer unfinished another one there. What
// is in its folder goes with it, because it may be the only copy.
func (s *Service) again(t *task, r *run, v saving) saving {
	next := s.newRun(t, r, r.Start, r.Round)
	next.Place = r.Place
	if r.began() {
		next.Start = string(schedule.StartNow)
	}
	v.runs = append(v.runs, next)
	v.folder = [2]string{r.ID, next.ID}
	return v
}

// endRests lets the queue of a computer have its tasks again once it is back,
// or was not parked after all. listed was asked for at that moment.
func (s *Service) endRests(ctx context.Context, listed []*computersv1.Computer, asked time.Time) error {
	rests, err := s.db.rests(ctx)
	if err != nil {
		return err
	}
	for id, since := range rests {
		if !since.Before(asked) {
			continue // The list may be from before it was being parked.
		}
		var c *computersv1.Computer
		for _, one := range listed {
			if one.GetId() == id {
				c = one
			}
		}
		if c == nil {
			// The list leaves out rentals that ended.
			var readErr error
			if c, readErr = s.compute.Computer(ctx, Caller{}, id); readErr != nil {
				err = errors.Join(err, readErr)
				continue
			}
		}
		switch c.GetState() {
		case computersv1.ComputerState_COMPUTER_STATE_ON, computersv1.ComputerState_COMPUTER_STATE_NOT_ANSWERING, computersv1.ComputerState_COMPUTER_STATE_LEAVING:
			// Its server is on before it has joined again. Until then it would
			// look like a computer that is gone.
			if c.GetNodeId() == "" {
				continue
			}
			err = errors.Join(err, s.db.endRest(ctx, id, c.GetNodeId()))
			s.soon()
		case computersv1.ComputerState_COMPUTER_STATE_ENDED:
			err = errors.Join(err, s.db.endRest(ctx, id, ""))
			s.soon()
		}
	}
	return err
}

// rejoined finds a rental whose server Bridge knows under another id than the
// one its tasks have, and gives them that id. It reports whether it did.
func (s *Service) rejoined(ctx context.Context, p Place) (bool, error) {
	if s.compute == nil || !rentedID(p.ComputerID) {
		return false, nil
	}
	c, err := s.compute.Computer(ctx, Caller{}, p.ComputerID)
	if err != nil || c.GetNodeId() == "" || c.GetNodeId() == p.NodeID {
		return false, err
	}
	return true, s.db.tx(ctx, func(q querier) error { return renode(ctx, q, p.ComputerID, c.GetNodeId()) })
}

// renode gives everything that was sent to a rental the id Bridge has for it
// now. A server made from its image has the same disk, so what ran before is
// there too.
func renode(ctx context.Context, q querier, computerID, nodeID string) error {
	// A return that was only prepared was an order to a computer that is gone,
	// so the one that took its place is asked anew.
	if _, err := q.ExecContext(ctx, `UPDATE task_files SET return_id = '', leave_at = 0, standby = ''
		WHERE state = ? AND called = 0 AND node_id <> ? AND run_id IN (SELECT id FROM task_runs WHERE computer_id = ?)`, filesSent, nodeID, computerID); err != nil {
		return err
	}
	for _, change := range []string{
		`UPDATE tasks SET node_id = ? WHERE computer_id = ?`,
		`UPDATE task_files SET node_id = ? WHERE run_id IN (SELECT id FROM task_runs WHERE computer_id = ?)`,
		`UPDATE task_runs SET node_id = ? WHERE computer_id = ?`,
		`UPDATE task_trials SET node_id = ? WHERE computer_id = ?`,
	} {
		if _, err := q.ExecContext(ctx, change, nodeID, computerID); err != nil {
			return err
		}
	}
	return nil
}

// rest remembers that a computer is given no tasks. The first time stands.
// What was sent to it as a computer of Bridge's is listed under its rental from
// here on, because its id at Bridge ends with its server.
func (s store) rest(ctx context.Context, computerID, nodeID string, now time.Time) error {
	return s.tx(ctx, func(q querier) error {
		if nodeID != "" {
			for _, table := range []string{"tasks", "task_runs", "task_trials"} {
				if _, err := q.ExecContext(ctx, `UPDATE `+table+` SET computer_id = ? WHERE node_id = ?`, computerID, nodeID); err != nil {
					return err
				}
			}
		}
		_, err := q.ExecContext(ctx, `INSERT INTO task_rests (computer_id, since) VALUES (?,?) ON CONFLICT(computer_id) DO NOTHING`, computerID, unix(now))
		return err
	})
}

// endRest gives a computer its tasks again, under the id Bridge has for it now.
func (s store) endRest(ctx context.Context, computerID, nodeID string) error {
	return s.tx(ctx, func(q querier) error {
		if nodeID != "" {
			if err := renode(ctx, q, computerID, nodeID); err != nil {
				return err
			}
		}
		_, err := q.ExecContext(ctx, `DELETE FROM task_rests WHERE computer_id = ?`, computerID)
		return err
	})
}

// rests are the computers that are given no tasks, and since when.
func (s store) rests(ctx context.Context) (map[string]time.Time, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT computer_id, since FROM task_rests`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]time.Time{}
	for rows.Next() {
		var id string
		var since int64
		if err := rows.Scan(&id, &since); err != nil {
			return nil, err
		}
		out[id] = moment(since)
	}
	return out, rows.Err()
}

// resting says whether a place is given no tasks now.
func (s *Service) resting(ctx context.Context, p Place) (bool, error) {
	rests, err := s.db.rests(ctx)
	if err != nil || len(rests) == 0 {
		return false, err
	}
	_, own := rests[p.ComputerID]
	_, rented := rests[s.computerID(p)]
	return own || rented, nil
}
