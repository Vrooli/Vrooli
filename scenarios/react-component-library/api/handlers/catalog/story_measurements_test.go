package catalog

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	componenttests "react-component-library/internal/componenttests"
	"react-component-library/internal/gates"
)

func fixtureRow(subject string, width int, stress bool, drawnHash string, extra ...componenttests.FixtureCheck) componenttests.Result {
	reading := componenttests.FixtureReadingNatural
	if width > 0 {
		reading = componenttests.FixtureReadingWidth
	} else if stress {
		reading = componenttests.FixtureReadingStress
	}
	checks := &componenttests.FixtureChecks{
		Schema:      componenttests.FixtureChecksSchema,
		Reading:     reading,
		Environment: &componenttests.FixtureEnvironment{Width: width},
		Checks:      append([]componenttests.FixtureCheck{{ID: "render", Verdict: componenttests.FixtureCheckPass, Value: json.RawMessage(`{"drawnHash":"` + drawnHash + `"}`)}}, extra...),
	}
	return componenttests.Result{Stage: componenttests.StageFixture, AssetLibraryID: "lib:Card", Version: "1.0.0", Subject: subject, Evidence: []componenttests.Evidence{{Kind: "fixture", FixtureChecks: checks}}}
}

func TestStoryMeasurementsReadsTheNaturalReadingOfTheCurrentReport(t *testing.T) {
	h := &handler{}
	h.checkTest = func(_ context.Context, request componenttests.Request) (componenttests.Report, bool, error) {
		require.Equal(t, componenttests.Request{ComponentID: "lib:Card", Version: "1.0.0"}, request, "a read-only gate reads the report of the version it judges, never the closure")
		return componenttests.Report{Results: []componenttests.Result{
			fixtureRow("default", 0, false, "aaaa"),
			fixtureRow("default", 320, false, "ignored-width"),
			fixtureRow("default", 0, true, "ignored-stress"),
			fixtureRow("loud", 0, false, "bbbb"),
			fixtureRow("wrapped", 0, false, "cccc", componenttests.FixtureCheck{ID: "context", Verdict: componenttests.FixtureCheckFail, Reason: "outside-subject", Value: json.RawMessage(`{"text":3,"boxes":1,"sample":["Dashboard"]}`)}),
			fixtureRow("wrapped", 320, false, "", componenttests.FixtureCheck{ID: "context", Verdict: componenttests.FixtureCheckFail, Reason: "outside-subject", Value: json.RawMessage(`{"text":9,"boxes":9}`)}),
			{Stage: componenttests.StageDeclared, AssetLibraryID: "lib:Card", Version: "1.0.0", Subject: "other"},
		}}, true, nil
	}
	measured, err := h.storyMeasurements(context.Background(), "lib:Card", "1.0.0")
	require.NoError(t, err)
	for id, measurement := range measured {
		measurement.Rows = nil // the rows have their own test below
		measured[id] = measurement
	}
	require.Equal(t, map[string]gates.StoryMeasurement{
		"default": {Drawn: "aaaa"},
		"loud":    {Drawn: "bbbb"},
		"wrapped": {Drawn: "cccc", ContextFault: `3 text and 1 box element(s) outside the component, e.g. "Dashboard"`},
	}, measured, "only the natural reading speaks for a story")

	h.checkTest = func(context.Context, componenttests.Request) (componenttests.Report, bool, error) {
		return componenttests.Report{}, false, nil
	}
	measured, err = h.storyMeasurements(context.Background(), "lib:Card", "1.0.0")
	require.NoError(t, err)
	require.Empty(t, measured, "no current report means nothing was measured")

	require.Empty(t, mustHashes(t, &handler{}), "a handler without a component-test service has no evidence")
}

func mustHashes(t *testing.T, h *handler) map[string]gates.StoryMeasurement {
	t.Helper()
	hashes, err := h.storyMeasurements(context.Background(), "lib:Card", "1.0.0")
	require.NoError(t, err)
	return hashes
}

func behaviorRow(subject string, evidence ...componenttests.Evidence) componenttests.Result {
	return componenttests.Result{Stage: componenttests.StageDeclared, AssetLibraryID: "lib:Card", Version: "1.0.0", Subject: subject, Evidence: evidence}
}

func TestStoryMeasurementsReadsTheDeclaredBehaviorOfTheSameCurrentReport(t *testing.T) {
	h := &handler{}
	calls := 0
	h.checkTest = func(context.Context, componenttests.Request) (componenttests.Report, bool, error) {
		calls++
		return componenttests.Report{Results: []componenttests.Result{
			fixtureRow("default", 0, false, "aaaa"),
			behaviorRow("default",
				componenttests.Evidence{Kind: "console", Console: &componenttests.ConsoleEvidence{ConsoleErrors: []string{"Warning: key"}, FailedRequests: []string{"/a.js"}}},
				componenttests.Evidence{Kind: "performance", Performance: &componenttests.PerformanceEvidence{MountMS: 3.5, CommitCount: 2, NodeCount: 9}}),
			behaviorRow("clean", componenttests.Evidence{Kind: "console", Console: &componenttests.ConsoleEvidence{}}),
			behaviorRow("no-evidence"),
			{Stage: componenttests.StageDeclared, AssetLibraryID: "lib:Card", Version: "0.9.0", Subject: "old", Evidence: []componenttests.Evidence{{Kind: "console", Console: &componenttests.ConsoleEvidence{PageErrors: []string{"boom"}}}}},
		}}, true, nil
	}
	measured, err := h.storyMeasurements(context.Background(), "lib:Card", "1.0.0")
	require.NoError(t, err)
	for id, measurement := range measured {
		measurement.Rows = nil
		measured[id] = measurement
	}
	require.Equal(t, map[string]gates.StoryMeasurement{
		"default": {
			Drawn:   "aaaa",
			Console: &gates.ConsoleReading{Errors: []string{"consoleError: Warning: key", "failedRequest: /a.js"}},
			Mount:   &gates.MountReading{MountMS: 3.5, Commits: 2, Nodes: 9},
		},
		"clean": {Console: &gates.ConsoleReading{}},
	}, measured, "one current report speaks for drawing, console and mount; another version's rows and rows with no evidence do not")
	require.Equal(t, 1, calls)
}

func TestGateEnvironmentReadsAVersionsReportOnce(t *testing.T) {
	h := &handler{}
	calls := 0
	h.checkTest = func(context.Context, componenttests.Request) (componenttests.Report, bool, error) {
		calls++
		return componenttests.Report{Results: []componenttests.Result{fixtureRow("default", 0, false, "aaaa")}}, true, nil
	}
	env := h.gateEnvironment(context.Background())
	for range 3 {
		measured, err := env.StoryMeasurements("lib:Card", "1.0.0")
		require.NoError(t, err)
		require.Equal(t, "aaaa", measured["default"].Drawn)
	}
	require.Equal(t, 1, calls, "the gates of one pass share one reading of the report")
	_, err := h.gateEnvironment(context.Background()).StoryMeasurements("lib:Card", "1.0.0")
	require.NoError(t, err)
	require.Equal(t, 2, calls, "a new environment is a new pass and reads the report again")
}

func TestStoryMeasurementsKeepEveryRowOtherThanWidthsAndAnswerEveryOwedCheck(t *testing.T) {
	h := &handler{}
	squeeze := fixtureRow("default", 0, false, "x", componenttests.FixtureCheck{ID: "words", Verdict: componenttests.FixtureCheckFail, Reason: "split-word", Value: json.RawMessage(`{"words":4,"split":1,"sample":"Save"}`)})
	squeeze.Evidence[0].FixtureChecks.Reading = componenttests.FixtureReadingSqueeze
	h.checkTest = func(context.Context, componenttests.Request) (componenttests.Report, bool, error) {
		return componenttests.Report{Results: []componenttests.Result{
			fixtureRow("default", 0, false, "aaaa"),
			fixtureRow("default", 320, false, "ignored-width"),
			fixtureRow("default", 0, true, ""),
			squeeze,
		}}, true, nil
	}
	measured, err := h.storyMeasurements(context.Background(), "lib:Card", "1.0.0")
	require.NoError(t, err)
	var kinds []string
	checks := map[string]map[string]string{}
	for _, row := range measured["default"].Rows {
		kinds = append(kinds, row.Kind)
		checks[row.Kind] = map[string]string{}
		for _, check := range row.Checks {
			checks[row.Kind][check.ID] = check.Verdict
		}
	}
	require.Equal(t, []string{"natural", "stress", "squeeze"}, kinds, "the width reading is the responsive gate's")
	require.Equal(t, map[string]string{"words": "fail"}, checks["squeeze"], "a squeeze reading owes only `words`")
	require.Equal(t, "unmeasured", checks["natural"]["words"], "a check the harness did not report is unmeasured, not absent")
	require.Equal(t, "pass", checks["natural"]["render"])
}

// The harness's try of an option alias is evidence for the story-coverage gate,
// never a reading the fixture-checks gate judges: it becomes an alias reading of
// the story that carries it, with the check's verdict and reason, and no row.
func TestStoryMeasurementsKeepAnAliasTryAsAClaimReadingNotARow(t *testing.T) {
	h := &handler{}
	aliasResult := func(verdict componenttests.FixtureCheckVerdict, reason string) componenttests.Result {
		checks := &componenttests.FixtureChecks{
			Schema:      componenttests.FixtureChecksSchema,
			Environment: &componenttests.FixtureEnvironment{Alias: &componenttests.FixtureAlias{Prop: "tone", Option: "destructive", SameAs: "danger"}},
			Checks:      []componenttests.FixtureCheck{{ID: "alias", Verdict: verdict, Reason: reason}},
		}
		return componenttests.Result{Stage: componenttests.StageFixture, AssetLibraryID: "lib:Card", Version: "1.0.0", Subject: "default", Evidence: []componenttests.Evidence{{Kind: "fixture", FixtureChecks: checks}}}
	}
	for verdict, reason := range map[componenttests.FixtureCheckVerdict]string{
		componenttests.FixtureCheckPass: "", componenttests.FixtureCheckFail: "draws-differently", componenttests.FixtureCheckUnmeasured: "unstable-render",
	} {
		h.checkTest = func(context.Context, componenttests.Request) (componenttests.Report, bool, error) {
			return componenttests.Report{Results: []componenttests.Result{fixtureRow("default", 0, false, "aaaa"), aliasResult(verdict, reason)}}, true, nil
		}
		measured, err := h.storyMeasurements(context.Background(), "lib:Card", "1.0.0")
		require.NoError(t, err)
		reading := measured["default"]
		require.Len(t, reading.Rows, 1, "the alias try is not a row: only the natural reading is")
		require.Equal(t, "natural", reading.Rows[0].Kind)
		require.Equal(t, "aaaa", reading.Drawn)
		require.Len(t, reading.Aliases, 1)
		require.Equal(t, gates.AliasReading{Prop: "tone", Option: "destructive", SameAs: "danger", Verdict: string(verdict), Reason: reason, Detail: reading.Aliases[0].Detail}, reading.Aliases[0])
		if verdict != componenttests.FixtureCheckPass {
			require.NotEmpty(t, reading.Aliases[0].Detail, "a claim that failed or could not be tried says why")
		}
	}
}
