package ai

import (
	"context"
	"errors"
	"io"
	"log"
	"time"

	"image-tools/internal/adapters"
	"image-tools/internal/backends"
	"image-tools/internal/capabilities"
	"image-tools/internal/capability"
	"image-tools/internal/capacity"
	internaljobs "image-tools/internal/jobs"
	"image-tools/internal/models"
	"image-tools/internal/posemap"
	"image-tools/internal/safety"
	"image-tools/internal/steps"
)

// BlobStore holds inputs and generated outputs in the job owner's namespace.
type BlobStore interface {
	Get(ctx context.Context, key string) (io.ReadCloser, string, error)
	Put(ctx context.Context, key string, r io.Reader, mime string) error
	// Delete must make a refused output inaccessible.
	Delete(ctx context.Context, key string) error
}

// ScanVerdict describes one output. The mandatory reviewer can flag, drop a variation or refuse the batch.
type ScanVerdict struct {
	NSFW        bool
	Score       float64
	HardRefusal string
	// Record measurements and reasons here, never the image.
	Detail string
	// An empty action falls back to HardRefusal and NSFW.
	Action     string
	ReasonCode string
	// Evidence describes the review. Finding is specific to this output.
	Evidence string
	Finding  string
	// Hold is set only by a confirmed adult-policy decision.
	Hold bool
	// DropVariation deletes only this refused output and returns the others.
	DropVariation bool
}

// ActionOrDerived fills Action for a scanner that did not set it.
func (v ScanVerdict) ActionOrDerived() string {
	if v.Action != "" {
		return v.Action
	}
	switch {
	case v.HardRefusal != "":
		return "refuse"
	case v.NSFW:
		return "flag"
	default:
		return "allow"
	}
}

// ReasonCodeOrDerived fills ReasonCode for a simple scanner.
func (v ScanVerdict) ReasonCodeOrDerived() string {
	if v.ReasonCode != "" {
		return v.ReasonCode
	}
	switch v.ActionOrDerived() {
	case "refuse":
		return "sexual_minor_face"
	case "flag":
		return "sexual_adult"
	default:
		return "clean"
	}
}

// ReviewBatch preserves the input order. Evidence covers the whole batch.
type ReviewBatch struct {
	Verdicts []ScanVerdict
	Evidence string
}

// ReviewSource pins the producer's safety requirements and download policy through review.
type ReviewSource struct {
	NSFWCapable   bool
	InstalledOnly bool
}

type reviewSourceKey struct{}

// WithReviewSource returns a context carrying the producing model's review facts.
func WithReviewSource(ctx context.Context, src ReviewSource) context.Context {
	return context.WithValue(ctx, reviewSourceKey{}, src)
}

// ReviewSourceFromContext returns the review facts set by the engine (zero when none).
func ReviewSourceFromContext(ctx context.Context) ReviewSource {
	src, _ := ctx.Value(reviewSourceKey{}).(ReviewSource)
	return src
}

// ImageScanner provides the optional scan of the primary result.
type ImageScanner func(ctx context.Context, img []byte) (ScanVerdict, error)

// OutputScanner reviews every produced variation in one call.
type OutputScanner func(ctx context.Context, images [][]byte) (ReviewBatch, error)

// QuarantineItem retains the refusal evidence alongside a privately held artifact.
type QuarantineItem struct {
	JobID        string
	OriginalRef  string
	ReasonCode   string
	SafetyReview string
	Score        float64
	Evidence     string
	Finding      string
	MIME         string
}

// QuarantineFunc returns a private, time-limited key. Without it, refused outputs are just deleted.
type QuarantineFunc func(ctx context.Context, item QuarantineItem, data []byte) (string, error)

// PosePreprocessor writes the OpenPose PNG inside the admitted job's temporary directory.
type PosePreprocessor func(ctx context.Context, req posemap.Request) error

// Deps supplies the catalog, execution resources, review and persistence services.
type Deps struct {
	MaintenanceFile string
	Registry        *models.Registry
	Backends        *backends.Registry
	// RightsEvaluator must load current trusted facts at execution. A nil evaluator denies use.
	RightsEvaluator models.RightsEvaluator
	Probe           capabilities.Probe
	Store           BlobStore
	// Enabled and DefaultOverride overlay the registry on each planning request.
	Enabled         func(ctx context.Context) (map[string]bool, error)
	DefaultOverride func(ctx context.Context, operation string) (string, error)
	ModelInstalled  func(modelID string) bool
	// Automatic installs require both eligibility and a configured installer.
	AutoAcquirable func(ctx context.Context, model models.Model) error
	AcquireModel   func(ctx context.Context, modelID, jobID string, emit func(progress int, message string)) error
	// Revalidatable checks whether installation can repair the current state.
	Revalidatable          func(ctx context.Context, model models.Model, reason string) error
	InstallEstimateSeconds func(sizeMBApprox int) int
	// Runtime readiness can lag installation while a backend artifact is built.
	ModelRuntimeReadiness func(ctx context.Context, modelID string) (bool, string)
	// A successful use lock must return a release function. It prevents concurrent offload.
	AcquireModelUse func(modelID string) (release func(), err error)
	// Custom models extend the registry without replacing seed rows.
	CustomModels func(ctx context.Context) ([]models.Model, error)
	ModelsRoot   string
	// Adapter directories are resolved and pinned at submit time.
	AdapterByID       func(id string) (adapters.Adapter, bool)
	AdapterEnabled    func(ctx context.Context) (func(id string) bool, error)
	AdapterInstalled  func(id string) bool
	AcquireAdapterUse func(id string) (func(), error)
	AdaptersRoot      string
	// AutoScan is optional. ReviewOutput runs for every produced raster when configured.
	AutoScan     ImageScanner
	ReviewOutput OutputScanner
	Quarantine   QuarantineFunc
	// Review escalation models are held up front for sources with stricter requirements.
	ReviewModels           []string
	ReviewEscalationModels []string
	PosePreprocessor       PosePreprocessor
	// The host broker owns device, memory, CPU and disk claims. Disk admission is mandatory.
	Capacity capacity.Broker
	Memory   capacity.MemoryAdmission
	CPU      capacity.MemoryAdmission
	Disk     capacity.DiskAdmission
	// Cloud limits depend on durable job history and the scheduler clock.
	Route  RouteConfig
	Gate   *safety.Gate
	Jobs   JobSource
	Now    func() time.Time
	Logger *log.Logger
}

// Engine builds and runs AI-op jobs over the configured seams.
type Engine struct {
	deps Deps
	// yield bounds how long a GPU claim is retried after an idle resident was
	// unloaded; see claimGPU. The zero value retries once, immediately.
	yield yieldPacing
}

// NewEngineWithRightsEvaluator installs the production rights evaluator.
func NewEngineWithRightsEvaluator(deps Deps, evaluator models.RightsEvaluator) (*Engine, error) {
	deps.RightsEvaluator = evaluator
	return NewEngine(deps)
}

// NewEngine validates deps and returns the engine.
func NewEngine(deps Deps) (*Engine, error) {
	if deps.Registry == nil || deps.Backends == nil || deps.Probe == nil || deps.Store == nil {
		return nil, errors.New("ai: Registry, Backends, Probe, and Store are required")
	}
	if deps.ModelInstalled == nil {
		return nil, errors.New("ai: ModelInstalled is required")
	}
	if deps.Logger == nil {
		deps.Logger = log.Default()
	}
	return &Engine{deps: deps, yield: defaultYieldPacing}, nil
}

// CapacityManagedGPU distinguishes brokered total memory from currently free memory in previews.
func (e *Engine) CapacityManagedGPU() bool { return e.deps.Capacity != nil }

// ModelByID resolves custom models as well as seed models for submit traces.
func (e *Engine) ModelByID(id string) (models.Model, bool) {
	return e.effectiveRegistry(context.Background()).ByID(id)
}

// A custom-store failure must leave trusted seed models available.
func (e *Engine) effectiveRegistry(ctx context.Context) *models.Registry {
	if e.deps.CustomModels == nil {
		return e.deps.Registry
	}
	customs, err := e.deps.CustomModels(ctx)
	if err != nil {
		e.deps.Logger.Printf("ai: list custom models (using seed registry): %v", err)
		return e.deps.Registry
	}
	merged, err := e.deps.Registry.WithCustom(customs)
	if err != nil {
		e.deps.Logger.Printf("ai: merge custom models (using seed registry): %v", err)
		return e.deps.Registry
	}
	return merged
}

// Payload persists the selected model and its provider. Admission rechecks them before use.
type Payload struct {
	Swap         steps.Swap `json:"swap,omitempty"`
	Use          safety.Use `json:"use,omitempty"`
	Operation    string     `json:"operation"`
	InputKey     string     `json:"input_key,omitempty"`
	MaskKey      string     `json:"mask_key,omitempty"`
	ReferenceKey string     `json:"reference_key,omitempty"`
	ModelID      string     `json:"model_id"`
	// The scheduler rejects legacy unpinned work at recovery.
	Backend          string                     `json:"backend,omitempty"`
	Tier             string                     `json:"tier,omitempty"`
	GPU              bool                       `json:"gpu"`
	AllowBYOK        bool                       `json:"allow_byok,omitempty"`
	CapacityPriority string                     `json:"capacity_priority,omitempty"`
	AllowReclaim     bool                       `json:"allow_reclaim,omitempty"`
	RequireGPU       bool                       `json:"require_gpu,omitempty"`
	AutoScanNSFW     bool                       `json:"auto_scan_nsfw,omitempty"`
	Variations       int                        `json:"variations,omitempty"`
	Params           map[string]string          `json:"params,omitempty"`
	Adapters         []adapters.ResolvedAdapter `json:"adapters,omitempty"`
	// AutoAcquire can install the pinned producer. InstalledOnly also forbids downloads for its checks.
	AutoAcquire   bool `json:"auto_acquire,omitempty"`
	InstalledOnly bool `json:"installed_only,omitempty"`
	// Route records the original choice, caps and any permitted fallback.
	Route *RouteState `json:"route,omitempty"`
	// PreserveIdentity is the caller's choice for edit_instruct; nil means on.
	PreserveIdentity *bool `json:"preserve_identity,omitempty"`
	// ConsentAffirmed comes from the caller. Only the server can waive consent after detecting no people.
	ConsentAffirmed bool   `json:"consent_affirmed,omitempty"`
	ConsentWaived   bool   `json:"consent_waived,omitempty"`
	ConsentBasis    string `json:"consent_basis,omitempty"`
	// Execution-only binding selected from a fresh inventory before admission.
	GPUUUID string `json:"-"`
}

// LaneForTier sends remote requests to the network lane and local work to the shared accelerator queue.
func LaneForTier(tier string) internaljobs.Lane {
	switch tier {
	case "byok-cloud":
		return internaljobs.LaneNetwork
	default:
		return internaljobs.LaneGPU
	}
}

// OpRunner matches the dispatcher's signature.
type OpRunner = func(ctx context.Context, job internaljobs.Job, emit func(progress int, message string)) (internaljobs.Result, error)

// BuildRunners includes every catalog operation and expands staged edits at execution.
func (e *Engine) BuildRunners() map[string]OpRunner {
	runners := make(map[string]OpRunner, len(catalog))
	for _, name := range Names() {
		op := name
		run := e.run
		if manifest, ok := capability.Get(op); ok && manifest.Extent != nil {
			run = e.applySwap
		}
		runners[op] = func(ctx context.Context, job internaljobs.Job, emit func(progress int, message string)) (internaljobs.Result, error) {
			return run(ctx, op, job, emit)
		}
	}
	return runners
}
