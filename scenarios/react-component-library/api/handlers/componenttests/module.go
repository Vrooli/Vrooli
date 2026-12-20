// Package componenttests exposes durable catalog-test reports over Connect.
package componenttests

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/api-core/browsercapture"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	scenariovalidationconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1/scenariovalidationv1connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"react-component-library/internal/adoptions"
	"react-component-library/internal/catalogcoverage"
	"react-component-library/internal/components"
	domain "react-component-library/internal/componenttests"
	"react-component-library/internal/module"

	componenttestsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/componenttests"
	componenttestsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/componenttests/componenttests_v1connect"
	scenariovalidationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
)

// sqlExecutor is the request-aware database surface used by component tests.
// Both *sql.DB and api-core RoutedDB satisfy it, preserving fixture callers
// while production requests retain test-pool routing.
type sqlExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}

func Module(db sqlExecutor, assets components.Service, sourceRoot string, logger *log.Logger) module.Module {
	return ModuleWithExecutor(db, assets, sourceRoot, domain.NewBASCaptureExecutor(), logger)
}

// NewBASCaptureExecutor exposes the provider-owned browser boundary to the
// catalog evidence endpoint. Both component tests and catalog capture must
// use the same BAS-backed executor so they cannot drift into separate browser
// implementations.
func NewBASCaptureExecutor() domain.StoryExecutor {
	return domain.NewBASCaptureExecutor()
}

// ModuleWithGeneratedFixture wires the provider-owned generated scenario
// contract into the production Test Genie validation phase.
func ModuleWithGeneratedFixture(db sqlExecutor, assets components.Service, adoptionService adoptions.Service, sourceRoot string, logger *log.Logger) module.Module {
	return ModuleWithExecutorAndFixture(db, assets, sourceRoot, domain.NewBASCaptureExecutor(), NewGeneratedFixtureValidator(adoptionService, assets, sourceRoot, logger), logger)
}

// ModuleWithExecutor keeps the browser boundary explicit for module tests;
// production always supplies the Chrome-backed executor above.
func ModuleWithExecutor(db sqlExecutor, assets components.Service, sourceRoot string, executor domain.StoryExecutor, logger *log.Logger) module.Module {
	return ModuleWithExecutorAndFixture(db, assets, sourceRoot, executor, nil, logger)
}

// ModuleWithExecutorAndFixture keeps both the browser and generated-fixture
// boundaries explicit for module tests.
func ModuleWithExecutorAndFixture(db sqlExecutor, assets components.Service, sourceRoot string, executor domain.StoryExecutor, fixture GeneratedFixtureValidator, logger *log.Logger) module.Module {
	svc := newDomainService(db, assets, sourceRoot, executor)
	tests := &connectHandler{service: svc, assets: assets, logger: logger, evidence: catalogcoverage.NewEvidenceStore(db), sourceRoot: sourceRoot, sweeps: domain.NewSQLiteSweepRepository(db)}
	// Sweeps run for the life of the API process, not of any request.
	tests.sweeper = tests.newSweepRunner(context.Background(), executor)
	path, handler := componenttestsconnect.NewComponentTestsServiceHandler(tests)
	var probe func(context.Context) error
	if prober, ok := executor.(domain.ExecutorProber); ok {
		probe = prober.Probe
	}
	var inspect func(context.Context) (domain.BASProviderInspection, error)
	if inspector, ok := executor.(domain.ExecutorInspector); ok {
		inspect = inspector.InspectProvider
	}
	sharedPath, shared := scenariovalidationconnect.NewScenarioValidationServiceHandler(&sharedHandler{service: svc, assets: assets, sourceRoot: sourceRoot, logger: logger, evidence: catalogcoverage.NewEvidenceStore(db), fixture: fixture, probe: probe, inspect: inspect})
	return module.Module{Name: "component-tests", Mount: func(r *mux.Router) {
		mountReportArtifacts(r, db, browsercapture.Owner(30*time.Second))
		connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: handler})
		connectx.RegisterServices(r, connectx.ServiceMount{Path: sharedPath, Handler: shared})
	}, Endpoints: Endpoints}
}

// newDomainService is the one construction of the component-test service: the
// module's RPCs and the publish-time version prover run the same runner,
// revision rule and report repository.
func newDomainService(db sqlExecutor, assets components.Service, sourceRoot string, executor domain.StoryExecutor) *domain.Service {
	return domain.NewService(domain.Runner{Assets: assets, Stories: assets, Executor: executor, Pages: func(ctx context.Context, id string) (components.PageStorySubject, error) {
		return components.LoadPageStory(ctx, filepath.Dir(sourceRoot), id)
	}, Revision: func(_ context.Context, libraryID, version string) (string, error) {
		if _, err := os.Stat(filepath.Join(filepath.Dir(sourceRoot), "catalog")); err != nil {
			// Module tests and isolated providers may intentionally omit the
			// catalog projection. In that case the runner retains its legacy
			// deterministic identity; production always supplies the catalog.
			return "", nil
		}
		// The runner hands over the asset's library id, which is what the
		// version-revision helper walks manifests by. Revision helpers accept
		// the scenario root; sourceRoot is the scenario's library directory.
		return catalogcoverage.CurrentRevisionForVersion(filepath.Dir(sourceRoot), libraryID, version)
	}}, domain.NewSQLiteRepository(db))
}

type connectHandler struct {
	service    *domain.Service
	assets     components.Service
	logger     *log.Logger
	evidence   *catalogcoverage.EvidenceStore
	sourceRoot string
	sweeps     domain.SweepRepository
	sweeper    *sweepRunner
}

func (h *connectHandler) RunComponentTest(ctx context.Context, req *connect.Request[componenttestsv1.RunComponentTestRequest]) (*connect.Response[componenttestsv1.RunComponentTestResponse], error) {
	componentID, err := h.resolveComponentID(ctx, req.Msg.GetComponentId())
	if err != nil {
		return nil, h.error(err)
	}
	report, reused, err := h.service.RunWithReuse(ctx, domain.Request{ComponentID: componentID, Version: req.Msg.GetVersion(), IncludeClosure: req.Msg.GetIncludeClosure()})
	if err != nil {
		return nil, h.error(err)
	}
	if err := h.recordContractEvidence(ctx, report); err != nil {
		return nil, h.error(err)
	}
	return connect.NewResponse(&componenttestsv1.RunComponentTestResponse{Report: toProto(report, h.service.Currency(ctx)), Reused: reused, SourceRevision: report.SourceRevision}), nil
}

func (h *connectHandler) GetComponentTestQueue(ctx context.Context, req *connect.Request[componenttestsv1.GetComponentTestQueueRequest]) (*connect.Response[componenttestsv1.GetComponentTestQueueResponse], error) {
	// Entries are labelled "<component>@<version>". With a version, the caller's
	// own run is that exact label; without one (a publish proves two versions)
	// every entry for the component is the caller's.
	isYours := func(string) bool { return false }
	if requested := strings.TrimSpace(req.Msg.GetComponentId()); requested != "" {
		componentID, err := h.resolveComponentID(ctx, requested)
		if err != nil {
			return nil, h.error(err)
		}
		if version := strings.TrimSpace(req.Msg.GetVersion()); version != "" {
			own := domain.RunLabel(domain.Request{ComponentID: componentID, Version: version})
			isYours = func(label string) bool { return label == own }
		} else {
			isYours = func(label string) bool { return strings.HasPrefix(label, componentID+"@") }
		}
	}
	snapshot := h.service.Queue()
	out := &componenttestsv1.GetComponentTestQueueResponse{Limit: int32(snapshot.Limit)}
	for _, entry := range snapshot.Entries {
		item := &componenttestsv1.ComponentTestQueueEntry{Label: entry.Label, Running: entry.Running, Position: int32(entry.Position), EnqueuedAt: timestamppb.New(entry.EnqueuedAt), Yours: isYours(entry.Label)}
		if !entry.StartedAt.IsZero() {
			item.StartedAt = timestamppb.New(entry.StartedAt)
		}
		out.Entries = append(out.Entries, item)
	}
	return connect.NewResponse(out), nil
}

func (h *connectHandler) resolveComponentID(ctx context.Context, requested string) (string, error) {
	requested = strings.TrimSpace(requested)
	if strings.HasPrefix(requested, components.PageStoryPrefix) {
		if _, err := components.LoadPageStory(ctx, filepath.Dir(h.sourceRoot), requested); err != nil {
			return "", err
		}
		return requested, nil
	}
	if requested == "" || h.assets == nil {
		return requested, nil
	}
	if component, err := h.assets.Get(ctx, requested); err == nil && component.LibraryID != "" {
		return component.LibraryID, nil
	}
	if component, err := h.assets.GetByLibraryID(ctx, requested); err == nil && component.LibraryID != "" {
		return component.LibraryID, nil
	}
	items, listErr := h.assets.List(ctx, components.SearchQuery{Limit: 2000})
	if listErr == nil {
		for _, component := range items {
			if component.ID == requested || component.LibraryID == requested || component.CatalogID == requested {
				return component.LibraryID, nil
			}
		}
	}
	// The registry index can lag the authored catalog after a build. The
	// filesystem manifest remains the source of truth for resolving the public
	// catalog id, so a stale index must not make the public test command fail.
	var manifestErr error
	if strings.TrimSpace(h.sourceRoot) != "" {
		implementations, loadErr := catalogcoverage.LoadImplementations(h.sourceRoot)
		manifestErr = loadErr
		if loadErr == nil {
			for _, implementation := range implementations {
				if implementation.CatalogID == requested {
					return implementation.LibraryID, nil
				}
			}
		}
	}
	if listErr != nil {
		return "", listErr
	}
	if manifestErr != nil {
		return "", fmt.Errorf("component %q not found (manifest fallback at %q failed: %w)", requested, h.sourceRoot, manifestErr)
	}
	return "", fmt.Errorf("component %q not found in registry or manifests at %q", requested, h.sourceRoot)
}

func (h *connectHandler) RerunComponentTest(ctx context.Context, req *connect.Request[componenttestsv1.RerunComponentTestRequest]) (*connect.Response[componenttestsv1.RerunComponentTestResponse], error) {
	report, err := h.service.Rerun(ctx, req.Msg.GetReportId())
	if err != nil {
		return nil, h.error(err)
	}
	if err := h.recordContractEvidence(ctx, report); err != nil {
		return nil, h.error(err)
	}
	return connect.NewResponse(&componenttestsv1.RerunComponentTestResponse{Report: toProto(report, h.service.Currency(ctx))}), nil
}

// recordContractEvidence is the narrow bridge between the durable browser
// contract runner and catalog maturity. A declared story result can support
// unit/interaction evidence; it cannot silently imply visual, accessibility,
// responsive, or production evidence, which have their own capture paths.
func (h *connectHandler) recordContractEvidence(ctx context.Context, report domain.Report) error {
	return recordContractEvidence(ctx, h.evidence, h.sourceRoot, report)
}

func recordContractEvidence(ctx context.Context, evidenceStore *catalogcoverage.EvidenceStore, sourceRoot string, report domain.Report) error {
	// Page receipts live in the same report repository. They do not certify a
	// release in the library catalog, whose evidence has a different subject.
	if strings.HasPrefix(report.RootLibraryID, components.PageStoryPrefix) {
		return nil
	}
	if evidenceStore == nil || strings.TrimSpace(sourceRoot) == "" {
		return nil
	}
	implementations, err := catalogcoverage.LoadImplementations(sourceRoot)
	if err != nil {
		return fmt.Errorf("load implementations for component-test evidence: %w", err)
	}
	byLibraryID := make(map[string]string, len(implementations))
	for _, implementation := range implementations {
		if implementation.CatalogID == "" {
			continue
		}
		byLibraryID["react-component-library:"+implementation.Name] = implementation.CatalogID
	}
	assets, err := catalogcoverage.LoadCatalog(filepath.Join(filepath.Dir(sourceRoot), "catalog"))
	if err != nil {
		return fmt.Errorf("load catalog for component-test evidence: %w", err)
	}
	targetByID := make(map[string]string, len(assets))
	for _, asset := range assets {
		target := "react-vite"
		if len(asset.Targets) > 0 && strings.TrimSpace(asset.Targets[0]) != "" {
			target = asset.Targets[0]
		}
		targetByID[asset.ID] = target
	}
	type aggregate struct {
		passed  bool
		blocked bool
		seen    bool
		version string
	}
	aggregates := map[string]*aggregate{}
	for _, result := range report.Results {
		if result.Stage != domain.StageDeclared {
			continue
		}
		catalogID := byLibraryID[result.AssetLibraryID]
		if catalogID == "" || targetByID[catalogID] == "" {
			continue
		}
		item := aggregates[catalogID]
		if item == nil {
			item = &aggregate{passed: true, version: result.Version}
			aggregates[catalogID] = item
		}
		item.seen = true
		if result.Verdict != domain.VerdictPassed {
			item.passed = false
		}
		if result.Verdict == domain.VerdictBlocked {
			item.blocked = true
		}
	}
	evidence := make([]catalogcoverage.GateEvidence, 0, len(aggregates)*2)
	for catalogID, item := range aggregates {
		if !item.seen {
			continue
		}
		result := "fail"
		if item.blocked {
			result = "skipped"
		} else if item.passed {
			result = "pass"
		}
		revision, err := catalogcoverage.CurrentRevision(sourceRoot, catalogID)
		if err != nil {
			return fmt.Errorf("compute component-test evidence revision for %s: %w", catalogID, err)
		}
		for _, gate := range []string{"unit", "interaction"} {
			evidence = append(evidence, catalogcoverage.GateEvidence{AssetID: catalogID, Target: targetByID[catalogID], Version: item.version, Gate: gate, Result: result, SourceRevision: revision})
		}
	}
	return evidenceStore.Save(ctx, evidence)
}

func (h *connectHandler) GetComponentTestReport(ctx context.Context, req *connect.Request[componenttestsv1.GetComponentTestReportRequest]) (*connect.Response[componenttestsv1.GetComponentTestReportResponse], error) {
	report, err := h.service.Get(ctx, req.Msg.GetId())
	if err != nil {
		return nil, h.error(err)
	}
	return connect.NewResponse(&componenttestsv1.GetComponentTestReportResponse{Report: toProto(report, h.service.Currency(ctx))}), nil
}

func (h *connectHandler) ListComponentTestReports(ctx context.Context, req *connect.Request[componenttestsv1.ListComponentTestReportsRequest]) (*connect.Response[componenttestsv1.ListComponentTestReportsResponse], error) {
	reports, err := h.service.List(ctx, req.Msg.GetComponentId(), req.Msg.GetVersion(), int(req.Msg.GetLimit()))
	if err != nil {
		return nil, h.error(err)
	}
	out := make([]*componenttestsv1.ComponentTestReport, 0, len(reports))
	current := h.service.Currency(ctx)
	for _, report := range reports {
		out = append(out, toProto(report, current))
	}
	return connect.NewResponse(&componenttestsv1.ListComponentTestReportsResponse{Reports: out}), nil
}

func (h *connectHandler) SweepComponentTests(ctx context.Context, req *connect.Request[componenttestsv1.SweepComponentTestsRequest]) (*connect.Response[componenttestsv1.SweepComponentTestsResponse], error) {
	if err := h.sweepWired(); err != nil {
		return nil, err
	}
	snapshot, joined, err := h.sweeper.Start(ctx, strings.TrimSpace(req.Msg.GetComponentId()), req.Msg.GetResume(), req.Msg.GetIncludeClosure())
	if err != nil {
		return nil, h.error(err)
	}
	return connect.NewResponse(&componenttestsv1.SweepComponentTestsResponse{Sweep: snapshot.toProto(), Joined: joined}), nil
}

func (h *connectHandler) GetComponentTestSweep(ctx context.Context, req *connect.Request[componenttestsv1.GetComponentTestSweepRequest]) (*connect.Response[componenttestsv1.GetComponentTestSweepResponse], error) {
	if err := h.sweepWired(); err != nil {
		return nil, err
	}
	snapshot, err := h.sweeper.Status(ctx, strings.TrimSpace(req.Msg.GetSweepId()))
	if err != nil {
		return nil, h.error(err)
	}
	return connect.NewResponse(&componenttestsv1.GetComponentTestSweepResponse{Sweep: snapshot.toProto()}), nil
}

func (h *connectHandler) CancelComponentTestSweep(ctx context.Context, req *connect.Request[componenttestsv1.CancelComponentTestSweepRequest]) (*connect.Response[componenttestsv1.CancelComponentTestSweepResponse], error) {
	if err := h.sweepWired(); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(req.Msg.GetSweepId())
	if id == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("sweep_id is required to cancel a sweep"))
	}
	snapshot, err := h.sweeper.Cancel(ctx, id)
	if err != nil {
		return nil, h.error(err)
	}
	return connect.NewResponse(&componenttestsv1.CancelComponentTestSweepResponse{Sweep: snapshot.toProto()}), nil
}

func (h *connectHandler) sweepWired() error {
	if h.assets == nil || h.sweeper == nil {
		return connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("component test sweep is not wired to the component registry"))
	}
	return nil
}

// newSweepRunner is the one construction of the server-owned sweep: the
// production boundaries around the component registry, the test service and
// the evidence store. ctx is the server's lifetime.
func (h *connectHandler) newSweepRunner(ctx context.Context, executor domain.StoryExecutor) *sweepRunner {
	deps := sweepDeps{
		repo: h.sweeps,
		plan: h.sweepPlan,
		run: func(ctx context.Context, target sweepTarget, includeClosure bool) (domain.Report, error) {
			report, err := h.service.Run(ctx, domain.Request{ComponentID: target.ComponentID, Version: target.Version, IncludeClosure: includeClosure})
			if err != nil {
				return report, err
			}
			if evidenceErr := h.recordContractEvidence(ctx, report); evidenceErr != nil {
				return report, fmt.Errorf("record evidence: %w", evidenceErr)
			}
			return report, nil
		},
		priorVerdict: func(ctx context.Context, target sweepTarget) (string, bool) {
			existing, err := h.service.List(ctx, target.ComponentID, target.Version, 1)
			if err != nil || len(existing) == 0 || existing[0].Verdict == domain.VerdictBlocked {
				return "", false
			}
			versions, err := h.assets.ListVersions(ctx, target.ComponentID, 100000)
			if err != nil {
				return "", false
			}
			for _, version := range versions {
				if version.Version == target.Version && h.storyEvidenceFresh(ctx, version) {
					return string(existing[0].Verdict), true
				}
			}
			return "", false
		},
		probe: func(context.Context) error { return nil },
	}
	if prober, ok := executor.(domain.ExecutorProber); ok {
		deps.probe = prober.Probe
	}
	return newSweepRunner(ctx, deps)
}

// sweepPlan lists the versions a sweep covers: every sweepable version of
// every asset the filter names (all assets when it is empty), in a stable order.
func (h *connectHandler) sweepPlan(ctx context.Context, filter string) ([]sweepTarget, error) {
	assets, err := h.assets.List(ctx, components.SearchQuery{Limit: 100000})
	if err != nil {
		return nil, err
	}
	sort.Slice(assets, func(i, j int) bool { return assets[i].LibraryID < assets[j].LibraryID })
	var targets []sweepTarget
	for _, asset := range assets {
		if filter != "" && asset.ID != filter && asset.LibraryID != filter && asset.CatalogID != filter {
			continue
		}
		versions, err := h.assets.ListVersions(ctx, asset.ID, 100000)
		if err != nil {
			return nil, fmt.Errorf("%s: list versions: %w", asset.LibraryID, err)
		}
		sort.Slice(versions, func(i, j int) bool { return versions[i].Version < versions[j].Version })
		for _, version := range versions {
			// Evidence is governed for authored story contracts in the live
			// library corpus. Drafts and historical database rows without a
			// source-tree story contract are authoring/index records, not
			// runnable evidence targets; attempting them makes a corpus sweep
			// wait on a preview that cannot exist and distorts freshness counts.
			if h.sweepableVersion(version) {
				targets = append(targets, sweepTarget{ComponentID: asset.ID, LibraryID: asset.LibraryID, Version: version.Version})
			}
		}
	}
	return targets, nil
}

func (h *connectHandler) storyEvidenceFresh(ctx context.Context, version components.ComponentVersion) bool {
	storyPath, ok := h.storyContractPath(version)
	if !ok {
		return false
	}
	contract, err := os.Stat(storyPath)
	if err != nil {
		return false
	}
	reports, err := h.service.List(ctx, version.ComponentID, version.Version, 1)
	return err == nil && len(reports) > 0 && reports[0].CreatedAt.After(contract.ModTime())
}

func (h *connectHandler) sweepableVersion(version components.ComponentVersion) bool {
	if version.Status == components.VersionStatusDraft {
		return false
	}
	_, ok := h.storyContractPath(version)
	return ok
}

func (h *connectHandler) storyContractPath(version components.ComponentVersion) (string, bool) {
	if h.sourceRoot == "" || strings.TrimSpace(version.SourcePath) == "" {
		return "", false
	}
	path := filepath.Join(h.sourceRoot, filepath.Dir(version.SourcePath), "story.json")
	if _, err := os.Stat(path); err != nil {
		return "", false
	}
	return path, true
}

func (h *connectHandler) error(err error) error {
	var validation domain.ValidationError
	var sourceChanged *domain.SourceChangedError
	switch {
	case errors.As(err, &validation):
		return connect.NewError(connect.CodeInvalidArgument, err)
	case errors.As(err, &sourceChanged):
		// The caller's own edits kept moving the source; running again is the remedy.
		return connect.NewError(connect.CodeAborted, err)
	case errors.Is(err, sql.ErrNoRows):
		return connect.NewError(connect.CodeNotFound, err)
	default:
		if h.logger != nil {
			h.logger.Printf("component test: %v", err)
		}
		return connect.NewError(connect.CodeInternal, err)
	}
}

// toProto renders a report for the wire. `current` reports whether running the
// test now would reuse it (see Service.Currency); it is computed on read.
func toProto(report domain.Report, currency func(domain.Report) domain.Currency) *componenttestsv1.ComponentTestReport {
	verdict := currency(report)
	out := &componenttestsv1.ComponentTestReport{Current: proto.Bool(verdict.Current), StaleReason: staleReasonToProto(verdict.Reason), Id: report.ID, RootLibraryId: report.RootLibraryID, RootVersion: report.RootVersion, IncludeClosure: report.IncludeClosure, CreatedAt: timestamppb.New(report.CreatedAt), Verdict: string(report.Verdict), SourceRevision: report.SourceRevision, Results: make([]*componenttestsv1.ComponentTestResult, 0, len(report.Results)), Artifacts: make([]*componenttestsv1.ComponentTestArtifact, 0, len(report.Artifacts))}
	for _, result := range report.Results {
		protoResult := &componenttestsv1.ComponentTestResult{Stage: string(result.Stage), AssetLibraryId: result.AssetLibraryID, Version: result.Version, Subject: result.Subject, Verdict: string(result.Verdict), Message: result.Message, Remediation: result.Remediation}
		for _, evidence := range result.Evidence {
			encoded, err := json.Marshal(evidence)
			if err != nil {
				continue
			}
			protoResult.Evidence = append(protoResult.Evidence, &componenttestsv1.ComponentTestEvidence{Kind: evidence.Kind, Json: string(encoded)})
		}
		out.Results = append(out.Results, protoResult)
	}
	for _, artifact := range report.Artifacts {
		out.Artifacts = append(out.Artifacts, &componenttestsv1.ComponentTestArtifact{Kind: artifact.Kind, Label: artifact.Label, StoryId: artifact.StoryID, AssetLibraryId: artifact.AssetLibraryID, Version: artifact.Version, Reference: artifact.Reference})
	}
	return out
}

func staleReasonToProto(reason domain.StaleReason) componenttestsv1.ReportStaleReason {
	switch reason {
	case domain.StaleSourceChanged:
		return componenttestsv1.ReportStaleReason_REPORT_STALE_REASON_SOURCE_CHANGED
	case domain.StaleMeasurementChanged:
		return componenttestsv1.ReportStaleReason_REPORT_STALE_REASON_MEASUREMENT_CHANGED
	case domain.StalePolicyChanged:
		return componenttestsv1.ReportStaleReason_REPORT_STALE_REASON_POLICY_CHANGED
	case domain.StaleExecutorUnavailable:
		return componenttestsv1.ReportStaleReason_REPORT_STALE_REASON_EXECUTOR_UNAVAILABLE
	case domain.StaleNotComparable:
		return componenttestsv1.ReportStaleReason_REPORT_STALE_REASON_NOT_COMPARABLE
	}
	return componenttestsv1.ReportStaleReason_REPORT_STALE_REASON_UNSPECIFIED
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "validation_validate_target", Path: scenariovalidationconnect.ScenarioValidationServiceValidateTargetProcedure, Method: "POST", Summary: "Validate a first-class repository target", Category: "validation"},
	{ID: "component_tests_run", Path: componenttestsconnect.ComponentTestsServiceRunComponentTestProcedure, Method: "POST", Summary: "Run a version-pinned component or hook contract", Category: "component-tests"},
	{ID: "component_tests_rerun", Path: componenttestsconnect.ComponentTestsServiceRerunComponentTestProcedure, Method: "POST", Summary: "Rerun a durable component test report", Category: "component-tests"},
	{ID: "component_tests_get", Path: componenttestsconnect.ComponentTestsServiceGetComponentTestReportProcedure, Method: "POST", Summary: "Get a durable component test report", Category: "component-tests"},
	{ID: "component_tests_list", Path: componenttestsconnect.ComponentTestsServiceListComponentTestReportsProcedure, Method: "POST", Summary: "List durable component test reports", Category: "component-tests"},
	{ID: "component_tests_queue", Path: componenttestsconnect.ComponentTestsServiceGetComponentTestQueueProcedure, Method: "POST", Summary: "Read the queue in front of the browser: what runs and what waits", Category: "component-tests"},
	{ID: "component_tests_sweep", Path: componenttestsconnect.ComponentTestsServiceSweepComponentTestsProcedure, Method: "POST", Summary: "Start (or join) the server-owned, resumable full-corpus component-test sweep", Category: "component-tests"},
	{ID: "component_tests_sweep_status", Path: componenttestsconnect.ComponentTestsServiceGetComponentTestSweepProcedure, Method: "POST", Summary: "Read a sweep's progress: counts, the version in flight, failures", Category: "component-tests"},
	{ID: "component_tests_sweep_cancel", Path: componenttestsconnect.ComponentTestsServiceCancelComponentTestSweepProcedure, Method: "POST", Summary: "Stop a running sweep after the version in flight; it stays resumable", Category: "component-tests"},
	{ID: "component_tests_validate_scenario", Path: scenariovalidationconnect.ScenarioValidationServiceValidateScenarioProcedure, Method: "POST", Summary: "Run the catalog component-test suite for Test Genie", Category: "component-tests"},
	{ID: "component_tests_preview_fix", Path: scenariovalidationconnect.ScenarioValidationServicePreviewFixProcedure, Method: "POST", Summary: "Preview component-test fixes", Category: "component-tests"},
	{ID: "component_tests_apply_fix", Path: scenariovalidationconnect.ScenarioValidationServiceApplyFixProcedure, Method: "POST", Summary: "Apply component-test fixes", Category: "component-tests"},
}

var ScenarioValidationProtoFile = scenariovalidationv1.File_scenario_validation_v1_validation_proto
