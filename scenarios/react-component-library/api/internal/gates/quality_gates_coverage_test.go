package gates

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestValidateRenderedReadsTheCurrentReportOfTheLiveVersion(t *testing.T) {
	for _, test := range []struct {
		name      string
		errors    []string
		wantClean bool
	}{
		{name: "clean browser capture", wantClean: true},
		{name: "console error", errors: []string{"consoleError: Warning: invalid prop"}},
		{name: "uncaught page error", errors: []string{"pageError: TypeError: render failed"}},
		{name: "failed request", errors: []string{"failedRequest: /asset.js"}},
		{name: "HTTP service failure", errors: []string{"failedRequest: HTTP 503 response (GET fetch)"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			writeQualityFixtureFile(t, filepath.Join(root, "scenarios/react-component-library/library/components/Button/component.json"), `{"libraryId":"react-component-library:Button","catalogId":"controls.button","latest":"1.0.0"}`)
			writeQualityFixtureFile(t, filepath.Join(root, "scenarios/react-component-library/catalog/assets/components/button.json"), `{"asset":{"id":"controls.button","kind":"component","name":"Button"}}`)
			writeQualityFixtureFile(t, filepath.Join(root, "scenarios/react-component-library/library/components/Button/versions/1.0.0/story.json"), `{"kind":"component","stories":[]}`)
			var asked []string
			scope := Scope{Context: context.Background(), Root: root, StoryMeasurements: func(libraryID, version string) (map[string]StoryMeasurement, error) {
				asked = append(asked, libraryID+"@"+version)
				return map[string]StoryMeasurement{"default": {Console: &ConsoleReading{Errors: test.errors}}}, nil
			}}

			result, err := ValidateRendered(scope)
			if err != nil {
				t.Fatal(err)
			}
			if len(asked) != 1 || asked[0] != "react-component-library:Button@1.0.0" {
				t.Fatalf("only the live version's current report is read, asked %v", asked)
			}
			if result.Inspected != 1 {
				t.Fatalf("inspected = %d, want one story specimen; result: %+v", result.Inspected, result)
			}
			if test.wantClean {
				if len(result.Findings) != 0 || len(result.RunnerError) != 0 {
					t.Fatalf("clean capture produced findings: %+v", result)
				}
				return
			}
			if len(result.Findings) != 1 || result.Findings[0].Code != "catalog.console_clean" || result.Findings[0].AssetID != "controls.button" {
				t.Fatalf("findings = %+v, want catalog.console_clean for controls.button", result.Findings)
			}
		})
	}
}

// A version with no current report was not measured; it is neither clean nor
// failing, so the gate reports itself unmeasured instead of passing it.
func TestRenderedWithoutAReportIsUnmeasuredNotClean(t *testing.T) {
	root := t.TempDir()
	writeQualityFixtureFile(t, filepath.Join(root, "scenarios/react-component-library/library/components/Button/component.json"), `{"libraryId":"react-component-library:Button","catalogId":"controls.button","latest":"1.0.0"}`)
	writeQualityFixtureFile(t, filepath.Join(root, "scenarios/react-component-library/catalog/assets/components/button.json"), `{"asset":{"id":"controls.button","kind":"component","name":"Button"}}`)
	writeQualityFixtureFile(t, filepath.Join(root, "scenarios/react-component-library/library/components/Button/versions/1.0.0/story.json"), `{"kind":"component","stories":[]}`)
	noReport := Scope{Context: context.Background(), Root: root, StoryMeasurements: func(string, string) (map[string]StoryMeasurement, error) { return nil, nil }}
	result, err := ValidateRendered(noReport)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Findings) != 0 || len(result.InspectedAssets) != 0 || len(result.UnmeasuredAssets) != 1 || result.Status != "unmeasured" {
		t.Fatalf("a version with no current report is unmeasured, never clean: %+v", result)
	}
}

func TestRenderedCalibrationOwnsAllStoryEvidenceRules(t *testing.T) {
	root, err := filepath.Abs("../../../../..")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{
		"catalog.console_clean":      false,
		"catalog.performance_budget": false,
		"catalog.story_rendered":     false,
	}
	fixtures, err := loadCalibrationFixtures(root, "rendered")
	if err != nil {
		t.Fatal(err)
	}
	for _, fixture := range fixtures {
		if _, ok := want[fixture.RequiredFailureCode]; ok {
			want[fixture.RequiredFailureCode] = true
		}
	}
	for code, present := range want {
		if !present {
			t.Errorf("rendered calibration is missing %s", code)
		}
	}
	for _, retiredID := range []string{"console-clean", "performance", "story_rendered"} {
		fixtures, err := loadCalibrationFixtures(root, retiredID)
		if err != nil {
			t.Fatal(err)
		}
		if len(fixtures) != 0 {
			t.Errorf("retired gate %q still owns calibration fixtures: %+v", retiredID, fixtures)
		}
	}
}

func TestRenderedGateIncludesConsoleAndMountFindings(t *testing.T) {
	root := t.TempDir()
	writeQualityFixtureFile(t, filepath.Join(root, "scenarios/react-component-library/library/components/Button/component.json"), `{"libraryId":"react-component-library:Button","catalogId":"controls.button","latest":"1.0.0"}`)
	writeQualityFixtureFile(t, filepath.Join(root, "scenarios/react-component-library/catalog/assets/components/button.json"), `{"asset":{"id":"controls.button","kind":"component","name":"Button"}}`)
	writeQualityFixtureFile(t, filepath.Join(root, "scenarios/react-component-library/library/components/Button/versions/1.0.0/story.json"), `{"kind":"component","stories":[]}`)
	scope := Scope{Context: context.Background(), Root: root, StoryMeasurements: func(string, string) (map[string]StoryMeasurement, error) {
		return map[string]StoryMeasurement{
			"slow-with-console-error": {Console: &ConsoleReading{Errors: []string{"pageError: render failed"}}, Mount: &MountReading{MountMS: 17, Commits: 1, Nodes: 4}},
			"blank":                   {Mount: &MountReading{}},
		}, nil
	}}
	definition, ok := Lookup("rendered")
	if !ok {
		t.Fatal("rendered gate is absent from the executable registry")
	}
	if _, ok := Lookup("story_rendered"); ok {
		t.Fatal("story_rendered must remain a finding rule, not a separate gate")
	}
	result, err := definition.Run(context.Background(), scope)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"catalog.console_clean": false, "catalog.performance_budget": false, "catalog.story_rendered": false}
	for _, finding := range result.Findings {
		if _, exists := want[finding.Code]; exists {
			want[finding.Code] = true
		}
	}
	for code, found := range want {
		if !found {
			t.Errorf("rendered gate did not report %s: %+v", code, result.Findings)
		}
	}
}

func writeQualityFixtureFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
