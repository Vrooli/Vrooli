package variantjobs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/internal/process"
	"github.com/vrooli/vrooli/packages/capacity"
)

const (
	workerDiskOwner = "resource-ollama:variant-job"
	workerCPU       = quantizeWorkerCPUUnits
	// workerTier keeps a quantize behind interactive and service work.
	workerTier = "batch"
)

// CapacityBroker is the part of the host capacity broker the worker admission
// uses: one grant for RAM and CPU, reattachment of that grant by a later
// process, and the shared DiskJob. Production opens the real one; tests inject
// a fake.
type CapacityBroker interface {
	Admit(context.Context, capacity.Work) (capacity.RenewableLease, capacity.Verdict, error)
	ReattachResources(ctx context.Context, ownerID string, ramBytes, cpuMilli int64) (capacity.RenewableLease, bool, error)
	ReserveDiskJob(context.Context, capacity.DiskJobRequest) (capacity.DiskJobLease, error)
	ReattachDiskJob(context.Context, string, string, string) (capacity.DiskJobLease, error)
	GetDiskJob(context.Context, string, string) (capacity.DiskJobReceipt, error)
}

type SharedWorkerAdmitter struct {
	Broker CapacityBroker
	Now    func() time.Time
}

func NewSharedWorkerAdmitter(ctx context.Context) (*SharedWorkerAdmitter, func(), error) {
	broker, err := capacity.NewBroker(ctx, "")
	if err != nil {
		return nil, nil, fmt.Errorf("open shared capacity broker for variant worker: %w", err)
	}
	return &SharedWorkerAdmitter{Broker: broker, Now: func() time.Time { return time.Now().UTC() }}, func() { _ = broker.Close() }, nil
}

// Acquire admits the plan's RAM and CPU in one grant that takes only capacity
// that is already free, then reserves its DiskJob. The claims record this
// process as their holder, so the ledger frees them if it dies. A refusal of
// the host claims is a *capacity.UnavailableError; nothing stays held after a
// refusal of either.
func (a *SharedWorkerAdmitter) Acquire(ctx context.Context, plan Plan, workDir string) (WorkerAdmission, error) {
	if a == nil || a.Broker == nil || plan.JobID == "" || plan.RAMPeakBytes <= 0 || len(plan.DiskPaths) == 0 {
		return nil, errors.New("shared variant admission requires capacity owners and a complete pinned plan")
	}
	if a.Now == nil {
		a.Now = func() time.Time { return time.Now().UTC() }
	}
	ownerPID := os.Getpid()
	ownerIncarnation, err := process.Incarnation(ownerPID)
	if err != nil {
		return nil, fmt.Errorf("identify variant worker owner process for DiskJob: %w", err)
	}
	attempt, err := attemptFromWorkDir(plan.JobID, workDir)
	if err != nil {
		return nil, err
	}
	owner := workerDiskOwner + ":" + plan.JobID
	host, verdict, err := a.Broker.Admit(ctx, capacity.Work{OwnerID: owner, Tier: workerTier, NoReclaim: true, Demand: capacity.Demand{RAMBytes: plan.RAMPeakBytes, CPUMilli: workerCPU}})
	if err != nil {
		return nil, fmt.Errorf("admit variant RAM and CPU without reclaim: %w", err)
	}
	if host == nil {
		return nil, fmt.Errorf("shared capacity refused the variant RAM and CPU request: %w", &capacity.UnavailableError{Verdict: verdict})
	}
	releaseHost := func() error { return host.Release(context.WithoutCancel(ctx)) }
	ram, cpu, err := hostPins(host, owner)
	if err == nil && (ram.Amount != plan.RAMPeakBytes || cpu.Amount != workerCPU) {
		err = errors.New("capacity owner did not grant the exact RAM and CPU the variant plan needs")
	}
	if err != nil {
		return nil, errors.Join(err, releaseHost())
	}
	diskJobID := workerDiskJobID(plan.JobID, attempt)
	paths := make([]capacity.DiskJobPath, 0, len(plan.DiskPaths))
	for _, path := range plan.DiskPaths {
		paths = append(paths, capacity.DiskJobPath{Path: path.Path, Role: path.Role, PeakBytes: path.PeakBytes})
	}
	disk, err := a.Broker.ReserveDiskJob(ctx, capacity.DiskJobRequest{OwnerID: workerDiskOwner, JobID: diskJobID, ProcessID: ownerPID, ProcessStart: ownerIncarnation, Paths: paths})
	if err != nil {
		return nil, errors.Join(fmt.Errorf("reserve admitted variant DiskJob: %w", err), releaseHost())
	}
	job := disk.Reservation()
	if job.ID == "" || job.OwnerID != workerDiskOwner || job.JobID != diskJobID || job.Status != "active" {
		return nil, errors.Join(errors.New("capacity owner returned an unexpected variant DiskJob receipt"), disk.Release(context.WithoutCancel(ctx)), releaseHost())
	}
	receipt := WorkerAdmissionReceipt{LeaseID: job.ID, Attempt: attempt, LeaseExpiresAt: a.Now().Add(capacity.OperationLeaseTTL), RAM: ram, CPU: cpu, DiskJob: job, Paths: append([]DiskPath(nil), plan.DiskPaths...)}
	return &sharedWorkerAdmission{admitter: a, host: host, disk: disk, receipt: receipt}, nil
}

// hostPins reads the exact RAM and CPU claims a host grant holds.
func hostPins(host capacity.RenewableLease, owner string) (ram, cpu HostClaimPin, err error) {
	claimed, ok := host.(capacity.ClaimedLease)
	if !ok {
		return ram, cpu, errors.New("capacity lease does not list its claims")
	}
	for _, ref := range claimed.Claims() {
		pin := HostClaimPin{ClaimID: ref.ID, Generation: ref.Generation, OwnerID: owner, Kind: ref.ResourceKind, Amount: ref.AmountBytes, Status: "granted"}
		switch ref.ResourceKind {
		case "ram":
			ram = pin
		case "cpu":
			cpu = pin
		}
	}
	if ram.ClaimID == "" || cpu.ClaimID == "" {
		return HostClaimPin{}, HostClaimPin{}, errors.New("capacity owner did not grant both a RAM and a CPU claim")
	}
	return ram, cpu, nil
}

// Reattach resumes a stopped worker's admission from its durable receipt. The
// host claims come back only if the ledger still holds them: it frees a held
// claim when its holder process dies, and a settled recovery needs the DiskJob,
// not host capacity.
func (a *SharedWorkerAdmitter) Reattach(ctx context.Context, receipt WorkerAdmissionReceipt) (WorkerAdmission, error) {
	if a == nil || a.Broker == nil || receipt.DiskJob.ID == "" || receipt.DiskJob.OwnerID != workerDiskOwner || receipt.DiskJob.JobID == "" || receipt.Attempt <= 0 {
		return nil, errors.New("cannot reattach an incomplete variant admission receipt")
	}
	host, err := a.reattachHost(ctx, receipt)
	if err != nil {
		return nil, err
	}
	current, err := a.Broker.GetDiskJob(ctx, receipt.DiskJob.OwnerID, receipt.DiskJob.ID)
	if err != nil {
		return nil, fmt.Errorf("read exact variant DiskJob receipt: %w", err)
	}
	if current.ID != receipt.DiskJob.ID || current.JobID != receipt.DiskJob.JobID || current.OwnerID != receipt.DiskJob.OwnerID || !sameDiskJobPaths(current.Paths, receipt.DiskJob.Paths) {
		return nil, errors.New("current DiskJob identity or paths differ from its durable worker receipt")
	}
	if current.Status == "completed" {
		receipt.DiskJob = current
		return &sharedWorkerAdmission{admitter: a, host: host, receipt: receipt, done: true}, nil
	}
	if current.Status != "active" {
		return nil, fmt.Errorf("cannot reattach variant DiskJob in status %q", current.Status)
	}
	disk, err := a.Broker.ReattachDiskJob(ctx, receipt.DiskJob.OwnerID, receipt.DiskJob.JobID, receipt.DiskJob.ID)
	if err != nil {
		return nil, fmt.Errorf("reattach exact variant DiskJob: %w", err)
	}
	activeReservation := disk.Reservation()
	if activeReservation.ID != receipt.DiskJob.ID || activeReservation.JobID != receipt.DiskJob.JobID || activeReservation.OwnerID != receipt.DiskJob.OwnerID || activeReservation.Status != "active" {
		_ = disk.Release(context.WithoutCancel(ctx))
		return nil, errors.New("reattached DiskJob identity or status differs from its durable receipt")
	}
	receipt.DiskJob = activeReservation
	reattach := &sharedWorkerAdmission{admitter: a, host: host, disk: disk, receipt: receipt}
	if err := reattach.Heartbeat(ctx); err != nil {
		return nil, fmt.Errorf("refresh reattached variant admission: %w", err)
	}
	return reattach, nil
}

// reattachHost resumes the exact RAM and CPU claims the receipt pins. It
// returns nil with no error when the ledger no longer holds them, which is what
// a dead holder leaves behind; a claim set that is held but is not the pinned
// one is an error.
func (a *SharedWorkerAdmitter) reattachHost(ctx context.Context, receipt WorkerAdmissionReceipt) (capacity.RenewableLease, error) {
	ram, cpu := receipt.RAM, receipt.CPU
	for _, pin := range []HostClaimPin{ram, cpu} {
		if pin.ClaimID == "" || pin.Generation <= 0 || pin.Status != "granted" || pin.OwnerID == "" {
			return nil, errors.New("reattach variant host claims: claim pin is incomplete")
		}
	}
	if ram.OwnerID != cpu.OwnerID {
		return nil, errors.New("reattach variant host claims: the receipt pins RAM and CPU under different owners")
	}
	host, found, err := a.Broker.ReattachResources(ctx, ram.OwnerID, ram.Amount, cpu.Amount)
	if err != nil {
		return nil, fmt.Errorf("reattach variant host claims: %w", err)
	}
	if !found || host == nil {
		return nil, nil
	}
	claimed, ok := host.(capacity.ClaimedLease)
	if !ok {
		return nil, errors.New("reattach variant host claims: capacity lease does not list its claims")
	}
	held := make(map[string]int64, 2)
	for _, ref := range claimed.Claims() {
		held[ref.ID] = ref.Generation
	}
	for _, pin := range []HostClaimPin{ram, cpu} {
		if generation, ok := held[pin.ClaimID]; !ok || generation != pin.Generation {
			return nil, fmt.Errorf("reattach variant %s claim: capacity claim is missing, stale, or changed", pin.Kind)
		}
	}
	return host, nil
}

type sharedWorkerAdmission struct {
	mu       sync.Mutex
	admitter *SharedWorkerAdmitter
	// host is nil when a reattached admission finds its claims already freed.
	host     capacity.RenewableLease
	disk     capacity.DiskJobLease
	receipt  WorkerAdmissionReceipt
	done     bool
	released bool
}

func (a *sharedWorkerAdmission) Receipt() WorkerAdmissionReceipt {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.receipt
}

// Heartbeat renews the host claims and the DiskJob lease together, so one
// renewal loop covers both and the loss of either is the loss of admission.
func (a *sharedWorkerAdmission) Heartbeat(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.done || a.released {
		return errors.New("variant worker admission is settled")
	}
	if a.host != nil {
		if err := a.host.Heartbeat(ctx); err != nil {
			return fmt.Errorf("refresh host claims: %w", err)
		}
	}
	if err := a.disk.Heartbeat(ctx); err != nil {
		return fmt.Errorf("refresh DiskJob lease: %w", err)
	}
	a.receipt.DiskJob = a.disk.Reservation()
	now := time.Now().UTC()
	if a.admitter.Now != nil {
		now = a.admitter.Now().UTC()
	}
	a.receipt.LeaseExpiresAt = now.Add(capacity.OperationLeaseTTL)
	return nil
}

func (a *sharedWorkerAdmission) Complete(ctx context.Context, samples []capacity.DiskJobPathSample) (capacity.DiskJobReceipt, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.done {
		return a.receipt.DiskJob, nil
	}
	if a.released || a.disk == nil {
		return capacity.DiskJobReceipt{}, errors.New("variant DiskJob is already settled or unavailable")
	}
	byPath := make(map[string]capacity.DiskJobPathSample, len(samples))
	for _, sample := range samples {
		if !canonicalAbsRef(sample.Path) || sample.Bytes < 0 {
			return capacity.DiskJobReceipt{}, errors.New("variant DiskJob final samples require canonical paths and nonnegative bytes")
		}
		byPath[sample.Path] = sample
	}
	if len(byPath) != len(a.receipt.Paths) {
		return capacity.DiskJobReceipt{}, errors.New("variant DiskJob final sample set differs from the admitted path set")
	}
	for _, declared := range a.receipt.Paths {
		sample, ok := byPath[declared.Path]
		if !ok {
			return capacity.DiskJobReceipt{}, fmt.Errorf("variant DiskJob is missing final path sample for %s", declared.Path)
		}
		if _, err := a.disk.SamplePath(ctx, sample.Path, sample.Bytes, declared.PeakBytes); err != nil {
			return capacity.DiskJobReceipt{}, fmt.Errorf("sample final variant path %s: %w", sample.Path, err)
		}
	}
	completed, err := a.disk.Complete(ctx)
	if err != nil {
		return capacity.DiskJobReceipt{}, err
	}
	if completed.ID != a.receipt.DiskJob.ID || completed.OwnerID != workerDiskOwner || completed.JobID != a.receipt.DiskJob.JobID || completed.Status != "completed" {
		return capacity.DiskJobReceipt{}, errors.New("completed variant DiskJob identity differs from its active receipt")
	}
	a.receipt.DiskJob, a.done = completed, true
	return completed, nil
}

func sameDiskJobPaths(a, b []capacity.DiskJobPathReceipt) bool {
	if len(a) != len(b) {
		return false
	}
	byPath := make(map[string]capacity.DiskJobPathReceipt, len(a))
	for _, path := range a {
		byPath[filepath.Clean(path.Path)] = path
	}
	for _, path := range b {
		current, ok := byPath[filepath.Clean(path.Path)]
		if !ok || current.PeakBytes != path.PeakBytes {
			return false
		}
	}
	return true
}

// Release frees the host claims once the DiskJob is completed. It is
// idempotent, and safe to retry after a ledger failure.
func (a *sharedWorkerAdmission) Release(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.released {
		return nil
	}
	if !a.done {
		return errors.New("variant worker host claims cannot release before the DiskJob is completed")
	}
	if a.host != nil {
		if err := a.host.Release(ctx); err != nil {
			return fmt.Errorf("release variant host claims: %w", err)
		}
	}
	a.released = true
	return nil
}

func attemptFromWorkDir(jobID, workDir string) (int, error) {
	base := filepath.Base(filepath.Clean(workDir))
	prefix := "attempt-"
	if parent := filepath.Base(filepath.Dir(filepath.Clean(workDir))); parent != jobID || !strings.HasPrefix(base, prefix) {
		return 0, errors.New("variant work directory must end in the plan's job ID and an attempt number")
	}
	n, err := strconv.Atoi(strings.TrimPrefix(base, prefix))
	if err != nil || n <= 0 || n > 999 {
		return 0, errors.New("variant attempt number is invalid")
	}
	return n, nil
}
