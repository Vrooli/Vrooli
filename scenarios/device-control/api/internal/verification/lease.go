package verification

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/environment"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/settings"
	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
)

// A local configuration can reduce the two database slots or require a
// lease. Only trusted launch settings can authorize a rented worker. Its
// cutoff never comes from a buyer, an order or a mutable inventory response.
type workerPolicy struct {
	limit  int
	cutoff time.Time
	active atomic.Bool
}

var (
	errDraining = errors.New("this worker cannot accept a new check")
	// time.Parse also accepts a single hour digit, commas and fractional
	// precision beyond nanoseconds. Require the launcher's UTC format.
	workerDeadline = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d{1,9})?Z$`)
)

func loadPolicy(env environment.Reader) *workerPolicy {
	cfg, err := settings.Load()
	if err != nil {
		return &workerPolicy{}
	}
	return policyFor(env, cfg, time.Now())
}

func policyFor(env environment.Reader, cfg map[string]any, start time.Time) *workerPolicy {
	local, required := maxConcurrentJobs, false
	if cfg != nil {
		requireLease, ok := cfg["verification_require_lease"].(bool)
		configured, valid := cfg["verification_local_slots"].(float64)
		if !ok || !valid || (configured != 1 && configured != maxConcurrentJobs) {
			return &workerPolicy{}
		}
		local, required = int(configured), requireLease
	}
	slots, hasSlots := env.LookupEnv(contract.WorkerSlotsEnv)
	raw, hasCutoff := env.LookupEnv(contract.WorkerDrainAtEnv)
	if !hasSlots && !hasCutoff && !required {
		return &workerPolicy{limit: local}
	}
	cutoff, err := time.Parse(time.RFC3339Nano, raw)
	if slots != strconv.Itoa(contract.LeasedWorkerSlots) || err != nil || !workerDeadline.MatchString(raw) ||
		!cutoff.After(start) || cutoff.Sub(start) > contract.MaxWorkerLease-contract.WorkerDrainWindow {
		return &workerPolicy{}
	}
	// Keep the monotonic component as well. A slow or adjusted host clock
	// cannot silently extend the lease beyond the original duration.
	return &workerPolicy{limit: contract.LeasedWorkerSlots, cutoff: start.Add(cutoff.Sub(start))}
}

func (p *workerPolicy) slots(now time.Time) int {
	if !p.cutoff.IsZero() && (!now.Before(p.cutoff) || !now.UTC().Before(p.cutoff)) {
		return 0
	}
	return p.limit
}

func (s service) capacity(ctx context.Context, db *sql.DB) contract.Capacity {
	now := time.Now()
	slots := s.policy.slots(now)
	if slots == 0 || db == nil || s.provisioned == nil || !s.provisioned() {
		return contract.Capacity{Status: contract.Unavailable}
	}
	c := admissionCapacity(ctx, db, now, slots)
	if s.policy.active.Load() && c.Status == contract.Ready {
		c.Status, c.Available = contract.Busy, 0
	}
	if s.policy.slots(time.Now()) == 0 {
		return contract.Capacity{Status: contract.Unavailable}
	}
	return c
}

// SQLite claims remain the durable admission boundary. Also enforce the
// physical rental limit across separately routed pools in this worker.
func (p *workerPolicy) acquire(now time.Time) (func(), error) {
	if p.slots(now) == 0 {
		return nil, errDraining
	}
	if p.cutoff.IsZero() {
		return func() {}, nil
	}
	if !p.active.CompareAndSwap(false, true) {
		return nil, errBusy
	}
	return func() { p.active.Store(false) }, nil
}
