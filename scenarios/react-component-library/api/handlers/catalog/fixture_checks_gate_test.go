package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	componenttests "react-component-library/internal/componenttests"
	"react-component-library/internal/gates"
)

// buttonReadings are the fixture readings of the newest component-test report of
// Button 2.2.15, the latest release that failed `words` when squeezed (the
// harness measured every story at its natural size, at 320 and 390 px, with a
// long word, and squeezed). They are the measurement itself, not a stand-in.
func buttonReadings(t *testing.T) []componenttests.Result {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "button-2.2.15-fixture-results.json"))
	require.NoError(t, err)
	var results []componenttests.Result
	require.NoError(t, json.Unmarshal(data, &results))
	for index := range results {
		results[index].AssetLibraryID, results[index].Version = "react-component-library:Button", "2.2.15"
	}
	return results
}

// fixtureChecksOver runs the fixture-checks gate over a library holding one
// released asset whose stories are the given ids, with the given report.
func fixtureChecksOver(t *testing.T, storyIDs []string, results []componenttests.Result) gates.Result {
	t.Helper()
	root := t.TempDir()
	assetDir := filepath.Join(root, "scenarios", "react-component-library", "library", "components", "Button")
	versionDir := filepath.Join(assetDir, "versions", "2.2.15")
	require.NoError(t, os.MkdirAll(versionDir, 0o755))
	var stories []string
	for index, id := range storyIDs {
		role := "boundary"
		if index == 0 {
			role = "anatomy"
		}
		stories = append(stories, fmt.Sprintf(`{"id":%q,"name":%q,"role":%q,"args":{"children":"x%d"},"expect":[{"kind":"visible"}]}`, id, id, role, index))
	}
	contract := `{"schemaVersion":5,"kind":"component","args":{"fields":[]},"environment":{"fixtures":[]},"stories":[` + strings.Join(stories, ",") + `]}`
	require.NoError(t, os.WriteFile(filepath.Join(versionDir, "story.json"), []byte(contract), 0o600))
	manifest := `{"libraryId":"react-component-library:Button","catalogId":"controls.button","assetKind":"component","latest":"2.2.15"}`
	require.NoError(t, os.WriteFile(filepath.Join(assetDir, "component.json"), []byte(manifest), 0o600))
	h := &handler{}
	h.checkTest = func(context.Context, componenttests.Request) (componenttests.Report, bool, error) {
		return componenttests.Report{Results: results}, results != nil, nil
	}
	result, err := gates.ValidateFixtureChecks(gates.Scope{Root: root, StoryMeasurements: h.gateEnvironment(context.Background()).StoryMeasurements})
	require.NoError(t, err)
	return result
}

func storyIDsOf(results []componenttests.Result) []string {
	var ids []string
	seen := map[string]bool{}
	for _, result := range results {
		if !seen[result.Subject] {
			seen[result.Subject] = true
			ids = append(ids, result.Subject)
		}
	}
	return ids
}

func TestFixtureChecksJudgeRealButtonReadings(t *testing.T) {
	results := buttonReadings(t)
	ids := storyIDsOf(results)

	result := fixtureChecksOver(t, ids, results)
	require.Len(t, result.Findings, 12, "twelve stories fail `words` when squeezed")
	for _, finding := range result.Findings {
		require.Equal(t, "catalog.fixture_check_failed", finding.Code)
		require.Equal(t, "controls.button", finding.AssetID)
		require.Contains(t, finding.Message, "squeeze reading: words failed")
		require.Contains(t, finding.Message, "2.2.15")
	}
	require.Empty(t, result.UnmeasuredAssets)
	require.Equal(t, []string{"controls.button"}, result.InspectedAssets)

	t.Run("mutation: the same readings passing leave nothing to report", func(t *testing.T) {
		passing := buttonReadings(t)
		for _, reading := range passing {
			for index := range reading.Evidence[0].FixtureChecks.Checks {
				if check := &reading.Evidence[0].FixtureChecks.Checks[index]; check.Verdict == componenttests.FixtureCheckFail {
					check.Verdict = componenttests.FixtureCheckPass
				}
			}
		}
		result := fixtureChecksOver(t, ids, passing)
		require.Empty(t, result.Findings, "a passing asset has no finding")
		require.Equal(t, []string{"controls.button"}, result.InspectedAssets)
	})

	t.Run("mutation: a warning is shown and does not fail", func(t *testing.T) {
		warned := buttonReadings(t)
		for _, reading := range warned {
			for index := range reading.Evidence[0].FixtureChecks.Checks {
				if check := &reading.Evidence[0].FixtureChecks.Checks[index]; check.Verdict == componenttests.FixtureCheckFail {
					check.Verdict = componenttests.FixtureCheckWarn
				}
			}
		}
		result := fixtureChecksOver(t, ids, warned)
		require.Empty(t, result.Findings)
		squeezed := 0
		for _, finding := range result.InformationalFindings {
			require.Equal(t, "catalog.fixture_check_warning", finding.Code)
			if strings.Contains(finding.Message, "squeeze reading: words") {
				squeezed++
			}
		}
		require.Equal(t, 12, squeezed, "the squeezed `words` failures are now warnings, next to the touch warnings the harness already raised")
	})

	t.Run("mutation: a story with no natural reading is unmeasured, not passed", func(t *testing.T) {
		var without []componenttests.Result
		for _, reading := range results {
			fixture := reading.Evidence[0].FixtureChecks
			if reading.Subject == "primary" && fixture.Row() == "natural" {
				continue
			}
			without = append(without, reading)
		}
		result := fixtureChecksOver(t, ids, without)
		require.Equal(t, []string{"controls.button"}, result.UnmeasuredAssets)
	})

	t.Run("mutation: a check the harness did not answer is unmeasured", func(t *testing.T) {
		old := buttonReadings(t)
		for _, reading := range old {
			fixture := reading.Evidence[0].FixtureChecks
			if fixture.Row() != "natural" {
				continue
			}
			kept := fixture.Checks[:0]
			for _, check := range fixture.Checks {
				if check.ID != "words" {
					kept = append(kept, check)
				}
			}
			fixture.Checks = kept
		}
		result := fixtureChecksOver(t, ids, old)
		require.Equal(t, []string{"controls.button"}, result.UnmeasuredAssets, "a report from a harness that never measured `words` says nothing about it")
	})

	t.Run("no current report is unmeasured", func(t *testing.T) {
		result := fixtureChecksOver(t, ids, nil)
		require.Equal(t, "unmeasured", result.Status)
		require.Equal(t, []string{"controls.button"}, result.UnmeasuredAssets)
		require.Empty(t, result.Findings)
	})
}

func TestFixtureChecksLeaveToOtherGatesWhatTheyOwn(t *testing.T) {
	results := buttonReadings(t)
	ids := storyIDsOf(results)
	for _, reading := range results {
		fixture := reading.Evidence[0].FixtureChecks
		for index := range fixture.Checks {
			check := &fixture.Checks[index]
			// A failure at a viewport width is the responsive gate's; render and
			// context belong to the declared-behavior and story-grammar gates.
			if fixture.Row() == "width" || check.ID == "render" || check.ID == "context" {
				check.Verdict = componenttests.FixtureCheckFail
			} else if check.Verdict == componenttests.FixtureCheckFail {
				check.Verdict = componenttests.FixtureCheckPass
			}
		}
	}
	require.Empty(t, fixtureChecksOver(t, ids, results).Findings)
}

// A story that never mounted has no reading to judge, so it is never a pass: the
// asset is unmeasured for it, even though its other stories were measured and
// passed.
func TestFixtureChecksNeverReadAStoryThatDidNotMountAsAPass(t *testing.T) {
	results := buttonReadings(t)
	ids := storyIDsOf(results)
	for index := range results {
		fixture := results[index].Evidence[0].FixtureChecks
		for check := range fixture.Checks {
			if fixture.Checks[check].Verdict == componenttests.FixtureCheckFail {
				fixture.Checks[check].Verdict = componenttests.FixtureCheckPass
			}
		}
	}
	require.Empty(t, fixtureChecksOver(t, ids, results).UnmeasuredAssets, "every story measured and passing: nothing unmeasured")

	// The first story never mounted: the harness reports its natural reading as
	// a failed render and takes no other reading of it.
	var kept []componenttests.Result
	for _, result := range results {
		fixture := result.Evidence[0].FixtureChecks
		if result.Subject == ids[0] {
			if fixture.Row() != "natural" {
				continue
			}
			for index := range fixture.Checks {
				if fixture.Checks[index].ID == "render" {
					fixture.Checks[index].Verdict = componenttests.FixtureCheckFail
					fixture.Checks[index].Reason = componenttests.FixtureReasonNotRendered
				}
			}
			require.True(t, result.Unrendered(), "the fixture of this test must be a story that did not mount")
		}
		kept = append(kept, result)
	}
	got := fixtureChecksOver(t, ids, kept)
	require.Equal(t, []string{"controls.button"}, got.UnmeasuredAssets)
	require.Empty(t, got.Findings)
}

// A rendered story owes its stressed and squeezed readings as well as its
// natural one. A report that lacks one is a measurement nobody took, never a
// clean row, whatever the harness usually emits.
func TestFixtureChecksReadAMissingStressOrSqueezeRowAsUnmeasured(t *testing.T) {
	passing := func() []componenttests.Result {
		results := buttonReadings(t)
		for index := range results {
			fixture := results[index].Evidence[0].FixtureChecks
			for check := range fixture.Checks {
				if fixture.Checks[check].Verdict == componenttests.FixtureCheckFail {
					fixture.Checks[check].Verdict = componenttests.FixtureCheckPass
				}
			}
		}
		return results
	}
	ids := storyIDsOf(passing())
	require.Empty(t, fixtureChecksOver(t, ids, passing()).UnmeasuredAssets, "a complete report is fully measured")
	for _, kind := range []string{"stress", "squeeze"} {
		var kept []componenttests.Result
		dropped := 0
		for _, result := range passing() {
			if result.Subject == ids[0] && result.Evidence[0].FixtureChecks.Row() == kind {
				dropped++
				continue
			}
			kept = append(kept, result)
		}
		require.Equal(t, 1, dropped, "the fixture of this test has one %s reading per story", kind)
		got := fixtureChecksOver(t, ids, kept)
		require.Equal(t, []string{"controls.button"}, got.UnmeasuredAssets, "missing %s row", kind)
		require.Empty(t, got.Findings)
	}
}
