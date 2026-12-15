package gates

import (
	"fmt"
	"os"
	"path/filepath"

	"react-component-library/internal/components"
	"react-component-library/internal/librarywalk"
)

// ValidateStoryDistinctness reports stories that render the same thing as a
// sibling. Identity is the render (composition, args, environment, the
// interactions that change the render, API state, route, geometry), so a
// duplicate cannot evade the gate by asserting something different or by
// renaming a specimen export. It checks
// the versions that can still change: the latest release and the open draft.
func ValidateStoryDistinctness(scope Scope) (Result, error) {
	root := scope.Root
	paths, err := librarywalk.Glob(filepath.Join(root, "scenarios", "react-component-library", "library", "*", "*", "versions", "*", "story.json"))
	if err != nil {
		return Result{}, err
	}
	type measured struct {
		path     string
		assetID  string
		contract *components.StoryContract
	}
	debt, err := scope.storyDebt()
	if err != nil {
		return Result{}, err
	}
	var versions []measured
	var targets []storyVersion
	inspected := map[string]bool{}
	result := Result{}
	stage := findingStager{result: &result, debt: debt}
	for _, path := range paths {
		if isRetiredLibraryPath(path) || !isAuthoredVersion(path) || !versionInScope(scope, filepath.Dir(path)) {
			continue
		}
		assetID := implementationName(path)
		if !scopeReportsAsset(scope, assetID) {
			continue
		}
		result.Inspected++
		inspected[assetID] = true
		raw, readErr := os.ReadFile(path)
		if readErr != nil {
			return Result{}, readErr
		}
		contract, diagnostics := components.ParseStoryContract(raw)
		if contract == nil || len(components.StoryContractErrors(diagnostics)) > 0 || len(contract.Stories) < 2 {
			continue
		}
		versions = append(versions, measured{path: path, assetID: assetID, contract: contract})
		targets = append(targets, storyVersion{AssetID: assetID, VersionDir: filepath.Dir(path)})
	}
	surfaces, err := derivePropSurfaces(scope, targets)
	if err != nil {
		return Result{}, err
	}
	for _, entry := range versions {
		path, assetID, contract := entry.path, entry.assetID, entry.contract
		version := filepath.Base(filepath.Dir(path))
		analysis, err := storyRenderAnalysis(path, contract, surfaces[filepath.Dir(path)])
		if err != nil {
			result.Findings = append(result.Findings, unresolvableStoryFinding(root, path, assetID, err))
			continue
		}
		for _, story := range contract.Stories {
			survivor := analysis.DuplicateOf(story.ID)
			if survivor == "" {
				continue
			}
			stage.place(path, Finding{
				Code: "catalog.story_sibling_duplicate", AssetID: assetID, File: repoRel(root, path),
				Message:     fmt.Sprintf("%s: story %q renders exactly what story %q renders (same composition, args, environment, and interactions)", version, story.ID, survivor),
				Remediation: fmt.Sprintf("Delete story %q, or change its args or composition so it renders a different condition. If it claimed a state the component cannot render, waive that state with notApplicable and a reason.", story.ID),
				DocsRef:     "docs/concepts/STORY-CONTRACT.md#distinctness",
			}, "sibling:"+story.ID)
		}
		hashes, err := storyDrawnHashes(scope, libraryIDOfVersion(filepath.Dir(path)), version)
		if err != nil {
			return Result{}, err
		}
		twins, contradicted, declared := domTwinFindings(root, path, assetID, contract, analysis, hashes)
		result.Findings = append(result.Findings, contradicted...)
		stage.placeAll(path, twins)
		result.InformationalFindings = append(result.InformationalFindings, declared...)
	}
	result.InformationalFindings = append(result.InformationalFindings, debt.staleFindings("story-distinctness", func(asset string) bool { return inspected[asset] })...)
	return nonEmpty(result, "story-distinctness"), nil
}

// unresolvableStoryFinding reports a contract whose story args cannot resolve
// into props, so no render can be compared or measured.
func unresolvableStoryFinding(root, storyPath, assetID string, cause error) Finding {
	return Finding{
		Code: "catalog.story_args_unresolvable", AssetID: assetID, File: repoRel(root, storyPath),
		Message:     fmt.Sprintf("%s: story args cannot be resolved into a render: %v", filepath.Base(filepath.Dir(storyPath)), cause),
		Remediation: "Fix the story args or the field defaults they combine with so every story resolves to valid props.",
		DocsRef:     "docs/concepts/STORY-CONTRACT.md#distinctness",
	}
}
