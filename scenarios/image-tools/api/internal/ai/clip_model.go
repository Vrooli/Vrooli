package ai

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"

	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"

	"image-tools/internal/backends"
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
	if operation != video.FaceSwapOperation && (p.MotionCompensation || p.LandmarkTracking) {
		return errors.New("motion compensation and landmark tracking require a face swap profile")
	}
	switch operation {
	case video.FaceSwapOperation:
		return p.validateTracking()
	case video.GenerateOperation, video.SegmentOperation, video.DeblurOperation:
	case video.ContinueOperation, video.AnimateOperation:
		if p.ForceCPU {
			return errors.New("conditioned VACE generation requires GPU execution")
		}
	case video.AppearanceOperation:
		return p.validateAppearance()
	default:
		return fmt.Errorf("unsupported clip model operation %q", operation)
	}
	return nil
}

func (p ClipModelProfile) validateTracking() error {
	if p.LandmarkTracking && p.MinimumPoseSimilarity == 0 {
		return errors.New("landmark tracking requires a face swap profile with calibrated pose coverage")
	}
	if !validThreshold(p.MinimumSimilarity, 1) || !validThreshold(p.MinimumMargin, 2) {
		return errors.New("face swap profile requires valid identity tracking bounds")
	}
	if p.MinimumPoseSimilarity != 0 && !(p.MinimumPoseSimilarity >= p.MinimumSimilarity && p.MinimumPoseSimilarity <= 1 && validThreshold(p.MinimumIOU, 1)) {
		return errors.New("face pose coverage requires minimum_pose_similarity at least minimum_similarity and minimum_iou in (0, 1]")
	}
	return nil
}

func validThreshold(v, bound float64) bool { return v > 0 && v <= bound }

func (p ClipModelProfile) validateAppearance() error {
	if !validThreshold(p.MinimumIOU, 1) {
		return errors.New("appearance profile requires minimum_iou in (0, 1]")
	}
	switch p.AppearanceMethod {
	case "", "texture", "color":
	case "vace":
		if strings.TrimSpace(p.AppearanceGeneratorID) == "" || p.ForceCPU {
			return errors.New("vace appearance requires an appearance_generator_id and GPU execution")
		}
	default:
		return errors.New("appearance_method must be texture, color or vace")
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

type (
	clipModelKey            struct{}
	clipGPUReleaseKey       struct{}
	clipInferenceReleaseKey struct{}
	clipInferenceKey        struct{}
)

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

// A clip keeps CPU and staging buffers through review. The device is
// acquired only after media preparation. Model memory can then shrink
// to the requested review floor.
type clipAdmission struct {
	admittedClipModel
	engine                            *Engine
	job                               jobs.Job
	model                             models.Model
	options                           ClipModelOptions
	group, weights, auxiliary, device *leaseGroup
	shrink                            sharedcapacity.RAMShrinker
	cpuRuntimeErr                     error
}

func (e *Engine) AdmitClipModel(ctx context.Context, job jobs.Job, profile ClipModelProfile, options ClipModelOptions) (jobs.Admission, error) {
	if err := profile.Validate(job.Operation); err != nil {
		return jobs.Admission{}, err
	}
	if floor := options.ReviewRAMBytes; floor < 0 || floor > 64<<30 {
		return jobs.Admission{}, errors.New("video review RAM estimate must be between zero and 64 GiB")
	}
	if profile.ForceCPU && options.RequireGPU {
		return jobs.Admission{}, errors.New("this video request needs an accelerator, but the model profile forces CPU")
	}
	ctx = capacity.WithPriority(ctx, string(job.Priority))
	meta := map[string]string{"model_id": profile.ModelID}
	if profile.MotionCompensation {
		meta["motion_compensation"] = "true"
	}
	a := clipAdmission{
		engine: e, job: job, options: options, group: newLeaseGroup(ctx),
		admittedClipModel: admittedClipModel{profile: profile, operation: job.Operation, use: models.RightsUseLocalInference, meta: meta},
	}
	if options.Hosted {
		a.use = models.RightsUseHostedInference
	}
	out := jobs.Admission{Context: ctx, Release: a.group.release, ReleaseRetryable: true, Meta: meta}
	if err := a.prepare(ctx); err != nil {
		return out, err
	}
	if err := a.reserve(); err != nil {
		return out, err
	}
	a.device = a.child()
	out.Context = context.WithValue(a.group.ctx, clipInferenceKey{}, prepareClipInference(a.bind))
	out.Context = context.WithValue(out.Context, clipInferenceReleaseKey{}, a.release)
	return out, nil
}

func nativeClip(op string, m models.Model) bool {
	return op == video.GenerateOperation || op == video.AnimateOperation && m.Backend == "stable-diffusion.cpp" && m.Architecture == models.ArchWan22 && m.ServesOperation(op)
}

func (a *clipAdmission) prepare(ctx context.Context) error {
	e := a.engine
	model, acquire, err := e.planClipModel(ctx, a.job, a.profile.ModelID)
	if err != nil {
		return err
	}
	a.model = model
	if err := a.load(ctx, model, acquire); err != nil {
		return err
	}
	if a.operation == video.AppearanceOperation && a.profile.AppearanceMethod == "vace" {
		candidate, _ := e.effectiveRegistry(ctx).ByID(a.profile.AppearanceGeneratorID)
		a.generator, acquire, err = e.planClipVACE(ctx, a.job, candidate)
		if err != nil {
			return err
		}
		if err := a.load(ctx, a.generator, acquire); err != nil {
			return err
		}
		a.meta["appearance_generator_id"] = a.generator.ID
	}
	release, err := e.holdReviewModels(ctx, a.job.ID, e.reviewModelIDs(true), jobs.AdmissionProgress(ctx))
	if err != nil {
		return err
	}
	a.group.onRelease(release)
	return nil
}

func (a *clipAdmission) load(ctx context.Context, model models.Model, acquire bool) error {
	if err := a.engine.requireClipRights(ctx, model, a.use); err != nil {
		return err
	}
	if nativeClip(a.operation, a.model) {
		if err := a.nativeRuntime(ctx); err != nil {
			return err
		}
	}
	return a.engine.ensureRuntimeModel(ctx, model, a.job.ID, acquire)
}

func (a *clipAdmission) nativeRuntime(ctx context.Context) error {
	a.options.RequireGPU = a.options.RequireGPU || a.model.Hardware.GPURequired
	if a.options.RequireGPU {
		if a.profile.ForceCPU {
			return errors.New("this video request needs an accelerator, but the model profile forces CPU")
		}
		return nil
	}
	a.native, a.cpuRuntimeErr = video.DiscoverWan(ctx, a.model)
	if a.profile.ForceCPU {
		return a.cpuRuntimeErr
	}
	return nil
}

func (a *clipAdmission) child() *leaseGroup {
	child := newLeaseGroup(a.group.ctx)
	a.group.releases = append(a.group.releases, child.release)
	return child
}

func (a *clipAdmission) report(group *leaseGroup) {
	if err := group.setActivity(group.ctx, true); err != nil {
		a.meta[capacityActivityMetadataKey] = "unreported: " + err.Error()
	}
}

func (a *clipAdmission) reserve() error {
	d := a.engine.deps
	if d.CPU == nil || d.Memory == nil || d.AcquireModelUse == nil {
		return errors.New("modeled clip requires CPU, RAM and model-use admission")
	}

	threads := 4
	if a.operation == video.GenerateOperation || video.ConditionedGeneration(a.operation) || a.generator.ID != "" {
		threads = 8
	}
	threads = min(threads, runtime.NumCPU())
	milli := int64(threads+2) * 1000
	owner := "image-tools:" + a.job.ID
	if _, err := a.group.claim("CPU", d.CPU, owner+":cpu", milli); err != nil {
		return err
	}
	if _, err := a.group.claim("video RAM", d.Memory, owner+":video", 1<<30); err != nil {
		return err
	}
	a.group.ctx = context.WithValue(a.group.ctx, cpuThreadsContextKey{}, threads)
	a.meta["cpu_capacity_milli"] = strconv.FormatInt(milli, 10)
	a.report(a.group)
	return a.reserveWeights(owner)
}

func (a *clipAdmission) reserveWeights(owner string) error {
	floor := a.options.ReviewRAMBytes
	a.weights = a.child()
	lease, err := a.engine.admitModelMemoryFloor(a.weights, a.model, owner+":model", true, floor)
	if err != nil {
		return err
	}
	if floor > 0 {
		var ok bool
		a.shrink, ok = lease.(sharedcapacity.RAMShrinker)
		if !ok {
			return errors.New("video review requires a shrinkable RAM lease")
		}
		a.meta["video_review_ram_estimate_bytes"] = strconv.FormatInt(floor, 10)
	}
	a.report(a.weights)
	a.group.ctx = a.weights.ctx
	if a.generator.ID != "" {
		a.auxiliary = a.child()
		if err := a.engine.admitModelMemory(a.auxiliary, a.generator, owner+":appearance-generator", true); err != nil {
			return err
		}
		a.group.ctx = a.auxiliary.ctx
		a.report(a.auxiliary)
	}
	return nil
}

func (a *clipAdmission) release(ctx context.Context) error {
	if err := a.device.release(ctx); err != nil {
		return err
	}
	if a.auxiliary != nil {
		if err := a.auxiliary.release(ctx); err != nil {
			return err
		}
	}
	if a.shrink != nil {
		return a.shrink.ShrinkRAM(ctx, a.options.ReviewRAMBytes)
	}
	return a.weights.release(ctx)
}

func (a *clipAdmission) bind(ctx context.Context) (context.Context, error) {
	a.device.ctx = ctx
	a.meta["execution_device"] = "cpu"
	if err := a.selectDevice(); err != nil {
		return nil, err
	}
	a.report(a.device)
	return context.WithValue(a.device.ctx, clipModelKey{}, a.admittedClipModel), nil
}

func (a *clipAdmission) selectDevice() error {
	switch {
	case a.profile.ForceCPU:
		a.meta["capacity_fallback"] = "forced_cpu"
	case nativeClip(a.operation, a.model):
		return a.nativeDevice()
	case video.ConditionedGeneration(a.operation):
		return a.engine.admitClipVACEGPU(a.device, a.job, a.model, a.meta)
	case a.generator.ID != "":
		return a.engine.admitClipVACEGPU(a.device, a.job, a.generator, a.meta)
	default:
		a.cpuCapable = a.model.Hardware.CPUCapable && !a.options.RequireGPU
		if err := a.engine.admitSidecarClipGPU(a.device, a.job, a.model, a.meta); err != nil {
			return err
		}
		if a.options.RequireGPU && ClipGPUUUID(a.device.ctx) == "" {
			return fmt.Errorf("%w: %s", ErrGPURequired, a.meta["capacity_fallback"])
		}
	}
	return nil
}

func (a *clipAdmission) nativeDevice() error {
	selected, err := a.engine.admitNativeVideoGPU(a.device, a.job, a.model, a.meta)
	if err != nil {
		return err
	}
	if selected.Device() != "" {
		a.native = selected
	}
	if a.meta["execution_device"] != "cpu" || !a.options.RequireGPU && a.cpuRuntimeErr == nil {
		return nil
	}
	reason := a.meta["capacity_fallback"]
	if reason == "gpu_capacity_unavailable" {
		return fmt.Errorf("%w: video generation is waiting for GPU capacity", jobs.ErrCapacityBusy)
	}
	return errors.Join(fmt.Errorf("video generation needs a compatible GPU and sd-gpu runtime (%s)", reason), a.cpuRuntimeErr)
}

func (e *Engine) requireClipRights(ctx context.Context, model models.Model, use string) error {
	rights, err := models.EvaluateCurrentModelRights(ctx, e.deps.RightsEvaluator, model, use)
	if err != nil || rights.Status != "allowed" {
		return fmt.Errorf("model %q rights are not allowed for clip inference: %s", model.ID, rights.Reason)
	}
	return nil
}

func (e *Engine) planClipModel(ctx context.Context, job jobs.Job, id string) (models.Model, bool, error) {
	op := job.Operation
	manifest, ok := capability.Get(op)
	if !ok {
		return models.Model{}, false, errors.New("clip operation has no capability declaration")
	}
	if op == video.GenerateOperation || video.ConditionedGeneration(op) {
		model, _ := e.effectiveRegistry(ctx).ByID(id)
		if nativeClip(op, model) {
			return e.planNativeClip(ctx, job, model, manifest.Backends)
		}
		return e.planClipVACE(ctx, job, model)
	}
	if manifest.ModelOperation == "" {
		return models.Model{}, false, errors.New("clip operation has no model capability declaration")
	}
	req := PlanRequest{Operation: manifest.ModelOperation, ModelOverride: id, ForceCPU: true, FallbackPolicy: "local_only", Priority: string(job.Priority)}
	routed, err := e.planRoute(ctx, req)
	if err != nil {
		return models.Model{}, false, err
	}
	res := routed.res
	if res.Provider != res.Model.Backend || res.Tier != backends.TierLocalCPU.String() || !slices.Contains(manifest.Backends, res.Provider) {
		return models.Model{}, false, errors.New("clip operation requires a supported local CPU model")
	}
	var plan Plan
	err = e.planWeights(ctx, req, res.Model, &plan)
	return res.Model, plan.AutoAcquire, err
}

func (e *Engine) planNativeClip(ctx context.Context, job jobs.Job, m models.Model, providers []string) (models.Model, bool, error) {
	if !m.ServesOperation(job.Operation) || !slices.Contains(providers, m.Backend) {
		return models.Model{}, false, errors.New("generation requires a registered local video model")
	}
	var err error
	dir := e.absModelDir(m.ID)
	switch m.Architecture {
	case models.ArchLTX23:
		_, err = ltxModelWeights(m, dir)
	case models.ArchWan21, models.ArchWan22:
		_, err = wanModelWeights(m, dir)
	default:
		err = errors.New("generation requires a registered local video model")
	}
	if err != nil {
		return models.Model{}, false, err
	}
	if err = e.checkClipHost(ctx, m, false); err != nil {
		return models.Model{}, false, err
	}
	if !e.deps.ModelInstalled(m.ID) {
		return m, true, e.autoAcquireDecision(ctx, PlanRequest{Operation: job.Operation, ModelOverride: m.ID}, m)
	}
	return m, false, nil
}

func (e *Engine) checkClipHost(ctx context.Context, m models.Model, requireVRAM bool) error {
	host, err := e.deps.Probe.Inventory(ctx)
	if err != nil {
		return err
	}
	if !m.SupportsHost(host) {
		return ErrModelUnsupportedHost
	}
	if requireVRAM {
		if total, known := host.MaxVRAMBytes(); !known || total < uint64(modelVRAMClaimBytes(m)) {
			return errors.New("Wan VACE requires a supported GPU with at least its model's VRAM budget")
		}
	}
	overlay, err := e.enabledOverlay(ctx)
	if err != nil {
		return err
	}
	if !models.EffectiveEnabled(m, overlay) {
		return fmt.Errorf("generation model %q is disabled", m.ID)
	}
	return nil
}
