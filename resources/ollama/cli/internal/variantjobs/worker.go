package variantjobs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/internal/artifactlock"
	"github.com/vrooli/vrooli/internal/process"
	"github.com/vrooli/vrooli/packages/capacity"
)

const WorkerReceiptSchema = "ollama.variant-worker/v1"
const quantizeWorkerCPUUnits int64 = 4000

var ErrWorkerAlreadyRunning = errors.New("variant job already has a live producer")

type HostClaimPin struct {
	ClaimID    string `json:"claim_id"`
	Generation int64  `json:"generation"`
	OwnerID    string `json:"owner_id"`
	Kind       string `json:"resource_kind"`
	Amount     int64  `json:"amount_bytes"`
	Status     string `json:"status"`
}

// WorkerAdmissionReceipt binds the host claims and disk reservation returned
// by the real owner admission path. A fixture receipt is only mechanics-test
// data and cannot be passed to the production CLI without an owner adapter.
type WorkerAdmissionReceipt struct {
	LeaseID        string                  `json:"lease_id"`
	Attempt        int                     `json:"attempt"`
	LeaseExpiresAt time.Time               `json:"lease_expires_at"`
	RAM            HostClaimPin            `json:"ram_claim"`
	CPU            HostClaimPin            `json:"cpu_claim"`
	DiskJob        capacity.DiskJobReceipt `json:"disk_job"`
	Paths          []DiskPath              `json:"planned_paths"`
}

type WorkerAdmission interface {
	Receipt() WorkerAdmissionReceipt
	Heartbeat(context.Context) error
	Complete(context.Context, []capacity.DiskJobPathSample) (capacity.DiskJobReceipt, error)
	Release(context.Context) error
}

type WorkerAdmitter interface {
	Acquire(context.Context, Plan, string) (WorkerAdmission, error)
	Reattach(context.Context, WorkerAdmissionReceipt) (WorkerAdmission, error)
}

type ManagedProcess interface {
	PID() int
	Incarnation() string
	Wait() error
	Stop(context.Context) error
	VerifyStopped(context.Context) error
}

type ProcessSupervisor interface {
	Start(context.Context, string, []string, string, string, string) (ManagedProcess, error)
	Observe(context.Context, int, string, string, []string) (bool, error)
}

type WorkerDeps struct {
	Store           *FileStore
	Stage           StageAuthority
	Admitter        WorkerAdmitter
	Processes       ProcessSupervisor
	ResourceDataDir string
	// HeartbeatInterval overrides the admission renewal cadence (tests). Zero
	// uses the capacity package's cadence, which tolerates a slow ledger call.
	HeartbeatInterval time.Duration
	Now               func() time.Time
}

type QuantizeRunner struct{ Deps WorkerDeps }

func (r QuantizeRunner) Run(ctx context.Context, jobID string) (Record, error) {
	return RunQuantize(ctx, jobID, r.Deps)
}

type workerReceipt struct {
	Schema                  string                  `json:"schema"`
	JobID                   string                  `json:"job_id"`
	PlanSHA256              string                  `json:"plan_sha256"`
	StepID                  string                  `json:"step_id"`
	Attempt                 int                     `json:"attempt"`
	Status                  string                  `json:"status"`
	Input                   VerifiedStage           `json:"lm7_stage_evidence"`
	Admission               WorkerAdmissionReceipt  `json:"admission"`
	ExecutablePath          string                  `json:"executable_path"`
	ExecutableSHA256        string                  `json:"executable_sha256"`
	Argv                    []string                `json:"argv"`
	Config                  QuantizeWorkerConfig    `json:"config"`
	WorkDir                 string                  `json:"work_dir"`
	OutputPath              string                  `json:"output_path"`
	FinalizationReceiptPath string                  `json:"finalization_receipt_path"`
	PID                     int                     `json:"pid,omitempty"`
	Incarnation             string                  `json:"process_incarnation,omitempty"`
	StartedAt               time.Time               `json:"started_at"`
	StoppedAt               time.Time               `json:"stopped_at,omitempty"`
	ExitError               string                  `json:"exit_error,omitempty"`
	StopVerified            bool                    `json:"stop_verified"`
	DiskJob                 capacity.DiskJobReceipt `json:"disk_job,omitempty"`
	Output                  *ArtifactPin            `json:"output,omitempty"`
}

type QuantizeWorkerConfig struct {
	Schema        string `json:"schema"`
	InputSHA256   string `json:"input_sha256"`
	OutputFormat  string `json:"output_format"`
	VariantLabel  string `json:"variant_label"`
	Threads       int    `json:"threads"`
	PlanConfigSHA string `json:"plan_config_sha256"`
}

func QuantizeWorkerConfigFor(step Step, inputSHA string) QuantizeWorkerConfig {
	return QuantizeWorkerConfig{Schema: "llama-quantize-config/v1", InputSHA256: inputSHA, OutputFormat: step.OutputFormat, VariantLabel: step.VariantLabel, Threads: int(quantizeWorkerCPUUnits / 1000), PlanConfigSHA: step.ConfigSHA256}
}

func QuantizeConfigDigest(step Step, inputSHA string) string {
	config := QuantizeWorkerConfigFor(step, inputSHA)
	// PlanConfigSHA binds the opaque hash to itself, so clear it for the
	// canonical digest of executable fields.
	config.PlanConfigSHA = ""
	body, _ := json.Marshal(config)
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// RunQuantize is the owner worker for the currently supported single-file GGUF
// quantization step. It accepts only a real StageAuthority implementation,
// rechecks source, ToolPin and leases before launch, and writes only into a
// per-attempt directory under a declared DiskPath. It never uses a shell.
func RunQuantize(ctx context.Context, jobID string, deps WorkerDeps) (result Record, returnErr error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if deps.Stage == nil {
		deps.Stage = UnsupportedStageAuthority{}
	}
	if err := deps.Stage.Present(ctx); err != nil {
		return Record{}, ErrLM7StageAuthorityUnavailable
	}
	if deps.Store == nil || deps.Admitter == nil || deps.Processes == nil {
		return Record{}, errors.New("variant worker requires durable store, owner admission, and process supervisor")
	}
	if deps.Now == nil {
		deps.Now = func() time.Time { return time.Now().UTC() }
	}
	unlock, err := artifactlock.AcquireWithPathContext(ctx, "ollama-variant-worker-"+jobID, func(string) (string, error) {
		return filepath.Join(deps.Store.Root, "."+jobID+".worker.lock"), nil
	})
	if err != nil {
		return Record{}, err
	}
	defer unlock()

	record, err := deps.Store.Load(ctx, jobID)
	if err != nil {
		return Record{}, err
	}
	if record.Plan.JobID != jobID {
		return Record{}, errors.New("variant worker job identity does not match the immutable plan")
	}
	if err := validateQuantizeWorkerPlan(record.Plan); err != nil {
		return Record{}, err
	}
	if err := VerifyManagedToolPin(record.Plan.Steps[0].Tool, deps.ResourceDataDir); err != nil {
		return Record{}, fmt.Errorf("variant worker quantizer preflight: %w", err)
	}
	if record.State == StateRunning {
		return recoverRunningWorker(ctx, record, deps)
	}
	if record.State != StatePlanned && record.State != StateInterrupted {
		return Record{}, fmt.Errorf("variant job in state %q cannot start a quantizer", record.State)
	}
	step := record.Plan.Steps[0]
	file := record.Plan.Base.Files[0]
	requirement := StageRequirement{SourceID: record.Plan.Base.Source, SourceRevision: record.Plan.Base.Revision, SourceSHA256: file.SHA256, SourceBytes: file.Bytes}
	stage, err := deps.Stage.Verify(ctx, requirement)
	if err != nil {
		return Record{}, fmt.Errorf("verify LM7 staged input: %w", err)
	}
	if err := VerifyStageEvidence(stage, requirement); err != nil {
		return Record{}, err
	}
	root, err := workerDiskRoot(record.Plan)
	if err != nil {
		return Record{}, err
	}
	if err := verifyJobGrowthBudget(filepath.Join(root, ".variant-jobs", jobID), record.Plan.DiskPaths); err != nil {
		return Record{}, err
	}
	attempt := 1
	if record.State == StateInterrupted {
		attempt = countWorkerAttempts(record)
		if attempt < 1 {
			attempt = 1
		}
	}
	workDir := filepath.Join(root, ".variant-jobs", jobID, fmt.Sprintf("attempt-%03d", attempt))
	if pathWithin(record.Plan.ArtifactPath, workDir) || record.Plan.ArtifactPath == workDir {
		return Record{}, errors.New("variant worker work directory cannot contain the final artifact path")
	}
	if existing, err := os.Lstat(workDir); err == nil {
		if !existing.IsDir() || existing.Mode()&os.ModeSymlink != 0 || existing.Mode().Perm()&0o077 != 0 {
			return Record{}, errors.New("variant worker attempt path is not an owner-only real directory")
		}
		return Record{}, errors.New("variant worker attempt already exists; recover or safely settle it before retry")
	} else if !errors.Is(err, os.ErrNotExist) {
		return Record{}, err
	}
	admission, err := deps.Admitter.Acquire(ctx, record.Plan, workDir)
	if err != nil {
		return Record{}, fmt.Errorf("variant worker capacity admission: %w", err)
	}
	settled := false
	mayRelease := true
	diskCompleted := false
	defer func() {
		if !settled {
			// Admission implementations keep leases alive only while the worker
			// can prove its producer stopped; on uncertain stop they retain them.
			settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer cancel()
			if mayRelease {
				var settleErr error
				if !diskCompleted {
					samples, sampleErr := measureDiskPaths(record.Plan.DiskPaths)
					settleErr = sampleErr
					if settleErr == nil {
						_, settleErr = admission.Complete(settleCtx, samples)
						diskCompleted = settleErr == nil
					}
				}
				if settleErr == nil {
					settleErr = admission.Release(settleCtx)
				}
				if settleErr != nil {
					returnErr = errors.Join(returnErr, fmt.Errorf("settle and release variant worker admission: %w", settleErr))
				}
			}
		}
	}()
	if err := verifyWorkerAdmission(admission.Receipt(), record.Plan, workDir); err != nil {
		return Record{}, err
	}
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		return Record{}, err
	}
	if err := verifyOwnedDirectory(workDir); err != nil {
		return Record{}, err
	}
	admitPath := filepath.Join(workDir, "admission.json")
	admitSHA, err := persistWorkerReceipt(admitPath, admission.Receipt())
	if err != nil {
		return Record{}, err
	}
	next, err := record.Advance(StateAdmitted, "host-and-disk-admitted", admitPath, admitSHA, deps.Now())
	if err != nil {
		return Record{}, err
	}
	next.LeaseID = admission.Receipt().LeaseID
	if err := deps.Store.CompareAndSwap(ctx, record.Version, next); err != nil {
		return Record{}, err
	}
	record = next

	// Revalidate both authorities immediately before launch, after admission and
	// owner-workdir creation. No source mutation is permitted.
	stage, err = deps.Stage.Verify(ctx, requirement)
	if err != nil {
		return Record{}, fmt.Errorf("revalidate LM7 staged input before launch: %w", err)
	}
	if err := VerifyStageEvidence(stage, requirement); err != nil {
		return Record{}, err
	}
	if err := VerifyManagedToolPin(step.Tool, deps.ResourceDataDir); err != nil {
		return Record{}, fmt.Errorf("revalidate managed quantizer immediately before launch: %w", err)
	}
	if err := admission.Heartbeat(ctx); err != nil {
		return Record{}, fmt.Errorf("refresh variant admission before launch: %w", err)
	}
	outputTemp := filepath.Join(workDir, "candidate.gguf.partial")
	outputFinal := record.Plan.ArtifactPath
	if _, err := os.Lstat(outputFinal); err == nil {
		return Record{}, errors.New("variant worker refuses to overwrite an existing immutable output")
	} else if !errors.Is(err, os.ErrNotExist) {
		return Record{}, err
	}
	config := QuantizeWorkerConfigFor(step, file.SHA256)
	argv := []string{stage.StagedPath, outputTemp, step.VariantLabel, strconv.Itoa(config.Threads)}
	startAt := deps.Now()
	procCtx, cancel := context.WithCancel(ctx)
	// Losing the admission cancels the scope's context, which the producer runs
	// under; the scope renews the host claims and the DiskJob until the
	// producer's exit.
	renewal := maintainAdmission(procCtx, admission, deps.HeartbeatInterval)
	child, err := deps.Processes.Start(renewal.Context(), step.Tool.BinaryPath, argv, workDir, filepath.Join(workDir, "stdout.log"), filepath.Join(workDir, "stderr.log"))
	if err != nil {
		cancel()
		return Record{}, fmt.Errorf("start pinned llama-quantize: %w", err)
	}
	// The producer now owns durable state. Settlement after it stops must not
	// depend on the request context, which an interruption cancels by
	// definition: a canceled settlement would leave the job unrecoverable.
	settleCtx, settleCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer settleCancel()
	mayRelease = false
	if err := VerifyManagedToolPin(step.Tool, deps.ResourceDataDir); err != nil {
		cancel()
		stopErr := child.Stop(context.Background())
		verifyErr := child.VerifyStopped(context.Background())
		if verifyErr == nil {
			mayRelease = true
		}
		return Record{}, errors.Join(fmt.Errorf("quantizer tool pin changed across process start: %w", err), stopErr, verifyErr)
	}
	finalizePath := filepath.Join(workDir, "finalize.json")
	started := workerReceipt{Schema: WorkerReceiptSchema, JobID: jobID, PlanSHA256: record.PlanSHA256, StepID: step.ID, Attempt: attempt, Status: "running", Input: stage, Admission: admission.Receipt(), ExecutablePath: step.Tool.BinaryPath, ExecutableSHA256: step.Tool.BinarySHA256, Argv: argv, Config: config, WorkDir: workDir, OutputPath: outputTemp, FinalizationReceiptPath: finalizePath, PID: child.PID(), Incarnation: child.Incarnation(), StartedAt: startAt}
	startPath := filepath.Join(workDir, "start.json")
	startSHA, err := persistWorkerReceipt(startPath, started)
	if err != nil {
		cancel()
		stopErr := child.Stop(context.Background())
		return Record{}, errors.Join(err, stopErr)
	}
	record.ProcessID, record.ProcessStart = child.PID(), child.Incarnation()
	next, err = record.Advance(StateRunning, "quantizer-started", startPath, startSHA, startAt)
	if err != nil {
		cancel()
		stopErr := child.Stop(context.Background())
		return Record{}, errors.Join(err, stopErr)
	}
	next.ProcessID, next.ProcessStart = child.PID(), child.Incarnation()
	if err := deps.Store.CompareAndSwap(settleCtx, record.Version, next); err != nil {
		cancel()
		stopErr := child.Stop(context.Background())
		return Record{}, errors.Join(err, stopErr)
	}
	record = next

	waitErr := child.Wait()
	renewal.StopRenew()
	cancel()
	if lost := renewal.Lost(); lost != nil {
		waitErr = errors.Join(waitErr, fmt.Errorf("variant admission renewal failed: %w", lost))
	}
	if err := child.VerifyStopped(settleCtx); err != nil {
		return Record{}, fmt.Errorf("quantizer stop could not be verified; retaining worker receipts and admission: %w", err)
	}

	stoppedAt := deps.Now()
	stopped := started
	stopped.StoppedAt, stopped.StopVerified = stoppedAt, true
	if waitErr != nil {
		stopped.Status, stopped.ExitError = "interrupted", waitErr.Error()
	} else {
		stopped.Status = "process-exited"
	}
	stopPath := filepath.Join(workDir, "stop.json")
	if waitErr != nil {
		diskSamples, measureErr := measureDiskPaths(record.Plan.DiskPaths)
		if measureErr != nil {
			return Record{}, errors.Join(fmt.Errorf("quantizer interrupted: %w", waitErr), measureErr)
		}
		disk, settleErr := admission.Complete(settleCtx, diskSamples)
		if settleErr != nil || disk.Status != "completed" {
			return Record{}, errors.Join(fmt.Errorf("quantizer interrupted: %w", waitErr), errors.New("interrupted variant DiskJob could not be completed"), settleErr)
		}
		diskCompleted = true
		stopped.DiskJob = disk
		stopSHA, err := persistWorkerReceipt(stopPath, stopped)
		if err != nil {
			return Record{}, err
		}
		settledRecord, advanceErr := record.Advance(StateInterrupted, "quantizer-stopped-for-recovery", stopPath, stopSHA, stoppedAt)
		if advanceErr == nil {
			advanceErr = deps.Store.CompareAndSwap(settleCtx, record.Version, settledRecord)
		}
		if advanceErr != nil {
			return Record{}, errors.Join(fmt.Errorf("quantizer failed: %w", waitErr), advanceErr)
		}
		mayRelease = true
		if err := admission.Release(settleCtx); err != nil {
			return Record{}, errors.Join(fmt.Errorf("quantizer interrupted: %w", waitErr), fmt.Errorf("release settled host claims: %w", err))
		}
		settled = true
		return settledRecord, fmt.Errorf("quantizer interrupted after verified stop; partial output retained for a new admitted attempt: %w", waitErr)
	}
	_, err = persistWorkerReceipt(stopPath, stopped)
	if err != nil {
		return Record{}, err
	}
	if err := verifyGGUFFile(outputTemp); err != nil {
		stopped.Status, stopped.ExitError = "failed-output-validation", err.Error()
		_, _ = persistWorkerReceipt(stopPath, stopped)
		return Record{}, err
	}
	outputSHA, outputBytes, err := hashNoFollow(outputTemp)
	if err != nil {
		return Record{}, err
	}
	if err := os.MkdirAll(filepath.Dir(outputFinal), 0o700); err != nil {
		return Record{}, err
	}
	if err := verifyOwnedParent(filepath.Dir(outputFinal)); err != nil {
		return Record{}, err
	}
	if _, err := os.Lstat(outputFinal); err == nil {
		return Record{}, errors.New("variant output appeared during transform; refusing replacement")
	} else if !errors.Is(err, os.ErrNotExist) {
		return Record{}, err
	}
	output := ArtifactPin{Source: record.Plan.Base.Source, Revision: record.Plan.Base.Revision, Format: "gguf", Architecture: record.Plan.Base.Architecture, Files: []FilePin{{Path: filepath.Base(outputFinal), SHA256: outputSHA, Bytes: outputBytes}}}
	finalized := started
	finalized.Status, finalized.StoppedAt, finalized.StopVerified = "output-finalizing", stoppedAt, true
	finalized.OutputPath, finalized.Output = outputFinal, &output
	if _, err := persistWorkerReceipt(finalizePath, finalized); err != nil {
		return Record{}, err
	}
	if err := os.Rename(outputTemp, outputFinal); err != nil {
		return Record{}, err
	}
	if err := verifyGGUFFile(outputFinal); err != nil {
		return Record{}, fmt.Errorf("verify atomically published GGUF output: %w", err)
	}
	diskSamples, err := measureDiskPaths(record.Plan.DiskPaths)
	if err != nil {
		return Record{}, err
	}
	disk, err := admission.Complete(settleCtx, diskSamples)
	if err != nil {
		return Record{}, fmt.Errorf("complete measured variant DiskJob after verified process stop: %w", err)
	}
	if disk.Status != "completed" {
		return Record{}, errors.New("variant worker DiskJob did not reach completed status")
	}
	diskCompleted = true
	mayRelease = true
	finalized.Status, finalized.DiskJob = "output-committed", disk
	finalSHA, err := persistWorkerReceipt(finalizePath, finalized)
	if err != nil {
		return Record{}, err
	}
	current, err := deps.Store.Load(settleCtx, jobID)
	if err != nil {
		return Record{}, err
	}
	current, err = current.CompleteStep(step.ID, output, finalizePath, finalSHA, stoppedAt)
	if err != nil {
		return Record{}, err
	}
	if err := deps.Store.CompareAndSwap(settleCtx, record.Version, current); err != nil {
		return Record{}, err
	}
	verified, err := current.Advance(StateVerified, "all-transform-outputs-verified", finalizePath, finalSHA, stoppedAt)
	if err != nil {
		return Record{}, err
	}
	if err := deps.Store.CompareAndSwap(settleCtx, current.Version, verified); err != nil {
		return Record{}, err
	}
	if err := admission.Release(settleCtx); err != nil {
		return Record{}, fmt.Errorf("release completed variant worker host claims: %w", err)
	}
	mayRelease = false
	settled = true
	return verified, nil
}

func validateQuantizeWorkerPlan(plan Plan) error {
	if err := plan.Validate(); err != nil {
		return err
	}
	if len(plan.Steps) != 1 || plan.Steps[0].Operation != "quantize" || plan.Base.Format != "gguf" || len(plan.Base.Files) != 1 || len(plan.Steps[0].InputSHA256) != 1 || plan.Steps[0].InputSHA256[0] != plan.Base.Files[0].SHA256 || plan.Steps[0].OutputFormat != "gguf" {
		return errors.New("managed quantizer currently requires exactly one single-file GGUF source step")
	}
	switch plan.Steps[0].VariantLabel {
	case "Q4_0", "Q5_0", "Q4_K_M", "Q5_K_M":
	default:
		return errors.New("managed quantizer supports only the pinned Q4/Q5 GGUF variant labels")
	}
	if want := QuantizeConfigDigest(plan.Steps[0], plan.Base.Files[0].SHA256); plan.Steps[0].ConfigSHA256 != want {
		return errors.New("quantize step config digest does not match its structured type, thread count, input and output fields")
	}
	return nil
}

// maintainAdmission renews an admission while its producer runs.
func maintainAdmission(ctx context.Context, admission WorkerAdmission, interval time.Duration) *capacity.Scope {
	if interval > 0 {
		return capacity.MaintainWithInterval(ctx, admission, interval)
	}
	return capacity.Maintain(ctx, admission)
}

func verifyWorkerAdmission(receipt WorkerAdmissionReceipt, plan Plan, workDir string) error {
	if receipt.LeaseID == "" || receipt.RAM.ClaimID == "" || receipt.RAM.Generation <= 0 || receipt.RAM.Kind != "ram" || receipt.RAM.Status != "granted" || receipt.RAM.Amount < plan.RAMPeakBytes || receipt.CPU.ClaimID == "" || receipt.CPU.Generation <= 0 || receipt.CPU.Kind != "cpu" || receipt.CPU.Status != "granted" || receipt.CPU.Amount != quantizeWorkerCPUUnits || receipt.RAM.OwnerID == "" || receipt.RAM.OwnerID != receipt.CPU.OwnerID {
		return errors.New("variant worker requires fresh granted RAM and CPU claims that cover the pinned plan")
	}
	attempt, attemptErr := strconv.Atoi(strings.TrimPrefix(filepath.Base(workDir), "attempt-"))
	expectedDiskJobID := workerDiskJobID(plan.JobID, attempt)
	if attemptErr != nil || attempt <= 0 || receipt.Attempt != attempt || receipt.LeaseExpiresAt.IsZero() || !receipt.LeaseExpiresAt.After(time.Now()) || receipt.DiskJob.ID == "" || receipt.DiskJob.OwnerID != workerDiskOwner || receipt.DiskJob.JobID != expectedDiskJobID || receipt.DiskJob.Status != "active" || !receipt.DiskJob.HeartbeatDeadline.After(time.Now()) {
		return errors.New("variant worker requires an active exact-job shared DiskJob receipt")
	}
	if len(receipt.Paths) != len(plan.DiskPaths) {
		return errors.New("variant worker admission paths differ from the immutable plan")
	}
	if receipt.Attempt <= 0 || receipt.DiskJob.JobID != workerDiskJobID(plan.JobID, receipt.Attempt) {
		return errors.New("variant DiskJob does not bind the exact job attempt")
	}
	if len(receipt.DiskJob.Paths) != len(plan.DiskPaths) {
		return errors.New("active DiskJob path receipts differ from the immutable plan")
	}
	diskPathByName := make(map[string]capacity.DiskJobPathReceipt, len(receipt.DiskJob.Paths))
	for _, diskPath := range receipt.DiskJob.Paths {
		diskPathByName[filepath.Clean(diskPath.Path)] = diskPath
	}
	for i, path := range plan.DiskPaths {
		if receipt.Paths[i] != path {
			return errors.New("variant worker admission path or peak differs from the immutable plan")
		}
		diskPath, exists := diskPathByName[path.Path]
		if !exists || diskPath.PeakBytes != path.PeakBytes {
			return errors.New("active DiskJob receipt path or peak differs from the immutable plan")
		}
	}
	covered := false
	for _, path := range plan.DiskPaths {
		if pathWithin(path.Path, workDir) {
			covered = true
		}
	}
	if !covered {
		return errors.New("variant worker staging directory is outside every admitted disk path")
	}
	return nil
}

func workerDiskRoot(plan Plan) (string, error) {
	for _, item := range plan.DiskPaths {
		if pathWithin(item.Path, plan.ArtifactPath) && pathWithin(item.Path, filepath.Join(filepath.Dir(plan.ArtifactPath), ".variant-jobs", plan.JobID)) {
			info, err := os.Lstat(item.Path)
			if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				return "", errors.New("variant worker admitted disk root must already exist as a real directory")
			}
			return item.Path, nil
		}
	}
	return "", errors.New("variant worker artifact and staging directory must share a declared disk root")
}

func countWorkerAttempts(record Record) int {
	count := 0
	for _, event := range record.Events {
		if event.Phase == "quantizer-started" {
			count++
		}
	}
	return count + 1
}

const maxVariantJobGrowthBytes = int64(25 << 30)

func verifyJobGrowthBudget(workerRoot string, paths []DiskPath) error {
	var retained int64
	if _, err := os.Lstat(workerRoot); err == nil {
		size, _, err := measureStage(workerRoot)
		if err != nil {
			return fmt.Errorf("measure retained variant attempt files: %w", err)
		}
		retained = size
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var peak int64
	for _, path := range paths {
		if path.PeakBytes < 0 || peak > maxVariantJobGrowthBytes-path.PeakBytes {
			return errors.New("variant plan disk peaks exceed the 25 GiB job growth ceiling")
		}
		peak += path.PeakBytes
	}
	if retained > maxVariantJobGrowthBytes-peak {
		return errors.New("retained interrupted attempts plus this transform exceed the 25 GiB job growth ceiling")
	}
	return nil
}

func workerDiskJobID(jobID string, attempt int) string {
	digest := sha256.Sum256([]byte(jobID))
	return fmt.Sprintf("variant-%x-attempt-%03d", digest[:8], attempt)
}

func persistWorkerReceipt(path string, value any) (string, error) {
	body, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".worker-*.tmp")
	if err != nil {
		return "", err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if _, err := tmp.Write(append(body, '\n')); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(name, path); err != nil {
		return "", err
	}
	sha := sha256.Sum256(append(body, '\n'))
	return hex.EncodeToString(sha[:]), nil
}

func verifyOwnedDirectory(path string) error {
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0o077 != 0 {
		return errors.New("variant worker directory must be owner-only and cannot be a symlink")
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || resolved != path {
		return errors.New("variant worker directory resolves through a symlink")
	}
	return nil
}

func verifyOwnedParent(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return errors.New("variant output parent must be canonical absolute")
	}
	for current := path; current != filepath.Dir(current); current = filepath.Dir(current) {
		info, err := os.Lstat(current)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("variant output parent contains a missing path or symlink")
		}
	}
	return nil
}

func verifyGGUFFile(path string) error {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() < 4 {
		return errors.New("quantizer output must be a non-empty regular GGUF file")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var magic [4]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil || string(magic[:]) != "GGUF" {
		return errors.New("quantizer output does not have a GGUF header")
	}
	opened, err := f.Stat()
	named, pathErr := os.Lstat(path)
	if err != nil || pathErr != nil || !os.SameFile(info, opened) || !os.SameFile(opened, named) || named.Mode()&os.ModeSymlink != 0 {
		return errors.New("quantizer output changed while validating its GGUF header")
	}
	return nil
}

func measureDiskPaths(paths []DiskPath) ([]capacity.DiskJobPathSample, error) {
	samples := make([]capacity.DiskJobPathSample, 0, len(paths))
	for _, declared := range paths {
		var size int64
		info, err := os.Lstat(declared.Path)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return nil, errors.New("cannot measure a missing or symlinked admitted DiskJob path")
		}
		if info.IsDir() {
			err = filepath.WalkDir(declared.Path, func(path string, entry os.DirEntry, walkErr error) error {
				if walkErr != nil {
					return walkErr
				}
				if entry.Type()&os.ModeSymlink != 0 {
					return errors.New("admitted DiskJob path contains a symlink")
				}
				if entry.IsDir() {
					return nil
				}
				child, statErr := entry.Info()
				if statErr != nil || !child.Mode().IsRegular() || size > int64(^uint64(0)>>1)-child.Size() {
					return errors.New("admitted DiskJob path contains an unsupported or oversized file")
				}
				size += child.Size()
				return nil
			})
		} else if info.Mode().IsRegular() {
			size = info.Size()
		} else {
			return nil, errors.New("admitted DiskJob path is not a regular file or directory")
		}
		if err != nil {
			return nil, err
		}
		samples = append(samples, capacity.DiskJobPathSample{Path: declared.Path, Bytes: size})
	}
	return samples, nil
}

func recoverRunningWorker(ctx context.Context, record Record, deps WorkerDeps) (Record, error) {
	if deps.Now == nil {
		deps.Now = func() time.Time { return time.Now().UTC() }
	}
	if len(record.Events) == 0 {
		return Record{}, errors.New("running variant job has no durable start event")
	}
	start := record.Events[len(record.Events)-1]
	if start.Phase != "quantizer-started" || !canonicalAbsRef(start.Receipt) {
		return Record{}, errors.New("running variant job has no exact producer start receipt")
	}
	if err := verifyReceiptDigest(start.Receipt, start.ReceiptSHA256); err != nil {
		return Record{}, fmt.Errorf("verify quantizer start receipt: %w", err)
	}
	var receipt workerReceipt
	body, err := os.ReadFile(start.Receipt)
	if err != nil || json.Unmarshal(body, &receipt) != nil || receipt.Schema != WorkerReceiptSchema || receipt.JobID != record.Plan.JobID || receipt.PlanSHA256 != record.PlanSHA256 || receipt.PID != record.ProcessID || receipt.Incarnation != record.ProcessStart {
		return Record{}, errors.New("running variant job start receipt does not bind its exact producer incarnation")
	}
	live, err := deps.Processes.Observe(ctx, record.ProcessID, record.ProcessStart, receipt.ExecutablePath, receipt.Argv)
	if err != nil {
		return Record{}, err
	}
	if live {
		return Record{}, ErrWorkerAlreadyRunning
	}
	if receipt.FinalizationReceiptPath != "" {
		if _, statErr := os.Lstat(receipt.FinalizationReceiptPath); statErr == nil {
			return recoverFinalizingWorker(ctx, record, receipt, deps)
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return Record{}, statErr
		}
	}
	admission, err := deps.Admitter.Reattach(ctx, receipt.Admission)
	if err != nil {
		return persistUnsettledStop(ctx, record, receipt, deps, fmt.Errorf("reattach exact stopped quantizer admission before recovery: %w", err))
	}
	samples, err := measureDiskPaths(record.Plan.DiskPaths)
	if err != nil {
		return persistUnsettledStop(ctx, record, receipt, deps, err)
	}
	disk, err := admission.Complete(ctx, samples)
	if err != nil || disk.Status != "completed" {
		return persistUnsettledStop(ctx, record, receipt, deps, errors.Join(errors.New("prior quantizer is stopped but its DiskJob could not be settled"), err))
	}
	receipt.Status, receipt.StopVerified, receipt.StoppedAt, receipt.DiskJob = "recovered-stopped", true, deps.Now(), disk
	stopPath := filepath.Join(receipt.WorkDir, "stop.json")
	stopSHA, err := persistWorkerReceipt(stopPath, receipt)
	if err != nil {
		return Record{}, err
	}
	interrupted, err := record.Advance(StateInterrupted, "recovered-stopped-quantizer", stopPath, stopSHA, receipt.StoppedAt)
	if err != nil {
		return Record{}, err
	}
	if err := deps.Store.CompareAndSwap(ctx, record.Version, interrupted); err != nil {
		return Record{}, err
	}
	if err := admission.Release(context.WithoutCancel(ctx)); err != nil {
		return interrupted, fmt.Errorf("recovered stop recorded but host claim release failed: %w", err)
	}
	return interrupted, errors.New("previous quantizer was stopped and settled; rerun to begin a fresh admitted attempt")
}

// recoverFinalizingWorker finishes a transform whose producer stopped and
// whose immutable output was atomically published, even if a later disk or
// ledger write failed. It verifies the durable intent and digest before
// settling any resource or ledger state, and never launches a second producer.
func recoverFinalizingWorker(ctx context.Context, record Record, start workerReceipt, deps WorkerDeps) (Record, error) {
	if !canonicalAbsRef(start.WorkDir) || !canonicalAbsRef(start.FinalizationReceiptPath) || filepath.Dir(filepath.Clean(start.FinalizationReceiptPath)) != filepath.Clean(start.WorkDir) {
		return Record{}, errors.New("finalization receipt path is not an exact child of the admitted work directory")
	}
	info, err := os.Lstat(start.FinalizationReceiptPath)
	if err != nil {
		return Record{}, err
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return Record{}, errors.New("finalization receipt must be a regular non-symlink file")
	}
	if _, _, err := hashNoFollow(start.FinalizationReceiptPath); err != nil {
		return Record{}, fmt.Errorf("read finalization receipt: %w", err)
	}
	body, err := os.ReadFile(start.FinalizationReceiptPath)
	if err != nil {
		return Record{}, err
	}
	var finalize workerReceipt
	if err := json.Unmarshal(body, &finalize); err != nil || finalize.Schema != WorkerReceiptSchema || finalize.JobID != record.Plan.JobID || finalize.PlanSHA256 != record.PlanSHA256 || finalize.StepID != record.Plan.Steps[0].ID || finalize.Attempt != start.Attempt || finalize.PID != start.PID || finalize.Incarnation != start.Incarnation || !finalize.StopVerified || finalize.Output == nil || finalize.OutputPath != record.Plan.ArtifactPath || finalize.ExecutableSHA256 != record.Plan.Steps[0].Tool.BinarySHA256 {
		return Record{}, errors.New("finalization receipt does not bind the stopped exact worker and immutable plan")
	}
	if err := VerifyManagedToolPin(record.Plan.Steps[0].Tool, deps.ResourceDataDir); err != nil {
		return Record{}, fmt.Errorf("revalidate quantizer pin during output recovery: %w", err)
	}
	req := StageRequirement{SourceID: record.Plan.Base.Source, SourceRevision: record.Plan.Base.Revision, SourceSHA256: record.Plan.Base.Files[0].SHA256, SourceBytes: record.Plan.Base.Files[0].Bytes}
	stage, err := deps.Stage.Verify(ctx, req)
	if err != nil {
		return Record{}, fmt.Errorf("revalidate LM7 input during output recovery: %w", err)
	}
	if err := VerifyStageEvidence(stage, req); err != nil || stage.Requirement != finalize.Input.Requirement || stage.StagedSHA256 != finalize.Input.StagedSHA256 || stage.StagedPath != finalize.Input.StagedPath {
		return Record{}, errors.Join(errors.New("LM7 stage evidence changed during output recovery"), err)
	}
	if len(finalize.Output.Files) != 1 || finalize.Output.Files[0].SHA256 == "" || finalize.Output.Files[0].Bytes <= 0 {
		return Record{}, errors.New("finalization receipt has no exact output digest and byte count")
	}
	if _, err := os.Lstat(record.Plan.ArtifactPath); errors.Is(err, os.ErrNotExist) {
		if !canonicalAbsRef(start.OutputPath) || filepath.Dir(start.OutputPath) != start.WorkDir {
			return Record{}, errors.New("finalization recovery temporary path is not inside the admitted work directory")
		}
		sha, size, hashErr := hashNoFollow(start.OutputPath)
		if hashErr != nil || sha != finalize.Output.Files[0].SHA256 || size != finalize.Output.Files[0].Bytes {
			return Record{}, errors.Join(errors.New("finalization temporary output does not match its durable digest"), hashErr)
		}
		if err := verifyGGUFFile(start.OutputPath); err != nil {
			return Record{}, err
		}
		if err := os.Rename(start.OutputPath, record.Plan.ArtifactPath); err != nil {
			return Record{}, err
		}
	} else if err != nil {
		return Record{}, err
	}
	sha, size, err := hashNoFollow(record.Plan.ArtifactPath)
	if err != nil || sha != finalize.Output.Files[0].SHA256 || size != finalize.Output.Files[0].Bytes {
		return Record{}, errors.Join(errors.New("published output does not match its durable finalization digest"), err)
	}
	if err := verifyGGUFFile(record.Plan.ArtifactPath); err != nil {
		return Record{}, err
	}
	admission, err := deps.Admitter.Reattach(ctx, start.Admission)
	if err != nil {
		return Record{}, fmt.Errorf("reattach stopped worker admission to finish output: %w", err)
	}
	samples, err := measureDiskPaths(record.Plan.DiskPaths)
	if err != nil {
		return Record{}, err
	}
	disk, err := admission.Complete(ctx, samples)
	if err != nil || disk.Status != "completed" {
		return Record{}, errors.Join(errors.New("output exists but DiskJob completion remains unverified"), err)
	}
	finalize.Status, finalize.DiskJob = "output-committed", disk
	finalSHA, err := persistWorkerReceipt(start.FinalizationReceiptPath, finalize)
	if err != nil {
		return Record{}, err
	}
	current, err := deps.Store.Load(ctx, record.Plan.JobID)
	if err != nil {
		return Record{}, err
	}
	if len(current.Completed) == 0 {
		current, err = current.CompleteStep(finalize.StepID, *finalize.Output, start.FinalizationReceiptPath, finalSHA, finalize.StoppedAt)
		if err != nil {
			return Record{}, err
		}
		if err := deps.Store.CompareAndSwap(ctx, record.Version, current); err != nil {
			return Record{}, err
		}
	} else if current.Completed[0].Output.Files[0].SHA256 != sha || current.Completed[0].ReceiptRef != start.FinalizationReceiptPath {
		return Record{}, errors.New("existing completed step does not match recovered immutable output")
	}
	verified, err := current.Advance(StateVerified, "recovered-finalized-transform-output", start.FinalizationReceiptPath, finalSHA, deps.Now())
	if err != nil {
		return Record{}, err
	}
	if err := deps.Store.CompareAndSwap(ctx, current.Version, verified); err != nil {
		return Record{}, err
	}
	if err := admission.Release(ctx); err != nil {
		return verified, fmt.Errorf("output verified but recovered capacity release failed: %w", err)
	}
	return verified, nil
}

func persistUnsettledStop(ctx context.Context, record Record, receipt workerReceipt, deps WorkerDeps, cause error) (Record, error) {
	if deps.Now == nil {
		deps.Now = func() time.Time { return time.Now().UTC() }
	}
	receipt.Status, receipt.StopVerified, receipt.StoppedAt, receipt.ExitError = "recovered-stopped-unsettled", true, deps.Now(), cause.Error()
	stopPath := filepath.Join(receipt.WorkDir, "stop.json")
	stopSHA, err := persistWorkerReceipt(stopPath, receipt)
	if err != nil {
		return Record{}, errors.Join(cause, err)
	}
	interrupted, err := record.Advance(StateInterrupted, "recovered-stop-awaiting-resource-settlement", stopPath, stopSHA, receipt.StoppedAt)
	if err != nil {
		return Record{}, errors.Join(cause, err)
	}
	if err := deps.Store.CompareAndSwap(ctx, record.Version, interrupted); err != nil {
		return Record{}, errors.Join(cause, err)
	}
	return interrupted, fmt.Errorf("quantizer stop is verified but DiskJob/capacity settlement remains pending: %w", cause)
}

// ExecSupervisor runs one exact executable/argv in the admitted working tree.
// Logs are owner-only files, and process observation binds PID incarnation,
// executable and NUL-delimited command line on Linux.
type ExecSupervisor struct{}

type execManagedProcess struct {
	cmd         *exec.Cmd
	pid         int
	incarnation string
	mu          sync.Mutex
	waitErr     error
	waited      bool
}

func (ExecSupervisor) Start(ctx context.Context, executable string, argv []string, workDir, stdoutPath, stderrPath string) (ManagedProcess, error) {
	if !canonicalAbsRef(executable) || !pathWithin(filepath.Dir(executable), executable) || !canonicalAbsRef(workDir) || !canonicalAbsRef(stdoutPath) || !canonicalAbsRef(stderrPath) || !pathWithin(workDir, stdoutPath) || !pathWithin(workDir, stderrPath) {
		return nil, errors.New("quantizer executable, working directory and logs must be canonical owner paths")
	}
	stdout, err := os.OpenFile(stdoutPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	stderr, err := os.OpenFile(stderrPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		_ = stdout.Close()
		return nil, err
	}
	cmd := exec.CommandContext(ctx, executable, argv...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = workDir, stdout, stderr
	if err := cmd.Start(); err != nil {
		_ = stdout.Close()
		_ = stderr.Close()
		return nil, err
	}
	_ = stdout.Close()
	_ = stderr.Close()
	incarnation, err := process.Incarnation(cmd.Process.Pid)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, err
	}
	if runtime.GOOS == "linux" && !launchedAsRequested(cmd.Process.Pid, executable, argv) {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, errors.New("started quantizer executable or argv does not match the exact launch request")
	}
	return &execManagedProcess{cmd: cmd, pid: cmd.Process.Pid, incarnation: incarnation}, nil
}

// launchedAsRequested reads the live process's executable and argv back from
// /proc and compares them with the launch request. Right after exec the kernel
// can briefly report an empty command line for a live process, and under host
// load that window is long enough to be hit; an empty reading is retried for a
// short, bounded time and any non-empty mismatch is final.
func launchedAsRequested(pid int, executable string, argv []string) bool {
	want := append([]string{executable}, argv...)
	deadline := time.Now().Add(2 * time.Second)
	for {
		actualExe, exeErr := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
		cmdline, cmdErr := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
		if exeErr != nil || cmdErr != nil {
			return false
		}
		if len(cmdline) > 0 || time.Now().After(deadline) {
			return actualExe == executable && sameArgv(splitNUL(cmdline), want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (p *execManagedProcess) PID() int            { return p.pid }
func (p *execManagedProcess) Incarnation() string { return p.incarnation }
func (p *execManagedProcess) Wait() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.waited {
		return p.waitErr
	}
	p.waitErr = p.cmd.Wait()
	p.waited = true
	return p.waitErr
}
func (p *execManagedProcess) Stop(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := process.Incarnation(p.pid); err != nil {
		return nil
	}
	if err := p.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	_ = p.Wait()
	return nil
}
func (p *execManagedProcess) VerifyStopped(context.Context) error {
	if runtime.GOOS != "linux" {
		return errors.New("quantizer stop verification is unsupported on this platform")
	}
	statPath := fmt.Sprintf("/proc/%d/stat", p.pid)
	if _, err := os.Stat(statPath); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return fmt.Errorf("inspect quantizer PID after stop: %w", err)
	}
	incarnation, err := process.Incarnation(p.pid)
	if err != nil {
		return fmt.Errorf("read quantizer process incarnation after stop: %w", err)
	}
	if incarnation == p.incarnation {
		return errors.New("quantizer process is still live")
	}
	return errors.New("quantizer PID changed incarnation before stop could be verified")
}

func (ExecSupervisor) Observe(_ context.Context, pid int, incarnation, executable string, argv []string) (bool, error) {
	if runtime.GOOS != "linux" {
		return false, errors.New("exact quantizer process reattachment is unsupported on this platform")
	}
	statPath := fmt.Sprintf("/proc/%d/stat", pid)
	if _, err := os.Stat(statPath); errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	actual, err := process.Incarnation(pid)
	if err != nil {
		return false, fmt.Errorf("read recorded quantizer process incarnation: %w", err)
	}
	if actual != incarnation {
		return false, errors.New("quantizer PID has been reused by another process incarnation")
	}
	if strings.HasPrefix(runtime.GOOS, "linux") {
		actualExe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
		if err != nil || actualExe != executable {
			return false, errors.New("recovered quantizer executable differs from its start receipt")
		}
		cmdline, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
		if err != nil || !sameArgv(splitNUL(cmdline), append([]string{executable}, argv...)) {
			return false, errors.New("recovered quantizer command line differs from its start receipt")
		}
	}
	return true, nil
}

func sameArgv(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func splitNUL(raw []byte) []string {
	parts := strings.Split(string(raw), "\x00")
	if len(parts) > 0 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}
