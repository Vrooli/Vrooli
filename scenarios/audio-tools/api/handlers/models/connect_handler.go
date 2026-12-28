// Package models hosts the ModelRegistryService Connect-RPC handler. It is a
// projection of internal/modelcatalog: the registry owns the facts and the
// selection policy, this package owns the wire shape and the error codes.
package models

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"connectrpc.com/connect"

	"audio-tools/internal/catalog"
	modelsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/models"
)

// Deps is the handler's narrow dependency set. Catalog is required; a handler
// without a registry cannot answer and would otherwise return an empty list
// that looks like "no models exist".
type Deps struct {
	Catalog                 *catalog.ModelCatalog
	SupportsLocalBatchModel func(string) bool
}

type connectHandler struct {
	deps Deps
}

// NewConnectHandler constructs the handler. It panics when Catalog is nil so a
// forgotten wire-up fails at boot instead of at the first request.
func NewConnectHandler(d Deps) *connectHandler {
	if d.Catalog == nil {
		panic("models.NewConnectHandler requires Deps.Catalog")
	}
	return &connectHandler{deps: d}
}

// ListModels returns the registry, optionally filtered. Ordering is canonical
// capability order, then model id; the registry's default per capability is
// flagged rather than hoisted so a client can render one stable table.
func (h *connectHandler) ListModels(ctx context.Context, req *connect.Request[modelsv1.ListModelsRequest]) (*connect.Response[modelsv1.ListModelsResponse], error) {
	msg := req.Msg
	capability, err := parseCapabilityFilter(msg.GetCapability())
	if err != nil {
		return nil, err
	}
	language := strings.TrimSpace(msg.GetLanguage())
	platform := platformFromProto(msg.GetPlatform())

	verifiedFor := func(catalog.Model) bool { return false }
	defaults := h.defaults(language, platform, verifiedFor, msg.GetCommercialOnly())
	records := make([]*modelsv1.ModelRecord, 0, 32)
	for _, model := range h.deps.Catalog.SortedForDisplay() {
		if capability != "" && string(model.Capability) != capability {
			continue
		}
		if !model.Speaks(language) {
			continue
		}
		if msg.GetCommercialOnly() && model.Commercial != catalog.CommercialYes {
			continue
		}
		if msg.GetOnlyReady() && model.Readiness != catalog.ReadinessAvailable {
			continue
		}
		promotionVerified := verifiedFor(model)
		eligible := model.DefaultEligible()
		if !eligible && model.HasRole("default") {
			eligible = promotionVerified
		}
		records = append(records, toProtoModel(model, defaults, eligible, promotionVerified))
	}
	return connect.NewResponse(&modelsv1.ListModelsResponse{Models: records}), nil
}

// ResolveModel returns the model a caller should use. Commercial requests fail
// closed: a non-commercial or unknown-licence record is never returned, even
// when it ranks highest.
func (h *connectHandler) ResolveModel(ctx context.Context, req *connect.Request[modelsv1.ResolveModelRequest]) (*connect.Response[modelsv1.ResolveModelResponse], error) {
	capability, err := parseCapabilityFilter(req.Msg.GetCapability())
	if err != nil {
		return nil, err
	}
	if capability == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("capability is required"))
	}
	language := strings.TrimSpace(req.Msg.GetLanguage())
	engineID := strings.TrimSpace(req.Msg.GetEngineId())
	platform := platformFromProto(req.Msg.GetPlatform())

	var (
		model catalog.Model
		rerr  error
	)
	verifiedFor := func(catalog.Model) bool { return false }
	if engineID != "" && catalog.Capability(capability) != catalog.CapabilitySTT {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("engine_id is supported only for stt model resolution"))
	}
	if req.Msg.GetRequireLocalBatch() {
		if engineID == "" {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("require_local_batch requires an STT engine_id"))
		}
		model, rerr = h.localBatchModel(engineID, language, platform, req.Msg.GetCommercial())
	} else if engineID != "" {
		if req.Msg.GetCommercial() {
			model, rerr = h.deps.Catalog.CommercialDefaultForEngineVerified(catalog.Capability(capability), engineID, language, platform, verifiedFor)
		} else {
			model, rerr = h.deps.Catalog.DefaultForEngineVerified(catalog.Capability(capability), engineID, language, platform, verifiedFor)
		}
	} else if req.Msg.GetCommercial() {
		model, rerr = h.deps.Catalog.CommercialDefaultForVerified(catalog.Capability(capability), language, platform, verifiedFor)
	} else {
		model, rerr = h.deps.Catalog.DefaultForVerified(catalog.Capability(capability), language, platform, verifiedFor)
	}
	if rerr != nil {
		if errors.Is(rerr, catalog.ErrNoEligibleModel) || errors.Is(rerr, catalog.ErrNoCommercialModel) {
			return nil, connect.NewError(connect.CodeNotFound, rerr)
		}
		return nil, connect.NewError(connect.CodeInternal, rerr)
	}

	defaults := h.defaults(language, platform, verifiedFor, req.Msg.GetCommercial())
	if engineID != "" && !req.Msg.GetRequireLocalBatch() {
		defaults[catalog.Capability(capability)] = model
	}
	promotionVerified := verifiedFor(model)
	defaultEligible := model.DefaultEligible() || promotionVerified
	if engineID != "" && model.HasEngineDefault(engineID) && !model.HasRole("default") {
		defaultEligible = model.EngineDefaultEligible() || promotionVerified
	}
	return connect.NewResponse(&modelsv1.ResolveModelResponse{
		Model:       toProtoModel(model, defaults, defaultEligible, promotionVerified),
		Explanation: explain(model, language, req.Msg.GetCommercial(), engineID),
	}), nil
}

// Local batch resolution selects a compatible binding without changing the
// catalog default. Dispatch rechecks the exact ID against the current worker.
func (h *connectHandler) localBatchModel(engineID, language string, platform catalog.Platform, commercial bool) (catalog.Model, error) {
	if h.deps.SupportsLocalBatchModel != nil {
		for _, m := range h.deps.Catalog.CandidatesForEngine(catalog.CapabilitySTT, engineID, language, platform) {
			if m.Readiness != catalog.ReadinessAvailable || (commercial && m.Commercial != catalog.CommercialYes) {
				continue
			}
			if h.deps.SupportsLocalBatchModel(m.ID) {
				return m, nil
			}
		}
	}
	return catalog.Model{}, fmt.Errorf("%w: no compatible local batch binding for %s", catalog.ErrNoEligibleModel, engineID)
}

func (h *connectHandler) defaults(language string, platform catalog.Platform, verifiedFor func(catalog.Model) bool, commercial bool) map[catalog.Capability]catalog.Model {
	defaults := make(map[catalog.Capability]catalog.Model)
	for _, capability := range catalog.DefaultCapabilities {
		var model catalog.Model
		var err error
		if commercial {
			model, err = h.deps.Catalog.CommercialDefaultForVerified(capability, language, platform, verifiedFor)
		} else {
			model, err = h.deps.Catalog.DefaultForVerified(capability, language, platform, verifiedFor)
		}
		if err == nil {
			defaults[capability] = model
		}
	}
	return defaults
}

// parseCapabilityFilter validates the capability vocabulary. An unknown value
// is a caller mistake, not an empty result: silently returning nothing makes a
// typo look like "the registry has no such capability".
func parseCapabilityFilter(raw string) (string, error) {
	value := strings.ToLower(strings.TrimSpace(raw))
	if value == "" {
		return "", nil
	}
	if _, ok := catalog.CapabilityOrder(catalog.Capability(value)); !ok {
		known := make([]string, 0, len(catalog.Capabilities))
		for _, capability := range catalog.Capabilities {
			known = append(known, string(capability))
		}
		sort.Strings(known)
		return "", connect.NewError(connect.CodeInvalidArgument,
			fmt.Errorf("unknown capability %q (known: %s)", raw, strings.Join(known, ", ")))
	}
	return value, nil
}

// platformFromProto maps the caller-supplied host description. A nil message
// means "unconstrained", which is the same zero value the catalog expects.
func platformFromProto(p *modelsv1.Platform) catalog.Platform {
	if p == nil {
		return catalog.Platform{}
	}
	return catalog.Platform{
		OS:          strings.TrimSpace(p.GetOs()),
		Arch:        strings.TrimSpace(p.GetArch()),
		Accelerated: p.GetAccelerated(),
		FreeVRAMGB:  p.GetFreeVramGb(),
		RAMGB:       int(p.GetRamGb()),
		CPULimit:    int(p.GetCpuLimit()),
	}
}

func explain(model catalog.Model, language string, commercial bool, engineID string) string {
	lang := "any language"
	if language != "" {
		lang = language
	}
	mode := "any licence"
	if commercial {
		mode = "commercial-only"
	}
	scope := fmt.Sprintf("capability=%s", model.Capability)
	if engineID != "" {
		scope += fmt.Sprintf(" engine=%s", engineID)
	}
	return fmt.Sprintf("selected %s for %s language=%s (%s): readiness=%s roles=%s commercial=%s",
		model.ID, scope, lang, mode, model.Readiness,
		strings.Join(model.Roles, ","), model.Commercial)
}

func toProtoModel(model catalog.Model, defaults map[catalog.Capability]catalog.Model, defaultEligible, promotionVerified bool) *modelsv1.ModelRecord {
	isDefault := false
	if winner, ok := defaults[model.Capability]; ok {
		isDefault = winner.ID == model.ID
	}
	qualificationStatus, qualificationNote := model.QualificationState(promotionVerified)
	return &modelsv1.ModelRecord{
		Id:                  model.ID,
		Name:                model.Name,
		ProviderIds:         append([]string(nil), model.ProviderIDs...),
		EngineIds:           append([]string(nil), model.EngineIDs...),
		EngineDefaults:      append([]string(nil), model.EngineDefaults...),
		Capability:          string(model.Capability),
		Runtime:             model.Runtime,
		RuntimeModelId:      model.RuntimeModelID,
		ArtifactResource:    artifactResource(model.Artifact),
		ArtifactName:        artifactName(model.Artifact),
		Languages:           append([]string(nil), model.Languages...),
		SizeMbApprox:        model.SizeMBApprox,
		Params:              model.Params,
		License:             model.License,
		CommercialUse:       commercialToProto(model.Commercial),
		LicenseNotes:        model.LicenseNotes,
		SourceUrl:           model.Source.URL,
		SourceRepo:          model.Source.Repo,
		Readiness:           readinessToProto(model.Readiness),
		Roles:               append([]string(nil), model.Roles...),
		DefaultEligible:     defaultEligible,
		IsDefault:           isDefault,
		AllowDefault:        model.AllowDefault,
		QualificationStatus: qualificationStatus,
		QualificationNote:   qualificationNote,
		Hardware: &modelsv1.Hardware{
			CpuCapable:  model.Hardware.CPUCapable,
			GpuRequired: model.Hardware.GPURequired,
			MinVramGb:   model.Hardware.MinVRAMGB,
			MinRamGb:    float64(model.Hardware.MinRAMGB),
			OsArch:      append([]string(nil), model.Hardware.OSArch...),
		},
		Benchmarks: &modelsv1.Benchmarks{
			Wer:   derefFloat(model.Benchmarks.WER),
			Sim:   derefFloat(model.Benchmarks.SIM),
			Rtf:   derefFloat(model.Benchmarks.RTF),
			Notes: model.Benchmarks.Notes,
		},
		Notes: model.Notes,
	}
}

func artifactResource(artifact *catalog.Artifact) string {
	if artifact == nil {
		return ""
	}
	return artifact.Resource
}

func artifactName(artifact *catalog.Artifact) string {
	if artifact == nil {
		return ""
	}
	return artifact.Name
}

func derefFloat(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}

func readinessToProto(readiness catalog.Readiness) modelsv1.Readiness {
	switch readiness {
	case catalog.ReadinessAvailable:
		return modelsv1.Readiness_READINESS_AVAILABLE
	case catalog.ReadinessCandidate:
		return modelsv1.Readiness_READINESS_CANDIDATE
	case catalog.ReadinessExperimental:
		return modelsv1.Readiness_READINESS_EXPERIMENTAL
	case catalog.ReadinessWatch:
		return modelsv1.Readiness_READINESS_WATCH
	default:
		return modelsv1.Readiness_READINESS_UNSPECIFIED
	}
}

func commercialToProto(use catalog.CommercialUse) modelsv1.CommercialUse {
	switch use {
	case catalog.CommercialYes:
		return modelsv1.CommercialUse_COMMERCIAL_USE_ALLOWED
	case catalog.CommercialNo:
		return modelsv1.CommercialUse_COMMERCIAL_USE_DISALLOWED
	case catalog.CommercialUnknown:
		return modelsv1.CommercialUse_COMMERCIAL_USE_UNKNOWN
	default:
		return modelsv1.CommercialUse_COMMERCIAL_USE_UNSPECIFIED
	}
}
