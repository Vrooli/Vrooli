package variantjobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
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
	workerLeaseTTL  = 5 * time.Minute
	workerDiskFloor = int64(120 << 30)
	workerCPU       = quantizeWorkerCPUUnits
)

type CapacityCommandRunner interface {
	Run(context.Context, string, ...string) ([]byte, error)
}

type commandCapacityRunner struct{}

func (commandCapacityRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	body, err := cmd.CombinedOutput()
	if err != nil {
		return body, fmt.Errorf("run %s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(body)))
	}
	return body, nil
}

type DiskJobBroker interface {
	ReserveDiskJob(context.Context, capacity.DiskJobRequest) (capacity.DiskJobLease, error)
	ReattachDiskJob(context.Context, string, string, string) (capacity.DiskJobLease, error)
	GetDiskJob(context.Context, string, string) (capacity.DiskJobReceipt, error)
}

type SharedWorkerAdmitter struct {
	Broker DiskJobBroker
	Runner CapacityCommandRunner
	Now    func() time.Time
}

func NewSharedWorkerAdmitter(ctx context.Context, runner CapacityCommandRunner) (*SharedWorkerAdmitter, func(), error) {
	broker, err := capacity.NewBroker(ctx, "")
	if err != nil {
		return nil, nil, fmt.Errorf("open shared capacity broker for variant worker: %w", err)
	}
	if runner == nil {
		runner = commandCapacityRunner{}
	}
	return &SharedWorkerAdmitter{Broker: broker, Runner: runner, Now: func() time.Time { return time.Now().UTC() }}, func() { _ = broker.Close() }, nil
}

func (a *SharedWorkerAdmitter) Acquire(ctx context.Context, plan Plan, workDir string) (WorkerAdmission, error) {
	if a == nil || a.Broker == nil || a.Runner == nil || plan.JobID == "" || plan.RAMPeakBytes <= 0 || len(plan.DiskPaths) == 0 {
		return nil, errors.New("shared variant admission requires capacity owners and a complete pinned plan")
	}
	if a.Now == nil {
		a.Now = func() time.Time { return time.Now().UTC() }
	}
	baseOwner := workerDiskOwner + ":" + plan.JobID
	ram, err := a.claim(ctx, baseOwner+":ram", "ram", plan.RAMPeakBytes, plan.RAMPeakBytes)
	if err != nil {
		return nil, fmt.Errorf("admit variant RAM without reclaim: %w", err)
	}
	cpu, err := a.claim(ctx, baseOwner+":cpu", "cpu", workerCPU, 1000)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("admit variant CPU without reclaim: %w", err), a.releaseClaim(context.WithoutCancel(ctx), ram))
	}
	ownerPID := os.Getpid()
	ownerIncarnation, err := process.Incarnation(ownerPID)
	if err != nil {
		_ = a.releaseClaim(context.WithoutCancel(ctx), cpu)
		_ = a.releaseClaim(context.WithoutCancel(ctx), ram)
		return nil, fmt.Errorf("identify variant worker owner process for DiskJob: %w", err)
	}
	attempt, err := attemptFromWorkDir(plan.JobID, workDir)
	if err != nil {
		_ = a.releaseClaim(context.WithoutCancel(ctx), cpu)
		_ = a.releaseClaim(context.WithoutCancel(ctx), ram)
		return nil, err
	}
	diskJobID := workerDiskJobID(plan.JobID, attempt)
	paths := make([]capacity.DiskJobPath, 0, len(plan.DiskPaths))
	for _, path := range plan.DiskPaths {
		paths = append(paths, capacity.DiskJobPath{Path: path.Path, Role: path.Role, PeakBytes: path.PeakBytes})
	}
	disk, err := a.Broker.ReserveDiskJob(ctx, capacity.DiskJobRequest{OwnerID: workerDiskOwner, JobID: diskJobID, ProcessID: ownerPID, ProcessStart: ownerIncarnation, Paths: paths, FloorBytes: workerDiskFloor})
	if err != nil {
		return nil, errors.Join(fmt.Errorf("reserve admitted variant DiskJob: %w", err), a.releaseClaim(context.WithoutCancel(ctx), cpu), a.releaseClaim(context.WithoutCancel(ctx), ram))
	}
	job := disk.Reservation()
	if job.ID == "" || job.OwnerID != workerDiskOwner || job.JobID != diskJobID || job.Status != "active" {
		_ = disk.Release(context.WithoutCancel(ctx))
		_ = a.releaseClaim(context.WithoutCancel(ctx), cpu)
		_ = a.releaseClaim(context.WithoutCancel(ctx), ram)
		return nil, errors.New("capacity owner returned an unexpected variant DiskJob receipt")
	}
	receipt := WorkerAdmissionReceipt{LeaseID: job.ID, Attempt: attempt, LeaseExpiresAt: a.Now().Add(workerLeaseTTL), RAM: ram, CPU: cpu, DiskJob: job, Paths: append([]DiskPath(nil), plan.DiskPaths...)}
	return &sharedWorkerAdmission{admitter: a, disk: disk, receipt: receipt}, nil
}

func (a *SharedWorkerAdmitter) Reattach(ctx context.Context, receipt WorkerAdmissionReceipt) (WorkerAdmission, error) {
	if a == nil || a.Broker == nil || a.Runner == nil || receipt.DiskJob.ID == "" || receipt.DiskJob.OwnerID != workerDiskOwner || receipt.DiskJob.JobID == "" || receipt.Attempt <= 0 {
		return nil, errors.New("cannot reattach an incomplete variant admission receipt")
	}
	if err := a.verifyClaim(ctx, receipt.RAM); err != nil {
		return nil, fmt.Errorf("reattach variant RAM claim: %w", err)
	}
	if err := a.verifyClaim(ctx, receipt.CPU); err != nil {
		return nil, fmt.Errorf("reattach variant CPU claim: %w", err)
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
		return &sharedWorkerAdmission{admitter: a, receipt: receipt, done: true}, nil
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
	reattach := &sharedWorkerAdmission{admitter: a, disk: disk, receipt: receipt}
	if err := reattach.Heartbeat(ctx); err != nil {
		return nil, fmt.Errorf("refresh reattached variant admission: %w", err)
	}
	return reattach, nil
}

func (a *SharedWorkerAdmitter) claim(ctx context.Context, ownerID, kind string, preferred, floor int64) (HostClaimPin, error) {
	body, err := a.Runner.Run(ctx, "vrooli", "capacity", "claim", "--owner-kind", "op", "--owner-id", ownerID, "--resource-kind", kind, "--preferred", strconv.FormatInt(preferred, 10), "--floor", strconv.FormatInt(floor, 10), "--priority", "batch", "--no-reclaim", "--protected", "--ttl", workerLeaseTTL.String(), "--json")
	if err != nil {
		return HostClaimPin{}, err
	}
	var response struct {
		Verdict struct {
			Kind   string `json:"kind"`
			Reason string `json:"reason"`
		} `json:"verdict"`
		Claim HostClaimPin `json:"claim"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return HostClaimPin{}, fmt.Errorf("decode %s variant capacity claim: %w", kind, err)
	}
	claim := response.Claim
	if response.Verdict.Kind != "grant" || claim.ClaimID == "" || claim.Generation <= 0 || claim.OwnerID != ownerID || claim.Kind != kind || claim.Amount < preferred || claim.Status != "granted" {
		if claim.ClaimID != "" {
			_ = a.releaseClaim(context.WithoutCancel(ctx), claim)
		}
		return HostClaimPin{}, fmt.Errorf("shared capacity refused exact %s request: %s", kind, response.Verdict.Reason)
	}
	return claim, nil
}

func (a *SharedWorkerAdmitter) verifyClaim(ctx context.Context, want HostClaimPin) error {
	if want.ClaimID == "" || want.Generation <= 0 || want.Status != "granted" || want.OwnerID == "" {
		return errors.New("claim pin is incomplete")
	}
	body, err := a.Runner.Run(ctx, "vrooli", "capacity", "list", "--owner", want.OwnerID, "--active", "--json")
	if err != nil {
		return err
	}
	var list struct {
		Claims []struct {
			ClaimID    string `json:"claim_id"`
			Generation int64  `json:"generation"`
			OwnerID    string `json:"owner_id"`
			Kind       string `json:"resource_kind"`
			Amount     int64  `json:"amount_bytes"`
			Status     string `json:"status"`
		} `json:"claims"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return err
	}
	found := 0
	for _, claim := range list.Claims {
		if claim.ClaimID == want.ClaimID && claim.Generation == want.Generation && claim.OwnerID == want.OwnerID && claim.Kind == want.Kind && claim.Amount == want.Amount && claim.Status == "granted" {
			found++
		}
	}
	if found != 1 {
		return errors.New("capacity claim is missing, stale, ambiguous or changed")
	}
	return nil
}

func (a *SharedWorkerAdmitter) heartbeatClaim(ctx context.Context, claim HostClaimPin) error {
	body, err := a.Runner.Run(ctx, "vrooli", "capacity", "heartbeat", "--claim-id", claim.ClaimID, "--generation", strconv.FormatInt(claim.Generation, 10), "--ttl", workerLeaseTTL.String(), "--json")
	if err != nil {
		return err
	}
	var reply struct {
		ClaimID    string `json:"claim_id"`
		Generation int64  `json:"generation"`
		Status     string `json:"status"`
	}
	if err := json.Unmarshal(body, &reply); err != nil || reply.ClaimID != claim.ClaimID || reply.Generation != claim.Generation || reply.Status != "granted" {
		return errors.New("capacity heartbeat changed claim identity or status")
	}
	return nil
}

func (a *SharedWorkerAdmitter) releaseClaim(ctx context.Context, claim HostClaimPin) error {
	if claim.ClaimID == "" {
		return nil
	}
	_, err := a.Runner.Run(ctx, "vrooli", "capacity", "release", "--claim-id", claim.ClaimID, "--json")
	return err
}

type sharedWorkerAdmission struct {
	mu          sync.Mutex
	admitter    *SharedWorkerAdmitter
	disk        capacity.DiskJobLease
	receipt     WorkerAdmissionReceipt
	done        bool
	released    bool
	cpuReleased bool
	ramReleased bool
}

func (a *sharedWorkerAdmission) Receipt() WorkerAdmissionReceipt {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.receipt
}

func (a *sharedWorkerAdmission) Heartbeat(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.done || a.released {
		return errors.New("variant worker admission is settled")
	}
	if err := a.admitter.heartbeatClaim(ctx, a.receipt.RAM); err != nil {
		return fmt.Errorf("refresh RAM claim: %w", err)
	}
	if err := a.admitter.heartbeatClaim(ctx, a.receipt.CPU); err != nil {
		return fmt.Errorf("refresh CPU claim: %w", err)
	}
	if err := a.disk.Heartbeat(ctx); err != nil {
		return fmt.Errorf("refresh DiskJob lease: %w", err)
	}
	a.receipt.DiskJob = a.disk.Reservation()
	now := time.Now().UTC()
	if a.admitter.Now != nil {
		now = a.admitter.Now().UTC()
	}
	a.receipt.LeaseExpiresAt = now.Add(workerLeaseTTL)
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

func (a *sharedWorkerAdmission) Release(ctx context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.released {
		return nil
	}
	if !a.done {
		return errors.New("variant worker host claims cannot release before the DiskJob is completed")
	}
	var errs []error
	if !a.cpuReleased {
		if err := a.admitter.releaseClaim(ctx, a.receipt.CPU); err != nil {
			errs = append(errs, err)
		} else {
			a.cpuReleased = true
		}
	}
	if !a.ramReleased {
		if err := a.admitter.releaseClaim(ctx, a.receipt.RAM); err != nil {
			errs = append(errs, err)
		} else {
			a.ramReleased = true
		}
	}
	if len(errs) == 0 {
		a.released = true
	}
	return errors.Join(errs...)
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
