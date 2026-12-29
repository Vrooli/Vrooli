package ai

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"image-tools/internal/adapters"
	"image-tools/internal/backends"
	"image-tools/internal/models"
	"image-tools/internal/resolver"
	"image-tools/internal/safety"
)

// Plan pins the selected model, device, provider, routing and installation choices for submission.
type Plan struct {
	ModelID          string
	Provider         string
	Tier             string
	Warnings         []string
	EstimatedSeconds int
	GPUViable        bool
	// Adapter requirements can raise the operation’s consent weight.
	Weight        string
	Adapters      []adapters.ResolvedAdapter
	AutoAcquire   bool
	InstalledOnly bool
	// AllowBYOK includes the effective permission when routing selected the cloud.
	AllowBYOK bool
	Route     *RouteState
	// Merge defaults without overwriting the caller’s parameters.
	Params map[string]string
}

// PlanRequest drives pre-submit selection.
type PlanRequest struct {
	Use            safety.Use
	Operation      string
	ModelOverride  string
	AllowBYOK      bool
	QualityPolicy  string
	FallbackPolicy string
	Priority       string
	Canvas         models.Canvas
	AllowReclaim   bool
	RequireGPU     bool
	ForceCPU       bool
	Role           string
	// Adapters is the requested conditioning stack (resolved + validated here so an
	// incompatible/not-Ready/uninstalled adapter is rejected before any job).
	Adapters []adapters.AdapterRequest
	// AutoAcquire is the caller's choice; nil uses the service default (on).
	// false keeps the "not installed" refusal for missing weights.
	AutoAcquire *bool
	// Prompt, Variations and EditStyle feed the cloud role choice and the cost
	// estimate. MaxWaitSeconds and MaxCostUSD are the caller's routing limits;
	// nil uses the deployment default (see RouteConfig).
	Prompt          string
	Variations      int
	EditStyle       string
	MaxWaitSeconds  *int
	MaxCostUSD      *float64
	ConsentAffirmed bool
	// InputFaces is memoized by the submitter. A nil counter leaves consent required.
	InputFaces func(ctx context.Context) (int, error)
}

// ErrModelNotInstalled is returned by Plan when the selected model's weights are
// not on disk and the job cannot acquire them automatically (caller opt-out,
// service switch off, manual/custom source, disabled or rights refusal), and by
// admission when an automatic acquisition fails.
var (
	ErrModelNotInstalled    = errors.New("ai: selected model is not installed")
	ErrModelNotRuntimeReady = errors.New("ai: selected model is not runtime-ready")
	ErrModelUnsupportedHost = errors.New("ai: selected model does not support the current host")
	ErrGPURequired          = errors.New("ai: requested local GPU execution is unavailable")
)

func (req PlanRequest) installedOnly() bool { return req.AutoAcquire != nil && !*req.AutoAcquire }

// Plan resolves one snapshot of enabled models, adapters and devices. A job
// pins the result and admission rechecks availability under its use leases.
func (e *Engine) Plan(ctx context.Context, req PlanRequest) (Plan, error) {
	if !Has(req.Operation) {
		return Plan{}, fmt.Errorf("ai: unknown operation %q", req.Operation)
	}
	if req.RequireGPU && req.ForceCPU {
		return Plan{}, errors.New("ai: require_gpu and force_cpu cannot both be set")
	}
	routed, err := e.planRoute(ctx, req)
	if err != nil {
		return Plan{}, err
	}
	res := routed.res
	if err := e.checkGPU(req.RequireGPU, res.Tier == backends.TierLocalGPU.String() && res.GPUViable, req.Operation, res.Model.ID); err != nil {
		return Plan{}, err
	}
	p := Plan{
		ModelID: res.Model.ID, Provider: res.Provider, Tier: res.Tier, Weight: res.Weight, GPUViable: res.GPUViable,
		Warnings: slices.Clone(res.Warnings), Adapters: slices.Clone(res.Adapters),
		EstimatedSeconds: e.deps.Registry.Evidence.Wait(ctx, req.Operation, res.Model.ID, res.Tier),
		InstalledOnly:    req.installedOnly(),
		AllowBYOK:        req.AllowBYOK || routed.allowBYOK, Route: routed.state, Params: routed.params,
	}
	for i, a := range p.Adapters {
		p.Adapters[i].Dir = e.absAdapterDir(a.ID)
	}
	if err := e.planWeights(ctx, req, res.Model, &p); err != nil {
		return Plan{}, err
	}
	p.Warnings = append(p.Warnings, routed.warnings...)
	return p, nil
}

func (e *Engine) checkGPU(required, viable bool, op, id string) error {
	if !required {
		return nil
	}
	if e.deps.Capacity == nil {
		return fmt.Errorf("%w: capacity manager is unavailable", ErrGPURequired)
	}
	if !viable {
		return fmt.Errorf("%w for operation %q with model %q", ErrGPURequired, op, id)
	}
	return nil
}

type availability struct {
	installed, ready bool
	state            string
}

func (e *Engine) availability(ctx context.Context, id string) availability {
	if !e.deps.ModelInstalled(id) {
		return availability{}
	}
	a := availability{installed: true, ready: true}
	if e.deps.ModelRuntimeReadiness != nil {
		a.ready, a.state = e.deps.ModelRuntimeReadiness(ctx, id)
	}
	return a
}

func (e *Engine) planWeights(ctx context.Context, req PlanRequest, m models.Model, p *Plan) error {
	a := e.availability(ctx, m.ID)
	p.AutoAcquire = !a.ready
	switch {
	case !a.installed:
		if err := e.autoAcquireDecision(ctx, req, m); err != nil {
			return err
		}
		if estimate := e.deps.InstallEstimateSeconds; estimate != nil {
			p.EstimatedSeconds += estimate(m.SizeMBApprox)
		}
		p.Warnings = append(p.Warnings, fmt.Sprintf("model %s is not installed; the job will acquire its weights (~%d MB) before running", m.ID, m.SizeMBApprox))
	case !a.ready:
		if err := e.revalidateDecision(ctx, req, m, a.state); err != nil {
			return err
		}
		p.Warnings = append(p.Warnings, fmt.Sprintf("model %s is installed but not runtime-ready (%s); the job will revalidate it before running", m.ID, a.state))
	}
	if p.InstalledOnly {
		return e.checkReviewWeights(req.Operation, m.CapabilityLabels.NSFWCapable)
	}
	return nil
}

// One resolver sees the same registry as its enabled overlay, including
// during cloud fallback. A fresh attempt gets a fresh registry.
type candidates struct {
	*resolver.Resolver
	req resolver.Request
}

func (e *Engine) candidates(ctx context.Context, req PlanRequest) (candidates, error) {
	host, err := e.deps.Probe.Inventory(ctx)
	if err != nil {
		return candidates{}, fmt.Errorf("ai: host probe: %w", err)
	}
	enabledOverlay, err := e.enabledOverlay(ctx)
	if err != nil {
		return candidates{}, err
	}
	override := req.ModelOverride
	if override == "" && e.deps.DefaultOverride != nil {
		pinned, derr := e.deps.DefaultOverride(ctx, req.Operation)
		if derr != nil {
			return candidates{}, fmt.Errorf("ai: load op default: %w", derr)
		}
		override = pinned
	}
	// The Resolver is the single home for op→model→technique→backend resolution
	// (it does model selection + native/derived technique derivation + backend-tier
	// selection + the consent weight). The engine adds only the install gate and
	// the ETA, which are submit-edge concerns the read-only explain surface omits.
	adapterEnabled, err := e.adapterEnabledFunc(ctx)
	if err != nil {
		return candidates{}, err
	}
	registry := e.effectiveRegistry(ctx)
	return candidates{Resolver: resolver.New(registry, e.deps.Backends, e.deps.RightsEvaluator), req: resolver.Request{
		Operation:          req.Operation,
		ModelOverride:      override,
		Host:               host,
		AllowBYOK:          req.AllowBYOK,
		FallbackPolicy:     req.FallbackPolicy,
		QualityPolicy:      req.QualityPolicy,
		PreferRemote:       strings.TrimSpace(req.Role) != "",
		CapacityManagedGPU: e.deps.Capacity != nil,
		Canvas:             req.Canvas,
		ForceCPU:           req.ForceCPU,
		IsEnabled:          registry.EnabledWithOverlay(enabledOverlay),
		RightsEvaluator:    e.deps.RightsEvaluator,
		Adapters:           req.Adapters,
		AdapterByID:        e.deps.AdapterByID,
		AdapterEnabled:     adapterEnabled,
		AdapterInstalled:   e.deps.AdapterInstalled,
	}}, nil
}

func (c candidates) cloud(ctx context.Context) (resolver.Resolution, error) {
	cloudReq := c.req
	cloudReq.AllowBYOK = true
	cloudReq.FallbackPolicy = "cloud_allowed"
	cloudReq.PreferRemote = true
	cloudReq.ModelOverride = ""
	cloudReq.ForceCPU = false
	cloudReq.Adapters = nil
	res, err := c.Resolve(ctx, cloudReq)
	if err != nil {
		return resolver.Resolution{}, err
	}
	if res.Tier != backends.TierBYOK.String() {
		return resolver.Resolution{}, fmt.Errorf("the cloud tier did not resolve (got %s)", res.Tier)
	}
	return res, nil
}

func (e *Engine) autoAcquireDecision(ctx context.Context, req PlanRequest, model models.Model) error {
	if req.installedOnly() {
		return fmt.Errorf("%w: %q (automatic acquisition was declined by the caller) — run `image-tools models install %s`", ErrModelNotInstalled, model.ID, model.ID)
	}
	if e.deps.AutoAcquirable == nil || e.deps.AcquireModel == nil {
		return fmt.Errorf("%w: %q — run `image-tools models install %s`", ErrModelNotInstalled, model.ID, model.ID)
	}
	if err := e.deps.AutoAcquirable(ctx, model); err != nil {
		return fmt.Errorf("%w: %w", ErrModelNotInstalled, err)
	}
	return nil
}

func (e *Engine) revalidateDecision(ctx context.Context, req PlanRequest, model models.Model, state string) error {
	refuse := func(detail string) error {
		return fmt.Errorf("%w: %q (%s)%s — re-run `image-tools models install %s` and resolve the reported runtime issue", ErrModelNotRuntimeReady, model.ID, state, detail, model.ID)
	}
	if req.installedOnly() {
		return refuse(" (automatic revalidation was declined by the caller)")
	}
	if e.deps.Revalidatable == nil || e.deps.AcquireModel == nil {
		return refuse("")
	}
	if err := e.deps.Revalidatable(ctx, model, state); err != nil {
		return fmt.Errorf("%w: %q (%s): %w", ErrModelNotRuntimeReady, model.ID, state, err)
	}
	return nil
}

func (e *Engine) adapterEnabledFunc(ctx context.Context) (func(id string) bool, error) {
	if e.deps.AdapterEnabled == nil {
		return nil, nil
	}
	fn, err := e.deps.AdapterEnabled(ctx)
	if err != nil {
		return nil, fmt.Errorf("ai: load adapter enabled overlay: %w", err)
	}
	return fn, nil
}

// absAdapterDir is the absolute directory adapter id's weights live under.
func (e *Engine) absAdapterDir(adapterID string) string {
	if e.deps.AdaptersRoot == "" {
		return ""
	}
	return filepath.Join(e.deps.AdaptersRoot, "adapters", adapterID)
}

func (e *Engine) enabledOverlay(ctx context.Context) (map[string]bool, error) {
	if e.deps.Enabled == nil {
		return nil, nil
	}
	overlay, err := e.deps.Enabled(ctx)
	if err != nil {
		return nil, fmt.Errorf("ai: load enabled overlay: %w", err)
	}
	return overlay, nil
}
