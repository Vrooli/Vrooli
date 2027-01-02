package rental

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"slices"
	"time"

	"compute-manager/internal/enroll"
	"compute-manager/internal/plain"
)

// Join is how far a rented computer got with joining Bridge.
type Join struct {
	RunID, RentalID        string
	Key, Digest            string
	State                  string
	MachineID, OperationID string
	Asked                  bool
	Tries                  int
	Reason                 string
	CreatedAt, UpdatedAt   time.Time
}

const (
	JoinWorking = "working"
	JoinUnclear = "unclear"
	JoinReady   = "ready"
	JoinBlocked = "blocked"

	// joinWindow is how long after it started a server is knocked at every
	// minute. Some need most of it before they let anyone in.
	joinWindow = 15 * time.Minute
	// Some need longer still. Then each is knocked at this often, later only
	// this often, until the rental ends.
	joinLater  = joinWindow
	joinRarely = time.Hour
	rarelyFrom = joinWindow + 2*time.Hour
)

func (e *Engine) stillStarting(r *Rental) bool { return e.now().Before(r.StartedAt.Add(joinWindow)) }

// joins reports whether the engine joins this computer by itself. For a
// deployment, Deployment Manager says when.
func (e *Engine) joins(r *Rental) bool { return r.Purpose == ForPerson }

const joinColumns = `run_id,rental_id,request_key,digest,state,bridge_machine_id,bridge_operation_id,asked,tries,reason,created_at,updated_at`

func (e *Engine) readJoin(ctx context.Context, where string, args ...any) (Join, error) {
	var j Join
	var created, updated string
	err := e.DB.QueryRowContext(ctx, `SELECT `+joinColumns+` FROM rental_joins `+where, args...).Scan(&j.RunID, &j.RentalID, &j.Key, &j.Digest, &j.State, &j.MachineID, &j.OperationID, &j.Asked, &j.Tries, &j.Reason, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Join{}, ErrNotFound
	}
	j.CreatedAt, j.UpdatedAt = parse(created), parse(updated)
	return j, err
}

func (e *Engine) saveJoin(ctx context.Context, tx txn, j *Join) error {
	j.UpdatedAt = e.now()
	if j.CreatedAt.IsZero() {
		j.CreatedAt = j.UpdatedAt
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO rental_joins(`+joinColumns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
 ON CONFLICT(run_id) DO UPDATE SET state=excluded.state,bridge_machine_id=excluded.bridge_machine_id,bridge_operation_id=excluded.bridge_operation_id,asked=excluded.asked,tries=excluded.tries,reason=excluded.reason,updated_at=excluded.updated_at`,
		j.RunID, j.RentalID, j.Key, j.Digest, j.State, j.MachineID, j.OperationID, j.Asked, j.Tries, j.Reason, stamp(j.CreatedAt), stamp(j.UpdatedAt))
	return err
}

func (e *Engine) putJoin(ctx context.Context, j *Join) error {
	return e.write(ctx, func(tx txn) error { return e.saveJoin(ctx, tx, j) })
}

// join brings the computer into Bridge. It reports whether it has joined, and
// whether the rental's record changed on the way.
func (e *Engine) join(ctx context.Context, r *Rental) (joined, changed bool, err error) {
	if r.Purpose == ForService {
		return true, false, nil
	}
	j, err := e.readJoin(ctx, `WHERE run_id=?`, r.runID())
	if errors.Is(err, ErrNotFound) {
		if !e.joins(r) {
			return false, false, nil
		}
		j = Join{RunID: r.runID(), RentalID: r.ID, Key: "auto:" + r.runID(), State: JoinWorking}
		err = e.putJoin(ctx, &j)
	}
	if err != nil {
		return false, false, err
	}
	switch j.State {
	case JoinReady:
		return true, false, nil
	case JoinBlocked:
		return false, false, nil
	}
	if e.now().Before(j.UpdatedAt.Add(e.joinWait(r, j))) {
		return false, false, nil
	}
	if err := e.advanceJoin(ctx, r, &j); err != nil {
		return false, false, err
	}
	// Until it is settled only the join was written, and what else is due for the
	// rental, such as ending with its tasks, does not wait for it.
	settled := j.State == JoinReady || j.State == JoinBlocked
	return false, settled, e.finishJoin(ctx, r, &j)
}

// knockFailed reports that the last knock is over and did not get in.
func (j Join) knockFailed() bool { return j.Tries > 0 && j.OperationID == "" && !j.Asked }

// joinWait gives a new server time to start before Bridge knocks again.
func (e *Engine) joinWait(r *Rental, j Join) time.Duration {
	switch age := e.now().Sub(r.StartedAt); {
	case !j.knockFailed():
		return 0
	case age < joinWindow:
		return time.Minute
	case age < rarelyFrom:
		return joinLater
	}
	return joinRarely
}

// Only these fixed registration messages may reach a receipt. RPC errors can
// include private addresses and authorization details.
var (
	ErrRegistrationInput       = errors.New("Bridge needs a public IPv4 address and a rental start time.")
	ErrRegistrationOwner       = errors.New("Bridge could not verify owner access to register this computer.")
	ErrRegistrationUnavailable = errors.New("Compute Manager could not reach Bridge to register this computer.")
	ErrRegistrationMismatch    = errors.New("Bridge did not confirm a new unclaimed entry for this computer.")
	ErrRegistrationRejected    = errors.New("Bridge rejected the registration details for this computer.")
)

func registrationReason(err error) string {
	for _, reason := range []error{ErrRegistrationInput, ErrRegistrationOwner, ErrRegistrationUnavailable, ErrRegistrationMismatch, ErrRegistrationRejected} {
		if errors.Is(err, reason) {
			return reason.Error()
		}
	}
	return "Bridge did not confirm registration of this computer."
}

// advanceJoin asks Bridge once and from then on only reads. A lost answer is
// looked up, because a second onboarding could take over someone's session.
// What it finds is saved by finishJoin.
func (e *Engine) advanceJoin(ctx context.Context, r *Rental, j *Join) error {
	unclear := func(reason string) error {
		j.State, j.Reason = JoinUnclear, reason
		return nil
	}
	if e.Bridge == nil {
		return unclear("Bridge does not answer.")
	}
	if j.MachineID == "" {
		machine, err := e.Bridge.RegisterRental(ctx, r.Address, r.Spec.SSHPort, r.StartedAt)
		if err != nil || machine == "" {
			return unclear(registrationReason(err))
		}
		j.MachineID = machine
		if err := e.putJoin(ctx, j); err != nil {
			return err
		}
	}
	user := r.Spec.SSHUser
	matches := func(o Onboarding) bool {
		return o.OperationID != "" && o.Host == r.Address && o.User == user && o.MachineID == j.MachineID
	}
	if j.OperationID == "" && j.Asked {
		found, ok, err := e.Bridge.FindOnboarding(ctx, r.Address, j.MachineID)
		if err != nil || !ok || !matches(found) {
			return unclear("Bridge may have started joining it, and its answer was lost.")
		}
		j.OperationID, j.Asked = found.OperationID, false
	}
	if j.OperationID == "" {
		j.Asked = true
		j.Tries++
		if err := e.putJoin(ctx, j); err != nil {
			return err
		}
		op, err := e.Bridge.StartOnboarding(ctx, r.computer(j.MachineID))
		if errors.Is(err, ErrRefused) {
			// Nothing was started, so asking again repeats nothing.
			j.Asked, j.State, j.Reason = false, JoinWorking, whyJoinFailed.Reason
			if !e.joins(r) && !e.stillStarting(r) {
				// The app that asked for this join waits for a last word.
				j.State = JoinBlocked
			}
			return nil
		}
		if err != nil || op == "" {
			return unclear("Bridge may have started joining it, and its answer was lost.")
		}
		j.OperationID, j.Asked = op, false
	}
	seen, err := e.Bridge.GetOnboarding(ctx, j.OperationID)
	if err != nil || seen.OperationID != j.OperationID || !matches(seen) {
		return unclear("Bridge does not say how far joining is.")
	}
	j.State, j.Reason = JoinWorking, ""
	switch seen.State {
	case "ONBOARDING_STATE_SUCCEEDED", "ONBOARDING_STATE_PAIRED":
		j.State = JoinReady
	case "ONBOARDING_STATE_FAILED", "ONBOARDING_STATE_CANCELLED":
		j.State, j.Reason = JoinBlocked, whyJoinFailed.Reason
		if e.joins(r) && seen.State == "ONBOARDING_STATE_FAILED" {
			// A new server often refuses the first knocks. This attempt is known
			// to be over, so another one repeats nothing.
			j.State, j.OperationID = JoinWorking, ""
		}
	}
	return nil
}

// finishJoin saves how far joining is, together with what that means for the
// rental and its operations. Apart, a computer could have joined for good and
// its rental never hear of it.
func (e *Engine) finishJoin(ctx context.Context, r *Rental, j *Join) error {
	ops, err := e.journal(ctx, r)
	if err != nil {
		return err
	}
	now := e.now()
	switch j.State {
	case JoinReady:
		r.MachineID = j.MachineID
		if r.Saved != nil {
			// The computer is back, so the image it came from can go.
			r.Saved.Dropping = true
			ops.mark(stepCheck, stepDone, Why{}, now)
		}
		ops.mark(stepJoin, stepDone, Why{}, now)
	case JoinBlocked:
		ops.mark(stepJoin, stepFailed, whyJoinFailed, now)
	default:
		// Past the time a server usually needs, the person is told, once.
		late := j.State == JoinWorking && j.knockFailed() && !e.stillStarting(r)
		if !late {
			// Keep the join in progress. Show the current registration problem once
			// and clear it when registration succeeds, even if onboarding is pending.
			detail := ""
			if j.State == JoinUnclear && j.MachineID == "" {
				detail = j.Reason
			}
			changed := false
			for _, op := range ops {
				for _, step := range op.Steps {
					if step.Kind == stepJoin && step.State == stepWorking && step.Detail != detail {
						op.mark(stepJoin, stepWorking, Why{Reason: detail}, now)
						changed = true
					}
				}
			}
			if changed {
				return e.commit(ctx, r, change{ops: ops, join: j})
			}
			return e.putJoin(ctx, j)
		}
		if slices.ContainsFunc(ops, func(op *Operation) bool { return op.shows(stepJoin, stepFailed, whyJoinFailed) }) {
			return e.putJoin(ctx, j)
		}
		ops.mark(stepJoin, stepFailed, whyJoinFailed, now)
	}
	return e.commit(ctx, r, change{ops: ops, join: j})
}

// joins reports whether the computer that joins in an operation is this one. In
// a move it is the one that takes over.
func (o *Operation) joins(r *Rental) bool {
	return (o.RentalID == r.ID) != (o.Kind == "move_to_smaller")
}

// monitorSteps are the starts of System Monitor on a computer, over its whole
// life. A saved image keeps it.
func (e *Engine) monitorSteps(ctx context.Context, r *Rental) ([]Step, error) {
	ops, err := e.operations(ctx, e.DB, `WHERE rental_id IN (?,?) ORDER BY created_at,id`, r.ID, r.MovedFrom)
	var out []Step
	for _, op := range ops {
		for _, s := range op.Steps {
			if s.Kind == stepMonitor && op.joins(r) {
				out = append(out, s)
			}
		}
	}
	return out, err
}

// computer is what Bridge joins: this rented server, under its entry there.
func (r *Rental) computer(machineID string) enroll.Computer {
	return enroll.Computer{Host: r.Address, Port: r.Spec.SSHPort, User: r.Spec.SSHUser, MachineID: machineID, Rented: true}
}

const (
	// resendAfter is left between a join that did not bring its apps and the
	// next.
	resendAfter = time.Minute
	// resendWithin is how long after a computer joined they are still sent.
	// Later there is no time left to set System Monitor up.
	resendWithin = monitorSetup - 3*time.Minute
)

// awaitPackage holds back the start of System Monitor while it is not on the
// computer. Bridge sends it with the join; what did not arrive is asked for
// again by itself.
func (e *Engine) awaitPackage(ctx context.Context, r *Rental) (held bool, state string, why Why, err error) {
	j, err := e.readJoin(ctx, `WHERE run_id=?`, r.runID())
	if errors.Is(err, ErrNotFound) {
		return false, "", Why{}, nil
	}
	if err != nil || e.Bridge == nil {
		return false, "", Why{}, err
	}
	got, err := e.Bridge.Delivery(ctx, r.Address, j.MachineID)
	switch {
	case err != nil:
		// Not known: the start itself says whether it is there.
		slog.Warn("whether System Monitor arrived cannot be read", "rental", r.ID, "error", err)
		return false, "", Why{}, nil
	case got.Running:
		return true, stepWorking, Why{}, nil
	case !got.Missing:
		return false, "", Why{}, nil
	}
	// A join's time of becoming ready is the last change of its record.
	if _, can := e.takesTasks(ctx, r.Offer); !can || !e.now().Before(j.UpdatedAt.Add(resendWithin)) {
		return true, stepFailed, whyMonitorNotArrived, nil
	}
	if e.now().Before(got.Ended.Add(resendAfter)) {
		return true, stepWorking, Why{}, nil
	}
	// A lost answer shows next time as a join that is running.
	again := r.computer(j.MachineID)
	again.AppsOnly = true
	if _, err := e.Bridge.StartOnboarding(ctx, again); err != nil {
		slog.Warn("Bridge was not asked to send System Monitor again", "rental", r.ID, "error", err)
	}
	return true, stepWorking, Why{}, nil
}

// startMonitor has System Monitor started on a computer that joined, as a step
// of the change that rented it. It reports whether the record changed. A
// failure is tried again and holds nothing else up.
func (e *Engine) startMonitor(ctx context.Context, r *Rental) (bool, error) {
	ops, err := e.journal(ctx, r)
	if err != nil {
		return false, err
	}
	ops = slices.DeleteFunc(ops, func(op *Operation) bool { return !op.has(stepMonitor) || op.done(stepMonitor) || !op.joins(r) })
	if len(ops) == 0 {
		return false, nil
	}
	state, why := stepFailed, whyMonitorUnready
	held := false
	if e.Programs != nil {
		var heldState string
		var heldWhy Why
		if held, heldState, heldWhy, err = e.awaitPackage(ctx, r); err != nil {
			return false, err
		}
		if held {
			state, why = heldState, heldWhy
		}
	}
	if e.Programs != nil && !held {
		got, err := e.Programs.Monitor(ctx, r.ComputerID(), r.MachineID, r.StartedAt)
		switch {
		case err != nil:
			why = whyMonitorFailed.said(plain.Of(err, plain.Fault))
		case got.State == ProgramDone:
			state, why = stepDone, Why{}
		case got.State == ProgramLimited:
			state, why = stepSkipped, whyMonitorLimited
		case got.State == ProgramNone:
			state, why = stepSkipped, whyNoTasksYet
		case got.State == ProgramFailed:
			why = whyMonitorFailed.said(got.Reason)
		default:
			state, why = stepWorking, Why{}
		}
	}
	if !slices.ContainsFunc(ops, func(op *Operation) bool { return op.shows(stepMonitor, state, why) }) {
		ops.mark(stepMonitor, state, why, e.now())
		return true, e.commit(ctx, r, change{ops: ops})
	}
	return false, nil
}

// Enroll joins a computer another app rented, once, under that app's own key.
func (e *Engine) Enroll(ctx context.Context, key, digest string, r *Rental) (Join, error) {
	defer e.lock(r.ID)()
	j, err := e.readJoin(ctx, `WHERE request_key=?`, key)
	if errors.Is(err, ErrNotFound) {
		if !r.State.Running() || !r.Kept && !r.EndsAt.After(e.now()) {
			return Join{}, &Refusal{Why: whyNotOn}
		}
		if !e.allowsMutation(r.Provider) {
			return Join{}, &Refusal{Why: whyChangesOff}
		}
		if _, err := e.readJoin(ctx, `WHERE run_id=?`, r.runID()); !errors.Is(err, ErrNotFound) {
			return Join{}, errors.Join(ErrKeyReused, err)
		}
		j = Join{RunID: r.runID(), RentalID: r.ID, Key: key, Digest: digest, State: JoinWorking}
		err = e.putJoin(ctx, &j)
	}
	if err != nil {
		return Join{}, err
	}
	if j.Digest != digest || j.RentalID != r.ID {
		return Join{}, ErrKeyReused
	}
	if j.State == JoinReady || j.State == JoinBlocked {
		return j, nil
	}
	if !r.State.Running() || j.RunID != r.runID() || !r.Kept && !r.EndsAt.After(e.now()) {
		j.State, j.Reason = JoinBlocked, "This computer is ending or has ended."
		return j, e.putJoin(ctx, &j)
	}
	if err := e.advanceJoin(ctx, r, &j); err != nil {
		return Join{}, err
	}
	return j, e.finishJoin(ctx, r, &j)
}

// JoinByKey reads one join by the key it was asked for with.
func (e *Engine) JoinByKey(ctx context.Context, key string) (Join, error) {
	return e.readJoin(ctx, `WHERE request_key=?`, key)
}

// leaveBridge takes each computer that no longer exists out of Bridge, which
// also ends the way back Bridge holds open to it. It is asked again until
// Bridge has done it, so an end never waits for Bridge.
func (e *Engine) leaveBridge(ctx context.Context) error {
	if e.Bridge == nil {
		return nil
	}
	rows, err := e.DB.QueryContext(ctx, `SELECT run_id,rental_id,bridge_machine_id FROM rental_joins WHERE bridge_machine_id<>''`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var joins []Join
	for rows.Next() {
		var j Join
		if err := rows.Scan(&j.RunID, &j.RentalID, &j.MachineID); err != nil {
			return err
		}
		joins = append(joins, j)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	var failures []error
	for _, j := range joins {
		r, err := e.load(ctx, e.DB, j.RentalID)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if r.runID() == j.RunID && !r.State.Over() && r.State != Parked {
			continue
		}
		if err := e.Bridge.Leave(ctx, j.MachineID); err != nil {
			// Said when it starts to fail, not at every look.
			if _, said := e.leaving.LoadOrStore(j.MachineID, true); !said {
				slog.Warn("a computer that is gone is still entered at Bridge", "rental", r.ID, "error", err)
			}
			continue
		}
		if _, waited := e.leaving.LoadAndDelete(j.MachineID); waited {
			slog.Info("a computer that is gone has now left Bridge", "rental", r.ID)
		}
		if err := e.write(ctx, func(tx txn) error {
			_, err := tx.ExecContext(ctx, `UPDATE rental_joins SET bridge_machine_id='' WHERE run_id=?`, j.RunID)
			return err
		}); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
