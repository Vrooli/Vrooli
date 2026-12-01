package componenttests

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"react-component-library/internal/components"

	"github.com/stretchr/testify/require"
)

type assets struct {
	root, dependency components.Component
	versions         map[string]components.ComponentVersion
}

func (a assets) Get(_ context.Context, id string) (components.Component, error) {
	if id == a.root.ID {
		return a.root, nil
	}
	return components.Component{}, errors.New("not found")
}

func (a assets) GetByLibraryID(_ context.Context, id string) (components.Component, error) {
	if id == a.dependency.LibraryID {
		return a.dependency, nil
	}
	if id == a.root.LibraryID {
		return a.root, nil
	}
	return components.Component{}, errors.New("not found")
}

func (a assets) GetVersion(_ context.Context, id, version string) (components.ComponentVersion, error) {
	v, ok := a.versions[id+"@"+version]
	if !ok {
		return components.ComponentVersion{}, errors.New("not found")
	}
	return v, nil
}

type stories map[string]components.StoryContract

func (s stories) ListStories(_ context.Context, query components.StoryQuery) ([]components.ComponentStory, error) {
	story, ok := s[query.ComponentID+"@"+query.Version]
	if !ok {
		return nil, nil
	}
	raw, err := json.Marshal(story)
	if err != nil {
		return nil, err
	}
	return []components.ComponentStory{{ComponentID: query.ComponentID, Version: query.Version, Kind: story.Kind, ContractJSON: string(raw)}}, nil
}

type executor struct {
	results map[string]StoryExecution
	// err fails every story; errs fails the named ones ("lib@version:story").
	err  error
	errs map[string]error
}

func (e executor) ExecuteStory(_ context.Context, libraryID, version, storyID string) (StoryExecution, error) {
	if e.err != nil {
		return StoryExecution{}, e.err
	}
	if err, ok := e.errs[libraryID+"@"+version+":"+storyID]; ok {
		return StoryExecution{}, err
	}
	if result, ok := e.results[libraryID+"@"+version+":"+storyID]; ok {
		return result, nil
	}
	return StoryExecution{Passed: true, Duration: time.Millisecond, AccessibilityJSON: `{"contract":"bas-accessibility-snapshot/v1"}`, Artifacts: []Artifact{{Reference: "test://capture"}}, FixtureChecks: cleanFixtureChecks()}, nil
}

// resultFor returns the single result a stage recorded for a subject.
func resultFor(t *testing.T, report Report, stage Stage, subject string) Result {
	t.Helper()
	var found []Result
	for _, result := range report.Results {
		if result.Stage == stage && result.Subject == subject {
			found = append(found, result)
		}
	}
	require.Len(t, found, 1, "stage %s subject %q", stage, subject)
	return found[0]
}

func componentStory(id string) components.StoryContract {
	return components.StoryContract{SchemaVersion: 4, Kind: components.StoryKindComponent, Args: components.StoryArgsSchema{Fields: []components.StoryField{}}, Environment: components.StoryEnvironment{Fixtures: []components.StoryFixture{}}, Stories: []components.StoryDefinition{{ID: id, Name: id}}}
}

func TestRunnerRequiresPinAndReportsEachClosureAsset(t *testing.T) {
	hook := components.Component{ID: "hook", LibraryID: "rcl:hook", Slug: "hook", AssetKind: components.AssetKindHook}
	root := components.Component{ID: "root", LibraryID: "rcl:button", Slug: "button", AssetKind: components.AssetKindComponent, Dependencies: []components.AssetDependency{{LibraryID: hook.LibraryID, Version: "1.0.0"}}}
	reader := assets{root: root, dependency: hook, versions: map[string]components.ComponentVersion{"root@1.0.0": {ComponentID: "root", Version: "1.0.0", Content: "export const Button = () => null", ContentSHA256: "root"}, "hook@1.0.0": {ComponentID: "hook", Version: "1.0.0", Content: "export const useHook = () => null", ContentSHA256: "hook"}}}
	runner := Runner{Assets: reader, Stories: stories{"root@1.0.0": componentStory("idle"), "hook@1.0.0": {SchemaVersion: 4, Kind: components.StoryKindHook, Args: components.StoryArgsSchema{Fields: []components.StoryField{}}, Environment: components.StoryEnvironment{Fixtures: []components.StoryFixture{}}, Stories: []components.StoryDefinition{{ID: "start", Name: "start"}}}}, Executor: executor{}, Now: func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }}
	_, err := runner.Run(context.Background(), Request{ComponentID: "root"})
	var validation ValidationError
	require.ErrorAs(t, err, &validation)
	require.Equal(t, "version_required", validation.Code)
	report, err := runner.Run(context.Background(), Request{ComponentID: "root", Version: "1.0.0", IncludeClosure: true})
	require.NoError(t, err)
	require.Equal(t, VerdictPassed, report.Verdict)
	require.Len(t, report.Results, 12, "closure, source, contract, then declared, evidence and fixture results per story")
	require.Equal(t, "rcl:hook", report.Results[0].AssetLibraryID)
	require.Equal(t, StageStatic, report.Results[1].Stage)
}

func TestRunnerCarriesDeclaredViewportGeometryIntoEvidenceRows(t *testing.T) {
	root := components.Component{ID: "root", LibraryID: "rcl:root", Slug: "root", AssetKind: components.AssetKindComponent}
	story := componentStory("phone")
	story.Stories[0].Geometry = &components.StoryGeometry{Width: "320px", Height: "640px"}
	runner := Runner{
		Assets:  assets{root: root, versions: map[string]components.ComponentVersion{"root@1.0.0": {ComponentID: "root", Version: "1.0.0", Content: "export const Root = () => null", ContentSHA256: "root"}}},
		Stories: stories{"root@1.0.0": story}, Executor: executor{},
	}
	report, err := runner.Run(context.Background(), Request{ComponentID: "root", Version: "1.0.0"})
	require.NoError(t, err)
	var declared *Result
	for index := range report.Results {
		if report.Results[index].Stage == StageDeclared {
			declared = &report.Results[index]
			break
		}
	}
	require.NotNil(t, declared)
	require.NotNil(t, declared.Geometry)
	require.Equal(t, "320px", declared.Geometry.Width)
	serialized, err := json.Marshal(report)
	require.NoError(t, err)
	var persisted Report
	require.NoError(t, json.Unmarshal(serialized, &persisted))
	var persistedDeclared *Result
	for index := range persisted.Results {
		if persisted.Results[index].Stage == StageDeclared {
			persistedDeclared = &persisted.Results[index]
			break
		}
	}
	require.NotNil(t, persistedDeclared)
	require.NotNil(t, persistedDeclared.Geometry)
	require.Equal(t, "320px", persistedDeclared.Geometry.Width)
}

func TestRunnerFailsWhenStoryIsMissing(t *testing.T) {
	root := components.Component{ID: "root", LibraryID: "rcl:root", Slug: "root", AssetKind: components.AssetKindComponent}
	runner := Runner{Assets: assets{root: root, versions: map[string]components.ComponentVersion{"root@1.0.0": {ComponentID: "root", Version: "1.0.0", Content: "export const Root = () => null", ContentSHA256: "root"}}}, Stories: stories{}, Executor: executor{}}
	report, err := runner.Run(context.Background(), Request{ComponentID: "root", Version: "1.0.0"})
	require.NoError(t, err)
	require.Equal(t, VerdictFailed, report.Verdict)
	require.Equal(t, StageContract, report.Results[2].Stage)
	require.Contains(t, report.Results[2].Message, "exactly one indexed story")
}

func TestRunnerTreatsFoundationClosureMembersAsSourceOnly(t *testing.T) {
	foundation := components.Component{ID: "tokens", LibraryID: "rcl:Tokens", Slug: "Tokens", AssetKind: components.AssetKindFoundation}
	runner := Runner{
		Assets:  assets{root: foundation, dependency: foundation, versions: map[string]components.ComponentVersion{"tokens@1.0.0": {ComponentID: foundation.ID, Version: "1.0.0", Content: "export const Tokens = {};", ContentSHA256: "tokens"}}},
		Stories: stories{},
	}
	report, err := runner.Run(context.Background(), Request{ComponentID: foundation.ID, Version: "1.0.0"})
	require.NoError(t, err)
	require.Equal(t, VerdictPassed, report.Verdict)
	require.Len(t, report.Results, 3)
	require.Equal(t, "non-renderable foundation validated as a source-only closure member", report.Results[2].Message)
}

func TestRunnerRejectsAnEmptyVersionedSourceBeforeBehaviorEvaluation(t *testing.T) {
	root := components.Component{ID: "root", LibraryID: "rcl:root", Slug: "root", AssetKind: components.AssetKindComponent}
	runner := Runner{Assets: assets{root: root, versions: map[string]components.ComponentVersion{"root@1.0.0": {ComponentID: "root", Version: "1.0.0"}}}, Stories: stories{"root@1.0.0": componentStory("idle")}, Executor: executor{}}
	report, err := runner.Run(context.Background(), Request{ComponentID: "root", Version: "1.0.0"})
	require.NoError(t, err)
	require.Equal(t, VerdictFailed, report.Verdict)
	require.Equal(t, StageStatic, report.Results[1].Stage)
	require.Equal(t, VerdictFailed, report.Results[1].Verdict)
}

func TestRunnerRecordsRenderedStoryFailure(t *testing.T) {
	root := components.Component{ID: "root", LibraryID: "rcl:root", Slug: "root", AssetKind: components.AssetKindComponent}
	runner := Runner{Assets: assets{root: root, versions: map[string]components.ComponentVersion{"root@1.0.0": {ComponentID: "root", Version: "1.0.0", Content: "export const Root = () => null", ContentSHA256: "root"}}}, Stories: stories{"root@1.0.0": componentStory("broken")}, Executor: executor{results: map[string]StoryExecution{"rcl:root@1.0.0:broken": {Passed: false, Failures: []string{"expect[0] text Missing not found"}, Duration: time.Millisecond}}}}
	report, err := runner.Run(context.Background(), Request{ComponentID: "root", Version: "1.0.0"})
	require.NoError(t, err)
	require.Equal(t, VerdictFailed, report.Verdict)
	result := resultFor(t, report, StageDeclared, "broken")
	require.Equal(t, VerdictFailed, result.Verdict)
	require.Contains(t, result.Message, "Missing")
}

func TestRunnerAttachesConsoleAndPerformanceEvidenceToRenderedStory(t *testing.T) {
	root := components.Component{ID: "root", LibraryID: "rcl:root", Slug: "root", AssetKind: components.AssetKindComponent}
	runner := Runner{
		Assets:  assets{root: root, versions: map[string]components.ComponentVersion{"root@1.0.0": {ComponentID: "root", Version: "1.0.0", Content: "export const Root = () => null", ContentSHA256: "root"}}},
		Stories: stories{"root@1.0.0": componentStory("measured")},
		Executor: executor{results: map[string]StoryExecution{
			"rcl:root@1.0.0:measured": {
				Passed:            true,
				Duration:          time.Millisecond,
				Console:           ConsoleEvidence{ConsoleErrors: []string{"warning"}},
				Performance:       PerformanceEvidence{MountMS: 12.5, CommitCount: 3, RerenderCount: 2, LongTasks: []float64{55.25}, NodeCount: 17},
				AccessibilityJSON: `{"contract":"bas-accessibility-snapshot/v1"}`,
				Artifacts:         []Artifact{{Reference: "test://capture"}},
				FixtureChecks:     cleanFixtureChecks(),
			},
		}},
	}
	report, err := runner.Run(context.Background(), Request{ComponentID: "root", Version: "1.0.0"})
	require.NoError(t, err)
	result := resultFor(t, report, StageEvidence, "measured")
	require.Equal(t, VerdictPassed, result.Verdict)
	require.Len(t, result.Evidence, 4)
	require.Equal(t, "console", result.Evidence[0].Kind)
	require.Equal(t, []string{"warning"}, result.Evidence[0].Console.ConsoleErrors)
	require.Equal(t, "performance", result.Evidence[1].Kind)
	require.Equal(t, 12.5, result.Evidence[1].Performance.MountMS)
	require.Equal(t, 3, result.Evidence[1].Performance.CommitCount)
	require.Equal(t, 2, result.Evidence[1].Performance.RerenderCount)
	require.Equal(t, []float64{55.25}, result.Evidence[1].Performance.LongTasks)
	require.Equal(t, 17, result.Evidence[1].Performance.NodeCount)
	require.Equal(t, "accessibility", result.Evidence[2].Kind)
	require.Equal(t, "bas-capture", result.Evidence[3].Kind)
}

func TestRunnerFailsWhenAStoryDoesNotMount(t *testing.T) {
	root := components.Component{ID: "root", LibraryID: "rcl:root", Slug: "root", AssetKind: components.AssetKindComponent}
	runner := Runner{Assets: assets{root: root, versions: map[string]components.ComponentVersion{"root@1.0.0": {ComponentID: "root", Version: "1.0.0", Content: "export const Root = () => null", ContentSHA256: "root"}}}, Stories: stories{"root@1.0.0": componentStory("missing")}, Executor: executor{err: errors.New("harness completed without a story result")}}
	report, err := runner.Run(context.Background(), Request{ComponentID: "root", Version: "1.0.0"})
	require.NoError(t, err)
	require.Equal(t, VerdictFailed, report.Verdict)
	require.Contains(t, report.Results[len(report.Results)-1].Message, "did not render")
}

func TestRunnerBlocksWhenTheStoryExecutorIsUnavailable(t *testing.T) {
	root := components.Component{ID: "root", LibraryID: "rcl:root", Slug: "root", AssetKind: components.AssetKindComponent}
	runner := Runner{Assets: assets{root: root, versions: map[string]components.ComponentVersion{"root@1.0.0": {ComponentID: "root", Version: "1.0.0", Content: "export const Root = () => null", ContentSHA256: "root"}}}, Stories: stories{"root@1.0.0": componentStory("idle")}, Executor: executor{err: ExecutorUnavailableError{Err: errors.New("Chrome not found")}}}
	report, err := runner.Run(context.Background(), Request{ComponentID: "root", Version: "1.0.0"})
	require.NoError(t, err)
	require.Equal(t, VerdictBlocked, report.Verdict)
	result := report.Results[len(report.Results)-1]
	require.Equal(t, VerdictBlocked, result.Verdict)
	require.Contains(t, result.Message, "Chrome not found")
}

func TestReportIDDropsClockMetadata(t *testing.T) {
	base := Report{
		RootLibraryID:  "rcl:root",
		RootVersion:    "1.0.0",
		IncludeClosure: true,
		CreatedAt:      time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	later := base
	later.CreatedAt = base.CreatedAt.Add(time.Hour)

	require.Equal(t, reportID(base), reportID(later))
	changed := base
	changed.SourceRevision = "different-folded-revision"
	require.NotEqual(t, reportID(base), reportID(changed), "a changed folded revision must launch a new evidence run")
}

// slowStoryExecutor runs each story for a moment and may be run concurrently.
type slowStoryExecutor struct{ inFlight, peak *atomic.Int32 }

func (e slowStoryExecutor) ConcurrentStories() bool { return true }

func (e slowStoryExecutor) ExecuteStory(_ context.Context, _, _, storyID string) (StoryExecution, error) {
	now := e.inFlight.Add(1)
	for p := e.peak.Load(); now > p && !e.peak.CompareAndSwap(p, now); p = e.peak.Load() {
	}
	time.Sleep(15 * time.Millisecond)
	e.inFlight.Add(-1)
	return StoryExecution{Passed: true, AccessibilityJSON: `{"contract":"bas-accessibility-snapshot/v1"}`, Artifacts: []Artifact{{Reference: "capture:" + storyID}}, FixtureChecks: cleanFixtureChecks()}, nil
}

// Running a run's stories at the same time changes how long it takes, never
// what it reports: rows and artifacts keep declaration order, and the browser
// allowance bounds how many are in flight.
func TestConcurrentStoriesReportExactlyWhatSequentialStoriesDo(t *testing.T) {
	root := components.Component{ID: "root", LibraryID: "rcl:root", Slug: "root", AssetKind: components.AssetKindComponent}
	reader := assets{root: root, versions: map[string]components.ComponentVersion{"root@1.0.0": {ComponentID: "root", Version: "1.0.0", Content: "export const Root = () => null", ContentSHA256: "root"}}}
	contract := componentStory("s0")
	contract.Stories = nil
	for i := 0; i < 9; i++ {
		id := fmt.Sprintf("s%d", i)
		contract.Stories = append(contract.Stories, components.StoryDefinition{ID: id, Name: id})
	}
	run := func(queue *CaptureQueue, concurrent bool) (Report, int32) {
		var inFlight, peak atomic.Int32
		var executor StoryExecutor = slowStoryExecutor{inFlight: &inFlight, peak: &peak}
		if !concurrent {
			executor = struct{ StoryExecutor }{executor} // hides ConcurrentStories
		}
		runner := Runner{Assets: reader, Stories: stories{"root@1.0.0": contract}, Executor: executor, Now: func() time.Time { return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) }}
		ctx, release, err := queue.Hold(context.Background(), "run")
		require.NoError(t, err)
		defer release()
		report, err := runner.Run(ctx, Request{ComponentID: "root", Version: "1.0.0"})
		require.NoError(t, err)
		return report, peak.Load()
	}
	sequential, seqPeak := run(NewCaptureQueue(3), false)
	concurrent, concPeak := run(NewCaptureQueue(3), true)
	require.Equal(t, int32(1), seqPeak)
	require.Equal(t, int32(3), concPeak, "the run used its whole allowance")
	require.Equal(t, sequential, concurrent, "same rows, same artifacts, same order")
}
