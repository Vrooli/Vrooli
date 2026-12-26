package componenttests

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"react-component-library/internal/components"
)

// harnessChecks is what the preview harness reports for a Card fixture whose
// every check was measured and clean.
const harnessChecks = `{"schema":"rcl-fixture-checks/v2","reading":"natural","subject":{"width":360,"height":283},"typography":{"fontFamily":"Inter, sans-serif","fontSize":"15px","label":"Adoption health"},"checks":[` +
	`{"id":"render","verdict":"pass","reason":"rendered"},` +
	`{"id":"size","verdict":"pass","value":{"width":360,"height":283}},` +
	`{"id":"touch","verdict":"pass","value":{"small":0,"total":1,"min":44,"threshold":44}},` +
	`{"id":"contrast","verdict":"pass","value":{"ratio":16.4,"label":"Adoption health","foreground":"rgb(17, 24, 39)","background":"rgb(255, 255, 255)","pass":4.5,"warn":3,"sampled":1,"total":1}},` +
	`{"id":"clip","verdict":"pass","value":{"clipped":0,"sample":""}},` +
	`{"id":"contain","verdict":"pass","value":{"overflowX":0}},` +
	`{"id":"words","verdict":"pass","value":{"words":2,"overlong":0}},` +
	`{"id":"context","verdict":"pass"},` +
	`{"id":"gradient-worst-stop","verdict":"pass","value":{"violations":0,"minimumRatio":7.2}},` +
	`{"id":"unique-view-transition-name","verdict":"pass","value":{"violations":0}},` +
	`{"id":"near-miss-values","verdict":"pass","value":{"violations":0}},` +
	`{"id":"focus-ring-radius","verdict":"pass","value":{"violations":0,"ringPairs":1}},` +
	`{"id":"edge-corners-zero","verdict":"pass","value":{"violations":0}},` +
	`{"id":"single-line-full-radius","verdict":"pass","value":{"violations":0}},` +
	`{"id":"input-edge-contrast","verdict":"pass","value":{"violations":0,"minimumRatio":4.54}},` +
	`{"id":"icon-text-match","verdict":"pass","value":{"violations":0,"sizeMismatches":0,"colorMismatches":0}},` +
	`{"id":"big-number-one-line","verdict":"pass","value":{"violations":0}},` +
	`{"id":"red-budget","verdict":"pass","value":{"violations":0}},` +
	`{"id":"tooltip-width","verdict":"pass","value":{"violations":0}},` +
	`{"id":"toast-stack-count","verdict":"pass","value":{"violations":0}},` +
	`{"id":"tab-no-wrap","verdict":"pass","value":{"violations":0}},` +
	`{"id":"popover-viewport","verdict":"pass","value":{"violations":0}},` +
	`{"id":"drawer-width","verdict":"pass","value":{"violations":0}}],` +
	`"environment":{"theme":"dark","dir":"rtl","motion":"reduce","textScale":1.5}}`

// cleanFixtureChecks decodes the harness payload so fakes exercise the same
// shape production does.
func cleanFixtureChecks() *FixtureChecks {
	checks, note := decodeFixtureChecks(json.RawMessage(harnessChecks))
	if checks == nil {
		panic("clean fixture checks must decode: " + note)
	}
	return checks
}

// withVerdict returns the clean measurement with one check replaced.
func withVerdict(t *testing.T, id string, verdict FixtureCheckVerdict, value string) *FixtureChecks {
	t.Helper()
	checks := cleanFixtureChecks()
	for index := range checks.Checks {
		if checks.Checks[index].ID != id {
			continue
		}
		checks.Checks[index].Verdict = verdict
		checks.Checks[index].Value = json.RawMessage(value)
		return checks
	}
	t.Fatalf("no check %q in the clean measurement", id)
	return nil
}

func fixtureOutcome(t *testing.T, checks *FixtureChecks, note string) Result {
	t.Helper()
	asset := components.Component{LibraryID: "rcl:card"}
	version := components.ComponentVersion{Version: "1.3.0"}
	return fixtureResult(asset, version, components.StoryDefinition{ID: "empty"}, StoryExecution{FixtureChecks: checks, FixtureChecksNote: note})
}

func TestEnvironmentReadingsRemainStoryRows(t *testing.T) {
	checks := allVerdict(fixtureCheckIDs, FixtureCheckPass)
	natural := reading(0, checks)
	environment := []json.RawMessage{
		environmentReading(FixtureReadingRTL, "rtl", "normal", checks),
		environmentReading(FixtureReadingReduce, "ltr", "reduce", checks),
	}
	rows := mapFixtureRows(rawReadings{natural: natural, environment: environment})
	require.Len(t, rows, 3)
	require.Equal(t, FixtureReadingRTL, rows[1].FixtureEnvironmentReading())
	require.Equal(t, FixtureReadingReduce, rows[2].FixtureEnvironmentReading())
	for _, row := range rows[1:] {
		require.Equal(t, VerdictPassed, row.Verdict)
		require.Len(t, row.Evidence, 1)
		require.Equal(t, row.FixtureEnvironmentReading(), row.Evidence[0].FixtureChecks.Reading)
	}
}

func TestEnvironmentReadingsShareStoryReport(t *testing.T) {
	raw, err := os.ReadFile("testdata/environment-readings/story.json")
	require.NoError(t, err)
	var story components.StoryContract
	require.NoError(t, json.Unmarshal(raw, &story))
	rtl, note := decodeFixtureChecks(environmentReading(FixtureReadingRTL, "rtl", "normal", allVerdict(fixtureCheckIDs, FixtureCheckPass)))
	require.Empty(t, note)
	reduce, note := decodeFixtureChecks(environmentReading(FixtureReadingReduce, "ltr", "reduce", allVerdict(fixtureCheckIDs, FixtureCheckPass)))
	require.Empty(t, note)

	root := components.Component{ID: "root", LibraryID: "rcl:root", Slug: "root", AssetKind: components.AssetKindComponent}
	runner := Runner{
		Assets:  assets{root: root, versions: map[string]components.ComponentVersion{"root@1.0.0": {ComponentID: root.ID, Version: "1.0.0", Content: "export const Root = () => null", ContentSHA256: "root"}}},
		Stories: stories{"root@1.0.0": story},
		Executor: executor{results: map[string]StoryExecution{
			"rcl:root@1.0.0:default": {
				Passed:            true,
				Duration:          time.Millisecond,
				AccessibilityJSON: `{"contract":"bas-accessibility-snapshot/v1"}`,
				Artifacts:         []Artifact{{Reference: "test://capture"}},
				FixtureChecks:     cleanFixtureChecks(),
				EnvironmentChecks: []*FixtureChecks{rtl, reduce},
			},
		}},
	}
	report, err := runner.Run(context.Background(), Request{ComponentID: root.ID, Version: "1.0.0"})
	require.NoError(t, err)
	serialized, err := json.Marshal(report)
	require.NoError(t, err)
	var persisted Report
	require.NoError(t, json.Unmarshal(serialized, &persisted))

	readings := map[FixtureReadingKind]*FixtureEnvironment{}
	for _, result := range persisted.Results {
		if result.Stage != StageFixture || result.Subject != "default" {
			continue
		}
		require.Len(t, result.Evidence, 1)
		checks := result.Evidence[0].FixtureChecks
		require.NotNil(t, checks)
		if checks.Reading == FixtureReadingRTL || checks.Reading == FixtureReadingReduce {
			readings[checks.Reading] = checks.Environment
		}
	}
	require.Equal(t, &FixtureEnvironment{Theme: "system", Dir: "rtl", Motion: "normal", TextScale: 1}, readings[FixtureReadingRTL])
	require.Equal(t, &FixtureEnvironment{Theme: "system", Dir: "ltr", Motion: "reduce", TextScale: 1}, readings[FixtureReadingReduce])
}

func environmentReading(kind FixtureReadingKind, dir, motion string, checks map[string]probeCheck) json.RawMessage {
	var decoded FixtureChecks
	_ = json.Unmarshal(reading(0, checks), &decoded)
	decoded.Reading = kind
	decoded.Environment = &FixtureEnvironment{Theme: "system", Dir: dir, Motion: motion, TextScale: 1}
	raw, _ := json.Marshal(decoded)
	return raw
}

func TestDecodeFixtureChecksKeepsTheHarnessMeasurementVerbatim(t *testing.T) {
	checks, note := decodeFixtureChecks(json.RawMessage(harnessChecks))
	require.Empty(t, note)
	require.NotNil(t, checks)
	require.Equal(t, &FixtureSubject{Width: 360, Height: 283}, checks.Subject)
	require.Equal(t, FixtureReadingNatural, checks.Reading)
	require.Equal(t, "natural", checks.Row())
	require.Equal(t, &FixtureTypography{FontFamily: "Inter, sans-serif", FontSize: "15px", Label: "Adoption health"}, checks.Typography)
	require.Len(t, checks.Checks, 23)
	require.Equal(t, &FixtureEnvironment{Theme: "dark", Dir: "rtl", Motion: "reduce", TextScale: 1.5}, checks.Environment)
	require.JSONEq(t, `{"ratio":16.4,"label":"Adoption health","foreground":"rgb(17, 24, 39)","background":"rgb(255, 255, 255)","pass":4.5,"warn":3,"sampled":1,"total":1}`, string(checks.Checks[3].Value))

	roundTrip, err := json.Marshal(checks)
	require.NoError(t, err)
	require.JSONEq(t, strings.Replace(harnessChecks, `"checks":[`, `"verdict":"pass","checks":[`, 1), string(roundTrip), "the measurement is kept as stated, plus Go's verdict")
}

func TestDecodeFixtureChecksAnswersEveryCheckEvenWhenTheHarnessReportsFewer(t *testing.T) {
	partial := `{"schema":"rcl-fixture-checks/v2","reading":"natural","subject":{"width":10,"height":10},"typography":null,"checks":[{"id":"render","verdict":"pass"},{"id":"clip","verdict":"pass"}]}`
	checks, note := decodeFixtureChecks(json.RawMessage(partial))
	require.Empty(t, note)
	require.NotNil(t, checks)
	verdicts := map[string]FixtureCheckVerdict{}
	for _, check := range checks.Checks {
		verdicts[check.ID] = check.Verdict
	}
	want := map[string]FixtureCheckVerdict{}
	for _, id := range fixtureCheckIDs {
		want[id] = FixtureCheckUnmeasured
	}
	want["render"], want["clip"] = FixtureCheckPass, FixtureCheckPass
	require.Equal(t, want, verdicts, "a check the harness did not report is unmeasured, never silently clean")
	require.Equal(t, "not-reported", checks.Checks[len(checks.Checks)-1].Reason)
}

func TestDecodeFixtureChecksTreatsAbsentAndUnknownSchemasAsNotReportedWithoutANote(t *testing.T) {
	for name, raw := range map[string]string{
		"missing":        ``,
		"null":           `null`,
		"v1 rejected":    `{"schema":"rcl-fixture-checks/v1","reading":"natural","subject":{"width":1,"height":1},"checks":[{"id":"render","verdict":"pass"}]}`,
		"future schema":  `{"schema":"rcl-fixture-checks/v3","reading":"natural","subject":{"width":1,"height":1},"checks":[{"id":"render","verdict":"pass"}]}`,
		"no schema":      `{"subject":{"width":1,"height":1},"checks":[{"id":"render","verdict":"pass"}]}`,
		"another schema": `{"schema":"rcl-axe-results/v1"}`,
	} {
		t.Run(name, func(t *testing.T) {
			checks, note := decodeFixtureChecks(json.RawMessage(raw))
			require.Nil(t, checks)
			require.Empty(t, note, "an older or newer harness is not an error")
		})
	}
}

func TestDecodeFixtureChecksReportsMalformedMeasurementsAsAbsentWithANote(t *testing.T) {
	const head = `{"schema":"rcl-fixture-checks/v2","reading":"natural","subject":{"width":10,"height":10},"typography":null,"checks":`
	for name, raw := range map[string]string{
		"not an object":             `"fixture"`,
		"wrong field type":          `{"schema":"rcl-fixture-checks/v2","reading":"natural","subject":"big","checks":[]}`,
		"negative subject":          `{"schema":"rcl-fixture-checks/v2","reading":"natural","subject":{"width":-1,"height":10},"checks":[{"id":"render","verdict":"pass"}]}`,
		"missing reading":           `{"schema":"rcl-fixture-checks/v2","subject":{"width":1,"height":1},"checks":[{"id":"render","verdict":"pass"}]}`,
		"missing subject":           `{"schema":"rcl-fixture-checks/v2","reading":"natural","checks":[{"id":"render","verdict":"pass"}]}`,
		"partial subject":           `{"schema":"rcl-fixture-checks/v2","reading":"natural","subject":{"width":1},"checks":[{"id":"render","verdict":"pass"}]}`,
		"unknown reading":           `{"schema":"rcl-fixture-checks/v2","reading":"wide","subject":{"width":1,"height":1},"checks":[{"id":"render","verdict":"pass"}]}`,
		"width without width":       `{"schema":"rcl-fixture-checks/v2","reading":"width","subject":{"width":1,"height":1},"checks":[{"id":"clip","verdict":"pass"}]}`,
		"legacy environment kind":   `{"schema":"rcl-fixture-checks/v2","reading":"stress","subject":null,"checks":[{"id":"clip","verdict":"pass"}],"environment":{"stress":true}}`,
		"unknown environment field": `{"schema":"rcl-fixture-checks/v2","reading":"natural","subject":null,"checks":[{"id":"render","verdict":"pass"}],"future":true}`,
		"no checks":                 head + `[]}`,
		"check without id":          head + `[{"verdict":"pass"}]}`,
		"unknown verdict":           head + `[{"id":"render","verdict":"great"}]}`,
		"duplicate check":           head + `[{"id":"render","verdict":"pass"},{"id":"render","verdict":"fail"}]}`,
		"value not an object":       head + `[{"id":"size","verdict":"pass","value":[1,2]}]}`,
		"oversized":                 head + `[{"id":"clip","verdict":"pass","value":{"sample":"` + strings.Repeat("x", maxFixtureChecksBytes) + `"}}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			checks, note := decodeFixtureChecks(json.RawMessage(raw))
			require.Nil(t, checks)
			require.NotEmpty(t, note)
		})
	}
}

func TestDecodeBASStoryResultCarriesFixtureChecksAndNeverFailsTheStoryForThem(t *testing.T) {
	result, err := decodeBASStoryResult(`<pre id="rcl-story-result">{"passed":true,"failures":[],"probe":{"measured":true},"fixtureChecks":` + harnessChecks + `}</pre>`)
	require.NoError(t, err)
	require.True(t, result.Passed)
	require.NotNil(t, result.FixtureChecks)
	require.Empty(t, result.FixtureChecksNote)
	require.Equal(t, 360, result.FixtureChecks.Subject.Width)

	legacy, err := decodeBASStoryResult(`<pre id="rcl-story-result">{"passed":true,"failures":[],"probe":{"measured":true}}</pre>`)
	require.NoError(t, err)
	require.Nil(t, legacy.FixtureChecks, "a harness without fixture checks is not read from the legacy probe")

	malformed, err := decodeBASStoryResult(`<pre id="rcl-story-result">{"passed":true,"failures":[],"fixtureChecks":{"schema":"rcl-fixture-checks/v2","reading":"unknown","subject":null,"checks":[]}}</pre>`)
	require.NoError(t, err, "a bad measurement must not discard the story's other evidence")
	require.True(t, malformed.Passed)
	require.Nil(t, malformed.FixtureChecks)
	require.Contains(t, malformed.FixtureChecksNote, "malformed")
}

func TestBASStoryResultRejectsANonNaturalPrimaryReading(t *testing.T) {
	result, err := decodeBASStoryResult(`<pre id="rcl-story-result">{"passed":true,"failures":[],"fixtureChecks":` + stressReadingJSON("pass", "pass") + `}</pre>`)
	require.NoError(t, err, "bad fixture evidence does not discard the story's other evidence")
	require.True(t, result.Passed)
	require.Nil(t, result.FixtureChecks)
	require.Contains(t, result.FixtureChecksNote, "natural reading")
}

// BAS redacts long digit runs in the frozen page as phone numbers, which turns
// a bare float into the token [REDACTED] and the mirror into invalid JSON. The
// harness now rounds every mirrored number; if it ever regresses, the error
// must show the redacted token rather than the start of the payload.
func TestDecodeBASStoryResultExplainsARedactedMirror(t *testing.T) {
	redacted := `<pre id="rcl-story-result">{"passed":true,"failures":[],"fixtureChecks":` + harnessChecks + `,"performance":{"mountMs":[REDACTED],"commitCount":1,"rerenderCount":0}}</pre>`
	_, err := decodeBASStoryResult(redacted)
	require.ErrorContains(t, err, "decode rcl-story-result")
	require.ErrorContains(t, err, "mountMs")
	require.ErrorContains(t, err, "[REDACTED]")

	rounded := `<pre id="rcl-story-result">{"passed":true,"failures":[],"fixtureChecks":` + harnessChecks + `,"performance":{"mountMs":1849.3,"commitCount":1,"rerenderCount":0}}</pre>`
	result, err := decodeBASStoryResult(rounded)
	require.NoError(t, err)
	require.Equal(t, 1849.3, result.Performance.MountMS)
}

func TestFixtureResultPassesWhenEveryMeasuredCheckIsClean(t *testing.T) {
	result := fixtureOutcome(t, cleanFixtureChecks(), "")
	require.Equal(t, StageFixture, result.Stage)
	require.Equal(t, "empty", result.Subject)
	require.Equal(t, VerdictPassed, result.Verdict)
	require.Equal(t, "fixture checks measured", result.Message)
	require.Len(t, result.Evidence, 1)
	require.Equal(t, "fixture-checks", result.Evidence[0].Kind)
	require.Equal(t, 360, result.Evidence[0].FixtureChecks.Subject.Width)
	require.Equal(t, FixtureReadingNatural, result.Evidence[0].FixtureChecks.Reading)
}

func TestFixtureResultFailsOnTheWorstMeasuredCheckAndSaysWhich(t *testing.T) {
	checks := withVerdict(t, "contrast", FixtureCheckFail, `{"ratio":1.92,"label":"pale text","foreground":"rgb(187, 187, 187)","background":"rgb(255, 255, 255)"}`)
	for index := range checks.Checks {
		if checks.Checks[index].ID == "clip" {
			checks.Checks[index].Verdict = FixtureCheckFail
			checks.Checks[index].Value = json.RawMessage(`{"clipped":2,"sample":"A heading much wider"}`)
		}
		if checks.Checks[index].ID == "touch" {
			checks.Checks[index].Verdict = FixtureCheckWarn
			checks.Checks[index].Value = json.RawMessage(`{"small":1,"total":3,"min":24,"threshold":44}`)
		}
	}
	result := fixtureOutcome(t, checks, "")
	require.Equal(t, VerdictFailed, result.Verdict)
	require.Contains(t, result.Message, `contrast 1.92:1 on "pale text"`)
	require.Contains(t, result.Message, `2 text element(s) cut off, e.g. "A heading much wider"`)
	require.Contains(t, result.Message, "warnings: 1 of 3 interactive targets under 44px")
	require.NotEmpty(t, result.Remediation)
	require.Len(t, result.Evidence, 1, "a failing fixture still persists its measurement")
}

func TestFixtureResultNamesWhatSitsOutsideTheComponentAndHowToFixAMissingRoot(t *testing.T) {
	outside := withVerdict(t, "context", FixtureCheckFail, `{"text":2,"boxes":1,"sample":["Showcase","Specimen"]}`)
	for index := range outside.Checks {
		if outside.Checks[index].ID == "context" {
			outside.Checks[index].Reason = "outside-subject"
		}
	}
	result := fixtureOutcome(t, outside, "")
	require.Equal(t, VerdictFailed, result.Verdict)
	require.Contains(t, result.Message, `2 text and 1 box element(s) outside the component, e.g. "Showcase / Specimen"`)
	require.NotContains(t, result.Remediation, "root element of its own", "page chrome is fixed in the story")

	missing := withVerdict(t, "context", FixtureCheckFail, `{"painted":3}`)
	for index := range missing.Checks {
		if missing.Checks[index].ID == "context" {
			missing.Checks[index].Reason = "no-owned-root"
		}
	}
	result = fixtureOutcome(t, missing, "")
	require.Equal(t, VerdictFailed, result.Verdict)
	require.Contains(t, result.Message, "none of the painted content is the component's own element")
	require.Equal(t, contextNoOwnedRootRemediation, result.Remediation)
}

func TestFixtureResultPassesWithWarningsNamedInTheMessage(t *testing.T) {
	result := fixtureOutcome(t, withVerdict(t, "touch", FixtureCheckWarn, `{"small":2,"total":4,"min":28,"threshold":44}`), "")
	require.Equal(t, VerdictPassed, result.Verdict)
	require.Contains(t, result.Message, "warnings: 2 of 4 interactive targets under 44px")
}

func TestFixtureResultTreatsNotApplicableChecksAsMeasured(t *testing.T) {
	checks := cleanFixtureChecks()
	for index := range checks.Checks {
		checks.Checks[index].Verdict = FixtureCheckNA
		checks.Checks[index].Value = nil
		checks.Checks[index].Reason = "renders-nothing"
	}
	result := fixtureOutcome(t, checks, "")
	require.Equal(t, VerdictPassed, result.Verdict, "a story that declares it renders nothing is not unmeasured")
}

func TestFixtureResultNotesWhatCouldNotBeMeasuredButStillPasses(t *testing.T) {
	result := fixtureOutcome(t, withVerdict(t, "contrast", FixtureCheckUnmeasured, `{}`), "")
	require.Equal(t, VerdictPassed, result.Verdict)
	require.Contains(t, result.Message, "not measured: contrast")
}

func TestFixtureResultIsBlockedWhenNothingWasMeasured(t *testing.T) {
	checks := cleanFixtureChecks()
	for index := range checks.Checks {
		checks.Checks[index].Verdict = FixtureCheckUnmeasured
	}
	result := fixtureOutcome(t, checks, "")
	require.Equal(t, VerdictBlocked, result.Verdict)
	require.Contains(t, result.Message, "no fixture check could be measured")

	absent := fixtureOutcome(t, nil, "")
	require.Equal(t, VerdictBlocked, absent.Verdict)
	require.Equal(t, "the preview harness reported no fixture checks", absent.Message)
	require.Empty(t, absent.Evidence)

	malformed := fixtureOutcome(t, nil, "fixture checks are malformed: no checks reported")
	require.Equal(t, VerdictBlocked, malformed.Verdict)
	require.Equal(t, "fixture checks are malformed: no checks reported", malformed.Message)
}

func TestRunnerRecordsOneFixtureResultPerExecutedStoryAndFoldsItIntoTheVerdict(t *testing.T) {
	root := components.Component{ID: "root", LibraryID: "rcl:root", Slug: "root", AssetKind: components.AssetKindComponent}
	contract := componentStory("clean")
	contract.Stories = append(contract.Stories, components.StoryDefinition{ID: "clipped", Name: "clipped"}, components.StoryDefinition{ID: "unreported", Name: "unreported"})
	runner := Runner{
		Assets:  assets{root: root, versions: map[string]components.ComponentVersion{"root@1.0.0": {ComponentID: "root", Version: "1.0.0", Content: "export const Root = () => null", ContentSHA256: "root"}}},
		Stories: stories{"root@1.0.0": contract},
		Executor: executor{results: map[string]StoryExecution{
			"rcl:root@1.0.0:clipped":    {Passed: true, Duration: time.Millisecond, AccessibilityJSON: `{"contract":"bas-accessibility-snapshot/v1"}`, Artifacts: []Artifact{{Reference: "test://capture"}}, FixtureChecks: withVerdict(t, "clip", FixtureCheckFail, `{"clipped":1,"sample":"cut"}`)},
			"rcl:root@1.0.0:unreported": {Passed: true, Duration: time.Millisecond, AccessibilityJSON: `{"contract":"bas-accessibility-snapshot/v1"}`, Artifacts: []Artifact{{Reference: "test://capture"}}},
		}},
	}
	report, err := runner.Run(context.Background(), Request{ComponentID: "root", Version: "1.0.0"})
	require.NoError(t, err)

	require.Equal(t, VerdictPassed, resultFor(t, report, StageFixture, "clean").Verdict)
	require.Equal(t, VerdictFailed, resultFor(t, report, StageFixture, "clipped").Verdict)
	require.Equal(t, VerdictBlocked, resultFor(t, report, StageFixture, "unreported").Verdict)
	for _, subject := range []string{"clean", "clipped", "unreported"} {
		require.Equal(t, VerdictPassed, resultFor(t, report, StageDeclared, subject).Verdict, "declared expectations are judged separately")
	}
	require.Equal(t, VerdictFailed, report.Verdict, "a failing fixture check fails the report")
	for _, result := range report.Results {
		if result.Stage == StageFixture {
			continue
		}
		for _, evidence := range result.Evidence {
			require.NotEqual(t, "fixture-checks", evidence.Kind, "measurements live on the fixture result, not duplicated on every stage")
		}
	}
}

func TestRunnerBlocksTheReportWhenAnExecutedStoryReportsNoFixtureChecks(t *testing.T) {
	root := components.Component{ID: "root", LibraryID: "rcl:root", Slug: "root", AssetKind: components.AssetKindComponent}
	runner := Runner{
		Assets:   assets{root: root, versions: map[string]components.ComponentVersion{"root@1.0.0": {ComponentID: "root", Version: "1.0.0", Content: "export const Root = () => null", ContentSHA256: "root"}}},
		Stories:  stories{"root@1.0.0": componentStory("only")},
		Executor: executor{results: map[string]StoryExecution{"rcl:root@1.0.0:only": {Passed: true, Duration: time.Millisecond, AccessibilityJSON: `{"contract":"bas-accessibility-snapshot/v1"}`, Artifacts: []Artifact{{Reference: "test://capture"}}}}},
	}
	report, err := runner.Run(context.Background(), Request{ComponentID: "root", Version: "1.0.0"})
	require.NoError(t, err)
	require.Equal(t, VerdictBlocked, report.Verdict, "an unmeasured fixture is never read as clean")
}

func TestRunnerGivesAStoryThatCouldNotRenderAFailedFixtureRow(t *testing.T) {
	root := components.Component{ID: "root", LibraryID: "rcl:root", Slug: "root", AssetKind: components.AssetKindComponent}
	contract := componentStory("renders")
	contract.Stories = append(contract.Stories, components.StoryDefinition{ID: "broken", Name: "broken"})
	runner := Runner{
		Assets:  assets{root: root, versions: map[string]components.ComponentVersion{"root@1.0.0": {ComponentID: "root", Version: "1.0.0", Content: "export const Root = () => null", ContentSHA256: "root"}}},
		Stories: stories{"root@1.0.0": contract},
		Executor: executor{
			results: map[string]StoryExecution{"rcl:root@1.0.0:renders": {Passed: true, Duration: time.Millisecond, AccessibilityJSON: `{"contract":"bas-accessibility-snapshot/v1"}`, Artifacts: []Artifact{{Reference: "test://capture"}}, FixtureChecks: cleanFixtureChecks()}},
			errs:    map[string]error{"rcl:root@1.0.0:broken": errors.New("harness completed without a story result")},
		},
	}
	report, err := runner.Run(context.Background(), Request{ComponentID: "root", Version: "1.0.0"})
	require.NoError(t, err)

	broken := resultFor(t, report, StageFixture, "broken")
	require.Equal(t, VerdictFailed, broken.Verdict, "a story that did not render fails its fixture row, so the rollup cannot count it clean")
	require.Contains(t, broken.Message, "story did not render: harness completed without a story result")
	require.Equal(t, notRenderedRemediation, broken.Remediation, "a story that never mounted has no layout or contrast to fix")
	require.Equal(t, resultFor(t, report, StageDeclared, "broken").Remediation, broken.Remediation, "the fixture row gives the same next step as the declared row")
	require.Len(t, broken.Evidence, 1)
	checks := broken.Evidence[0].FixtureChecks
	require.Len(t, checks.Checks, len(fixtureCheckIDs))
	for _, check := range checks.Checks {
		if check.ID == "render" {
			require.Equal(t, FixtureCheckFail, check.Verdict)
		} else {
			require.Equal(t, FixtureCheckUnmeasured, check.Verdict, check.ID)
		}
		require.Equal(t, FixtureReasonNotRendered, check.Reason, check.ID)
	}
	require.Equal(t, VerdictPassed, resultFor(t, report, StageFixture, "renders").Verdict)
	require.True(t, broken.Unrendered(), "no render, so no width readings to expect")
	require.False(t, resultFor(t, report, StageFixture, "renders").Unrendered())
}

func TestRunnerGivesEveryStoryABlockedFixtureRowWhenNoBrowserIsAvailable(t *testing.T) {
	root := components.Component{ID: "root", LibraryID: "rcl:root", Slug: "root", AssetKind: components.AssetKindComponent}
	runner := Runner{Assets: assets{root: root, versions: map[string]components.ComponentVersion{"root@1.0.0": {ComponentID: "root", Version: "1.0.0", Content: "export const Root = () => null", ContentSHA256: "root"}}}, Stories: stories{"root@1.0.0": componentStory("idle")}, Executor: executor{err: ExecutorUnavailableError{Err: errors.New("Chrome not found")}}}
	report, err := runner.Run(context.Background(), Request{ComponentID: "root", Version: "1.0.0"})
	require.NoError(t, err)
	row := resultFor(t, report, StageFixture, "idle")
	require.Equal(t, VerdictBlocked, row.Verdict, "no browser is not a failing fixture")
	require.Contains(t, row.Message, "Chrome not found")
	require.Equal(t, executorUnavailableRemediation, row.Remediation)
	require.Equal(t, FixtureReasonExecutorUnavailable, row.Evidence[0].FixtureChecks.Checks[0].Reason)
	require.True(t, row.Unrendered(), "a blocked natural row has no width readings to expect")
}

func TestRunnerSkipsFixtureChecksForPages(t *testing.T) {
	contract := components.StoryContract{SchemaVersion: 5, Kind: components.StoryKindPage, Route: "/coverage", Stories: []components.StoryDefinition{{ID: "ready", Name: "Ready", Role: "anatomy", Args: json.RawMessage(`{}`), Expect: []components.StoryExpectation{{Kind: "text", Value: "Coverage"}}}}}
	runner := Runner{Pages: func(context.Context, string) (components.PageStorySubject, error) {
		return components.PageStorySubject{Contract: &contract, Revision: "source-revision"}, nil
	}, Executor: executor{results: map[string]StoryExecution{"page:CoveragePage@workspace:ready": {Passed: true, Duration: time.Millisecond, AccessibilityJSON: `{"contract":"bas-accessibility-snapshot/v1"}`, Artifacts: []Artifact{{Reference: "test://capture"}}}}}}
	report, err := runner.Run(context.Background(), Request{ComponentID: "page:CoveragePage", Version: "workspace"})
	require.NoError(t, err)
	require.Equal(t, VerdictPassed, report.Verdict)
	for _, result := range report.Results {
		require.NotEqual(t, StageFixture, result.Stage, "a page is the application route, not a component fixture")
	}
}

// widthReadingJSON is what the harness reports for one story at a viewport
// width: only the two width-dependent checks, stamped with the width.
func widthReadingJSON(width int, clip, contain string) string {
	return `{"schema":"rcl-fixture-checks/v2","reading":"width","subject":{"width":` + strconv.Itoa(width) + `,"height":120},"typography":null,"checks":[` +
		`{"id":"clip","verdict":"` + clip + `","value":{"clipped":0,"sample":""}},` +
		`{"id":"contain","verdict":"` + contain + `","value":{"overflowX":` + strconv.Itoa(map[bool]int{true: 48}[contain == "fail"]) + `}}],` +
		`"environment":{"theme":"system","dir":"ltr","motion":"reduce","textScale":1,"width":` + strconv.Itoa(width) + `}}`
}

func TestDecodeBASStoryResultKeepsOneReadableReadingPerWidth(t *testing.T) {
	payload := `{"passed":true,"failures":[],"fixtureChecks":` + harnessChecks + `,"widthChecks":[` +
		widthReadingJSON(320, "pass", "pass") + `,` +
		widthReadingJSON(320, "fail", "pass") + `,` + // a duplicate width: the first reading stands
		`{"schema":"rcl-fixture-checks/v1","checks":[]},` + // unreadable
		strings.Replace(widthReadingJSON(390, "pass", "pass"), `,"width":390`, ``, 1) + `,` + // no width stated
		widthReadingJSON(390, "pass", "fail") + `]}`
	result, err := decodeBASStoryResult(`<pre id="rcl-story-result">` + payload + `</pre>`)
	require.NoError(t, err)
	require.Len(t, result.WidthChecks, 2, "a reading the harness did not deliver properly is absent, so its width is unmeasured")
	require.Equal(t, 320, result.WidthChecks[0].Width())
	require.Equal(t, "width", result.WidthChecks[0].Row())
	require.Equal(t, FixtureCheckPass, result.WidthChecks[0].Checks[0].Verdict, "the first reading of a width stands")
	require.Equal(t, 390, result.WidthChecks[1].Width())
	require.Equal(t, FixtureCheckFail, result.WidthChecks[1].Checks[1].Verdict)
	require.Zero(t, result.FixtureChecks.Width(), "the natural reading carries no width")

	legacy, err := decodeBASStoryResult(`<pre id="rcl-story-result">{"passed":true,"failures":[],"fixtureChecks":` + harnessChecks + `}</pre>`)
	require.NoError(t, err)
	require.Empty(t, legacy.WidthChecks, "a harness without width readings leaves every width unmeasured")
}

func TestAWidthReadingMustAnswerOnlyTheWidthDependentChecks(t *testing.T) {
	partial := `{"schema":"rcl-fixture-checks/v2","reading":"width","subject":{"width":320,"height":50},"typography":null,"checks":[{"id":"clip","verdict":"pass"}],"environment":{"theme":"system","dir":"ltr","motion":"reduce","textScale":1,"width":320}}`
	reading, note := decodeFixtureChecks(json.RawMessage(partial))
	require.Empty(t, note)
	require.Len(t, reading.Checks, 2, "contrast, touch and the rest are not asked of a width reading")
	require.Equal(t, "contain", reading.Checks[1].ID)
	require.Equal(t, FixtureCheckUnmeasured, reading.Checks[1].Verdict, "a missing width check can never read as clean")
	require.Equal(t, "not-reported", reading.Checks[1].Reason)
}

func TestRunnerRecordsAFixtureRowPerWidthBesideTheNaturalOne(t *testing.T) {
	root := components.Component{ID: "root", LibraryID: "rcl:root", Slug: "root", AssetKind: components.AssetKindComponent}
	contract := componentStory("default")
	contract.Stories = append(contract.Stories, components.StoryDefinition{ID: "wide", Name: "wide"})
	reading := func(width int, contain string) *FixtureChecks {
		checks, note := decodeFixtureChecks(json.RawMessage(widthReadingJSON(width, "pass", contain)))
		require.Empty(t, note)
		return checks
	}
	good := StoryExecution{Passed: true, Duration: time.Millisecond, AccessibilityJSON: `{"contract":"bas-accessibility-snapshot/v1"}`, Artifacts: []Artifact{{Reference: "test://capture"}}, FixtureChecks: cleanFixtureChecks()}
	withWidths := good
	withWidths.WidthChecks = []*FixtureChecks{reading(320, "pass"), reading(390, "pass")}
	spilling := good
	spilling.WidthChecks = []*FixtureChecks{reading(320, "fail"), reading(390, "pass")}
	runner := Runner{
		Assets:   assets{root: root, versions: map[string]components.ComponentVersion{"root@1.0.0": {ComponentID: "root", Version: "1.0.0", Content: "export const Root = () => null", ContentSHA256: "root"}}},
		Stories:  stories{"root@1.0.0": contract},
		Executor: executor{results: map[string]StoryExecution{"rcl:root@1.0.0:default": withWidths, "rcl:root@1.0.0:wide": spilling}},
	}
	report, err := runner.Run(context.Background(), Request{ComponentID: "root", Version: "1.0.0"})
	require.NoError(t, err)

	widths := map[string]map[int]Result{}
	for _, result := range report.Results {
		if result.Stage != StageFixture {
			continue
		}
		require.NotNil(t, result.Evidence[0].FixtureChecks, "every fixture row carries its measurement")
		if widths[result.Subject] == nil {
			widths[result.Subject] = map[int]Result{}
		}
		widths[result.Subject][result.FixtureWidth()] = result
	}
	for _, story := range []string{"default", "wide"} {
		require.Len(t, widths[story], 3, "natural size plus 320 and 390 for %s", story)
		require.Equal(t, VerdictPassed, widths[story][0].Verdict)
	}
	require.Equal(t, VerdictPassed, widths["default"][320].Verdict)
	require.Equal(t, VerdictFailed, widths["wide"][320].Verdict)
	require.Equal(t, "at 320px: content spills 48px outside the component", widths["wide"][320].Message)
	require.Equal(t, VerdictPassed, widths["wide"][390].Verdict)
	require.Equal(t, VerdictFailed, report.Verdict, "a fixture that spills at a required width fails the report")
	require.Zero(t, Result{Stage: StageDeclared, Evidence: widths["wide"][320].Evidence}.FixtureWidth(), "only fixture rows have a width")
}

// stressReadingJSON is the harness's stress reading: the two width-dependent
// checks at the natural width, identified by its explicit reading kind.
func stressReadingJSON(clip, contain string) string {
	return `{"schema":"rcl-fixture-checks/v2","reading":"stress","subject":{"width":200,"height":40},"typography":null,"checks":[` +
		`{"id":"clip","verdict":"` + clip + `","value":{"clipped":1,"sample":"Label"}},` +
		`{"id":"contain","verdict":"` + contain + `","value":{"overflowX":0}}],` +
		`"environment":{"theme":"system","dir":"ltr","motion":"reduce","textScale":1}}`
}

func TestDecodeBASStoryResultReadsOnlyAReadingThatStatesItIsTheStressReading(t *testing.T) {
	decode := func(stress string) StoryExecution {
		payload := `{"passed":true,"failures":[],"fixtureChecks":` + harnessChecks + stress + `}`
		result, err := decodeBASStoryResult(`<pre id="rcl-story-result">` + payload + `</pre>`)
		require.NoError(t, err)
		return result
	}
	read := decode(`,"stressCheck":` + stressReadingJSON("fail", "pass"))
	require.NotNil(t, read.StressCheck)
	require.True(t, read.StressCheck.Stress())
	require.Equal(t, "stress", read.StressCheck.Row())
	require.Zero(t, read.StressCheck.Width())
	require.Equal(t, FixtureCheckFail, read.StressCheck.Checks[0].Verdict)
	require.Nil(t, decode("").StressCheck, "a harness without a stress reading leaves it absent")
	require.Nil(t, decode(`,"stressCheck":`+widthReadingJSON(320, "pass", "pass")).StressCheck, "a width reading is not the stress reading")
	legacyKind := strings.Replace(stressReadingJSON("pass", "pass"), `"environment":{"theme":`, `"environment":{"stress":true,"theme":`, 1)
	// The old environment flag is not part of v2's reading contract.
	require.Nil(t, decode(`,"stressCheck":`+legacyKind).StressCheck)
	require.Nil(t, decode(`,"stressCheck":{"schema":"rcl-fixture-checks/v1","checks":[]}`).StressCheck)

	partial := `{"schema":"rcl-fixture-checks/v2","reading":"stress","subject":{"width":1,"height":1},"checks":[{"id":"clip","verdict":"pass"}],"environment":{"theme":"system","dir":"ltr","motion":"reduce","textScale":1}}`
	reading := decode(`,"stressCheck":` + partial).StressCheck
	require.Len(t, reading.Checks, 2, "the stress reading answers only clip and contain")
	require.Equal(t, FixtureCheckUnmeasured, reading.Checks[1].Verdict, "a missing check never reads as clean")
}

func TestRunnerRecordsTheStressReadingAsItsOwnFixtureRowAndItCanFailTheReport(t *testing.T) {
	root := components.Component{ID: "root", LibraryID: "rcl:root", Slug: "root", AssetKind: components.AssetKindComponent}
	stress, note := decodeFixtureChecks(json.RawMessage(stressReadingJSON("fail", "pass")))
	require.Empty(t, note)
	execution := StoryExecution{Passed: true, Duration: time.Millisecond, AccessibilityJSON: `{"contract":"bas-accessibility-snapshot/v1"}`, Artifacts: []Artifact{{Reference: "test://capture"}}, FixtureChecks: cleanFixtureChecks(), StressCheck: stress}
	runner := Runner{
		Assets:   assets{root: root, versions: map[string]components.ComponentVersion{"root@1.0.0": {ComponentID: "root", Version: "1.0.0", Content: "export const Root = () => null", ContentSHA256: "root"}}},
		Stories:  stories{"root@1.0.0": componentStory("default")},
		Executor: executor{results: map[string]StoryExecution{"rcl:root@1.0.0:default": execution}},
	}
	report, err := runner.Run(context.Background(), Request{ComponentID: "root", Version: "1.0.0"})
	require.NoError(t, err)

	var natural, stressed []Result
	for _, result := range report.Results {
		switch {
		case result.Stage != StageFixture:
		case result.FixtureStress():
			stressed = append(stressed, result)
		default:
			natural = append(natural, result)
		}
	}
	require.Len(t, natural, 1)
	require.Len(t, stressed, 1)
	require.Equal(t, VerdictPassed, natural[0].Verdict)
	require.Zero(t, stressed[0].FixtureWidth(), "the stress reading is at the natural width")
	require.False(t, stressed[0].Unrendered())
	require.Equal(t, VerdictFailed, stressed[0].Verdict)
	require.Equal(t, `with a 48-character word appended to every text: 1 text element(s) cut off, e.g. "Label"`, stressed[0].Message)
	require.Equal(t, stressRemediation, stressed[0].Remediation)
	require.Equal(t, VerdictFailed, report.Verdict, "a component that breaks on a long word fails")
}

func TestOnlyTheNaturalReadingCarriesTheDOMFingerprint(t *testing.T) {
	natural := withVerdict(t, "render", FixtureCheckPass, `{"domHash":"0123456789abcdef"}`)
	require.Equal(t, "0123456789abcdef", natural.DOMHash())
	require.Empty(t, cleanFixtureChecks().DOMHash(), "a harness that does not state it leaves it empty")
	atWidth, _ := decodeFixtureChecks(json.RawMessage(strings.Replace(widthReadingJSON(320, "pass", "pass"), `"checks":[`, `"checks":[{"id":"render","verdict":"pass","value":{"domHash":"ffffffffffffffff"}},`, 1)))
	require.Empty(t, atWidth.DOMHash(), "a re-measurement never stands for the story's DOM")
}

func TestTheRenderCheckCarriesBothFingerprintsOnTheNaturalReadingOnly(t *testing.T) {
	natural := withVerdict(t, "render", FixtureCheckPass, `{"domHash":"0123456789abcdef","drawnHash":"fedcba9876543210"}`)
	require.Equal(t, "0123456789abcdef", natural.DOMHash())
	require.Equal(t, "fedcba9876543210", natural.DrawnHash())
	structural := withVerdict(t, "render", FixtureCheckPass, `{"domHash":"0123456789abcdef"}`)
	require.Equal(t, "0123456789abcdef", structural.DOMHash())
	require.Empty(t, structural.DrawnHash(), "a harness that does not state the drawn hash leaves it empty, so no judgment can use it")
	require.Empty(t, cleanFixtureChecks().DrawnHash())
	stress := strings.Replace(stressReadingJSON("pass", "pass"), `"checks":[`, `"checks":[{"id":"render","verdict":"pass","value":{"domHash":"ffffffffffffffff","drawnHash":"eeeeeeeeeeeeeeee"}},`, 1)
	reading, _ := decodeFixtureChecks(json.RawMessage(stress))
	require.Empty(t, reading.DrawnHash(), "a stress reading never stands for the story's drawing")
	atWidth, _ := decodeFixtureChecks(json.RawMessage(strings.Replace(widthReadingJSON(320, "pass", "pass"), `"checks":[`, `"checks":[{"id":"render","verdict":"pass","value":{"drawnHash":"eeeeeeeeeeeeeeee"}},`, 1)))
	require.Empty(t, atWidth.DrawnHash(), "a re-measurement never stands for the story's drawing")
}

func TestAStoryWithNoTextToStressAnswersWithAGapNotASilence(t *testing.T) {
	raw := `{"schema":"rcl-fixture-checks/v2","reading":"stress","subject":{"width":20,"height":20},"checks":[` +
		`{"id":"clip","verdict":"na","reason":"stress-no-text"},{"id":"contain","verdict":"na","reason":"stress-no-text"}],` +
		`"environment":{"theme":"system","dir":"ltr","motion":"reduce","textScale":1}}`
	reading := decodeStressCheck(json.RawMessage(raw))
	require.NotNil(t, reading, "the gap is a reading the runner keeps")
	row := stressFixtureResult(components.Component{}, components.ComponentVersion{}, components.StoryDefinition{ID: "default"}, reading)
	require.True(t, row.FixtureStress())
	require.NotEqual(t, VerdictFailed, row.Verdict)
	require.Contains(t, row.Message, "no text to lengthen")
	require.NotContains(t, row.Message, "48-character", "the row must not claim a word was appended")
	partial := strings.Replace(raw, `{"id":"contain","verdict":"na","reason":"stress-no-text"}`, `{"id":"contain","verdict":"na","reason":"already-failing"}`, 1)
	mixed := decodeStressCheck(json.RawMessage(partial))
	require.False(t, mixed.noStressText(), "only a reading with nothing to lengthen says so")
}

// squeezeReadingJSON is the harness's squeezed reading: the words check at the
// natural width, identified by its explicit reading kind.
func squeezeReadingJSON(verdict, reason string) string {
	return `{"schema":"rcl-fixture-checks/v2","reading":"squeeze","subject":{"width":46,"height":40},"typography":null,"checks":[` +
		`{"id":"words","verdict":"` + verdict + `","reason":"` + reason + `","value":{"words":1,"split":1,"sample":"Esc"}}],` +
		`"environment":{"theme":"system","dir":"ltr","motion":"reduce","textScale":1}}`
}

func TestDecodeBASStoryResultReadsOnlyAReadingThatStatesItIsTheSqueezedReading(t *testing.T) {
	decode := func(squeeze string) StoryExecution {
		payload := `{"passed":true,"failures":[],"fixtureChecks":` + harnessChecks + squeeze + `}`
		result, err := decodeBASStoryResult(`<pre id="rcl-story-result">` + payload + `</pre>`)
		require.NoError(t, err)
		return result
	}
	read := decode(`,"squeezeCheck":` + squeezeReadingJSON("fail", "split-word"))
	require.NotNil(t, read.SqueezeCheck)
	require.True(t, read.SqueezeCheck.Squeeze())
	require.Equal(t, "squeeze", read.SqueezeCheck.Row())
	require.Equal(t, FixtureCheckFail, read.SqueezeCheck.Verdict, "Go rolls the reading up")
	require.Nil(t, read.StressCheck, "a squeezed reading is not the stress reading")
	require.Nil(t, decode("").SqueezeCheck, "a harness without the reading leaves it absent")
	require.Nil(t, decode(`,"squeezeCheck":`+widthReadingJSON(320, "pass", "pass")).SqueezeCheck, "a width reading is not the squeezed reading")
	require.Nil(t, decode(`,"squeezeCheck":`+strings.Replace(squeezeReadingJSON("pass", ""), `"reading":"squeeze"`, `"reading":"natural"`, 1)).SqueezeCheck)
	require.Nil(t, decode(`,"stressCheck":`+squeezeReadingJSON("pass", "")).StressCheck, "a squeezed reading is never read as stress")
	legacyKind := strings.Replace(squeezeReadingJSON("pass", ""), `"environment":{"theme":`, `"environment":{"squeeze":true,"theme":`, 1)
	require.Nil(t, decode(`,"squeezeCheck":`+legacyKind).SqueezeCheck, "v2 carries the reading kind at the top level")
	require.False(t, read.SqueezeCheck.natural())
	require.Equal(t, squeezeCheckIDs, read.SqueezeCheck.expectedCheckIDs())
}

func TestASplitWordFailsTheFixtureWithTheSqueezeRemediation(t *testing.T) {
	natural := withVerdict(t, "words", FixtureCheckFail, `{"words":3,"split":1,"overlong":0,"sample":"Es…"}`)
	row := fixtureOutcome(t, natural, "")
	require.Equal(t, VerdictFailed, row.Verdict)
	require.Equal(t, `1 word(s) split across lines, e.g. "Es…"`, row.Message)
	require.Equal(t, squeezeRemediation, row.Remediation)

	squeezed, _ := decodeFixtureChecks(json.RawMessage(squeezeReadingJSON("fail", "split-word")))
	squeeze := squeezeFixtureResult(components.Component{}, components.ComponentVersion{}, components.StoryDefinition{ID: "default"}, squeezed)
	require.True(t, squeeze.FixtureSqueeze())
	require.False(t, squeeze.FixtureStress())
	require.Zero(t, squeeze.FixtureWidth())
	require.False(t, squeeze.Unrendered(), "a re-measurement is never the story's missing render")
	require.Equal(t, VerdictFailed, squeeze.Verdict)
	require.Equal(t, `in a row that gives it half the width it asks for: 1 word(s) split across lines, e.g. "Esc"`, squeeze.Message)
	require.Equal(t, squeezeRemediation, squeeze.Remediation)

	gap, _ := decodeFixtureChecks(json.RawMessage(squeezeReadingJSON("na", "no-row")))
	row = squeezeFixtureResult(components.Component{}, components.ComponentVersion{}, components.StoryDefinition{ID: "default"}, gap)
	require.Equal(t, VerdictPassed, row.Verdict)
	require.Equal(t, "nothing to squeeze: the subject shows no text laid out in a row", row.Message)
}

func TestRunnerRecordsTheSqueezedReadingAsItsOwnFixtureRowAndItCanFailTheReport(t *testing.T) {
	root := components.Component{ID: "root", LibraryID: "rcl:root", Slug: "root", AssetKind: components.AssetKindComponent}
	squeezed, note := decodeFixtureChecks(json.RawMessage(squeezeReadingJSON("fail", "split-word")))
	require.Empty(t, note)
	execution := StoryExecution{Passed: true, Duration: time.Millisecond, AccessibilityJSON: `{"contract":"bas-accessibility-snapshot/v1"}`, Artifacts: []Artifact{{Reference: "test://capture"}}, FixtureChecks: cleanFixtureChecks(), SqueezeCheck: squeezed}
	runner := Runner{
		Assets:   assets{root: root, versions: map[string]components.ComponentVersion{"root@1.0.0": {ComponentID: "root", Version: "1.0.0", Content: "export const Root = () => null", ContentSHA256: "root"}}},
		Stories:  stories{"root@1.0.0": componentStory("default")},
		Executor: executor{results: map[string]StoryExecution{"rcl:root@1.0.0:default": execution}},
	}
	report, err := runner.Run(context.Background(), Request{ComponentID: "root", Version: "1.0.0"})
	require.NoError(t, err)
	var natural, squeeze []Result
	for _, result := range report.Results {
		switch {
		case result.Stage != StageFixture:
		case result.FixtureSqueeze():
			squeeze = append(squeeze, result)
		default:
			natural = append(natural, result)
		}
	}
	require.Len(t, natural, 1)
	require.Len(t, squeeze, 1)
	require.Equal(t, VerdictPassed, natural[0].Verdict)
	require.Equal(t, VerdictFailed, squeeze[0].Verdict)
	require.Equal(t, VerdictFailed, report.Verdict, "a component whose words split when squeezed fails")
}

func TestDecodeBASStoryResultKeepsOneReadableReadingPerAliasedOption(t *testing.T) {
	decode := func(readings ...json.RawMessage) StoryExecution {
		payload := `{"passed":true,"failures":[],"fixtureChecks":` + harnessChecks + `,"aliasChecks":` + string(mustJSON(t, readings)) + `}`
		result, err := decodeBASStoryResult(`<pre id="rcl-story-result">` + payload + `</pre>`)
		require.NoError(t, err)
		return result
	}
	held := aliasReading("tone", "primary", "default", FixtureCheckPass, "")
	contradicted := aliasReading("tone", "primary", "default", FixtureCheckFail, "draws-differently")
	quiet := aliasReading("tone", "quiet", "default", FixtureCheckFail, "draws-differently")
	execution := decode(held, contradicted, quiet)
	require.Len(t, execution.AliasChecks, 2, "the first reading of an option stands")
	require.Equal(t, &FixtureAlias{Prop: "tone", Option: "primary", SameAs: "default"}, execution.AliasChecks[0].Alias())
	require.Equal(t, "alias", execution.AliasChecks[0].Row())
	require.Equal(t, FixtureCheckPass, execution.AliasChecks[0].Verdict)
	require.Equal(t, FixtureCheckFail, execution.AliasChecks[1].Verdict)
	require.Empty(t, decode().AliasChecks, "a story with no aliases has none")
	require.Empty(t, decode(aliasReading("", "primary", "default", FixtureCheckPass, "")).AliasChecks, "a reading that does not state its claim is dropped")
	require.Empty(t, decode(json.RawMessage(squeezeReadingJSON("pass", ""))).AliasChecks, "a squeezed reading is not an alias reading")
	require.Empty(t, decode(json.RawMessage(strings.Replace(string(held), `"reading":"alias"`, `"reading":"stress"`, 1))).AliasChecks, "an alias claim cannot change the explicit reading kind")
	require.Nil(t, decodeSqueezeCheck(held), "an alias reading is never read as squeezed")
	require.Nil(t, decodeStressCheck(held), "or as stress")
	require.False(t, execution.AliasChecks[0].natural())
	require.Equal(t, aliasCheckIDs, execution.AliasChecks[0].expectedCheckIDs())
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	require.NoError(t, err)
	return raw
}

func TestAContradictedAliasIsItsOwnFailingRowWithTheClaimInItsMessage(t *testing.T) {
	asset, version, definition := components.Component{LibraryID: "rcl:button"}, components.ComponentVersion{Version: "2.0.0"}, components.StoryDefinition{ID: "default"}
	contradicted, _ := decodeFixtureChecks(aliasReading("tone", "primary", "default", FixtureCheckFail, "draws-differently"))
	row := aliasFixtureResult(asset, version, definition, contradicted)
	require.Equal(t, &FixtureAlias{Prop: "tone", Option: "primary", SameAs: "default"}, row.FixtureAlias())
	require.False(t, row.FixtureStress())
	require.False(t, row.FixtureSqueeze())
	require.Zero(t, row.FixtureWidth())
	require.False(t, row.Unrendered(), "a re-measurement is never the story's missing render")
	require.Equal(t, VerdictFailed, row.Verdict)
	require.Equal(t, "alias tone=primary as tone=default: tone=primary draws differently from tone=default", row.Message)
	require.Equal(t, aliasRemediation, row.Remediation)

	held, _ := decodeFixtureChecks(aliasReading("tone", "primary", "default", FixtureCheckPass, ""))
	require.Equal(t, VerdictPassed, aliasFixtureResult(asset, version, definition, held).Verdict)
	untried, _ := decodeFixtureChecks(aliasReading("tone", "primary", "default", FixtureCheckUnmeasured, "unstable-render"))
	require.Equal(t, VerdictBlocked, aliasFixtureResult(asset, version, definition, untried).Verdict, "a claim that could not be tried is never passed")
	require.Zero(t, Result{Stage: StageFixture}.FixtureWidth())
	require.Nil(t, Result{Stage: StageFixture}.FixtureAlias())
}

func TestRunnerRecordsEachAliasReadingAsItsOwnFixtureRow(t *testing.T) {
	root := components.Component{ID: "root", LibraryID: "rcl:root", Slug: "root", AssetKind: components.AssetKindComponent}
	contradicted, _ := decodeFixtureChecks(aliasReading("tone", "primary", "default", FixtureCheckFail, "draws-differently"))
	held, _ := decodeFixtureChecks(aliasReading("tone", "quiet", "default", FixtureCheckPass, ""))
	execution := StoryExecution{Passed: true, Duration: time.Millisecond, AccessibilityJSON: `{"contract":"bas-accessibility-snapshot/v1"}`, Artifacts: []Artifact{{Reference: "test://capture"}}, FixtureChecks: cleanFixtureChecks(), AliasChecks: []*FixtureChecks{contradicted, held}}
	runner := Runner{
		Assets:   assets{root: root, versions: map[string]components.ComponentVersion{"root@1.0.0": {ComponentID: "root", Version: "1.0.0", Content: "export const Root = () => null", ContentSHA256: "root"}}},
		Stories:  stories{"root@1.0.0": componentStory("default")},
		Executor: executor{results: map[string]StoryExecution{"rcl:root@1.0.0:default": execution}},
	}
	report, err := runner.Run(context.Background(), Request{ComponentID: "root", Version: "1.0.0"})
	require.NoError(t, err)
	var natural, aliases []Result
	for _, result := range report.Results {
		switch {
		case result.Stage != StageFixture:
		case result.FixtureAlias() != nil:
			aliases = append(aliases, result)
		default:
			natural = append(natural, result)
		}
	}
	require.Len(t, natural, 1)
	require.Len(t, aliases, 2)
	require.Equal(t, VerdictFailed, report.Verdict, "an alias the drawings contradict fails the test")
}

func TestRollupIsTheWorstCheckAndNeverPassesOverAMissingOne(t *testing.T) {
	const pass, warn, fail, na, unmeasured = FixtureCheckPass, FixtureCheckWarn, FixtureCheckFail, FixtureCheckNA, FixtureCheckUnmeasured
	for _, tc := range []struct {
		name     string
		verdicts []FixtureCheckVerdict
		want     FixtureCheckVerdict
		result   Verdict
	}{
		{"all pass", []FixtureCheckVerdict{pass, pass}, pass, VerdictPassed},
		{"a fail beats everything", []FixtureCheckVerdict{pass, warn, unmeasured, na, fail}, fail, VerdictFailed},
		{"a warn beats unmeasured and pass", []FixtureCheckVerdict{pass, unmeasured, warn}, warn, VerdictPassed},
		{"unmeasured is never read as pass", []FixtureCheckVerdict{pass, unmeasured, na}, unmeasured, VerdictPassed},
		{"nothing measured", []FixtureCheckVerdict{unmeasured, unmeasured}, unmeasured, VerdictBlocked},
		{"a pass among na is pass", []FixtureCheckVerdict{na, pass, na}, pass, VerdictPassed},
		{"every check na is na", []FixtureCheckVerdict{na, na}, na, VerdictPassed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checks := &FixtureChecks{Schema: FixtureChecksSchema, Reading: FixtureReadingNatural}
			for index, verdict := range tc.verdicts {
				checks.Checks = append(checks.Checks, FixtureCheck{ID: fixtureCheckIDs[index], Verdict: verdict})
			}
			require.Equal(t, tc.want, checks.Rollup())
			row := fixtureResult(components.Component{}, components.ComponentVersion{}, components.StoryDefinition{ID: "default"}, StoryExecution{FixtureChecks: checks})
			require.Equal(t, tc.result, row.Verdict, "the result and the reading's verdict come from the same checks")
			require.Equal(t, tc.want == fail, row.Verdict == VerdictFailed, "a result fails exactly when the reading's verdict is fail")
		})
	}
}

func TestSynthesizedMissingRenderRowsCarryTheNaturalReadingKind(t *testing.T) {
	for _, tc := range []struct {
		name   string
		failed bool
		reason string
		want   FixtureCheckVerdict
	}{
		{name: "render failure", failed: true, reason: FixtureReasonNotRendered, want: FixtureCheckFail},
		{name: "no browser", failed: false, reason: FixtureReasonExecutorUnavailable, want: FixtureCheckUnmeasured},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checks := unrenderedFixtureChecks(tc.failed, tc.reason)
			row := fixtureResult(components.Component{}, components.ComponentVersion{}, components.StoryDefinition{ID: "default"}, StoryExecution{FixtureChecks: checks})
			require.Equal(t, FixtureReadingNatural, checks.Reading)
			require.Nil(t, checks.Subject, "a synthesized missing render has no subject measurement")
			require.Equal(t, tc.want, checks.Rollup())
			require.True(t, row.Unrendered())
			raw, err := json.Marshal(row)
			require.NoError(t, err)
			require.Contains(t, string(raw), `"reading":"natural"`)
		})
	}
}

func TestEveryDecodedReadingCarriesGosVerdictNotTheHarnesss(t *testing.T) {
	// The harness states a verdict of its own; Go discards it.
	boasting := strings.Replace(harnessChecks, `"checks":[`, `"verdict":"pass","checks":[`, 1)
	natural, _ := decodeFixtureChecks(json.RawMessage(strings.Replace(boasting, `{"id":"contrast","verdict":"pass"`, `{"id":"contrast","verdict":"warn"`, 1)))
	require.NotNil(t, natural)
	require.Equal(t, FixtureCheckWarn, natural.Verdict)

	width, _ := decodeFixtureChecks(json.RawMessage(widthReadingJSON(320, "pass", "fail")))
	require.Equal(t, FixtureCheckFail, width.Verdict)
	stress := decodeStressCheck(json.RawMessage(stressReadingJSON("pass", "pass")))
	require.Equal(t, FixtureCheckPass, stress.Verdict)

	partial, _ := decodeFixtureChecks(json.RawMessage(`{"schema":"rcl-fixture-checks/v2","reading":"width","subject":{"width":1,"height":1},"checks":[{"id":"clip","verdict":"pass"}],"environment":{"theme":"system","dir":"ltr","motion":"reduce","textScale":1,"width":390}}`))
	require.Equal(t, FixtureCheckUnmeasured, partial.Verdict, "a check the harness did not report is unmeasured, so the reading is too")

	require.Equal(t, FixtureCheckFail, unrenderedFixtureChecks(true, FixtureReasonNotRendered).Verdict)
	require.Equal(t, FixtureCheckUnmeasured, unrenderedFixtureChecks(false, FixtureReasonExecutorUnavailable).Verdict)

	raw, err := json.Marshal(natural)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"verdict":"warn"`)
	var stored FixtureChecks
	require.NoError(t, json.Unmarshal([]byte(strings.Replace(string(raw), `,"verdict":"warn","environment"`, `,"environment"`, 1)), &stored))
	require.Empty(t, stored.Verdict, "a report stored before the field existed reads as not known")
}

func TestDescribeContainNamesWhetherTheContentOrTheWholeComponentOverflows(t *testing.T) {
	require.Equal(t, "content spills 48px outside the component", describeFixtureCheck(FixtureCheck{ID: "contain", Value: json.RawMessage(`{"overflowX":48,"viewportX":0}`)}))
	require.Equal(t, "component extends 40px past the viewport", describeFixtureCheck(FixtureCheck{ID: "contain", Value: json.RawMessage(`{"overflowX":0,"viewportX":40}`)}))
}

func TestContextFaultDescribesAFailedContextCheckOfTheNaturalReadingOnly(t *testing.T) {
	failed := withVerdict(t, "context", FixtureCheckFail, `{"text":3,"boxes":1,"sample":["Dashboard"]}`)
	failed.Checks[len(failed.Checks)-1].Reason = "outside-subject"
	require.Equal(t, `3 text and 1 box element(s) outside the component, e.g. "Dashboard"`, failed.ContextFault())
	require.Empty(t, cleanFixtureChecks().ContextFault(), "a passing context check is no fault")
	require.Empty(t, withVerdict(t, "context", FixtureCheckWarn, `{"text":0,"boxes":2}`).ContextFault(), "a box-only warning is not a fault")
	atWidth, _ := decodeFixtureChecks(json.RawMessage(strings.Replace(widthReadingJSON(320, "pass", "pass"), `"checks":[`, `"checks":[{"id":"context","verdict":"fail","reason":"outside-subject","value":{"text":9,"boxes":9}},`, 1)))
	require.Empty(t, atWidth.ContextFault(), "a re-measurement never stands for the story")
}
