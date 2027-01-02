package assessment

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/vrooli/maturity-go/dimensions"
	architecturev1 "github.com/vrooli/vrooli/packages/proto/gen/go/architecture/v1"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

// Keep authored-spec and received-protobuf validation separate from projection
// and maturity derivation in assessment.go.

// ParseSpec parses a JSON maturity spec supplied by a caller. The package stays
// pure logic: it never discovers or reads scenario files itself.
func ParseSpec(raw []byte) (*Spec, error) {
	var spec Spec
	if err := json.Unmarshal(raw, &spec); err != nil {
		return nil, err
	}
	if err := ValidateSpec(spec); err != nil {
		return nil, err
	}
	return &spec, nil
}

func normalizedCapabilities(spec Spec) ([]CapabilitySpec, error) {
	if len(spec.Capabilities) == 0 {
		if len(spec.Levels) == 0 {
			return nil, fmt.Errorf("at least one level is required")
		}
		return []CapabilitySpec{{
			ID:     defaultCapabilityID,
			Label:  "Local Maturity",
			Levels: append([]Level(nil), spec.Levels...),
		}}, nil
	}
	capabilities := make([]CapabilitySpec, 0, len(spec.Capabilities))
	seen := make(map[string]struct{}, len(spec.Capabilities))
	for i, capability := range spec.Capabilities {
		id := strings.TrimSpace(capability.ID)
		if id == "" {
			return nil, fmt.Errorf("capabilities[%d].id is required", i)
		}
		if _, exists := seen[id]; exists {
			return nil, fmt.Errorf("duplicate capability id %q", id)
		}
		seen[id] = struct{}{}
		label := strings.TrimSpace(capability.Label)
		if label == "" {
			return nil, fmt.Errorf("capabilities[%d].label is required", i)
		}
		capability.ID = id
		capability.Label = label
		capabilities = append(capabilities, capability)
	}
	return capabilities, nil
}

func defaultCapabilityFor(capabilities []CapabilitySpec) string {
	if len(capabilities) == 0 {
		return defaultCapabilityID
	}
	return capabilities[0].ID
}

func capabilityPath(id, child string) string {
	if id == defaultCapabilityID {
		return child
	}
	return "capabilities." + id + "." + child
}

func ValidateSpec(spec Spec) error {
	if strings.TrimSpace(spec.Provider) == "" {
		return fmt.Errorf("provider is required")
	}
	if strings.TrimSpace(spec.Phase) == "" {
		return fmt.Errorf("phase is required")
	}
	if strings.TrimSpace(spec.Version) == "" {
		return fmt.Errorf("version is required")
	}
	capabilities, err := normalizedCapabilities(spec)
	if err != nil {
		return err
	}
	levelIndexes := make(map[string]map[string]int, len(capabilities))
	for _, capability := range capabilities {
		levels, err := validateLevels(capability.Levels, capabilityPath(capability.ID, "levels"))
		if err != nil {
			return err
		}
		levelIndexes[capability.ID] = levels
	}
	defaultID := defaultCapabilityFor(capabilities)
	strictCleanRequirement := len(spec.Capabilities) > 0
	for code, mapping := range spec.Findings {
		if strings.TrimSpace(code) == "" {
			return fmt.Errorf("finding code cannot be empty")
		}
		if err := validateMapping(mapping, levelIndexes, defaultID, strictCleanRequirement, "findings."+code); err != nil {
			return err
		}
	}
	return validateMapping(FindingMapping{
		CapabilityID:     spec.Fallback.CapabilityID,
		LocalLevelImpact: spec.Fallback.LocalLevelImpact,
		GlobalImpact:     spec.Fallback.GlobalImpact,
		Dimension:        spec.Fallback.Dimension,
		SeverityDefault:  spec.Fallback.SeverityDefault,
		CleanRequirement: spec.Fallback.CleanRequirement,
	}, levelIndexes, defaultID, strictCleanRequirement, "fallback")
}

func validateLevels(levels []Level, path string) (map[string]int, error) {
	if len(levels) == 0 {
		return nil, fmt.Errorf("%s must declare at least one level", path)
	}
	out := make(map[string]int, len(levels))
	for i, level := range levels {
		id := strings.TrimSpace(level.ID)
		if id == "" {
			return nil, fmt.Errorf("%s[%d].id is required", path, i)
		}
		if _, exists := out[id]; exists {
			return nil, fmt.Errorf("%s duplicate level id %q", path, id)
		}
		out[id] = i
	}
	return out, nil
}

func validateMapping(mapping FindingMapping, levelsByCapability map[string]map[string]int, defaultID string, strictCleanRequirement bool, path string) error {
	if binding := mapping.TriageBinding; binding != nil {
		if binding.SchemaVersion != "finding-triage/v1" {
			return fmt.Errorf("%s.triage_binding.schema_version %q is not supported (want finding-triage/v1)", path, binding.SchemaVersion)
		}
		if owner := binding.Owner; owner != nil && strings.TrimSpace(owner.SkillID)+strings.TrimSpace(owner.MemberRef)+strings.TrimSpace(owner.ProfileKey)+strings.TrimSpace(owner.RoleRef) == "" {
			return fmt.Errorf("%s.triage_binding.owner must name at least one owner reference; omit owner to declare unbound", path)
		}
	}
	capabilityID := strings.TrimSpace(mapping.CapabilityID)
	if capabilityID == "" {
		capabilityID = defaultID
	}
	levels, ok := levelsByCapability[capabilityID]
	if !ok {
		return fmt.Errorf("%s.capability_id %q is not a declared capability", path, capabilityID)
	}
	if strings.TrimSpace(mapping.LocalLevelImpact) != "" {
		if _, ok := levels[mapping.LocalLevelImpact]; !ok {
			return fmt.Errorf("%s.local_level_impact %q is not a declared level for capability %q", path, mapping.LocalLevelImpact, capabilityID)
		}
	}
	if mapping.GlobalImpact == "" {
		return fmt.Errorf("%s.global_impact is required", path)
	}
	if !IsValidImpact(mapping.GlobalImpact) {
		return fmt.Errorf("%s.global_impact %q is not valid", path, mapping.GlobalImpact)
	}
	if dim := strings.TrimSpace(mapping.Dimension); dim != "" && !dimensions.IsValid(dimensions.Dimension(dim)) {
		return fmt.Errorf("%s.dimension %q is not in dimensions.json", path, dim)
	}
	if sev := strings.TrimSpace(mapping.SeverityDefault); sev != "" && NormalizeSeverity(sev) == architecturev1.FindingSeverity_FINDING_SEVERITY_UNSPECIFIED {
		return fmt.Errorf("%s.severity_default %q is not valid", path, sev)
	}
	req := strings.TrimSpace(mapping.CleanRequirement)
	if strictCleanRequirement && req == "" {
		return fmt.Errorf("%s.clean_requirement is required for capability maturity specs", path)
	}
	if req != "" && !IsValidCleanRequirement(CleanRequirement(strings.ToLower(req))) {
		return fmt.Errorf("%s.clean_requirement %q is not valid", path, req)
	}
	if err := validateFixability(mapping, path); err != nil {
		return err
	}
	return nil
}

// validateFixability enforces the fixability declaration vocabulary. It only
// constrains explicitly-declared values, so specs predating fix_class stay valid
// (absent fix_class derives to manual for coverage counts but is not required to
// carry a reason — declaration completeness is an advisory conformance dimension,
// not a hard ValidateSpec gate).
func validateFixability(mapping FindingMapping, path string) error {
	if mapping.FixClass != "" && !IsValidFixClass(mapping.FixClass) {
		return fmt.Errorf("%s.fix_class %q is not valid (want auto|external|manual)", path, mapping.FixClass)
	}
	if mapping.FixerStatus != "" {
		if !IsValidFixerStatus(mapping.FixerStatus) {
			return fmt.Errorf("%s.fixer_status %q is not valid (want implemented|pending)", path, mapping.FixerStatus)
		}
		if mapping.FixClass == FixClassManual || mapping.FixClass == "" {
			return fmt.Errorf("%s.fixer_status is only valid for fix_class auto|external", path)
		}
	}
	if mapping.FixClass == FixClassManual && strings.TrimSpace(mapping.FixReason) == "" {
		return fmt.Errorf("%s.reason is required when fix_class is manual", path)
	}
	return nil
}

func IsValidImpact(impact GlobalImpact) bool {
	_, ok := validImpacts[impact]
	return ok
}

func IsValidCleanRequirement(requirement CleanRequirement) bool {
	_, ok := validCleanRequirements[requirement]
	return ok
}

func ValidateAssessment(a *commonv1.MaturityAssessment) error {
	if a == nil {
		return fmt.Errorf("assessment is required")
	}
	if strings.TrimSpace(a.GetScenario()) == "" {
		return fmt.Errorf("assessment.scenario is required")
	}
	if strings.TrimSpace(a.GetProvider()) == "" {
		return fmt.Errorf("assessment.provider is required")
	}
	if strings.TrimSpace(a.GetPhase()) == "" {
		return fmt.Errorf("assessment.phase is required")
	}
	if strings.TrimSpace(a.GetVersion()) == "" {
		return fmt.Errorf("assessment.version is required")
	}
	if a.GetLocal() == nil {
		return fmt.Errorf("assessment.local is required")
	}
	if strings.TrimSpace(a.GetLocal().GetCurrentLevel()) == "" {
		return fmt.Errorf("assessment.local.current_level is required")
	}
	capabilityLevels := map[string]map[string]struct{}{}
	for i, capability := range a.GetCapabilities() {
		if capability == nil {
			return fmt.Errorf("assessment.capabilities[%d] is required", i)
		}
		id := strings.TrimSpace(capability.GetId())
		if id == "" {
			return fmt.Errorf("assessment.capabilities[%d].id is required", i)
		}
		if strings.TrimSpace(capability.GetLabel()) == "" {
			return fmt.Errorf("assessment.capabilities[%d].label is required", i)
		}
		if _, exists := capabilityLevels[id]; exists {
			return fmt.Errorf("assessment.capabilities[%d].id %q is duplicated", i, id)
		}
		levels := map[string]struct{}{}
		for j, level := range capability.GetLevels() {
			if level == nil {
				return fmt.Errorf("assessment.capabilities[%d].levels[%d] is required", i, j)
			}
			levelID := strings.TrimSpace(level.GetId())
			if levelID == "" {
				return fmt.Errorf("assessment.capabilities[%d].levels[%d].id is required", i, j)
			}
			if _, exists := levels[levelID]; exists {
				return fmt.Errorf("assessment.capabilities[%d].levels[%d].id %q is duplicated", i, j, levelID)
			}
			levels[levelID] = struct{}{}
		}
		if _, ok := levels[capability.GetCurrentLevel()]; strings.TrimSpace(capability.GetCurrentLevel()) != "" && !ok {
			return fmt.Errorf("assessment.capabilities[%d].current_level %q is not declared", i, capability.GetCurrentLevel())
		}
		if _, ok := levels[capability.GetNextLevel()]; strings.TrimSpace(capability.GetNextLevel()) != "" && !ok {
			return fmt.Errorf("assessment.capabilities[%d].next_level %q is not declared", i, capability.GetNextLevel())
		}
		capabilityLevels[id] = levels
	}
	for i, finding := range a.GetFindings() {
		if finding == nil {
			return fmt.Errorf("assessment.findings[%d] is required", i)
		}
		if strings.TrimSpace(finding.GetCode()) == "" {
			return fmt.Errorf("assessment.findings[%d].code is required", i)
		}
		if strings.TrimSpace(finding.GetSeverity()) == "" {
			return fmt.Errorf("assessment.findings[%d].severity is required", i)
		}
		if finding.GetMaturity() == nil {
			return fmt.Errorf("assessment.findings[%d].maturity is required", i)
		}
		if finding.GetMaturity().GetGlobalImpact() == commonv1.GlobalImpact_GLOBAL_IMPACT_UNSPECIFIED {
			return fmt.Errorf("assessment.findings[%d].maturity.global_impact is required", i)
		}
		if len(capabilityLevels) > 0 {
			capabilityID := strings.TrimSpace(finding.GetMaturity().GetCapabilityId())
			if capabilityID == "" {
				return fmt.Errorf("assessment.findings[%d].maturity.capability_id is required when capabilities are present", i)
			}
			levels, ok := capabilityLevels[capabilityID]
			if !ok {
				return fmt.Errorf("assessment.findings[%d].maturity.capability_id %q is not emitted", i, capabilityID)
			}
			localLevel := strings.TrimSpace(finding.GetMaturity().GetLocalLevel())
			if localLevel != "" {
				if _, ok := levels[localLevel]; !ok {
					return fmt.Errorf("assessment.findings[%d].maturity.local_level %q is not declared for capability %q", i, localLevel, capabilityID)
				}
			}
		}
	}
	if err := validateSeverityCounts("assessment.findings_by_severity", a.GetFindingsBySeverity(), severityCountsFromFindings(a.GetFindings())); err != nil {
		return err
	}
	for _, capability := range a.GetCapabilities() {
		// A capability counts the findings that scored its ladder. Findings
		// without a subject are about the run's own target and always score;
		// a finding with a subject scores only when that subject is the run's
		// target, which the assessment does not carry (see scope.go). The
		// count is therefore exact for subjectless findings and bounded by
		// the subject-attributed ones.
		floor := make(map[string]int32)
		ceiling := make(map[string]int32)
		for _, finding := range a.GetFindings() {
			if finding.GetMaturity().GetCapabilityId() != capability.GetId() {
				continue
			}
			severity := NormalizeSeverity(finding.GetSeverity()).String()
			ceiling[severity]++
			if finding.GetSubject() == nil {
				floor[severity]++
			}
		}
		path := "assessment.capabilities[" + capability.GetId() + "].findings_by_severity"
		if err := validateScopedSeverityCounts(path, capability.GetFindingsBySeverity(), floor, ceiling); err != nil {
			return err
		}
	}
	return nil
}

func validateScopedSeverityCounts(path string, actual, floor, ceiling map[string]int32) error {
	for key, count := range actual {
		if count < 0 {
			return fmt.Errorf("%s[%q] must not be negative", path, key)
		}
	}
	for _, severity := range []architecturev1.FindingSeverity{
		architecturev1.FindingSeverity_FINDING_SEVERITY_BLOCKER,
		architecturev1.FindingSeverity_FINDING_SEVERITY_ERROR,
		architecturev1.FindingSeverity_FINDING_SEVERITY_WARNING,
		architecturev1.FindingSeverity_FINDING_SEVERITY_INFO,
		architecturev1.FindingSeverity_FINDING_SEVERITY_UNSPECIFIED,
	} {
		got := CountFindingsBySeverity(actual, severity)
		low, high := int(floor[severity.String()]), int(ceiling[severity.String()])
		if got < low {
			return fmt.Errorf("%s counts %d %s finding(s), but %d subjectless finding(s) always score it", path, got, severity.String(), low)
		}
		if got > high {
			return fmt.Errorf("%s counts %d %s finding(s), but findings contain %d", path, got, severity.String(), high)
		}
	}
	return nil
}

func validateSeverityCounts(path string, actual map[string]int32, expected map[string]int32) error {
	for key, count := range actual {
		if count < 0 {
			return fmt.Errorf("%s[%q] must not be negative", path, key)
		}
	}
	for _, severity := range []architecturev1.FindingSeverity{
		architecturev1.FindingSeverity_FINDING_SEVERITY_BLOCKER,
		architecturev1.FindingSeverity_FINDING_SEVERITY_ERROR,
		architecturev1.FindingSeverity_FINDING_SEVERITY_WARNING,
		architecturev1.FindingSeverity_FINDING_SEVERITY_INFO,
		architecturev1.FindingSeverity_FINDING_SEVERITY_UNSPECIFIED,
	} {
		got := CountFindingsBySeverity(actual, severity)
		want := int(expected[severity.String()])
		if got != want {
			return fmt.Errorf("%s counts %d %s finding(s), but findings contain %d", path, got, severity.String(), want)
		}
	}
	return nil
}

func severityCountsFromFindings(findings []*commonv1.AssessmentFinding) map[string]int32 {
	counts := make(map[string]int32)
	for _, finding := range findings {
		if finding != nil {
			counts[NormalizeSeverity(finding.GetSeverity()).String()]++
		}
	}
	return counts
}

func canonicalizeSeverityCounts(a *commonv1.MaturityAssessment) {
	if a == nil {
		return
	}
	a.FindingsBySeverity = severityCountsFromFindings(a.GetFindings())
	for _, capability := range a.GetCapabilities() {
		if capability == nil {
			continue
		}
		// Capability counts reflect target scoping, which the findings list
		// alone cannot reproduce, so canonicalization only re-keys them.
		canonical := make(map[string]int32, len(capability.GetFindingsBySeverity()))
		for key, count := range capability.GetFindingsBySeverity() {
			canonical[NormalizeSeverity(key).String()] += count
		}
		capability.FindingsBySeverity = canonical
	}
}
