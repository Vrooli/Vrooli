package models

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"image-tools/internal/capabilities"
	"image-tools/internal/evidence"
)

const bytesPerGB = 1 << 30

// Selection errors. Callers distinguish them to produce actionable messages
// (e.g. surface install/enable hints vs. a hardware shortfall).
var (
	// ErrUnknownOperation is returned when the requested op is not in the vocabulary.
	ErrUnknownOperation = errors.New("unknown operation")
	// ErrNoEnabledModel is returned when no enabled model serves the operation.
	ErrNoEnabledModel = errors.New("no enabled model for operation")
	// ErrNotRunnable is returned when enabled models exist but none can run on the host.
	ErrNotRunnable = errors.New("no enabled model can run on this host")
	// ErrOverrideInvalid is returned when an explicit override cannot be honored.
	ErrOverrideInvalid = errors.New("model override invalid")
)

// SelectRequest is the input to the hardware-fit selector.
type SelectRequest struct {
	// Operation is the image operation to run (must be in the vocabulary).
	Operation string
	// Host is the probed hardware snapshot (from internal/capabilities).
	Host capabilities.Host
	// OverrideID, when non-empty, forces a specific model (still validated for
	// op-support, enabled-state, and host-runnability).
	OverrideID string
	// QualityPolicy tunes candidate ordering: "fast" preserves cheap defaults,
	// "balanced" keeps historical best-fit ordering, and "quality" prefers
	// quality-tier local models, then BYOK cloud, before low-quality defaults.
	QualityPolicy string
	// AllowBYOK permits BYOK/cloud catalog candidates such as openrouter-image.
	AllowBYOK bool
	// PreferRemote ranks permitted gateway (OpenRouter) candidates first. It is set
	// when the caller names an OpenRouter role: a role selects a gateway model and
	// means nothing to a local model, so running locally would silently drop the
	// caller's intent. It has no effect unless AllowBYOK is also true.
	PreferRemote bool
	// CapacityManagedGPU defers transient free-memory admission to the host
	// broker. Total hardware capacity must still fit; this never grants GPU use.
	CapacityManagedGPU bool
	Canvas             Canvas
	Conditioned        bool
	// ForceCPU excludes models without a CPU path and resolves CPU execution even
	// when the host has a fitting GPU.
	ForceCPU bool
	// RightsEvaluator evaluates machine-readable source facts against current
	// operator-owned business context. Nil is fail-closed for serving paths.
	RightsEvaluator RightsEvaluator
	Context         context.Context
}

// Selection is the selector's verdict for one operation.
type Selection struct {
	// Model is the chosen registry entry.
	Model Model
	// GPUViable is true when the model will run on a detected GPU with known,
	// sufficient VRAM. Unknown VRAM is treated conservatively as NOT viable.
	GPUViable bool
	// Reason is a short, user-facing explanation of why this model was chosen.
	Reason string
	// Warnings carries non-fatal cautions (CPU time warning, conservative
	// unknown-VRAM fallback, default not host-optimal, …).
	Warnings []string
	Rights   RightsDecision
}

// HardwareFit assesses how a model fits a host.
type HardwareFit struct {
	// GPUViable: a GPU with known VRAM >= the model's minimum is present.
	GPUViable bool
	// Runnable: the model can run at all (GPU-viable or CPU-capable).
	Runnable bool
	// VRAMShortfallGB > 0 when GPUs exist with known VRAM but none meets the
	// minimum; 0 when GPU-viable, no GPU/unknown VRAM, or no GPU requirement.
	VRAMShortfallGB int
}

// Fit computes how model m fits host h. The conservative rule (per plan): a GPU
// whose free VRAM is unknown or below the model's minimum is never counted as
// viable — selection falls back to a CPU-capable tier rather than risk an OOM on
// an unmeasured or currently busy device.
func Fit(m Model, h capabilities.Host) HardwareFit {
	return FitCapacityManaged(m, h, false)
}

// FitCapacityManaged is Fit under the rule real jobs use. When the host capacity
// broker arbitrates GPU memory (capacityManaged), a model fits if the GPU's
// TOTAL VRAM covers it and transient free memory is the broker's admission
// decision at job start; otherwise only currently free VRAM counts. Read-only
// previews (`models select`, `ai --explain`, the model picker) must pass the
// same flag the submit path does, or they judge a different GPU than the job.
func FitCapacityManaged(m Model, h capabilities.Host, capacityManaged bool) HardwareFit {
	return fitGPU(m, h, capacityManaged, m.GPUMemory("", Canvas{}, false).Minimum)
}

// Fit checks the exact byte demand for this operation on the requested canvas.
func (req SelectRequest) Fit(m Model) HardwareFit {
	minimum := m.GPUMemory(req.Operation, req.Canvas, req.Conditioned).Minimum
	fit := fitGPU(m, req.Host, req.CapacityManagedGPU, minimum)
	if req.ForceCPU {
		fit.GPUViable = false
		fit.Runnable = fit.Runnable && m.Hardware.CPUCapable
		fit.VRAMShortfallGB = 0
	}
	return fit
}

func fitGPU(m Model, h capabilities.Host, capacityManaged bool, minimum int64) HardwareFit {
	// A host whose installed RAM is below the model's declared floor can never
	// run it (a staged 9B/12B diffusers model holds one ~18-24GB component in
	// host RAM), whatever its VRAM. Total RAM, not currently-available RAM:
	// transient pressure is the capacity broker's admission decision. An
	// unmeasured host (zero) is not penalised.
	if m.needsMoreRAM(h) {
		return HardwareFit{}
	}
	needBytes := uint64(minimum)
	bestVRAM, known := h.MaxFreeVRAMBytes()
	if capacityManaged {
		bestVRAM, known = h.MaxVRAMBytes()
	}
	gpuViable := needBytes > 0 && known && bestVRAM >= needBytes
	fit := HardwareFit{GPUViable: gpuViable}
	fit.Runnable = gpuViable || m.Hardware.CPUCapable
	if known && needBytes > bestVRAM {
		shortfall := int((needBytes - bestVRAM + bytesPerGB - 1) / bytesPerGB) // round up
		fit.VRAMShortfallGB = shortfall
	}
	return fit
}

func (m Model) needsMoreRAM(h capabilities.Host) bool {
	return h.TotalMemoryBytes > 0 && h.TotalMemoryBytes < uint64(m.Hardware.MinRAMGB)*bytesPerGB
}

// SupportsHost reports whether the model declares a build for the host's
// os/arch. An empty OSArch list means "no constraint declared" and is treated as
// supported (the deterministic/built-in tiers omit it).
func (m Model) SupportsHost(h capabilities.Host) bool {
	return len(m.Hardware.OSArch) == 0 || slices.Contains(m.Hardware.OSArch, h.OS+"/"+h.Arch)
}

// FitClass refines a HardwareFit into a single host-aware badge class for the
// model picker:
//
//	"gpu"               will run on a detected GPU (fast)
//	"cpu"               will run on the CPU (no GPU acceleration / conservative fallback)
//	"insufficient_vram" a GPU is present but free VRAM is short and there is no CPU path
//	"no_gpu"            the model needs a GPU and none was detected
//	"insufficient_ram" the installed RAM is below the declared minimum
//	"unsupported_os"    no build for this host's os/arch
//
// Unlike the bare runnable/gpu_viable booleans, this lets the UI render an
// affirmative, host-aware label ("Runs on your GPU") instead of a static
// requirement chip that reads as a warning even when the host can run the model.
func FitClass(m Model, h capabilities.Host, fit HardwareFit) string {
	if !m.SupportsHost(h) {
		return "unsupported_os"
	}
	if m.needsMoreRAM(h) {
		return "insufficient_ram"
	}
	if fit.GPUViable {
		return "gpu"
	}
	if m.Hardware.CPUCapable {
		return "cpu"
	}
	if h.HasGPU() {
		return "insufficient_vram"
	}
	return "no_gpu"
}

// EnabledFunc reports a model's runtime-enabled state (the SQLite overlay over
// the seed's .Enabled). A nil EnabledFunc falls back to Model.Enabled.
type EnabledFunc func(id string) bool

func (r *Registry) enabled(m Model, isEnabled EnabledFunc) bool {
	if isEnabled == nil {
		return m.Enabled
	}
	return isEnabled(m.ID)
}

// Select picks the best-fit enabled model for req.Operation on req.Host,
// honoring the per-op default and any explicit override. isEnabled overlays
// runtime enable/disable state; pass nil to use the seed defaults.
//
// Explicit decisions always win. On balanced local work, measured evidence
// orders candidates that already passed rights and hardware checks. The
// catalog breaks ties by fit, tier, seeded default, memory and id.
func (r *Registry) Select(req SelectRequest, isEnabled EnabledFunc) (Selection, error) {
	candidates, err := r.SelectCandidates(req, isEnabled)
	if err != nil {
		return Selection{}, err
	}
	return candidates[0], nil
}

// SelectCandidates returns host-runnable candidates in deterministic policy
// order. Declared OS/architecture support is an admission constraint, separate
// from the CPU/GPU fit calculation.
// Select returns the first candidate; resolver uses the full list to skip a
// higher-quality candidate whose provider is not currently available.
func (r *Registry) SelectCandidates(req SelectRequest, isEnabled EnabledFunc) ([]Selection, error) {
	if !r.IsOperation(req.Operation) {
		return nil, fmt.Errorf("%w: %q", ErrUnknownOperation, req.Operation)
	}

	if req.Context == nil {
		req.Context = context.Background()
	}
	if req.OverrideID != "" {
		return r.selectOverride(req, isEnabled)
	}

	choices, rejected := r.assessAutomatic(req, isEnabled)
	if len(choices) == 0 {
		return nil, rejected.explain(req)
	}

	r.rankCandidates(choices, req)
	out := make([]Selection, len(choices))
	for i, c := range choices {
		out[i] = c.selection(req, rejected.shortfall)
	}
	if rank, why := choices[0].history.Rank(); rank != 0 {
		out[0].Reason = why + ". " + out[0].Reason
	} else if note := outrankedDefaultNote(out, req.Operation); note != "" {
		out[0].Reason += "; " + note
	}
	return out, nil
}

func (r *Registry) assessAutomatic(req SelectRequest, isEnabled EnabledFunc) ([]candidate, rejections) {
	var rejected rejections
	var choices []candidate
	for _, m := range r.byOperation[req.Operation] {
		if m.CapabilityLabels.ExplicitUseOnly || (isRemoteBackend(m) && !req.AllowBYOK) || !r.enabled(m, isEnabled) {
			continue
		}
		c, err := req.assess(m)
		if rejected.check(c, err) {
			continue
		}
		choices = append(choices, c)
	}
	return choices, rejected
}

// Keep the decision that admitted the model. Ranking and explanation must
// use the same host measurement and rights as the returned selection.
type candidate struct {
	model         Model
	rights        RightsDecision
	hostSupported bool
	fit           HardwareFit
	history       evidence.Candidate
}

func (req SelectRequest) assess(m Model) (candidate, error) {
	rights, err := EvaluateCurrentModelRights(req.Context, req.RightsEvaluator, m, RightsUseLocalInference)
	c := candidate{model: m, rights: rights}
	if err != nil || rights.Status != "allowed" {
		return c, errors.New(cmp.Or(rights.Reason, rights.Status, "unknown model rights"))
	}
	c.hostSupported = m.SupportsHost(req.Host)
	if c.hostSupported {
		c.fit = req.Fit(m)
	}
	return c, nil
}

type rejections struct {
	rights    []string
	noBuild   bool
	noFit     bool
	shortfall int
}

func (why *rejections) check(c candidate, denied error) bool {
	switch {
	case denied != nil:
		why.rights = append(why.rights, fmt.Sprintf("%s: %s", c.model.ID, denied))
	case !c.hostSupported:
		why.noBuild = true
	case !c.fit.Runnable:
		why.noFit = true
		why.shortfall = max(why.shortfall, c.fit.VRAMShortfallGB)
	default:
		return false
	}
	return true
}

func (why rejections) explain(req SelectRequest) error {
	switch {
	case len(why.rights) > 0:
		return fmt.Errorf("no model has an allowed rights decision for %q: %s", req.Operation, strings.Join(why.rights, "; "))
	case !why.noFit && !why.noBuild:
		return fmt.Errorf("%w: %q", ErrNoEnabledModel, req.Operation)
	case req.ForceCPU:
		return fmt.Errorf("%w: no enabled CPU-capable model for %q", ErrNotRunnable, req.Operation)
	case !why.noFit:
		return fmt.Errorf("%w: %q has no enabled model declared for host %s/%s", ErrNotRunnable, req.Operation, req.Host.OS, req.Host.Arch)
	case why.shortfall > 0:
		return fmt.Errorf("%w: %q needs ~%d GB more VRAM, and no CPU-capable model is enabled", ErrNotRunnable, req.Operation, why.shortfall)
	default:
		return fmt.Errorf("%w: %q", ErrNotRunnable, req.Operation)
	}
}

// outrankedDefaultNote says why the top candidate is not the seeded default
// when a higher tier won, so the choice is never a silent override of default_for.
func outrankedDefaultNote(ranked []Selection, operation string) string {
	winner := ranked[0].Model
	if winner.IsDefaultFor(operation) {
		return ""
	}
	for _, item := range ranked[1:] {
		m := item.Model
		if m.IsDefaultFor(operation) && winner.Tier.rank() > m.Tier.rank() {
			return fmt.Sprintf("tier %s outranks the seeded default %q (tier %s) on this host", winner.Tier, m.ID, m.Tier)
		}
	}
	return ""
}

func (r *Registry) availableLocally(ctx context.Context, m Model) bool {
	return r.Installed == nil || !m.RequiresWeights() || r.Installed(ctx, m.ID)
}

// Local history takes precedence over the catalog on balanced requests.
// Leave remote slots untouched, including a caller's named gateway role.
func (r *Registry) rankCandidates(items []candidate, req SelectRequest) {
	sort.Slice(items, func(i, j int) bool { return req.prefer(items[i], items[j]) })
	if req.QualityPolicy != "" && req.QualityPolicy != "balanced" {
		return
	}
	history := r.Evidence.HistoryFor(req.Context, req.Operation)
	if len(history) == 0 && r.Installed == nil {
		return
	}
	var local []candidate
	for _, c := range items {
		m := c.model
		if isRemoteBackend(m) {
			continue
		}
		here := r.availableLocally(req.Context, m)
		c.history = evidence.Candidate{History: history[m.ID], Room: true, Here: here}
		local = append(local, c)
	}
	sort.SliceStable(local, func(i, j int) bool { return local[i].history.Better(local[j].history) })
	for i := range items {
		if !isRemoteBackend(items[i].model) {
			items[i], local = local[0], local[1:]
		}
	}
}

func (req SelectRequest) prefer(left, right candidate) bool {
	a, b := left.model, right.model
	// Automatic eligibility already excluded remote models without BYOK.
	if req.PreferRemote && isRemoteBackend(a) != isRemoteBackend(b) {
		return isRemoteBackend(a)
	}
	switch req.QualityPolicy {
	case "fast":
		if a.IsDefaultFor(req.Operation) != b.IsDefaultFor(req.Operation) {
			return a.IsDefaultFor(req.Operation)
		}
	case "quality":
		if x, y := qualityPolicyRank(a), qualityPolicyRank(b); x != y {
			return x > y
		}
	}
	if left.fit.GPUViable != right.fit.GPUViable {
		return left.fit.GPUViable
	}
	if x, y := a.Tier.rank(), b.Tier.rank(); x != y {
		return x > y
	}
	if a.IsDefaultFor(req.Operation) != b.IsDefaultFor(req.Operation) {
		return a.IsDefaultFor(req.Operation)
	}
	return cmp.Or(cmp.Compare(a.Hardware.MinVRAMGB, b.Hardware.MinVRAMGB), cmp.Compare(a.ID, b.ID)) < 0
}

func qualityPolicyRank(m Model) int {
	if m.Tier == TierQuality {
		return 3
	}
	if m.Backend == BackendOpenRouter {
		return 2
	}
	if m.Tier == TierDefault || m.Tier == TierDefaultVariant {
		return 1
	}
	return 0
}

func (r *Registry) selectOverride(req SelectRequest, isEnabled EnabledFunc) ([]Selection, error) {
	m, ok := r.ByID(req.OverrideID)
	if !ok {
		return nil, fmt.Errorf("%w: model %q not found", ErrOverrideInvalid, req.OverrideID)
	}
	if !m.ServesOperation(req.Operation) {
		return nil, fmt.Errorf("%w: model %q does not serve operation %q", ErrOverrideInvalid, req.OverrideID, req.Operation)
	}
	if !r.enabled(m, isEnabled) {
		return nil, fmt.Errorf("%w: model %q is disabled", ErrOverrideInvalid, req.OverrideID)
	}

	c, err := req.assess(m)
	if err != nil {
		return nil, fmt.Errorf("model %q rights are not allowed: %s", m.ID, err)
	}
	if !c.hostSupported {
		return nil, fmt.Errorf("%w: model %q has no declared build for host %s/%s", ErrOverrideInvalid, req.OverrideID, req.Host.OS, req.Host.Arch)
	}
	if !c.fit.Runnable {
		return nil, c.overrideError(req)
	}
	sel := c.selection(req, 0)
	sel.Reason = fmt.Sprintf("model %q selected by explicit override", m.ID)
	return []Selection{sel}, nil
}

func (c candidate) overrideError(req SelectRequest) error {
	m, fit := c.model, c.fit
	if m.needsMoreRAM(req.Host) {
		return fmt.Errorf("%w: model %q requires %d GB of RAM", ErrOverrideInvalid, req.OverrideID, m.Hardware.MinRAMGB)
	}
	if !req.ForceCPU && m.Hardware.GPURequired && m.Hardware.MinVRAMGB == 0 {
		return fmt.Errorf("%w: model %q requires a declared minimum VRAM for GPU admission", ErrOverrideInvalid, req.OverrideID)
	}
	if fit.VRAMShortfallGB > 0 {
		return fmt.Errorf("%w: model %q needs ~%d GB more VRAM and is not CPU-capable", ErrOverrideInvalid, req.OverrideID, fit.VRAMShortfallGB)
	}
	return fmt.Errorf("%w: model %q cannot run on this host", ErrOverrideInvalid, req.OverrideID)
}

func (c candidate) selection(req SelectRequest, rejectedShortfall int) Selection {
	m, fit := c.model, c.fit
	sel := Selection{Model: m, GPUViable: fit.GPUViable, Rights: c.rights}

	switch {
	case isRemoteBackend(m):
		// A remote backend runs on the provider, not on this host's CPU: the
		// local hardware-fit warning and ETA do not apply.
		sel.Reason = fmt.Sprintf("model %q runs remotely via %s", m.ID, m.Backend)
	case m.GatewayServed():
		// The AI Gateway places the model on this machine's hardware and owns the
		// capacity decision: a CPU/GPU fit warning from this host's probe would
		// describe a placement this scenario does not make.
		sel.Reason = fmt.Sprintf("model %q is served by the AI Gateway on this machine (role %s)", m.ID, m.Runtime.GatewayRole)
	case fit.GPUViable:
		minimum := m.GPUMemory(req.Operation, req.Canvas, req.Conditioned).Minimum
		sel.Reason = fmt.Sprintf("model %q runs on GPU (needs >=%.2f GiB VRAM)", m.ID, float64(minimum)/bytesPerGB)
		if req.CapacityManagedGPU {
			// Standing information, not a caution: the clients say it in their own words
			// from the model's hardware facts (a CPU path or none).
			sel.Reason = fmt.Sprintf("model %q fits GPU hardware; capacity admission is pending", m.ID)
		}
	default: // Only runnable models reach selection.
		sel.Reason = fmt.Sprintf("model %q runs on CPU", m.ID)
		warn := fmt.Sprintf("running %q on CPU — expect slower results", m.ID)
		if m.Hardware.SpeedNote != "" {
			warn += ": " + m.Hardware.SpeedNote
		}
		sel.Warnings = append(sel.Warnings, warn)
		if req.Host.HasGPU() {
			if _, known := req.Host.MaxFreeVRAMBytes(); !known {
				sel.Warnings = append(sel.Warnings, "GPU detected but VRAM is unknown; falling back to CPU conservatively")
			}
		}

		if shortfall := max(fit.VRAMShortfallGB, rejectedShortfall); shortfall > 0 {
			sel.Warnings = append(sel.Warnings, fmt.Sprintf("GPU detected but free VRAM is ~%d GB short; falling back to CPU to avoid OOM", shortfall))
		}
	}

	if m.IO.Notes != "" {
		// surfaced as informational context, not a caution
		sel.Reason += "; " + m.IO.Notes
	}
	return sel
}

// isRemoteBackend reports whether a model runs on an external provider rather
// than on this host, so local hardware-fit warnings and CPU ETAs do not apply.
func isRemoteBackend(m Model) bool { return m.Backend == BackendOpenRouter }
