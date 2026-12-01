package gates

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"react-component-library/internal/librarywalk"
)

// Evidence kinds loadStoryEvidence can judge.
const (
	evidenceConsole     = "console"
	evidencePerformance = "performance"
)

// loadStoryEvidence judges what the current component-test report of each live
// version measured of its stories' declared behavior: console errors and mount
// performance. The report comes through Scope.StoryMeasurements, so "current" is
// the one rule the component-test service applies everywhere (its identity folds
// the source revision, the story and the harness), never a second reading of the
// report store, and a version with no current report is simply unmeasured.
func loadStoryEvidence(scope Scope, kinds ...string) (Result, error) {
	root := scope.Root
	if scope.StoryMeasurements == nil {
		return Result{}, nil
	}
	judged := map[string]bool{}
	for _, kind := range kinds {
		judged[kind] = true
	}
	assetIDs, err := libraryAssetIDs(root)
	if err != nil {
		return Result{}, err
	}
	liveVersions, err := libraryLiveVersions(root)
	if err != nil {
		return Result{}, err
	}
	assets, err := loadAssets(scope)
	if err != nil {
		return Result{}, err
	}
	byID := map[string]assetDoc{}
	for _, asset := range assets {
		byID[asset.Asset.ID] = asset
	}
	storyPaths, err := librarywalk.Glob(filepath.Join(root, "scenarios", "react-component-library", "library", "*", "*", "versions", "*", "story.json"))
	if err != nil {
		return Result{}, err
	}
	storyPathByAsset := map[string]string{}
	result := Result{}
	for _, storyPath := range storyPaths {
		storyPathByAsset[implementationName(storyPath)] = storyPath
		if len(scope.Assets) == 0 || scopeReportsAsset(scope, implementationName(storyPath)) {
			result.Inspected++
		}
	}
	libraryIDs := make([]string, 0, len(assetIDs))
	for libraryID := range assetIDs {
		libraryIDs = append(libraryIDs, libraryID)
	}
	sort.Strings(libraryIDs)
	for _, libraryID := range libraryIDs {
		assetID, live := assetIDs[libraryID], liveVersions[libraryID]
		if live == "" || (len(scope.Assets) > 0 && !scopeReportsAsset(scope, assetID)) {
			continue
		}
		measured, err := storyMeasurements(scope, libraryID, live)
		if err != nil {
			return Result{}, err
		}
		subjects := make([]string, 0, len(measured))
		for subject := range measured {
			subjects = append(subjects, subject)
		}
		sort.Strings(subjects)
		for _, subject := range subjects {
			reading := measured[subject]
			if (judged[evidenceConsole] && reading.Console != nil) || (judged[evidencePerformance] && reading.Mount != nil) {
				result.InspectedAssets = appendUnique(result.InspectedAssets, assetID)
			}
			if judged[evidenceConsole] && reading.Console != nil && len(reading.Console.Errors) > 0 {
				result.Findings = append(result.Findings, Finding{Code: "catalog.console_clean", AssetID: assetID, Message: fmt.Sprintf("story %q emitted console/page/request errors", subject), Remediation: "Fix the React warning, uncaught page error, or failed request before treating the story as clean."})
			}
			if judged[evidencePerformance] && reading.Mount != nil && !isAggregateSubject(subject) {
				result.Findings = append(result.Findings, mountFindings(root, assetID, subject, storyPathByAsset[assetID], *reading.Mount, byID[assetID])...)
			}
		}
	}
	// An asset with stories but no current reading of the judged kind was not
	// measured. It is neither clean nor failing; saying so keeps the absence of a
	// report from reading as a pass.
	measured := map[string]bool{}
	for _, assetID := range result.InspectedAssets {
		measured[assetID] = true
	}
	storyAssets := make([]string, 0, len(storyPathByAsset))
	for assetID := range storyPathByAsset {
		storyAssets = append(storyAssets, assetID)
	}
	sort.Strings(storyAssets)
	for _, assetID := range storyAssets {
		if !measured[assetID] && (len(scope.Assets) == 0 || scopeReportsAsset(scope, assetID)) {
			result.UnmeasuredAssets = append(result.UnmeasuredAssets, assetID)
		}
	}
	if len(measured) == 0 && len(result.UnmeasuredAssets) > 0 {
		result.Status = "unmeasured"
	}
	return result, nil
}

// mountFindings judges one story's mount reading: it must have drawn something,
// and drawn it within the asset's mount budget.
func mountFindings(root, assetID, subject, storyPath string, mount MountReading, asset assetDoc) []Finding {
	// A specimen that renders nothing produces evidence for every stage and
	// passes all of them, because each stage asks whether evidence exists rather
	// than whether it shows a component. Population is checked first: none of
	// the measurements below mean anything about an empty page.
	if mount.Commits == 0 || mount.Nodes == 0 {
		return []Finding{{
			Code:        "catalog.story_rendered",
			AssetID:     assetID,
			File:        repoRel(root, storyPath),
			Message:     fmt.Sprintf("story %q rendered no DOM (commits %d, nodes %d)", subject, mount.Commits, mount.Nodes),
			Remediation: "The story specimen must render the component. A story.tsx that returns null, or a contract whose only expectation is that body is visible, passes every stage against a blank page: the evidence is captured, parsed and green, and shows nothing. Mount the component with representative props and assert something that would break if it regressed.",
			DocsRef:     "docs/internal/TESTING.md",
		}}
	}
	budget := defaultMountBudget(asset.Asset.Kind)
	if asset.Budgets.MountMS > 0 {
		budget = asset.Budgets.MountMS
	}
	if mount.MountMS > budget {
		return []Finding{{Code: "catalog.performance_budget", AssetID: assetID, File: repoRel(root, storyPath), Message: fmt.Sprintf("story %q mountMs %.2f exceeds budget %.2f", subject, mount.MountMS, budget), Remediation: "Reduce mount work or raise the explicit budget with evidence."}}
	}
	return nil
}

func unmeasuredStoryGate(scope Scope) Result {
	result, _ := UnmeasuredGate(scope.Root)
	if len(scope.Assets) > 0 {
		assets, err := loadLibraryAssets(scope)
		if err == nil {
			result.Inspected = 0
			for _, asset := range assets {
				if scopeReportsAsset(scope, asset.Asset.ID) {
					result.Inspected++
				}
			}
		}
	}
	return result
}

// isAggregateSubject reports whether a story subject is a roll-up rather than one
// rendered specimen. Review sheets carry zero measurements by construction, so a
// population check must not read them as an empty render.
func isAggregateSubject(subject string) bool {
	return strings.HasPrefix(subject, "review-sheet:")
}

func defaultMountBudget(kind string) float64 {
	switch kind {
	case "primitive":
		return 8
	case "page-template":
		return 50
	default:
		return 16
	}
}

// libraryLiveVersions maps each library id to the version its manifest declares live.
func libraryLiveVersions(root string) (map[string]string, error) {
	result := map[string]string{}
	for _, kind := range librarywalk.AssetKinds {
		paths, err := librarywalk.Glob(filepath.Join(root, "scenarios", "react-component-library", "library", kind, "*", "component.json"))
		if err != nil {
			return nil, err
		}
		for _, path := range paths {
			var manifest struct {
				LibraryID string `json:"libraryId"`
				Latest    string `json:"latest"`
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return nil, err
			}
			if err := json.Unmarshal(data, &manifest); err != nil {
				return nil, err
			}
			if manifest.LibraryID != "" && manifest.Latest != "" {
				result[manifest.LibraryID] = manifest.Latest
			}
		}
	}
	return result, nil
}

func libraryAssetIDs(root string) (map[string]string, error) {
	result := map[string]string{}
	for _, kind := range librarywalk.AssetKinds {
		paths, err := librarywalk.Glob(filepath.Join(root, "scenarios", "react-component-library", "library", kind, "*", "component.json"))
		if err != nil {
			return nil, err
		}
		for _, path := range paths {
			var manifest struct {
				LibraryID string `json:"libraryId"`
				CatalogID string `json:"catalogId"`
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return nil, err
			}
			if err := json.Unmarshal(data, &manifest); err != nil {
				return nil, err
			}
			if manifest.LibraryID != "" && manifest.CatalogID != "" {
				result[manifest.LibraryID] = manifest.CatalogID
			}
		}
	}
	return result, nil
}
