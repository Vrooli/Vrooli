// Package admission acquires and settles the host capacity a transformation
// job needs.
//
// It speaks the supported `vrooli capacity` owner CLI rather than reaching into
// the capacity store. That keeps the transformation plane independent of the
// broker's ledger implementation while still producing exact, owner-scoped
// claims with generation pins and private disk lease files.
//
// Admission is optional. The default `jobs run` path remains manual: an
// operator admits externally, then runs. `--admit` uses this package and
// records the resulting lease receipt on the job.
package admission

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/internal/process"
	"github.com/vrooli/vrooli/packages/modelvariant"
)

const (
	// DefaultTTL matches the capacity owner's operation lease TTL.
	DefaultTTL = 15 * time.Minute
	// DefaultPriority keeps training behind interactive and service work.
	DefaultPriority = "batch"
)

// Runner executes the capacity owner's CLI. Tests inject a fake runner.
type Runner interface {
	Run(context.Context, ...string) ([]byte, error)
}

// CLIRunner runs the real `vrooli` binary.
type CLIRunner struct {
	Binary string
}

// Run executes `vrooli <args>` and returns stdout.
func (r CLIRunner) Run(ctx context.Context, args ...string) ([]byte, error) {
	binary := strings.TrimSpace(r.Binary)
	if binary == "" {
		binary = "vrooli"
	}
	command := exec.CommandContext(ctx, binary, args...)
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		return stdout.Bytes(), fmt.Errorf("%s %s: %w: %s", binary, strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

// Options controls one admission.
type Options struct {
	Root              string
	Runner            Runner
	TTL               time.Duration
	HeartbeatInterval time.Duration
	Priority          string
	AllowReclaim      bool
	Now               func() time.Time
	ProcessID         int
	ProcessStart      string
	// DiskJobID scopes the disk reservation. A resumed attempt must use a new
	// id because the capacity ledger keeps completed rows under the original
	// owner/job key. Empty means the plan's job id.
	DiskJobID string
}

// ClaimPin is the exact owner claim returned by the capacity CLI.
type ClaimPin struct {
	ClaimID      string `json:"claim_id"`
	Generation   int64  `json:"generation"`
	OwnerID      string `json:"owner_id"`
	ResourceKind string `json:"resource_kind"`
	AmountBytes  int64  `json:"amount_bytes"`
	Status       string `json:"status"`
}

// DiskPin is the private disk lease and its durable receipt identity.
type DiskPin struct {
	LeaseFile string                  `json:"lease_file"`
	ID        string                  `json:"id"`
	OwnerID   string                  `json:"owner_id"`
	JobID     string                  `json:"job_id"`
	Status    string                  `json:"status"`
	Paths     []modelvariant.DiskPath `json:"paths"`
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
}

func (e *UnavailableError) Error() string {
	return "capacity admission refused: " + e.Reason
}

type Lease struct {
	mu        sync.Mutex
	runner    Runner
	opts      Options
	plan      modelvariant.Plan
	receipt   Receipt
	disk      *DiskPin
	settled   bool
	settleErr error
}

// Acquire claims the plan's VRAM, RAM, CPU, and disk envelope. Every claim is
// exact (floor == preferred) and non-reclaiming; partial failures are released
// before returning.
func Acquire(ctx context.Context, plan modelvariant.Plan, opts Options) (*Lease, error) {
	if opts.Runner == nil {
		opts.Runner = CLIRunner{}
	}
	if opts.TTL <= 0 {
		opts.TTL = DefaultTTL
	}
	if opts.Priority == "" {
		opts.Priority = DefaultPriority
	}
	if opts.Now == nil {
		opts.Now = func() time.Time { return time.Now().UTC() }
	}
	if strings.TrimSpace(opts.Root) == "" || !filepath.IsAbs(opts.Root) {
		return nil, errors.New("admission root must be an absolute path")
	}
	if plan.Capacity.RAMPeakBytes <= 0 && plan.Capacity.VRAMPeakBytes <= 0 && plan.Capacity.CPUMilli <= 0 && len(plan.Capacity.DiskPaths) == 0 {
		return nil, errors.New("plan declares no capacity to admit")
	}
	owner := "model-forge:" + plan.JobID
	acquired := make([]ClaimPin, 0, 3)
	releaseAll := func(cause error) error {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 45*time.Second)
		defer cancel()
		errs := []error{cause}
		for index := len(acquired) - 1; index >= 0; index-- {
			if err := releaseClaim(cleanup, opts.Runner, acquired[index]); err != nil {
				errs = append(errs, err)
			}
		}
		return errors.Join(errs...)
	}
	claim := func(kind string, amount int64) error {
		if amount <= 0 {
			return nil
		}
		pin, err := claimCapacity(ctx, opts.Runner, owner+":"+kind, kind, amount, opts)
		if err != nil {
			return err
		}
		acquired = append(acquired, pin)
		return nil
	}
	if err := claim("vram", plan.Capacity.VRAMPeakBytes); err != nil {
		return nil, releaseAll(err)
	}
	if err := claim("ram", plan.Capacity.RAMPeakBytes); err != nil {
		return nil, releaseAll(err)
	}
	cpu := plan.Capacity.CPUMilli
	if cpu <= 0 && plan.Capacity.RAMPeakBytes > 0 {
		// GPU transforms need host memory and a small dataloader loop, not four
		// dedicated cores. Two cores avoids a spurious admission refusal on a
		// host whose CPU is shared with interactive work.
		cpu = 2000
	}
	if err := claim("cpu", cpu); err != nil {
		return nil, releaseAll(err)
	}

	receipt := Receipt{
		Schema: "model-forge.admission-receipt/v1", OwnerID: owner, JobID: plan.JobID,
		Priority: opts.Priority, Claims: acquired, AcquiredAt: opts.Now().UTC(), TTLSeconds: int(opts.TTL.Seconds()),
		Note: "Exact owner-scoped claims acquired through the capacity CLI; model-forge does not implement a second admission policy.",
	}
	l := &Lease{runner: opts.Runner, opts: opts, plan: plan, receipt: receipt}
	if len(plan.Capacity.DiskPaths) > 0 {
		disk, err := reserveDisk(ctx, opts, plan, owner)
		if err != nil {
			return nil, releaseAll(err)
		}
		l.disk = disk
		l.receipt.Disk = disk
	}
	return l, nil
}

func claimCapacity(ctx context.Context, runner Runner, ownerID, kind string, amount int64, opts Options) (ClaimPin, error) {
	args := []string{
		"capacity", "claim",
		"--owner-kind", "op",
		"--owner-id", ownerID,
		"--resource-kind", kind,
		"--preferred", strconv.FormatInt(amount, 10),
		"--floor", strconv.FormatInt(amount, 10),
		"--priority", opts.Priority,
		"--protected",
		"--ttl", opts.TTL.String(),
		"--json",
	}
	if !opts.AllowReclaim {
		args = append(args, "--no-reclaim", "--require-admission")
	}
	body, err := runner.Run(ctx, args...)
	if err != nil {
		return ClaimPin{}, err
	}
	var response struct {
		Verdict struct {
			Kind   string `json:"kind"`
			Reason string `json:"reason"`
		} `json:"verdict"`
		Claim ClaimPin `json:"claim"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return ClaimPin{}, fmt.Errorf("decode %s capacity claim: %w", kind, err)
	}
	pin := response.Claim
	if response.Verdict.Kind != "grant" || pin.ClaimID == "" || pin.Generation <= 0 || pin.OwnerID != ownerID || pin.ResourceKind != kind || pin.AmountBytes < amount || pin.Status != "granted" {
		if pin.ClaimID != "" {
			_ = releaseClaim(context.WithoutCancel(ctx), runner, pin)
		}
		reason := strings.TrimSpace(response.Verdict.Reason)
		if reason == "" {
			reason = "the capacity owner returned no grant"
		}
		return ClaimPin{}, &UnavailableError{Reason: fmt.Sprintf("%s: %s", kind, reason)}
	}
	return pin, nil
}

func releaseClaim(ctx context.Context, runner Runner, pin ClaimPin) error {
	if pin.ClaimID == "" {
		return nil
	}
	_, err := runner.Run(ctx, "capacity", "release", "--claim-id", pin.ClaimID, "--json")
	return err
}

func heartbeatClaim(ctx context.Context, runner Runner, pin ClaimPin, ttl time.Duration) error {
	body, err := runner.Run(ctx, "capacity", "heartbeat", "--claim-id", pin.ClaimID, "--generation", strconv.FormatInt(pin.Generation, 10), "--ttl", ttl.String(), "--json")
	if err != nil {
		return err
	}
	var response struct {
		ClaimID    string `json:"claim_id"`
		Generation int64  `json:"generation"`
		Status     string `json:"status"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return fmt.Errorf("decode capacity heartbeat: %w", err)
	}
	if response.ClaimID != pin.ClaimID || response.Generation != pin.Generation || response.Status != "granted" {
		return errors.New("capacity heartbeat changed claim identity, generation, or status")
	}
	return nil
}

type diskRequest struct {
	OwnerID      string                  `json:"owner_id"`
	JobID        string                  `json:"job_id"`
	ProcessID    int                     `json:"process_id"`
	ProcessStart string                  `json:"process_start"`
	Paths        []modelvariant.DiskPath `json:"paths"`
	FloorBytes   int64                   `json:"floor_bytes"`
}

// capacityProcessStart returns the identity token the capacity owner compares
// against /proc on Linux. The capacity CLI stores only the start-time field on
// Linux, while the broader process registry stores boot-id:start-time. Sending
// the registry incarnation here makes every real disk reservation fail closed.
func capacityProcessStart(pid int) (string, error) {
	if pid <= 0 {
		return "", fmt.Errorf("invalid process ID %d", pid)
	}
	if runtime.GOOS != "linux" {
		return process.Incarnation(pid)
	}
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return "", err
	}
	text := string(raw)
	end := strings.LastIndexByte(text, ')')
	if end < 0 || end+2 >= len(text) {
		return "", fmt.Errorf("malformed /proc/%d/stat", pid)
	}
	fields := strings.Fields(text[end+2:])
	if len(fields) <= 19 {
		return "", fmt.Errorf("/proc/%d/stat lacks start time", pid)
	}
	if _, err := strconv.ParseUint(fields[19], 10, 64); err != nil {
		return "", err
	}
	return fields[19], nil
}

func reserveDisk(ctx context.Context, opts Options, plan modelvariant.Plan, owner string) (*DiskPin, error) {
	processID := opts.ProcessID
	if processID <= 0 {
		processID = os.Getpid()
	}
	processStart := strings.TrimSpace(opts.ProcessStart)
	if processStart == "" {
		incarnation, err := capacityProcessStart(processID)
		if err != nil {
			return nil, fmt.Errorf("identify admission process for disk reservation: %w", err)
		}
		processStart = incarnation
	}
	leaseDir := filepath.Join(opts.Root, "leases")
	if err := os.MkdirAll(leaseDir, 0o700); err != nil {
		return nil, err
	}
	diskJobID := strings.TrimSpace(opts.DiskJobID)
	if diskJobID == "" {
		diskJobID = plan.JobID
	}
	job := safeName(diskJobID)
	requestPath := filepath.Join(leaseDir, job+".disk-request.json")
	leasePath := filepath.Join(leaseDir, job+".disk-lease.json")
	request := diskRequest{
		OwnerID: owner, JobID: diskJobID, ProcessID: processID, ProcessStart: processStart,
		Paths: append([]modelvariant.DiskPath(nil), plan.Capacity.DiskPaths...),
	}
	if err := writeJSON(requestPath, request); err != nil {
		return nil, err
	}
	body, err := opts.Runner.Run(ctx, "capacity", "disk-reserve", "--request-file", requestPath, "--lease-file", leasePath, "--json")
	if err != nil {
		return nil, err
	}
	var receipt struct {
		ID      string `json:"id"`
		OwnerID string `json:"owner_id"`
		JobID   string `json:"job_id"`
		Status  string `json:"status"`
	}
	if err := json.Unmarshal(body, &receipt); err != nil {
		return nil, fmt.Errorf("decode disk reservation: %w", err)
	}
	if receipt.ID == "" || receipt.OwnerID != owner || receipt.JobID != diskJobID || receipt.Status != "active" {
		_, _ = opts.Runner.Run(ctx, "capacity", "disk-complete", "--lease-file", leasePath, "--cleanup-verified", "--json")
		return nil, errors.New("capacity owner returned an unexpected disk reservation")
	}
	return &DiskPin{
		LeaseFile: leasePath, ID: receipt.ID, OwnerID: receipt.OwnerID, JobID: receipt.JobID, Status: receipt.Status,
		Paths: append([]modelvariant.DiskPath(nil), plan.Capacity.DiskPaths...),
	}, nil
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

// Maintain renews every claim and the disk lease until ctx ends or stop is
// called. A renewal failure invokes onLoss, which should cancel the engine
// context: capacity loss is admission loss.
func (l *Lease) Maintain(ctx context.Context, onLoss func(error)) (stop func()) {
	interval := l.opts.HeartbeatInterval
	if interval <= 0 {
		interval = l.opts.TTL / 3
	}
	if interval <= 0 {
		interval = time.Minute
	}
	stopCh := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-stopCh:
				return
			case <-ticker.C:
				if err := l.heartbeat(ctx); err != nil {
					onLoss(err)
					return
				}
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			close(stopCh)
			<-done
		})
	}
}

func (l *Lease) heartbeat(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.settled {
		return errors.New("admission is already settled")
	}
	for _, pin := range l.receipt.Claims {
		if err := heartbeatClaim(ctx, l.runner, pin, l.opts.TTL); err != nil {
			return fmt.Errorf("renew %s claim: %w", pin.ResourceKind, err)
		}
	}
	if l.disk != nil {
		body, err := l.runner.Run(ctx, "capacity", "disk-heartbeat", "--lease-file", l.disk.LeaseFile, "--json")
		if err != nil {
			return fmt.Errorf("renew disk lease: %w", err)
		}
		var receipt struct {
			Status string `json:"status"`
		}
		if err := json.Unmarshal(body, &receipt); err != nil {
			return err
		}
		if receipt.Status != "active" {
			return fmt.Errorf("disk lease is %q after heartbeat", receipt.Status)
		}
	}
	return nil
}

// Settle samples the declared output paths, completes the disk lease, and
// releases every claim. It is idempotent and safe to call on success or
// failure.
func (l *Lease) Settle(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.settled {
		return l.settleErr
	}
	errs := make([]error, 0)
	if l.disk != nil {
		for _, path := range l.disk.Paths {
			bytes, err := pathBytes(path.Path)
			if err != nil {
				errs = append(errs, fmt.Errorf("measure disk path %s: %w", path.Path, err))
				continue
			}
			if _, err := l.runner.Run(ctx, "capacity", "disk-sample", "--lease-file", l.disk.LeaseFile, "--path", path.Path, "--bytes", strconv.FormatInt(bytes, 10), "--json"); err != nil {
				errs = append(errs, fmt.Errorf("sample disk path %s: %w", path.Path, err))
			}
		}
		if _, err := l.runner.Run(ctx, "capacity", "disk-complete", "--lease-file", l.disk.LeaseFile, "--cleanup-verified", "--json"); err != nil {
			errs = append(errs, fmt.Errorf("complete disk lease: %w", err))
		} else {
			l.disk.Status = "completed"
		}
	}
	for _, pin := range l.receipt.Claims {
		if err := releaseClaim(ctx, l.runner, pin); err != nil {
			errs = append(errs, fmt.Errorf("release %s claim: %w", pin.ResourceKind, err))
		}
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

func safeName(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "job"
	}
	var builder strings.Builder
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			builder.WriteRune(r)
		default:
			builder.WriteByte('-')
		}
	}
	return builder.String()
}
