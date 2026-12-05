package componenttests

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"react-component-library/internal/components"
	localdb "react-component-library/internal/database"

	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
	dbtest "github.com/vrooli/api-core/databasetest"
)

// readbackRepository is an in-memory repository safe for concurrent callers.
type readbackRepository struct {
	mu      sync.Mutex
	reports map[string]Report
	missing bool
}

func (r *readbackRepository) Save(_ context.Context, report Report) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reports[report.ID] = report
	return nil
}

func (r *readbackRepository) Get(_ context.Context, id string) (Report, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.missing {
		return Report{}, sql.ErrNoRows
	}
	report, ok := r.reports[id]
	if !ok {
		return Report{}, sql.ErrNoRows
	}
	return report, nil
}

func (*readbackRepository) List(context.Context, string, string, int) ([]Report, error) {
	return nil, nil
}

func TestServiceReadsBackReportByExactKeyBeforeSuccess(t *testing.T) {
	root := components.Component{ID: "root", CatalogID: "controls.root", LibraryID: "rcl:root", Slug: "root", AssetKind: components.AssetKindComponent}
	reader := assets{root: root, versions: map[string]components.ComponentVersion{"root@1.0.0": {ComponentID: root.ID, Version: "1.0.0", Content: "export const Root = () => null", ContentSHA256: "root"}}}
	runs := 0
	runner := Runner{Assets: reader, Stories: stories{"root@1.0.0": componentStory("default")}, Executor: countingExecutor{runs: &runs}, Revision: func(context.Context, string, string) (string, error) { return "revision-1", nil }}
	reports := &readbackRepository{reports: map[string]Report{}}
	report, reused, err := NewService(runner, reports).RunWithReuse(context.Background(), Request{ComponentID: root.ID, Version: "1.0.0", IncludeClosure: true})
	require.NoError(t, err)
	require.False(t, reused)
	keyed, ok := reports.reports[report.ID]
	require.True(t, ok, "the returned ID must be the key used for durable storage")
	require.Equal(t, report.ID, keyed.ID)
	require.Equal(t, report.RootLibraryID, keyed.RootLibraryID)
	require.Equal(t, report.RootVersion, keyed.RootVersion)
	require.Equal(t, report.IncludeClosure, keyed.IncludeClosure)
	require.Equal(t, report.SourceRevision, keyed.SourceRevision)
	require.Equal(t, report.Verdict, keyed.Verdict)
}

func TestServiceDoesNotReturnSuccessWhenSavedReportIsMissingOnReadback(t *testing.T) {
	root := components.Component{ID: "root", CatalogID: "controls.root", LibraryID: "rcl:root", Slug: "root", AssetKind: components.AssetKindComponent}
	reader := assets{root: root, versions: map[string]components.ComponentVersion{"root@1.0.0": {ComponentID: root.ID, Version: "1.0.0", Content: "export const Root = () => null", ContentSHA256: "root"}}}
	runs := 0
	runner := Runner{Assets: reader, Stories: stories{"root@1.0.0": componentStory("default")}, Executor: countingExecutor{runs: &runs}, Revision: func(context.Context, string, string) (string, error) { return "revision-1", nil }}
	reports := &readbackRepository{reports: map[string]Report{}, missing: true}
	report, reused, err := NewService(runner, reports).RunWithReuse(context.Background(), Request{ComponentID: root.ID, Version: "1.0.0", IncludeClosure: true})
	require.Error(t, err)
	require.NotErrorIs(t, err, sql.ErrNoRows, "readback absence must be surfaced as an internal postcondition failure")
	require.Contains(t, err.Error(), "could not be read back")
	require.Empty(t, report.ID, "a passing execution must not escape as success without exact-ID readback")
	require.False(t, reused)
	require.Equal(t, 1, runs)
}

type countingExecutor struct{ runs *int }

type changingFreshnessExecutor struct {
	runs      *int
	freshness *string
}

func (e changingFreshnessExecutor) ReportFreshnessKey() string { return *e.freshness }

func (e countingExecutor) ExecuteStory(context.Context, string, string, string) (StoryExecution, error) {
	(*e.runs)++
	return StoryExecution{Passed: true, AccessibilityJSON: `{"contract":"bas-accessibility-snapshot/v1"}`, FixtureChecks: cleanFixtureChecks()}, nil
}

func (e changingFreshnessExecutor) ExecuteStory(context.Context, string, string, string) (StoryExecution, error) {
	(*e.runs)++
	return StoryExecution{Passed: true, AccessibilityJSON: `{"contract":"bas-accessibility-snapshot/v1"}`, Artifacts: []Artifact{{Reference: "test://capture"}}, FixtureChecks: cleanFixtureChecks()}, nil
}

func TestServiceReusesReportForUnchangedFoldedRevision(t *testing.T) {
	database := dbtest.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), database, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(components.Schema)))
	root := components.Component{ID: "root", CatalogID: "controls.root", LibraryID: "rcl:root", Slug: "root", AssetKind: components.AssetKindComponent}
	reader := assets{root: root, versions: map[string]components.ComponentVersion{"root@1.0.0": {ComponentID: root.ID, Version: "1.0.0", Content: "export const Root = () => null", ContentSHA256: "root"}}}
	runs := 0
	runner := Runner{
		Assets:   reader,
		Stories:  stories{"root@1.0.0": componentStory("default")},
		Executor: countingExecutor{runs: &runs},
		Revision: func(context.Context, string, string) (string, error) { return "folded-revision-1", nil },
	}
	service := NewService(runner, NewSQLiteRepository(database))
	first, reused, err := service.RunWithReuse(context.Background(), Request{ComponentID: "root", Version: "1.0.0"})
	require.NoError(t, err)
	require.False(t, reused)
	require.Equal(t, 1, runs)
	second, reused, err := service.RunWithReuse(context.Background(), Request{ComponentID: "root", Version: "1.0.0"})
	require.NoError(t, err)
	require.True(t, reused)
	require.Equal(t, first.ID, second.ID)
	require.Equal(t, "folded-revision-1", second.SourceRevision)
	require.Equal(t, 1, runs, "unchanged revision must not launch the story executor again")
}

func TestServiceRetriesBlockedReportForUnchangedFoldedRevision(t *testing.T) {
	database := dbtest.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), database, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(components.Schema)))
	root := components.Component{ID: "root", CatalogID: "controls.root", LibraryID: "rcl:root", Slug: "root", AssetKind: components.AssetKindComponent}
	reader := assets{root: root, versions: map[string]components.ComponentVersion{"root@1.0.0": {ComponentID: root.ID, Version: "1.0.0", Content: "export const Root = () => null", ContentSHA256: "root"}}}
	runs := 0
	runner := Runner{
		Assets:   reader,
		Stories:  stories{"root@1.0.0": componentStory("default")},
		Executor: countingExecutor{runs: &runs},
		Revision: func(context.Context, string, string) (string, error) { return "folded-revision-1", nil },
	}
	reports := NewSQLiteRepository(database)
	blocked := Report{ID: reportID(Report{RootLibraryID: root.LibraryID, RootVersion: "1.0.0", SourceRevision: "folded-revision-1"}), RootLibraryID: root.LibraryID, RootVersion: "1.0.0", SourceRevision: "folded-revision-1", Verdict: VerdictBlocked, Results: []Result{{Stage: StageDeclared, Verdict: VerdictBlocked, Message: "story executor is unavailable: Chrome not found"}}}
	require.NoError(t, reports.Save(context.Background(), blocked))
	service := NewService(runner, reports)
	_, reused, err := service.RunWithReuse(context.Background(), Request{ComponentID: "root", Version: "1.0.0"})
	require.NoError(t, err)
	require.False(t, reused, "an environment-blocked report must be retried")
	require.Equal(t, 1, runs)
}

func TestServiceDoesNotReuseReportAfterFoldedRevisionChanges(t *testing.T) {
	database := dbtest.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), database, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(components.Schema)))
	root := components.Component{ID: "root", CatalogID: "controls.root", LibraryID: "rcl:root", Slug: "root", AssetKind: components.AssetKindComponent}
	reader := assets{root: root, versions: map[string]components.ComponentVersion{"root@1.0.0": {ComponentID: root.ID, Version: "1.0.0", Content: "export const Root = () => null", ContentSHA256: "root"}}}
	revision := "folded-revision-1"
	runs := 0
	runner := Runner{
		Assets:   reader,
		Stories:  stories{"root@1.0.0": componentStory("default")},
		Executor: countingExecutor{runs: &runs},
		Revision: func(context.Context, string, string) (string, error) { return revision, nil },
	}
	service := NewService(runner, NewSQLiteRepository(database))
	_, reused, err := service.RunWithReuse(context.Background(), Request{ComponentID: "root", Version: "1.0.0"})
	require.NoError(t, err)
	require.False(t, reused)

	revision = "folded-revision-2"
	_, reused, err = service.RunWithReuse(context.Background(), Request{ComponentID: "root", Version: "1.0.0"})
	require.NoError(t, err)
	require.False(t, reused, "a changed folded revision must launch a fresh report")
	require.Equal(t, 2, runs)
}

func TestServiceDoesNotReuseFailedReportAfterExecutorFreshnessChanges(t *testing.T) {
	database := dbtest.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), database, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(components.Schema)))
	root := components.Component{ID: "root", CatalogID: "controls.root", LibraryID: "rcl:root", Slug: "root", AssetKind: components.AssetKindComponent}
	reader := assets{root: root, versions: map[string]components.ComponentVersion{"root@1.0.0": {ComponentID: root.ID, Version: "1.0.0", Content: "export const Root = () => null", ContentSHA256: "root"}}}
	freshness := "executor-policy-1"
	runs := 0
	runner := Runner{
		Assets: reader, Stories: stories{"root@1.0.0": componentStory("default")},
		Executor: changingFreshnessExecutor{runs: &runs, freshness: &freshness},
		Revision: func(context.Context, string, string) (string, error) { return "folded-revision-1", nil },
	}
	reports := NewSQLiteRepository(database)
	old := Report{
		ID:              withExecutorFreshness(reportID(Report{RootLibraryID: root.LibraryID, RootVersion: "1.0.0", IncludeClosure: true, SourceRevision: "folded-revision-1"}), freshness),
		RootComponentID: root.ID, RootLibraryID: root.LibraryID, RootVersion: "1.0.0", IncludeClosure: true,
		SourceRevision: "folded-revision-1", Verdict: VerdictFailed,
		Results: []Result{{Stage: StageEvidence, Verdict: VerdictFailed, Message: "stale executor evidence"}},
	}
	require.NoError(t, reports.Save(context.Background(), old))

	freshness = "executor-policy-2"
	service := NewService(runner, reports)
	fresh, reused, err := service.RunWithReuse(context.Background(), Request{ComponentID: root.ID, Version: "1.0.0", IncludeClosure: true})
	require.NoError(t, err)
	require.False(t, reused, "a failed report from an earlier executor policy cannot stand as current evidence")
	require.Equal(t, 1, runs)
	require.Equal(t, VerdictPassed, fresh.Verdict)
	require.Equal(t, root.LibraryID, fresh.RootLibraryID)
	require.Equal(t, "1.0.0", fresh.RootVersion)
	require.True(t, fresh.IncludeClosure)
	require.Equal(t, "folded-revision-1", fresh.SourceRevision)
	require.NotEqual(t, old.ID, fresh.ID)

	_, reused, err = service.RunWithReuse(context.Background(), Request{ComponentID: root.ID, Version: "1.0.0", IncludeClosure: true})
	require.NoError(t, err)
	require.True(t, reused, "the same executor policy and exact source/closure identity remain reusable")
	require.Equal(t, 1, runs)
}

func TestServiceRerunReportIsReusableWithCurrentExecutorFreshness(t *testing.T) {
	database := dbtest.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), database, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(components.Schema)))
	root := components.Component{ID: "root", CatalogID: "controls.root", LibraryID: "rcl:root", Slug: "root", AssetKind: components.AssetKindComponent}
	reader := assets{root: root, versions: map[string]components.ComponentVersion{"root@1.0.0": {ComponentID: root.ID, Version: "1.0.0", Content: "export const Root = () => null", ContentSHA256: "root"}}}
	freshness := "executor-policy-1"
	runs := 0
	runner := Runner{
		Assets: reader, Stories: stories{"root@1.0.0": componentStory("default")},
		Executor: changingFreshnessExecutor{runs: &runs, freshness: &freshness},
		Revision: func(context.Context, string, string) (string, error) { return "folded-revision-1", nil },
	}
	service := NewService(runner, NewSQLiteRepository(database))
	request := Request{ComponentID: root.ID, Version: "1.0.0", IncludeClosure: true}

	original, reused, err := service.RunWithReuse(context.Background(), request)
	require.NoError(t, err)
	require.False(t, reused)
	require.Equal(t, 1, runs)

	rerun, err := service.Rerun(context.Background(), original.ID)
	require.NoError(t, err)
	require.Equal(t, 2, runs, "explicit rerun must execute the story again")
	require.Equal(t, original.ID, rerun.ID, "rerun output must retain the same source, root, version, closure, and executor identity")
	require.Equal(t, root.ID, rerun.RootComponentID)
	require.Equal(t, root.LibraryID, rerun.RootLibraryID)
	require.Equal(t, "1.0.0", rerun.RootVersion)
	require.True(t, rerun.IncludeClosure)
	require.Equal(t, "folded-revision-1", rerun.SourceRevision)

	stored, err := service.Get(context.Background(), rerun.ID)
	require.NoError(t, err)
	require.Equal(t, rerun.ID, stored.ID)
	require.Equal(t, root.ID, stored.RootComponentID)
	require.Equal(t, root.LibraryID, stored.RootLibraryID)
	require.Equal(t, "1.0.0", stored.RootVersion)
	require.True(t, stored.IncludeClosure)
	require.Equal(t, "folded-revision-1", stored.SourceRevision)

	reusedReport, reused, err := service.RunWithReuse(context.Background(), request)
	require.NoError(t, err)
	require.True(t, reused, "rerun output with the current executor key and unchanged source binding must be reusable")
	require.Equal(t, rerun.ID, reusedReport.ID)
	require.Equal(t, root.ID, reusedReport.RootComponentID)
	require.Equal(t, root.LibraryID, reusedReport.RootLibraryID)
	require.Equal(t, "1.0.0", reusedReport.RootVersion)
	require.True(t, reusedReport.IncludeClosure)
	require.Equal(t, "folded-revision-1", reusedReport.SourceRevision)
	require.Equal(t, 2, runs, "reuse after rerun must not execute the story again")
}

func TestCurrencyIsTrueOnlyWhenARunNowWouldReuseTheReport(t *testing.T) {
	database := dbtest.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), database, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(components.Schema)))
	root := components.Component{ID: "root", CatalogID: "controls.root", LibraryID: "rcl:root", Slug: "root", AssetKind: components.AssetKindComponent}
	reader := assets{root: root, versions: map[string]components.ComponentVersion{"root@1.0.0": {ComponentID: root.ID, Version: "1.0.0", Content: "export const Root = () => null", ContentSHA256: "root"}}}
	revision, freshness, runs := "folded-revision-1", "executor-policy-1", 0
	runner := Runner{
		Assets: reader, Stories: stories{"root@1.0.0": componentStory("default")},
		Executor: changingFreshnessExecutor{runs: &runs, freshness: &freshness},
		Revision: func(context.Context, string, string) (string, error) { return revision, nil },
	}
	service := NewService(runner, NewSQLiteRepository(database))
	report, _, err := service.RunWithReuse(context.Background(), Request{ComponentID: root.ID, Version: "1.0.0"})
	require.NoError(t, err)

	currency := func(r Report) Currency { return service.Currency(context.Background())(r) }
	require.Equal(t, Currency{Current: true}, currency(report), "an unchanged source and policy would reuse the report")

	revision = "folded-revision-2"
	require.Equal(t, Currency{Reason: StaleSourceChanged}, currency(report), "the source moved on since this run")

	revision, freshness = "folded-revision-1", "executor-policy-2"
	require.Equal(t, Currency{Reason: StaleMeasurementChanged}, currency(report), "the measurement moved on since this run")

	freshness = "executor-policy-1"
	blocked := report
	blocked.Results = []Result{{Stage: StageDeclared, Verdict: VerdictBlocked, Message: "story executor is unavailable: Chrome not found"}}
	require.Equal(t, Currency{Reason: StaleExecutorUnavailable}, currency(blocked), "an environment-blocked report is retried, never reused")
}

// The reason names which executor input moved, read from the key stored with
// the report: the capture policy version is told apart from the measurement
// digests, and a report with no stored key can only say the measurement moved.
func TestMovedExecutorInputNamesThePolicyApartFromTheMeasurement(t *testing.T) {
	key := func(capture int, harness, rendering, rows string) string {
		return freshnessInputs{CapturePolicy: capture, Harness: harness, Rendering: rendering, RowMapping: rows}.Key()
	}
	base := key(7, "h1", "r1", "m1")
	for name, tc := range map[string]struct {
		stored, current string
		want            StaleReason
	}{
		"capture policy":   {base, key(8, "h1", "r1", "m1"), StalePolicyChanged},
		"harness":          {base, key(7, "h2", "r1", "m1"), StaleMeasurementChanged},
		"rendering":        {base, key(7, "h1", "r2", "m1"), StaleMeasurementChanged},
		"row mapping":      {base, key(7, "h1", "r1", "m2"), StaleMeasurementChanged},
		"policy wins":      {base, key(8, "h2", "r2", "m2"), StalePolicyChanged},
		"no stored key":    {"", base, StaleMeasurementChanged},
		"foreign key form": {"policy-1", "policy-2", StaleMeasurementChanged},
	} {
		require.Equal(t, tc.want, movedExecutorInput(tc.stored, tc.current), name)
	}
}

func TestCurrencyIsFalseWithoutARevisionAuthority(t *testing.T) {
	root := components.Component{ID: "root", CatalogID: "controls.root", LibraryID: "rcl:root", Slug: "root", AssetKind: components.AssetKindComponent}
	reader := assets{root: root, versions: map[string]components.ComponentVersion{"root@1.0.0": {ComponentID: root.ID, Version: "1.0.0", Content: "export const Root = () => null", ContentSHA256: "root"}}}
	service := NewService(Runner{Assets: reader, Stories: stories{"root@1.0.0": componentStory("default")}}, &readbackRepository{reports: map[string]Report{}})
	report := Report{ID: "any", RootComponentID: root.ID, RootVersion: "1.0.0"}
	require.Equal(t, Currency{Reason: StaleNotComparable}, service.Currency(context.Background())(report), "reuse is disabled without a revision, so nothing is current")
}

// TestRunReusableAndCurrencyShareOneReuseRule drives one stored report through
// every state that can make it stale or retryable and requires RunWithReuse,
// Reusable and Currency to agree each time. They used to carry three copies of
// the rule, and the preflight (Reusable) served environment-blocked reports
// that Currency called stale.
func TestRunReusableAndCurrencyShareOneReuseRule(t *testing.T) {
	root := components.Component{ID: "root", CatalogID: "controls.root", LibraryID: "rcl:root", Slug: "root", AssetKind: components.AssetKindComponent}
	reader := assets{root: root, versions: map[string]components.ComponentVersion{"root@1.0.0": {ComponentID: root.ID, Version: "1.0.0", Content: "export const Root = () => null", ContentSHA256: "root"}}}
	unavailable := []Result{{Stage: StageDeclared, Verdict: VerdictBlocked, Message: "story executor is unavailable: Chrome not found"}}
	incomplete := []Result{{Stage: StageEvidence, Verdict: VerdictBlocked, Message: "BAS did not return the complete structured evidence bundle"}}
	cases := []struct {
		name      string
		revision  string // the revision the current source produces
		freshness string // the executor's current key
		results   []Result
		reusable  bool
		reason    StaleReason
	}{
		{"unchanged", "rev-1", "policy-1", nil, true, StaleNone},
		{"incomplete evidence stays reusable", "rev-1", "policy-1", incomplete, true, StaleNone},
		{"source moved", "rev-2", "policy-1", nil, false, StaleSourceChanged},
		{"executor inputs moved", "rev-1", "policy-2", nil, false, StaleMeasurementChanged},
		{"executor unavailable is retried", "rev-1", "policy-1", unavailable, false, StaleExecutorUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			revision, freshness, runs := "rev-1", "policy-1", 0
			runner := Runner{
				Assets: reader, Stories: stories{"root@1.0.0": componentStory("default")},
				Executor: changingFreshnessExecutor{runs: &runs, freshness: &freshness},
				Revision: func(context.Context, string, string) (string, error) { return revision, nil },
			}
			reports := &readbackRepository{reports: map[string]Report{}}
			service := NewService(runner, reports)
			request := Request{ComponentID: root.ID, Version: "1.0.0"}
			stored, _, err := service.RunWithReuse(context.Background(), request)
			require.NoError(t, err)
			stored.Results = tc.results
			if tc.results != nil {
				stored.Verdict = VerdictBlocked
			}
			reports.reports[stored.ID] = stored
			runs = 0

			revision, freshness = tc.revision, tc.freshness
			_, found, err := service.Reusable(context.Background(), request)
			require.NoError(t, err)
			require.Equal(t, tc.reusable, found, "Reusable")
			currency := service.Currency(context.Background())(stored)
			require.Equal(t, tc.reusable, currency.Current, "Currency")
			require.Equal(t, tc.reason, currency.Reason, "the reason is read off the same comparison")
			_, reused, err := service.RunWithReuse(context.Background(), request)
			require.NoError(t, err)
			require.Equal(t, tc.reusable, reused, "RunWithReuse")
			require.Equal(t, map[bool]int{true: 0, false: 1}[tc.reusable], runs, "a reusable report must not launch the executor; a stale one must")
		})
	}
}

// Callers of one report identity that arrive while it is running share that
// run, even when the queue has a free slot for each of them. Checking for a
// reusable report after admission cannot cover them: nothing is stored yet.
func TestConcurrentCallsForOneIdentityShareOneRun(t *testing.T) {
	root := components.Component{ID: "root", CatalogID: "controls.root", LibraryID: "rcl:root", Slug: "root", AssetKind: components.AssetKindComponent}
	reader := assets{root: root, versions: map[string]components.ComponentVersion{"root@1.0.0": {ComponentID: root.ID, Version: "1.0.0", Content: "export const Root = () => null", ContentSHA256: "root"}}}
	var runs atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	executor := gatedExecutor{runs: &runs, started: started, startOnce: &sync.Once{}, release: release}
	runner := Runner{Assets: reader, Stories: stories{"root@1.0.0": componentStory("default")}, Executor: executor, Revision: func(context.Context, string, string) (string, error) { return "revision-1", nil }}
	service := NewService(runner, &readbackRepository{reports: map[string]Report{}}).WithQueue(NewCaptureQueue(3))

	type outcome struct {
		report Report
		reused bool
		err    error
	}
	results := make(chan outcome, 3)
	call := func() {
		report, reused, err := service.RunWithReuse(context.Background(), Request{ComponentID: "root", Version: "1.0.0"})
		results <- outcome{report, reused, err}
	}
	go call()
	<-started // the first run is executing and holds one of three slots
	go call()
	go call()
	time.Sleep(50 * time.Millisecond) // let both reach the flight; they must not be admitted
	require.Equal(t, 1, len(service.Queue().Entries), "only the one run is in the queue")
	close(release)
	var reusedCount int
	var id string
	for i := 0; i < 3; i++ {
		got := <-results
		require.NoError(t, got.err)
		if id == "" {
			id = got.report.ID
		}
		require.Equal(t, id, got.report.ID)
		if got.reused {
			reusedCount++
		}
	}
	require.Equal(t, int32(1), runs.Load(), "three callers, one execution")
	require.Equal(t, 2, reusedCount, "the two that joined are served the first run's report")
}

// A waiter that is still wanted must not inherit its predecessor's cancellation.
func TestWaiterRunsItselfWhenTheRunningCallerWasCancelled(t *testing.T) {
	queue := NewCaptureQueue(2)
	leaderCtx, cancelLeader := context.WithCancel(context.Background())
	entered := make(chan struct{})
	leaderDone := make(chan error, 1)
	go func() {
		_, _, _, err := queue.Single(leaderCtx, "k", func(ctx context.Context) (Report, bool, error) {
			close(entered)
			<-ctx.Done()
			return Report{}, false, ctx.Err()
		})
		leaderDone <- err
	}()
	<-entered
	waiterDone := make(chan Report, 1)
	go func() {
		report, _, shared, err := queue.Single(context.Background(), "k", func(context.Context) (Report, bool, error) {
			return Report{ID: "own-run"}, false, nil
		})
		require.NoError(t, err)
		require.False(t, shared, "after the cancelled run ended the waiter became the runner")
		waiterDone <- report
	}()
	time.Sleep(20 * time.Millisecond)
	cancelLeader()
	require.ErrorIs(t, <-leaderDone, context.Canceled)
	require.Equal(t, "own-run", (<-waiterDone).ID)
}

// A waiter whose own context ends stops waiting; the run it was waiting on carries on.
func TestWaiterStopsWaitingWhenItsContextEnds(t *testing.T) {
	queue := NewCaptureQueue(2)
	entered, finish := make(chan struct{}), make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		report, _, _, err := queue.Single(context.Background(), "k", func(context.Context) (Report, bool, error) {
			close(entered)
			<-finish
			return Report{ID: "r"}, false, nil
		})
		require.NoError(t, err)
		require.Equal(t, "r", report.ID)
	}()
	<-entered
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, _, shared, err := queue.Single(ctx, "k", func(context.Context) (Report, bool, error) { t.Fatal("must not run"); return Report{}, false, nil })
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.True(t, shared)
	close(finish)
	<-done
}

// gatedExecutor holds every story until released and counts how many it ran.
type gatedExecutor struct {
	runs      *atomic.Int32
	started   chan struct{}
	startOnce *sync.Once
	release   chan struct{}
}

func (e gatedExecutor) ExecuteStory(context.Context, string, string, string) (StoryExecution, error) {
	e.runs.Add(1)
	e.startOnce.Do(func() { close(e.started) })
	<-e.release
	return StoryExecution{Passed: true, AccessibilityJSON: `{"contract":"bas-accessibility-snapshot/v1"}`, FixtureChecks: cleanFixtureChecks()}, nil
}

// The revision rule is keyed by library id, which every asset has; a catalog id
// is empty for assets outside the catalog, and asking by it once resolved every
// such asset to the first catalog-less one in the library.
func TestRevisionIsAskedByLibraryIDSoCatalogLessAssetsStayDistinct(t *testing.T) {
	first := components.Component{ID: "first", LibraryID: "rcl:First", Slug: "first", AssetKind: components.AssetKindComponent}
	second := components.Component{ID: "second", LibraryID: "rcl:Second", Slug: "second", AssetKind: components.AssetKindComponent}
	reader := assets{root: first, versions: map[string]components.ComponentVersion{"first@1.0.0": {ComponentID: "first", Version: "1.0.0", Content: "export const A = 1", ContentSHA256: "a"}}}
	secondReader := assets{root: second, versions: map[string]components.ComponentVersion{"second@1.0.0": {ComponentID: "second", Version: "1.0.0", Content: "export const B = 1", ContentSHA256: "b"}}}
	var asked []string
	revision := func(_ context.Context, libraryID, _ string) (string, error) {
		asked = append(asked, libraryID)
		return "revision-of-" + libraryID, nil
	}
	runs := 0
	for _, tc := range []struct {
		reader components.DependencyReader
		id     string
		want   string
	}{{reader, "first", "rcl:First"}, {secondReader, "second", "rcl:Second"}} {
		runner := Runner{Assets: tc.reader, Stories: stories{tc.id + "@1.0.0": componentStory("default")}, Executor: countingExecutor{runs: &runs}, Revision: revision}
		report, err := runner.Run(context.Background(), Request{ComponentID: tc.id, Version: "1.0.0"})
		require.NoError(t, err)
		require.Equal(t, "revision-of-"+tc.want, report.SourceRevision)
		identity, ok := runner.ExpectedReport(context.Background(), Request{ComponentID: tc.id, Version: "1.0.0"})
		require.True(t, ok)
		require.Equal(t, report.ID, identity, "the expected identity asks the same question the run did")
	}
	for _, id := range asked {
		require.NotEmpty(t, id, "an empty id is never a question the revision rule can answer")
	}
	require.Contains(t, asked, "rcl:First")
	require.Contains(t, asked, "rcl:Second")
}

// sourceFixture is a version whose bytes can be edited, as content-set edits a
// draft. The revision is a function of the bytes, and the executor records the
// bytes each story was rendered from, as the browser reads them at render time.
type sourceFixture struct {
	mu       sync.Mutex
	bytes    string
	measured []string
	// onRender runs inside each render, before the bytes are read.
	onRender func(*sourceFixture, int)
}

func (f *sourceFixture) edit(bytes string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.bytes = bytes
}

func (f *sourceFixture) revision(context.Context, string, string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return "rev:" + f.bytes, nil
}

func (f *sourceFixture) ExecuteStory(context.Context, string, string, string) (StoryExecution, error) {
	if f.onRender != nil {
		f.onRender(f, len(f.measured))
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.measured = append(f.measured, f.bytes)
	return StoryExecution{Passed: true, AccessibilityJSON: `{"contract":"bas-accessibility-snapshot/v1"}`, Artifacts: []Artifact{{Reference: "bytes:" + f.bytes}}, FixtureChecks: cleanFixtureChecks()}, nil
}

func (f *sourceFixture) service(t *testing.T) *Service {
	t.Helper()
	database := dbtest.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), database, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(components.Schema)))
	root := components.Component{ID: "root", CatalogID: "controls.root", LibraryID: "rcl:root", Slug: "root", AssetKind: components.AssetKindComponent}
	reader := assets{root: root, versions: map[string]components.ComponentVersion{"root@1.0.0": {ComponentID: root.ID, Version: "1.0.0", Content: "export const Root = () => null", ContentSHA256: "root"}}}
	return NewService(Runner{Assets: reader, Stories: stories{"root@1.0.0": componentStory("default")}, Executor: f, Revision: f.revision}, NewSQLiteRepository(database))
}

// reportedBytes is what a stored report's evidence says it was measured from.
func reportedBytes(report Report) []string {
	var out []string
	collect := func(reference string) {
		if strings.HasPrefix(reference, "bytes:") {
			out = append(out, reference)
		}
	}
	for _, artifact := range report.Artifacts {
		collect(artifact.Reference)
	}
	for _, result := range report.Results {
		for _, evidence := range result.Evidence {
			for _, reference := range evidence.Artifacts {
				collect(reference)
			}
		}
	}
	return out
}

// An edit followed at once by a test: the test measures the new bytes and the
// report records the revision of those bytes.
func TestTestAfterAnEditMeasuresTheNewBytesAndRecordsTheirRevision(t *testing.T) {
	source := &sourceFixture{bytes: "old css"}
	service := source.service(t)
	first, _, err := service.RunWithReuse(context.Background(), Request{ComponentID: "root", Version: "1.0.0"})
	require.NoError(t, err)
	require.Equal(t, "rev:old css", first.SourceRevision)

	source.edit("new css")
	second, reused, err := service.RunWithReuse(context.Background(), Request{ComponentID: "root", Version: "1.0.0"})
	require.NoError(t, err)
	require.False(t, reused, "an edited source is never served the report of the old bytes")
	require.Equal(t, "rev:new css", second.SourceRevision)
	require.Equal(t, []string{"old css", "new css"}, source.measured)
}

// A source edit that lands while the stories are being rendered would leave a
// report claiming one revision with readings of two. The run is repeated, and
// what is stored was measured end to end from the revision it names.
func TestRunRepeatsWhenTheSourceChangesWhileItIsMeasured(t *testing.T) {
	source := &sourceFixture{bytes: "old css"}
	source.onRender = func(f *sourceFixture, rendered int) {
		if rendered == 0 {
			f.edit("new css") // content-set lands during the first render
		}
	}
	service := source.service(t)
	report, reused, err := service.RunWithReuse(context.Background(), Request{ComponentID: "root", Version: "1.0.0"})
	require.NoError(t, err)
	require.False(t, reused)
	require.Equal(t, "rev:new css", report.SourceRevision, "the report records the revision it measured")
	require.Equal(t, []string{"new css", "new css"}, source.measured, "the discarded attempt and the kept one each rendered the edited bytes")
	measured := reportedBytes(report)
	require.NotEmpty(t, measured, "the report carries the bytes its stories were rendered from")
	for _, reference := range measured {
		require.Equal(t, "bytes:new css", reference)
	}
	stored, err := service.reports.Get(context.Background(), report.ID)
	require.NoError(t, err)
	require.Equal(t, "rev:new css", stored.SourceRevision)
}

func TestRunFailsWithoutStoringAReportWhenTheSourceKeepsChanging(t *testing.T) {
	source := &sourceFixture{bytes: "v0"}
	source.onRender = func(f *sourceFixture, rendered int) { f.edit(fmt.Sprintf("v%d", rendered+1)) }
	service := source.service(t)
	_, _, err := service.RunWithReuse(context.Background(), Request{ComponentID: "root", Version: "1.0.0"})
	var changed *SourceChangedError
	require.ErrorAs(t, err, &changed)
	require.Equal(t, "rcl:root", changed.LibraryID)
	require.Len(t, source.measured, sourceChangeRetries+1, "the run is measured once and repeated a bounded number of times")
	_, found, err := service.Reusable(context.Background(), Request{ComponentID: "root", Version: "1.0.0"})
	require.NoError(t, err)
	require.False(t, found, "a torn run leaves no report behind")
}
