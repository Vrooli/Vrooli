package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"slices"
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
	"image-tools/internal/video"
)

// ClipModelProfile identifies an operator-qualified model and its
// tracking bounds. The qualification is deployment configuration.
type ClipModelProfile struct {
	ModelID               string  `json:"model_id"`
	MinimumSimilarity     float64 `json:"minimum_similarity"`
	LandmarkTracking      bool    `json:"landmark_tracking,omitempty"`
	MotionCompensation    bool    `json:"motion_compensation,omitempty"`
	MinimumPoseSimilarity float64 `json:"minimum_pose_similarity,omitempty"`
	MinimumMargin         float64 `json:"minimum_margin"`
	MinimumIOU            float64 `json:"minimum_iou"`
	AppearanceMethod      string  `json:"appearance_method,omitempty"`
	AppearanceGeneratorID string  `json:"appearance_generator_id,omitempty"`
	ForceCPU              bool    `json:"force_cpu,omitempty"`
}

func (p ClipModelProfile) Validate(operation string) error {
	if strings.TrimSpace(p.ModelID) == "" {
		return errors.New("clip profile requires model_id")
	}
	if p.LandmarkTracking && (operation != video.FaceSwapOperation || p.MinimumPoseSimilarity == 0) {
		return errors.New("landmark tracking requires a face swap profile with calibrated pose coverage")
	}
	if p.MotionCompensation && operation != video.FaceSwapOperation {
		return errors.New("motion compensation requires a face swap profile")
	}
	switch operation {
	case video.FaceSwapOperation:
		if !(p.MinimumSimilarity > 0 && p.MinimumSimilarity <= 1) ||
			!(p.MinimumMargin > 0 && p.MinimumMargin <= 2) {
			return errors.New("face swap profile requires valid identity tracking bounds")
		}
		if p.MinimumPoseSimilarity != 0 &&
			!(p.MinimumPoseSimilarity >= p.MinimumSimilarity && p.MinimumPoseSimilarity <= 1 && p.MinimumIOU > 0 && p.MinimumIOU <= 1) {
			return errors.New("face pose coverage requires minimum_pose_similarity at least minimum_similarity and minimum_iou in (0, 1]")
		}
	case video.GenerateOperation, video.SegmentOperation, video.DeblurOperation:
	case video.ContinueOperation, video.AnimateOperation:
		if p.ForceCPU {
			return errors.New("conditioned VACE generation requires GPU execution")
		}
	case video.AppearanceOperation:
		if !(p.MinimumIOU > 0 && p.MinimumIOU <= 1) {
			return errors.New("appearance profile requires minimum_iou in (0, 1]")
		}
		if p.AppearanceMethod != "" && p.AppearanceMethod != "texture" && p.AppearanceMethod != "color" && p.AppearanceMethod != "vace" {
			return errors.New("appearance_method must be texture, color or vace")
		}
		if p.AppearanceMethod == "vace" && (strings.TrimSpace(p.AppearanceGeneratorID) == "" || p.ForceCPU) {
			return errors.New("vace appearance requires an appearance_generator_id and GPU execution")
		}
	default:
		return fmt.Errorf("unsupported clip model operation %q", operation)
	}
	return nil
}

type ClipWorkerParams struct {
	SourceFace     int                   `json:"source_face"`
	TargetFace     int                   `json:"target_face"`
	Parts          []string              `json:"-"`
	Prompt         string                `json:"-"`
	NegativePrompt string                `json:"-"`
	Seed           uint32                `json:"-"`
	Segment        *video.SegmentRequest `json:"-"`
}

type clipModelKey struct{}
type clipGPUReleaseKey struct{}
type clipInferenceReleaseKey struct{}
type clipInferenceKey struct{}

type prepareClipInference func(context.Context) (context.Context, error)

// PrepareClipInference acquires the accelerator after the runner has staged
// and reviewed its media. Admission still owns the model, memory, and cleanup.
func (e *Engine) PrepareClipInference(ctx context.Context) (context.Context, error) {
	prepare, _ := ctx.Value(clipInferenceKey{}).(prepareClipInference)
	if prepare == nil {
		return nil, errors.New("clip inference has no prepared admission")
	}
	prepared, err := prepare(ctx)
	if errors.Is(err, jobs.ErrCapacityBusy) {
		return nil, fmt.Errorf("%w: %w", jobs.ErrPreparedAdmissionBusy, err)
	}
	return prepared, err
}

// ReleaseClipGPU gives the device back once inference exits so clip review
// can use the freed capacity. Admission still owns cleanup on every exit.
func ReleaseClipGPU(ctx context.Context) error {
	release, _ := ctx.Value(clipGPUReleaseKey{}).(func(context.Context) error)
	if release != nil {
		return release(ctx)
	}
	return nil
}

// ReleaseClipInference releases the exited worker's device and model memory
// before output review. The job retains its CPU, video buffers and review models.
func ReleaseClipInference(ctx context.Context) error {
	release, _ := ctx.Value(clipInferenceReleaseKey{}).(func(context.Context) error)
	if release != nil {
		return release(ctx)
	}
	return ReleaseClipGPU(ctx)
}

type admittedClipModel struct {
	profile    ClipModelProfile
	operation  string
	use        string
	native     video.NativeVideoRuntime
	generator  models.Model
	cpuCapable bool
	meta       map[string]string
}

type ClipModelOptions struct {
	Hosted         bool
	RequireGPU     bool
	ReviewRAMBytes int64
}

// AdmitClipModel reuses the image model resolver and capacity lease handling.
// Video staging and output publication remain under the video job's disk lease.
func (e *Engine) AdmitClipModel(ctx context.Context, job jobs.Job, profile ClipModelProfile, options ClipModelOptions) (jobs.Admission, error) {
	if err := profile.Validate(job.Operation); err != nil {
		return jobs.Admission{}, err
	}
	ctx = capacity.WithPriority(ctx, string(job.Priority))
	group := newLeaseGroup(ctx)
	admission := jobs.Admission{
		Context: ctx, Release: group.release, ReleaseRetryable: true,
		Meta: map[string]string{"model_id": profile.ModelID},
	}
	var native video.NativeVideoRuntime
	var cpuRuntimeErr error
	requireGPU := options.RequireGPU
	use := models.RightsUseLocalInference
	if options.Hosted {
		use = models.RightsUseHostedInference
	}
	var model models.Model
	var err error
	if profile.MotionCompensation {
		admission.Meta["motion_compensation"] = "true"
	}
	nativeStill := false
	if job.Operation == video.AnimateOperation {
		candidate, found := e.effectiveRegistry(ctx).ByID(profile.ModelID)
		nativeStill = found && candidate.Backend == "stable-diffusion.cpp" && candidate.Architecture == models.ArchWan22 && candidate.ServesOperation(job.Operation)
	}
	if video.ConditionedGeneration(job.Operation) && !nativeStill {
		model, err = e.prepareClipVACE(ctx, job, profile.ModelID, use)
		if err != nil {
			return admission, err
		}
	} else {
		var autoAcquire bool
		model, autoAcquire, err = e.planClipModel(ctx, job, profile.ModelID)
		if err != nil {
			return admission, err
		}
		if err := e.requireClipRights(ctx, model, use); err != nil {
			return admission, err
		}
		if job.Operation == video.GenerateOperation || nativeStill {
			requireGPU = requireGPU || model.Hardware.GPURequired
			if requireGPU && profile.ForceCPU {
				return admission, errors.New("this video request needs an accelerator, but the model profile forces CPU")
			}
			if !requireGPU {
				native, cpuRuntimeErr = video.DiscoverWan(ctx, model)
				if profile.ForceCPU && cpuRuntimeErr != nil {
					return admission, cpuRuntimeErr
				}
			}
		}
		if err := e.ensureRuntimeModel(ctx, model, job.ID, autoAcquire); err != nil {
			return admission, err
		}
		if e.deps.ModelRuntimeReadiness != nil {
			if ready, state := e.deps.ModelRuntimeReadiness(ctx, model.ID); !ready {
				return admission, fmt.Errorf("%w: %q (%s)", ErrModelNotRuntimeReady, model.ID, state)
			}
		}

	}

	var generator models.Model
	if job.Operation == video.AppearanceOperation && profile.AppearanceMethod == "vace" {
		generator, err = e.prepareClipVACE(ctx, job, profile.AppearanceGeneratorID, use)
		if err != nil {
			return admission, err
		}
		admission.Meta["appearance_generator_id"] = generator.ID
	}
	// A clip may contain sensitive input even when its processing model is not
	// marked NSFW-capable. A generated clip can also trigger escalation despite
	// that label. ReviewClip cannot acquire a missing escalation model mid-stream,
	// so hold every configured review stage before staging or rendering.
	releaseReview, err := e.holdReviewModels(ctx, job.ID, e.reviewModelIDs(true), jobs.AdmissionProgress(ctx))
	if err != nil {
		return admission, err
	}
	group.releases = append(group.releases, func(context.Context) error { releaseReview(); return nil })
	threads := min(4, runtime.NumCPU())
	if job.Operation == video.GenerateOperation || video.ConditionedGeneration(job.Operation) || generator.ID != "" {
		threads = min(8, runtime.NumCPU())
	}
	if e.deps.CPU == nil || e.deps.Memory == nil || e.deps.AcquireModelUse == nil {
		return admission, errors.New("modeled clip requires CPU, RAM and model-use admission")
	}
	owner := "image-tools:" + job.ID
	cpu, err := e.deps.CPU(ctx, owner+":cpu", int64(threads+2)*1000)
	if err != nil {
		return admission, busyIfTransient(err)
	}
	if cpu == nil {
		return admission, errors.New("modeled clip CPU admission returned no lease")
	}
	group.renew("CPU", cpu)
	buffers, err := e.deps.Memory(group.ctx, owner+":video", 1<<30)
	if err != nil {
		return admission, busyIfTransient(err)
	}
	if buffers == nil {
		return admission, errors.New("modeled clip video RAM admission returned no lease")
	}
	group.renew("video RAM", buffers)
	group.ctx = context.WithValue(group.ctx, cpuThreadsContextKey{}, threads)
	// Model memory has a shorter lifetime than the job's decode/review buffers.
	// Register the subgroup before acquiring anything so partial admission is
	// still cleaned up by the scheduler.
	modelMemory := newLeaseGroup(group.ctx)
	group.releases = append(group.releases, modelMemory.release)
	if options.ReviewRAMBytes < 0 || options.ReviewRAMBytes > 64<<30 {
		return admission, errors.New("video review RAM estimate must be between zero and 64 GiB")
	}
	modelLease, err := e.admitModelMemoryFloor(modelMemory, model, owner+":model", true, options.ReviewRAMBytes)
	if err != nil {
		return admission, err
	}
	var reviewShrink sharedcapacity.RAMShrinker
	if options.ReviewRAMBytes > 0 {
		var ok bool
		reviewShrink, ok = modelLease.(sharedcapacity.RAMShrinker)
		if !ok {
			return admission, errors.New("video review requires a shrinkable RAM lease")
		}
	}
	var generatorMemory *leaseGroup
	if generator.ID != "" {
		generatorMemory = newLeaseGroup(modelMemory.ctx)
		group.releases = append(group.releases, generatorMemory.release)
		if err := e.admitModelMemory(generatorMemory, generator, owner+":appearance-generator", true); err != nil {
			return admission, err
		}
		group.ctx = generatorMemory.ctx
	} else {
		group.ctx = modelMemory.ctx
	}
	gpu := newLeaseGroup(group.ctx)
	group.releases = append(group.releases, gpu.release)
	prepare := prepareClipInference(func(runCtx context.Context) (context.Context, error) {
		gpu.ctx = runCtx
		selected, err := e.prepareClipDevice(gpu, job, model, generator, native, profile.ForceCPU, requireGPU, cpuRuntimeErr, admission.Meta)
		if err != nil {
			return nil, err
		}
		if err := gpu.setActivity(gpu.ctx, true); err != nil {
			admission.Meta["capacity_activity"] = "unreported: " + err.Error()
		}
		admitted := admittedClipModel{profile: profile, operation: job.Operation, use: use, native: selected, generator: generator,
			cpuCapable: model.Hardware.CPUCapable && generator.ID == "" && !requireGPU && !video.ConditionedGeneration(job.Operation) && job.Operation != video.GenerateOperation,
			meta:       admission.Meta}
		return context.WithValue(gpu.ctx, clipModelKey{}, admitted), nil
	})
	admission.Context = context.WithValue(group.ctx, clipInferenceKey{}, prepare)
	admission.Context = context.WithValue(admission.Context, clipInferenceReleaseKey{}, func(cleanup context.Context) error {
		if err := gpu.release(cleanup); err != nil {
			return err
		}
		if generatorMemory != nil {
			if err := generatorMemory.release(cleanup); err != nil {
				return err
			}
		}
		if reviewShrink != nil {
			return reviewShrink.ShrinkRAM(cleanup, options.ReviewRAMBytes)
		}
		return modelMemory.release(cleanup)
	})
	admission.Meta["cpu_capacity_milli"] = strconv.Itoa((threads + 2) * 1000)
	if err := group.setActivity(admission.Context, true); err != nil {
		admission.Meta["capacity_activity"] = "unreported: " + err.Error()
	}
	if err := modelMemory.setActivity(admission.Context, true); err != nil {
		admission.Meta["capacity_activity"] = "unreported: " + err.Error()
	}
	if generatorMemory != nil {
		if err := generatorMemory.setActivity(admission.Context, true); err != nil {
			admission.Meta["capacity_activity"] = "unreported: " + err.Error()
		}
	}
	if options.ReviewRAMBytes > 0 {
		admission.Meta["video_review_ram_estimate_bytes"] = strconv.FormatInt(options.ReviewRAMBytes, 10)
	}
	return admission, nil
}

func (e *Engine) prepareClipDevice(group *leaseGroup, job jobs.Job, model, generator models.Model, native video.NativeVideoRuntime, forceCPU, requireGPU bool, cpuRuntimeErr error, meta map[string]string) (video.NativeVideoRuntime, error) {
	meta["execution_device"] = "cpu"
	if forceCPU {
		meta["capacity_fallback"] = "forced_cpu"
	} else if job.Operation == video.GenerateOperation || (job.Operation == video.AnimateOperation && model.Backend == "stable-diffusion.cpp") {
		selected, err := e.admitNativeVideoGPU(group, job, model, meta)
		if err != nil {
			return native, err
		}
		if selected.Device() != "" {
			native = selected
		}
	} else if video.ConditionedGeneration(job.Operation) || generator.ID != "" {
		vaceModel := generator
		if video.ConditionedGeneration(job.Operation) {
			vaceModel = model
		}
		if err := e.admitClipVACEGPU(group, job, vaceModel, meta); err != nil {
			return native, err
		}
	} else if err := e.admitSidecarClipGPU(group, job, model, meta); err != nil {
		return native, err
	}
	if (job.Operation == video.GenerateOperation || (job.Operation == video.AnimateOperation && model.Backend == "stable-diffusion.cpp")) && (requireGPU || cpuRuntimeErr != nil) && meta["execution_device"] == "cpu" {
		reason := meta["capacity_fallback"]
		if reason == "gpu_capacity_unavailable" {
			return native, fmt.Errorf("%w: video generation is waiting for GPU capacity", jobs.ErrCapacityBusy)
		}
		return native, errors.Join(fmt.Errorf("video generation needs a compatible GPU and sd-gpu runtime (%s)", reason), cpuRuntimeErr)
	}
	return native, nil
}

// ClipModelWorker builds the same isolated inference command used for image
// models, bound to the profile and model lease acquired by AdmitClipModel.
func (e *Engine) ClipModelWorker(ctx context.Context, python, reference string, params ClipWorkerParams) (func(context.Context) *exec.Cmd, error) {
	admitted, ok := ctx.Value(clipModelKey{}).(admittedClipModel)
	profile := admitted.profile
	if !ok {
		return nil, errors.New("clip worker has no admitted model")
	}
	model, ok := e.effectiveRegistry(ctx).ByID(profile.ModelID)
	if !ok {
		return nil, errors.New("admitted clip model has been removed")
	}
	if err := e.requireClipRights(ctx, model, admitted.use); err != nil {
		return nil, err
	}
	device := "cpu"
	if uuid, _ := ctx.Value(gpuDeviceContextKey{}).(string); uuid != "" {
		device = "cuda"
	}
	var args []string
	switch admitted.operation {
	case video.DeblurOperation:
		args = []string{"-m", "image_tools_sidecar.deblur", "--clip-stream", "--device", device}
	case video.ContinueOperation, video.AnimateOperation:
		if device != "cuda" {
			return nil, errors.New("conditioned video worker requires an admitted CUDA device")
		}
		args = []string{"-m", "image_tools_sidecar.clip_continue",
			"--vram-gb", strconv.Itoa(model.Hardware.MinVRAMGB),
			"--prompt=" + params.Prompt, "--negative-prompt=" + params.NegativePrompt,
			"--seed", strconv.FormatUint(uint64(params.Seed), 10)}
		if admitted.operation == video.AnimateOperation {
			if reference == "" {
				return nil, errors.New("still animation worker requires an input image")
			}
			args = append(args, "--image", reference)
			reference = ""
		}
	case video.SegmentOperation:
		if params.Segment == nil {
			return nil, errors.New("clip segmentation requires its point prompts")
		}
		if err := params.Segment.Validate(); err != nil {
			return nil, err
		}
		raw, err := json.Marshal(params.Segment)
		if err != nil {
			return nil, err
		}
		args = []string{"-m", "image_tools_sidecar.clip_segment", "--device", device, "--params=" + string(raw)}
		if params.Segment.UseBackgroundImage != (reference != "") {
			return nil, errors.New("clip cutout requires its staged background image")
		}
		if reference != "" {
			args = append(args, "--background-image", reference)
			reference = ""
		}

	case video.FaceSwapOperation:
		raw, err := json.Marshal(params)
		if err != nil {
			return nil, err
		}
		args = []string{"-m", "image_tools_sidecar.face_swap", "--clip-stream", "--device", device,
			"--track-similarity", strconv.FormatFloat(profile.MinimumSimilarity, 'g', -1, 64),
			"--track-margin", strconv.FormatFloat(profile.MinimumMargin, 'g', -1, 64), "--params", string(raw)}
		if profile.LandmarkTracking {
			args = append(args, "--landmark-tracking")
		}
		if profile.MotionCompensation {
			args = append(args, "--motion-compensation")
		}
		if profile.MinimumPoseSimilarity > 0 {
			args = append(args, "--track-pose-similarity", strconv.FormatFloat(profile.MinimumPoseSimilarity, 'g', -1, 64),
				"--track-iou", strconv.FormatFloat(profile.MinimumIOU, 'g', -1, 64))
		}
	case video.AppearanceOperation:
		args = []string{"-m", "image_tools_sidecar.clip_appearance", "--device", device,
			"--minimum-iou", strconv.FormatFloat(profile.MinimumIOU, 'g', -1, 64)}
		if profile.AppearanceMethod != "" {
			args = append(args, "--method", profile.AppearanceMethod)
		}
		if admitted.generator.ID != "" {
			generator, ok := e.effectiveRegistry(ctx).ByID(admitted.generator.ID)
			if !ok {
				return nil, errors.New("admitted appearance generator has been removed")
			}
			if err := e.requireClipRights(ctx, generator, admitted.use); err != nil {
				return nil, err
			}
			args = append(args, "--generator-model", e.absModelDir(generator.ID), "--prompt", params.Prompt,
				"--vram-gb", strconv.Itoa(admitted.generator.Hardware.MinVRAMGB))
		}
		for _, part := range params.Parts {
			args = append(args, "--part", part)
		}
	default:
		return nil, fmt.Errorf("unsupported admitted clip operation %q", admitted.operation)
	}
	args = append(args, "--model", e.absModelDir(model.ID))
	if reference != "" {
		args = append(args, "--reference", reference)
	}
	return func(runCtx context.Context) *exec.Cmd {
		return inferenceCommand(withPythonRuntime(runCtx, python), python, args...)
	}, nil
}

func (e *Engine) requireClipRights(ctx context.Context, model models.Model, use string) error {
	rights, err := models.EvaluateCurrentModelRights(ctx, e.deps.RightsEvaluator, model, use)
	if err != nil || rights.Status != "allowed" {
		return fmt.Errorf("model %q rights are not allowed for clip inference: %s", model.ID, rights.Reason)
	}
	return nil
}

func (e *Engine) planClipModel(ctx context.Context, job jobs.Job, modelID string) (models.Model, bool, error) {
	manifest, ok := capability.Get(job.Operation)
	if !ok {
		return models.Model{}, false, errors.New("clip operation has no capability declaration")
	}
	req := PlanRequest{Operation: manifest.ModelOperation, ModelOverride: modelID, ForceCPU: true,
		FallbackPolicy: "local_only", Priority: string(job.Priority)}
	model, nativeModelFound := e.effectiveRegistry(ctx).ByID(modelID)
	nativeStill := job.Operation == video.AnimateOperation && nativeModelFound && model.Backend == "stable-diffusion.cpp" && model.Architecture == models.ArchWan22
	if job.Operation == video.GenerateOperation || nativeStill {
		req.Operation, req.ForceCPU = job.Operation, false
		if !nativeModelFound || !model.ServesOperation(job.Operation) || !slices.Contains(manifest.Backends, model.Backend) ||
			(model.Architecture != models.ArchWan21 && model.Architecture != models.ArchWan22 && model.Architecture != models.ArchLTX23) {
			return models.Model{}, false, errors.New("generation requires a registered local video model")
		}
		directory := e.absModelDir(model.ID)
		var weightsErr error
		if model.Architecture == models.ArchLTX23 {
			_, weightsErr = ltxModelWeights(model, directory)
		} else {
			_, weightsErr = wanModelWeights(model, directory)
		}
		if weightsErr != nil {
			return models.Model{}, false, weightsErr
		}

		host, err := e.deps.Probe.Inventory(ctx)
		if err != nil {
			return models.Model{}, false, err
		}
		if !model.SupportsHost(host) {
			return models.Model{}, false, ErrModelUnsupportedHost
		}
		var overrides map[string]bool
		if e.deps.Enabled != nil {
			overrides, err = e.deps.Enabled(ctx)
			if err != nil {
				return models.Model{}, false, err
			}
		}
		if !models.EffectiveEnabled(model, overrides) {
			return models.Model{}, false, errors.New("generation model is disabled")
		}
		if !e.deps.ModelInstalled(model.ID) {
			return model, true, e.autoAcquireDecision(ctx, req, model)
		}
		return model, false, nil
	}
	if manifest.ModelOperation == "" {
		return models.Model{}, false, errors.New("clip operation has no model capability declaration")
	}
	plan, err := e.Plan(ctx, req)
	if err != nil {
		return models.Model{}, false, err
	}
	model, ok = e.effectiveRegistry(ctx).ByID(plan.ModelID)
	if !ok || plan.Provider != model.Backend || plan.Tier != backends.TierLocalCPU.String() || !slices.Contains(manifest.Backends, plan.Provider) {
		return models.Model{}, false, errors.New("clip operation requires a supported local CPU model")
	}
	return model, plan.AutoAcquire, nil
}

// Sidecar workers share the image backend's CUDA readiness probe and exact
// physical UUID binding. No GPU command is built without a granted lease.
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
	for _, provider := range e.deps.Backends.Providers("ocr") {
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
