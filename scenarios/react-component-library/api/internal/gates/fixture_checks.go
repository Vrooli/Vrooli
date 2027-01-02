package gates

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"

	"react-component-library/internal/components"
	"react-component-library/internal/librarywalk"
)

// fixtureRowKinds are the readings the harness owes every story that rendered,
// apart from the ones at a viewport width.
var fixtureRowKinds = []string{"natural", "stress", "squeeze"}

// fixtureCheckSkipped are the checks of a fixture reading another gate owns: a
// story that never painted its component (`render`) is reported by the declared
// behavior and the population check, and one that wraps the component in page
// chrome (`context`) by story-grammar.
var fixtureCheckSkipped = []string{"render", "context"}

// ValidateFixtureChecks judges what the component test's harness measured of
// each story's fixture on the versions that can still change, the latest
// release and the open draft: contrast, touch size, clipping, containment and
// whole words, at the fixture's natural size, with a long word appended to every
// text, and squeezed in its row. Readings at a viewport width belong to the
// responsive gate, which reads them with the widths it requires.
//
// The report comes through Scope.StoryMeasurements, the one rule for "current"
// the component-test service applies everywhere, and the verdict is the
// harness's own (the Go rollup the draft-publish preflight reads), so the gate
// is a second reader of the same measurement, never a second opinion:
//
//   - a failed check is a finding for its row kind, naming the story, the check
//     and the sample;
//   - a warning is shown and does not drop the rung;
//   - a version with no current report, a story missing its natural, stressed or
//     squeezed reading, or a check the harness did not answer is unmeasured,
//     never a pass.
//
// There is no debt list for it: a debt entry has to be re-derivable from files
// alone, and a measurement is not one. A latest release that fails is a finding
// until a new release passes.
func ValidateFixtureChecks(scope Scope) (Result, error) {
	root := scope.Root
	paths, err := librarywalk.Glob(filepath.Join(root, "scenarios", "react-component-library", "library", "*", "*", "versions", "*", "story.json"))
	if err != nil {
		return Result{}, err
	}
	sort.Strings(paths)
	result := Result{}
	measuredAssets := map[string]bool{}
	unmeasured := map[string]bool{}
	for _, path := range paths {
		if isRetiredLibraryPath(path) || !isAuthoredVersion(path) || !versionInScope(scope, filepath.Dir(path)) {
			continue
		}
		assetID := implementationName(path)
		if !scopeReportsAsset(scope, assetID) {
			continue
		}
		result.Inspected++
		raw, err := os.ReadFile(path)
		if err != nil {
			return Result{}, err
		}
		contract, diagnostics := components.ParseStoryContract(raw)
		if contract == nil || len(components.StoryContractErrors(diagnostics)) > 0 {
			// story-grammar owns an unparseable contract.
			continue
		}
		version := filepath.Base(filepath.Dir(path))
		measurements, err := storyMeasurements(scope, libraryIDOfVersion(filepath.Dir(path)), version)
		if err != nil {
			return Result{}, err
		}
		verdict := judgeFixtureRows(root, path, assetID, version, contract, measurements)
		result.Findings = append(result.Findings, verdict.findings...)
		result.InformationalFindings = append(result.InformationalFindings, verdict.warnings...)
		if len(verdict.unmeasured) > 0 {
			unmeasured[assetID] = true
		}
		if verdict.measured {
			measuredAssets[assetID] = true
			result.InspectedAssets = appendUnique(result.InspectedAssets, assetID)
		}
	}
	for assetID := range unmeasured {
		result.UnmeasuredAssets = append(result.UnmeasuredAssets, assetID)
	}
	sort.Strings(result.UnmeasuredAssets)
	if len(measuredAssets) == 0 && len(result.UnmeasuredAssets) > 0 {
		result.Status = "unmeasured"
	}
	return nonEmpty(result, "fixture-checks"), nil
}

type fixtureRowVerdict struct {
	findings   []Finding
	warnings   []Finding
	unmeasured []string
	measured   bool
}

// judgeFixtureRows judges one version's stories against its measurements.
func judgeFixtureRows(root, storyPath, assetID, version string, contract *components.StoryContract, measurements map[string]StoryMeasurement) fixtureRowVerdict {
	var verdict fixtureRowVerdict
	finding := func(code, story, kind string, check FixtureRowCheck, message, remediation string) Finding {
		return Finding{
			Code: code, AssetID: assetID, File: repoRel(root, storyPath),
			Message:     fmt.Sprintf("%s: story %q, %s reading: %s", version, story, kind, message),
			Remediation: remediation, DocsRef: "docs/concepts/STORY-CONTRACT.md#fixture-checks",
		}
	}
	for _, story := range contract.Stories {
		reading, found := measurements[story.ID]
		if found && reading.Unrendered {
			// It never mounted, so there is nothing to judge: not a pass. The
			// failure itself is the render check's, reported by the component
			// test and refused by asset check and the publish preflight.
			verdict.unmeasured = append(verdict.unmeasured, story.ID+":unrendered")
			continue
		}
		natural := slices.IndexFunc(reading.Rows, func(row FixtureRow) bool { return row.Kind == "natural" }) >= 0
		if !found || !natural {
			verdict.unmeasured = append(verdict.unmeasured, story.ID)
			continue
		}
		verdict.measured = true
		// Every rendered story owes the stressed and the squeezed reading as well
		// as the natural one; a row the report does not carry is a measurement
		// nobody took, whatever the harness usually emits.
		for _, kind := range fixtureRowKinds {
			if !slices.ContainsFunc(reading.Rows, func(row FixtureRow) bool { return row.Kind == kind }) {
				verdict.unmeasured = append(verdict.unmeasured, story.ID+":"+kind+":missing")
			}
		}
		for _, row := range reading.Rows {
			for _, check := range row.Checks {
				if slices.Contains(fixtureCheckSkipped, check.ID) {
					continue
				}
				switch check.Verdict {
				case "fail":
					verdict.findings = append(verdict.findings, finding("catalog.fixture_check_failed", story.ID, row.Kind, check, fmt.Sprintf("%s failed: %s", check.ID, check.Detail), fixtureCheckRemediation(row.Kind, check.ID)))
				case "warn":
					verdict.warnings = append(verdict.warnings, finding("catalog.fixture_check_warning", story.ID, row.Kind, check, fmt.Sprintf("%s: %s", check.ID, check.Detail), "A warning does not drop the rung; fix it when the component is next touched."))
				case "unmeasured":
					verdict.unmeasured = append(verdict.unmeasured, story.ID+":"+row.Kind+":"+check.ID)
				}
			}
		}
	}
	return verdict
}

// fixtureCheckRemediation is the next step for a failed check of a row kind.
func fixtureCheckRemediation(kind, check string) string {
	switch {
	case check == "words":
		return "ordinary text must stay whole when a toolbar, button group or keys bar squeezes the component: do not use overflow-wrap: anywhere or word-break: break-all on labels; use overflow-wrap: break-word, or truncate with an ellipsis, and give the label min-inline-size: min-content or a flex-shrink of 0"
	case kind == "stress":
		return "bad data must not break a component: let a long word wrap with overflow-wrap: break-word (not anywhere, which lets every short label break mid-word when its row is squeezed), truncate with text-overflow: ellipsis, or scroll inside the component, instead of cutting it off or pushing past the component's box"
	}
	return "fix the fixture's rendered layout, text or contrast in the component: the fixture is the component itself"
}
