// Package admission acquires and settles the host capacity a transformation
// job needs.
//
// It admits in-process through packages/capacity: one Broker.Admit grants the
// plan's VRAM, RAM, and CPU together or not at all, and Broker.ReserveDiskJob
// reserves the plan's write paths. Both record this process as their holder,
// so the trainer's GPU use is attributed to the job and the claims are
// released if the process dies.
//
// Admission is optional. The default `jobs run` path remains manual: an
// operator admits externally, then runs. `--admit` uses this package and
// records the resulting lease receipt on the job.
package admission

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/packages/capacity"
	"github.com/vrooli/vrooli/packages/modelvariant"
)

const (
	// DefaultPriority keeps training behind interactive and service work. It is
	// the capacity tier of the claims.
	DefaultPriority = "batch"
	// defaultCPUMilli stands in when a plan names RAM but no CPU. GPU transforms
	// need host memory and a small dataloader loop, not four dedicated cores.
	// Two cores avoids a spurious admission refusal on a host whose CPU is
	// shared with interactive work.
	defaultCPUMilli = 2000
)

// Options controls one admission.
type Options struct {
	// Broker admits the work. Nil opens the host broker, which Settle closes;
	// tests pass a broker over a ledger of their own.
	Broker *capacity.Broker
	// HeartbeatInterval overrides the renewal cadence (tests). Zero uses the
	// capacity package's cadence, which tolerates a slow ledger call.
	HeartbeatInterval time.Duration
	// AllowReclaim lets the grant step idle claims of lower tiers down.
	// Without it only capacity that is already free is taken.
	AllowReclaim bool
	Now          func() time.Time
	// DiskJobID scopes the disk reservation. A resumed attempt must use a new
	// id because the capacity ledger keeps completed rows under the original
	// owner/job key. Empty means the plan's job id.
	DiskJobID string
}

// ClaimPin is one exact claim the grant holds.
type ClaimPin struct {
	ClaimID      string `json:"claim_id"`
	Generation   int64  `json:"generation"`
	OwnerID      string `json:"owner_id"`
	ResourceKind string `json:"resource_kind"`
	AmountBytes  int64  `json:"amount_bytes"`
	Status       string `json:"status"`
}

// DiskPin is the disk reservation and its durable receipt identity.
type DiskPin struct {
	ID      string                  `json:"id"`
	OwnerID string                  `json:"owner_id"`
	JobID   string                  `json:"job_id"`
	Status  string                  `json:"status"`
	Paths   []modelvariant.DiskPath `json:"paths"`
}

// Receipt is the admission evidence recorded on the job.
type Receipt struct {
	Schema     string     `json:"schema"`
	OwnerID    string     `json:"owner_id"`
	JobID      string     `json:"job_id"`
	Priority   string     `json:"priority"`
	Claims     []ClaimPin `json:"claims"`
	Disk       *DiskPin   `json:"disk,omitempty"`
	AcquiredAt time.Time  `json:"acquired_at"`
	TTLSeconds int        `json:"ttl_seconds"`
	Note       string     `json:"note"`
}

// UnavailableError reports an evaluated capacity refusal. It is distinct from a
// transport or cleanup failure so a scheduler can retry it.
type UnavailableError struct {
	Reason string
	cause  error
}

func (e *UnavailableError) Error() string {
	return "capacity admission refused: " + e.Reason
}

// Unwrap exposes the capacity package's refusal (for example
// capacity.ErrDiskAdmissionDenied) when there is one.
func (e *UnavailableError) Unwrap() error { return e.cause }

// Lease is one job's admitted capacity: the claims, the disk reservation, and
// the broker connection they were taken on.
type Lease struct {
	mu        sync.Mutex
	opts      Options
	plan      modelvariant.Plan
	claims    capacity.RenewableLease
	disk      capacity.DiskJobLease
	closeFn   func() error
	receipt   Receipt
	stop      func()
	settled   bool
	settleErr error
}

// Acquire admits the plan's VRAM, RAM, and CPU in one grant, then reserves its
// disk paths. A refusal of either returns *UnavailableError and leaves nothing
// held: if the disk is refused the capacity lease is released first.
func Acquire(ctx context.Context, plan modelvariant.Plan, opts Options) (*Lease, error) {
	if opts.Now == nil {
		opts.Now = func() time.Time { return time.Now().UTC() }
	}
	if plan.Capacity.RAMPeakBytes <= 0 && plan.Capacity.VRAMPeakBytes <= 0 && plan.Capacity.CPUMilli <= 0 && len(plan.Capacity.DiskPaths) == 0 {
		return nil, errors.New("plan declares no capacity to admit")
	}
	owner := OwnerID(plan)
	work := Work(plan, opts.AllowReclaim)

	l := &Lease{opts: opts, plan: plan, closeFn: func() error { return nil }}
	broker := opts.Broker
	if broker == nil {
		opened, err := capacity.NewBroker(ctx, "")
		if err != nil {
			return nil, fmt.Errorf("open capacity broker: %w", err)
		}
		broker, l.closeFn = opened, opened.Close
	}
	fail := func(err error) (*Lease, error) {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 45*time.Second)
		defer cancel()
		errs := []error{err}
		if l.claims != nil {
			if releaseErr := l.claims.Release(cleanup); releaseErr != nil {
				errs = append(errs, fmt.Errorf("release capacity claims: %w", releaseErr))
			}
		}
		if closeErr := l.closeFn(); closeErr != nil {
			errs = append(errs, closeErr)
		}
		return nil, errors.Join(errs...)
	}

	if work.Demand != (capacity.Demand{}) {
		lease, verdict, err := broker.Admit(ctx, work)
		if err != nil {
			return fail(fmt.Errorf("admit capacity: %w", err))
		}
		if lease == nil {
			reason := strings.TrimSpace(verdict.Reason)
			if reason == "" {
				reason = "the capacity owner returned no grant"
			}
			return fail(&UnavailableError{Reason: reason})
		}
		l.claims = lease
	}

	receipt := Receipt{
		Schema: "model-forge.admission-receipt/v1", OwnerID: owner, JobID: plan.JobID,
		Priority: DefaultPriority, Claims: claimPins(l.claims, owner), AcquiredAt: opts.Now().UTC(),
		TTLSeconds: int(3 * capacity.RecommendedLeaseHeartbeatInterval() / time.Second),
		Note:       "Exact owner-scoped claims acquired in-process through the capacity broker; model-forge does not implement a second admission policy.",
	}
	if len(plan.Capacity.DiskPaths) > 0 {
		diskJobID := strings.TrimSpace(opts.DiskJobID)
		if diskJobID == "" {
			diskJobID = plan.JobID
		}
		request := capacity.DiskJobRequest{OwnerID: owner, JobID: diskJobID}
		for _, path := range plan.Capacity.DiskPaths {
			request.Paths = append(request.Paths, capacity.DiskJobPath{Path: path.Path, Role: path.Role, PeakBytes: path.PeakBytes})
		}
		disk, err := broker.ReserveDiskJob(ctx, request)
		if err != nil {
			if errors.Is(err, capacity.ErrDiskAdmissionDenied) {
				return fail(&UnavailableError{Reason: "disk: " + err.Error(), cause: err})
			}
			return fail(fmt.Errorf("reserve disk: %w", err))
		}
		l.disk = disk
		reservation := disk.Reservation()
		receipt.Disk = &DiskPin{
			ID: reservation.ID, OwnerID: reservation.OwnerID, JobID: reservation.JobID, Status: reservation.Status,
			Paths: append([]modelvariant.DiskPath(nil), plan.Capacity.DiskPaths...),
		}
	}
	l.receipt = receipt
	return l, nil
}

// OwnerID is the ledger owner of a job's claims and disk reservation.
func OwnerID(plan modelvariant.Plan) string { return "model-forge:" + plan.JobID }

// Work is what the plan asks the host to admit: its demand, as a batch job, and
// whether it may step idle claims down to get it.
func Work(plan modelvariant.Plan, allowReclaim bool) capacity.Work {
	return capacity.Work{OwnerID: OwnerID(plan), Tier: DefaultPriority, Demand: Demand(plan), NoReclaim: !allowReclaim}
}

// Demand is the capacity the plan asks of the host. CPU defaults to two cores
// when the plan names RAM but no CPU.
func Demand(plan modelvariant.Plan) capacity.Demand {
	demand := capacity.Demand{
		RAMBytes: max(plan.Capacity.RAMPeakBytes, 0), VRAMBytes: max(plan.Capacity.VRAMPeakBytes, 0), CPUMilli: max(plan.Capacity.CPUMilli, 0),
	}
	if demand.CPUMilli == 0 && demand.RAMBytes > 0 {
		demand.CPUMilli = defaultCPUMilli
	}
	return demand
}

// claimPins reads the claims a lease holds. A lease that cannot list them
// yields none; the receipt then records the disk reservation alone.
func claimPins(lease capacity.RenewableLease, owner string) []ClaimPin {
	claimed, ok := lease.(capacity.ClaimedLease)
	if !ok {
		return []ClaimPin{}
	}
	refs := claimed.Claims()
	pins := make([]ClaimPin, 0, len(refs))
	for _, ref := range refs {
		pins = append(pins, ClaimPin{
			ClaimID: ref.ID, Generation: ref.Generation, OwnerID: owner,
			ResourceKind: ref.ResourceKind, AmountBytes: ref.AmountBytes, Status: "granted",
		})
	}
	return pins
}

// Receipt returns a copy of the admission evidence.
func (l *Lease) Receipt() Receipt {
	l.mu.Lock()
	defer l.mu.Unlock()
	receipt := l.receipt
	receipt.Claims = append([]ClaimPin(nil), l.receipt.Claims...)
	if l.receipt.Disk != nil {
		disk := *l.receipt.Disk
		disk.Paths = append([]modelvariant.DiskPath(nil), l.receipt.Disk.Paths...)
		receipt.Disk = &disk
	}
	return receipt
}

// WriteReceipt persists the admission evidence.
func (l *Lease) WriteReceipt(path string) error {
	return writeJSON(path, l.Receipt())
}

// held renews the claims and the disk lease together, so one renewal loop
// covers both and the loss of either is the loss of admission.
type held struct {
	claims capacity.RenewableLease
	disk   capacity.DiskJobLease
}

func (h held) Heartbeat(ctx context.Context) error {
	if h.claims != nil {
		if err := h.claims.Heartbeat(ctx); err != nil {
			return err
		}
	}
	if h.disk != nil {
		if err := h.disk.Heartbeat(ctx); err != nil {
			return fmt.Errorf("renew disk lease: %w", err)
		}
	}
	return nil
}

// Release is never called: Settle owns release because the disk lease is
// completed, not released, and only after its paths are sampled.
func (h held) Release(context.Context) error { return nil }

// Maintain renews every claim and the disk lease until ctx ends or stop is
// called. A renewal failure invokes onLoss, which should cancel the engine
// context: capacity loss is admission loss.
func (l *Lease) Maintain(ctx context.Context, onLoss func(error)) (stop func()) {
	renewing := held{claims: l.claims, disk: l.disk}
	var scope *capacity.Scope
	if l.opts.HeartbeatInterval > 0 {
		scope = capacity.MaintainWithInterval(ctx, renewing, l.opts.HeartbeatInterval)
	} else {
		scope = capacity.Maintain(ctx, renewing)
	}
	stopCh := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-scope.Context().Done():
			if err := scope.Lost(); err != nil {
				onLoss(err)
			}
		case <-stopCh:
		}
	}()
	var once sync.Once
	stop = func() {
		once.Do(func() {
			close(stopCh)
			scope.StopRenew()
			<-done
		})
	}
	l.mu.Lock()
	l.stop = stop
	l.mu.Unlock()
	return stop
}

// Settle samples the declared output paths, completes the disk lease with
// cleanup verified, releases every claim, and closes the broker. It is
// idempotent and safe to call on success or failure.
func (l *Lease) Settle(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.settled {
		return l.settleErr
	}
	if l.stop != nil {
		l.stop()
	}
	errs := make([]error, 0)
	if l.disk != nil {
		for _, path := range l.receipt.Disk.Paths {
			bytes, err := pathBytes(path.Path)
			if err != nil {
				errs = append(errs, fmt.Errorf("measure disk path %s: %w", path.Path, err))
				continue
			}
			if _, err := l.disk.SamplePath(ctx, path.Path, bytes, 0); err != nil {
				errs = append(errs, fmt.Errorf("sample disk path %s: %w", path.Path, err))
			}
		}
		if completed, err := l.disk.Complete(ctx); err != nil {
			errs = append(errs, fmt.Errorf("complete disk lease: %w", err))
		} else {
			l.receipt.Disk.Status = completed.Status
		}
	}
	if l.claims != nil {
		if err := l.claims.Release(ctx); err != nil {
			errs = append(errs, fmt.Errorf("release capacity claims: %w", err))
		}
	}
	if err := l.closeFn(); err != nil {
		errs = append(errs, fmt.Errorf("close capacity broker: %w", err))
	}
	l.settled = true
	l.settleErr = errors.Join(errs...)
	return l.settleErr
}

func pathBytes(path string) (int64, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return 0, nil
	}
	if info.Mode().IsRegular() {
		return info.Size(), nil
	}
	if !info.IsDir() {
		return 0, nil
	}
	var total int64
	err = filepath.WalkDir(path, func(candidate string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !entry.Type().IsRegular() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		return nil
	})
	return total, err
}

func writeJSON(path string, value any) error {
	body, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	body = append(body, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, ".admission-*.tmp")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(body); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(tempPath, path)
}

// Forecast is what the host would do with the job if it were queued now.
type Forecast struct {
	Owner  string
	Demand capacity.Demand
	Disk   []modelvariant.DiskPath
	// Run is the run time the decision assumed. Zero means it is unknown, and
	// then there is no decision: the start rule weighs the hours the run
	// touches, so an unknown run time is not zero.
	Run time.Duration
	// Start is the host's answer for a job started now: it may run, or the
	// hold (notDue, downtime, busyAhead, noRoom) and why.
	Start capacity.Start
}

// Decided reports whether the host weighed the job.
func (f Forecast) Decided() bool { return f.Run > 0 }

// Check asks the host, without claiming anything, what the queue would do with
// the plan now. The queue's command takes its own claims and may step idle
// model servers down, so the question is asked with reclaim allowed. A nil
// broker opens the host broker for the question and closes it.
func Check(ctx context.Context, plan modelvariant.Plan, run time.Duration, broker *capacity.Broker) (Forecast, error) {
	return CheckTiming(ctx, plan, run, broker, false)
}

// CheckTiming applies the same timing choice as the submitted queue job.
// A requested immediate start still requires admission and respects downtime.
func CheckTiming(ctx context.Context, plan modelvariant.Plan, run time.Duration, broker *capacity.Broker, startNow bool) (Forecast, error) {
	work := Work(plan, true)
	forecast := Forecast{Owner: work.OwnerID, Demand: work.Demand, Disk: append([]modelvariant.DiskPath(nil), plan.Capacity.DiskPaths...), Run: max(run, 0)}
	if !forecast.Decided() {
		return forecast, nil
	}
	if work.Demand == (capacity.Demand{}) {
		forecast.Start = capacity.Start{Run: true, Reason: "the plan asks for no CPU, RAM, or VRAM"}
		return forecast, nil
	}
	if broker == nil {
		opened, err := capacity.NewBroker(ctx, "")
		if err != nil {
			return forecast, fmt.Errorf("open capacity broker: %w", err)
		}
		defer opened.Close()
		broker = opened
	}
	_, start, err := broker.Start(ctx, capacity.Deferred{Work: work, Run: run, Prompt: startNow}, false)
	if err != nil {
		return forecast, fmt.Errorf("ask the host for a start: %w", err)
	}
	forecast.Start = start
	return forecast, nil
}
