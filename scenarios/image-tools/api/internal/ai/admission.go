package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/schedule"
	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"

	"image-tools/internal/adapters"
	"image-tools/internal/backends"
	"image-tools/internal/capabilities"
	"image-tools/internal/capability"
	"image-tools/internal/capacity"
	"image-tools/internal/diskpolicy"
	"image-tools/internal/fetch"
	"image-tools/internal/jobs"
	"image-tools/internal/models"
)

type (
	executionAdmissionKey struct{}
	// operationMemoryContextKey marks a job whose RAM is already admitted, so a
	// warm worker does not double-claim.
	operationMemoryContextKey struct{}
	// computeReleaseKey carries the job's compute-claim release so a runner can
	// free GPU/RAM before a CPU-bound step (the mandatory safety review) that
	// would otherwise compete with the model it is reviewing.
	computeReleaseKey struct{}
	preparedExecution struct {
		model     models.Model
		selection backends.Selection
		payload   Payload
		// jobContext is the context the job was admitted under, before any
		// claim scoped its own: it outlives the claims' release.
		jobContext              context.Context
		finishInference         func(context.Context) error
		markDiskCleanupVerified func(bool)
	}
)

var ErrDiskOutputCleanupUnverified = errors.New("ai: output temporary-file cleanup is unverified")

// capacityActivityMetadataKey records whether the job's claims were reported
// active to the broker ("active"), or why not.
const (
	capacityActivityMetadataKey = "capacity_activity"
	// residentActivityMetadataKey is the same record for a warm worker's
	// long-lived resident claims.
	residentActivityMetadataKey = "capacity_resident_activity"
)

// reportActivity reports a group active or idle and describes the outcome for
// job meta. A failure is recorded, never returned: the work must not stop
// because the broker could not be told about it.
func reportActivity(ctx context.Context, group *leaseGroup, active bool) string {
	state := "idle"
	if active {
		state = "active"
	}
	if err := group.setActivity(context.WithoutCancel(ctx), active); err != nil {
		return "unreported: " + firstLine(err.Error())
	}
	return state
}

type warmGPUCapacityFallbackError struct{ detail string }

func (e *warmGPUCapacityFallbackError) Error() string { return e.detail }

func (e *warmGPUCapacityFallbackError) Unwrap() error { return jobs.ErrCapacityBusy }

func (e *Engine) ensureRuntimeModel(ctx context.Context, model models.Model, jobID string, autoAcquire bool) error {
	installed := e.deps.ModelInstalled(model.ID)
	revalidate := false
	if installed && autoAcquire && e.deps.ModelRuntimeReadiness != nil {
		ready, _ := e.deps.ModelRuntimeReadiness(ctx, model.ID)
		revalidate = !ready
	}
	if !installed || revalidate {
		if !autoAcquire || e.deps.AcquireModel == nil {
			return fmt.Errorf("%w: %q", ErrModelNotInstalled, model.ID)
		}
		// Acquisition (or revalidation of weights already on disk) precedes
		// every lease: it must not hold RAM, CPU or GPU claims, and the
		// installer needs the model's exclusive lease.
		if err := e.deps.AcquireModel(ctx, model.ID, jobID, jobs.AdmissionProgress(ctx)); err != nil {
			if errors.Is(err, jobs.ErrCapacityBusy) {
				return err
			}
			if errors.Is(err, models.ErrModelInUse) {
				return fmt.Errorf("%w: %w", jobs.ErrCapacityBusy, err)
			}
			return fmt.Errorf("%w: %q: %w", ErrModelNotInstalled, model.ID, err)
		}
	}
	return nil
}

// Admit is the single model-work admission boundary. The jobs scheduler owns
// the returned lease through execution and cleanup; direct engine consumers
// use this same boundary. Failed acquisition returns its partial ownership so
// every acquired resource is released before retry or terminal completion.
func (e *Engine) Admit(ctx context.Context, job jobs.Job) (jobs.Admission, error) {
	if job.Lane != jobs.LaneNetwork {
		if reason := schedule.MaintenanceReasonFor(e.deps.MaintenanceFile, time.Now(), job.Priority == jobs.PriorityInteractive); reason != "" {
			return jobs.Admission{}, fmt.Errorf("%w: %s", jobs.ErrCapacityBusy, reason)
		}
	}
	ctx = capacity.WithPriority(ctx, string(job.Priority))
	jobContext := ctx
	group := newLeaseGroup(ctx)
	meta := map[string]string{}
	// leaseGroup releases each part once and retries only the parts that failed,
	// so every outcome of this admission, including a refused or partial one,
	// is safe for the scheduler to release again after a contended ledger call.
	admission := jobs.Admission{Context: ctx, Release: group.release, ReleaseRetryable: true, Meta: meta}
	var pl Payload
	if err := json.Unmarshal(job.Payload, &pl); err != nil {
		return admission, fmt.Errorf("ai: decode payload: %w", err)
	}
	if pl.Backend == "" {
		return admission, errors.New("ai: job payload has no resolved provider; the jobs recovery boundary must fail legacy nonterminal jobs before admission")
	}
	model, ok := e.effectiveRegistry(ctx).ByID(pl.ModelID)
	if !ok {
		return admission, fmt.Errorf("ai: model %q not in registry", pl.ModelID)
	}
	if err := e.ensureRuntimeModel(ctx, model, job.ID, pl.AutoAcquire); err != nil {
		return admission, err
	}
	if e.deps.ModelRuntimeReadiness != nil {
		if ready, state := e.deps.ModelRuntimeReadiness(ctx, model.ID); !ready {
			return admission, fmt.Errorf("%w: %q (%s)", ErrModelNotRuntimeReady, model.ID, state)
		}
	}
	host, err := e.deps.Probe.Inventory(ctx)
	if err != nil {
		return admission, fmt.Errorf("ai: recheck host support for %q: %w", model.ID, err)
	}
	if !model.SupportsHost(host) {
		return admission, fmt.Errorf("%w: %q (%s/%s)", ErrModelUnsupportedHost, model.ID, host.OS, host.Arch)
	}
	if pl.RequireGPU && e.deps.Capacity == nil {
		return admission, fmt.Errorf("%w: capacity manager is unavailable", ErrGPURequired)
	}

	// The previous GPU worker exited and its leases were released before the
	// scheduler persisted this bounded retry hint. Re-admit CPU resources anew;
	// explicit GPU requirements and GPU-only models always take precedence.
	if job.Meta[jobs.MetaCapacityRetryDevice] == "cpu" && !pl.RequireGPU && model.Hardware.CPUCapable {
		pl.GPU = false
		pl.GPUUUID = ""
		meta["capacity_fallback"] = "cpu_after_gpu_oom"
	}

	bsel, err := e.deps.Backends.RevalidateProvider(ctx, backends.SelectRequest{
		Operation:       job.Operation,
		GPUViable:       pl.GPU,
		AllowBYOK:       pl.AllowBYOK,
		RequireAdapters: len(pl.Adapters) > 0,
	}, pl.Backend)
	if err != nil {
		return admission, err
	}
	if pl.RequireGPU && bsel.Tier != backends.TierLocalGPU {
		return admission, fmt.Errorf("%w for operation %q with model %q", ErrGPURequired, job.Operation, model.ID)
	}
	if bsel.Tier == backends.TierBYOK {
		// The consent rule is checked again at execution: the route may have been
		// pinned, re-routed or recovered since submit, and sending an
		// identity-altering request to another party is not undoable either.
		if blocked, why := e.consentBlocks(ctx, job.Operation, string(capability.ConsentWeightFor(job.Operation)), pl.ConsentAffirmed || pl.ConsentWaived, nil); blocked {
			return admission, fmt.Errorf("%w: %s", ErrConsentRequired, why)
		}
		// Billing is the one effect that cannot be rolled back, so the caps are
		// checked again here, at the moment before it can happen.
		if err := e.admitCloudSpend(ctx, job, pl); err != nil {
			return admission, err
		}
	}
	if bsel.Tier == backends.TierLocalCPU && !model.Hardware.CPUCapable {
		return admission, fmt.Errorf("ai: model %q has no CPU execution path on the current backend", model.ID)
	}
	// A queued GPU selection can outlive the capacity broker, including across
	// service recovery. Never execute it without a current device lease.
	if bsel.Tier == backends.TierLocalGPU && e.deps.Capacity == nil {
		if !model.Hardware.CPUCapable {
			return admission, fmt.Errorf("%w: GPU capacity manager unavailable and model %q has no CPU execution path", jobs.ErrCapacityBusy, model.ID)
		}
		bsel, err = e.selectLocalCPUFallback(ctx, job.Operation, bsel.Provider.Name(), len(pl.Adapters) > 0)
		if err != nil {
			return admission, err
		}
		pl.GPUUUID = ""
		meta["capacity_fallback"] = "cpu"
		meta["capacity_fallback_reason"] = "GPU capacity manager unavailable"
	}
	if bsel.Tier == backends.TierLocalGPU && modelVRAMClaimBytes(model) <= 0 {
		if pl.RequireGPU {
			return admission, fmt.Errorf("%w: model %q has no declared GPU memory budget", ErrGPURequired, model.ID)
		}
		if !model.Hardware.CPUCapable {
			return admission, fmt.Errorf("ai: model %q has no declared GPU memory budget or CPU execution path", model.ID)
		}
		e.deps.Logger.Printf("ai: model %q has no declared GPU memory budget; using CPU", model.ID)
		bsel, err = e.selectLocalCPUFallback(ctx, job.Operation, bsel.Provider.Name(), len(pl.Adapters) > 0)
		if err != nil {
			return admission, err
		}
	}

	// A gateway-served model runs on the gateway's own capacity broker and has the
	// gateway-local tier: this job only waits on the call, so it claims no CPU or
	// RAM of its own.
	local := bsel.Tier == backends.TierLocalCPU || bsel.Tier == backends.TierLocalGPU
	if e.deps.Disk == nil {
		return admission, errors.New("ai: shared host disk admission is unavailable; refusing output generation")
	}
	if local && e.deps.Memory != nil {
		if err := validateModelMemoryBudget(model); err != nil {
			return admission, err
		}
	}
	// Acquire safety-review weights after validating the execution route and
	// before taking job leases or producing output.
	if err := e.acquireReviewModels(ctx, job, model.CapabilityLabels.NSFWCapable); err != nil {
		return admission, err
	}
	if e.deps.Disk != nil {
		rootProvider, ok := e.deps.Store.(interface {
			ReservationRoot(context.Context) (string, error)
		})
		if !ok {
			return admission, errors.New("ai: blob store does not expose its routed output filesystem for disk admission")
		}
		outputRoot, err := rootProvider.ReservationRoot(ctx)
		if err != nil {
			return admission, fmt.Errorf("ai: resolve output filesystem for disk admission: %w", err)
		}
		inputPixels, err := e.diskInputPixelCounts(ctx, pl)
		if err != nil {
			return admission, err
		}
		outputPeak, tempPeak, err := estimateDiskPeakForInputs(pl, inputPixels)
		if err != nil {
			return admission, err
		}
		floor := diskpolicy.Resolve(os.Getenv)
		lease, err := e.deps.Disk.ReserveDiskJob(ctx, floor.Request(
			// The jobs scheduler can re-run admission for the same durable job
			// after a capacity-busy refusal. Disk receipts are immutable and
			// owner/job keys are unique, so give each admission attempt a distinct
			// job key while keeping the owner tied to the durable image job.
			"image-tools:"+job.ID, job.ID+"/admission/"+uuid.NewString(),
			[]sharedcapacity.DiskJobPath{
				{Path: outputRoot, Role: "generated-output-and-publication", PeakBytes: outputPeak},
				{Path: os.TempDir(), Role: "worker-temporary-files", PeakBytes: tempPeak},
			},
		))
		if err != nil {
			return admission, diskAdmissionError(err, outputRoot, outputPeak+tempPeak, floor)
		}
		if lease == nil {
			return admission, errors.New("ai: disk admission returned no job lease")
		}
		group.renew("disk job", lease)
		reservation := lease.Reservation()
		meta["disk_job_reservation_id"] = reservation.ID
		meta["disk_job_attempt_id"] = reservation.JobID
		meta["disk_job_filesystems"] = strconv.Itoa(len(reservation.Filesystems))
		for i, filesystem := range reservation.Filesystems {
			prefix := fmt.Sprintf("disk_job_filesystem_%d_", i)
			meta[prefix+"id"] = filesystem.FilesystemID
			meta[prefix+"peak_bytes"] = strconv.FormatInt(filesystem.PeakBytes, 10)
			meta[prefix+"available_bytes"] = strconv.FormatInt(filesystem.AvailableBytes, 10)
			meta[prefix+"other_reserved_bytes"] = strconv.FormatInt(filesystem.OtherReservedBytes, 10)
		}
		ctx = group.ctx
	}
	threads := min(4, runtime.NumCPU())
	if local && e.deps.CPU != nil {
		lease, err := e.deps.CPU(ctx, "image-tools:"+job.ID+":cpu", int64(threads)*1000)
		if err != nil {
			return admission, fmt.Errorf("ai: CPU capacity: %w", busyIfTransient(err))
		}
		if lease == nil {
			return admission, errors.New("ai: CPU admission returned no lease")
		}
		group.renew("CPU", lease)
		meta["cpu_capacity_milli"] = strconv.Itoa(threads * 1000)
	}
	ctx = context.WithValue(group.ctx, cpuThreadsContextKey{}, threads)
	group.ctx = ctx

	// A warm worker owns every resource its cached model can retain. CUDA model
	// residency therefore keeps its UUID-bound GPU claim through the same idle
	// window as RAM; releasing a job must never leave cached weights unclaimed.
	var warm *warmSidecarRunner
	if provider, ok := bsel.Provider.(*execProvider); ok && (bsel.Tier == backends.TierLocalCPU || (bsel.Tier == backends.TierLocalGPU && e.deps.Capacity != nil)) {
		warm, _ = provider.warm.(*warmSidecarRunner)
	}
	warmGPUResidency := false
	if warm != nil && e.deps.Memory != nil {
		warmTier := bsel.Tier
		warmModelKey := model.ID
		var residentGPU capabilities.GPU
		if warmTier == backends.TierLocalGPU {
			residentGPU, err = capacity.GPUFor(host, modelVRAMClaimBytes(model), bsel.Provider)
			if err != nil {
				return admission, err
			}
			warmModelKey += "|gpu:" + residentGPU.UUID
			pl.GPUUUID = residentGPU.UUID
		}
		acquireResidency := func(tier backends.Tier, gpu capabilities.GPU) func(context.Context) (*leaseGroup, error) {
			return func(residentCtx context.Context) (*leaseGroup, error) {
				resident := newLeaseGroup(residentCtx)
				if err := e.admitModelMemory(resident, model, capacity.ResidentOwnerID(model.ID), true); err != nil {
					return resident, err
				}
				if tier == backends.TierLocalGPU {
					lease, err := e.claimGPU(residentCtx, capacity.ResidentOwnerID(model.ID, gpu.UUID), modelVRAMClaimBytes(model), capacity.ClaimOptions{
						Priority: pl.CapacityPriority, AllowReclaim: pl.AllowReclaim, GPUUUID: gpu.UUID,
					}, meta)
					if err != nil {
						return resident, fmt.Errorf("ai: GPU residency admission failed: %w", err)
					}
					if lease.DegradeToCPU {
						return resident, &warmGPUCapacityFallbackError{detail: "GPU capacity denied warm model residency: " + strings.Join(lease.Warnings, "; ")}
					}
					resident.renew("GPU residency", capacity.NewMemoryLease(e.deps.Capacity, lease))
					meta["gpu_capacity_claim_id"] = lease.ClaimID
					meta["gpu_uuid"] = gpu.UUID
					meta[gpuCapacityClaimBytesMetadataKey] = strconv.FormatInt(modelVRAMClaimBytes(model), 10)
					meta["gpu_capacity_policy"] = "held-for-warm-model-residency"
				}
				return resident, nil
			}
		}
		warmAdmission, err := warm.reserve(ctx, warmModelKey, job.ID, acquireResidency(warmTier, residentGPU), meta)
		var fallback *warmGPUCapacityFallbackError
		if errors.As(err, &fallback) && warmTier == backends.TierLocalGPU && !pl.RequireGPU && model.Hardware.CPUCapable {
			bsel, err = e.selectLocalCPUFallback(ctx, job.Operation, bsel.Provider.Name(), len(pl.Adapters) > 0)
			if err == nil {
				pl.GPUUUID = ""
				meta["capacity_fallback"] = "cpu"
				meta["capacity_fallback_reason"] = fallback.detail
				warmAdmission, err = warm.reserve(ctx, model.ID, job.ID, acquireResidency(backends.TierLocalCPU, capabilities.GPU{}), meta)
				warmTier = backends.TierLocalCPU
			}
		}
		if warmAdmission.Release != nil {
			group.finish = append(group.finish, warmAdmission.Release)
		}
		if err != nil {
			return admission, err
		}
		ctx, group.ctx = warmAdmission.Context, warmAdmission.Context
		for key, value := range warmAdmission.Meta {
			meta[key] = value
		}
		warmGPUResidency = warmTier == backends.TierLocalGPU
	} else {
		if err := e.admitModelMemory(group, model, "image-tools:"+job.ID+":ram", local); err != nil {
			return admission, err
		}
		ctx = group.ctx
		if local && e.deps.Memory != nil {
			ctx = context.WithValue(ctx, operationMemoryContextKey{}, true)
			meta["ram_capacity_claim_bytes"] = strconv.FormatInt(int64(model.Hardware.MinRAMGB)<<30, 10)
			meta["ram_capacity_policy"] = "shared-broker-no-reclaim"
		}
	}
	if !e.deps.ModelInstalled(model.ID) {
		return admission, fmt.Errorf("%w: %q", ErrModelNotInstalled, model.ID)
	}
	if e.deps.ModelRuntimeReadiness != nil {
		if ready, state := e.deps.ModelRuntimeReadiness(ctx, model.ID); !ready {
			return admission, fmt.Errorf("%w: %q (%s)", ErrModelNotRuntimeReady, model.ID, state)
		}
	}
	seenAdapters := map[string]bool{}
	for _, adapter := range pl.Adapters {
		if seenAdapters[adapter.ID] {
			continue
		}
		seenAdapters[adapter.ID] = true
		if adapter.LicenseTermsVersion != "" {
			prefix := "adapter." + adapter.ID + "."
			meta[prefix+"license_terms_version"] = adapter.LicenseTermsVersion
			meta[prefix+"license_terms_accepted"] = strconv.FormatBool(adapter.LicenseTermsAccepted)
		}
		if e.deps.AcquireAdapterUse != nil {
			release, err := e.deps.AcquireAdapterUse(adapter.ID)
			if errors.Is(err, sharedcapacity.ErrAssetInUse) {
				err = fmt.Errorf("%w: %w", jobs.ErrCapacityBusy, err)
			}
			if err != nil {
				return admission, fmt.Errorf("ai: acquire adapter %q: %w", adapter.ID, err)
			}
			if release == nil {
				return admission, fmt.Errorf("ai: adapter %q admission returned no release function", adapter.ID)
			}
			group.releases = append(group.releases, func(context.Context) error { release(); return nil })
		}
		if e.deps.AdapterInstalled == nil || !e.deps.AdapterInstalled(adapter.ID) {
			return admission, fmt.Errorf("ai: adapter %q is no longer installed", adapter.ID)
		}
	}
	if hasPosePreprocessor(pl) && e.deps.Memory != nil {
		// The pose reader (DWPose on the CPU) executes inside the generation job. Keep its
		// bounded worker memory in the same admission lifetime as the generator.
		const poseWorkerRAMBytes = int64(1 << 30)
		lease, err := e.deps.Memory(group.ctx, "image-tools:"+job.ID+":pose-preprocessor-ram", poseWorkerRAMBytes)
		if err != nil {
			return admission, fmt.Errorf("ai: pose preprocessor RAM admission: %w", err)
		}
		if lease == nil {
			return admission, errors.New("ai: pose preprocessor RAM admission returned no lease")
		}
		group.renew("pose preprocessor RAM", lease)
		meta["pose_preprocessor_ram_claim_bytes"] = strconv.FormatInt(poseWorkerRAMBytes, 10)
	}
	if e.deps.Capacity != nil && bsel.Tier == backends.TierLocalGPU && !warmGPUResidency {
		gpu, err := capacity.GPUFor(host, modelVRAMClaimBytes(model), bsel.Provider)
		if err != nil {
			return admission, err
		}
		claimOptions := capacity.ClaimOptions{Priority: pl.CapacityPriority, AllowReclaim: pl.AllowReclaim, GPUUUID: gpu.UUID}
		claimBytes := modelVRAMClaimBytes(model)
		var lease capacity.Lease
		// A model that runs faster with every stage GPU-resident asks for that
		// footprint first. With reclaim allowed the broker may take it from idle
		// resident models that yield when idle (never an active owner's claim); if
		// it is not granted, the job still runs, streamed, on the streamed floor.
		if resident := modelResidentVRAMClaimBytes(model); resident > claimBytes {
			residentLease, err := e.deps.Capacity.Claim(ctx, "image-tools:"+job.ID, resident, claimOptions)
			if err != nil {
				return admission, fmt.Errorf("ai: GPU capacity admission failed: %w", busyIfTransient(err))
			}
			if residentLease.DegradeToCPU {
				meta["gpu_residency"] = "streamed"
				meta["gpu_residency_unavailable"] = strings.Join(residentLease.Warnings, "; ")
			} else {
				lease, claimBytes = residentLease, resident
				meta["gpu_residency"] = "resident"
				meta["gpu_residency_reclaim_bytes"] = strconv.FormatInt(residentLease.ReclaimBytes, 10)
			}
		}
		if lease.ClaimID == "" {
			var err error
			lease, err = e.claimGPU(ctx, "image-tools:"+job.ID, claimBytes, claimOptions, meta)
			if err != nil {
				return admission, fmt.Errorf("ai: GPU capacity admission failed: %w", busyIfTransient(err))
			}
		}
		meta["gpu_claim_bytes"] = strconv.FormatInt(claimBytes, 10)
		if lease.ReclaimBytes > 0 {
			// What the broker took from idle lower-priority owners to admit this job;
			// it never takes an active or protected owner's claim.
			meta["gpu_reclaimed_bytes"] = strconv.FormatInt(lease.ReclaimBytes, 10)
		}
		group.releases = append(group.releases, func(cleanup context.Context) error { return e.deps.Capacity.Release(cleanup, lease) })
		group.activity = append(group.activity, activityFunc(func(ctx context.Context, active bool) error {
			return capacity.ReportActivity(ctx, e.deps.Capacity, lease, active)
		}))
		if lease.DegradeToCPU {
			if pl.RequireGPU {
				detail := strings.Join(lease.Warnings, "; ")
				if detail == "" {
					detail = "capacity admission denied or deferred GPU execution"
				}
				return admission, fmt.Errorf("%w: model %q requires GPU: %s", jobs.ErrCapacityBusy, model.ID, detail)
			}
			if !model.Hardware.CPUCapable {
				return admission, fmt.Errorf("%w: GPU capacity unavailable; model %q has no CPU execution path", jobs.ErrCapacityBusy, model.ID)
			}
			bsel, err = e.selectLocalCPUFallback(ctx, job.Operation, bsel.Provider.Name(), len(pl.Adapters) > 0)
			if err != nil {
				return admission, err
			}
			meta["capacity_fallback"] = "cpu"
		} else {
			pl.GPUUUID = gpu.UUID
			var stop func()
			ctx, stop = capacity.KeepAlive(ctx, e.deps.Capacity, lease, capacity.ClaimTTL/3)
			group.stops = append(group.stops, stop)
			meta["gpu_capacity_claim_id"] = lease.ClaimID
			meta["gpu_uuid"] = gpu.UUID
		}
	}
	// Bind model placement to the actual ledger grant, not merely physical free
	// memory: other jobs may already own the apparently free VRAM.
	if bsel.Tier == backends.TierLocalGPU {
		budgetKey := "gpu_claim_bytes"
		if warmGPUResidency {
			budgetKey = gpuCapacityClaimBytesMetadataKey
		}
		if budget, parseErr := strconv.ParseInt(meta[budgetKey], 10, 64); parseErr == nil && budget > 0 {
			ctx = context.WithValue(ctx, gpuBudgetContextKey{}, budget)
		}
	}
	// Admission is complete and the scheduler starts the work next: every claim
	// this job holds is now serving it.
	meta[capacityActivityMetadataKey] = reportActivity(ctx, group, true)
	admission.Context = context.WithValue(ctx, executionAdmissionKey{}, &preparedExecution{model: model, selection: bsel, payload: pl, jobContext: jobContext, finishInference: group.releaseInference, markDiskCleanupVerified: group.markDiskCleanupVerified})
	admission.Context = withComputeRelease(admission.Context, group.releaseCompute)
	admission.Release = func(cleanup context.Context) error {
		err := group.release(cleanup)
		if receipt := group.completedDiskJob(); receipt != nil {
			recordDiskJobCompletionMeta(meta, *receipt)
		}
		if err != nil {
			if errors.Is(err, ErrDiskOutputCleanupUnverified) {
				meta["capacity_release"] = "retained"
			} else {
				meta["capacity_release"] = "failed"
			}
			meta["capacity_release_warning"] = err.Error()
		} else {
			if warmGPUResidency && warm != nil && warm.hasResidency(meta[workerResidencyIDMetadataKey]) {
				meta["capacity_release"] = "residency-held"
				meta["gpu_capacity_release_policy"] = "warm-worker-idle-timeout"
				meta["gpu_capacity_release_seconds"] = strconv.Itoa(int(warm.idleTimeout.Seconds()))
			} else {
				meta["capacity_release"] = "released"
			}
		}
		return err
	}
	return admission, nil
}

func recordDiskJobCompletionMeta(meta map[string]string, receipt sharedcapacity.DiskJobReceipt) {
	meta["disk_job_completion_status"] = receipt.Status
	meta["disk_job_completion_filesystems"] = strconv.Itoa(len(receipt.Filesystems))
	for i, filesystem := range receipt.Filesystems {
		prefix := fmt.Sprintf("disk_job_filesystem_%d_", i)
		meta[prefix+"completion_actual_delta_status"] = "unavailable"
		if filesystem.ActualDeltaBytes != nil {
			meta[prefix+"actual_delta_bytes"] = strconv.FormatInt(*filesystem.ActualDeltaBytes, 10)
			meta[prefix+"actual_delta_basis"] = filesystem.ActualDeltaBasis
			meta[prefix+"completion_actual_delta_status"] = "measured"
		}
	}
}

func hasPosePreprocessor(pl Payload) bool {
	for _, adapter := range pl.Adapters {
		if adapter.Preprocessor == adapters.PreprocessorPose {
			return true
		}
	}
	return false
}

const maxDiskImagePixels int64 = 128_000_000
const imageToolsDiskPlanningCeiling int64 = 25 << 30

// estimateDiskPeak bounds managed outputs and temporary raster materialization
// from the image ingest limits. Unknown input dimensions use the maximum allowed
// pixel area; all arithmetic is checked before admission.
func estimateDiskPeak(pl Payload) (outputBytes, tempBytes int64, err error) {
	return estimateDiskPeakForInputs(pl, nil)
}

// diskAdmissionError separates the two reasons the shared ledger denies a job.
// When the disk itself is too full for this job above the floor, the job fails
// with the numbers. When raw free space would have been enough and the denial is
// other owners' in-flight reservations (a large model install, another
// scenario's job), nothing is wrong with this job: it waits and is admitted
// again like any busy capacity claim instead of failing.
func diskAdmissionError(err error, outputRoot string, peak int64, floor diskpolicy.Floor) error {
	if !errors.Is(err, sharedcapacity.ErrDiskAdmissionDenied) {
		return fmt.Errorf("ai: reserve complete disk job peak: %w", err)
	}
	free, statErr := fetch.DefaultDiskAvail(outputRoot)
	if statErr == nil && free-floor.Bytes >= peak {
		return fmt.Errorf("%w: waiting for other disk reservations to finish (%d bytes free, floor %d, this job needs %d): %w", jobs.ErrCapacityBusy, free, floor.Bytes, peak, err)
	}
	return fmt.Errorf("ai: reserve complete disk job peak: the disk is too full for this job above the %.1f GiB floor: %w", float64(floor.Bytes)/float64(1<<30), err)
}

func estimateDiskPeakForInputs(pl Payload, inputPixels []int64) (outputBytes, tempBytes int64, err error) {
	variations := int64(pl.Variations)
	if variations < 1 {
		variations = 1
	}
	width, height := int64(1024), int64(1024)
	if raw := pl.Params["width"]; raw != "" {
		width, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || width <= 0 {
			return 0, 0, fmt.Errorf("ai: invalid output width for disk estimate")
		}
	}
	if raw := pl.Params["height"]; raw != "" {
		height, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || height <= 0 {
			return 0, 0, fmt.Errorf("ai: invalid output height for disk estimate")
		}
	}
	if width > math.MaxInt64/height {
		return 0, 0, fmt.Errorf("ai: output dimensions overflow the disk estimate")
	}
	pixels := width * height
	if pl.InputKey != "" && pl.Params["width"] == "" && pl.Params["height"] == "" {
		pixels = maxDiskImagePixels
	}
	if width > maxDiskImagePixels || height > maxDiskImagePixels || pixels <= 0 || pixels > maxDiskImagePixels {
		return 0, 0, fmt.Errorf("ai: output dimensions exceed the bounded disk-admission estimate")
	}
	if pixels > math.MaxInt64/4 || pixels*4 > math.MaxInt64/variations {
		return 0, 0, fmt.Errorf("ai: requested variations exceed the bounded disk-admission estimate")
	}
	outputBytes = pixels * 4 * variations
	// PNG noise can approach its decoded byte size. Reserve 25% encoding and
	// publication overhead in addition to the retained result set.
	if outputBytes > math.MaxInt64/5*4 {
		return 0, 0, fmt.Errorf("ai: output disk estimate overflow")
	}
	outputBytes = outputBytes * 5 / 4
	inputPixels = append([]int64(nil), inputPixels...)
	inputCount := int64(0)
	if pl.InputKey != "" {
		inputCount++
	}
	if pl.MaskKey != "" {
		inputCount++
	}
	for _, adapter := range pl.Adapters {
		if adapter.ConditioningImageKey != "" {
			inputCount++
		}
	}
	// The caller may supply exact pixel counts for every input. If not, keep
	// the prior conservative maximum for inputs whose dimensions are unknown.
	if len(inputPixels) == 0 && inputCount > 0 {
		inputPixels = make([]int64, inputCount)
		for i := range inputPixels {
			inputPixels[i] = maxDiskImagePixels
		}
	} else if int64(len(inputPixels)) != inputCount {
		return 0, 0, fmt.Errorf("ai: input pixel inventory does not match the payload")
	}
	if inputCount > math.MaxInt64/(64<<20) {
		return 0, 0, fmt.Errorf("ai: input count exceeds the bounded disk estimate")
	}
	inputBytes := inputCount * (64 << 20)
	for _, pixels := range inputPixels {
		if pixels <= 0 || pixels > maxDiskImagePixels || pixels > math.MaxInt64/4 {
			return 0, 0, fmt.Errorf("ai: input pixel count exceeds the bounded disk estimate")
		}
		decodedInputBytes := pixels * 4
		if inputBytes > math.MaxInt64-decodedInputBytes {
			return 0, 0, fmt.Errorf("ai: combined input disk estimate overflow")
		}
		inputBytes += decodedInputBytes
	}
	// Hold encoded/decoded inputs, one output under construction, and an extra
	// intermediate image while the runner publishes every variation.
	const tempOverhead = int64(128 << 20)
	if inputBytes > math.MaxInt64-tempOverhead || outputBytes > (math.MaxInt64-tempOverhead-inputBytes)/2 {
		return 0, 0, fmt.Errorf("ai: temporary disk estimate overflow")
	}
	tempBytes = inputBytes + outputBytes*2 + tempOverhead
	if outputBytes > imageToolsDiskPlanningCeiling-tempBytes {
		return 0, 0, fmt.Errorf("ai: generated-output job peak exceeds the %d-byte owner planning ceiling", imageToolsDiskPlanningCeiling)
	}
	return outputBytes, tempBytes, nil
}

func (e *Engine) diskInputPixelCounts(ctx context.Context, pl Payload) ([]int64, error) {
	keys := make([]string, 0, 2+len(pl.Adapters))
	if pl.InputKey != "" {
		keys = append(keys, pl.InputKey)
	}
	if pl.MaskKey != "" {
		keys = append(keys, pl.MaskKey)
	}
	for _, adapter := range pl.Adapters {
		if adapter.ConditioningImageKey != "" {
			keys = append(keys, adapter.ConditioningImageKey)
		}
	}
	pixels := make([]int64, 0, len(keys))
	for _, key := range keys {
		reader, _, err := e.deps.Store.Get(ctx, key)
		if err != nil {
			return nil, fmt.Errorf("ai: inspect input %q for disk admission: %w", key, err)
		}
		config, _, decodeErr := image.DecodeConfig(reader)
		closeErr := reader.Close()
		if closeErr != nil {
			return nil, fmt.Errorf("ai: close input %q after disk admission inspection: %w", key, closeErr)
		}
		if decodeErr != nil {
			// Formats without a standard-library header decoder retain the
			// existing worst-case estimate; never treat unknown size as small.
			pixels = append(pixels, maxDiskImagePixels)
			continue
		}
		width, height := int64(config.Width), int64(config.Height)
		if width <= 0 || height <= 0 || width > maxDiskImagePixels || height > maxDiskImagePixels || width > maxDiskImagePixels/height {
			return nil, fmt.Errorf("ai: input %q dimensions exceed the bounded disk estimate", key)
		}
		pixels = append(pixels, width*height)
	}
	return pixels, nil
}

// busyIfTransient classes a capacity-ledger call that timed out (the fleet-wide
// admission lock was held longer than the call's bound) as capacity-busy: the
// job goes back to the queue and retries with backoff instead of failing for a
// condition that clears by itself. Any other error keeps its own class, and the
// job's own cancellation is not a timeout.
func busyIfTransient(err error) error {
	if err != nil && errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, jobs.ErrCapacityBusy) {
		return fmt.Errorf("%w: %w", jobs.ErrCapacityBusy, err)
	}
	return err
}

func (e *Engine) admitModelMemory(group *leaseGroup, model models.Model, owner string, local bool) error {
	_, err := e.admitModelMemoryFloor(group, model, owner, local, 0)
	return err
}

func validateModelMemoryBudget(model models.Model) error {
	if model.Hardware.MinRAMGB <= 0 || model.Hardware.MinRAMGB > 1024 {
		return fmt.Errorf("ai: model %q requires a bounded host RAM budget before local execution", model.ID)
	}
	return nil
}

// admitModelMemoryFloor reserves the model's declared RAM or a higher phase
// floor and returns its lease for an owner that later shrinks it.
func (e *Engine) admitModelMemoryFloor(group *leaseGroup, model models.Model, owner string, local bool, floor int64) (capacity.MemoryLease, error) {
	if e.deps.AcquireModelUse != nil {
		release, err := e.deps.AcquireModelUse(model.ID)
		if err != nil {
			if errors.Is(err, models.ErrModelInUse) {
				return nil, fmt.Errorf("%w: %w", jobs.ErrCapacityBusy, err)
			}
			return nil, fmt.Errorf("ai: acquire model use %q: %w", model.ID, err)
		}
		if release == nil {
			return nil, fmt.Errorf("ai: acquire model use %q returned no release function", model.ID)
		}
		group.releases = append(group.releases, func(context.Context) error { release(); return nil })
		// Installation was checked before taking the use lock. An offloader may
		// have removed the weights in between; never reserve RAM or execute a
		// worker until presence is confirmed under the lock.
		if e.deps.ModelInstalled != nil && !e.deps.ModelInstalled(model.ID) {
			return nil, fmt.Errorf("%w: %q disappeared before its model use lease", ErrModelNotInstalled, model.ID)
		}
	}
	if local && e.deps.Memory != nil {
		if err := validateModelMemoryBudget(model); err != nil {
			return nil, err
		}
		lease, err := e.deps.Memory(group.ctx, owner, max(int64(model.Hardware.MinRAMGB)<<30, floor))
		if err != nil {
			return nil, fmt.Errorf("ai: local RAM capacity: %w", busyIfTransient(err))
		}
		if lease == nil {
			return nil, errors.New("ai: local RAM admission returned no lease")
		}
		group.renew("local RAM", lease)
		return lease, nil
	}
	return nil, nil
}

// leaseGroup retains failed releases for a later retry. Renewal is stopped and
// joined once before any lease is released, preventing late heartbeats.
type leaseGroup struct {
	mu                  sync.Mutex
	ctx                 context.Context
	stops               []func()
	finish              []func(context.Context) error
	releases            []func(context.Context) error
	diskRelease         func(context.Context) error
	diskStopRenew       func()
	diskLeaseID         string
	diskCompletion      func() *sharedcapacity.DiskJobReceipt
	diskCleanupVerified bool
	// activity holds the leases whose owner reports idleness. The broker never
	// infers it, so a claim nobody reports on reads idle while its job runs.
	activity []capacity.ActivityLease
}

// activityFunc adapts a reporting function (a GPU claim held through the
// broker seam) to the lease interface the group tracks.
type activityFunc func(context.Context, bool) error

func (f activityFunc) ReportActivity(ctx context.Context, active bool) error { return f(ctx, active) }

// setActivity reports every claim in the group active or idle. It is best
// effort for the caller: a report that fails leaves the claim reading idle, which
// never stops the work.
func (g *leaseGroup) setActivity(ctx context.Context, active bool) error {
	g.mu.Lock()
	leases := append([]capacity.ActivityLease(nil), g.activity...)
	g.mu.Unlock()
	var errs []error
	for _, lease := range leases {
		if err := lease.ReportActivity(ctx, active); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func newLeaseGroup(ctx context.Context) *leaseGroup {
	return &leaseGroup{ctx: ctx, diskCleanupVerified: true}
}

func (g *leaseGroup) renew(kind string, lease capacity.MemoryLease) {
	if reporter, ok := lease.(capacity.ActivityLease); ok {
		g.mu.Lock()
		g.activity = append(g.activity, reporter)
		g.mu.Unlock()
	}
	var completedDiskJob *sharedcapacity.DiskJobReceipt
	if kind == "disk job" {
		if disk, ok := lease.(sharedcapacity.DiskJobLease); ok {
			lease = &diskCompletionRecorder{DiskJobLease: disk, record: func(receipt sharedcapacity.DiskJobReceipt) {
				completedDiskJob = &receipt
			}}
		}
	}
	scope := sharedcapacity.Maintain(g.ctx, lease)
	g.ctx = scope.Context()
	release := func(ctx context.Context) error {
		if err := scope.Release(ctx); err != nil {
			return fmt.Errorf("ai: release %s capacity: %w", kind, err)
		}
		return nil
	}
	if kind == "disk job" {
		g.diskRelease = release
		g.diskStopRenew = scope.StopRenew
		if disk, ok := lease.(sharedcapacity.DiskJobLease); ok {
			g.diskLeaseID = disk.Reservation().ID
		}
		if _, ok := lease.(sharedcapacity.DiskJobLease); ok {
			g.diskCompletion = func() *sharedcapacity.DiskJobReceipt { return completedDiskJob }
		}
		return
	}
	g.releases = append(g.releases, release)
}

// diskCompletionRecorder preserves the capacity owner's terminal receipt while
// still letting Scope stop renewal and close its broker after the lease completes.
type diskCompletionRecorder struct {
	sharedcapacity.DiskJobLease
	record func(sharedcapacity.DiskJobReceipt)
}

func (l *diskCompletionRecorder) Release(ctx context.Context) error {
	receipt, err := l.Complete(ctx)
	if err != nil {
		return err
	}
	if l.record != nil {
		l.record(receipt)
	}
	return nil
}

func (g *leaseGroup) release(ctx context.Context) error {
	return g.releaseWithDisk(ctx, true)
}

func (g *leaseGroup) releaseInference(ctx context.Context) error {
	return g.releaseWithDisk(ctx, false)
}

// releaseCompute drops this job's CPU/GPU/RAM claims and stops their keep-alives,
// leaving the worker finishes and the disk reservation for the manager's final
// release. A runner calls it once its model work is done but before a CPU-bound
// step (the safety review): the review's local vision model otherwise waits for
// GPU memory the job's own still-active claim is counting against the host.
func (g *leaseGroup) releaseCompute(ctx context.Context) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	for i := len(g.stops) - 1; i >= 0; i-- {
		g.stops[i]()
	}
	g.stops = nil
	var errs []error
	for i := len(g.releases) - 1; i >= 0; i-- {
		if g.releases[i] == nil {
			continue
		}
		if err := g.releases[i](ctx); err != nil {
			errs = append(errs, err)
		} else {
			g.releases[i] = nil
		}
	}
	return errors.Join(errs...)
}

// withComputeRelease attaches a job's early compute release to its run context.
func withComputeRelease(ctx context.Context, fn func(context.Context) error) context.Context {
	return context.WithValue(ctx, computeReleaseKey{}, fn)
}

// releaseComputeClaims runs the early release attached by admission, if any. A
// release failure is reported to the caller but does not cancel the review: the
// manager retries the remaining claims on its final release.
func releaseComputeClaims(ctx context.Context) error {
	fn, _ := ctx.Value(computeReleaseKey{}).(func(context.Context) error)
	if fn == nil {
		return nil
	}
	return fn(ctx)
}

func (g *leaseGroup) markDiskCleanupVerified(verified bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.diskCleanupVerified = verified
}

func (g *leaseGroup) completedDiskJob() *sharedcapacity.DiskJobReceipt {
	if g.diskCompletion == nil {
		return nil
	}
	return g.diskCompletion()
}

func (g *leaseGroup) releaseWithDisk(ctx context.Context, includeDisk bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	var errs []error
	for i := len(g.finish) - 1; i >= 0; i-- {
		if g.finish[i] == nil {
			continue
		}
		if err := g.finish[i](ctx); err != nil {
			// A worker that did not stop is running work, not an expiring claim.
			errs = append(errs, fmt.Errorf("%w: %w", jobs.ErrReleaseLeaksWork, err))
		} else {
			g.finish[i] = nil
		}
	}
	for i := len(g.stops) - 1; i >= 0; i-- {
		g.stops[i]()
	}
	g.stops = nil
	for i := len(g.releases) - 1; i >= 0; i-- {
		if g.releases[i] == nil {
			continue
		}
		if err := g.releases[i](ctx); err != nil {
			errs = append(errs, err)
		} else {
			g.releases[i] = nil
		}
	}
	if includeDisk && g.diskRelease != nil {
		if !g.diskCleanupVerified {
			if g.diskStopRenew != nil {
				g.diskStopRenew()
				g.diskStopRenew = nil
			}
			errs = append(errs, fmt.Errorf("%w: %w: disk job lease %s remains active", jobs.ErrReleaseLeaksWork, ErrDiskOutputCleanupUnverified, g.diskLeaseID))
		} else if err := g.diskRelease(ctx); err != nil {
			errs = append(errs, err)
		} else {
			g.diskRelease = nil
			g.diskStopRenew = nil
		}
	}
	return errors.Join(errs...)
}

// reviewRequired reports whether the hard-refusal review runs on this
// operation's output. It never depends on a request flag.
func (e *Engine) reviewRequired(operation string) bool {
	return e.deps.ReviewOutput != nil && outputIsRaster(operation)
}

// outputIsRaster reports whether an operation's output is image bytes the
// classifier and the age reviewer can read, from the operation's declared output
// port: image and mask are rasters; text (a caption), data (detections, tags, an
// embedding, scene geometry) and a mesh are not, and handing them to an image
// reviewer fails the job on a decode error. An operation with no manifest is
// treated as a raster, so the review stays on for anything undeclared.
func outputIsRaster(operation string) bool {
	manifest, ok := capability.Get(operation)
	if !ok {
		return true
	}
	switch manifest.IO.Output.Kind {
	case "image", "mask":
		return true
	default:
		return false
	}
}

// acquireReviewModels makes the review's weights present during admission. A
// weight that is offloaded between admission and the review is still
// re-acquired by holdReviewModels, so a configured reviewer can always run.
func (e *Engine) acquireReviewModels(ctx context.Context, job jobs.Job, nsfwCapable bool) error {
	if !e.reviewRequired(job.Operation) || e.deps.AcquireModel == nil || e.deps.ModelInstalled == nil {
		return nil
	}
	report := jobs.AdmissionProgress(ctx)
	for _, id := range e.reviewModelIDs(nsfwCapable) {
		if e.deps.ModelInstalled(id) {
			continue
		}
		err := e.deps.AcquireModel(ctx, id, job.ID, func(progress int, message string) { report(progress, "safety review weights: "+message) })
		switch {
		case err == nil:
		case errors.Is(err, jobs.ErrCapacityBusy):
			return err
		case errors.Is(err, models.ErrModelInUse):
			return fmt.Errorf("%w: %w", jobs.ErrCapacityBusy, err)
		default:
			return fmt.Errorf("%w: %q (needed by the safety review): %w", ErrModelNotInstalled, id, err)
		}
	}
	return nil
}

// selectLocalCPUFallback preserves the pinned provider while changing its
// device. Switching providers here would bypass normal routing checks and can
// attach a warm worker lease to the wrong provider.
func (e *Engine) selectLocalCPUFallback(ctx context.Context, operation, provider string, requireAdapters bool) (backends.Selection, error) {
	return e.deps.Backends.RevalidateProvider(ctx, backends.SelectRequest{
		Operation: operation, GPUViable: false,
		AllowBYOK: false, RequireAdapters: requireAdapters,
	}, provider)
}
