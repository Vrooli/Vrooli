package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"react-component-library/internal/catalogcoverage"
	"react-component-library/internal/components"
	componenttests "react-component-library/internal/componenttests"
	"react-component-library/internal/gatedecl"
	"react-component-library/internal/gates"
)

type (
	assetCheckProfileContextKey struct{}
	assetCheckVersionContextKey struct{}
)

const (
	assetCheckProfilePublish = "publish"
	assetCheckProfileEdit    = "edit"
)

func appearanceGate(gate string) bool {
	// These gates are all backed by immutable, version-pinned browser stories.
	// Accessibility assertions exercise roles, names, focus/keyboard operations,
	// and state; the responsive gate reads every fixture's layout measured at
	// each required viewport width. They must enter the browser runner rather
	// than the registry's declaration-only placeholders.
	return gate == "unit" || gate == "interaction" || gate == "accessibility" || gate == "responsive"
}

func profileFor(ctx context.Context) string {
	if profile, ok := ctx.Value(assetCheckProfileContextKey{}).(string); ok && profile == assetCheckProfileEdit {
		return assetCheckProfileEdit
	}
	return assetCheckProfilePublish
}

func gateIsBlocking(ctx context.Context, gate string, configured bool) bool {
	// Edit validation is deliberately appearance-first: registry drift is
	// reported, but it cannot hide a broken rendered story while an agent is
	// iterating on one asset. Publish keeps the catalog's authored blocking
	// policy unchanged.
	return configured && (profileFor(ctx) == assetCheckProfilePublish || appearanceGate(gate))
}

// appearanceVersion is the version whose browser report the appearance gates
// read: the version a one-asset check was pinned to (an open draft included),
// otherwise the latest release.
func appearanceVersion(ctx context.Context, component components.Component) string {
	if pinned, ok := ctx.Value(assetCheckVersionContextKey{}).(string); ok && strings.TrimSpace(pinned) != "" {
		return strings.TrimSpace(pinned)
	}
	return strings.TrimSpace(component.LatestVersion)
}

func (h *handler) runAppearanceGate(ctx context.Context, gate, assetID string, definition catalogcoverage.GateDefinition, allowCapture bool) (gates.Result, error) {
	result := gates.Result{Status: "measured"}
	if strings.TrimSpace(assetID) == "" {
		result.Status = "unmeasured"
		result.RunnerError = []gates.Finding{{
			Code:           "catalog." + gate + ".asset_required",
			AssetID:        "__corpus__",
			Message:        "appearance gate requires an asset id; use the one-asset check or pass --asset-id",
			Remediation:    "run the gate for a catalog asset so its version-pinned browser result can be attributed",
			RuleSource:     gates.RuleSourceUniversal,
			RuleDeclaredIn: gatedecl.RelativePath,
		}}
		return result, nil
	}
	if h.testService == nil || h.assets == nil {
		result.Status = "unmeasured"
		result.RunnerError = []gates.Finding{{
			Code:           "catalog." + gate + ".runner_unavailable",
			AssetID:        assetID,
			Message:        "browser-backed component-test service is not configured",
			Remediation:    "start the component-test service and its BAS executor before trusting the appearance gate",
			RuleSource:     gates.RuleSourceUniversal,
			RuleDeclaredIn: gatedecl.RelativePath,
		}}
		return result, nil
	}
	// RunGate --all fans out declared gates concurrently. The component-test
	// report store is SQLite-backed, so serialize the shared browser/report
	// operation and let the later gates reuse the immutable report.
	h.appearanceMu.Lock()
	defer h.appearanceMu.Unlock()

	component, err := resolveAsset(ctx, h.assets, assetID)
	if err != nil {
		return result, fmt.Errorf("resolve appearance-gate asset %q: %w", assetID, err)
	}
	version := appearanceVersion(ctx, component)
	if version == "" {
		result.Status = "unmeasured"
		result.RunnerError = []gates.Finding{{
			Code:           "catalog." + gate + ".version_unavailable",
			AssetID:        assetID,
			Message:        "asset has no latest immutable version to render",
			Remediation:    "publish or index an immutable asset version before running the appearance gate",
			RuleSource:     gates.RuleSourceAsset,
			RuleDeclaredIn: gatedecl.RelativePath,
		}}
		return result, nil
	}

	request := componenttests.Request{ComponentID: component.ID, Version: version, IncludeClosure: false}
	var report componenttests.Report
	if allowCapture {
		report, _, err = h.testService.RunWithReuse(ctx, request)
	} else {
		var found bool
		report, found, err = h.testService.Reusable(ctx, request)
		if err == nil && !found {
			result.Status = "unmeasured"
			result.RunnerError = []gates.Finding{{
				Code:           "catalog." + gate + ".evidence_missing",
				AssetID:        assetID,
				Message:        "no current persisted component-test report exists; read-only gate inspection did not start BAS capture",
				Remediation:    "run `react-component-library catalog record-gate " + gate + "` after the BAS capture route is cleared to measure this story gate",
				RuleSource:     gates.RuleSourceUniversal,
				RuleDeclaredIn: gatedecl.RelativePath,
			}}
			return result, nil
		}
	}
	if err != nil {
		result.Status = "unmeasured"
		result.RunnerError = []gates.Finding{{
			Code:           "catalog." + gate + ".runner_error",
			AssetID:        assetID,
			Message:        err.Error(),
			Remediation:    "repair the version-pinned component-test runner before trusting the appearance gate",
			RuleSource:     gates.RuleSourceAsset,
			RuleDeclaredIn: gatedecl.RelativePath,
		}}
		return result, nil
	}

	result.Inspected = 1
	result.InspectedVersions = 1
	result.InspectedAssets = []string{component.CatalogID}
	applyAppearanceStoryEvidence(&result, gate, component.CatalogID, component.LibraryID, report, definition)
	return result, nil
}

func applyAppearanceStoryEvidence(result *gates.Result, gate, catalogID, libraryID string, report componenttests.Report, definition catalogcoverage.GateDefinition) {
	if gate == "responsive" {
		applyResponsiveEvidence(result, catalogID, libraryID, report, definition.RunnerConfig.RequiredViewportWidthsPx)
		return
	}
	axeStories := 0
	for _, item := range report.Results {
		if gate != "visual" && item.Stage != componenttests.StageDeclared {
			continue
		}
		if gate == "visual" && item.Stage != componenttests.StageEvidence {
			continue
		}
		if item.Verdict == componenttests.VerdictPassed {
			// Keep processing the positive result below: accessibility and
			// responsive verdicts require evidence beyond a passing story.
		} else {
			message := item.Message
			if strings.TrimSpace(message) == "" {
				message = fmt.Sprintf("%s runner returned %s", item.Subject, item.Verdict)
			}
			result.Findings = append(result.Findings, gates.Finding{
				Code:           "catalog." + gate + ".render",
				Category:       "rendered-behavior",
				AssetID:        catalogID,
				CatalogID:      catalogID,
				LibraryID:      libraryID,
				Message:        fmt.Sprintf("%s@%s %s: %s", libraryID, item.Version, item.Subject, message),
				Remediation:    item.Remediation,
				RuleSource:     gates.RuleSourceAsset,
				RuleDeclaredIn: gatedecl.RelativePath,
				Owner:          "scenarios/react-component-library/componenttests",
				Severity:       gates.FindingSeverityBlocking,
			})
		}
		if gate == "accessibility" {
			for _, evidence := range item.Evidence {
				if evidence.Kind != "accessibility" {
					continue
				}
				violations, measured := parseAxeEvidence(evidence.AccessibilityJSON)
				if !measured {
					continue
				}
				axeStories++
				for _, violation := range violations {
					result.Findings = append(result.Findings, gates.Finding{
						Code: "catalog.accessibility.axe." + violation.ID, Category: "axe-accessibility",
						AssetID: catalogID, CatalogID: catalogID, LibraryID: libraryID,
						Message:     fmt.Sprintf("%s@%s %s: axe %s (%s): %s", libraryID, item.Version, item.Subject, violation.ID, violation.Impact, violation.Description),
						Remediation: "Fix the axe-core violation in the rendered story, then rerun the accessibility gate.",
						RuleSource:  gates.RuleSourceAsset, RuleDeclaredIn: gatedecl.RelativePath, Owner: "scenarios/react-component-library/componenttests", Severity: gates.FindingSeverityBlocking,
					})
				}
			}
		}
	}
	if gate == "accessibility" && definition.RunnerConfig.RequireAxeResults && axeStories == 0 {
		result.RunnerError = append(result.RunnerError, appearanceRunnerFinding(gate, catalogID, "no version-pinned story supplied axe-core results", "run axe-core against each rendered story and attach the result to its accessibility evidence"))
	}
	markUnmeasuredWhenEvidenceMissing(result)
}

func markUnmeasuredWhenEvidenceMissing(result *gates.Result) {
	if len(result.RunnerError) > 0 {
		result.Status = "unmeasured"
	}
}

// applyResponsiveEvidence reads the responsive verdict from the component
// test's fixture readings: every rendered fixture is measured at each required
// viewport width in the test run itself, so a component is never asked to
// supply width-specific stories. A fixture passes a width when nothing spills
// or is cut off there, however narrow its natural subject is: a layout can
// depend on the viewport. A fixture with no reading at a required width is
// unmeasured, never passed.
func applyResponsiveEvidence(result *gates.Result, catalogID, libraryID string, report componenttests.Report, widths []int) {
	var fixtures []string
	readings := map[string]map[int]componenttests.Result{}
	for _, item := range report.Results {
		if item.Stage != componenttests.StageFixture {
			continue
		}
		if item.FixtureStress() || item.FixtureSqueeze() || item.FixtureAlias() != nil {
			// The stress and squeezed readings answer at the fixture's own width, not
			// at a viewport width. The fixture-checks gate judges them.
			continue
		}
		width := item.FixtureWidth()
		if width == 0 {
			// A story that never rendered has no width readings; its failure is
			// already reported by the declared-behavior rows, once.
			if !item.Unrendered() {
				fixtures = append(fixtures, item.Subject)
			}
			continue
		}
		if readings[item.Subject] == nil {
			readings[item.Subject] = map[int]componenttests.Result{}
		}
		readings[item.Subject][width] = item
	}
	if len(fixtures) == 0 {
		result.RunnerError = append(result.RunnerError, appearanceRunnerFinding("responsive", catalogID, "no rendered fixture was measured in the component test", "run the component test so every story is measured at the required widths"))
	}
	for _, width := range widths {
		var unmeasured []string
		for _, story := range fixtures {
			reading, ok := readings[story][width]
			switch {
			case !ok || reading.Verdict == componenttests.VerdictBlocked:
				unmeasured = append(unmeasured, story)
			case reading.Verdict == componenttests.VerdictFailed:
				result.Findings = append(result.Findings, responsiveLayoutFinding(catalogID, libraryID, reading.Version, story, reading.Message))
			}
		}
		if len(unmeasured) > 0 {
			result.RunnerError = append(result.RunnerError, appearanceRunnerFinding("responsive", catalogID, fmt.Sprintf("no measurement at %d px for fixtures: %s", width, strings.Join(unmeasured, ", ")), "rerun the component test against a current preview harness so every fixture is measured at each required width"))
		}
	}
	markUnmeasuredWhenEvidenceMissing(result)
}

// responsiveLayoutFinding is one fixture reading at a viewport width whose text
// or box spills or is cut off.
func responsiveLayoutFinding(catalogID, libraryID, version, story, message string) gates.Finding {
	return gates.Finding{
		Code:           "catalog.responsive.layout",
		Category:       "responsive-layout",
		AssetID:        catalogID,
		CatalogID:      catalogID,
		LibraryID:      libraryID,
		Message:        fmt.Sprintf("%s@%s %s: %s", libraryID, version, story, message),
		Remediation:    "fix the component's layout at this width: the fixture is the component itself, so wrapping, shrinking or scrolling must come from the component",
		RuleSource:     gates.RuleSourceAsset,
		RuleDeclaredIn: gatedecl.RelativePath,
		Owner:          "scenarios/react-component-library/componenttests",
		Severity:       gates.FindingSeverityBlocking,
	}
}

func appearanceRunnerFinding(gate, assetID, message, remediation string) gates.Finding {
	return gates.Finding{Code: "catalog." + gate + ".evidence_missing", AssetID: assetID, CatalogID: assetID, Scope: gates.FindingScopeAsset, Message: message, Remediation: remediation, RuleSource: gates.RuleSourceUniversal, RuleDeclaredIn: gatedecl.RelativePath, Owner: "scenarios/react-component-library/componenttests", Severity: gates.FindingSeverityBlocking}
}

type axeEvidenceDocument struct {
	Schema     string         `json:"schema"`
	Snapshot   string         `json:"snapshot"`
	Status     string         `json:"status"`
	Engine     string         `json:"engine"`
	Version    string         `json:"version"`
	Violations []axeViolation `json:"violations"`
	Axe        struct {
		Schema     string         `json:"schema"`
		Status     string         `json:"status"`
		Engine     string         `json:"engine"`
		Version    string         `json:"version"`
		Violations []axeViolation `json:"violations"`
	} `json:"axe"`
}

type axeViolation struct {
	ID          string   `json:"id"`
	Impact      string   `json:"impact"`
	Description string   `json:"description"`
	Targets     []string `json:"targets,omitempty"`
}

func parseAxeEvidence(raw string) ([]axeViolation, bool) {
	var document axeEvidenceDocument
	if strings.TrimSpace(raw) == "" || json.Unmarshal([]byte(raw), &document) != nil {
		return nil, false
	}
	engine, version, violations := document.Engine, document.Version, document.Violations
	if document.Schema == "bas-accessibility-snapshot/v1" {
		// The snapshot is only context. The nested, versioned axe result is the
		// measurement; accepting an unversioned legacy object here lets an
		// incomplete capture masquerade as a clean accessibility run.
		if document.Axe.Schema != "rcl-axe-results/v1" || document.Axe.Status != "complete" {
			return nil, false
		}
		engine, version, violations = document.Axe.Engine, document.Axe.Version, document.Axe.Violations
	} else if document.Schema != "rcl-axe-results/v1" || document.Status != "complete" {
		return nil, false
	}
	if engine != "axe-core" || strings.TrimSpace(version) == "" || violations == nil {
		return nil, false
	}
	for i := range violations {
		if strings.TrimSpace(violations[i].ID) == "" {
			violations[i].ID = "unnamed-violation"
		}
		if strings.TrimSpace(violations[i].Impact) == "" {
			violations[i].Impact = "unspecified impact"
		}
	}
	return violations, true
}
