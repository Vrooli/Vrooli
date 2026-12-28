package schedule

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	capacity "github.com/vrooli/vrooli/packages/capacity"
)

// State is the durable lifecycle position of a job.
//
// queued and deferred are both "waiting" states; a deferred job was returned to
// the queue after an attempt. running means a lease is held and execution is in
// flight. completed, failed and canceled are terminal.
type State string

const (
	// StateQueued is a waiting job that has never been deferred.
	StateQueued State = "queued"
	// StateDeferred is a waiting job returned to the queue after an attempt.
	StateDeferred State = "deferred"
	// StateRunning is a job whose lease is held by a runner.
	StateRunning State = "running"
	// StateCompleted is a job that finished successfully.
	StateCompleted State = "completed"
	// StateFailed is a job that exhausted its attempts or its deadline.
	StateFailed State = "failed"
	// StateCanceled is a job an owner withdrew.
	StateCanceled State = "canceled"
)

// Terminal reports whether no further transition can run the job.
func (s State) Terminal() bool {
	switch s {
	case StateCompleted, StateFailed, StateCanceled:
		return true
	}
	return false
}

// Waiting reports whether the job can still be leased.
func (s State) Waiting() bool { return s == StateQueued || s == StateDeferred }

// Mode selects which waiting work a scheduler may start. Whether a job may
// start now is not a mode: Broker.Start answers it for every job.
type Mode string

const (
	// ModeOff starts nothing.
	ModeOff Mode = "off"
	// ModePassive starts only interactive-tier jobs: work an operator asked
	// for now. Background work waits.
	ModePassive Mode = "passive"
	// ModeOn starts any job the start rule lets start.
	ModeOn Mode = "on"
)

// Valid reports whether the mode is defined.
func (m Mode) Valid() bool {
	switch m {
	case ModeOff, ModePassive, ModeOn:
		return true
	}
	return false
}

// ParseMode converts an operator/config string into a Mode. Empty is on.
func ParseMode(raw string) (Mode, error) {
	mode := Mode(strings.ToLower(strings.TrimSpace(raw)))
	if mode == "" {
		return ModeOn, nil
	}
	if !mode.Valid() {
		return "", fmt.Errorf("schedule: unknown mode %q (want off|passive|on)", raw)
	}
	return mode, nil
}

// Tier is the capacity tier a job runs under. The names are the capacity
// broker's, so nothing is translated.
type Tier string

const (
	// TierInteractive is user-facing live work.
	TierInteractive Tier = "interactive"
	// TierService is resident service work.
	TierService Tier = "service"
	// TierBatch is background work; deferred work defaults here.
	TierBatch Tier = "batch"
)

// Valid reports whether the tier is known.
func (t Tier) Valid() bool {
	switch t {
	case TierInteractive, TierService, TierBatch:
		return true
	}
	return false
}

// rank orders tiers from lowest to highest.
func (t Tier) rank() int {
	switch t {
	case TierInteractive:
		return 3
	case TierService:
		return 2
	default:
		return 1
	}
}

// StartMode is what a person chose for when a job starts. Every mode needs an
// admission grant; none of them skips the check for room.
type StartMode string

const (
	// StartQuiet waits until the hours ahead are expected to be quiet.
	StartQuiet StartMode = "quiet"
	// StartNow does not wait for a quiet spell.
	StartNow StartMode = "now"
	// StartAt starts at NotBefore, quiet or not.
	StartAt StartMode = "at"
)

// Valid reports whether the mode is defined.
func (m StartMode) Valid() bool { return m == StartQuiet || m == StartNow || m == StartAt }

// Prompt reports whether a person chose the moment, which replaces the wait
// for a quiet spell.
func (m StartMode) Prompt() bool { return m == StartNow || m == StartAt }

// AskedByAgent marks work an agent asked for. The host runs it only where its
// person allows agents, checked when it is submitted and when it starts.
const AskedByAgent = "agent"

// Estimate describes the work. Seconds is the submitted run time: the
// fallback for the start rule's forecast window and the seconds budget until
// completed runs of the same kind and owner measure it. Items and Tokens
// describe the work for status.
type Estimate struct {
	Seconds float64 `json:"seconds"`
	Items   int     `json:"items"`
	Tokens  int     `json:"tokens"`
}

// Validate rejects negative costs.
func (e Estimate) Validate() error {
	if e.Seconds < 0 {
		return fmt.Errorf("%w: estimate seconds cannot be negative", ErrInvalidJob)
	}
	if e.Items < 0 || e.Tokens < 0 {
		return fmt.Errorf("%w: estimate items/tokens cannot be negative", ErrInvalidJob)
	}
	return nil
}

// Command is a job's process: argv, working directory and the environment it
// adds to the runner's. Env holds explicit key/values only.
type Command struct {
	Argv []string          `json:"argv"`
	Dir  string            `json:"dir,omitempty"`
	Env  map[string]string `json:"env,omitempty"`
}

func (c *Command) validate() error {
	if c == nil {
		return nil
	}
	if len(c.Argv) == 0 || strings.TrimSpace(c.Argv[0]) == "" {
		return fmt.Errorf("%w: a command needs argv", ErrInvalidJob)
	}
	for key := range c.Env {
		if key == "" || strings.ContainsAny(key, "=\x00") {
			return fmt.Errorf("%w: environment key %q is invalid", ErrInvalidJob, key)
		}
	}
	return nil
}

// Job is one durable unit of deferred work.
//
// ID is the idempotency key and is remembered for good: submitting it again
// returns the first record, also after that job finished, so a producer that
// never heard the answer can send again safely. PayloadRef is an opaque pointer the executor resolves; Checkpoint is
// opaque resumable progress owned by the executor.
type Job struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Owner string `json:"owner"`
	// Series names jobs that are the same work, so completed runs of one
	// measure the next. Empty means the job is measured by nothing but its
	// own estimate.
	Series string `json:"series,omitempty"`
	Tier   Tier   `json:"tier"`
	// Demand is what the job needs from the host while it runs.
	Demand capacity.Demand `json:"demand"`
	// NoReclaim takes only capacity that is already free.
	NoReclaim bool `json:"noReclaim,omitempty"`
	// SelfAdmits says the job takes its own capacity claims once it runs. The
	// queue then asks only whether it may start and holds no claims for it.
	SelfAdmits    bool     `json:"selfAdmits,omitempty"`
	Command       *Command `json:"command,omitempty"`
	ModelAffinity string   `json:"modelAffinity,omitempty"`
	Estimate      Estimate `json:"estimate"`
	Value         float64  `json:"value"`
	// Start is what a person chose; NotBefore is the earliest start under it.
	Start StartMode `json:"start"`
	// AskedByKind (person or agent) and AskedBy say who asked. Empty means the
	// submitter did not say.
	AskedByKind string `json:"askedByKind,omitempty"`
	AskedBy     string `json:"askedBy,omitempty"`
	// LimitSeconds is how long one attempt may run. It is then asked to stop,
	// stopped, and fails with time_limit. Zero means no limit.
	LimitSeconds float64    `json:"limitSeconds,omitempty"`
	NotBefore    time.Time  `json:"notBefore"`
	Deadline     *time.Time `json:"deadline,omitempty"`
	BatchKey     string     `json:"batchKey,omitempty"`
	MaxBatch     int        `json:"maxBatch,omitempty"`
	MaxAttempts  int        `json:"maxAttempts,omitempty"`
	PayloadRef   string     `json:"payloadRef,omitempty"`
	Checkpoint   string     `json:"checkpoint,omitempty"`
	State        State      `json:"state"`
	// Attempts counts the attempts the job has used. A lease expiry and a
	// failure use one; a hold and a capacity refusal by the command do not.
	Attempts  int `json:"attempts"`
	Deferrals int `json:"deferrals"`
	// Hold is why a waiting job did not start on its last try (notDue,
	// downtime, busyAhead, noRoom, error); LastReason words it.
	Hold       string `json:"hold,omitempty"`
	LastReason string `json:"lastReason,omitempty"`

	// FailureKind is why the last attempt failed, and ExitCode how its command
	// ended when it did end by itself.
	FailureKind FailureKind `json:"failureKind,omitempty"`
	ExitCode    *int        `json:"exitCode,omitempty"`
	// Peak is the most the last attempt used. A zero pool was not measured.
	Peak capacity.Demand `json:"peak"`

	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	// StartedAt is the first attempt's start, AttemptStartedAt the latest's.
	StartedAt        *time.Time `json:"startedAt,omitempty"`
	AttemptStartedAt *time.Time `json:"attemptStartedAt,omitempty"`
	FinishedAt       *time.Time `json:"finishedAt,omitempty"`
	LeaseOwner       string     `json:"leaseOwner,omitempty"`
	LeaseExpiresAt   *time.Time `json:"leaseExpiresAt,omitempty"`
	// leases fences admission and execution. Leasing and rescheduling a job
	// advance it even when no attempt is charged.
	leases int
}

// Validate reports whether the job can be submitted.
func (j Job) Validate() error {
	if strings.TrimSpace(j.Kind) == "" {
		return fmt.Errorf("%w: kind is required", ErrInvalidJob)
	}
	if strings.ContainsAny(j.Kind, " \t\n") {
		return fmt.Errorf("%w: kind %q must not contain whitespace", ErrInvalidJob, j.Kind)
	}
	if strings.TrimSpace(j.Owner) == "" {
		return fmt.Errorf("%w: owner is required", ErrInvalidJob)
	}
	if j.Tier != "" && !j.Tier.Valid() {
		return fmt.Errorf("%w: unknown tier %q", ErrInvalidJob, j.Tier)
	}
	if j.Demand.RAMBytes < 0 || j.Demand.CPUMilli < 0 || j.Demand.VRAMBytes < 0 {
		return fmt.Errorf("%w: demand cannot be negative", ErrInvalidJob)
	}
	if j.Demand.RAMBytes == 0 && j.Demand.CPUMilli == 0 && j.Demand.VRAMBytes == 0 {
		// The capacity model never grants an unsized request
		// (unsizedNeverGranted), and the start rule needs a size to ask
		// whether the hours ahead are quiet, self-admitting work included.
		return fmt.Errorf("%w: an unknown size is not zero; name at least one pool (ram, vram or cpu)", ErrInvalidJob)
	}
	if j.Value < 0 {
		return fmt.Errorf("%w: value cannot be negative", ErrInvalidJob)
	}
	if j.Start != "" && !j.Start.Valid() {
		return fmt.Errorf("%w: unknown start %q (want now, quiet or at)", ErrInvalidJob, j.Start)
	}
	if j.Start == StartAt && j.NotBefore.IsZero() {
		return fmt.Errorf("%w: a start at a time needs the time", ErrInvalidJob)
	}
	if !(j.LimitSeconds >= 0) || math.IsInf(j.LimitSeconds, 0) {
		return fmt.Errorf("%w: a time limit cannot be negative", ErrInvalidJob)
	}
	if j.MaxBatch < 0 {
		return fmt.Errorf("%w: max batch cannot be negative", ErrInvalidJob)
	}
	if j.MaxAttempts < 0 {
		return fmt.Errorf("%w: max attempts cannot be negative", ErrInvalidJob)
	}
	if err := j.Estimate.Validate(); err != nil {
		return err
	}
	if err := j.Command.validate(); err != nil {
		return err
	}
	if j.Deadline != nil && !j.Deadline.After(j.NotBefore) {
		return fmt.Errorf("%w: deadline must be after not_before", ErrInvalidJob)
	}
	return nil
}

// normalize fills defaults for a new job. It is applied by Submit, never by
// scanning, so a stored job always round-trips exactly as written.
func (j Job) normalize(now time.Time) (Job, error) {
	if err := j.Validate(); err != nil {
		return Job{}, err
	}
	if strings.TrimSpace(j.ID) == "" {
		j.ID = NewID("job")
	}
	j.Series = strings.TrimSpace(j.Series)
	if j.Tier == "" {
		j.Tier = TierBatch
	}
	if j.Start == "" {
		j.Start = StartQuiet
	}
	if j.Start == StartNow {
		j.NotBefore = now
	}
	if j.Command != nil {
		// A command is a unit of its own: it is admitted and measured alone.
		j.MaxBatch = 1
	}
	if j.MaxAttempts == 0 {
		j.MaxAttempts = DefaultMaxAttempts
	}
	if j.NotBefore.IsZero() {
		j.NotBefore = now
	}
	j.NotBefore = j.NotBefore.UTC()
	if j.Deadline != nil {
		at := j.Deadline.UTC()
		if !at.After(j.NotBefore) {
			return Job{}, fmt.Errorf("%w: deadline must be after not_before", ErrInvalidJob)
		}
		j.Deadline = &at
	}
	j.State = StateQueued
	j.CreatedAt = now
	j.UpdatedAt = now
	return j, nil
}

// Due reports whether the job's NotBefore has arrived at at.
func (j Job) Due(at time.Time) bool { return !j.NotBefore.After(at) }

// Overdue reports whether the job's deadline has passed at at.
func (j Job) Overdue(at time.Time) bool {
	return j.Deadline != nil && !j.Deadline.After(at)
}

// ValueDensity is the selection score of a set of jobs: total declared value per
// estimated second. A zero-second batch is treated as one second so an
// unestimated job still competes instead of dividing by zero.
func ValueDensity(value, seconds float64) float64 {
	if seconds < 1 {
		seconds = 1
	}
	if value < 0 {
		value = 0
	}
	return value / seconds
}

// NewID returns a random, prefixed identifier. Callers may supply their own job
// IDs; this exists so producers do not have to invent an identity scheme.
func NewID(prefix string) string {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%s-%d", prefix, time.Now().UTC().UnixNano())
	}
	return prefix + "-" + hex.EncodeToString(b[:])
}

// ErrInvalidJob marks a structurally invalid job or policy value.
var ErrInvalidJob = errors.New("schedule: invalid job")
