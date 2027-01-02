package remediation

import (
	"fmt"
	"strings"
)

// TriageValidation is owner-side evidence supplied by an integration that can
// validate the complete skill/member/profile/role relationship. Missing
// evidence is unknown; a declared reference alone is never treated as bound.
type TriageValidation struct {
	Status string
	Source string
	Reason string
}

// ResolveTriage preserves the difference between legacy evidence, an explicit
// owner-free declaration, and a declaration that has not been validated.
func ResolveTriage(declaration *TriageDeclaration, phase, findingCode string, validation *TriageValidation) TriageResolution {
	provenance := TriageProvenance{Source: "common.v1.FindingMaturity.triage_binding", Phase: strings.TrimSpace(phase), FindingCode: strings.TrimSpace(findingCode)}
	if declaration == nil {
		return TriageResolution{Status: TriageStatusUnknown, Reason: "source did not record triage binding evidence", Provenance: provenance}
	}
	if declaration.SchemaVersion != TriageBindingV1 {
		return TriageResolution{Status: TriageStatusUnknown, SchemaVersion: declaration.SchemaVersion, Owner: cloneTriageOwner(declaration.Owner), Reason: fmt.Sprintf("unsupported triage binding schema %q", declaration.SchemaVersion), Provenance: provenance}
	}
	if declaration.Owner == nil || emptyTriageOwner(declaration.Owner) {
		return TriageResolution{Status: TriageStatusUnbound, SchemaVersion: declaration.SchemaVersion, Reason: "source explicitly declared no triage owner", Provenance: provenance}
	}
	owner := cloneTriageOwner(declaration.Owner)
	if validation == nil || strings.TrimSpace(validation.Status) == "" {
		return TriageResolution{Status: TriageStatusUnknown, SchemaVersion: declaration.SchemaVersion, Owner: owner, Reason: "owner references have not been validated", Provenance: provenance}
	}
	provenance.Validation = strings.TrimSpace(validation.Source)
	switch validation.Status {
	case TriageStatusBound:
		return TriageResolution{Status: TriageStatusBound, SchemaVersion: declaration.SchemaVersion, Owner: owner, Reason: strings.TrimSpace(validation.Reason), Provenance: provenance}
	case TriageStatusUnbound:
		reason := strings.TrimSpace(validation.Reason)
		if reason == "" {
			reason = "owner-side validation rejected the declared binding"
		}
		return TriageResolution{Status: TriageStatusUnbound, SchemaVersion: declaration.SchemaVersion, Owner: owner, Reason: reason, Provenance: provenance}
	default:
		reason := strings.TrimSpace(validation.Reason)
		if reason == "" {
			reason = "owner-side validation is unavailable or inconclusive"
		}
		return TriageResolution{Status: TriageStatusUnknown, SchemaVersion: declaration.SchemaVersion, Owner: owner, Reason: reason, Provenance: provenance}
	}
}

func emptyTriageOwner(owner *TriageOwner) bool {
	return owner == nil || (strings.TrimSpace(owner.SkillID) == "" && strings.TrimSpace(owner.MemberRef) == "" && strings.TrimSpace(owner.ProfileKey) == "" && strings.TrimSpace(owner.RoleRef) == "")
}

func cloneTriageOwner(owner *TriageOwner) *TriageOwner {
	if owner == nil {
		return nil
	}
	copy := *owner
	return &copy
}

func mergeTriage(left, right TriageResolution) TriageResolution {
	ownersEqual := left.Owner == nil && right.Owner == nil || left.Owner != nil && right.Owner != nil && *left.Owner == *right.Owner
	if left.Status == right.Status && left.SchemaVersion == right.SchemaVersion && left.Reason == right.Reason && left.Provenance == right.Provenance && ownersEqual {
		return left
	}
	return TriageResolution{
		Status:     TriageStatusUnknown,
		Reason:     "duplicate stable finding has conflicting triage evidence",
		Provenance: TriageProvenance{Source: "conflicting finding evidence", FindingCode: left.Provenance.FindingCode},
	}
}

// FilterFindingsByTriageStatus is the plan's query primitive. It leaves source
// snapshots untouched and returns copies so callers can safely shape a view.
func FilterFindingsByTriageStatus(findings []Finding, status string) ([]Finding, error) {
	status = strings.TrimSpace(strings.ToLower(status))
	if status == "" {
		return append([]Finding(nil), findings...), nil
	}
	if status != TriageStatusBound && status != TriageStatusUnbound && status != TriageStatusUnknown {
		return nil, fmt.Errorf("unsupported triage status %q", status)
	}
	out := make([]Finding, 0, len(findings))
	for _, finding := range findings {
		if finding.Triage.Status == status {
			out = append(out, finding)
		}
	}
	return out, nil
}

// FilterPlanByTriageStatus returns an API view without changing stored job or
// source evidence. Bundle membership is projected to the selected findings.
func FilterPlanByTriageStatus(plan Plan, status string) (Plan, error) {
	findings, err := FilterFindingsByTriageStatus(plan.Findings, status)
	if err != nil {
		return Plan{}, err
	}
	if strings.TrimSpace(status) == "" {
		return plan, nil
	}
	view := plan
	view.Findings = findings
	selected := make(map[string]struct{}, len(findings))
	for _, finding := range findings {
		selected[finding.StableID] = struct{}{}
	}
	view.Bundles = make([]Bundle, 0, len(plan.Bundles))
	for _, bundle := range plan.Bundles {
		filtered := bundle
		filtered.FindingIDs = make([]string, 0, len(bundle.FindingIDs))
		for _, id := range bundle.FindingIDs {
			if _, ok := selected[id]; ok {
				filtered.FindingIDs = append(filtered.FindingIDs, id)
			}
		}
		if len(filtered.FindingIDs) > 0 {
			view.Bundles = append(view.Bundles, filtered)
		}
	}
	return view, nil
}
