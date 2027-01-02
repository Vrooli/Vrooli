package models

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	internaladapters "image-tools/internal/adapters"
	internalai "image-tools/internal/ai"
	internalbackends "image-tools/internal/backends"
	internalcaps "image-tools/internal/capabilities"
	internalcapability "image-tools/internal/capability"
	internalmodels "image-tools/internal/models"
	internalresolver "image-tools/internal/resolver"
	"image-tools/internal/verdicts"

	"connectrpc.com/connect"

	cliv1 "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1"
	modelsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/models"
)

const bytesPerGB = 1 << 30

// GetHostSummary returns this machine's AI-relevant hardware snapshot so the
// model-catalog UI can render hardware-fit affirmatively ("Runs on your GPU")
// rather than as a static requirement chip.
func (h *connectHandler) GetHostSummary(ctx context.Context, _ *connect.Request[modelsv1.GetHostSummaryRequest]) (*connect.Response[modelsv1.GetHostSummaryResponse], error) {
	host, err := h.deps.Probe.Inventory(ctx)
	if err != nil {
		h.deps.Logger.Printf("models.GetHostSummary probe: %v", err)
		return nil, connect.NewError(connect.CodeInternal, errors.New("probe host hardware"))
	}
	return connect.NewResponse(&modelsv1.GetHostSummaryResponse{Host: hostSummaryToProto(host)}), nil
}

// ListOperationModels returns every model serving an operation, each annotated
// for THIS host (hardware fit + backend readiness + a single ready_state). It is
// the data source for the in-product model picker: where SelectModel answers
// "which one would run", this answers "here is the full menu and exactly what
// each one needs to become usable". It is read-only and never executes anything.
func (h *connectHandler) ListOperationModels(ctx context.Context, req *connect.Request[modelsv1.ListOperationModelsRequest]) (*connect.Response[modelsv1.ListOperationModelsResponse], error) {
	op := strings.TrimSpace(req.Msg.GetOperation())
	if op == "" || !h.deps.Registry.IsOperation(op) {
		return nil, connect.NewError(connect.CodeInvalidArgument, internalmodels.ErrUnknownOperation)
	}

	preview, err := h.previewer().Load(ctx)
	if err != nil {
		h.deps.Logger.Printf("models.ListOperationModels: %v", err)
		return nil, connect.NewError(connect.CodeInternal, errors.New("load model state"))
	}
	st, err := h.loadViewState(ctx)
	if err != nil {
		h.deps.Logger.Printf("models.ListOperationModels state: %v", err)
		return nil, connect.NewError(connect.CodeInternal, errors.New("load model state"))
	}
	host, registry, customIDs := preview.Host, preview.Registry, preview.CustomIDs

	useSmoke := h.deps.Installer != nil && h.deps.Installer.Smoke != nil
	providerStatus := h.deps.Backends.OperationReadiness(ctx, op, useSmoke)

	// Candidate models: the FULL menu for the op — every model whose effective op
	// set contains it, native OR architecture-derived (proven or not), so a base
	// checkpoint shows "inpaint ⚠ via workflow" instead of disappearing. Each
	// carries its EffectiveOp (support/technique/caveat/Ready) for annotation.
	candidates := registry.OpCandidates(op)

	// The model that would actually be selected on this host (for the "selected"
	// flag + reason): the same preview `models select` and `ai list` use, so the
	// operator's pin and every other selection input apply here too. A selection
	// error (nothing runnable) leaves it empty.
	selectedID, selectedReason := "", ""
	if sel, serr := preview.Select(ctx, internalmodels.PreviewRequest{Operation: op, ForceCPU: req.Msg.GetForceCpu()}); serr == nil {
		selectedID, selectedReason = sel.Model.ID, sel.Reason
	}

	// Installer hints are optional. Share one deadline across missing tools so a
	// slow host inspection cannot starve the picker or the lifecycle checks.
	hints, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	toolCache := map[string]*toolTier{}
	out := &modelsv1.ListOperationModelsResponse{
		Operation:      op,
		Host:           hostSummaryToProto(host),
		SelectedId:     selectedID,
		SelectedReason: selectedReason,
		Candidates:     make([]*modelsv1.CandidateModel, 0, len(candidates)),
	}
	// The picker previews the native canvas without adapters.
	selection := internalmodels.SelectRequest{Operation: op, Host: host, CapacityManagedGPU: h.deps.CapacityManagedGPU}
	for _, cand := range candidates {
		m := cand.Model
		fit := selection.Fit(m)
		// Fit's CPU/GPU calculation is separate from the registry's declared
		// OS/architecture support. ModelFit.runnable is host-level, so don't let a
		// CPU-capable entry advertise runnable when its declared build excludes
		// this host.
		if !m.SupportsHost(host) {
			fit.Runnable = false
		}
		fitClass := internalmodels.FitClass(m, host, fit)
		view := h.viewFor(m, customIDs[m.ID], st)
		enabled := view.enabled
		installed := !m.RequiresWeights() || view.install != nil && view.install.Installed
		lifecycle := internalmodels.ModelLifecycle{State: internalmodels.ModelReady, Reason: "ready"}
		if h.deps.Installer != nil {
			record, found := st.installs[m.ID]
			var err error
			lifecycle, err = h.deps.Installer.LifecycleFromInstallList(ctx, m, record, found)
			if err != nil {
				return nil, connect.NewError(connect.CodeInternal, err)
			}
		}
		status, registered := providerStatus[m.Backend]
		if useSmoke && registered && internalmodels.NeedsLoadSmokeContract(m) {
			// Keep the verdict local to this model. A passing load check for
			// a sibling model cannot establish readiness for these weights.
			status.Available = installed && lifecycle.Ready()
			status.Detail = lifecycle.Reason
		}
		backend := h.backendReadiness(hints, m, status, toolCache)
		eo := cand.Effective
		// A derived op whose technique is not yet proven is honestly un-offerable
		// (derived_pipeline_unproven) regardless of weights/backend/hardware — it is
		// shown so the user understands the capability exists, never run.
		ready := readyState(installed, enabled, fitClass, backend, lifecycle)
		if useSmoke && registered && installed && enabled && fit.Runnable && internalmodels.NeedsLoadSmokeContract(m) && lifecycle.Reason != "needs_backend" {
			ready = lifecycle.Reason
		}
		if enabled && !installed && m.Source.Manual && ready != "unsupported" && ready != "insufficient" {
			ready = "manual_install"
		}
		if eo.Support == "derived" && !eo.Ready {
			ready = "derived_pipeline_unproven"
		}
		if internalmodels.RequireLocalUsePermitted(ctx, h.deps.RightsEvaluator, m) != nil {
			ready = "commercial_rights_review_required"
		}
		out.Candidates = append(out.Candidates, &modelsv1.CandidateModel{
			Model:      previewToProto(m, view, op),
			Fit:        fitToProto(fit, fitClass),
			Backend:    backend,
			ReadyState: ready,
			Selected:   m.ID == selectedID,
			Support:    eo.Support,
			Technique:  eo.Technique,
			Caveat:     eo.Caveat,
			Verdict:    verdicts.ToProto(st.verdictFor(m, op)),
		})
	}
	sortCandidates(out.Candidates)
	return connect.NewResponse(out), nil
}

// ExplainResolution returns the explicit Resolution for an operation on this
// host — which model would run, native-vs-derived support + technique + caveat,
// the backend tier, and the operation's safety consent weight — without
// executing anything. It is the read-only `--explain` / dry-run surface over the
// same resolver the AI submit edge uses.
func (h *connectHandler) ExplainResolution(ctx context.Context, req *connect.Request[modelsv1.ExplainResolutionRequest]) (*connect.Response[modelsv1.ExplainResolutionResponse], error) {
	op := strings.TrimSpace(req.Msg.GetOperation())
	if op == "" || !h.deps.Registry.IsOperation(op) {
		return nil, connect.NewError(connect.CodeInvalidArgument, internalmodels.ErrUnknownOperation)
	}
	// A preset is admitted as the operation it runs; explain must describe that
	// same request, or it would look for a provider for an operation no backend
	// serves (pose_generate → text_to_image + its standing adapters).
	presetModel := ""
	var presetAdapters []internalcapability.PresetAdapter
	if runs, model, adapters, ok := internalcapability.PresetTarget(op); ok {
		op, presetModel, presetAdapters = runs, model, adapters
	}
	host, err := h.deps.Probe.Inventory(ctx)
	if err != nil {
		h.deps.Logger.Printf("models.ExplainResolution probe: %v", err)
		return nil, connect.NewError(connect.CodeInternal, errors.New("probe host hardware"))
	}
	overlay, err := h.overlay(ctx)
	if err != nil {
		h.deps.Logger.Printf("models.ExplainResolution overlay: %v", err)
		return nil, connect.NewError(connect.CodeInternal, errors.New("load model state"))
	}
	override := req.Msg.GetModelId()
	if override == "" {
		override = presetModel
	}
	if override == "" && h.deps.OpDefaults != nil {
		if pinned, derr := h.deps.OpDefaults.Get(ctx, op); derr == nil {
			override = pinned
		}
	}
	adapterReqs := explainAdapterRequests(req.Msg.GetAdapters())
	for _, a := range presetAdapters {
		// Explain runs nothing, but the resolver still validates that a ControlNet or
		// IP-Adapter has an input. Name the preset's port rather than a blob key.
		adapterReqs = append(adapterReqs, internaladapters.AdapterRequest{ID: a.ID, Scale: a.Scale, ConditioningImageKey: "explain:" + a.Input})
	}
	var adapterEnabled func(id string) bool
	if len(adapterReqs) > 0 && h.deps.AdapterEnabled != nil {
		fn, aerr := h.deps.AdapterEnabled(ctx)
		if aerr != nil {
			h.deps.Logger.Printf("models.ExplainResolution adapter overlay: %v", aerr)
			return nil, connect.NewError(connect.CodeInternal, errors.New("load adapter state"))
		}
		adapterEnabled = fn
	}
	res, err := internalresolver.New(h.deps.Registry, h.deps.Backends, h.deps.RightsEvaluator).Resolve(ctx, internalresolver.Request{
		Operation:        op,
		ModelOverride:    override,
		Host:             host,
		AllowBYOK:        req.Msg.GetAllowByok(),
		FallbackPolicy:   strings.ToLower(strings.TrimSpace(req.Msg.GetFallbackPolicy())),
		QualityPolicy:    strings.TrimSpace(req.Msg.GetQualityPolicy()),
		PreferRemote:     strings.TrimSpace(req.Msg.GetOpenrouterRole()) != "",
		ForceCPU:         req.Msg.GetForceCpu(),
		IsEnabled:        h.deps.Registry.EnabledWithOverlay(overlay),
		Adapters:         adapterReqs,
		AdapterByID:      h.deps.AdapterByID,
		AdapterEnabled:   adapterEnabled,
		AdapterInstalled: h.deps.AdapterInstalled,
		// The rule real jobs use: total VRAM when the capacity broker owns GPU
		// admission (see Deps.CapacityManagedGPU).
		CapacityManagedGPU: h.deps.CapacityManagedGPU,
	})
	if err != nil {
		return nil, selectError(err)
	}
	st, err := h.loadViewState(ctx)
	if err != nil {
		h.deps.Logger.Printf("models.ExplainResolution state: %v", err)
		return nil, connect.NewError(connect.CodeInternal, errors.New("load model state"))
	}
	resolution := resolutionToProto(res)
	resolution.Verdict = verdicts.ToProto(st.verdictFor(res.Model, op))
	if h.deps.Consent != nil {
		resolution.ConsentRequired, resolution.ConsentBasis, resolution.ConsentReason = h.deps.Consent(op, res.Weight, res.Tier)
	}
	return connect.NewResponse(&modelsv1.ExplainResolutionResponse{Resolution: resolution}), nil
}

// explainAdapterRequests converts the explain request's AdapterRef list to the
// resolver's conditioning request shape.
func explainAdapterRequests(refs []*modelsv1.AdapterRef) []internaladapters.AdapterRequest {
	if len(refs) == 0 {
		return nil
	}
	out := make([]internaladapters.AdapterRequest, 0, len(refs))
	for _, r := range refs {
		out = append(out, internaladapters.AdapterRequest{
			ID:                   r.GetAdapterId(),
			Scale:                r.GetScale(),
			ConditioningImageKey: r.GetConditioningImageKey(),
			PreprocessorOverride: internaladapters.Preprocessor(r.GetPreprocessorOverride()),
			LicenseTermsAccepted: r.GetLicenseTermsAccepted(),
		})
	}
	return out
}

func resolutionToProto(r internalresolver.Resolution) *modelsv1.Resolution {
	return &modelsv1.Resolution{
		Operation:     r.Operation,
		ModelId:       r.Model.ID,
		ModelName:     r.Model.Name,
		Support:       r.Support,
		Technique:     r.Technique,
		PipelineClass: r.PipelineClass,
		Caveat:        r.Caveat,
		Weight:        r.Weight,
		Tier:          r.Tier,
		GpuViable:     r.GPUViable,
		Warnings:      r.Warnings,
		Adapters:      resolvedAdaptersToProto(r.Adapters),
	}
}

func resolvedAdaptersToProto(in []internaladapters.ResolvedAdapter) []*modelsv1.ResolvedAdapter {
	if len(in) == 0 {
		return nil
	}
	out := make([]*modelsv1.ResolvedAdapter, 0, len(in))
	for _, a := range in {
		out = append(out, &modelsv1.ResolvedAdapter{
			Id:                   a.ID,
			Name:                 a.Name,
			Kind:                 string(a.Kind),
			Architecture:         string(a.Architecture),
			Scale:                a.Scale,
			Weight:               string(a.Weight),
			Preprocessor:         string(a.Preprocessor),
			ConditioningImageKey: a.ConditioningImageKey,
			LicenseTermsAccepted: a.LicenseTermsAccepted,
			LicenseTermsVersion:  a.LicenseTermsVersion,
		})
	}
	return out
}

// toolTier is the cached install-posture classification for one host tool.
type toolTier struct {
	tier        string
	remediation string
	manualHint  string
}

// backendReadiness resolves the provisioning posture of the host program model m
// needs to execute, separate from whether its weights are downloaded.
func (h *connectHandler) backendReadiness(ctx context.Context, m internalmodels.Model, status internalbackends.Availability, cache map[string]*toolTier) *modelsv1.BackendReadiness {
	br := &modelsv1.BackendReadiness{Backend: m.Backend}
	br.Ready = status.Available
	br.Detail = status.Detail
	tool, hasTool := internalai.HostToolForProvider(m.Backend)
	if !hasTool {
		// In-process (builtin/computed/library-go) or cloud provider: nothing to
		// fetch. Ready ⇒ builtin; otherwise there is no install path here.
		if br.Ready || !m.RequiresWeights() {
			br.Ready = true
			br.InstallTier = "builtin"
		} else {
			br.InstallTier = "unsupported"
		}
		return br
	}
	br.HostTool = tool
	if br.Ready {
		// The live provider already proved it can run. Its provisioning tool
		// (for example uv) may not even be installed on this host.
		br.InstallTier = "not_applicable"
		return br
	}
	tt := h.toolTierFor(ctx, tool, cache)
	br.InstallTier = tt.tier
	br.Remediation = tt.remediation
	br.ManualHint = tt.manualHint
	return br
}

// toolTierFor classifies (and caches) how a host tool can be provisioned, via a
// dry-run inspect through the platform host-tool installer.
func (h *connectHandler) toolTierFor(ctx context.Context, tool string, cache map[string]*toolTier) *toolTier {
	if t, ok := cache[tool]; ok {
		return t
	}
	t := &toolTier{tier: "manual"} // safe default if we cannot probe
	if h.deps.Ensurer != nil && ctx.Err() == nil {
		if st, err := h.deps.Ensurer.Inspect(ctx, tool); err == nil {
			t = classifyTier(tool, st)
		} else {
			h.deps.Logger.Printf("models.ListOperationModels inspect %q: %v", tool, err)
		}
	}
	cache[tool] = t
	return t
}

// classifyTier maps a host-install inspect verdict to a picker install tier.
func classifyTier(tool string, st *cliv1.CliHostInstallStatus) *toolTier {
	notes := strings.TrimSpace(strings.Join(st.GetNotes(), "\n"))
	switch st.GetExecutionState() {
	case "would_install", "already_present":
		return &toolTier{tier: "auto", remediation: "vrooli host install " + tool}
	case "manual_action_required":
		return &toolTier{tier: "manual", manualHint: notes}
	case "not_applicable":
		return &toolTier{tier: "not_applicable", manualHint: notes}
	case "unsupported":
		return &toolTier{tier: "unsupported", manualHint: notes}
	default:
		if st.GetSupportClass() == "manual_only" {
			return &toolTier{tier: "manual", manualHint: notes}
		}
		if st.GetSupportClass() == "supported" {
			return &toolTier{tier: "auto", remediation: "vrooli host install " + tool}
		}
		return &toolTier{tier: "manual", manualHint: notes}
	}
}

// readyState collapses fit + enable + install + backend + Python-env/smoke into
// the single verdict the picker styles and acts on. The env/smoke overrides only
// apply to a model whose weights are installed and whose backend is otherwise
// ready — they surface "installed but not runnable" (env not provisioned, or the
// install-time load-smoke failed) BEFORE the user picks the model.
func readyState(installed, enabled bool, fitClass string, br *modelsv1.BackendReadiness, lifecycle internalmodels.ModelLifecycle) string {
	switch fitClass {
	case "unsupported_os":
		return "unsupported"
	case "no_gpu", "insufficient_vram", "insufficient_ram":
		return "insufficient"
	}
	if !enabled {
		return "disabled"
	}
	backendReady := br.GetReady()
	backendAuto := br.GetInstallTier() == "auto"
	switch {
	case installed && backendReady:
		return lifecycle.Reason
	case !installed && backendReady:
		return "needs_model_install"
	case installed && !backendReady:
		if backendAuto {
			return "needs_backend"
		}
		return "needs_backend_manual"
	default: // !installed && !backendReady
		if !backendAuto {
			return "needs_backend_manual"
		}
		return "needs_both"
	}
}

// readyRank orders ready_states from most- to least-usable for picker display.
func readyRank(state string) int {
	switch state {
	case "ready":
		return 0
	case "needs_model_install":
		return 1
	case "needs_backend":
		return 2
	case "needs_both":
		return 3
	case "needs_backend_manual":
		return 4
	case "env_not_provisioned":
		return 5
	case "smoke_pending", "smoke_unsupported", "build_not_ready":
		return 6
	case "smoke_failed":
		return 7
	case "disabled":
		return 8
	case "commercial_rights_review_required":
		return 9
	case "derived_pipeline_unproven":
		return 10
	case "insufficient":
		return 11
	case "unsupported":
		return 12
	default:
		return 12
	}
}

// sortCandidates orders the picker menu: the selected model first, then by
// usability (ready_state rank), then GPU-viable, then by name for determinism.
func sortCandidates(cs []*modelsv1.CandidateModel) {
	sort.SliceStable(cs, func(i, j int) bool {
		a, b := cs[i], cs[j]
		if a.GetSelected() != b.GetSelected() {
			return a.GetSelected()
		}
		if ra, rb := readyRank(a.GetReadyState()), readyRank(b.GetReadyState()); ra != rb {
			return ra < rb
		}
		if a.GetFit().GetGpuViable() != b.GetFit().GetGpuViable() {
			return a.GetFit().GetGpuViable()
		}
		return a.GetModel().GetName() < b.GetModel().GetName()
	})
}

func fitToProto(fit internalmodels.HardwareFit, fitClass string) *modelsv1.ModelFit {
	return &modelsv1.ModelFit{
		Runnable:        fit.Runnable,
		GpuViable:       fit.GPUViable,
		FitClass:        fitClass,
		VramShortfallGb: int32(fit.VRAMShortfallGB),
	}
}

func hostSummaryToProto(h internalcaps.Host) *modelsv1.HostSummary {
	s := &modelsv1.HostSummary{
		HasGpu:   h.HasGPU(),
		GpuCount: int32(len(h.GPUs)),
		RamGb:    int32(h.TotalMemoryBytes / bytesPerGB),
		CpuCores: int32(h.Cores),
		Os:       h.OS,
		Arch:     h.Arch,
	}
	if len(h.GPUs) > 0 {
		s.GpuName = h.GPUs[0].Name
	}
	if total, known := h.MaxVRAMBytes(); known {
		s.VramKnown = true
		s.VramTotalGb = int32(total / bytesPerGB)
		if free, ok := h.MaxFreeVRAMBytes(); ok {
			s.VramFreeGb = int32(free / bytesPerGB)
		}
	}
	return s
}
