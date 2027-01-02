package componenttests

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"react-component-library/internal/components"
	"strings"
)

type Service struct {
	runner  Runner
	reports Repository
	// queue admits runs to the browser; nil uses the process's shared queue.
	queue *CaptureQueue
}

// ExecutorFreshness is an optional stable identity for the execution policy
// that produced browser evidence. Changing it separates reports made under
// different executor behavior while preserving the source and closure key.
type ExecutorFreshness interface {
	ReportFreshnessKey() string
}

func NewService(runner Runner, reports Repository) *Service {
	return &Service{runner: runner, reports: reports}
}

// WithQueue returns the service admitting its runs through queue instead of the
// process's shared one (tests, and anything that must not share the browser).
func (s *Service) WithQueue(queue *CaptureQueue) *Service {
	s.queue = queue
	return s
}

func (s *Service) admission() *CaptureQueue {
	if s.queue != nil {
		return s.queue
	}
	return SharedCaptureQueue()
}

// Queue reads the admission queue in front of the browser.
func (s *Service) Queue() QueueSnapshot { return s.admission().Snapshot() }

// RunLabel names a run in the queue: the component as the caller identified it
// and the version.
func RunLabel(request Request) string { return request.ComponentID + "@" + request.Version }

func (s *Service) Run(ctx context.Context, request Request) (Report, error) {
	report, _, err := s.RunWithReuse(ctx, request)
	return report, err
}

func (s *Service) RunWithReuse(ctx context.Context, request Request) (Report, bool, error) {
	expected := s.expectedReport(ctx, request)
	if report, ok := s.reusableFor(ctx, expected); ok {
		if err := s.verifyDurableReport(ctx, report); err != nil {
			return Report{}, false, err
		}
		return report, true, nil
	}
	run := func(ctx context.Context) (Report, bool, error) { return s.admitAndRun(ctx, request) }
	if !expected.ok {
		// No revision authority (or a live page): there is no identity to share.
		return run(ctx)
	}
	report, reused, _, err := s.admission().Single(ctx, expected.id, run)
	return report, reused, err
}

// admitAndRun takes the run's slot, holds it to the end so its captures never
// wait behind another run's, and executes unless the same inputs were tested
// while it waited.
func (s *Service) admitAndRun(ctx context.Context, request Request) (Report, bool, error) {
	ctx, release, err := s.admission().Hold(ctx, RunLabel(request))
	if err != nil {
		return Report{}, false, err
	}
	defer release()
	// The wait may have outlasted a source change, so ask again what is current.
	if report, ok := s.reusableReport(ctx, request); ok {
		if err := s.verifyDurableReport(ctx, report); err != nil {
			return Report{}, false, err
		}
		return report, true, nil
	}
	report, err := s.execute(ctx, request)
	return report, false, err
}

// execute runs the story executor and stores the report under the identity the
// current inputs produce, then confirms the repository returns it.
func (s *Service) execute(ctx context.Context, request Request) (Report, error) {
	report, err := s.measure(ctx, request)
	if err != nil {
		return Report{}, err
	}
	if key := executorFreshnessKey(s.runner.Executor); key != "" {
		report.ID = withExecutorFreshness(report.ID, key)
		report.ExecutorKey = key
	}
	// The durable report is the authority for these links. A consumer never
	// receives a private owner URL or an unscoped archive proxy.
	for i, artifact := range report.Artifacts {
		if suffix, ok := strings.CutPrefix(artifact.Reference, ReportArtifactPrefix); ok {
			report.Artifacts[i].Reference = ReportArtifactPrefix + report.ID + "/" + suffix
		}
	}
	if err := s.reports.Save(ctx, report); err != nil {
		return Report{}, err
	}
	if err := s.verifyDurableReport(ctx, report); err != nil {
		return Report{}, err
	}
	return report, nil
}

// sourceChangeRetries is how many more times a run is measured when the source
// changes under it. The caller asked for the source as it is now, so a run that
// measured a mixture is repeated rather than reported; a source that keeps
// changing through every attempt is an error the caller can see.
const sourceChangeRetries = 2

func (s *Service) measure(ctx context.Context, request Request) (Report, error) {
	for attempt := 0; ; attempt++ {
		report, err := s.runner.Run(ctx, request)
		var changed *SourceChangedError
		if !errors.As(err, &changed) || attempt == sourceChangeRetries {
			return report, err
		}
	}
}

// verifyDurableReport prevents a successful run response from claiming a
// report that the configured repository cannot return under its exact ID.
func (s *Service) verifyDurableReport(ctx context.Context, expected Report) error {
	actual, err := s.reports.Get(ctx, expected.ID)
	if err != nil {
		// Deliberately do not unwrap the repository error: sql.ErrNoRows here
		// means persistence failed its postcondition and must map to Internal,
		// not to the public Get endpoint's ordinary NotFound response.
		return fmt.Errorf("component test report %q could not be read back after save or reuse: %v", expected.ID, err)
	}
	if actual.ID != expected.ID || actual.RootLibraryID != expected.RootLibraryID || actual.RootVersion != expected.RootVersion || actual.IncludeClosure != expected.IncludeClosure || actual.SourceRevision != expected.SourceRevision || actual.Verdict != expected.Verdict {
		return fmt.Errorf("component test report %q readback identity mismatch", expected.ID)
	}
	return nil
}

func reportHasUnavailableExecutor(report Report) bool {
	for _, result := range report.Results {
		if result.Verdict == VerdictBlocked && strings.HasPrefix(result.Message, "story executor is unavailable") {
			return true
		}
	}
	return false
}

// Reusable returns the report for the current folded revision without ever
// dispatching a browser run. A missing, stale or retryable report is reported
// as found=false: exactly the reports RunWithReuse would not serve.
func (s *Service) Reusable(ctx context.Context, request Request) (Report, bool, error) {
	report, ok := s.reusableReport(ctx, request)
	return report, ok, nil
}

// reusableReport is the stored report a run for request would serve instead of
// executing, if there is one.
func (s *Service) reusableReport(ctx context.Context, request Request) (Report, bool) {
	return s.reusableFor(ctx, s.expectedReport(ctx, request))
}

func (s *Service) reusableFor(ctx context.Context, expected expectation) (Report, bool) {
	if !expected.ok {
		return Report{}, false
	}
	report, err := s.reports.Get(ctx, expected.id)
	if err != nil || !judge(report, expected).Current {
		return Report{}, false
	}
	return report, true
}

// expectation is what a run of a request would produce now: the report
// identity, the source revision folded into it, and the executor's freshness
// key. ok is false when there is no authority to compare against.
type expectation struct {
	id       string
	revision string
	key      string
	ok       bool
}

// StaleReason names the first input that no longer matches a stored report.
type StaleReason string

const (
	// StaleNone is the reason of a current report.
	StaleNone StaleReason = ""
	// StaleSourceChanged: the version's source revision moved on.
	StaleSourceChanged StaleReason = "source-changed"
	// StaleMeasurementChanged: the harness, rendering or row mapping moved on
	// (or the report predates the recorded executor key, so only "how it is
	// measured" can be said).
	StaleMeasurementChanged StaleReason = "measurement-changed"
	// StalePolicyChanged: the capture policy version moved on.
	StalePolicyChanged StaleReason = "policy-changed"
	// StaleExecutorUnavailable: the run was blocked by an unavailable executor.
	StaleExecutorUnavailable StaleReason = "executor-unavailable"
	// StaleNotComparable: nothing to compare against (a page story, or a
	// runner without a revision source).
	StaleNotComparable StaleReason = "not-comparable"
)

// Currency is whether running the test now would reuse a stored report and,
// when not, why.
type Currency struct {
	Current bool
	Reason  StaleReason
}

// judge is the one reuse rule. A stored report stands in for a new run when it
// carries the identity the current inputs produce (source revision, closure and
// the executor's freshness key; see freshness.go) and was not blocked only by
// an unavailable executor. That block is transient, so the report is retried;
// other blocked reports (for example incomplete BAS evidence) remain reusable
// for the unchanged inputs. RunWithReuse, Reusable and Currency all decide
// through this function; the reason is read off the same comparison, so it can
// never disagree with the verdict.
func judge(report Report, expected expectation) Currency {
	switch {
	case !expected.ok:
		return Currency{Reason: StaleNotComparable}
	case reportHasUnavailableExecutor(report):
		return Currency{Reason: StaleExecutorUnavailable}
	case report.ID == expected.id:
		return Currency{Current: true}
	case report.SourceRevision != expected.revision:
		return Currency{Reason: StaleSourceChanged}
	default:
		return Currency{Reason: movedExecutorInput(report.ExecutorKey, expected.key)}
	}
}

// Currency answers, for reports being read, whether running the test now would
// reuse each one: its identity equals the one the current source revision and
// executor policy produce. The expected identity is resolved once per
// (component, version, closure), so a list of one version's history costs one
// revision read. A report with no authority to compare against (a page story,
// or a runner without a revision source) is never current.
func (s *Service) Currency(ctx context.Context) func(Report) Currency {
	type key struct {
		component, version string
		closure            bool
	}
	cache := map[key]expectation{}
	// One reading of the executor's inputs serves the whole list.
	freshness := executorFreshnessKey(s.runner.Executor)
	return func(report Report) Currency {
		k := key{report.RootComponentID, report.RootVersion, report.IncludeClosure}
		expected, seen := cache[k]
		if !seen {
			expected = s.expectedReportAt(ctx, Request{ComponentID: k.component, Version: k.version, IncludeClosure: k.closure}, freshness)
			cache[k] = expected
		}
		return judge(report, expected)
	}
}

func (s *Service) expectedReport(ctx context.Context, request Request) expectation {
	return s.expectedReportAt(ctx, request, executorFreshnessKey(s.runner.Executor))
}

// expectedReportAt is the identity a run of request would store under, given
// the executor's freshness key (empty when the executor has none).
func (s *Service) expectedReportAt(ctx context.Context, request Request, freshness string) expectation {
	id, revision, ok := s.runner.expectedIdentity(ctx, request)
	if !ok {
		return expectation{}
	}
	if freshness != "" {
		id = withExecutorFreshness(id, freshness)
	}
	return expectation{id: id, revision: revision, key: freshness, ok: true}
}

func executorFreshnessKey(executor StoryExecutor) string {
	keyed, ok := executor.(ExecutorFreshness)
	if !ok {
		return ""
	}
	return strings.TrimSpace(keyed.ReportFreshnessKey())
}

func withExecutorFreshness(reportID, freshness string) string {
	sum := sha256.Sum256([]byte(freshness))
	return reportID + "_" + hex.EncodeToString(sum[:12])
}

// ExpectedReport returns the deterministic report identity when the runner
// has a revision authority. A missing authority deliberately disables reuse;
// it is safer to execute than to claim freshness without a folded revision.
func (r Runner) ExpectedReport(ctx context.Context, request Request) (string, bool) {
	id, _, ok := r.expectedIdentity(ctx, request)
	return id, ok
}

// expectedIdentity is ExpectedReport plus the source revision folded into it.
func (r Runner) expectedIdentity(ctx context.Context, request Request) (id, revision string, ok bool) {
	// A page uses live application inputs. A source digest alone cannot prove
	// unchanged API state, so a prior page capture is never reused as a new run.
	if strings.HasPrefix(request.ComponentID, components.PageStoryPrefix) {
		return "", "", false
	}
	if r.Revision == nil || r.Assets == nil || request.Version == "" {
		return "", "", false
	}
	closure, err := components.ResolveDependencyClosure(ctx, r.Assets, request.ComponentID, request.Version)
	if err != nil || len(closure) == 0 {
		return "", "", false
	}
	root := closure[len(closure)-1].Asset
	revision, err = r.Revision(ctx, root.LibraryID, request.Version)
	if err != nil {
		return "", "", false
	}
	return reportID(Report{RootLibraryID: root.LibraryID, RootVersion: request.Version, IncludeClosure: request.IncludeClosure, SourceRevision: revision}), revision, true
}
func (s *Service) Get(ctx context.Context, id string) (Report, error) { return s.reports.Get(ctx, id) }
func (s *Service) Rerun(ctx context.Context, id string) (Report, error) {
	previous, err := s.reports.Get(ctx, id)
	if err != nil {
		return Report{}, err
	}
	request := Request{ComponentID: previous.RootComponentID, Version: previous.RootVersion, IncludeClosure: previous.IncludeClosure}
	ctx, release, err := s.admission().Hold(ctx, RunLabel(request))
	if err != nil {
		return Report{}, err
	}
	defer release()
	return s.execute(ctx, request)
}

func (s *Service) List(ctx context.Context, componentID, version string, limit int) ([]Report, error) {
	return s.reports.List(ctx, componentID, version, limit)
}
