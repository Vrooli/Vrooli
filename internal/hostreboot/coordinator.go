// Package hostreboot coordinates planned power transitions on one host.
package hostreboot

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/vrooli/vrooli/internal/config"
)

var (
	ErrUnavailable          = errors.New("host reboot participants are unavailable")
	ErrConflict             = errors.New("a different host reboot operation is pending")
	ErrDispatchStarted      = errors.New("host reboot dispatch may have started")
	ErrDispatchNotAttempted = errors.New("host power command was not attempted")
	ErrClosed               = errors.New("host reboot operation already closed")
)

type Intent struct {
	ID         string    `json:"id"`
	DecisionID string    `json:"decision_id,omitempty"`
	BootID     string    `json:"boot_id"`
	PrepareAt  time.Time `json:"prepare_at"`
	Due        time.Time `json:"due"`
	Deadline   time.Time `json:"dispatch_deadline"`
}

// Receipt is opaque outside the root-owned journal. Each owner binds its
// admission fence to the operation and the supplied receipt.
type Receipt struct {
	Owner     string `json:"owner"`
	Token     string `json:"token"`
	Revision  int64  `json:"revision,omitempty"`
	Interlock string `json:"interlock,omitempty"`
}

// Participant owns the complete set of workload admission and checkpoint
// adapters. Check establishes connectivity only. Only Prepare can checkpoint.
// Release must handle partial Prepare and a different boot generation.
type Participant interface {
	Check(context.Context) error
	Prepare(context.Context, Intent, func(Receipt) error) error
	Verify(context.Context, Intent, []Receipt) error
	Release(context.Context, Intent, string, []Receipt) error
}

type phase string

const (
	scheduled    phase = "scheduled"
	preparing    phase = "preparing"
	prepared     phase = "prepared"
	dispatching  phase = "dispatching"
	awaitingBoot phase = "awaiting_boot"
	releasing    phase = "releasing"
	finished     phase = "finished"
)

// Status deliberately excludes private participant fence tokens.
type Status struct {
	Intent
	Phase           phase  `json:"phase,omitempty"`
	Failure         string `json:"failure,omitempty"`
	RecoveryFailure string `json:"recovery_failure,omitempty"`
	Configured      bool   `json:"configured"`
	Blocker         string `json:"blocker,omitempty"`
}

type record struct {
	Status
	Receipts []Receipt `json:"receipts,omitempty"`
}

// Coordinator is hosted by the single system-service instance. worker orders
// recovery passes, and mu serializes the journal with request handlers.
type Coordinator struct {
	worker      sync.Mutex
	mu          sync.Mutex
	cancelWork  context.CancelFunc
	path        string
	bootID      string
	participant Participant
	power       func(context.Context) error
	now         func() time.Time
}

func New(path, bootID string, participant Participant, power func(context.Context) error) (*Coordinator, error) {
	if !filepath.IsAbs(path) || bootID == "" || power == nil {
		return nil, errors.New("host reboot requires a journal path, boot identity and power adapter")
	}
	if err := config.EnsurePrivateDirectory(filepath.Dir(path), config.PrivatePathPolicy{}); err != nil {
		return nil, err
	}
	return &Coordinator{path: path, bootID: bootID, participant: participant, power: power, now: time.Now}, nil
}

// Schedule persists an intent on the current boot. A retry by the same
// decision (or the same request ID without a decision) preserves its window.
func (c *Coordinator) Schedule(ctx context.Context, id, decisionID string, prepareAt, due, deadline time.Time) (bool, error) {
	if id == "" || prepareAt.IsZero() || due.Before(prepareAt) || !deadline.After(due) {
		return false, errors.New("host reboot requires an operation ID and valid window")
	}
	if err := c.check(ctx); err != nil {
		return false, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	intent := Intent{ID: id, DecisionID: decisionID, BootID: c.bootID, PrepareAt: prepareAt.UTC(), Due: due.UTC(), Deadline: deadline.UTC()}
	for _, key := range intentKeys(intent) {
		if _, err := os.Lstat(c.tombstone(key)); err == nil {
			return false, ErrClosed
		} else if !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
	}
	r, err := c.read()
	if err != nil {
		return false, err
	}
	if r != nil {
		if r.ID == id && r.DecisionID != decisionID {
			return false, ErrConflict
		}
		if r.BootID == c.bootID && (id == r.ID || (decisionID != "" && decisionID == r.DecisionID)) {
			if r.Phase == finished || r.Phase == releasing {
				return false, ErrClosed
			}
			return false, c.write(*r)
		}
		if r.Phase != finished {
			return false, ErrConflict
		}
		if err := c.rememberClosed(r); err != nil {
			return false, err
		}
	}
	return true, c.write(record{Status: Status{Intent: intent, Phase: scheduled}})
}

func (c *Coordinator) Cancel() (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r, err := c.read()
	if err != nil || r == nil || r.Phase == finished {
		return false, err
	}
	if dispatched(r.Phase) && r.BootID == c.bootID {
		return false, ErrDispatchStarted
	}
	if r.Phase == scheduled {
		return true, c.finish(r)
	}
	if r.Phase != releasing {
		if err := c.setPhase(r, releasing); err != nil {
			return false, err
		}
	}
	if c.cancelWork != nil {
		c.cancelWork()
	}
	return true, nil
}

// Reconcile advances a due phase or releases an interrupted operation. An
// ambiguous or accepted handoff stays fenced until the kernel boot ID changes.
func (c *Coordinator) Reconcile(ctx context.Context, now time.Time) error {
	c.worker.Lock()
	defer c.worker.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	r, err := c.read()
	if err != nil || r == nil || r.Phase == finished {
		return err
	}
	if r.BootID != c.bootID {
		if r.Phase == scheduled {
			r.Failure = "boot changed before preparation"
			return c.finish(r)
		}
		return c.release(ctx, r)
	}
	switch r.Phase {
	case preparing, releasing:
		return c.release(ctx, r)
	case dispatching, awaitingBoot:
		return nil
	case scheduled:
		prepareDeadline := r.Deadline
		if r.PrepareAt.Before(r.Due) {
			prepareDeadline = r.Due
		}
		if !now.Before(prepareDeadline) {
			r.Failure = "host reboot preparation deadline elapsed"
			return c.finish(r)
		}
		if now.Before(r.PrepareAt) {
			return nil
		}
		r, err = c.prepare(ctx, r, prepareDeadline)
		if err != nil || r.Phase != prepared {
			return err
		}
	}
	now = maxTime(now, c.now())
	if !now.Before(r.Deadline) {
		return c.abort(ctx, r, errors.New("host reboot dispatch deadline elapsed"))
	}
	if now.Before(r.Due) {
		return nil
	}
	return c.dispatch(ctx, r)
}

func (c *Coordinator) prepare(ctx context.Context, r *record, deadline time.Time) (*record, error) {
	if c.participant == nil {
		return r, ErrUnavailable
	}
	if err := c.setPhase(r, preparing); err != nil {
		return r, err
	}
	current, err := c.doOwnerWork(ctx, r, deadline, func(operation context.Context) error {
		return c.participant.Prepare(operation, r.Intent, func(receipt Receipt) error {
			return c.recordCheckpoint(r.ID, receipt)
		})
	})
	if current == nil {
		return r, err
	}
	if err != nil || current.Phase == releasing {
		return current, c.abort(ctx, current, err)
	}
	if len(current.Receipts) == 0 {
		return current, c.abort(ctx, current, errors.New("host reboot requires every owner checkpoint receipt"))
	}
	return current, c.setPhase(current, prepared)
}

// Commit each owner's checkpoint before preparing the next owner so a
// coordinator crash cannot discard evidence already obtained.
func (c *Coordinator) recordCheckpoint(id string, receipt Receipt) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	current, err := c.read()
	if err != nil {
		return err
	}
	if current == nil || current.ID != id || (current.Phase != preparing && current.Phase != releasing) {
		return errors.New("host reboot journal changed before checkpoint")
	}
	current.Receipts = append(current.Receipts, receipt)
	return c.write(*current)
}

func (c *Coordinator) dispatch(ctx context.Context, r *record) error {
	if c.participant == nil {
		return ErrUnavailable
	}
	current, err := c.doOwnerWork(ctx, r, r.Deadline, func(operation context.Context) error {
		return c.participant.Verify(operation, r.Intent, r.Receipts)
	})
	if current == nil {
		return err
	}
	if err != nil || current.Phase == releasing {
		return c.abort(ctx, current, err)
	}
	if c.now().Before(current.Due) {
		// Keep the verified fence if the wall clock moved backwards.
		return nil
	}
	dispatchCtx, cancel := context.WithDeadline(ctx, current.Deadline)
	defer cancel()
	if err := dispatchCtx.Err(); err != nil {
		return c.abort(ctx, current, err)
	}
	if err := c.setPhase(current, dispatching); err != nil {
		return err
	}
	now := c.now()
	if now.Before(current.Due) {
		return c.setPhase(current, prepared)
	}
	if !now.Before(current.Deadline) {
		return c.abort(ctx, current, errors.New("host reboot dispatch deadline elapsed"))
	}
	if err := c.power(dispatchCtx); err != nil {
		if errors.Is(err, ErrDispatchNotAttempted) {
			return c.abort(ctx, current, err)
		}
		current.Failure = err.Error()
		return errors.Join(ErrDispatchStarted, err, c.write(*current))
	}
	return c.setPhase(current, awaitingBoot)
}

// doOwnerWork allows cancellation and inspection while a bounded adapter is
// running. Re-read the journal before advancing the operation.
func (c *Coordinator) doOwnerWork(ctx context.Context, r *record, deadline time.Time, run func(context.Context) error) (*record, error) {
	operation, cancel := context.WithDeadline(ctx, deadline)
	c.cancelWork = cancel
	c.mu.Unlock()
	workErr := run(operation)
	contextErr := operation.Err()
	c.mu.Lock()
	c.cancelWork = nil
	cancel()

	current, err := c.read()
	if err != nil {
		return nil, err
	}
	if current == nil || current.ID != r.ID || (current.Phase != r.Phase && current.Phase != releasing) {
		return nil, errors.New("host reboot journal changed during owner operation")
	}
	if current.Phase == releasing {
		return current, nil
	}
	if !c.now().Before(deadline) {
		contextErr = errors.Join(contextErr, errors.New("host reboot window authorization elapsed"))
	}
	return current, errors.Join(workErr, contextErr)
}

func (c *Coordinator) abort(ctx context.Context, r *record, err error) error {
	if err != nil {
		r.Failure = err.Error()
	}
	return errors.Join(err, c.release(ctx, r))
}

func (c *Coordinator) release(ctx context.Context, r *record) error {
	if c.participant == nil {
		return ErrUnavailable
	}
	if r.Phase != releasing {
		if err := c.setPhase(r, releasing); err != nil {
			return err
		}
	}
	recovery, cancel := context.WithTimeout(ctx, 80*time.Second)
	c.mu.Unlock()
	err := c.participant.Release(recovery, r.Intent, c.bootID, r.Receipts)
	cancel()
	c.mu.Lock()
	if err != nil {
		if r.RecoveryFailure != err.Error() {
			r.RecoveryFailure = err.Error()
			err = errors.Join(err, c.write(*r))
		}
		return fmt.Errorf("release host reboot operation %q: %w", r.ID, err)
	}
	r.RecoveryFailure = ""
	return c.finish(r)
}

func (c *Coordinator) check(ctx context.Context) error {
	if c.participant == nil {
		return ErrUnavailable
	}
	readiness, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := c.participant.Check(readiness); err != nil {
		return errors.Join(ErrUnavailable, err)
	}
	return nil
}

func (c *Coordinator) Inspect(ctx context.Context) (Status, error) {
	c.mu.Lock()
	r, err := c.read()
	c.mu.Unlock()
	if err != nil {
		return Status{}, err
	}
	var status Status
	if r != nil {
		status = r.Status
	}
	if err := c.check(ctx); err != nil {
		status.Blocker = err.Error()
	} else {
		status.Configured = true
	}
	switch {
	case status.Phase == dispatching && status.Failure == "":
		status.Failure = "host reboot dispatch outcome is unknown"
	case status.Phase == awaitingBoot && status.BootID == c.bootID && !c.now().Before(status.Deadline):
		status.Failure = "systemd acknowledged dispatch but this boot is still running"
	}
	return status, nil
}

func intentKeys(intent Intent) []string {
	keys := []string{"request:" + intent.ID}
	if intent.DecisionID != "" {
		keys = append(keys, "decision:"+intent.DecisionID)
	}
	return keys
}

func (c *Coordinator) tombstone(key string) string {
	return filepath.Join(filepath.Dir(c.path), fmt.Sprintf("closed-%x", sha256.Sum256([]byte(key))))
}

func (c *Coordinator) finish(r *record) error {
	r.Receipts = nil
	if err := c.setPhase(r, finished); err != nil {
		return err
	}
	return c.rememberClosed(r)
}

func (c *Coordinator) rememberClosed(r *record) error {
	for _, key := range intentKeys(r.Intent) {
		if err := config.WritePrivateFileDurable(c.tombstone(key), []byte(r.ID), 0600, config.PrivatePathPolicy{}); err != nil {
			return err
		}
	}
	return nil
}

func (c *Coordinator) setPhase(r *record, next phase) error {
	r.Phase = next
	return c.write(*r)
}

func (c *Coordinator) read() (*record, error) {
	info, err := os.Lstat(c.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := config.VerifyPrivatePath(c.path, info, config.PrivatePathPolicy{}); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(c.path)
	if err != nil {
		return nil, err
	}
	var r record
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	if r.ID == "" || r.BootID == "" || r.PrepareAt.IsZero() || r.Due.Before(r.PrepareAt) || !r.Deadline.After(r.Due) {
		return nil, errors.New("invalid host reboot journal identity")
	}
	switch r.Phase {
	case scheduled, preparing, releasing, finished:
		return &r, nil
	case prepared, dispatching, awaitingBoot:
		if len(r.Receipts) == 0 {
			return nil, errors.New("host reboot journal lacks owner checkpoint receipts")
		}
		return &r, nil
	default:
		return nil, fmt.Errorf("invalid host reboot phase %q", r.Phase)
	}
}

func (c *Coordinator) write(r record) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return config.WritePrivateFileDurable(c.path, data, 0600, config.PrivatePathPolicy{})
}

func dispatched(p phase) bool {
	return p == dispatching || p == awaitingBoot
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
