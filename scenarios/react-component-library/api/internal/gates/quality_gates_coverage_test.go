package gates

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestDelegatedBrowserQualityGatesReportTheirExecutionBoundary(t *testing.T) {
	for _, test := range []struct {
		name string
		run  func(Scope) (Result, error)
		gate string
	}{
		{name: "accessibility", run: ValidateAccessibility, gate: "accessibility"},
		{name: "interaction", run: ValidateInteraction, gate: "interaction"},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, err := test.run(Scope{})
			if err != nil {
				t.Fatal(err)
			}
			if result.Status != "delegated" || result.Inspected != 0 || len(result.Findings) != 0 {
				t.Fatalf("result = %+v, want delegated and explicitly uninspected", result)
			}
			want := "catalog handler executes " + test.gate + " against a version-pinned browser report"
			if len(result.Skipped) != 1 || result.Skipped[0] != want {
				t.Fatalf("skipped = %v, want [%q]", result.Skipped, want)
			}
		})
	}
}

func TestValidateConsoleCleanReadsTheCurrentReportOfTheLiveVersion(t *testing.T) {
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

			result, err := ValidateConsoleClean(scope)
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
func TestConsoleCleanAndPerformanceWithoutAReportAreUnmeasuredNotClean(t *testing.T) {
	root := t.TempDir()
	writeQualityFixtureFile(t, filepath.Join(root, "scenarios/react-component-library/library/components/Button/component.json"), `{"libraryId":"react-component-library:Button","catalogId":"controls.button","latest":"1.0.0"}`)
	writeQualityFixtureFile(t, filepath.Join(root, "scenarios/react-component-library/catalog/assets/components/button.json"), `{"asset":{"id":"controls.button","kind":"component","name":"Button"}}`)
	writeQualityFixtureFile(t, filepath.Join(root, "scenarios/react-component-library/library/components/Button/versions/1.0.0/story.json"), `{"kind":"component","stories":[]}`)
	noReport := Scope{Context: context.Background(), Root: root, StoryMeasurements: func(string, string) (map[string]StoryMeasurement, error) { return nil, nil }}
	result, err := ValidateConsoleClean(noReport)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Findings) != 0 || len(result.InspectedAssets) != 0 || len(result.UnmeasuredAssets) != 1 || result.Status != "unmeasured" {
		t.Fatalf("a version with no current report is unmeasured, never clean: %+v", result)
	}
	performance, err := ValidatePerformance(noReport)
	if err != nil {
		t.Fatal(err)
	}
	if len(performance.InspectedAssets) != 0 || len(performance.UnmeasuredAssets) != 1 {
		t.Fatalf("a version with no current report has no performance verdict: %+v", performance)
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
