package models

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"image-tools/internal/capabilities"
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
	return fitGPU(m, h, false)
}

// FitCapacityManaged is Fit under the rule real jobs use. When the host capacity
// broker arbitrates GPU memory (capacityManaged), a model fits if the GPU's
// TOTAL VRAM covers it and transient free memory is the broker's admission
// decision at job start; otherwise only currently free VRAM counts. Read-only
// previews (`models select`, `ai --explain`, the model picker) must pass the
// same flag the submit path does, or they judge a different GPU than the job.
func FitCapacityManaged(m Model, h capabilities.Host, capacityManaged bool) HardwareFit {
	return fitGPU(m, h, capacityManaged)
}

func (req SelectRequest) fit(m Model) HardwareFit {
	fit := fitGPU(m, req.Host, req.CapacityManagedGPU)
	if req.ForceCPU {
		fit.GPUViable = false
		fit.Runnable = m.Hardware.CPUCapable
		fit.VRAMShortfallGB = 0
	}
	return fit
}

func fitGPU(m Model, h capabilities.Host, capacityManaged bool) HardwareFit {
	// A host whose installed RAM is below the model's declared floor can never
	// run it (a staged 9B/12B diffusers model holds one ~18-24GB component in
	// host RAM), whatever its VRAM. Total RAM, not currently-available RAM:
	// transient pressure is the capacity broker's admission decision. An
	// unmeasured host (zero) is not penalised.
	if ramNeed := uint64(m.Hardware.MinRAMGB) * bytesPerGB; ramNeed > 0 && h.TotalMemoryBytes > 0 && h.TotalMemoryBytes < ramNeed {
		return HardwareFit{}
	}
	needBytes := uint64(m.Hardware.MinVRAMGB) * bytesPerGB
	bestVRAM, known := h.MaxFreeVRAMBytes()
	if capacityManaged {
		bestVRAM, known = h.MaxVRAMBytes()
	}
	gpuViable := needBytes > 0 && known && bestVRAM >= needBytes
	fit := HardwareFit{GPUViable: gpuViable}
	fit.Runnable = gpuViable || m.Hardware.CPUCapable
	if !gpuViable && known && needBytes > bestVRAM {
		shortfall := int((needBytes - bestVRAM + bytesPerGB - 1) / bytesPerGB) // round up
		fit.VRAMShortfallGB = shortfall
	}
	return fit
}

// SupportsHost reports whether the model declares a build for the host's
// os/arch. An empty OSArch list means "no constraint declared" and is treated as
// supported (the deterministic/built-in tiers omit it).
func (m Model) SupportsHost(h capabilities.Host) bool {
	if len(m.Hardware.OSArch) == 0 {
		return true
	}
	want := h.OS + "/" + h.Arch
	for _, oa := range m.Hardware.OSArch {
		if oa == want {
			return true
		}
	}
	return false
}

// FitClass refines a HardwareFit into a single host-aware badge class for the
// model picker:
//
//	"gpu"               will run on a detected GPU (fast)
//	"cpu"               will run on the CPU (no GPU acceleration / conservative fallback)
//	"insufficient_vram" a GPU is present but free VRAM is short and there is no CPU path
//	"no_gpu"            the model needs a GPU and none was detected
//	"unsupported_os"    no build for this host's os/arch
//
// Unlike the bare runnable/gpu_viable booleans, this lets the UI render an
// affirmative, host-aware label ("Runs on your GPU") instead of a static
// requirement chip that reads as a warning even when the host can run the model.
func FitClass(m Model, h capabilities.Host, fit HardwareFit) string {
	if !m.SupportsHost(h) {
		return "unsupported_os"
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
// Ranking among runnable, enabled candidates (highest wins):
//  1. GPU-viable on this host (faster, higher fidelity)
//  2. tier rank (quality > default-variant > default > nice-to-have)
//  3. is the seeded default for this op (stability tie-break)
//  4. lower min-VRAM (more headroom), then id ascending (determinism)
//
// In the shipped seed only CPU-capable defaults are enabled, so this reduces to
// "the default" until an operator opts a quality tier in; on a fitting GPU host
// an enabled quality tier then wins, which is the intended best-fit behavior.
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

	if req.OverrideID != "" {
		sel, err := r.selectOverride(req, isEnabled)
		if err != nil {
			return nil, err
		}
		return []Selection{sel}, nil
	}

	candidates := r.ForOperation(req.Operation)
	var enabledCount int
	var supportedHostCount int
	var unsupportedOSArch bool
	var runnable []Model
	var rightsRejected []string
	rightsByModel := make(map[string]RightsDecision, len(candidates))
	worstShortfall := 0
	for _, m := range candidates {
		if m.Backend == BackendOpenRouter && !req.AllowBYOK {
			continue
		}
		if !r.enabled(m, isEnabled) {
			continue
		}
		if m.CapabilityLabels.ExplicitUseOnly {
			// Named use only: a request that did not name this entry (override or
			// pinned default) never lands on it, however well it ranks.
			continue
		}
		enabledCount++
		if req.Context == nil {
			req.Context = context.Background()
		}
		rights, err := EvaluateCurrentModelRights(req.Context, req.RightsEvaluator, m, RightsUseLocalInference)
		if err != nil || rights.Status != "allowed" {
			reason := rights.Reason
			if err != nil && reason == "" {
				reason = err.Error()
			}
			rightsRejected = append(rightsRejected, fmt.Sprintf("%s: %s", m.ID, reason))
			continue
		}
		rightsByModel[m.ID] = rights
		if !m.SupportsHost(req.Host) {
			unsupportedOSArch = true
			continue
		}
		supportedHostCount++
		fit := req.fit(m)
		if fit.Runnable {
			runnable = append(runnable, m)
		} else if fit.VRAMShortfallGB > worstShortfall {
			worstShortfall = fit.VRAMShortfallGB
		}
	}
	if enabledCount == 0 {
		return nil, fmt.Errorf("%w: %q", ErrNoEnabledModel, req.Operation)
	}
	if len(runnable) == 0 && len(rightsRejected) > 0 {
		return nil, fmt.Errorf("no model has an allowed rights decision for %q: %s", req.Operation, strings.Join(rightsRejected, "; "))
	}
	if len(runnable) == 0 {
		if req.ForceCPU {
			return nil, fmt.Errorf("%w: no enabled CPU-capable model for %q", ErrNotRunnable, req.Operation)
		}
		if supportedHostCount == 0 && unsupportedOSArch {
			return nil, fmt.Errorf("%w: %q has no enabled model declared for host %s/%s", ErrNotRunnable, req.Operation, req.Host.OS, req.Host.Arch)
		}
		if worstShortfall > 0 {
			return nil, fmt.Errorf("%w: %q needs ~%d GB more VRAM, and no CPU-capable model is enabled", ErrNotRunnable, req.Operation, worstShortfall)
		}
		return nil, fmt.Errorf("%w: %q", ErrNotRunnable, req.Operation)
	}

	ranked := r.rankCandidates(runnable, req)
	out := make([]Selection, 0, len(ranked))
	for i, m := range ranked {
		sel := r.buildSelection(m, req)
		sel.Rights = rightsByModel[m.ID]
		if i == 0 {
			if note := outrankedDefaultNote(ranked, req.Operation); note != "" {
				sel.Reason += "; " + note
			}
		}
		// A remote model uses no local GPU, so a local VRAM shortfall is not a
		// caution about it.
		if !sel.GPUViable && m.Backend != BackendOpenRouter {
			shortfall := req.fit(m).VRAMShortfallGB
			if worstShortfall > shortfall {
				shortfall = worstShortfall
			}
			appendFreeVRAMShortfallWarning(&sel, shortfall)
		}
		out = append(out, sel)
	}
	return out, nil
}

// outrankedDefaultNote says why the top candidate is not the seeded default
// when a higher tier won, so the choice is never a silent override of default_for.
func outrankedDefaultNote(ranked []Model, operation string) string {
	winner := ranked[0]
	if winner.IsDefaultFor(operation) {
		return ""
	}
	for _, m := range ranked[1:] {
		if m.IsDefaultFor(operation) && winner.Tier.rank() > m.Tier.rank() {
			return fmt.Sprintf("tier %s outranks the seeded default %q (tier %s) on this host", winner.Tier, m.ID, m.Tier)
		}
	}
	return ""
}

// rankCandidates returns all candidates in descending preference order.
func (r *Registry) rankCandidates(runnable []Model, req SelectRequest) []Model {
	type scored struct {
		m         Model
		gpuViable bool
	}
	items := make([]scored, len(runnable))
	for i, m := range runnable {
		items[i] = scored{m: m, gpuViable: req.fit(m).GPUViable}
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if req.PreferRemote && req.AllowBYOK {
			if ra, rb := a.m.Backend == BackendOpenRouter, b.m.Backend == BackendOpenRouter; ra != rb {
				return ra // a named gateway role runs on the gateway
			}
		}
		if req.QualityPolicy == "fast" {
			if da, db := a.m.IsDefaultFor(req.Operation), b.m.IsDefaultFor(req.Operation); da != db {
				return da
			}
		}
		if req.QualityPolicy == "quality" {
			if qa, qb := qualityPolicyRank(a.m), qualityPolicyRank(b.m); qa != qb {
				return qa > qb
			}
		}
		if a.gpuViable != b.gpuViable {
			return a.gpuViable // GPU-viable first
		}
		if ra, rb := a.m.Tier.rank(), b.m.Tier.rank(); ra != rb {
			return ra > rb // higher tier first
		}
		if da, db := a.m.IsDefaultFor(req.Operation), b.m.IsDefaultFor(req.Operation); da != db {
			return da // the seeded default wins the tie
		}
		if a.m.Hardware.MinVRAMGB != b.m.Hardware.MinVRAMGB {
			return a.m.Hardware.MinVRAMGB < b.m.Hardware.MinVRAMGB // more headroom
		}
		return a.m.ID < b.m.ID // deterministic final tie-break
	})
	out := make([]Model, len(items))
	for i, item := range items {
		out[i] = item.m
	}
	return out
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

func (r *Registry) selectOverride(req SelectRequest, isEnabled EnabledFunc) (Selection, error) {
	m, ok := r.ByID(req.OverrideID)
	if !ok {
		return Selection{}, fmt.Errorf("%w: model %q not found", ErrOverrideInvalid, req.OverrideID)
	}
	if !m.ServesOperation(req.Operation) {
		return Selection{}, fmt.Errorf("%w: model %q does not serve operation %q", ErrOverrideInvalid, req.OverrideID, req.Operation)
	}
	if !r.enabled(m, isEnabled) {
		return Selection{}, fmt.Errorf("%w: model %q is disabled", ErrOverrideInvalid, req.OverrideID)
	}
	if req.Context == nil {
		req.Context = context.Background()
	}
	rights, rightsErr := EvaluateCurrentModelRights(req.Context, req.RightsEvaluator, m, RightsUseLocalInference)
	if rightsErr != nil || rights.Status != "allowed" {
		return Selection{}, fmt.Errorf("model %q rights are not allowed: %s", m.ID, rights.Reason)
	}
	if !m.SupportsHost(req.Host) {
		return Selection{}, fmt.Errorf("%w: model %q has no declared build for host %s/%s", ErrOverrideInvalid, req.OverrideID, req.Host.OS, req.Host.Arch)
	}
	fit := req.fit(m)
	if !fit.Runnable {
		if !req.ForceCPU && m.Hardware.GPURequired && m.Hardware.MinVRAMGB == 0 {
			return Selection{}, fmt.Errorf("%w: model %q requires a declared minimum VRAM for GPU admission", ErrOverrideInvalid, req.OverrideID)
		}
		if fit.VRAMShortfallGB > 0 {
			return Selection{}, fmt.Errorf("%w: model %q needs ~%d GB more VRAM and is not CPU-capable", ErrOverrideInvalid, req.OverrideID, fit.VRAMShortfallGB)
		}
		return Selection{}, fmt.Errorf("%w: model %q cannot run on this host", ErrOverrideInvalid, req.OverrideID)
	}
	sel := r.buildSelection(m, req)
	sel.Rights = rights
	if !sel.GPUViable && !isRemoteBackend(m) && !m.GatewayServed() {
		appendFreeVRAMShortfallWarning(&sel, fit.VRAMShortfallGB)
	}
	sel.Reason = fmt.Sprintf("model %q selected by explicit override", m.ID)
	return sel, nil
}

func (r *Registry) buildSelection(m Model, req SelectRequest) Selection {
	fit := req.fit(m)
	sel := Selection{Model: m, GPUViable: fit.GPUViable}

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
		sel.Reason = fmt.Sprintf("model %q runs on GPU (needs >=%d GB VRAM)", m.ID, m.Hardware.MinVRAMGB)
		if req.CapacityManagedGPU {
			// Standing information, not a caution: the clients say it in their own words
			// from the model's hardware facts (a CPU path or none).
			sel.Reason = fmt.Sprintf("model %q fits GPU hardware; capacity admission is pending", m.ID)
		}
	case m.Hardware.CPUCapable:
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
	}

	if m.IO.Notes != "" {
		// surfaced as informational context, not a caution
		sel.Reason += "; " + m.IO.Notes
	}
	return sel
}

func appendFreeVRAMShortfallWarning(sel *Selection, shortfallGB int) {
	if shortfallGB > 0 {
		sel.Warnings = append(sel.Warnings, fmt.Sprintf("GPU detected but free VRAM is ~%d GB short; falling back to CPU to avoid OOM", shortfallGB))
	}
}

// isRemoteBackend reports whether a model runs on an external provider rather
// than on this host, so local hardware-fit warnings and CPU ETAs do not apply.
func isRemoteBackend(m Model) bool { return m.Backend == BackendOpenRouter }
