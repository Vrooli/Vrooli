package catalog

import (
	"context"
	"strings"
	"testing"

	"react-component-library/internal/catalogcoverage"
	"react-component-library/internal/components"
	"react-component-library/internal/componenttests"
	"react-component-library/internal/gates"
)

func TestAppearanceGatesUseVersionPinnedBrowserStories(t *testing.T) {
	for _, gate := range []string{"unit", "interaction", "accessibility", "responsive"} {
		if !appearanceGate(gate) {
			t.Errorf("%s must run against the version-pinned browser story report", gate)
		}
	}
	for _, gate := range []string{"visual", "composition", "tokens"} {
		if appearanceGate(gate) {
			t.Errorf("%s must keep its owning non-appearance evaluator", gate)
		}
	}
}

type appearanceAssetsStub struct {
	components.Service
	component components.Component
}

func (s appearanceAssetsStub) Get(context.Context, string) (components.Component, error) {
	return s.component, nil
}

type appearanceExecutorSpy struct{ calls int }

func (s *appearanceExecutorSpy) ExecuteStory(context.Context, string, string, string) (componenttests.StoryExecution, error) {
	s.calls++
	return componenttests.StoryExecution{Passed: true}, nil
}

func TestAppearanceGateReadOnlyInspectionNeverStartsCapture(t *testing.T) {
	assets := appearanceAssetsStub{component: components.Component{
		ID: "component-id", CatalogID: "controls.button", LibraryID: "react-component-library:Button", LatestVersion: "1.0.0",
	}}
	executor := &appearanceExecutorSpy{}
	testService := componenttests.NewService(componenttests.Runner{Assets: assets, Executor: executor}, nil)
	h := &handler{assets: assets, testService: testService}
	result, err := h.runAppearanceGate(context.Background(), "responsive", "controls.button", catalogcoverage.GateDefinition{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "unmeasured" || len(result.RunnerError) != 1 || result.RunnerError[0].Code != "catalog.responsive.evidence_missing" {
		t.Fatalf("missing current evidence = %+v, want explicit unmeasured result", result)
	}
	if executor.calls != 0 {
		t.Fatalf("read-only gate inspection invoked story executor %d times", executor.calls)
	}
}

func TestParseAxeEvidenceRequiresNamedEngineVersionAndResults(t *testing.T) {
	valid := `{"schema":"bas-accessibility-snapshot/v1","snapshot":"main\n button \"Save\"","axe":{"schema":"rcl-axe-results/v1","status":"complete","engine":"axe-core","version":"4.11.4","violations":[]}}`
	violations, measured := parseAxeEvidence(valid)
	if !measured || violations == nil || len(violations) != 0 {
		t.Fatalf("empty axe result should be measured and clean: measured=%t violations=%+v", measured, violations)
	}
	// A subject with an empty accessibility tree (a decorative icon) still has a measured axe run.
	emptyTree := `{"schema":"bas-accessibility-snapshot/v1","snapshot":"","axe":{"schema":"rcl-axe-results/v1","status":"complete","engine":"axe-core","version":"4.11.4","violations":[]}}`
	if violations, measured = parseAxeEvidence(emptyTree); !measured || len(violations) != 0 {
		t.Fatalf("an empty tree with a complete axe run should be measured and clean: measured=%t violations=%+v", measured, violations)
	}
	if _, measured = parseAxeEvidence(`{"schema":"bas-accessibility-snapshot/v1","snapshot":""}`); measured {
		t.Fatal("an empty tree without an axe run must not read as measured")
	}
	defect := `{"schema":"bas-accessibility-snapshot/v1","snapshot":"main","axe":{"schema":"rcl-axe-results/v1","status":"complete","engine":"axe-core","version":"4.11.4","violations":[{"id":"button-name","impact":"serious","description":"Buttons must have discernible text."}]}}`
	violations, measured = parseAxeEvidence(defect)
	if !measured || len(violations) != 1 || violations[0].ID != "button-name" {
		t.Fatalf("axe violation was not preserved: measured=%t violations=%+v", measured, violations)
	}
	for _, missing := range []string{
		`{"schema":"bas-accessibility-snapshot/v1","snapshot":"main"}`,
		`{"schema":"bas-accessibility-snapshot/v1","snapshot":"main","axe":{"engine":"other","version":"4.10.2","violations":[]}}`,
		`{"schema":"bas-accessibility-snapshot/v1","snapshot":"main","axe":{"status":"complete","engine":"axe-core","version":"4.11.4","violations":[]}}`,
		`{"schema":"bas-accessibility-snapshot/v1","snapshot":"main","axe":{"schema":"rcl-axe-results/v1","status":"unavailable","engine":"axe-core","version":"4.11.4","violations":[]}}`,
		`{"schema":"bas-accessibility-snapshot/v1","snapshot":"main","axe":{"engine":"axe-core","violations":[]}}`,
		`{"schema":"bas-accessibility-snapshot/v1","snapshot":"main","axe":{"engine":"axe-core","version":"4.10.2","violations":null}}`,
	} {
		if _, measured := parseAxeEvidence(missing); measured {
			t.Errorf("incomplete or foreign accessibility evidence must remain unmeasured: %s", missing)
		}
	}
}

func TestAxeGateParserConsumesVersionedRCLStoryResult(t *testing.T) {
	serialized := `{"schema":"rcl-axe-results/v1","status":"complete","engine":"axe-core","version":"4.11.4","violations":[{"id":"button-name","impact":"serious","description":"Buttons must have discernible text.","targets":["button:nth-child(1)"]}]}`
	violations, measured := parseAxeEvidence(serialized)
	if !measured || len(violations) != 1 || violations[0].ID != "button-name" || violations[0].Targets[0] != "button:nth-child(1)" {
		t.Fatalf("accessibility gate did not consume the story harness result: measured=%t violations=%+v", measured, violations)
	}
	for _, unavailable := range []string{
		`{"schema":"rcl-axe-results/v1","status":"unavailable","reason":"axe-core-not-loaded"}`,
		`{"schema":"rcl-axe-results/v1","status":"complete","engine":"other","version":"4.11.4","violations":[]}`,
	} {
		if _, measured := parseAxeEvidence(unavailable); measured {
			t.Errorf("unavailable or foreign story result was accepted: %s", unavailable)
		}
	}
}

// fixtureReading is a StageFixture result for one story. width 0 is the
// fixture's natural-size reading; otherwise it is the reading at that width.
func fixtureReading(story string, width int, verdict componenttests.Verdict, message string) componenttests.Result {
	environment := &componenttests.FixtureEnvironment{Theme: "system", Dir: "ltr", Motion: "reduce", TextScale: 1, Width: width}
	reading := componenttests.FixtureReadingNatural
	if width > 0 {
		reading = componenttests.FixtureReadingWidth
	}
	return componenttests.Result{
		Stage: componenttests.StageFixture, Version: "1.0.0", Subject: story, Verdict: verdict, Message: message,
		Evidence: []componenttests.Evidence{{Kind: "fixture-checks", FixtureChecks: &componenttests.FixtureChecks{Schema: componenttests.FixtureChecksSchema, Reading: reading, Environment: environment}}},
	}
}

func responsiveDefinition() catalogcoverage.GateDefinition {
	return catalogcoverage.GateDefinition{RunnerConfig: struct {
		MinimumViewports         int   `json:"minimumViewports"`
		RequiredViewportWidthsPx []int `json:"requiredViewportWidthsPx"`
		RequireAxeResults        bool  `json:"requireAxeResults"`
		RequiresCapture          bool  `json:"requiresCapture"`
	}{RequiredViewportWidthsPx: []int{320, 390}}}
}

func responsiveResult(report componenttests.Report) gates.Result {
	result := gates.Result{Status: "measured"}
	applyAppearanceStoryEvidence(&result, "responsive", "controls.button", "rcl:Button", report, responsiveDefinition())
	return result
}

// The browser measures every width; the gate must never require a width the
// test does not take, or no component could ever satisfy it.
func TestResponsiveGateRequiresOnlyWidthsTheComponentTestMeasures(t *testing.T) {
	definitions, err := catalogcoverage.LoadGateDefinitions("../../../catalog/config.json")
	if err != nil {
		t.Fatal(err)
	}
	measured := map[int]bool{}
	for _, width := range componenttests.MeasuredWidthsPx {
		measured[width] = true
	}
	for _, definition := range definitions {
		if definition.ID != "responsive" {
			continue
		}
		if len(definition.RunnerConfig.RequiredViewportWidthsPx) == 0 {
			t.Fatal("the responsive gate declares no required widths")
		}
		for _, required := range definition.RunnerConfig.RequiredViewportWidthsPx {
			if !measured[required] {
				t.Errorf("responsive gate requires %d px but the component test measures only %v", required, componenttests.MeasuredWidthsPx)
			}
		}
	}
}

func TestResponsiveGatePassesWhenEveryFixtureHoldsAtEveryRequiredWidth(t *testing.T) {
	report := componenttests.Report{Results: []componenttests.Result{
		fixtureReading("default", 0, componenttests.VerdictPassed, "fixture checks measured"),
		fixtureReading("default", 320, componenttests.VerdictPassed, "at 320px: fixture checks measured"),
		fixtureReading("default", 390, componenttests.VerdictPassed, "at 390px: fixture checks measured"),
		fixtureReading("icon", 0, componenttests.VerdictPassed, "fixture checks measured"),
		fixtureReading("icon", 320, componenttests.VerdictPassed, "at 320px: fixture checks measured"),
		fixtureReading("icon", 390, componenttests.VerdictPassed, "at 390px: fixture checks measured"),
	}}
	result := responsiveResult(report)
	if result.Status != "measured" || len(result.RunnerError) != 0 || len(result.Findings) != 0 {
		t.Fatalf("complete passing readings should be measured clean: %+v", result)
	}
}

// The stress and squeezed readings answer at the fixture's own width, not at a
// viewport width: the responsive gate neither counts them as another fixture nor
// reads them as a missing width, whatever they say. The fixture-checks gate
// judges them.
func TestResponsiveGateIgnoresTheStressAndSqueezeReadings(t *testing.T) {
	for name, kind := range map[string]componenttests.FixtureReadingKind{
		"stress":  componenttests.FixtureReadingStress,
		"squeeze": componenttests.FixtureReadingSqueeze,
	} {
		extra := fixtureReading("default", 0, componenttests.VerdictFailed, "cut off")
		extra.Evidence[0].FixtureChecks.Reading = kind
		report := componenttests.Report{Results: []componenttests.Result{
			fixtureReading("default", 0, componenttests.VerdictPassed, ""),
			fixtureReading("default", 320, componenttests.VerdictPassed, ""),
			fixtureReading("default", 390, componenttests.VerdictPassed, ""),
			extra,
		}}
		result := responsiveResult(report)
		if result.Status != "measured" || len(result.RunnerError) != 0 || len(result.Findings) != 0 {
			t.Errorf("%s: a stress or squeeze reading must not change the responsive verdict: %+v", name, result)
		}
	}
}

func TestResponsiveGateNeedsNoStoryAtTheRequiredWidth(t *testing.T) {
	// A story declaring a 320px geometry is an ordinary fixture now: it proves
	// nothing about widths, and a component without one is not penalised.
	declared := componenttests.Result{Stage: componenttests.StageDeclared, Verdict: componenttests.VerdictPassed, Geometry: &components.StoryGeometry{Width: "320px"}}
	report := componenttests.Report{Results: []componenttests.Result{declared, fixtureReading("default", 0, componenttests.VerdictPassed, "")}}
	result := responsiveResult(report)
	if result.Status != "unmeasured" || len(result.RunnerError) != 2 {
		t.Fatalf("a geometry story must not stand in for the width readings: %+v", result)
	}
}

func TestResponsiveGateReportsOverflowAtAWidthAsABlockingFinding(t *testing.T) {
	report := componenttests.Report{Results: []componenttests.Result{
		fixtureReading("default", 0, componenttests.VerdictPassed, ""),
		fixtureReading("default", 320, componenttests.VerdictFailed, "at 320px: content spills 48px outside the component"),
		fixtureReading("default", 390, componenttests.VerdictPassed, ""),
	}}
	result := responsiveResult(report)
	if result.Status != "measured" || len(result.RunnerError) != 0 || len(result.Findings) != 1 {
		t.Fatalf("overflow at one width is one finding on a measured gate: %+v", result)
	}
	finding := result.Findings[0]
	if finding.Code != "catalog.responsive.layout" || finding.Severity != gates.FindingSeverityBlocking || !strings.Contains(finding.Message, "default") || !strings.Contains(finding.Message, "320px") {
		t.Fatalf("finding does not name the fixture and width: %+v", finding)
	}
}

func TestResponsiveGateTreatsAMissingOrBlockedWidthAsUnmeasured(t *testing.T) {
	report := componenttests.Report{Results: []componenttests.Result{
		fixtureReading("default", 0, componenttests.VerdictPassed, ""),
		fixtureReading("default", 320, componenttests.VerdictPassed, ""),
		fixtureReading("wide", 0, componenttests.VerdictPassed, ""),
		fixtureReading("wide", 320, componenttests.VerdictBlocked, "no fixture check could be measured: clip, contain"),
		fixtureReading("wide", 390, componenttests.VerdictPassed, ""),
	}}
	result := responsiveResult(report)
	if result.Status != "unmeasured" || len(result.RunnerError) != 2 || len(result.Findings) != 0 {
		t.Fatalf("missing and blocked readings must be visibly unmeasured: %+v", result)
	}
	messages := result.RunnerError[0].Message + "|" + result.RunnerError[1].Message
	if !strings.Contains(messages, "320 px for fixtures: wide") || !strings.Contains(messages, "390 px for fixtures: default") {
		t.Fatalf("unmeasured widths must name the fixtures: %s", messages)
	}
	for _, finding := range result.RunnerError {
		if finding.Code != "catalog.responsive.evidence_missing" {
			t.Fatalf("unmeasured code = %q", finding.Code)
		}
	}
}

// A story that never rendered has no width readings. Its failure is reported
// by the declared-behavior row; the responsive gate must not report it again
// as "no measurement" at every required width.
func TestResponsiveGateDoesNotReportAnUnrenderedStoryAgainAtEveryWidth(t *testing.T) {
	notRendered := fixtureReading("broken", 0, componenttests.VerdictFailed, "story did not render: boom")
	notRendered.Evidence[0].FixtureChecks.Checks = []componenttests.FixtureCheck{{ID: "render", Verdict: componenttests.FixtureCheckFail, Reason: componenttests.FixtureReasonNotRendered}}
	noBrowser := fixtureReading("idle", 0, componenttests.VerdictBlocked, "Chrome not found")
	good := []componenttests.Result{
		fixtureReading("default", 0, componenttests.VerdictPassed, ""),
		fixtureReading("default", 320, componenttests.VerdictPassed, ""),
		fixtureReading("default", 390, componenttests.VerdictPassed, ""),
	}
	for name, natural := range map[string]componenttests.Result{"failed to mount": notRendered, "executor unavailable": noBrowser} {
		t.Run(name, func(t *testing.T) {
			result := responsiveResult(componenttests.Report{Results: append([]componenttests.Result{natural}, good...)})
			if result.Status != "measured" || len(result.RunnerError) != 0 || len(result.Findings) != 0 {
				t.Fatalf("the unrendered story is the declared rows' failure, not a width gap: %+v", result)
			}
		})
	}
	// A rendered story that failed a measured check still owes its widths.
	failedButRendered := fixtureReading("clipped", 0, componenttests.VerdictFailed, "1 text element(s) cut off")
	failedButRendered.Evidence[0].FixtureChecks.Checks = []componenttests.FixtureCheck{{ID: "clip", Verdict: componenttests.FixtureCheckFail}}
	result := responsiveResult(componenttests.Report{Results: append([]componenttests.Result{failedButRendered}, good...)})
	if result.Status != "unmeasured" || len(result.RunnerError) != 2 {
		t.Fatalf("a story that rendered must be measured at every width: %+v", result)
	}
	// Only unrendered stories: one finding, not one per width.
	only := responsiveResult(componenttests.Report{Results: []componenttests.Result{notRendered}})
	if only.Status != "unmeasured" || len(only.RunnerError) != 1 || !strings.Contains(only.RunnerError[0].Message, "no rendered fixture") {
		t.Fatalf("a component with nothing rendered gets exactly one finding: %+v", only)
	}
}

func TestResponsiveGateWithoutAnyFixtureIsUnmeasured(t *testing.T) {
	result := responsiveResult(componenttests.Report{Results: []componenttests.Result{{Stage: componenttests.StageDeclared, Verdict: componenttests.VerdictPassed}}})
	if result.Status != "unmeasured" || len(result.RunnerError) == 0 {
		t.Fatalf("a report with no fixture readings cannot pass the responsive gate: %+v", result)
	}
}

func TestAccessibilityGateRequiresAxeAndReportsViolations(t *testing.T) {
	definition := catalogcoverage.GateDefinition{RunnerConfig: struct {
		MinimumViewports         int   `json:"minimumViewports"`
		RequiredViewportWidthsPx []int `json:"requiredViewportWidthsPx"`
		RequireAxeResults        bool  `json:"requireAxeResults"`
		RequiresCapture          bool  `json:"requiresCapture"`
	}{RequireAxeResults: true}}
	clean := `{"schema":"bas-accessibility-snapshot/v1","snapshot":"main","axe":{"schema":"rcl-axe-results/v1","status":"complete","engine":"axe-core","version":"4.11.4","violations":[]}}`
	report := componenttests.Report{Results: []componenttests.Result{{
		Stage: componenttests.StageDeclared, Version: "1.0.0", Subject: "default", Verdict: componenttests.VerdictPassed,
		Evidence: []componenttests.Evidence{{Kind: "accessibility", AccessibilityJSON: clean}},
	}}}
	result := gates.Result{Status: "measured"}
	applyAppearanceStoryEvidence(&result, "accessibility", "controls.button", "rcl:Button", report, definition)
	if result.Status != "measured" || len(result.RunnerError) != 0 || len(result.Findings) != 0 {
		t.Fatalf("versioned clean axe evidence should pass: %+v", result)
	}

	report.Results[0].Evidence[0].AccessibilityJSON = `{"schema":"bas-accessibility-snapshot/v1","snapshot":"main","axe":{"schema":"rcl-axe-results/v1","status":"complete","engine":"axe-core","version":"4.11.4","violations":[{"id":"button-name","impact":"serious","description":"Button has no name."}]}}`
	result = gates.Result{Status: "measured"}
	applyAppearanceStoryEvidence(&result, "accessibility", "controls.button", "rcl:Button", report, definition)
	if len(result.Findings) != 1 || result.Findings[0].Code != "catalog.accessibility.axe.button-name" {
		t.Fatalf("axe violation should be an attributable finding: %+v", result)
	}

	report.Results[0].Evidence[0].AccessibilityJSON = `{"schema":"bas-accessibility-snapshot/v1","snapshot":"main"}`
	result = gates.Result{Status: "measured"}
	applyAppearanceStoryEvidence(&result, "accessibility", "controls.button", "rcl:Button", report, definition)
	if result.Status != "unmeasured" || len(result.RunnerError) != 1 {
		t.Fatalf("snapshot without axe results must not pass: %+v", result)
	}
}

func TestAccessibilityGateConsumesPersistedStoryAxeAndFailsClosedWhenUnavailable(t *testing.T) {
	definition := catalogcoverage.GateDefinition{RunnerConfig: struct {
		MinimumViewports         int   `json:"minimumViewports"`
		RequiredViewportWidthsPx []int `json:"requiredViewportWidthsPx"`
		RequireAxeResults        bool  `json:"requireAxeResults"`
		RequiresCapture          bool  `json:"requiresCapture"`
	}{RequireAxeResults: true}}
	// This is the exact envelope assembled by the RCL executor from its story
	// result and the separately captured accessibility snapshot.
	clean := `{"schema":"bas-accessibility-snapshot/v1","snapshot":"main","axe":{"schema":"rcl-axe-results/v1","status":"complete","engine":"axe-core","version":"4.11.4","violations":[]}}`
	report := componenttests.Report{Results: []componenttests.Result{{
		Stage: componenttests.StageDeclared, Version: "1.0.0", Subject: "default", Verdict: componenttests.VerdictPassed,
		Evidence: []componenttests.Evidence{{Kind: "accessibility", AccessibilityJSON: clean}},
	}}}
	result := gates.Result{Status: "measured"}
	applyAppearanceStoryEvidence(&result, "accessibility", "controls.button", "rcl:Button", report, definition)
	if result.Status != "measured" || len(result.RunnerError) != 0 || len(result.Findings) != 0 {
		t.Fatalf("persisted clean axe evidence should pass: %+v", result)
	}

	report.Results[0].Evidence[0].AccessibilityJSON = `{"schema":"bas-accessibility-snapshot/v1","snapshot":"main","axe":{"schema":"rcl-axe-results/v1","status":"complete","engine":"axe-core","version":"4.11.4","violations":[{"id":"button-name","impact":"serious","description":"Button needs a name.","targets":["button"]}]}}`
	result = gates.Result{Status: "measured"}
	applyAppearanceStoryEvidence(&result, "accessibility", "controls.button", "rcl:Button", report, definition)
	if len(result.Findings) != 1 || result.Findings[0].Code != "catalog.accessibility.axe.button-name" {
		t.Fatalf("persisted axe violation should become a gate finding: %+v", result)
	}

	report.Results[0].Evidence[0].AccessibilityJSON = `{"schema":"bas-accessibility-snapshot/v1","snapshot":"main","axe":{"schema":"rcl-axe-results/v1","status":"unavailable","reason":"axe-core-not-loaded"}}`
	result = gates.Result{Status: "measured"}
	applyAppearanceStoryEvidence(&result, "accessibility", "controls.button", "rcl:Button", report, definition)
	if result.Status != "unmeasured" || len(result.RunnerError) != 1 {
		t.Fatalf("unavailable persisted axe evidence must stay unmeasured: %+v", result)
	}
}

func TestAppearanceGatesReadTheReportOfThePinnedVersion(t *testing.T) {
	component := components.Component{LatestVersion: "1.0.0"}
	if got := appearanceVersion(context.Background(), component); got != "1.0.0" {
		t.Fatalf("unpinned appearance version = %q, want the latest release", got)
	}
	pinned := context.WithValue(context.Background(), assetCheckVersionContextKey{}, "1.0.1-draft.1")
	if got := appearanceVersion(pinned, component); got != "1.0.1-draft.1" {
		t.Fatalf("pinned appearance version = %q, want the draft the check was pinned to", got)
	}
}
