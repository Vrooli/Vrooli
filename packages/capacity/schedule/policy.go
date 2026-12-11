package schedule

import (
	"fmt"
	"time"
)

// Defaults. They are deliberately conservative: a caller that constructs a
// Policy with only a Mode gets bounded batches, bounded retries, and a real
// deferral ceiling, not an unbounded loop.
const (
	// DefaultMaxBatch is the largest number of jobs one start may cover.
	DefaultMaxBatch = 32
	// DefaultMaxAttempts is the number of execution attempts before a job fails.
	DefaultMaxAttempts = 5
	// DefaultLeaseTTL is how long a leased job survives without renewal.
	DefaultLeaseTTL = 5 * time.Minute
	// DefaultModelDwell is how long a local model is treated as resident after
	// its last use. Jobs inside the dwell reuse the loaded model.
	DefaultModelDwell = 15 * time.Minute
	// DefaultDeferBase is the first backoff after a failure.
	DefaultDeferBase = 30 * time.Second
	// DefaultDeferCap bounds exponential deferral backoff.
	DefaultDeferCap = 30 * time.Minute
	// DefaultInterval is the recommended tick cadence.
	DefaultInterval = 30 * time.Second

	// bookkeepingTimeout bounds the cancellation-proof write that records a
	// finished job's outcome.
	bookkeepingTimeout = 15 * time.Second
)

// Policy is the scheduler's selection configuration: which jobs go first and
// how much one runner starts in an hour. When a job may start is not policy
// here; Broker.Start decides it from the host's forecast, downtime and room.
// Every zero value has a conservative default except the limits, where zero
// means "no limit".
type Policy struct {
	Mode Mode

	// MaxSecondsPerHour caps run seconds started in a rolling hour.
	MaxSecondsPerHour float64
	// MaxModelLoadsPerHour caps cold model loads in a rolling hour.
	MaxModelLoadsPerHour int
	// MaxJobsPerHour caps jobs started in a rolling hour.
	MaxJobsPerHour int

	// ModelDwell is how long a model stays resident after its last use.
	ModelDwell time.Duration

	// MaxSharePerOwner caps one owner's share of the seconds started in the
	// rolling budget window. Zero means unlimited; otherwise (0, 1].
	MaxSharePerOwner float64

	// DefaultMaxBatch bounds a batch when a job does not set MaxBatch.
	DefaultMaxBatch int
	// DeferBase and DeferCap shape exponential backoff after a failure.
	DeferBase time.Duration
	DeferCap  time.Duration
	// LeaseTTL bounds how long a leased job survives a crashed runner.
	LeaseTTL time.Duration
	// Interval is the cadence used by Scheduler.Run.
	Interval time.Duration
}

// Normalized validates the policy and fills defaults.
func (p Policy) Normalized() (Policy, error) {
	if p.Mode == "" {
		p.Mode = ModeOn
	}
	if !p.Mode.Valid() {
		return Policy{}, fmt.Errorf("%w: unknown mode %q", ErrInvalidPolicy, p.Mode)
	}
	if p.ModelDwell < 0 {
		return Policy{}, fmt.Errorf("%w: model dwell cannot be negative", ErrInvalidPolicy)
	}
	if p.ModelDwell == 0 {
		p.ModelDwell = DefaultModelDwell
	}
	if p.MaxSecondsPerHour < 0 {
		return Policy{}, fmt.Errorf("%w: max seconds per hour cannot be negative", ErrInvalidPolicy)
	}
	if p.MaxModelLoadsPerHour < 0 || p.MaxJobsPerHour < 0 {
		return Policy{}, fmt.Errorf("%w: max loads/jobs per hour cannot be negative", ErrInvalidPolicy)
	}
	if p.MaxSharePerOwner < 0 || p.MaxSharePerOwner > 1 {
		return Policy{}, fmt.Errorf("%w: max owner share must be in (0, 1] or zero for unlimited", ErrInvalidPolicy)
	}
	if p.DefaultMaxBatch <= 0 {
		p.DefaultMaxBatch = DefaultMaxBatch
	}
	if p.DeferBase <= 0 {
		p.DeferBase = DefaultDeferBase
	}
	if p.DeferCap <= 0 {
		p.DeferCap = DefaultDeferCap
	}
	if p.DeferCap < p.DeferBase {
		p.DeferCap = p.DeferBase
	}
	if p.LeaseTTL <= 0 {
		p.LeaseTTL = DefaultLeaseTTL
	}
	if p.Interval <= 0 {
		p.Interval = DefaultInterval
	}
	return p, nil
}

// maxBatchFor returns the batch limit for a group: the smallest positive
// MaxBatch named by its jobs, bounded by the policy default. A job asking for a
// larger batch than the policy allows is clamped, never widened.
func (p Policy) maxBatchFor(jobs []Job) int {
	limit := p.DefaultMaxBatch
	for _, job := range jobs {
		if job.MaxBatch > 0 && job.MaxBatch < limit {
			limit = job.MaxBatch
		}
	}
	if limit <= 0 {
		limit = 1
	}
	return limit
}

// backoff is the deferral delay after the given number of deferrals. It grows
// exponentially from DeferBase and is clamped at DeferCap. There is no jitter:
// a deterministic delay is easier to reason about, and a thundering herd is not
// a concern in a single-host scheduler.
func (p Policy) backoff(deferrals int) time.Duration {
	if deferrals < 1 {
		deferrals = 1
	}
	delay := p.DeferBase
	for i := 1; i < deferrals; i++ {
		delay *= 2
		if delay >= p.DeferCap {
			return p.DeferCap
		}
	}
	if delay > p.DeferCap {
		delay = p.DeferCap
	}
	return delay
}

// ErrInvalidPolicy marks a malformed scheduler policy.
var ErrInvalidPolicy = fmt.Errorf("schedule: invalid policy")
