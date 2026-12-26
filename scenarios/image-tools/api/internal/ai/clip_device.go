package ai

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"

	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"

	"image-tools/internal/backends"
	"image-tools/internal/capabilities"
	"image-tools/internal/capability"
	"image-tools/internal/capacity"
	"image-tools/internal/jobs"
	"image-tools/internal/models"
	"image-tools/internal/opid"
)

func (e *Engine) admitSidecarClipGPU(group *leaseGroup, job jobs.Job, model models.Model, meta map[string]string) error {
	ctx := group.ctx
	if e.deps.Capacity == nil || modelVRAMClaimBytes(model) <= 0 {
		meta["capacity_fallback"] = "gpu_admission_unavailable"
		return nil
	}
	manifest, _ := capability.Get(job.Operation)
	host, err := e.deps.Probe.Inventory(ctx)
	if err != nil {
		return err
	}
	if len(host.GPUs) == 0 {
		meta["capacity_fallback"] = "gpu_not_observed"
		return nil
	}
	selected, err := e.deps.Backends.RevalidateProvider(ctx, backends.SelectRequest{
		Operation: manifest.ModelOperation, GPUViable: true,
	}, model.Backend)
	if err != nil {
		return err
	}
	if selected.Tier != backends.TierLocalGPU {
		meta["capacity_fallback"] = "gpu_runtime_unavailable"
		return nil
	}
	_, err = e.admitClipCUDA(group, job, host, modelVRAMClaimBytes(model), meta)
	return err
}

// ClipGPUUUID identifies the accelerator accounted for by this clip's lease.
func ClipGPUUUID(ctx context.Context) string {
	uuid, _ := ctx.Value(gpuDeviceContextKey{}).(string)
	return uuid
}

// RetryClipOnCPU releases the device on a confirmed allocation failure. The
// caller keeps its original CPU and RAM admission and may repeat inference.
func RetryClipOnCPU(ctx context.Context, runErr error) (bool, error) {
	if runErr == nil || ctx.Err() != nil || ClipGPUUUID(ctx) == "" || !isGPUOutOfMemory(runErr) {
		return false, runErr
	}
	if err := ReleaseClipGPU(ctx); err != nil {
		return false, errors.Join(runErr, err)
	}
	return true, nil
}

// A generic "out of memory" may come from the encoder or host RAM. Do not
// repeat a potentially memory-starved job on CPU without device attribution.
func isAttributedClipGPUOOM(err error) bool {
	if err == nil || !isGPUOutOfMemory(err) {
		return false
	}
	text := strings.ToLower(err.Error())
	for _, device := range []string{"cuda", "cudnn", "cublas", "gpu", "vulkan"} {
		if strings.Contains(text, device) {
			return true
		}
	}
	return false
}

// RetryModeledClipOnCPU drops the GPU lease only for a CPU-capable admitted
// model and a confirmed allocation failure. The returned context binds any
// replacement sidecar to CPU while preserving the job's RAM/CPU admissions.
func RetryModeledClipOnCPU(ctx context.Context, runErr error) (context.Context, bool, error) {
	admitted, ok := ctx.Value(clipModelKey{}).(admittedClipModel)
	if !ok || !admitted.cpuCapable || !isAttributedClipGPUOOM(runErr) {
		return ctx, false, runErr
	}
	retry, err := RetryClipOnCPU(ctx, runErr)
	if !retry {
		return ctx, false, err
	}
	if admitted.meta != nil {
		admitted.meta["execution_device"] = "cpu"
		admitted.meta["capacity_fallback"] = "cpu_after_oom"
	}
	ctx = context.WithValue(ctx, gpuDeviceContextKey{}, "")
	ctx = context.WithValue(ctx, gpuBudgetContextKey{}, int64(0))
	return ctx, true, nil
}

func (e *Engine) admitClipCUDA(group *leaseGroup, job jobs.Job, host capabilities.Host, bytes int64, meta map[string]string) (bool, error) {
	candidates := capacity.GPUCandidates(host, bytes, func(gpu capabilities.GPU) bool {
		return strings.HasPrefix(gpu.UUID, "GPU-")
	})
	uuid, err := e.claimClipDevices(group, job, candidates, bytes, func(string) string { return "cuda" }, meta)
	if err != nil || uuid == "" {
		return false, err
	}
	group.ctx = context.WithValue(group.ctx, gpuDeviceContextKey{}, uuid)
	return true, nil
}

// Try each compatible device before giving back this service's idle weights.
// Both native and sidecar clips use the same warm-worker yield as image jobs.
func (e *Engine) claimClipDevices(group *leaseGroup, job jobs.Job, candidates []capabilities.GPU, bytes int64, device func(string) string, meta map[string]string) (string, error) {
	if len(candidates) == 0 {
		meta["capacity_fallback"] = "gpu_device_unavailable"
		return "", nil
	}
	for _, yieldIdle := range []bool{false, true} {
		for _, gpu := range candidates {
			if yieldIdle && len(e.idleGPUResidents(gpu.UUID)) == 0 {
				continue
			}
			granted, err := e.claimClipGPU(group, job, gpu.UUID, bytes, device(gpu.UUID), yieldIdle, meta)
			if err != nil {
				return "", err
			}
			if granted {
				return gpu.UUID, nil
			}
		}
	}
	return "", nil
}

// AdmitClipOCRGPU borrows the clip CUDA admission path for a qualified OCR
// workload. The OCR service separately owns the model, CPU and RAM leases.
func (e *Engine) AdmitClipOCRGPU(ctx context.Context, job jobs.Job, bytes int64) (jobs.Admission, error) {
	meta := map[string]string{"execution_device": "cpu"}
	admission := jobs.Admission{Context: ctx, Meta: meta}
	if e.deps.Capacity == nil || bytes <= 0 {
		meta["capacity_fallback"] = "gpu_admission_unavailable"
		return admission, nil
	}
	host, err := e.deps.Probe.Inventory(ctx)
	if err != nil {
		return admission, err
	}
	if len(host.GPUs) == 0 {
		meta["capacity_fallback"] = "gpu_not_observed"
		return admission, nil
	}
	var ready bool
	for _, provider := range e.deps.Backends.Providers(opid.Ocr) {
		if provider.Name() == "onnxruntime" && backends.ProviderGPUCapable(provider) {
			ready = true
			break
		}
	}
	if !ready {
		meta["capacity_fallback"] = "gpu_runtime_unavailable"
		return admission, nil
	}
	group := newLeaseGroup(ctx)
	admission.Release, admission.ReleaseRetryable = group.release, true
	granted, err := e.admitClipCUDA(group, job, host, bytes, meta)
	if err != nil || !granted {
		return admission, err
	}
	admission.Context = group.ctx
	if err := group.setActivity(admission.Context, true); err != nil {
		meta["capacity_activity"] = "unreported: " + err.Error()
	}
	return admission, nil
}

func (e *Engine) claimClipGPU(group *leaseGroup, job jobs.Job, uuid string, bytes int64, device string, yieldIdle bool, meta map[string]string) (bool, error) {
	ctx := group.ctx
	owner := "image-tools:" + job.ID
	options := capacity.ClaimOptions{Priority: string(job.Priority), GPUUUID: uuid}
	var lease capacity.Lease
	var err error
	if yieldIdle {
		lease, err = e.claimGPU(ctx, owner, bytes, options, meta)
	} else {
		lease, err = e.deps.Capacity.Claim(ctx, owner, bytes, options)
	}
	if err != nil {
		return false, busyIfTransient(err)
	}
	if lease.DegradeToCPU {
		if err := e.deps.Capacity.Release(context.WithoutCancel(ctx), lease); err != nil {
			return false, err
		}
		meta["capacity_fallback"] = "gpu_capacity_unavailable"
		return false, nil
	}
	if lease.ClaimID == "" {
		return false, errors.New("video GPU admission returned no claim")
	}
	memory := capacity.NewMemoryLease(e.deps.Capacity, lease)
	scope := sharedcapacity.MaintainWithInterval(ctx, memory, sharedcapacity.RecommendedLeaseHeartbeatInterval())
	group.ctx = context.WithValue(scope.Context(), clipGPUReleaseKey{}, scope.Release)
	group.ctx = context.WithValue(group.ctx, gpuBudgetContextKey{}, bytes)
	group.releases = append(group.releases, scope.Release)
	if reporter, ok := memory.(capacity.ActivityLease); ok {
		group.activity = append(group.activity, reporter)
	}
	delete(meta, "capacity_fallback")
	meta["execution_device"] = device
	meta["gpu_uuid"] = uuid
	meta["gpu_capacity_claim_id"] = lease.ClaimID
	meta["gpu_claim_bytes"] = strconv.FormatInt(bytes, 10)
	return true, nil
}

// AdmitVideoReview obtains and holds all locally configured review weights for
// arbitrary input clips, which may need the face and age escalation stages.
// The operation's ordinary CPU/OCR admission remains a separate composed step.
func (e *Engine) AdmitVideoReview(ctx context.Context, job jobs.Job) (jobs.Admission, error) {
	release, err := e.holdReviewModels(ctx, job.ID, e.reviewModelIDs(true), jobs.AdmissionProgress(ctx))
	if err != nil {
		return jobs.Admission{}, err
	}
	var once sync.Once
	return jobs.Admission{Context: ctx, ReleaseRetryable: true, Release: func(context.Context) error { once.Do(release); return nil }}, nil
}
