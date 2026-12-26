package models

import (
	"cmp"
	"fmt"
	"strings"

	"image-tools/internal/capability"
	"image-tools/internal/fetch"
	"image-tools/internal/opid"
)

// FindingSeverity classifies a catalog doctor finding.
type FindingSeverity string

const (
	FindingError   FindingSeverity = "error"
	FindingWarning FindingSeverity = "warning"
	// FindingInfo records a fact worth knowing that needs no action for normal
	// use (for example, which uses a license keeps refused).
	FindingInfo FindingSeverity = "info"
)

// CatalogFinding is one actionable model-catalog integrity finding.
type CatalogFinding struct {
	Severity  FindingSeverity
	Code      string
	ModelID   string
	Operation string
	Message   string
}

// CatalogDoctorReport is the complete catalog integrity report.
type CatalogDoctorReport struct {
	OK       bool
	Findings []CatalogFinding
	Models   []ModelLifecycle
}

// availability summarizes the best way a catalog operation can run.
// An automatic candidate outranks opt-in, disabled or broken candidates.
type availability int

const (
	unavailable availability = iota
	disabledOnly
	explicitOnly
	automatic
)

func (a availability) finding(op string) *CatalogFinding {
	if a == automatic {
		return nil
	}
	f := CatalogFinding{Operation: op, Severity: FindingWarning, Code: "operation_without_installable_enabled_model"}
	switch a {
	case explicitOnly:
		f.Code = "operation_requires_explicit_model"
		f.Message = "operation requires selecting an opt-in model"
	case disabledOnly:
		f.Message = "operation is intentionally unavailable: only disabled experimental models declare it"
	default:
		f.Severity = FindingError
		f.Message = "operation has no enabled model with resolvable install assets"
	}
	return &f
}

// DoctorCatalog checks installability and policy invariants that must become
// true before the seed can be treated as production-ready.
func (r *Registry) DoctorCatalog() CatalogDoctorReport {
	report := CatalogDoctorReport{OK: true}
	add := func(f CatalogFinding) {
		if f.Severity == "" {
			f.Severity = FindingError
		}
		if f.Severity == FindingError {
			report.OK = false
		}
		report.Findings = append(report.Findings, f)
	}
	byOperation := make(map[string]availability, len(r.vocab))
	for _, m := range r.models {
		status := r.inspectModel(m, add)
		for _, op := range m.Operations {
			byOperation[op] = max(byOperation[op], status)
		}
	}
	for _, op := range r.vocabOrder {
		modelOp := op
		if manifest, ok := capability.Get(op); ok {
			if !manifest.Requires.Weights || manifest.Preset != nil {
				continue
			}
			modelOp = cmp.Or(manifest.ModelOperation, op)
		}
		if f := byOperation[modelOp].finding(op); f != nil {
			add(*f)
		}
	}
	return report
}

func (r *Registry) inspectModel(m Model, add func(CatalogFinding)) availability {
	if f := fetchStrategyFinding(m); f != nil {
		add(*f)
	}
	if b, gated := r.blockByID[m.ID]; gated {
		if b.IsExclusion() {
			add(CatalogFinding{
				Code:    "seed_exclusion_overlap",
				ModelID: m.ID,
				Message: fmt.Sprintf("seed model is excluded (%s): %s", b.ExclusionKind, b.Reason),
			})
		} else if err := licenseGateAgrees(m); err != nil {
			add(CatalogFinding{
				Code:    "license_gate_rights_disagree",
				ModelID: m.ID,
				Message: err.Error(),
			})
		}
	}

	for _, check := range []func(Model) []CatalogFinding{doctorLicenseGate, doctorChecksumPolicy, doctorDiffusersEditRunnable} {
		for _, f := range check(m) {
			add(f)
		}
	}
	if !m.Enabled {
		return disabledOnly
	}
	if !doctorModelInstallable(m, add) {
		return unavailable
	}
	if m.CapabilityLabels.ExplicitUseOnly {
		return explicitOnly
	}
	return automatic
}

// doctorLicenseGate reports an enabled model whose license restricts some use.
// The shared rights evaluator allows every license class for normal local use
// (operator context normal_use_licensing: any_license_class), so this is never
// a normal-use problem: it is informational and names the uses that stay
// refused (monetized, hosted-for-others, redistributed) until a grant covers
// them.
func doctorLicenseGate(m Model) []CatalogFinding {
	if !m.Enabled {
		return nil
	}
	var code string
	switch m.CapabilityLabels.CommercialUse {
	case CommercialUseConditional:
		code = "enabled_conditional_commercial_use"
	case CommercialUseNo:
		code = "enabled_non_commercial_license"
	default:
		return nil
	}
	return []CatalogFinding{{
		Severity: FindingInfo,
		Code:     code,
		ModelID:  m.ID,
		Message:  "normal local use is allowed; monetized, hosted and redistributed use stay refused by the shared rights evaluator until a license grant covers them",
	}}
}

// fetchStrategyFinding returns a finding when a weight-backed model has no
// concrete, auto-resolvable install source and is not honestly marked manual.
func fetchStrategyFinding(m Model) *CatalogFinding {
	if !m.RequiresWeights() || m.HasFetchStrategy() || m.Source.Manual {
		return nil
	}
	sev := FindingWarning
	if m.Enabled {
		sev = FindingError
	}
	return &CatalogFinding{
		Severity: sev,
		Code:     "model_without_fetch_strategy",
		ModelID:  m.ID,
		Message:  "weight-backed model declares no assets[]/repo/local_path and is not marked source.manual; its download_url is documentation-only and is never fetched — add a concrete fetch source or set source.manual",
	}
}

func doctorModelInstallable(m Model, add func(CatalogFinding)) bool {
	if !m.Enabled {
		return false
	}
	if !m.RequiresWeights() || strings.TrimSpace(m.Source.LocalPath) != "" {
		return true
	}
	// A repo snapshot is a valid fetch strategy, but the revision MUST be pinned
	// to an immutable commit SHA for a reproducible install + tree-manifest hash.
	if m.Source.HasRepo() {
		if strings.TrimSpace(m.Source.Repo.Revision) == "" {
			add(CatalogFinding{
				Code:    "repo_source_without_pinned_revision",
				ModelID: m.ID,
				Message: "enabled repo-source model has no pinned revision (commit SHA)",
			})
			return false
		}
		return true
	}
	if len(m.Source.Assets) == 0 {
		add(CatalogFinding{
			Code:    "enabled_model_without_assets",
			ModelID: m.ID,
			Message: "enabled weight-backed model has no source.assets[], repo, or local_path",
		})
		return false
	}

	return doctorAssets(m, add)
}

func doctorAssets(m Model, add func(CatalogFinding)) bool {
	installable := true
	for i, a := range m.Source.Assets {
		issue := func(code, problem string) {
			add(CatalogFinding{Code: code, ModelID: m.ID, Message: fmt.Sprintf("asset %d %s", i, problem)})
			installable = false
		}
		if strings.TrimSpace(a.URL) == "" {
			issue("asset_missing_url", "has no url")
		}
		if strings.TrimSpace(a.Filename) == "" {
			issue("asset_missing_filename", "has no filename")
		}
		if a.Kind == ArtifactGeneric {
			issue("asset_missing_kind", "has no artifact kind")
		}
		if a.MinBytes <= 0 {
			issue("asset_missing_min_bytes", "has no positive min_bytes")
		}
		if sha := strings.TrimSpace(a.SHA256); sha != "" && !fetch.ValidSHA256(sha) {
			issue("asset_bad_sha256", "sha256 is not a 64-character hexadecimal digest")
		}
	}
	return installable
}

// doctorDiffusersEditRunnable enforces the "enabled ⇒ runnable" invariant for
// diffusers instruction-edit models (the ones that execute through the generic
// _diffusers runner). An enabled such model must name a registered family adapter
// that is proven (Ready), and declare its minimum runtime — so it is impossible
// to enable a model that the runner would refuse or that has no pinned runtime.
// Inpaint/outpaint diffusers models use a different sidecar and carry no family,
// so they are out of scope here.
func doctorDiffusersEditRunnable(m Model) []CatalogFinding {
	if !m.Enabled || m.Backend != BackendDiffusers || !m.ServesOperation(opid.EditInstruct) {
		return nil
	}
	fam := strings.TrimSpace(m.Runtime.Family)
	if fam == "" {
		return []CatalogFinding{{
			Code:    "enabled_edit_model_without_family",
			ModelID: m.ID,
			Message: "enabled diffusers edit_instruct model declares no runtime.family adapter",
		}}
	}
	// validateModel guarantees a declared family is registered, so the lookup
	// always resolves here; the readiness + min_runtime checks are what this
	// invariant adds on top.
	reg, _ := DiffusersFamilyByName(fam)
	var out []CatalogFinding
	if !reg.Ready {
		out = append(out, CatalogFinding{
			Code:    "enabled_edit_model_family_not_ready",
			ModelID: m.ID,
			Message: fmt.Sprintf("runtime.family %q adapter is not yet proven runnable: %s", fam, reg.Pending),
		})
	}
	if strings.TrimSpace(m.Runtime.MinRuntime) == "" {
		out = append(out, CatalogFinding{
			Severity: FindingWarning,
			Code:     "enabled_edit_model_without_min_runtime",
			ModelID:  m.ID,
			Message:  "enabled diffusers edit_instruct model declares no runtime.min_runtime",
		})
	}
	return out
}

func doctorChecksumPolicy(m Model) []CatalogFinding {
	if !m.RequiresWeights() {
		return nil
	}
	c := m.Source.Checksum
	algo := strings.TrimSpace(c.Algo)
	value := strings.TrimSpace(c.Value)
	status := strings.TrimSpace(c.Status)
	if algo == "" && value == "" && status == "" {
		return nil
	}
	var out []CatalogFinding
	if algo != "sha256" {
		out = append(out, CatalogFinding{
			Code:    "checksum_algo_not_sha256",
			ModelID: m.ID,
			Message: fmt.Sprintf("checksum algo %q is not sha256", algo),
		})
	}
	if value != "" && !fetch.ValidSHA256(value) {
		out = append(out, CatalogFinding{
			Code:    "checksum_bad_sha256",
			ModelID: m.ID,
			Message: "checksum value is not a 64-character hexadecimal digest",
		})
	}
	if value == "" && status == "pinned" {
		out = append(out, CatalogFinding{
			Code:    "checksum_pinned_without_value",
			ModelID: m.ID,
			Message: "checksum status is pinned but value is empty",
		})
	}
	return out
}
