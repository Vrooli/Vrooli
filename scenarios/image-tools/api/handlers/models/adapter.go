package models

import (
	"fmt"
	"strings"
	"time"

	internalai "image-tools/internal/ai"
	internalbackends "image-tools/internal/backends"
	internalmodels "image-tools/internal/models"

	modelsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/models"
)

// modelView bundles a registry/custom Model with the runtime facts the wire
// shape carries on top of the static catalog entry.
type modelView struct {
	enabled bool
	custom  bool
	install *internalmodels.InstallRecord // nil when no install record exists
	// override is the stored override with its provenance; nil when the model
	// follows the seed.
	override *modelsv1.StateOverride
	// verdict is the roll-up and verdicts the per-operation grades, in the
	// model's operation order. Empty when no verdict source is wired.
	verdict  *modelsv1.Verdict
	verdicts []*modelsv1.Verdict
}

// domainToProto converts a registry Model to its wire shape. enabled is the
// EFFECTIVE enabled state (seed default overlaid with the SQLite override), so
// the wire never disagrees with what the selector would actually consider; the
// install state reflects on-disk weight presence.
func domainToProto(m internalmodels.Model, v modelView) *modelsv1.Model {
	return &modelsv1.Model{
		Id:               m.ID,
		Name:             m.Name,
		Operations:       append([]string(nil), m.Operations...),
		DefaultFor:       append([]string(nil), m.DefaultFor...),
		Tier:             string(m.Tier),
		Backend:          m.Backend,
		AltBackends:      append([]string(nil), m.AltBackends...),
		RequiresComfyui:  m.RequiresComfyUI,
		SizeMbApprox:     int32(m.EstimatedInstallMB()),
		QuantVariants:    append([]string(nil), m.QuantVariants...),
		Hardware:         hardwareToProto(m.Hardware),
		CapabilityLabels: labelsToProto(m.CapabilityLabels),
		Enabled:          v.enabled,
		Custom:           v.custom,
		Install:          installToProto(v.install),
		Geometry:         geometryToProto(m.Geometry()),
		Override:         v.override,
		Verdict:          v.verdict,
		Verdicts:         v.verdicts,
	}
}

// The hardware wire field is integral GiB. Round up for display only.
// Selection, admission and execution use the original byte count.
func previewToProto(m internalmodels.Model, v modelView, operation string) *modelsv1.Model {
	out := domainToProto(m, v)
	minimum := m.GPUMemory(operation, internalmodels.Canvas{}, false).Minimum
	out.Hardware.MinVramGb = int32((minimum + bytesPerGB - 1) / bytesPerGB)
	return out
}

func geometryToProto(g internalmodels.Geometry) *modelsv1.Geometry {
	return &modelsv1.Geometry{
		NativeWidth:  int32(g.NativeWidth),
		NativeHeight: int32(g.NativeHeight),
		SizeQuantum:  int32(g.SizeQuantum),
		MaxEdge:      int32(g.MaxEdge),
	}
}

func installToProto(r *internalmodels.InstallRecord) *modelsv1.InstallState {
	if r == nil {
		return &modelsv1.InstallState{Installed: false}
	}
	at := ""
	if !r.InstalledAt.IsZero() {
		at = r.InstalledAt.UTC().Format(time.RFC3339)
	}
	return &modelsv1.InstallState{
		Installed:   r.Installed,
		Path:        r.Path,
		Checksum:    r.Checksum,
		SizeBytes:   uint64(r.SizeBytes), //nolint:gosec // on-disk sizes are non-negative
		InstalledAt: at,
	}
}

func hardwareToProto(h internalmodels.Hardware) *modelsv1.Hardware {
	return &modelsv1.Hardware{
		CpuCapable:  h.CPUCapable,
		GpuRequired: h.GPURequired,
		MinVramGb:   int32(h.MinVRAMGB),
		MinRamGb:    int32(h.MinRAMGB),
		OsArch:      append([]string(nil), h.OSArch...),
		SpeedNote:   h.SpeedNote,
	}
}

func labelsToProto(l internalmodels.CapabilityLabels) *modelsv1.CapabilityLabels {
	return &modelsv1.CapabilityLabels{
		NsfwCapable:        l.NSFWCapable,
		License:            l.License,
		CommercialUse:      commercialUseToProto(l.CommercialUse),
		CommercialUseNotes: l.CommercialUseNotes,
		BaseModelLineage:   l.BaseModelLineage,
		KnownRisks:         l.KnownRisks,
	}
}

func commercialUseToProto(c internalmodels.CommercialUse) modelsv1.CommercialUse {
	switch c {
	case internalmodels.CommercialUseYes:
		return modelsv1.CommercialUse_COMMERCIAL_USE_YES
	case internalmodels.CommercialUseNo:
		return modelsv1.CommercialUse_COMMERCIAL_USE_NO
	case internalmodels.CommercialUseConditional:
		return modelsv1.CommercialUse_COMMERCIAL_USE_CONDITIONAL
	default:
		return modelsv1.CommercialUse_COMMERCIAL_USE_UNSPECIFIED
	}
}

// protoToDomain converts a wire Model into a domain Model for custom-entry
// registration. Runtime-only fields (install state) are ignored; a custom entry
// is enabled by default so it is immediately selectable once its weights exist.
func protoToDomain(p *modelsv1.Model) internalmodels.Model {
	m := internalmodels.Model{
		ID:              p.GetId(),
		Name:            p.GetName(),
		Operations:      append([]string(nil), p.GetOperations()...),
		DefaultFor:      append([]string(nil), p.GetDefaultFor()...),
		Tier:            internalmodels.Tier(p.GetTier()),
		Backend:         p.GetBackend(),
		AltBackends:     append([]string(nil), p.GetAltBackends()...),
		RequiresComfyUI: p.GetRequiresComfyui(),
		SizeMBApprox:    int(p.GetSizeMbApprox()),
		QuantVariants:   append([]string(nil), p.GetQuantVariants()...),
		Enabled:         true,
	}
	if h := p.GetHardware(); h != nil {
		m.Hardware = internalmodels.Hardware{
			CPUCapable:  h.GetCpuCapable(),
			GPURequired: h.GetGpuRequired(),
			MinVRAMGB:   int(h.GetMinVramGb()),
			MinRAMGB:    int(h.GetMinRamGb()),
			OSArch:      append([]string(nil), h.GetOsArch()...),
			SpeedNote:   h.GetSpeedNote(),
		}
	}
	if l := p.GetCapabilityLabels(); l != nil {
		m.CapabilityLabels = internalmodels.CapabilityLabels{
			NSFWCapable:        l.GetNsfwCapable(),
			License:            l.GetLicense(),
			CommercialUse:      commercialUseFromProto(l.GetCommercialUse()),
			CommercialUseNotes: l.GetCommercialUseNotes(),
			BaseModelLineage:   l.GetBaseModelLineage(),
			KnownRisks:         l.GetKnownRisks(),
		}
	}
	return m
}

func commercialUseFromProto(c modelsv1.CommercialUse) internalmodels.CommercialUse {
	switch c {
	case modelsv1.CommercialUse_COMMERCIAL_USE_YES:
		return internalmodels.CommercialUseYes
	case modelsv1.CommercialUse_COMMERCIAL_USE_NO:
		return internalmodels.CommercialUseNo
	case modelsv1.CommercialUse_COMMERCIAL_USE_CONDITIONAL:
		return internalmodels.CommercialUseConditional
	default:
		return ""
	}
}

func blocklistToProto(b internalmodels.BlocklistEntry) *modelsv1.BlocklistEntry {
	return &modelsv1.BlocklistEntry{
		Id:                              b.ID,
		Operations:                      append([]string(nil), b.Operations...),
		License:                         b.License,
		Reason:                          b.Reason,
		ExportingOnnxRemovesRestriction: b.ExportingONNXRemovesRestriction,
		Gate:                            string(b.Gate),
		GatedUses:                       append([]string(nil), b.GatedUses...),
		ExclusionKind:                   string(b.ExclusionKind),
	}
}

func doctorReportToProto(r internalmodels.CatalogDoctorReport) *modelsv1.DoctorCatalogResponse {
	out := &modelsv1.DoctorCatalogResponse{
		Ok:       r.OK,
		Findings: make([]*modelsv1.CatalogFinding, 0, len(r.Findings)),
	}
	for _, f := range r.Findings {
		out.Findings = append(out.Findings, &modelsv1.CatalogFinding{
			Severity:  findingSeverityToProto(f.Severity),
			Code:      f.Code,
			ModelId:   f.ModelID,
			Operation: f.Operation,
			Message:   f.Message,
		})
	}
	for _, s := range r.Models {
		out.Models = append(out.Models, &modelsv1.ModelLifecycle{
			ModelId: s.ModelID, State: modelsv1.ModelLifecycleState(modelsv1.ModelLifecycleState_value["MODEL_LIFECYCLE_STATE_"+strings.ToUpper(string(s.State))]),
			Reason: s.Reason, Detail: s.Detail, ArtifactHash: s.ArtifactHash, RuntimeHash: s.RuntimeHash,
			UpdatedAt: s.UpdatedAt.UTC().Format(time.RFC3339Nano),
		})
	}
	return out
}

func backendReportToProto(r internalbackends.DoctorReport) *modelsv1.DoctorBackendsResponse {
	out := &modelsv1.DoctorBackendsResponse{
		Ok:       r.OK,
		Backends: make([]*modelsv1.BackendStatus, 0, len(r.Backends)),
	}
	for _, b := range r.Backends {
		status := &modelsv1.BackendStatus{
			Name:       b.Name,
			Operations: append([]string(nil), b.Operations...),
			Available:  b.Available,
			Standalone: b.Standalone,
			Cloud:      b.Cloud,
			GpuCapable: b.GPUCapable,
			Detail:     b.Detail,
			Provision:  b.Provision,
		}
		// Overlay the host-tool readiness contract: which platform host tool the
		// backend needs, whether it is present (the provider probe answers this),
		// and the exact remediation command. The provider→host-tool map is the
		// single source of truth in internal/ai.
		if tool, ok := internalai.HostToolForProvider(b.Name); ok {
			status.HostTool = tool
			status.HostToolReady = b.Available
			if !b.Available {
				status.Remediation = fmt.Sprintf("vrooli host install %s", tool)
			}
		}
		out.Backends = append(out.Backends, status)
	}
	return out
}

func findingSeverityToProto(s internalmodels.FindingSeverity) modelsv1.CatalogFindingSeverity {
	switch s {
	case internalmodels.FindingWarning:
		return modelsv1.CatalogFindingSeverity_CATALOG_FINDING_SEVERITY_WARNING
	case internalmodels.FindingError:
		return modelsv1.CatalogFindingSeverity_CATALOG_FINDING_SEVERITY_ERROR
	case internalmodels.FindingInfo:
		return modelsv1.CatalogFindingSeverity_CATALOG_FINDING_SEVERITY_INFO
	default:
		return modelsv1.CatalogFindingSeverity_CATALOG_FINDING_SEVERITY_UNSPECIFIED
	}
}
