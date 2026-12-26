package gates

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"react-component-library/internal/librarywalk"

	"react-component-library/internal/components"
)

func ValidateStoryGrammar(scope Scope) (Result, error) {
	root := scope.Root
	// Whether an asset is renderable is one answer shared with story-coverage:
	// the catalog's kind for the asset (storyAssetKinds), loaded for the whole
	// catalog before the caller's asset scope is applied, since a library id
	// and its catalog id (react-component-library:Badge vs primitives.badge)
	// name the same asset.
	kinds, err := loadStoryAssetKinds(root)
	if err != nil {
		return Result{}, err
	}
	paths, err := librarywalk.Glob(filepath.Join(root, "scenarios", "react-component-library", "library", "*", "*", "versions", "*", "story.json"))
	if err != nil {
		return Result{}, err
	}
	debt, err := scope.storyDebt()
	if err != nil {
		return Result{}, err
	}
	result := Result{}
	stage := findingStager{result: &result, debt: debt}
	measured := map[string]bool{}
	for _, path := range paths {
		if isRetiredLibraryPath(path) {
			continue
		}
		assetID := implementationName(path)
		if !scopeReportsAsset(scope, assetID) {
			continue
		}
		if !versionInScope(scope, filepath.Dir(path)) {
			continue
		}
		retired, err := isRetiredVersion(path)
		if err != nil {
			return Result{}, err
		}
		if retired {
			continue
		}
		result.Inspected++
		measured[assetID] = true
		raw, readErr := os.ReadFile(path)
		if readErr != nil {
			return Result{}, readErr
		}
		contract, diagnostics := components.ParseStoryContract(raw)
		for _, diagnostic := range components.StoryContractErrors(diagnostics) {
			if diagnostic.Rule != "raw_node_tag_name" {
				continue
			}
			result.Findings = append(result.Findings, Finding{
				Code: "catalog.raw_node_tag_name", AssetID: implementationName(path), File: repoRel(root, path),
				Message: diagnostic.Detail, Remediation: "Replace the tag-name $text value with a $node and meaningful children, or move the React composition into story.tsx.", DocsRef: "docs/guides/asset-preview-composition.md",
			})
		}
		// raw_node_tag_name above guards every version, since a version that
		// carries it cannot be previewed. The authoring rules below and the
		// advisory relays apply only to the versions that can still change:
		// a finding on an immutable release can only be fixed by a new version.
		if !isAuthoredVersion(path) {
			continue
		}
		stage.placeAll(path, contractInvalidFindings(root, path, assetID, diagnostics))
		if contract == nil {
			continue
		}
		result.InformationalFindings = append(result.InformationalFindings, storyDeprecationFindings(root, path, assetID, diagnostics)...)
		if contract.Kind == components.StoryKindComponent {
			result.InformationalFindings = append(result.InformationalFindings, storyContextWrapperFindings(root, path, assetID, contract)...)
		}
		measured, err := storyMeasurements(scope, libraryIDOfVersion(filepath.Dir(path)), filepath.Base(filepath.Dir(path)))
		if err != nil {
			return Result{}, err
		}
		stage.placeAll(path, storyContextMeasuredFindings(root, path, assetID, contract, measured))
		stage.placeAll(path, storyHostFindings(root, path, assetID, contract))
		if contract.Kind == components.StoryKindComponent {
			stage.placeAll(path, storySelfMeasureFindings(root, path, assetID, contract))
		}
		manifest, manifestOK := readStoryManifest(filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(path))), "component.json"))
		kind := kinds.kindOf(manifest)
		if kind == "" && manifestOK && !manifest.Supplemental {
			stage.placeAll(path, unclassifiedAssetFindings(root, path, assetID))
		}
		if !renderableStoryAssetKind(kind) {
			continue
		}
		// Routed, not blocking: 84 assets were authored before this rule. It moves to
		// stageRule (blocking on open drafts) once the batch workers have cleared them.
		result.InformationalFindings = append(result.InformationalFindings, inheritedExpectationFindings(root, path, assetID, contract)...)
		// "No anatomy" is a coverage requirement (story-coverage owns what a
		// renderable asset must show); only the structural "more than one" is a
		// grammar rule.
		if anatomies := storiesWithRole(contract, "anatomy"); len(anatomies) > 1 {
			stage.place(path, Finding{
				Code: "catalog.story_anatomy_duplicate", AssetID: assetID, File: repoRel(root, path),
				Message:     fmt.Sprintf("%s: contract has %d anatomy frames (%s); exactly one is allowed", filepath.Base(filepath.Dir(path)), len(anatomies), strings.Join(anatomies, ", ")),
				Remediation: "Keep one default rendered story as role=anatomy; make the others boundary or axis stories with their own state.",
				DocsRef:     "docs/concepts/STORY-CONTRACT.md#story-roles",
			}, "anatomy")
		}
		for _, story := range contract.Stories {
			if storyNeedsExpectation(story) {
				result.Findings = append(result.Findings, Finding{
					Code: "catalog.story_tautological_expectation", AssetID: assetID, File: repoRel(root, path),
					Message:     fmt.Sprintf("story %q declares no expectation", story.ID),
					Remediation: fmt.Sprintf("Asset %s must assert something the component itself renders; add a role, text, attribute, count, or layout expectation.", assetID),
					DocsRef:     "docs/concepts/STORY-CONTRACT.md#story-roles",
				})
			}
			for expectationIndex, expectation := range story.Expect {
				selector := strings.TrimSpace(expectation.Selector)
				if (expectation.Kind == "visible" || expectation.Kind == "exists") && (selector == "body" || selector == "html" || selector == ":root") {
					result.Findings = append(result.Findings, Finding{
						Code: "catalog.story_tautological_expectation", AssetID: assetID, File: repoRel(root, path),
						Message:     fmt.Sprintf("story %q expectation %d selects %q, which is visible in every document", story.ID, expectationIndex, selector),
						Remediation: fmt.Sprintf("Asset %s must assert something the component itself renders; replace %q with a component-owned selector, role, or text.", assetID, selector),
						DocsRef:     "docs/concepts/STORY-CONTRACT.md#story-roles",
					})
				}
			}
		}
	}
	result.InformationalFindings = append(result.InformationalFindings, debt.staleFindings("story-grammar", func(asset string) bool { return measured[asset] })...)
	return nonEmpty(result, "story-grammar"), nil
}

func storyGrammarBoundaryHasExplicitState(story components.StoryDefinition) bool {
	return len(story.States) > 0 || len(story.Interactions) > 0
}

func storyNeedsExpectation(story components.StoryDefinition) bool {
	return len(story.Expect) == 0 && !story.RendersNothing
}

func scopeReportsAsset(scope Scope, assetID string) bool {
	if len(scope.Assets) == 0 {
		return true
	}
	candidate := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(assetID), "react-component-library:"))
	candidateShort := candidate
	if index := strings.LastIndex(candidateShort, "."); index >= 0 {
		candidateShort = candidateShort[index+1:]
	}
	for _, allowed := range scope.Assets {
		allowed = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(allowed), "react-component-library:"))
		allowedShort := allowed
		if index := strings.LastIndex(allowedShort, "."); index >= 0 {
			allowedShort = allowedShort[index+1:]
		}
		if allowed == candidate || allowedShort == candidate || allowed == candidateShort || allowedShort == candidateShort {
			return true
		}
	}
	return false
}

func storiesWithRole(contract *components.StoryContract, role string) []string {
	var ids []string
	for _, story := range contract.Stories {
		if story.Role == role {
			ids = append(ids, story.ID)
		}
	}
	return ids
}
