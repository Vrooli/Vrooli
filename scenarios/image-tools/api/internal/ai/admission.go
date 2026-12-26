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
	floor := modelVRAMClaimBytes(a.model)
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

func (a *workAdmission) gpuOptions() capacity.ClaimOptions {
	return capacity.ClaimOptions{Priority: a.payload.CapacityPriority, AllowReclaim: a.payload.AllowReclaim, GPUUUID: a.payload.GPUUUID}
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
	floor := modelVRAMClaimBytes(a.model)
	lease, err := a.engine.claimGPU(resident.ctx, capacity.ResidentOwnerID(a.model.ID, id), floor, a.gpuOptions(), a.meta)
	if err != nil {
		return resident, fmt.Errorf("ai: GPU residency admission failed: %w", err)
	}
	if lease.DegradeToCPU {
		return resident, &warmGPUCapacityFallbackError{detail: "GPU capacity denied warm model residency: " + strings.Join(lease.Warnings, "; ")}
	}
	resident.renew("GPU residency", capacity.NewMemoryLease(a.engine.deps.Capacity, lease))
	a.meta["gpu_capacity_claim_id"] = lease.ClaimID
	a.meta["gpu_uuid"] = id
	a.meta[gpuCapacityClaimBytesMetadataKey] = strconv.FormatInt(floor, 10)
	a.meta["gpu_capacity_policy"] = "held-for-warm-model-residency"
	return resident, nil
}

// Prefer a resident run if the model supports one. A capacity denial
// can still allow execution on the smaller streamed floor.
func (a *workAdmission) claimDevice() (capacity.Lease, error) {
	ctx, owner, opts := a.group.ctx, "image-tools:"+a.job.ID, a.gpuOptions()
	a.budget = modelVRAMClaimBytes(a.model)
	if resident := modelResidentVRAMClaimBytes(a.model); resident > a.budget {
		lease, err := a.engine.deps.Capacity.Claim(ctx, owner, resident, opts)
		if err != nil {
			return lease, err
		}
		if !lease.DegradeToCPU && lease.ClaimID != "" {
			a.budget = resident
			a.meta["gpu_residency"] = "resident"
			return lease, nil
		}
		a.meta["gpu_residency"] = "streamed"
		a.meta["gpu_residency_unavailable"] = strings.Join(lease.Warnings, "; ")
	}
	return a.engine.claimGPU(ctx, owner, a.budget, opts, a.meta)
}

func (a *workAdmission) reserveGPU() error {
	lease, err := a.claimDevice()
	if err != nil {
		return fmt.Errorf("ai: GPU capacity admission failed: %w", busyIfTransient(err))
	}
	group, broker := a.group, a.engine.deps.Capacity
	a.meta["gpu_claim_bytes"] = strconv.FormatInt(a.budget, 10)
	group.releases = append(group.releases, func(ctx context.Context) error { return broker.Release(ctx, lease) })
	if lease.DegradeToCPU {
		detail := strings.Join(lease.Warnings, "; ")
		if detail == "" {
			detail = "capacity admission denied or deferred GPU execution"
		}
		return a.fallbackCPU(detail)
	}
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

// modelResidentVRAMClaimBytes is the larger claim that keeps a staged model's
// stages GPU-resident. It is zero unless the registry declares one above the
// streamed floor.
func modelResidentVRAMClaimBytes(model models.Model) int64 {
	if model.Hardware.ResidentVRAMGB > model.Hardware.MinVRAMGB {
		return int64(model.Hardware.ResidentVRAMGB) << 30
	}
	return 0
}

func modelVRAMClaimBytes(model models.Model) int64 {
	if model.Hardware.MinVRAMGB > 0 {
		return int64(model.Hardware.MinVRAMGB) << 30
	}
	return 0
}
