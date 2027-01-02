package catalog

import (
	"context"
	"sync"

	"react-component-library/internal/catalogcoverage"
	componenttests "react-component-library/internal/componenttests"
	"react-component-library/internal/gates"
)

// storyMeasurements reads what the current component-test report measured of
// every story of a version: the report the freshness rules still accept for the
// version's source, never a stale one, and never a new capture (a read-only gate
// does not start the browser). The drawing, the context check, the console and
// the mount all come from this one report, so every gate that reads one judges
// the same current evidence. A version with no current report, or whose report
// predates the harness's measurements, yields nothing.
func (h *handler) storyMeasurements(ctx context.Context, libraryID, version string) (map[string]gates.StoryMeasurement, error) {
	if h.testService == nil && h.checkTest == nil {
		return nil, nil
	}
	report, found, err := h.reusableCheckTest(ctx, componenttests.Request{ComponentID: libraryID, Version: version})
	if err != nil || !found {
		return nil, err
	}
	measurements := map[string]gates.StoryMeasurement{}
	for _, result := range report.Results {
		if result.AssetLibraryID != libraryID || result.Version != version {
			continue
		}
		var reading gates.StoryMeasurement
		var measured bool
		switch result.Stage {
		case componenttests.StageFixture:
			reading, measured = fixtureReadings(measurements[result.Subject], result)
		case componenttests.StageDeclared:
			reading, measured = behaviorReadings(measurements[result.Subject], result)
		}
		if measured {
			measurements[result.Subject] = reading
		}
	}
	return measurements, nil
}

// gateEnvironment is what this handler supplies to every in-process gate run,
// the single-gate request path and the evidence passes alike, so a gate that
// reads the component-test report gives one verdict whichever entry point asks.
// A version's report is read once per environment: the five gates that read it
// in one evidence pass share the reading instead of each loading the report.
func (h *handler) gateEnvironment(ctx context.Context) catalogcoverage.GateEnvironment {
	type versionKey struct{ libraryID, version string }
	var mu sync.Mutex
	remembered := map[versionKey]map[string]gates.StoryMeasurement{}
	return catalogcoverage.GateEnvironment{
		StoryMeasurements: func(libraryID, version string) (map[string]gates.StoryMeasurement, error) {
			key := versionKey{libraryID, version}
			mu.Lock()
			measured, seen := remembered[key]
			mu.Unlock()
			if seen {
				return measured, nil
			}
			measured, err := h.storyMeasurements(ctx, libraryID, version)
			if err != nil {
				return nil, err
			}
			mu.Lock()
			remembered[key] = measured
			mu.Unlock()
			return measured, nil
		},
	}
}

// fixtureReadings adds a story's fixture readings. Only the natural-size one
// carries the fingerprint and the context verdict; every reading other than the
// ones at a viewport width also becomes a row for the fixture-checks gate.
// measured is false when the result carries no fixture checks at all.
func fixtureReadings(measurement gates.StoryMeasurement, result componenttests.Result) (_ gates.StoryMeasurement, measured bool) {
	for _, evidence := range result.Evidence {
		if evidence.FixtureChecks == nil {
			continue
		}
		measured = true
		measurement = withFixtureRow(measurement, result, evidence.FixtureChecks)
		if drawn := evidence.FixtureChecks.DrawnHash(); drawn != "" {
			measurement.Drawn = drawn
		}
		if fault := evidence.FixtureChecks.ContextFault(); fault != "" {
			measurement.ContextFault = fault
		}
	}
	return measurement, measured
}

// behaviorReadings adds what the story's declared behavior wrote to the console
// and how it mounted; measured is false when the result carries neither.
func behaviorReadings(measurement gates.StoryMeasurement, result componenttests.Result) (_ gates.StoryMeasurement, measured bool) {
	for _, evidence := range result.Evidence {
		if console := evidence.Console; console != nil {
			measured = true
			reading := &gates.ConsoleReading{}
			for _, kind := range []struct {
				label string
				items []string
			}{{"consoleError", console.ConsoleErrors}, {"pageError", console.PageErrors}, {"failedRequest", console.FailedRequests}} {
				for _, item := range kind.items {
					reading.Errors = append(reading.Errors, kind.label+": "+item)
				}
			}
			measurement.Console = reading
		}
		if mount := evidence.Performance; mount != nil {
			measured = true
			measurement.Mount = &gates.MountReading{MountMS: mount.MountMS, Commits: mount.CommitCount, Nodes: mount.NodeCount}
		}
	}
	return measurement, measured
}

// withFixtureRow records one reading of a story on its measurement: a row of
// the fixture-checks gate, or an alias try. Readings at a viewport width are the
// responsive gate's, and a story that never mounted has none.
func withFixtureRow(measurement gates.StoryMeasurement, result componenttests.Result, checks *componenttests.FixtureChecks) gates.StoryMeasurement {
	if result.Unrendered() {
		measurement.Unrendered = true
		return measurement
	}
	if alias := checks.Alias(); alias != nil {
		// A try of an option alias is a claim's evidence, not a reading of the
		// story, so it never becomes a row the fixture-checks gate judges.
		reading := gates.AliasReading{Prop: alias.Prop, Option: alias.Option, SameAs: alias.SameAs, Verdict: string(componenttests.FixtureCheckUnmeasured), Reason: "not-reported"}
		for _, check := range checks.Answers() {
			reading.Verdict, reading.Reason = string(check.Verdict), check.Reason
			if check.Verdict == componenttests.FixtureCheckFail || check.Verdict == componenttests.FixtureCheckUnmeasured {
				reading.Detail = check.Describe()
			}
		}
		measurement.Aliases = append(measurement.Aliases, reading)
		return measurement
	}
	kind := checks.Row()
	if kind == "width" {
		return measurement
	}
	row := gates.FixtureRow{Kind: kind}
	for _, check := range checks.Answers() {
		detail := ""
		if check.Verdict == componenttests.FixtureCheckFail || check.Verdict == componenttests.FixtureCheckWarn {
			detail = check.Describe()
		}
		row.Checks = append(row.Checks, gates.FixtureRowCheck{ID: check.ID, Verdict: string(check.Verdict), Reason: check.Reason, Detail: detail})
	}
	measurement.Rows = append(measurement.Rows, row)
	return measurement
}
