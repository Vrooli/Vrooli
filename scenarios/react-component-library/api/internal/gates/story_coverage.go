package gates

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"react-component-library/internal/components"
)

// ValidateStoryCoverage requires a story for every state the component's
// public props say it can render, in the versions that can still change (the
// latest release and the open draft). Each requirement names the prop that
// derived it, is satisfied only by a story whose render backs the claim it makes,
// and can be waived with the contract's explicit notApplicable reason.
func ValidateStoryCoverage(scope Scope) (Result, error) {
	targets, err := authoredStoryVersions(scope)
	if err != nil {
		return Result{}, err
	}
	surfaces, err := derivePropSurfaces(scope, targets)
	if err != nil {
		return Result{}, err
	}
	debt, err := scope.storyDebt()
	if err != nil {
		return Result{}, err
	}
	result := Result{}
	measured := map[string]bool{}
	for _, target := range targets {
		measured[target.AssetID] = true
		versionResult, err := storyCoverageOfVersion(scope, target.AssetID, target.VersionDir, surfaces[target.VersionDir], debt)
		if err != nil {
			return Result{}, err
		}
		result.Inspected += versionResult.Inspected
		result.Findings = append(result.Findings, versionResult.Findings...)
		result.InformationalFindings = append(result.InformationalFindings, versionResult.InformationalFindings...)
	}
	result.InformationalFindings = append(result.InformationalFindings, debt.staleFindings("story-coverage", func(asset string) bool { return measured[asset] })...)
	return nonEmpty(result, "story-coverage"), nil
}

// storyCoverageOfVersion measures one version directory; a version without a
// valid story contract is counted as read but not measured.
func storyCoverageOfVersion(scope Scope, assetID, versionDir string, surface components.PropSurface, debt *storyGateDebt) (Result, error) {
	root := scope.Root
	storyPath := filepath.Join(versionDir, "story.json")
	storyData, err := os.ReadFile(storyPath)
	if os.IsNotExist(err) {
		return Result{}, nil
	}
	if err != nil {
		return Result{}, err
	}
	contract, diagnostics := components.ParseStoryContract(storyData)
	if contract == nil || len(components.StoryContractErrors(diagnostics)) > 0 {
		// The version was read; its invalid contract is story-grammar's one
		// finding (catalog.story_contract_invalid), not a reason to call the gate
		// broken or to measure what cannot be parsed.
		return Result{Inspected: 1}, nil
	}
	result := Result{Inspected: 1}
	stage := findingStager{result: &result, debt: debt}
	analysis, err := storyRenderAnalysis(storyPath, contract, surface)
	if err != nil {
		result.Findings = append(result.Findings, unresolvableStoryFinding(root, storyPath, assetID, err))
		return result, nil
	}
	version := filepath.Base(versionDir)
	for _, underived := range propSurfaceFindings(root, storyPath, assetID, version, surface) {
		stage.place(storyPath, underived, "props")
	}
	measurements, err := storyMeasurements(scope, libraryIDOfVersion(versionDir), version)
	if err != nil {
		return Result{}, err
	}
	evidence := storyEvidence{stories: contract.Stories, renders: analysis, drawnHashes: drawnHashesOf(measurements), aliasReadings: aliasReadingsOf(measurements), measured: len(measurements) > 0}
	requirements := deriveStoryRequirements(surface, contract.AliasTargets())
	// A specimen's `covers` counts for an option only when the specimen draws it
	// (components.StoryCoverageGaps corroborates it against story.tsx, as the
	// draft-publish preflight does).
	gaps, gapsErr := components.StoryCoverageGaps(contract, surface, analysis, filepath.Dir(storyPath))
	if gapsErr != nil {
		return Result{}, gapsErr
	}
	for _, finding := range requirementFindings(root, storyPath, assetID, version, contract, requirements, evidence, gaps) {
		stage.place(storyPath, finding.Finding, finding.Key)
	}
	for _, unknown := range unknownArgFindings(root, storyPath, assetID, version, surface, contract, evidence) {
		stage.place(storyPath, unknown.Finding, unknown.Key)
	}
	waivers := waiverFindings(root, storyPath, assetID, contract, requirements, evidence)
	for _, blocking := range waivers.Blocking {
		stage.place(storyPath, blocking.Finding, blocking.Key)
	}
	result.InformationalFindings = append(result.InformationalFindings, waivers.Informational...)
	aliases := aliasFindings(root, storyPath, assetID, contract, surface, evidence)
	for _, blocking := range aliases.Blocking {
		stage.place(storyPath, blocking.Finding, blocking.Key)
	}
	for _, unverified := range aliases.Unverified {
		stage.place(storyPath, unverified.Finding, unverified.Key)
	}
	result.InformationalFindings = append(result.InformationalFindings, aliases.Informational...)
	result.InformationalFindings = append(result.InformationalFindings, nestedEnumFindings(root, storyPath, assetID, version, surface, evidence)...)
	for _, boundary := range boundaryAxisFindings(root, storyPath, assetID, contract, surface.StoryFields()) {
		stage.place(storyPath, boundary.Finding, boundary.Key)
	}
	return result, nil
}

func boundaryAxisFindings(root, storyPath, assetID string, contract *components.StoryContract, fields []components.StoryField) []keyedFinding {
	enums := map[string]bool{}
	for _, field := range fields {
		if field.Kind == components.StoryFieldEnum {
			enums[field.Path] = true
		}
	}
	if len(enums) == 0 {
		return nil
	}
	var findings []keyedFinding
	for _, story := range contract.Stories {
		// A boundary that names a derived state it renders (a `loading` story
		// whose only arg is `status: "loading"`), or interacts, is a condition, not
		// an axis value.
		if strings.ToLower(story.Role) != "boundary" || storyGrammarBoundaryHasExplicitState(story) ||
			slices.ContainsFunc(components.StoryDerivedStates, func(state string) bool { return storyNamesState(story, state) }) {
			continue
		}
		var args map[string]json.RawMessage
		if json.Unmarshal(story.Args, &args) != nil || len(args) == 0 {
			continue
		}
		allEnum := true
		for path := range args {
			if !enums[path] {
				allEnum = false
				break
			}
		}
		if !allEnum {
			continue
		}
		findings = append(findings, keyedFinding{Key: "boundary:" + story.ID, Finding: Finding{Code: "catalog.story_boundary_is_axis_value", AssetID: assetID, File: repoRel(root, storyPath), Message: fmt.Sprintf("boundary story %q only sets enum field values", story.ID), Remediation: "Convert this story to an axis story, or add a non-enum condition that makes it a boundary state.", DocsRef: "docs/concepts/STORY-CONTRACT.md#story-roles"}})
	}
	return findings
}

// openSetNames says in a finding what kind of vocabulary an open enum is.
var openSetNames = map[string]string{
	"open-string":  "prop that takes any string",
	"css-keywords": "CSS property value",
	"registry-key": "registry key",
}

// optionList renders enum options for a finding message.
func optionList(options []string) string {
	quoted := make([]string, len(options))
	for i, option := range options {
		quoted[i] = fmt.Sprintf("%q", option)
	}
	if len(quoted) == 1 {
		return "option " + quoted[0]
	}
	return "options " + strings.Join(quoted, ", ")
}

// requirementFindings reports every requirement the contract does not meet: a
// state with no story that renders it, an axis with no story, an enum option no
// story draws. gaps are the enum options components.StoryCoverageGaps found.
func requirementFindings(root, storyPath, assetID, version string, contract *components.StoryContract, requirements []storyRequirement, evidence storyEvidence, gaps []components.StoryCoverageGap) []keyedFinding {
	optionGaps := map[string][]string{}
	openGaps := map[string]bool{}
	for _, gap := range gaps {
		optionGaps[gap.Path] = append(optionGaps[gap.Path], gap.Value)
		openGaps[gap.Path] = openGaps[gap.Path] || gap.Open
	}
	satisfied := assignStories(requirements, evidence)
	trusting := evidence
	trusting.trustUnmeasured = true
	trusted := assignStories(requirements, trusting)
	var findings []keyedFinding
	for index, requirement := range requirements {
		_, met := satisfied[index]
		unrendered := optionGaps[requirement.State]
		if requirement.Kind != requireAxis {
			unrendered = nil
		}
		if requirement.OpenSet != "" {
			// An open set needs one rendered option, wherever the story that renders
			// it sits; with none, the gap is the finding.
			met = len(unrendered) == 0
		}
		if (met && len(unrendered) == 0) || requirement.waivedBy(contract.NotApplicable) {
			continue
		}
		finding := Finding{Code: "catalog.story_coverage_missing", AssetID: assetID, File: repoRel(root, storyPath), DocsRef: "docs/concepts/STORY-CONTRACT.md#coverage"}
		message := fmt.Sprintf("%s: %s; %s", version, requirement.missing(), requirement.triggerText())
		finding.Remediation = requirement.remediation()
		_, claimed := trusted[index]
		switch {
		case met:
			message = fmt.Sprintf("%s: no story renders %s of prop %q; %s", version, optionList(unrendered), requirement.State, requirement.triggerText())
		case claimed && len(unrendered) == 0:
			finding.Code = "catalog.story_coverage_unverified"
			message = fmt.Sprintf("%s: story %q claims the %q state through an input other than args, but no current component test measured what it draws, so the claim cannot be confirmed", version, trusted[index], requirement.State)
			finding.Remediation = "Run the component tests so the harness measures what the story draws; the claim counts when it draws something different from the anatomy. If it draws the same, the story is padding: set the state through a prop or delete it."
		case len(unrendered) > 0:
			message += fmt.Sprintf("; no story renders %s", optionList(unrendered))
		}
		if openGaps[requirement.State] && requirement.OpenSet != "" {
			message = fmt.Sprintf("%s: no story renders any option of prop %q, a %s whose options are a vocabulary, not designs; %s", version, requirement.State, openSetNames[requirement.OpenSet], requirement.triggerText())
			finding.Remediation = fmt.Sprintf("Add one story whose args set %q to any option (for example %q); the other options need no story.", requirement.State, unrendered[0])
		} else if len(unrendered) > 0 {
			finding.Remediation = "Add a story whose args set the prop to each missing option (or one axis story with a specimen that renders them all and lists them in covers). If the component draws an option exactly like another, declare it in the contract's `aliases` with the reason instead of adding a story."
		}
		if finding.Code == "catalog.story_coverage_missing" {
			if consumed := requirement.candidates(evidence); len(consumed) > 0 {
				message += fmt.Sprintf("; story %q could meet it but already counts for another state, and one story counts toward one state", consumed[0])
			}
			for _, story := range evidence.stories {
				if differs, measured := evidence.drawsDifferently(story); requirement.claims(story) && measured && !differs {
					message += fmt.Sprintf("; story %q names it but the component test measured it drawing the same thing as the anatomy", story.ID)
				}
			}
			if duplicate := requirement.satisfiedByDuplicate(evidence); duplicate != "" {
				message += fmt.Sprintf("; story %q names it but renders exactly what story %q renders, so it does not count", duplicate, evidence.renders.DuplicateOf(duplicate))
			}
		}
		finding.Message = message
		findings = append(findings, keyedFinding{Key: requirement.key(), Finding: finding})
	}
	return findings
}
