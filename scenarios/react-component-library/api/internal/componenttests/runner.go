package componenttests

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"react-component-library/internal/components"
)

type Stage string

const (
	StageClosure  Stage = "closure_integrity"
	StageStatic   Stage = "source_integrity"
	StageContract Stage = "contract_validation"
	StageDeclared Stage = "declared_behavior"
	StageEvidence Stage = "experience_evidence"
	// StageFixture holds the harness's visual measurements of each fixture (see
	// fixture_checks.go): per story, one natural-size result plus one result
	// for every registered width, plus one stress reading and one
	// squeezed reading and, on the story that carries the contract's option aliases, one
	// reading per aliased option, all sharing the story as Subject. Result.FixtureWidth,
	// Result.FixtureStress, Result.FixtureSqueeze and Result.FixtureAlias tell them
	// apart (width 0 and none of the others is the natural size), so any consumer that lists, counts or joins results by Stage and
	// Subject must also group by them.
	StageFixture Stage = "fixture_checks"
)

type Verdict string

const (
	VerdictPassed  Verdict = "passed"
	VerdictFailed  Verdict = "failed"
	VerdictBlocked Verdict = "blocked"
)

type Result struct {
	Stage          Stage                     `json:"stage"`
	AssetLibraryID string                    `json:"assetLibraryId"`
	Version        string                    `json:"version"`
	Subject        string                    `json:"subject,omitempty"`
	Geometry       *components.StoryGeometry `json:"geometry,omitempty"`
	Verdict        Verdict                   `json:"verdict"`
	Message        string                    `json:"message,omitempty"`
	Remediation    string                    `json:"remediation,omitempty"`
	Evidence       []Evidence                `json:"evidence,omitempty"`
}

type Evidence struct {
	Kind              string               `json:"kind"`
	Console           *ConsoleEvidence     `json:"console,omitempty"`
	Performance       *PerformanceEvidence `json:"performance,omitempty"`
	AccessibilityJSON string               `json:"accessibilityJson,omitempty"`
	Artifacts         []string             `json:"artifacts,omitempty"`
	FixtureChecks     *FixtureChecks       `json:"fixtureChecks,omitempty"`
}

type ConsoleEvidence struct {
	ConsoleErrors  []string `json:"consoleErrors,omitempty"`
	PageErrors     []string `json:"pageErrors,omitempty"`
	FailedRequests []string `json:"failedRequests,omitempty"`
}

type PerformanceEvidence struct {
	MountMS       float64   `json:"mountMs"`
	CommitCount   int       `json:"commitCount"`
	RerenderCount int       `json:"rerenderCount"`
	LongTasks     []float64 `json:"longTasks,omitempty"`
	NodeCount     int       `json:"nodeCount"`
}
type Artifact struct {
	Kind, Label, StoryID, AssetLibraryID, Version, Reference string
}
type Report struct {
	ID              string `json:"id"`
	RootComponentID string `json:"rootComponentId"`
	RootLibraryID   string `json:"rootLibraryId"`
	RootVersion     string `json:"rootVersion"`
	IncludeClosure  bool   `json:"includeClosure"`
	SourceRevision  string `json:"sourceRevision,omitempty"`
	// ExecutorKey is the executor's freshness key at the time of the run (see
	// freshness.go). The report ID folds it in as a hash, so only this text can
	// say which input moved. Empty on reports taken before it was recorded.
	ExecutorKey string     `json:"executorKey,omitempty"`
	CreatedAt   time.Time  `json:"createdAt"`
	Verdict     Verdict    `json:"verdict"`
	Results     []Result   `json:"results"`
	Artifacts   []Artifact `json:"artifacts"`
}
type Request struct {
	ComponentID, Version string
	IncludeClosure       bool
}

// ValidationError identifies an invalid runner request with a stable code for
// the CLI and workbench instead of returning an opaque transport error.
type ValidationError struct {
	Code, Field, Detail string
}

func (e ValidationError) Error() string {
	if e.Field == "" {
		return e.Code + ": " + e.Detail
	}
	return fmt.Sprintf("%s at %s: %s", e.Code, e.Field, e.Detail)
}

// StoryReader supplies validated story expectations. It never exposes setup
// or executable values: the story contract is the sole preview/test boundary.
type StoryReader interface {
	ListStories(context.Context, components.StoryQuery) ([]components.ComponentStory, error)
}

// StoryExecution is the browser-observed outcome of one rendered story. The
// runner intentionally consumes the preview harness result rather than
// reimplementing DOM assertions in Go.
type StoryExecution struct {
	Passed            bool
	Failures          []string
	Duration          time.Duration
	Console           ConsoleEvidence
	Performance       PerformanceEvidence
	AxeResults        *StoryAxeResults
	AccessibilityJSON string
	Artifacts         []Artifact
	// FixtureChecks is nil when the harness reported none or a schema this
	// runner does not read; FixtureChecksNote then says why when it is known.
	FixtureChecks     *FixtureChecks
	FixtureChecksNote string
	// WidthChecks are the readings the harness took of the same story at each
	// requested viewport width, in the same page visit. A
	// reading the harness did not deliver, or delivered unreadably, is absent:
	// the consumer sees the width as not measured, never as passed.
	WidthChecks []*FixtureChecks
	// StressCheck is the reading the harness took of the same story with an
	// unbroken word appended to every text node, in the same page visit. Nil
	// when it was not delivered, was unreadable, or the story has no text.
	StressCheck *FixtureChecks
	// SqueezeCheck is the reading the harness took of the same story with each
	// row of the subject giving its items half the width they ask for, in the
	// same page visit. Nil when it was not delivered or was unreadable.
	SqueezeCheck *FixtureChecks
	// AliasChecks are the readings the harness took of the contract's declared
	// option aliases (only on the story that carries them), one per aliased
	// option, in the same page visit.
	AliasChecks []*FixtureChecks
	// EnvironmentChecks are the same story measured in RTL and reduced-motion
	// environments during the original page visit.
	EnvironmentChecks []*FixtureChecks
}

// StoryAxeResults is the sanitized, versioned output produced by the isolated
// RCL story harness. It is merged into the persisted accessibility snapshot.
// Violations is never omitted: on a complete run an empty list is the
// measurement ("axe found nothing"), and readers treat a missing list as an
// unmeasured run.
type StoryAxeResults struct {
	Schema     string              `json:"schema"`
	Status     string              `json:"status"`
	Reason     string              `json:"reason,omitempty"`
	Engine     string              `json:"engine,omitempty"`
	Version    string              `json:"version,omitempty"`
	Violations []StoryAxeViolation `json:"violations"`
}

type StoryAxeViolation struct {
	ID          string   `json:"id"`
	Impact      string   `json:"impact"`
	Description string   `json:"description"`
	Targets     []string `json:"targets,omitempty"`
}

// ExecutorUnavailableError means the browser harness cannot run in the
// current environment. It is deliberately distinct from a rendered-story
// failure: absence of Chrome must leave an auditable blocked result rather
// than falsely reporting a behavioral regression.
type ExecutorUnavailableError struct{ Err error }

func (e ExecutorUnavailableError) Error() string {
	if e.Err == nil {
		return "story executor is unavailable"
	}
	return "story executor is unavailable: " + e.Err.Error()
}

func (e ExecutorUnavailableError) Unwrap() error { return e.Err }

// StoryExecutor loads the production preview harness for one immutable story.
// It is a narrow seam so runner tests can calibrate pass, fail, and no-mount
// outcomes without starting a browser.
type StoryExecutor interface {
	ExecuteStory(context.Context, string, string, string) (StoryExecution, error)
}

// StoryGeometryExecutor applies the versioned story's declared viewport when
// the executor owns browser capture. Executors without this optional
// capability keep their existing behavior.
type StoryGeometryExecutor interface {
	ExecuteStoryWithGeometry(context.Context, string, string, string, *components.StoryGeometry) (StoryExecution, error)
}

// ExecutorProber is an optional preflight capability for executors backed by
// an external browser service. Providers can fail a validation phase before
// scheduling a corpus of jobs when that service is unavailable.
type ExecutorProber interface {
	Probe(context.Context) error
}

// ExecutorInspector is an optional read-only provider diagnostic for an
// executor whose route can be selected dynamically. The returned observation
// must come from the same executor instance used for capture.
type ExecutorInspector interface {
	InspectProvider(context.Context) (BASProviderInspection, error)
}

// StorySheetExecutor is an optional capability of the production BAS
// executor. Individual story captures remain authoritative; sheets are
// bounded review accelerators and therefore never replace StoryExecutor.
type StorySheetExecutor interface {
	ExecuteStorySheet(context.Context, string, string, []string) (StoryExecution, error)
}

type Runner struct {
	Assets   components.DependencyReader
	Stories  StoryReader
	Executor StoryExecutor
	Now      func() time.Time
	// Revision folds a version's source into its report identity. It is given the
	// asset's library id (always set, unlike the catalog id, which catalog-less
	// assets lack) and the version.
	Revision func(ctx context.Context, libraryID, version string) (string, error)
	Pages    func(context.Context, string) (components.PageStorySubject, error)
}

// Run performs the deterministic, safe pre-harness stages. Browser and React
// harness adapters consume the normalized report later; this stage proves that
// no runtime can start until the versioned closure and restricted contract are
// valid. It is deliberately failure-isolating: one bad sibling contract does
// not hide the others.
func (r Runner) Run(ctx context.Context, request Request) (Report, error) {
	if strings.HasPrefix(request.ComponentID, components.PageStoryPrefix) {
		return r.runPage(ctx, request)
	}
	if r.Assets == nil || r.Stories == nil {
		return Report{}, fmt.Errorf("component test runner is not configured")
	}
	if strings.TrimSpace(request.ComponentID) == "" || strings.TrimSpace(request.Version) == "" {
		return Report{}, ValidationError{Code: "version_required", Detail: "component id and explicit version are required"}
	}
	closure, err := components.ResolveDependencyClosure(ctx, r.Assets, request.ComponentID, request.Version)
	if err != nil {
		return Report{}, err
	}
	if !request.IncludeClosure {
		closure = closure[len(closure)-1:]
	}
	now := time.Now().UTC()
	if r.Now != nil {
		now = r.Now().UTC()
	}
	// ResolveDependencyClosure accepts every public component identifier the
	// components service supports (internal id, library id, catalog id, or
	// slug). Persist the canonical internal id so rerun/list operations use
	// the same identity regardless of which public identifier started the run.
	root := closure[len(closure)-1].Asset
	report := Report{RootComponentID: root.ID, RootLibraryID: root.LibraryID, RootVersion: request.Version, IncludeClosure: request.IncludeClosure, CreatedAt: now}
	if r.Revision != nil {
		revision, revisionErr := r.Revision(ctx, root.LibraryID, request.Version)
		if revisionErr != nil {
			return Report{}, fmt.Errorf("compute source revision for %s@%s: %w", root.LibraryID, request.Version, revisionErr)
		}
		report.SourceRevision = revision
	}
	report.ID = reportID(report)
	for _, resolved := range closure {
		asset, version := resolved.Asset, resolved.Version
		report.Results = append(report.Results, Result{Stage: StageClosure, AssetLibraryID: asset.LibraryID, Version: version.Version, Verdict: VerdictPassed, Message: "version-pinned asset resolved"})
		report.Results = append(report.Results, staticSourceResult(asset, version))
		results, artifacts, storyErr := r.directStoryResults(ctx, asset, version)
		if storyErr != nil {
			return Report{}, storyErr
		}
		report.Results = append(report.Results, results...)
		report.Artifacts = append(report.Artifacts, artifacts...)
	}
	// The revision above names the bytes this run set out to measure, and every
	// story is rendered from the files as they are when it is rendered, minutes
	// later. A source edit that lands in between would leave a report that
	// claims one revision and holds readings of two; it is discarded instead.
	if r.Revision != nil {
		after, revisionErr := r.Revision(ctx, root.LibraryID, request.Version)
		if revisionErr != nil {
			return Report{}, fmt.Errorf("compute source revision for %s@%s: %w", root.LibraryID, request.Version, revisionErr)
		}
		if after != report.SourceRevision {
			return Report{}, &SourceChangedError{LibraryID: root.LibraryID, Version: request.Version, Before: report.SourceRevision, After: after}
		}
	}
	report.Verdict = VerdictPassed
	for _, result := range report.Results {
		if result.Verdict == VerdictFailed {
			report.Verdict = VerdictFailed
			break
		}
		if result.Verdict == VerdictBlocked {
			report.Verdict = VerdictBlocked
		}
	}
	return report, nil
}

// SourceChangedError reports a run whose source changed while its stories were
// being measured. Its readings span two revisions, so no report is stored for it.
type SourceChangedError struct {
	LibraryID, Version string
	Before, After      string
}

func (e *SourceChangedError) Error() string {
	return fmt.Sprintf("the source of %s@%s changed while it was being measured (revision %.12s, then %.12s); the run was discarded", e.LibraryID, e.Version, e.Before, e.After)
}

// directStoryResults accepts the same validated story.json contract that
// drives the preview workbench; no second behavior declaration is required.
func (r Runner) directStoryResults(ctx context.Context, asset components.Component, version components.ComponentVersion) ([]Result, []Artifact, error) {
	if asset.AssetKind == components.AssetKindFoundation {
		return []Result{{
			Stage:          StageContract,
			AssetLibraryID: asset.LibraryID,
			Version:        version.Version,
			Verdict:        VerdictPassed,
			Message:        "non-renderable foundation validated as a source-only closure member",
		}}, nil, nil
	}
	projected, err := r.Stories.ListStories(ctx, components.StoryQuery{ComponentID: asset.ID, Version: version.Version, Limit: 20})
	if err != nil {
		return nil, nil, fmt.Errorf("list stories for %s@%s: %w", asset.LibraryID, version.Version, err)
	}
	if len(projected) != 1 {
		return []Result{{Stage: StageContract, AssetLibraryID: asset.LibraryID, Version: version.Version, Verdict: VerdictFailed, Message: "asset version must have exactly one indexed story contract", Remediation: "add one valid story.json and reindex"}}, nil, nil
	}
	var story components.StoryContract
	if err := json.Unmarshal([]byte(projected[0].ContractJSON), &story); err != nil {
		return nil, nil, fmt.Errorf("decode story contract for %s@%s: %w", asset.LibraryID, version.Version, err)
	}
	return r.contractStoryResults(ctx, asset, version, story)
}

// hasFixtureRow reports whether the story's rendered fixtures are measured. A
// page is the application's own route, not a component fixture, and its
// capture is produced by the UI rather than the preview harness.
func hasFixtureRow(story components.StoryContract) bool {
	return story.Kind != components.StoryKindPage
}

// appendUnrenderedFixture gives a story that could not be run its fixture
// row anyway, so the component rollup counts it instead of omitting it. The
// row carries the cause and the remediation the declared result already gave:
// a story that never rendered has no layout, text or contrast to fix.
func appendUnrenderedFixture(results []Result, story components.StoryContract, asset components.Component, version components.ComponentVersion, definition components.StoryDefinition, failed bool, reason, cause, remediation string) []Result {
	if !hasFixtureRow(story) {
		return results
	}
	row := fixtureResult(asset, version, definition, StoryExecution{FixtureChecks: unrenderedFixtureChecks(failed, reason)})
	row.Message = cause
	row.Remediation = remediation
	return append(results, row)
}

const (
	executorUnavailableRemediation = "install or configure Chrome before trusting story results"
	notRenderedRemediation         = "the story did not mount, so there is nothing to measure yet: fix the mount error above (preview harness, story or component), then rerun; its fixture checks follow once it renders"
)

// ConcurrentStoryExecutor is implemented by an executor whose stories may be
// run at the same time (BAS opens a separate browser context per capture). The
// runner only fans a run's stories out across the browser allowance for one
// that says so.
type ConcurrentStoryExecutor interface {
	ConcurrentStories() bool
}

func (r Runner) storiesAreConcurrent() bool {
	executor, ok := r.Executor.(ConcurrentStoryExecutor)
	return ok && executor.ConcurrentStories()
}

// storyOutcome is what testing one story (or one review sheet) produced. Each
// is built apart from the others and joined in declaration order, so running
// them concurrently never changes the report.
type storyOutcome struct {
	results   []Result
	artifacts []Artifact
}

// Only one iframe owns keyboard focus. Retain the review sheet for every
// story, but never make focus assertions compete with sibling frames.
func reviewSheetGroups(stories []components.StoryDefinition) [][]string {
	var groups [][]string
	var batch []string
	flush := func() {
		if len(batch) > 0 {
			groups = append(groups, batch)
			batch = nil
		}
	}
	for _, story := range stories {
		focus := false
		for _, expect := range story.Expect {
			if strings.Contains(expect.Selector, ":focus") {
				focus = true
				break
			}
		}
		if focus {
			flush()
			groups = append(groups, []string{story.ID})
			continue
		}
		batch = append(batch, story.ID)
		if len(batch) == 4 {
			flush()
		}
	}
	flush()
	return groups
}

func (r Runner) contractStoryResults(ctx context.Context, asset components.Component, version components.ComponentVersion, story components.StoryContract) ([]Result, []Artifact, error) {
	results := []Result{{Stage: StageContract, AssetLibraryID: asset.LibraryID, Version: version.Version, Verdict: VerdictPassed, Message: "validated story contract accepted"}}
	artifacts := make([]Artifact, 0, len(story.Stories)*4+1)
	concurrent := r.storiesAreConcurrent()
	outcomes := make([]storyOutcome, len(story.Stories))
	ForEach(ctx, len(story.Stories), concurrent, func(i int) {
		outcomes[i] = r.storyOutcome(ctx, asset, version, story, story.Stories[i])
	})
	for _, outcome := range outcomes {
		results = append(results, outcome.results...)
		artifacts = append(artifacts, outcome.artifacts...)
	}
	if sheetExecutor, ok := r.Executor.(StorySheetExecutor); ok && len(story.Stories) > 1 && story.Kind != components.StoryKindPage {
		groups := reviewSheetGroups(story.Stories)
		sheets := make([]storyOutcome, len(groups))
		ForEach(ctx, len(groups), concurrent, func(i int) {
			sheets[i] = r.sheetOutcome(ctx, sheetExecutor, asset, version, groups[i])
		})
		for _, sheet := range sheets {
			results = append(results, sheet.results...)
			artifacts = append(artifacts, sheet.artifacts...)
		}
	}
	artifacts = append(artifacts, Artifact{Kind: "story-contract", Label: "story.json", AssetLibraryID: asset.LibraryID, Version: version.Version, Reference: asset.LibraryID + "@" + version.Version + ":story.json"})
	return results, artifacts, nil
}

// storyOutcome runs one story and turns what the executor saw into its rows.
func (r Runner) storyOutcome(ctx context.Context, asset components.Component, version components.ComponentVersion, story components.StoryContract, definition components.StoryDefinition) storyOutcome {
	var results []Result
	if r.Executor == nil {
		return storyOutcome{results: []Result{{Stage: StageDeclared, AssetLibraryID: asset.LibraryID, Version: version.Version, Subject: definition.ID, Geometry: definition.Geometry, Verdict: VerdictBlocked, Message: "story executor is not configured", Remediation: "configure the preview harness executor before trusting story results"}}}
	}
	var execution StoryExecution
	var err error
	if geometryExecutor, ok := r.Executor.(StoryGeometryExecutor); ok {
		execution, err = geometryExecutor.ExecuteStoryWithGeometry(ctx, asset.LibraryID, version.Version, definition.ID, definition.Geometry)
	} else {
		execution, err = r.Executor.ExecuteStory(ctx, asset.LibraryID, version.Version, definition.ID)
	}
	if err != nil {
		var unavailable ExecutorUnavailableError
		if errors.As(err, &unavailable) {
			results = append(results, Result{Stage: StageDeclared, AssetLibraryID: asset.LibraryID, Version: version.Version, Subject: definition.ID, Geometry: definition.Geometry, Verdict: VerdictBlocked, Message: unavailable.Error(), Remediation: executorUnavailableRemediation})
			results = appendUnrenderedFixture(results, story, asset, version, definition, false, FixtureReasonExecutorUnavailable, unavailable.Error(), executorUnavailableRemediation)
			return storyOutcome{results: results}
		}
		results = append(results, Result{Stage: StageDeclared, AssetLibraryID: asset.LibraryID, Version: version.Version, Subject: definition.ID, Geometry: definition.Geometry, Verdict: VerdictFailed, Message: "story did not render: " + err.Error(), Remediation: notRenderedRemediation})
		results = appendUnrenderedFixture(results, story, asset, version, definition, true, FixtureReasonNotRendered, "story did not render: "+err.Error(), notRenderedRemediation)
		return storyOutcome{results: results}
	}
	message := fmt.Sprintf("rendered story assertion completed in %s", execution.Duration.Round(time.Millisecond))
	if !execution.Passed {
		message = strings.Join(execution.Failures, "; ")
		if message == "" {
			message = "story assertions failed"
		}
	}
	verdict := VerdictPassed
	if !execution.Passed {
		verdict = VerdictFailed
	}
	results = append(results, Result{Stage: StageDeclared, AssetLibraryID: asset.LibraryID, Version: version.Version, Subject: definition.ID, Geometry: definition.Geometry, Verdict: verdict, Message: message, Remediation: remediationFor(verdict), Evidence: storyEvidence(execution)})
	evidenceVerdict := VerdictPassed
	evidenceMessage := "BAS evidence bundle captured and parsed"
	if len(execution.Artifacts) == 0 || strings.TrimSpace(execution.AccessibilityJSON) == "" {
		evidenceVerdict = VerdictBlocked
		evidenceMessage = "BAS did not return the complete structured evidence bundle"
	}
	results = append(results, Result{Stage: StageEvidence, AssetLibraryID: asset.LibraryID, Version: version.Version, Subject: definition.ID, Verdict: evidenceVerdict, Message: evidenceMessage, Remediation: "repair BAS capture artifact production before trusting experience evidence", Evidence: storyEvidence(execution)})
	if hasFixtureRow(story) {
		results = append(results, fixtureResult(asset, version, definition, execution))
		for _, reading := range execution.WidthChecks {
			results = append(results, widthFixtureResult(asset, version, definition, reading))
		}
		if execution.StressCheck != nil {
			results = append(results, stressFixtureResult(asset, version, definition, execution.StressCheck))
		}
		if execution.SqueezeCheck != nil {
			results = append(results, squeezeFixtureResult(asset, version, definition, execution.SqueezeCheck))
		}
		for _, reading := range execution.AliasChecks {
			results = append(results, aliasFixtureResult(asset, version, definition, reading))
		}
		for _, reading := range execution.EnvironmentChecks {
			results = append(results, environmentFixtureResult(asset, version, definition, reading))
		}
	}
	return storyOutcome{results: results, artifacts: execution.Artifacts}
}

// sheetOutcome captures one labelled review sheet of up to four stories.
func (r Runner) sheetOutcome(ctx context.Context, executor StorySheetExecutor, asset components.Component, version components.ComponentVersion, group []string) storyOutcome {
	execution, sheetErr := executor.ExecuteStorySheet(ctx, asset.LibraryID, version.Version, group)
	verdict := VerdictPassed
	message := "BAS labeled story review sheet captured"
	if sheetErr != nil {
		verdict = VerdictFailed
		message = "story review sheet did not render: " + sheetErr.Error()
	} else if !execution.Passed {
		verdict = VerdictFailed
		message = strings.Join(execution.Failures, "; ")
		if message == "" {
			message = "story review sheet assertions failed"
		}
	}
	return storyOutcome{
		results:   []Result{{Stage: StageEvidence, AssetLibraryID: asset.LibraryID, Version: version.Version, Subject: "review-sheet:" + strings.Join(group, ","), Verdict: verdict, Message: message, Remediation: "repair the generic BAS story-sheet route before trusting composite review evidence", Evidence: storyEvidence(execution)}},
		artifacts: execution.Artifacts,
	}
}

func storyEvidence(execution StoryExecution) []Evidence {
	refs := make([]string, 0, len(execution.Artifacts))
	for _, artifact := range execution.Artifacts {
		if artifact.Reference != "" {
			refs = append(refs, artifact.Reference)
		}
	}
	return []Evidence{
		{Kind: "console", Console: &execution.Console},
		{Kind: "performance", Performance: &execution.Performance},
		{Kind: "accessibility", AccessibilityJSON: execution.AccessibilityJSON},
		{Kind: "bas-capture", Artifacts: refs},
	}
}

func remediationFor(verdict Verdict) string {
	if verdict == VerdictFailed {
		return "fix the rendered story expectation or component behavior"
	}
	return ""
}

func staticSourceResult(asset components.Component, version components.ComponentVersion) Result {
	result := Result{Stage: StageStatic, AssetLibraryID: asset.LibraryID, Version: version.Version, Verdict: VerdictPassed, Message: "versioned source integrity accepted"}
	if strings.TrimSpace(version.Content) == "" {
		result.Verdict = VerdictFailed
		result.Message = "versioned entry source is empty"
		result.Remediation = "restore the version entry source before running behavior checks"
		return result
	}
	if strings.TrimSpace(version.ContentSHA256) == "" {
		result.Verdict = VerdictBlocked
		result.Message = "versioned source has no indexed content digest"
		result.Remediation = "reindex the catalog so the immutable source digest is recorded"
	}
	return result
}

func reportID(report Report) string {
	// CreatedAt is evidence metadata, not report identity. Including the clock
	// made a repeated validation of the same immutable closure look like a new
	// report and prevented durable reuse on an unchanged run.
	sum := sha256.Sum256([]byte(strings.Join([]string{report.RootLibraryID, report.RootVersion, fmt.Sprintf("%t", report.IncludeClosure), report.SourceRevision}, "\x00")))
	return "ctr_" + hex.EncodeToString(sum[:8])
}
