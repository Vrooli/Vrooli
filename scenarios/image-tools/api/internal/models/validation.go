package models

import (
	"fmt"
	"slices"
	"strings"

	"image-tools/internal/capability"
	"image-tools/internal/fetch"
	"image-tools/internal/opid"
)

// validateModel enforces per-entry structural validity used for any entry
// (seed or custom). Seed-only policy lives in validateSeedInvariants.
func (r *Registry) validateModel(m Model) error {
	// Fail on the first violation in catalog order. Imports and seed entries
	// both pass through every check before entering the operation index.
	for _, check := range []func(Model) error{
		Model.validateDeclaration, r.validateOperations, Model.validateResources,
		Model.validateVideoProfiles, Model.validateSource, validateGatewayServed,
	} {
		if err := check(m); err != nil {
			return err
		}
	}
	if fam := strings.TrimSpace(m.Runtime.Family); fam != "" {
		reg, ok := DiffusersFamilyByName(fam)
		if !ok {
			return fmt.Errorf("runtime.family %q is not a registered diffusers adapter", fam)
		}
		if pc := strings.TrimSpace(m.Runtime.PipelineClass); pc != "" && pc != reg.PipelineClass {
			return fmt.Errorf("runtime.pipeline_class %q does not match family %q (%s)", pc, fam, reg.PipelineClass)
		}
	}
	return nil
}

func (m Model) validateDeclaration() error {
	if m.ID == "" {
		return fmt.Errorf("missing id")
	}
	if m.Name == "" {
		return fmt.Errorf("missing name")
	}
	if len(m.Operations) == 0 {
		return fmt.Errorf("no operations")
	}
	if !m.Tier.valid() {
		return fmt.Errorf("invalid tier %q", m.Tier)
	}
	if m.Backend == "" {
		return fmt.Errorf("missing backend")
	}
	if !m.CapabilityLabels.CommercialUse.valid() {
		return fmt.Errorf("invalid commercial_use %q", m.CapabilityLabels.CommercialUse)
	}
	return nil
}

func (r *Registry) validateOperations(m Model) error {
	seen := make(map[string]struct{}, len(m.Operations))
	for _, op := range m.Operations {
		// Older saved model rows and private safety models can refer to a retired
		// tool. Its identifier stays out of the public operation vocabulary.
		if _, ok := r.vocab[op]; !ok && !capability.Default().Retired(op) {
			return fmt.Errorf("operation %q not in vocabulary", op)
		}
		if _, dup := seen[op]; dup {
			return fmt.Errorf("operation %q listed twice", op)
		}
		seen[op] = struct{}{}
	}
	for _, op := range m.DefaultFor {
		if _, ok := seen[op]; !ok {
			return fmt.Errorf("default_for %q is not in this model's operations", op)
		}
	}
	return nil
}

func (m Model) validateResources() error {
	if min(m.Hardware.MinVRAMGB, m.Hardware.MinRAMGB, m.SizeMBApprox) < 0 {
		return fmt.Errorf("negative hardware/size figure")
	}
	if err := m.validateGPUMemory(); err != nil {
		return err
	}
	if err := m.Source.Repo.ValidateSnapshotSize(); err != nil {
		return err
	}
	if err := m.ValidateNativeImageArtifacts(); err != nil {
		return err
	}
	if err := m.ValidateNativeImageSampling(); err != nil {
		return err
	}
	if err := m.ValidateNativeImageGPU(); err != nil {
		return err
	}
	if !m.Hardware.CPUCapable && !m.Hardware.GPURequired {
		return fmt.Errorf("model is neither cpu_capable nor gpu_required")
	}
	if m.Architecture != "" && !m.Architecture.valid() {
		return fmt.Errorf("invalid architecture %q", m.Architecture)
	}
	return nil
}

func (m Model) validateSource() error {
	if m.Source.HasRepo() && len(m.Source.Assets) > 0 && m.Source.Checksum.Value != "" {
		return fmt.Errorf("combined repo+asset source uses per-asset hashes; source checksum must be empty")
	}
	if err := fetch.ValidateHubCompanions(m.Source); err != nil {
		return err
	}

	if m.BuildProfile == nil {
		return nil
	}
	return m.validateBuild(*m.BuildProfile)
}

// Only the fixed-size LaMa exporter has a reviewed build recipe.
// Digests bind this recipe to a specific source and result.
func (m Model) validateBuild(profile BuildProfile) error {
	recipe := BuildProfile{
		Kind: "lama-onnx-fixed", SourceAsset: "lama-source.zip", CheckpointAsset: "big-lama.safetensors",
		Resolution: lamaResolution, Opset: lamaOpset, OutputFilename: "lama_1024.onnx",
		SourceSHA256: profile.SourceSHA256, CheckpointSHA256: profile.CheckpointSHA256, OutputSHA256: profile.OutputSHA256,
	}
	if m.ID != "big-lama-1024-export" || profile != recipe {
		return fmt.Errorf("unsupported model build profile %q", profile.Kind)
	}
	if !fetch.ValidSHA256(profile.SourceSHA256) || profile.CheckpointSHA256 != lamaCheckpointSHA256 {
		return fmt.Errorf("LaMa build profile must pin source and known generator-only safetensors SHA-256 values")
	}
	if profile.OutputSHA256 != "" && !fetch.ValidSHA256(profile.OutputSHA256) {
		return fmt.Errorf("LaMa build profile output_sha256 must be a SHA-256 hex digest")
	}
	if m.Enabled && profile.OutputSHA256 == "" {
		return fmt.Errorf("LaMa model cannot be enabled until its built ONNX output is pinned")
	}

	return m.validateBuildAssets(profile)
}

func (m Model) validateBuildAssets(profile BuildProfile) error {
	assets := map[string]Asset{}
	for _, asset := range m.Source.Assets {
		assets[asset.Filename] = asset
	}
	if assets[profile.SourceAsset].SHA256 != profile.SourceSHA256 || assets[profile.CheckpointAsset].SHA256 != profile.CheckpointSHA256 {
		return fmt.Errorf("LaMa build profile asset hashes must match the pinned source assets")
	}
	return nil
}

// validateGatewayServed holds a gateway-served vision row to the one contract
// that makes adding such a model a single row: it names its gateway role, serves
// only vision operations, and (when it detects objects) says how it writes boxes.
func validateGatewayServed(m Model) error {
	vision := slices.ContainsFunc(m.Operations, IsVisionOperation)
	if m.Backend == BackendGatewayVision || (m.Backend == BackendOpenRouter && vision) {
		if strings.TrimSpace(m.Runtime.GatewayRole) == "" {
			return fmt.Errorf("a gateway-served vision model must name its runtime.gateway_role")
		}
	}
	if !m.GatewayServed() {
		return nil
	}

	if m.Backend == BackendGatewayVision {
		for _, op := range m.Operations {
			if !IsVisionOperation(op) {
				return fmt.Errorf("backend %s serves only %v, not %q", BackendGatewayVision, VisionOperations, op)
			}
		}
	}
	if slices.Contains(m.Operations, opid.ObjectDetection) {
		return m.Runtime.validateDetectionBoxes()
	}
	return nil
}

func (r Runtime) validateDetectionBoxes() error {
	if order := r.BoxOrder; order != BoxOrderXYXY && order != BoxOrderYXYX {
		return fmt.Errorf("an object_detection gateway model must declare runtime.box_order %q or %q", BoxOrderXYXY, BoxOrderYXYX)
	}
	if r.BoxScale < 0 {
		return fmt.Errorf("runtime.box_scale must not be negative")
	}
	return nil
}

// validateSeedInvariants asserts the policy guarantees the bundled seed must
// uphold (see DECISIONS.md). These are stricter than structural validity and
// apply only to the shipped catalog.
func (r *Registry) validateSeedInvariants() error {
	for _, m := range r.models {
		if err := m.validateSeedStatus(); err != nil {
			return err
		}
		if err := m.validateSeedArchitecture(); err != nil {
			return err
		}
		if err := r.validateSeedRights(m); err != nil {
			return err
		}
	}
	for op, models := range r.byOperation {
		if _, ok := r.defaultFor[op]; ok {
			continue
		}
		if slices.ContainsFunc(models, func(m Model) bool { return m.Enabled && !m.CapabilityLabels.ExplicitUseOnly }) {
			return fmt.Errorf("operation %q has models but no seeded default", op)
		}
	}
	return nil
}

func (m Model) validateSeedStatus() error {
	if m.RequiresComfyUI {
		return fmt.Errorf("model %q sets requires_comfyui=true (ComfyUI is an optional plug-in only)", m.ID)
	}
	switch {
	case !m.Enabled && m.Disabled == nil:
		return fmt.Errorf("model %q is seeded disabled with no \"disabled\" reason: say why (kind + one line) or enable it", m.ID)
	case m.Enabled && m.Disabled != nil:
		return fmt.Errorf("model %q is enabled but still carries a \"disabled\" reason; remove it", m.ID)
	case m.Disabled != nil:
		if err := m.Disabled.Validate(); err != nil {
			return fmt.Errorf("model %q: %w", m.ID, err)
		}
	}
	return nil
}

func (m Model) validateSeedArchitecture() error {
	// Architecture drives the effective operation set of a diffusion model.
	switch m.Backend {
	case BackendDiffusers, "stable-diffusion.cpp":
		if m.Architecture == "" || m.Architecture == ArchNone {
			return fmt.Errorf("model %q on backend %q must declare a concrete architecture (none/empty derives nothing)", m.ID, m.Backend)
		}
	}
	return nil
}

func (r *Registry) validateSeedRights(m Model) error {
	switch m.CapabilityLabels.CommercialUse {
	case CommercialUseNo, CommercialUseConditional:
		if m.CapabilityLabels.CommercialUseNotes == "" {
			return fmt.Errorf("model %q is commercial_use=%s but carries no commercial_use_notes", m.ID, m.CapabilityLabels.CommercialUse)
		}
	}
	if b, gated := r.blockByID[m.ID]; gated {
		if b.IsExclusion() {
			return fmt.Errorf("model %q is excluded (%s: %s)", m.ID, b.ExclusionKind, b.Reason)
		}
		return licenseGateAgrees(m)
	}
	return nil
}
