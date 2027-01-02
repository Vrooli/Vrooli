// Package capacity owns image-tools' share of the host resource ledger: GPU,
// RAM, CPU and disk claims are acquired, renewed and released here, independent
// of what is being executed. The inference engine, the model installer and the
// shared CPU job scheduler all admit through this one boundary, so a claim made
// by one cannot be invisible to the others.
package capacity

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"sync"
	"time"

	"image-tools/internal/backends"
	"image-tools/internal/capabilities"
	"image-tools/internal/jobs"

	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
)

// GPUFor binds accounting and execution to the same freshly observed
// physical device. Backends without device selection retain their qualified
// single-GPU path with UUID accounting; unidentified hardware requires explicit
// qualification rather than silently claiming a different device.
func GPUFor(host capabilities.Host, bytes int64, provider backends.Provider) (capabilities.GPU, error) {
	binder, canBind := provider.(interface{ SupportsGPUUUID() bool })
	canBind = canBind && binder.SupportsGPUUUID()
	return GPUForBinding(host, bytes, func(g capabilities.GPU) bool {
		return canBind || (len(host.GPUs) == 1 && g.Index == 0)
	})
}

// GPUForBinding selects the largest free device among those the runtime can
// bind. The broker makes the final capacity decision against live claims.
func GPUForBinding(host capabilities.Host, bytes int64, bindable func(capabilities.GPU) bool) (capabilities.GPU, error) {
	gpus := GPUCandidates(host, bytes, bindable)
	if len(gpus) == 0 {
		return capabilities.GPU{}, fmt.Errorf("capacity: no GPU with known capacity and a supported physical-device binding; use a CPU-capable backend or qualify device selection")
	}
	return gpus[0], nil
}

// GPUCandidates ranks bindable physical devices by observed free memory.
// Capacity may differ from observation because of the broker's reservations.
func GPUCandidates(host capabilities.Host, bytes int64, bindable func(capabilities.GPU) bool) []capabilities.GPU {
	var candidates []capabilities.GPU
	for _, gpu := range host.GPUs {
		if gpu.UUID != "" && gpu.VRAMKnown() && gpu.VRAMBytes >= uint64(bytes) && bindable(gpu) {
			candidates = append(candidates, gpu)
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		left, right := candidates[i], candidates[j]
		leftFree, _ := left.VRAMFreeBytes()
		rightFree, _ := right.VRAMFreeBytes()
		if leftFree == rightFree {
			return left.Index < right.Index
		}
		return leftFree > rightFree
	})
	return candidates
}

// Lease retains the admitted ledger lease along with diagnostics.
// Only an explicit valid denial permits a CPU fallback; ledger and cleanup
// failures are errors and must never start unadmitted GPU work.
type Lease struct {
	ClaimID       string
	DegradeToCPU  bool
	ReclaimFailed bool
	Warnings      []string
	Refusal       string
	// Budget is the driver's measured occupancy and the ledger's promises
	// immediately before this GPU decision. A sensing failure can omit it.
	Budget *sharedcapacity.PoolBudget
	native sharedcapacity.RenewableLease
}

type ClaimOptions struct {
	Priority     string
	AllowReclaim bool
	GPUUUID      string
}

// Broker is the engine seam. LedgerBroker admits through the host ledger in
// process; the shared package owns device validation and the claim's holder.
type Broker interface {
	Claim(context.Context, string, int64, ClaimOptions) (Lease, error)
	Release(context.Context, Lease) error
	Heartbeat(context.Context, Lease) (Lease, error)
}

// memoryLease lets a warm worker retain a GPU claim using the same
// cancellation-safe lease-group lifecycle as its RAM and model-file claims.
type memoryLease struct {
	mu     sync.Mutex
	broker Broker
	lease  Lease
}

func (l *memoryLease) Heartbeat(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	updated, err := l.broker.Heartbeat(ctx, l.lease)
	if err == nil {
		l.lease = updated
	}
	return err
}

func (l *memoryLease) Release(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.broker.Release(ctx, l.lease)
}

// ActivityBroker is the optional Broker capability for reporting a claim's
// idleness. The broker never infers it: a claim nobody reports on reads idle
// while its job runs, which makes it reclaimable by higher-priority work.
type ActivityBroker interface {
	Activity(ctx context.Context, lease Lease, active bool) error
}

// ActivityLease is the renewal-surface counterpart: a lease whose owner can say
// whether it is serving work.
type ActivityLease = sharedcapacity.ActivityReporter

// ReportActivity reports a GPU claim active or idle through broker, which must
// support it. A broker that does not (a test double, an advisory broker) is not
// an error: there is nothing to report to.
func ReportActivity(ctx context.Context, broker Broker, lease Lease, active bool) error {
	reporter, ok := broker.(ActivityBroker)
	if !ok || lease.ClaimID == "" {
		return nil
	}
	return reporter.Activity(ctx, lease, active)
}

func (l *memoryLease) ReportActivity(ctx context.Context, active bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return ReportActivity(ctx, l.broker, l.lease, active)
}

func (l *localMemoryLease) ReportActivity(ctx context.Context, active bool) error {
	if reporter, ok := l.RenewableLease.(ActivityLease); ok {
		return reporter.ReportActivity(ctx, active)
	}
	return nil
}

// LedgerBroker admits this scenario's GPU, disk and adoption work through one
// lazily opened connection to the host ledger. Close it at shutdown.
type LedgerBroker struct{ Host *sharedcapacity.HostBroker }

// NewLedgerBroker shares host's ledger connection.
func NewLedgerBroker(host *sharedcapacity.HostBroker) *LedgerBroker {
	return &LedgerBroker{Host: host}
}

func (b *LedgerBroker) ledger(ctx context.Context) (*sharedcapacity.Broker, error) {
	if b == nil || b.Host == nil {
		return nil, errors.New("capacity: no host ledger connection")
	}
	return b.Host.Broker(ctx)
}

// Close releases the ledger connection.
func (b *LedgerBroker) Close() error {
	if b == nil || b.Host == nil {
		return nil
	}
	return b.Host.Close()
}

// Activity reports the exact claim active or idle.
func (b *LedgerBroker) Activity(ctx context.Context, lease Lease, active bool) error {
	reporter, ok := lease.native.(ActivityLease)
	if !ok {
		return fmt.Errorf("capacity activity %s: no owned GPU lease", lease.ClaimID)
	}
	return reporter.ReportActivity(ctx, active)
}

// Claim admits VRAM on the device named by opts.GPUUUID. A refusal returns a
// CPU-degrade lease carrying the verdict's reason; an admission error returns
// the error.
func (b *LedgerBroker) Claim(ctx context.Context, ownerID string, preferredBytes int64, opts ClaimOptions) (Lease, error) {
	broker, err := b.ledger(ctx)
	if err != nil {
		return Lease{}, err
	}
	if opts.AllowReclaim {
		report := jobs.AdmissionProgress(ctx)
		ctx = sharedcapacity.WithReclaimProgress(ctx, func() {
			report(0, "Requesting GPU memory from idle services")
		})
	}
	lease, verdict, err := broker.Admit(ctx, sharedcapacity.Work{
		OwnerID: ownerID, Tier: normalizeCapacityPriority(opts.Priority), NoReclaim: !opts.AllowReclaim,
		Demand: sharedcapacity.Demand{VRAMBytes: preferredBytes, GPUUUID: opts.GPUUUID},
	})
	if err != nil {
		return Lease{}, err
	}
	result := Lease{native: lease, Refusal: verdict.Refusal}
	if len(verdict.Budgets) == 1 {
		result.Budget = &verdict.Budgets[0]
	}
	if lease == nil {
		result.DegradeToCPU = true
		// A denied enforced handoff retains its required reclaim amount.
		// The model's ordinary shortfall and queue verdicts do not.
		result.ReclaimFailed = verdict.Kind == "deny" && verdict.ReclaimBytes > 0
		result.Warnings = []string{verdict.Reason}
		return result, nil
	}
	if claimed, ok := lease.(sharedcapacity.ClaimedLease); ok {
		claims := claimed.Claims()
		if len(claims) == 1 && claims[0].ID != "" && claims[0].ResourceKind == "vram" && claims[0].AmountBytes == preferredBytes {
			result.ClaimID = claims[0].ID
			return result, nil
		}
	}
	return Lease{}, errors.Join(fmt.Errorf("capacity: GPU admission for %s did not return exactly one matching claim", ownerID), lease.Release(context.WithoutCancel(ctx)))
}

func (b *LedgerBroker) Heartbeat(ctx context.Context, lease Lease) (Lease, error) {
	if lease.native == nil {
		return lease, fmt.Errorf("capacity heartbeat: no owned GPU lease")
	}
	if err := lease.native.Heartbeat(ctx); err != nil {
		return lease, err
	}
	return lease, nil
}

func (b *LedgerBroker) Release(ctx context.Context, lease Lease) error {
	if lease.native == nil {
		if lease.ClaimID == "" {
			return nil
		}
		return fmt.Errorf("capacity release %s: no owned GPU lease", lease.ClaimID)
	}
	return lease.native.Release(ctx)
}

// KeepAlive shares the job cancellation path with renewal failure. Stop
// and join renewal before releasing the claim so no late heartbeat can race it.
func KeepAlive(ctx context.Context, broker Broker, lease Lease, interval time.Duration) (context.Context, func()) {
	return keepLeaseAlive(ctx, "GPU", func(beatCtx context.Context) error {
		updated, err := broker.Heartbeat(beatCtx, lease)
		if err == nil {
			lease = updated
		}
		return err
	}, interval)
}

type heartbeatLease struct{ beat func(context.Context) error }

func (l heartbeatLease) Heartbeat(ctx context.Context) error { return l.beat(ctx) }
func (heartbeatLease) Release(context.Context) error         { return nil }

func keepLeaseAlive(ctx context.Context, kind string, heartbeat func(context.Context) error, interval time.Duration) (context.Context, func()) {
	scope := sharedcapacity.MaintainWithInterval(ctx, heartbeatLease{beat: func(ctx context.Context) error {
		if err := heartbeat(ctx); err != nil {
			return fmt.Errorf("%s capacity renewal: %w", kind, err)
		}
		return nil
	}}, interval)
	return scope.Context(), func() { _ = scope.Release(context.WithoutCancel(ctx)) }
}

// MemoryLease stays live until inference and any resident worker have stopped.
// Production uses the shared broker; tests inject admission without host writes.
type MemoryLease interface {
	Heartbeat(context.Context) error
	Release(context.Context) error
}

type MemoryAdmission func(context.Context, string, int64) (MemoryLease, error)

// DiskAdmission reserves the full estimated peak for one destination path.
// Owners heartbeat throughout work and release every returned lease on all exits.
// DiskFloor reads the host floor the ledger applied, to explain a denial.
type DiskAdmission interface {
	ReserveDiskJob(context.Context, sharedcapacity.DiskJobRequest) (sharedcapacity.DiskJobLease, error)
	DiskFloor(context.Context) (int64, error)
}

// DiskFloor reads the host disk floor from the shared ledger.
func (b *LedgerBroker) DiskFloor(ctx context.Context) (int64, error) {
	broker, err := b.ledger(ctx)
	if err != nil {
		return 0, fmt.Errorf("open shared disk capacity broker: %w", err)
	}
	return broker.DiskFloor(ctx)
}

func (b *LedgerBroker) ReserveDiskJob(ctx context.Context, request sharedcapacity.DiskJobRequest) (sharedcapacity.DiskJobLease, error) {
	broker, err := b.ledger(ctx)
	if err != nil {
		return nil, fmt.Errorf("open shared disk capacity broker: %w", err)
	}
	return broker.ReserveDiskJob(ctx, request)
}

// SupersedeDiskJobs closes every active lease of the owner whose job key
// ownsKey accepts and whose producer has exited. Each is reattached to this
// process (the ledger refuses while the recorded producer still runs) and then
// completed, so the reservation moves to the new attempt instead of being
// counted twice until the heartbeat lapses. It returns how many it closed.
func (b *LedgerBroker) SupersedeDiskJobs(ctx context.Context, ownerID string, ownsKey func(string) bool) (int, error) {
	if ownsKey == nil {
		return 0, errors.New("supersede disk jobs requires a job key matcher")
	}
	broker, err := b.ledger(ctx)
	if err != nil {
		return 0, fmt.Errorf("open shared disk capacity broker: %w", err)
	}
	return supersedeDiskJobs(ctx, broker, ownerID, ownsKey)
}

// diskJobLedger is the part of the shared broker that superseding needs.
type diskJobLedger interface {
	ListDiskJobs(ctx context.Context, ownerID string, activeOnly bool) ([]sharedcapacity.DiskJobReceipt, error)
	ReattachDiskJob(ctx context.Context, ownerID, jobID, leaseID string) (sharedcapacity.DiskJobLease, error)
}

func supersedeDiskJobs(ctx context.Context, ledger diskJobLedger, ownerID string, ownsKey func(string) bool) (int, error) {
	active, err := ledger.ListDiskJobs(ctx, ownerID, true)
	if err != nil {
		return 0, fmt.Errorf("list active disk jobs: %w", err)
	}
	var errs []error
	closed := 0
	for _, receipt := range active {
		if !ownsKey(receipt.JobID) {
			continue
		}
		lease, err := ledger.ReattachDiskJob(ctx, ownerID, receipt.JobID, receipt.ID)
		if err != nil {
			// A producer that is still running owns its lease; leave it.
			errs = append(errs, fmt.Errorf("reattach disk job %s: %w", receipt.ID, err))
			continue
		}
		if _, err := lease.Complete(ctx); err != nil {
			errs = append(errs, fmt.Errorf("complete superseded disk job %s: %w", receipt.ID, err))
			continue
		}
		closed++
	}
	return closed, errors.Join(errs...)
}

type localMemoryLease struct {
	sharedcapacity.RenewableLease
	broker *sharedcapacity.Broker
}

// ShrinkRAM preserves the broker's claim identity and heartbeat generation.
func (l *localMemoryLease) ShrinkRAM(ctx context.Context, bytes int64) error {
	shrink, ok := l.RenewableLease.(sharedcapacity.RAMShrinker)
	if !ok {
		return errors.New("RAM lease does not support shrinking")
	}
	return shrink.ShrinkRAM(ctx, bytes)
}

func (l *localMemoryLease) Release(ctx context.Context) error {
	if err := l.RenewableLease.Release(ctx); err != nil {
		return err
	}
	return l.broker.Close()
}

// AcquireLocalRAM admits the declared host memory independently of GPU tier.
// It never reclaims another owner's resident models or invokes a paid fallback.
func AcquireLocalRAM(ctx context.Context, owner string, bytes int64) (MemoryLease, error) {
	return acquireLocalResources(ctx, owner, bytes, 0)
}

// AcquireLocalCPU reserves millicores using the same cross-process broker.
func AcquireLocalCPU(ctx context.Context, owner string, milli int64) (MemoryLease, error) {
	return acquireLocalResources(ctx, owner, 0, milli)
}

func acquireLocalResources(ctx context.Context, owner string, bytes, cpuMilli int64) (MemoryLease, error) {
	broker, err := sharedcapacity.NewBroker(ctx, "")
	if err != nil {
		return nil, fmt.Errorf("open RAM capacity broker: %w", err)
	}
	lease, verdict, err := broker.Admit(ctx, sharedcapacity.Work{OwnerID: owner, Tier: capacityPriority(ctx), Demand: sharedcapacity.Demand{RAMBytes: bytes, CPUMilli: cpuMilli}, NoReclaim: true})
	if err != nil || lease == nil {
		closeErr := broker.Close()
		if err == nil && closeErr == nil && verdict.Kind != "grant" {
			return nil, localCapacityRefusal(verdict)
		}
		return nil, errors.Join(fmt.Errorf("local capacity admission %s: %s", verdict.Kind, verdict.Reason), err, closeErr)
	}
	return &localMemoryLease{RenewableLease: lease, broker: broker}, nil
}

func localCapacityRefusal(v sharedcapacity.Verdict) error {
	if len(v.Budgets) == 1 && (v.Refusal == "insufficient" || v.Kind == "queue" && v.Refusal == "") {
		b := v.Budgets[0]
		if b.Free >= 0 && b.Requested > b.Free {
			switch b.Pool {
			case "cpu":
				return jobs.CapacityWait{Shortfall: &jobs.Shortfall{Pool: "cpu", Requested: b.Requested, Available: b.Free}, Reason: fmt.Sprintf("Waiting for %.2f CPU cores. %.2f available after reservations.", float64(b.Requested)/1000, float64(b.Free)/1000)}
			case "ram":
				return jobs.CapacityWait{Shortfall: &jobs.Shortfall{Pool: "ram", Requested: b.Requested, Available: b.Free}, Reason: fmt.Sprintf("Waiting for %.2f GiB of system memory. %d MiB available after reservations.", float64(b.Requested)/(1<<30), b.Free>>20)}
			}
		}
	}
	return fmt.Errorf("%w: %s capacity admission: %s", jobs.ErrCapacityBusy, v.Kind, v.Reason)
}

// NewMemoryLease adapts a broker lease into the renewal surface the engine's
// lease group holds. A warm worker uses it to retain a GPU claim across idle
// periods, so the claim's lifetime follows model residency rather than the job.
func NewMemoryLease(broker Broker, lease Lease) MemoryLease {
	return &memoryLease{broker: broker, lease: lease}
}

type priorityKey struct{}
type resourceFloorKey struct{}

// WithResourceFloor composes a minimum for a later, single resource admission.
// It does not acquire capacity; the owner must still obtain and hold a lease.
func WithResourceFloor(ctx context.Context, ramBytes, cpuMilli int64) context.Context {
	previous, _ := ctx.Value(resourceFloorKey{}).([2]int64)
	return context.WithValue(ctx, resourceFloorKey{}, [2]int64{max(previous[0], ramBytes), max(previous[1], cpuMilli)})
}

// ApplyResourceFloor raises a request to the floors carried by its context.
func ApplyResourceFloor(ctx context.Context, ramBytes, cpuMilli int64) (int64, int64) {
	floor, _ := ctx.Value(resourceFloorKey{}).([2]int64)
	return max(ramBytes, floor[0]), max(cpuMilli, floor[1])
}

// WithPriority carries the job's admission priority to the broker. It is
// exported because the inference engine and the CPU scheduler both set it
// before admitting.
func WithPriority(ctx context.Context, priority string) context.Context {
	return context.WithValue(ctx, priorityKey{}, priority)
}

func capacityPriority(ctx context.Context) string {
	priority, _ := ctx.Value(priorityKey{}).(string)
	return normalizeCapacityPriority(priority)
}

// AdmitCPUWork is the shared scheduler's floor for local support work. Each
// operation's RAM and CPU come from its profile in support_profiles.json (the
// default is one core and 256 MiB). Model operations override it with declared
// model RAM and CPU profiles in Admit.
func AdmitCPUWork(ctx context.Context, job jobs.Job) (jobs.Admission, error) {
	if job.Lane == jobs.LaneNetwork {
		return jobs.Admission{Context: ctx}, nil
	}
	ctx = WithPriority(ctx, string(job.Priority))
	profile := SupportProfileFor(job.Operation)
	ram, cpu := ApplyResourceFloor(ctx, profile.RAMBytes, profile.CPUMilli)
	lease, err := acquireLocalResources(ctx, "image-tools:"+job.ID+":support", ram, cpu)
	if err != nil {
		return jobs.Admission{}, err
	}
	scope := sharedcapacity.Maintain(ctx, lease)
	meta := map[string]string{
		"ram_capacity_claim_bytes": strconv.FormatInt(ram, 10),
		"cpu_capacity_milli":       strconv.FormatInt(cpu, 10),
		"capacity_activity":        "active",
	}
	// The scheduler starts the work next, so the claim is serving it. A failed
	// report leaves the claim reading idle and never stops the work.
	if reporter, ok := lease.(ActivityLease); ok {
		if err := reporter.ReportActivity(context.WithoutCancel(ctx), true); err != nil {
			meta["capacity_activity"] = "unreported: " + err.Error()
		}
	}
	return jobs.Admission{
		Context: scope.Context(),
		// Scope.Release is idempotent and retry-safe after a ledger failure.
		ReleaseRetryable: true,
		Release:          func(cleanup context.Context) error { return scope.Release(cleanup) },
		Meta:             meta,
	}, nil
}

func normalizeCapacityPriority(priority string) string {
	switch priority {
	case "batch", "service", "interactive":
		return priority
	default:
		return "service"
	}
}
