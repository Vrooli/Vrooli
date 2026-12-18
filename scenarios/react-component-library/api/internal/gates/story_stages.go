package gates

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
)

// findingStage is how a story-gate finding is held to account across a version's
// life. Every stricter rule enters through one of these, so there is one place
// that says what blocks where.
type findingStage int

const (
	// stageDraft blocks on an open draft, where the worker can still change the
	// fixture, and is informational on a released version, where it is the
	// worklist for the next version.
	stageDraft findingStage = iota + 1
	// stageDebt blocks on an open draft and on a released version, unless
	// library/story-gate-debt.json lists the finding for that exact version.
	stageDebt
)

// storyFindingStage declares the stage of one finding code and the gate that
// raises it. A code with no entry is never staged: it blocks wherever it is
// raised (a parse-level fault, a refuted `inert` claim).
type storyFindingStage struct {
	Gate  string
	Stage findingStage
}

var storyFindingStages = map[string]storyFindingStage{
	"catalog.story_coverage_missing":       {"story-coverage", stageDebt},
	"catalog.story_arg_unknown":            {"story-coverage", stageDebt},
	"catalog.story_waiver_vague":           {"story-coverage", stageDebt},
	"catalog.story_waiver_duplicated":      {"story-coverage", stageDebt},
	"catalog.story_waiver_reachable":       {"story-coverage", stageDebt},
	"catalog.story_props_underived":        {"story-coverage", stageDebt},
	"catalog.story_boundary_is_axis_value": {"story-coverage", stageDebt},
	"catalog.args_fields_hand_authored":    {"story-args-fields", stageDebt},
	"catalog.story_sibling_duplicate":      {"story-distinctness", stageDebt},
	"catalog.story_anatomy_duplicate":      {"story-grammar", stageDebt},
	"catalog.raw_tone_text":                {"raw-tone-text", stageDebt},

	"catalog.story_coverage_unverified": {"story-coverage", stageDraft},
	"catalog.story_alias_unverified":    {"story-coverage", stageDraft},
	"catalog.story_dom_twin":            {"story-distinctness", stageDraft},
	"catalog.story_inert_unverified":    {"story-distinctness", stageDraft},
	"catalog.story_host_invalid":        {"story-grammar", stageDraft},
	"catalog.story_self_measuring":      {"story-grammar", stageDraft},
	"catalog.story_context_measured":    {"story-grammar", stageDraft},
	"catalog.story_contract_invalid":    {"story-grammar", stageDraft},
	"catalog.story_asset_unclassified":  {"story-grammar", stageDraft},
}

// stageCodes lists the debt-staged finding codes a gate raises.
func stageCodes(gate string) []string {
	var codes []string
	for code, stage := range storyFindingStages {
		if stage.Gate == gate && stage.Stage == stageDebt {
			codes = append(codes, code)
		}
	}
	sort.Strings(codes)
	return codes
}

// findingStager places findings into a gate's Result by the stage table. debt is
// the routed-debt list for stageDebt codes; nil means none is routed.
type findingStager struct {
	result *Result
	debt   *storyGateDebt
}

// place files one finding. key is the finding's stable identity within the asset
// (see story-gate-debt.json); a stageDraft code ignores it.
func (s findingStager) place(storyPath string, finding Finding, key string) {
	stage := storyFindingStages[finding.Code].Stage
	switch {
	case stage == 0 || isOpenDraft(storyPath):
		s.result.Findings = append(s.result.Findings, finding)
	case stage == stageDraft:
		s.result.InformationalFindings = append(s.result.InformationalFindings, finding)
	case s.debt.covers(finding.Code, finding.AssetID, key, filepath.Base(filepath.Dir(storyPath))):
		finding.Message = "routed debt: " + finding.Message
		s.result.InformationalFindings = append(s.result.InformationalFindings, finding)
	default:
		s.result.Findings = append(s.result.Findings, finding)
	}
}

// placeAll files keyless findings (stageDraft codes, or codes that block).
func (s findingStager) placeAll(storyPath string, findings []Finding) {
	for _, finding := range findings {
		s.place(storyPath, finding, "")
	}
}

// debtCodes is the set of codes whose findings the debt list may carry.
func debtCodes() []string {
	var codes []string
	for code, stage := range storyFindingStages {
		if stage.Stage == stageDebt {
			codes = append(codes, code)
		}
	}
	slices.Sort(codes)
	return codes
}

// debtGates lists the gates that raise a debt-staged code: the gates whose
// findings story-gate-debt.json may carry, and so the ones a prune must run.
func debtGates() []string {
	var gates []string
	for _, code := range debtCodes() {
		if gate := storyFindingStages[code].Gate; !slices.Contains(gates, gate) {
			gates = append(gates, gate)
		}
	}
	slices.Sort(gates)
	return gates
}

// runDebtGates runs every debt gate under scope, so each sees the debt list the
// scope carries and records which entries it matched.
func runDebtGates(scope Scope) (map[string]Result, error) {
	results := map[string]Result{}
	for _, id := range debtGates() {
		definition, registered := Lookup(id)
		if !registered {
			return nil, fmt.Errorf("debt gate %q is not registered", id)
		}
		result, err := definition.Run(context.Background(), scope)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", id, err)
		}
		results[id] = result
	}
	return results, nil
}
