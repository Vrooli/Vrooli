package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/api-core/schedule"
	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"

	"image-tools/internal/backends"
	"image-tools/internal/capabilities"
	"image-tools/internal/capability"
	"image-tools/internal/capacity"
	"image-tools/internal/jobs"
	"image-tools/internal/models"
	"image-tools/internal/opid"
)

type (
	executionAdmissionKey struct{}
	// operationMemoryContextKey marks a job whose RAM is already admitted, so a
	// warm worker does not double-claim.
	operationMemoryContextKey struct{}
	preparedExecution         struct {
		model     models.Model
		selection backends.Selection
		payload   Payload
		// jobContext keeps the owner and disk scope after model claims end.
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

// runtimeState is read at planning, admission and once the model is held.
// Never carry a readiness decision across a wait for the install or use lock.
func (e *Engine) runtimeState(ctx context.Context, id string) error {
	a := e.availability(ctx, id)
	if !a.installed {
		return fmt.Errorf("%w: %q", ErrModelNotInstalled, id)
	}
	if !a.ready {
		return fmt.Errorf("%w: %q (%s)", ErrModelNotRuntimeReady, id, a.state)
	}
	return nil
}

func (e *Engine) ensureRuntimeModel(ctx context.Context, model models.Model, jobID string, autoAcquire bool) error {
	if err := e.runtimeState(ctx, model.ID); err == nil || !autoAcquire || e.deps.AcquireModel == nil {
		return err
	}
	// The installer needs the exclusive lock. Acquire before any job leases.
	err := e.deps.AcquireModel(ctx, model.ID, jobID, jobs.AdmissionProgress(ctx))
	switch {
	case err == nil:
		return e.runtimeState(ctx, model.ID)
	case errors.Is(err, jobs.ErrCapacityBusy):
		return err
	case errors.Is(err, models.ErrModelInUse):
		return fmt.Errorf("%w: %w", jobs.ErrCapacityBusy, err)
	default:
		return fmt.Errorf("%w: %q: %w", ErrModelNotInstalled, model.ID, err)
	}
}

// An attempt owns its partial claims even on refusal. Only a completed
// attempt publishes the execution binding to the worker.
type workAdmission struct {
	preparedExecution
	engine *Engine
	job    jobs.Job
	group  *leaseGroup
	meta   map[string]string
	host   capabilities.Host
	warm   *warmSidecarRunner
	budget int64
	memory models.GPUMemory
	device capabilities.GPU
}

// Admit rechecks the pinned provider and acquires one set of claims, for
// direct engine callers and the scheduler alike.
func (e *Engine) Admit(ctx context.Context, job jobs.Job) (jobs.Admission, error) {
	if job.Lane != jobs.LaneNetwork {
		if reason := schedule.MaintenanceReasonFor(e.deps.MaintenanceFile, time.Now(), job.Priority == jobs.PriorityInteractive); reason != "" {
			return jobs.Admission{}, fmt.Errorf("%w: %s", jobs.ErrCapacityBusy, reason)
		}
	}
	ctx = capacity.WithPriority(ctx, string(job.Priority))
	group := newLeaseGroup(ctx)
	a := workAdmission{
		engine: e, job: job, group: group, meta: map[string]string{},
		preparedExecution: preparedExecution{jobContext: ctx, finishInference: group.releaseInference, markDiskCleanupVerified: group.markDiskCleanupVerified},
	}
	admission := jobs.Admission{Context: ctx, Release: group.release, ReleaseRetryable: true, Meta: a.meta}
	if err := a.resolve(); err != nil {
		return admission, err
	}
	if err := a.reserve(); err != nil {
		return admission, err
	}
	// Keep the original durable payload intact. All downstream work sees the
	// actual grant, including a CPU fallback after queuing on a GPU tier.
	a.payload.Tier = a.selection.Tier.String()
	a.payload.GPU = a.selection.Tier == backends.TierLocalGPU
	if a.payload.GPU && a.budget > 0 {
		group.ctx = context.WithValue(group.ctx, gpuBudgetContextKey{}, a.budget)
		if a.profiledGeneration() {
			group.ctx = context.WithValue(group.ctx, gpuPlacementContextKey{}, a.meta["gpu_residency"])
		}
	}
	a.meta[capacityActivityMetadataKey] = reportActivity(group.ctx, group, true)
	ctx = context.WithValue(group.ctx, executionAdmissionKey{}, &a.preparedExecution)
	admission.Context = ctx
	admission.Release = a.release
	return admission, nil
}

func (a *workAdmission) resolve() error {
	e, ctx, job := a.engine, a.jobContext, a.job
	pl := &a.payload
	if err := json.Unmarshal(job.Payload, pl); err != nil {
		return fmt.Errorf("ai: decode payload: %w", err)
	}
	if pl.Backend == "" {
		return errors.New("ai: job payload has no resolved provider; the jobs recovery boundary must fail legacy nonterminal jobs before admission")
	}
	model, ok := e.effectiveRegistry(ctx).ByID(pl.ModelID)
	if !ok {
		return fmt.Errorf("ai: model %q not in registry", pl.ModelID)
	}
	a.model = model
	if err := e.ensureRuntimeModel(ctx, model, job.ID, pl.AutoAcquire && !pl.InstalledOnly); err != nil {
		return err
	}
	host, err := e.deps.Probe.Inventory(ctx)
	if err != nil {
		return fmt.Errorf("ai: recheck host support for %q: %w", model.ID, err)
	}
	if !model.SupportsHost(host) {
		return fmt.Errorf("%w: %q (%s/%s)", ErrModelUnsupportedHost, model.ID, host.OS, host.Arch)
	}
	a.host = host
	return a.revalidateProvider()
}

func (a *workAdmission) revalidateProvider() error {
	e, ctx, job, pl := a.engine, a.jobContext, a.job, a.payload
	if job.Meta[jobs.MetaCapacityRetryDevice] == "cpu" && !pl.RequireGPU && a.model.Hardware.CPUCapable {
		pl.GPU = false
		a.meta["capacity_fallback"] = "cpu_after_gpu_oom"
	}
	bsel, err := e.deps.Backends.RevalidateProvider(ctx, backends.SelectRequest{
		Operation: job.Operation, GPUViable: pl.GPU, AllowBYOK: pl.AllowBYOK, RequireAdapters: len(pl.Adapters) > 0,
	}, pl.Backend)
	if err != nil {
		return err
	}
	a.selection = bsel
	if err := e.checkGPU(pl.RequireGPU, bsel.Tier == backends.TierLocalGPU, job.Operation, a.model.ID); err != nil {
		return err
	}
	return a.checkPlacement()
}

func (a *workAdmission) checkPlacement() error {
	e, ctx, job, pl, bsel := a.engine, a.jobContext, a.job, a.payload, a.selection
	switch bsel.Tier {
	case backends.TierBYOK:
		// Consent and spend can change while queued. Check both again before billing.
		if blocked, why := e.cloudPreview(ctx, job.Operation, string(capability.ConsentWeightFor(job.Operation)), pl.ConsentAffirmed || pl.ConsentWaived, nil); blocked {
			return fmt.Errorf("%w: %s", ErrConsentRequired, why)
		}
		return e.admitCloudSpend(ctx, job, pl)
	case backends.TierLocalCPU:
		if !a.model.Hardware.CPUCapable {
			return fmt.Errorf("ai: model %q has no CPU execution path on the current backend", a.model.ID)
		}
	case backends.TierLocalGPU:
		return a.bindGPU()
	}
	return nil
}

func (a *workAdmission) bindGPU() error {
	if a.engine.deps.Capacity == nil {
		return a.fallbackCPU("GPU capacity manager unavailable")
	}
	if err := a.sizeGPU(); err != nil {
		return err
	}
	floor := a.memory.Minimum
	if floor <= 0 {
		if a.payload.RequireGPU {
			return fmt.Errorf("%w: model %q has no declared GPU memory budget", ErrGPURequired, a.model.ID)
		}
		if !a.model.Hardware.CPUCapable {
			return fmt.Errorf("ai: model %q has no declared GPU memory budget or CPU execution path", a.model.ID)
		}
		return a.fallbackCPU("no declared GPU memory budget")
	}
	gpu, err := capacity.GPUFor(a.host, floor, a.selection.Provider)
	if err != nil {
		return err
	}
	a.device = gpu
	a.payload.GPUUUID = gpu.UUID
	return nil
}

func (a *workAdmission) fallbackCPU(reason string) error {
	if a.payload.RequireGPU {
		return fmt.Errorf("%w: model %q requires GPU: %s", jobs.ErrCapacityBusy, a.model.ID, reason)
	}
	if !a.model.Hardware.CPUCapable {
		return fmt.Errorf("%w: %s; model %q has no CPU execution path", jobs.ErrCapacityBusy, reason, a.model.ID)
	}
	cpu, err := a.engine.selectLocalCPUFallback(a.group.ctx, a.job.Operation, a.selection.Provider.Name(), len(a.payload.Adapters) > 0)
	if err != nil {
		return err
	}
	a.selection = cpu
	a.payload.GPUUUID = ""
	a.meta["capacity_fallback"] = "cpu"
	a.meta["capacity_fallback_reason"] = reason
	return nil
}

func (a *workAdmission) checkResources(local bool) error {
	e := a.engine
	if e.deps.Disk == nil {
		return errors.New("ai: shared host disk admission is unavailable; refusing output generation")
	}
	if local && e.deps.Memory != nil {
		if err := validateModelMemoryBudget(a.model); err != nil {
			return err
		}
		if provider, ok := a.selection.Provider.(*execProvider); ok {
			a.warm, _ = provider.warm.(*warmSidecarRunner)
		}
	}
	return e.acquireReviewModels(a.group.ctx, a.job, a.model.CapabilityLabels.NSFWCapable, a.payload.InstalledOnly)
}

func (a *workAdmission) reserve() error {
	local := a.selection.Tier == backends.TierLocalCPU || a.selection.Tier == backends.TierLocalGPU
	if err := a.checkResources(local); err != nil {
		return err
	}
	if err := a.reserveDisk(); err != nil {
		return err
	}
	a.jobContext = a.group.ctx
	if err := a.reserveWorker(local); err != nil {
		return err
	}
	if err := a.engine.runtimeState(a.group.ctx, a.model.ID); err != nil {
		return err
	}
	if err := a.reserveAdapters(); err != nil {
		return err
	}
	if a.warm == nil && a.selection.Tier == backends.TierLocalGPU {
		return a.reserveGPU()
	}
	return nil
}

func (a *workAdmission) reserveWorker(local bool) error {
	e, group := a.engine, a.group
	threads := min(4, runtime.NumCPU())
	if local && e.deps.CPU != nil {
		if _, err := group.claim("CPU", e.deps.CPU, "image-tools:"+a.job.ID+":cpu", int64(threads)*1000); err != nil {
			return err
		}
		a.meta["cpu_capacity_milli"] = strconv.Itoa(threads * 1000)
	}
	group.ctx = context.WithValue(group.ctx, cpuThreadsContextKey{}, threads)
	if a.warm != nil {
		return a.reserveWarm()
	}
	if err := e.admitModelMemory(group, a.model, "image-tools:"+a.job.ID+":ram", local); err != nil {
		return err
	}
	if local && e.deps.Memory != nil {
		group.ctx = context.WithValue(group.ctx, operationMemoryContextKey{}, true)
		a.meta["ram_capacity_claim_bytes"] = strconv.FormatInt(int64(a.model.Hardware.MinRAMGB)<<30, 10)
		a.meta["ram_capacity_policy"] = "shared-broker-no-reclaim"
	}
	return nil
}

func (a *workAdmission) release(ctx context.Context) error {
	meta := a.meta
	err := a.group.release(ctx)
	if receipt := a.group.completedDiskJob(); receipt != nil {
		recordDiskJobCompletionMeta(meta, *receipt)
	}
	switch {
	case err != nil:
		meta["capacity_release"] = "failed"
		if errors.Is(err, ErrDiskOutputCleanupUnverified) {
			meta["capacity_release"] = "retained"
		}
		meta["capacity_release_warning"] = err.Error()
	case a.warm != nil && a.payload.GPU && a.warm.hasResidency(meta[workerResidencyIDMetadataKey]):
		meta["capacity_release"] = "residency-held"
		meta["gpu_capacity_release_policy"] = "warm-worker-idle-timeout"
		meta["gpu_capacity_release_seconds"] = strconv.Itoa(int(a.warm.idleTimeout.Seconds()))
	default:
		meta["capacity_release"] = "released"
	}
	return err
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

// A failed switch still permits the selected provider's declared CPU
// fallback. GPU-only jobs must wait without disturbing the owner again.
func (a *workAdmission) handoffWait(lease capacity.Lease) error {
	if lease.ReclaimFailed && (a.payload.RequireGPU || !a.model.Hardware.CPUCapable) {
		return jobs.CapacityWait{Reason: "An idle service could not release GPU memory. Waiting for free capacity.", ReclaimFailed: true}
	}
	return nil
}

func (a *workAdmission) gpuOptions() capacity.ClaimOptions {
	return capacity.ClaimOptions{Priority: a.payload.CapacityPriority, AllowReclaim: a.payload.AllowReclaim && a.job.Meta[jobs.MetaReclaimFailed] != "true", GPUUUID: a.payload.GPUUUID}
}

// A cached model holds RAM and its physical GPU through the same idle window.
// When a cached GPU claim is denied, only retry the same provider on CPU.
func (a *workAdmission) reserveWarm() error {
	key := a.model.ID
	if id := a.payload.GPUUUID; id != "" {
		key += "|gpu:" + id
	}
	admit, err := a.warm.reserve(a.group.ctx, key, a.job.ID, a.claimResidency, a.meta)
	var denied *warmGPUCapacityFallbackError
	if errors.As(err, &denied) && a.group.ctx.Err() == nil {
		if err := a.fallbackCPU(denied.detail); err != nil {
			return err
		}
		admit, err = a.warm.reserve(a.group.ctx, a.model.ID, a.job.ID, a.claimResidency, a.meta)
	}
	if admit.Release != nil {
		a.group.finish = append(a.group.finish, admit.Release)
	}
	if err != nil {
		return err
	}
	a.group.ctx = admit.Context
	maps.Copy(a.meta, admit.Meta)
	// Reused workers report the grant they own, not current free memory.
	a.budget, _ = strconv.ParseInt(a.meta[gpuCapacityClaimBytesMetadataKey], 10, 64)
	return nil
}

func (a *workAdmission) claimResidency(ctx context.Context) (*leaseGroup, error) {
	resident := newLeaseGroup(ctx)
	if err := a.engine.admitModelMemory(resident, a.model, capacity.ResidentOwnerID(a.model.ID), true); err != nil {
		return resident, err
	}
	id := a.payload.GPUUUID
	if id == "" {
		return resident, nil
	}
	floor := a.memory.Minimum
	lease, err := a.engine.claimGPU(resident.ctx, capacity.ResidentOwnerID(a.model.ID, id), floor, a.gpuOptions(), a.meta)
	if err != nil {
		return resident, fmt.Errorf("ai: GPU residency admission failed: %w", err)
	}
	if lease.DegradeToCPU {
		if wait := a.handoffWait(lease); wait != nil {
			return resident, wait
		}
		return resident, &warmGPUCapacityFallbackError{detail: "GPU capacity denied warm model residency: " + strings.Join(lease.Warnings, "; ")}
	}
	if lease.ClaimID == "" {
		return resident, errors.New("ai: GPU residency admission returned no claim")
	}
	resident.renew("GPU residency", capacity.NewMemoryLease(a.engine.deps.Capacity, lease))
	a.meta["gpu_capacity_claim_id"] = lease.ClaimID
	a.meta["gpu_uuid"] = id
	a.meta[gpuCapacityClaimBytesMetadataKey] = strconv.FormatInt(floor, 10)
	a.meta["gpu_capacity_policy"] = "held-for-warm-model-residency"
	return resident, nil
}

func (a *workAdmission) profiledGeneration() bool {
	return a.job.Operation == opid.TextToImage && a.model.Hardware.GenerationVRAM != nil
}

// Always recompute the size from the pinned job. The same model profile
// drives the picker, preflight on the actual canvas and each admission.
func (a *workAdmission) sizeGPU() error {
	var canvas models.Canvas
	if a.profiledGeneration() {
		for key, axis := range map[string]*int32{"width": &canvas.Width, "height": &canvas.Height} {
			if raw := a.payload.Params[key]; raw != "" {
				n, err := strconv.ParseInt(raw, 10, 32)
				if err != nil || n <= 0 {
					return fmt.Errorf("ai: invalid output %s for GPU admission", key)
				}
				*axis = int32(n)
			}
		}
	}
	a.memory = a.model.GPUMemory(a.job.Operation, canvas, len(a.payload.Adapters) != 0)
	if a.profiledGeneration() && a.job.Meta[jobs.MetaCapacityRetryDevice] == "gpu" {
		a.memory.Minimum = a.memory.Conservative
	}
	if a.memory.Resident > 0 {
		a.meta["gpu_streamed_bytes"] = strconv.FormatInt(a.memory.Minimum, 10)
		a.meta["gpu_resident_bytes"] = strconv.FormatInt(a.memory.Resident, 10)
	}
	return nil
}

// A faster placement is opportunistic. Never reclaim or evict for it.
// The broker still has final say even if the physical device looks empty.
func (a *workAdmission) claimDevice() (capacity.Lease, error) {
	ctx, owner, opts := a.group.ctx, "image-tools:"+a.job.ID, a.gpuOptions()
	a.budget = a.memory.Minimum
	if resident := a.memory.Resident; resident > 0 {
		// The inventory's total-minus-used estimate omits driver reserves
		// and can be stale. Only skip the broker for impossible placements.
		var reason string
		switch {
		case a.job.Meta[jobs.MetaCapacityRetryDevice] == "gpu":
			reason = "streaming after GPU allocation failure"
		case a.device.VRAMBytes < uint64(resident):
			reason = fmt.Sprintf("resident placement needs %.2f GiB, GPU has %.2f GiB total", float64(resident)/(1<<30), float64(a.device.VRAMBytes)/(1<<30))
		default:
			optional := opts
			optional.AllowReclaim = false
			lease, err := a.engine.deps.Capacity.Claim(ctx, owner, resident, optional)
			if err != nil {
				return lease, err
			}
			if !lease.DegradeToCPU {
				a.budget = resident
				a.meta["gpu_residency"] = "resident"
				return lease, nil
			}
			if lease.ClaimID != "" {
				if err := a.engine.deps.Capacity.Release(context.WithoutCancel(ctx), lease); err != nil {
					return capacity.Lease{}, fmt.Errorf("release declined resident lease: %w", err)
				}
			}
			reason = strings.Join(lease.Warnings, "; ")
		}
		a.meta["gpu_residency_unavailable"] = reason
	}
	lease, err := a.engine.claimGPU(ctx, owner, a.budget, opts, a.meta)
	if err == nil && !lease.DegradeToCPU && a.memory.Resident > 0 {
		a.meta["gpu_residency"] = "streamed"
	}
	return lease, err
}

func (a *workAdmission) reserveGPU() error {
	lease, err := a.claimDevice()
	if err != nil {
		return fmt.Errorf("ai: GPU capacity admission failed: %w", busyIfTransient(err))
	}
	if b := lease.Budget; b != nil {
		a.meta["gpu_driver_reserved_bytes"] = strconv.FormatInt(b.Reserve, 10)
		a.meta["gpu_observed_free_bytes"] = strconv.FormatInt(max(0, b.Total-b.Reserve-b.Observed), 10)
		a.meta["gpu_unobserved_grants_bytes"] = strconv.FormatInt(b.Unobserved, 10)
		a.meta["gpu_available_before_claim_bytes"] = strconv.FormatInt(b.Free, 10)
	}
	group, broker := a.group, a.engine.deps.Capacity
	group.releases = append(group.releases, func(ctx context.Context) error { return broker.Release(ctx, lease) })
	if lease.DegradeToCPU {
		if wait := a.handoffWait(lease); wait != nil {
			return wait
		}
		detail := strings.Join(lease.Warnings, "; ")
		if detail == "" {
			detail = "capacity admission denied or deferred GPU execution"
		}
		// Describe only measured shortages here. A refusal for policy,
		// telemetry or another resource still needs its original reason.
		if b := lease.Budget; b != nil && b.Requested == a.budget && b.Free < b.Requested && b.Free >= 0 &&
			(lease.Refusal == "insufficient" || lease.Refusal == "") &&
			(a.payload.RequireGPU || !a.model.Hardware.CPUCapable) {
			mode := ""
			if a.memory.Resident > 0 {
				mode = "streamed "
			}
			return jobs.CapacityWait{Shortfall: &jobs.Shortfall{Pool: "vram", Requested: b.Requested, Available: b.Free}, Reason: fmt.Sprintf("Waiting for %.2f GiB of %sGPU memory. %d MiB available after reservations.",
				float64(b.Requested)/(1<<30), mode, b.Free>>20)}
		}
		if a.memory.Resident > 0 {
			detail = fmt.Sprintf("waiting for %.2f GiB streamed GPU memory on %s: %s", float64(a.memory.Minimum)/(1<<30), a.payload.GPUUUID, detail)
		}
		return a.fallbackCPU(detail)
	}
	if lease.ClaimID == "" {
		return errors.New("ai: GPU admission returned no claim")
	}
	a.meta["gpu_claim_bytes"] = strconv.FormatInt(a.budget, 10)
	group.activity = append(group.activity, activityFunc(func(ctx context.Context, active bool) error {
		return capacity.ReportActivity(ctx, broker, lease, active)
	}))
	var stop func()
	group.ctx, stop = capacity.KeepAlive(group.ctx, broker, lease, sharedcapacity.RecommendedLeaseHeartbeatInterval())
	group.stops = append(group.stops, stop)
	a.meta["gpu_capacity_claim_id"] = lease.ClaimID
	a.meta["gpu_uuid"] = a.payload.GPUUUID
	return nil
}

func modelVRAMClaimBytes(model models.Model) int64 {
	if model.Hardware.MinVRAMGB > 0 {
		return int64(model.Hardware.MinVRAMGB) << 30
	}
	return 0
}
