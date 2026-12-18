package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/storage"
	"react-component-library/internal/capabilities"
	"react-component-library/internal/catalogbuild"
	"react-component-library/internal/catalogconfig"
	"react-component-library/internal/catalogcoverage"
	"react-component-library/internal/catalogexperience"
	"react-component-library/internal/components"
	componenttests "react-component-library/internal/componenttests"
	"react-component-library/internal/gates"
	"react-component-library/internal/jobs"
	"react-component-library/internal/librarywalk"
	"react-component-library/internal/module"
	"react-component-library/internal/textutil"
	"react-component-library/internal/versionledger"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	catalogv1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/catalog"
	catalogconnect "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/catalog/catalog_v1connect"
	"google.golang.org/protobuf/proto"
)

type handler struct {
	repoRoot        string
	evidence        *catalogcoverage.EvidenceStore
	reports         reportCache
	quarantineMu    sync.RWMutex
	quarantined     map[string]bool
	quarantineKnown bool
	captureRunner   *componenttests.Runner
	testService     *componenttests.Service
	assets          components.Service
	jobRunner       *jobs.Runner
	checkMu         sync.RWMutex
	checkCache      map[string]*catalogv1.CheckAssetResponse
	checkBuild      func(string, catalogbuild.Options) (catalogbuild.Report, error)
	checkGate       func(context.Context, string, string) (*connect.Response[catalogv1.RunGateResponse], error)
	checkAsset      func(context.Context, string) (components.Component, error)
	checkTest       func(context.Context, componenttests.Request) (componenttests.Report, bool, error)
	// checkVersion is the draft-publish preflight (`components check`); tests
	// replace it, production asks the component authoring service.
	checkVersion func(context.Context, string, string) (components.CheckComponentVersionResult, error)
	evidenceMu sync.Mutex
	logger     interface{ Warn(string, ...any) }
}

type (
	skipCalibrationContextKey  struct{}
	skipJobAdmissionContextKey struct{}
	preparedSetsContextKey     struct{}
	assetCheckProfileContextKey struct{}
	assetCheckVersionContextKey struct{}
)

const (
	assetCheckProfilePublish = "publish"
	assetCheckProfileEdit    = "edit"
)

// sqlExecutor is the small request-aware database surface catalog needs.
// Both *sql.DB and *database.RoutedDB satisfy it, so fixture callers remain
// valid while production can retain per-request pool routing.
type sqlExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	BeginTx(context.Context, *sql.TxOptions) (*sql.Tx, error)
}

// Module exposes the same live coverage projection used by the component-test
// phase. No CLI-only computation or second catalog join is permitted.
func Module(repoRoot string, dbs ...sqlExecutor) module.Module {
	var evidence *catalogcoverage.EvidenceStore
	if len(dbs) > 0 && dbs[0] != nil {
		evidence = catalogcoverage.NewEvidenceStore(dbs[0])
	}
	h := &handler{repoRoot: repoRoot, evidence: evidence, reports: reportCache{diskPath: coverageCachePath()}, quarantined: map[string]bool{}, jobRunner: jobs.New(), checkCache: map[string]*catalogv1.CheckAssetResponse{}}
	return h.module()
}

// ModuleWithCapture wires the catalog evidence endpoint to the same
// version-pinned BAS-backed runner used by component tests. Keeping the
// runner injectable makes the catalog projection testable without launching
// a browser, while production receives the real BAS executor.
func ModuleWithCapture(repoRoot string, db sqlExecutor, assets components.Service, executor componenttests.StoryExecutor) module.Module {
	return ModuleWithCaptureAndLogger(repoRoot, db, assets, executor, nil)
}

// ModuleWithCaptureAndLogger adds the diagnostic sink used for canceled matrix
// runs. The standard constructor remains available to callers that do not own
// a logger.
func ModuleWithCaptureAndLogger(repoRoot string, db sqlExecutor, assets components.Service, executor componenttests.StoryExecutor, logger interface{ Warn(string, ...any) }) module.Module {
	var evidence *catalogcoverage.EvidenceStore
	if db != nil {
		evidence = catalogcoverage.NewEvidenceStore(db)
	}
	h := &handler{
		repoRoot:      repoRoot,
		evidence:      evidence,
		quarantined:   map[string]bool{},
		captureRunner: &componenttests.Runner{Assets: assets, Stories: assets, Executor: executor},
		testService: componenttests.NewService(componenttests.Runner{Assets: assets, Stories: assets, Executor: executor, Revision: func(_ context.Context, libraryID, version string) (string, error) {
			return catalogcoverage.CurrentRevisionForVersion(repoRoot, libraryID, version)
		}}, componenttests.NewSQLiteRepository(db)),
		assets:     assets,
		reports:    reportCache{diskPath: coverageCachePath()},
		jobRunner:  jobs.New(),
		checkCache: map[string]*catalogv1.CheckAssetResponse{},
		logger:     logger,
	}
	return h.module()
}

// warmReports builds the coverage report in the background at startup. The
// computation runs the whole gate corpus — minutes on a cold cache — and
// reportCache only computes synchronously when nothing is cached, so without
// this the first visitor after every restart waits out the entire corpus and
// their browser gives up first. That is what made "Coverage unavailable" the
// normal state of the page rather than an exceptional one.
func (h *handler) warmReports() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		_, _ = h.report(ctx)
	}()
}

func (h *handler) module() module.Module {
	h.warmReports()
	path, service := catalogconnect.NewCatalogServiceHandler(h)
	return module.Module{
		Name:      "catalog",
		Mount:     func(r *mux.Router) { connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: service}) },
		Endpoints: Endpoints,
	}
}

func (h *handler) warnMatrixCanceled(err error) {
	if h.logger != nil {
		h.logger.Warn("catalog matrix canceled", "error", err)
	}
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "catalog_coverage", Path: catalogconnect.CatalogServiceGetCoverageProcedure, Method: "POST", Summary: "Report achieved catalog maturity", Category: "catalog"},
	{ID: "catalog_next", Path: catalogconnect.CatalogServiceListNextWorkProcedure, Method: "POST", Summary: "Rank catalog next work", Category: "catalog"},
	{ID: "catalog_gate", Path: catalogconnect.CatalogServiceRunGateProcedure, Method: "POST", Summary: "Inspect a declarative catalog gate without recording evidence", Category: "catalog"},
	{ID: "catalog_gate_record", Path: catalogconnect.CatalogServiceRecordGateProcedure, Method: "POST", Summary: "Run a declarative catalog gate and record evidence", Category: "catalog"},
	{ID: "catalog_asset_check", Path: catalogconnect.CatalogServiceCheckAssetProcedure, Method: "POST", Summary: "Check one asset and return one verdict", Category: "catalog"},
	{ID: "catalog_graph", Path: catalogconnect.CatalogServiceGetAssetRelationshipsProcedure, Method: "POST", Summary: "Read catalog asset relationships", Category: "catalog"},
	{ID: "catalog_structure", Path: catalogconnect.CatalogServiceGetCatalogStructureProcedure, Method: "POST", Summary: "Read catalog structure", Category: "catalog"},
	{ID: "catalog_reconcile", Path: catalogconnect.CatalogServiceReconcileGraphProcedure, Method: "POST", Summary: "Reconcile catalog dependency graphs", Category: "catalog"},
	{ID: "catalog_ports", Path: catalogconnect.CatalogServiceGetAssetPortContractProcedure, Method: "POST", Summary: "Read asset host obligations", Category: "catalog"},
	{ID: "catalog_score_history", Path: catalogconnect.CatalogServiceGetScoreHistoryProcedure, Method: "POST", Summary: "Read carried-forward asset score history", Category: "catalog"},
	{ID: "catalog_health", Path: catalogconnect.CatalogServiceGetHealthOverviewProcedure, Method: "POST", Summary: "Read server-computed catalog health", Category: "catalog"},
	{ID: "catalog_readiness", Path: catalogconnect.CatalogServiceGetReadinessProcedure, Method: "POST", Summary: "Report catalog readiness and triage", Category: "catalog"},
	{ID: "catalog_capture_evidence", Path: catalogconnect.CatalogServiceCaptureEvidenceProcedure, Method: "POST", Summary: "Capture declared visual evidence", Category: "catalog"},
}

func (h *handler) CheckAsset(ctx context.Context, req *connect.Request[catalogv1.CheckAssetRequest]) (*connect.Response[catalogv1.CheckAssetResponse], error) {
	assetID := strings.TrimSpace(req.Msg.GetAssetId())
	if assetID == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("asset_id is required"))
	}
	profile := strings.TrimSpace(req.Msg.GetProfile())
	if profile == "" {
		profile = assetCheckProfilePublish
	}
	if profile != assetCheckProfilePublish && profile != assetCheckProfileEdit {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("unknown asset check profile %q", profile))
	}
	ctx = context.WithValue(ctx, assetCheckProfileContextKey{}, profile)
	// A requested version pins the gates to that version in either profile, so a
	// draft under migration is judged on its own files and not on the immutable
	// release beside it. The edit profile also pins an unspecified version to the
	// latest release; the publish profile leaves an unspecified version unpinned.
	gateVersion := strings.TrimSpace(req.Msg.GetVersion())
	if gateVersion == "" && profile == assetCheckProfileEdit && (h.assets != nil || h.checkAsset != nil) {
		if component, resolveErr := h.resolveCheckAsset(ctx, assetID); resolveErr == nil && component.LatestVersion != "" {
			gateVersion = component.LatestVersion
		}
	}
	if gateVersion != "" {
		ctx = context.WithValue(ctx, assetCheckVersionContextKey{}, gateVersion)
	}
	cacheKey := ""
	// An unpinned check can read sibling versions. The latest release's source
	// revision cannot identify those inputs or a version-pinned verdict.
	if h.assets != nil && gateVersion != "" {
		if component, resolveErr := h.resolveCheckAsset(ctx, assetID); resolveErr == nil {
			if revision, revisionErr := catalogcoverage.CurrentRevisionForVersion(h.repoRoot, component.LibraryID, gateVersion); revisionErr == nil {
				cacheKey = component.LibraryID + "@" + gateVersion + "#" + revision + "#profile=" + profile
				h.checkMu.RLock()
				cached := h.checkCache[cacheKey]
				h.checkMu.RUnlock()
				// The preflight reads files outside the version's revision (the
				// experience contract, the dependency closure), so a cached
				// PUBLISHABLE is trusted only while the preflight still accepts.
				if cached != nil && cached.GetVerdict() != "STALE_TESTS" && h.cachedCheckStillHolds(ctx, cached, component, gateVersion) {
					return connect.NewResponse(proto.Clone(cached).(*catalogv1.CheckAssetResponse)), nil
				}
			}
		}
	}
	started := time.Now()
	response := &catalogv1.CheckAssetResponse{AssetId: assetID, Profile: profile, GateVersion: gateVersion}
	addStage := func(name, status, detail string, since time.Time) {
		response.Stages = append(response.Stages, &catalogv1.AssetCheckStage{Name: name, Status: status, Seconds: time.Since(since).Seconds(), Detail: detail})
	}
	buildStart := time.Now()
	// Read checks only verify generated output. Repair belongs to the separately
	// governed asset record-check command.
	// The generator stage judges only what this asset owns (its manifest,
	// story contracts, locks and package exports): another asset's stale
	// projection is that asset's finding, and it must not block this one. An
	// asset that cannot be resolved falls back to the whole-library check.
	generatorOptions := catalogbuild.Options{Check: true}
	if h.assets != nil || h.checkAsset != nil {
		if component, resolveErr := h.resolveCheckAsset(ctx, assetID); resolveErr == nil && component.Slug != "" {
			generatorOptions.Assets = []string{component.Slug}
		}
	}
	if _, checkErr := h.buildCheckCatalog(generatorOptions); checkErr != nil {
		addStage("generator", "stale", checkErr.Error(), buildStart)
		response.Verdict = "STALE_CATALOG"
		return connect.NewResponse(response), nil
	}
	addStage("generator", "passed", "catalog build and check passed", buildStart)

	gateStart := time.Now()
	gateResp, err := h.runCheckGate(ctx, "all", assetID)
	if err != nil {
		addStage("gates", "fault", err.Error(), gateStart)
		response.Verdict = "FAULT"
		return connect.NewResponse(response), nil
	}
	findings := append([]*catalogv1.GateFinding(nil), gateResp.Msg.Findings...)
	findings = append(findings, gateResp.Msg.RunnerErrors...)
	blocking := 0
	for _, finding := range findings {
		if finding.GetBlocking() || strings.EqualFold(finding.GetSeverity(), "error") || finding.GetSeverity() == "" {
			blocking++
		}
	}
	gateStatus := "passed"
	if blocking > 0 {
		gateStatus = "blocked"
	}
	addStage("gates", gateStatus, fmt.Sprintf("%d finding(s), %d blocking", len(findings), blocking), gateStart)

	response.Findings = findings
	if (h.testService == nil || h.assets == nil) && h.checkTest == nil {
		if blocking > 0 {
			addStage("tests", "skipped", "gate findings block the asset; component tests were not run", started)
			packageStart := time.Now()
			packageResp, packageErr := h.RunGate(ctx, connect.NewRequest(&catalogv1.RunGateRequest{Gate: "dist-resolution", AssetId: assetID}))
			if packageErr != nil {
				addStage("package", "fault", packageErr.Error(), packageStart)
				response.Verdict = "FAULT"
				return connect.NewResponse(response), nil
			}
			response.Findings = append(response.Findings, packageResp.Msg.Findings...)
			addStage("package", packageStageStatus(packageResp.Msg.Findings), fmt.Sprintf("%d package finding(s)", len(packageResp.Msg.Findings)), packageStart)
			response.Verdict = "BLOCKED"
			return connect.NewResponse(response), nil
		}
		response.Verdict = "FAULT"
		addStage("tests", "fault", "component-test service is not configured", started)
		return connect.NewResponse(response), nil
	}
	component, resolveErr := h.resolveCheckAsset(ctx, assetID)
	if resolveErr != nil {
		if blocking > 0 {
			addStage("tests", "skipped", "gate findings block the asset; indexed component lookup was not needed", started)
			packageStart := time.Now()
			packageResp, packageErr := h.runCheckGate(ctx, "dist-resolution", assetID)
			if packageErr != nil {
				addStage("package", "fault", packageErr.Error(), packageStart)
				response.Verdict = "FAULT"
				return connect.NewResponse(response), nil
			}
			response.Findings = append(response.Findings, packageResp.Msg.Findings...)
			addStage("package", packageStageStatus(packageResp.Msg.Findings), fmt.Sprintf("%d package finding(s)", len(packageResp.Msg.Findings)), packageStart)
			response.Verdict = "BLOCKED"
			return connect.NewResponse(response), nil
		}
		response.Verdict = "FAULT"
		addStage("tests", "fault", resolveErr.Error(), started)
		return connect.NewResponse(response), nil
	}
	requestedVersion := textutil.FirstNonBlank(req.Msg.GetVersion(), component.LatestVersion)
	if gateVersion != "" {
		requestedVersion = gateVersion
	}
	response.ResolvedVersion = requestedVersion
	// PUBLISHABLE means draft-publish will accept the version. The publish
	// preflight is the code that decides that, so it runs here as itself, not as
	// a copy of its rules, and its refusals block the verdict. It is the last
	// stage, run by every path that can end PUBLISHABLE. A released version is
	// not something draft-publish is asked about (its stories, retirement and
	// contract rules judge a draft against its predecessor), so it has no
	// preflight and keeps the verdict its gates and tests give it.
	preflightStage := func() (ok bool) {
		start := time.Now()
		if !publishPreflightApplies(component, requestedVersion) {
			addStage("preflight", "n/a", "a released version is not published again, so draft-publish has no preflight for it", start)
			return true
		}
		preflight, err := h.runPublishPreflight(ctx, component.ID, requestedVersion)
		if err != nil {
			addStage("preflight", "fault", err.Error(), start)
			response.Verdict = "FAULT"
			return false
		}
		refused := publishPreflightFindings(component, requestedVersion, preflight)
		findings = append(findings, refused...)
		response.Findings = append(response.Findings, refused...)
		blocking += len(refused)
		status := "passed"
		if len(refused) > 0 {
			status = "blocked"
		}
		addStage("preflight", status, fmt.Sprintf("%d of %d publish check(s) refused", len(refused), len(preflight.Checks)), start)
		return true
	}
	if component.AssetKind == components.AssetKindHook {
		addStage("tests", "n/a", "hooks have no browser-backed component-test stage", started)
		packageStart := time.Now()
		packageResp, packageErr := h.runCheckGate(ctx, "dist-resolution", assetID)
		if packageErr != nil {
			addStage("package", "fault", packageErr.Error(), packageStart)
			response.Verdict = "FAULT"
			return connect.NewResponse(response), nil
		}
		response.Findings = append(response.Findings, packageResp.Msg.Findings...)
		addStage("package", packageStageStatus(packageResp.Msg.Findings), fmt.Sprintf("%d package finding(s)", len(packageResp.Msg.Findings)), packageStart)
		for _, finding := range packageResp.Msg.Findings {
			if strings.EqualFold(finding.GetSeverity(), "error") || finding.GetSeverity() == "" {
				blocking++
			}
		}
		if !preflightStage() {
			return connect.NewResponse(response), nil
		}
		if blocking > 0 {
			response.Verdict = "BLOCKED"
		} else {
			response.Verdict = "PUBLISHABLE"
		}
		return connect.NewResponse(response), nil
	}
	testStart := time.Now()
	// The scoped gates already validate the dependency closure. The browser
	// verdict belongs to the requested asset; running every transitive
	// foundation story here lets an unrelated helper contract poison the
	// asset's one-command result.
	testRequest := componenttests.Request{ComponentID: component.LibraryID, Version: requestedVersion, IncludeClosure: false}
	var report componenttests.Report
	var reused bool
	var testErr error
	// Read checks never capture or persist a report, including when legacy
	// callers still set the RunTests request field.
	{
		report, reused, testErr = h.reusableCheckTest(ctx, testRequest)
		if testErr == nil && !reused {
			// Gate evidence cannot substitute for the version-specific browser report.
			detail := fmt.Sprintf("No fresh component report exists. Once the target and BAS capture route are cleared, run `react-component-library components test %s --version %s --json`.", testRequest.ComponentID, testRequest.Version)
			addStage("tests", "stale", detail, testStart)
			packageStart := time.Now()
			packageResp, packageErr := h.runCheckGate(ctx, "dist-resolution", assetID)
			if packageErr != nil {
				addStage("package", "fault", packageErr.Error(), packageStart)
				response.Verdict = "FAULT"
				return connect.NewResponse(response), nil
			}
			response.Findings = append(response.Findings, packageResp.Msg.Findings...)
			addStage("package", packageStageStatus(packageResp.Msg.Findings), fmt.Sprintf("%d package finding(s)", len(packageResp.Msg.Findings)), packageStart)
			response.Verdict = "STALE_TESTS"
			return connect.NewResponse(response), nil
		}
	}
	if testErr != nil {
		response.Verdict = "FAULT"
		addStage("tests", "fault", testErr.Error(), testStart)
		return connect.NewResponse(response), nil
	}
	response.ReusedReportId = report.ID
	response.SourceRevision = report.SourceRevision
	if report.Verdict != componenttests.VerdictPassed {
		blocking++
	}
	// The evidence gate reads every materialized version of an asset so its
	// corpus result remains complete. An asset check, however, is explicitly
	// version-pinned (or resolves to the latest version); historical evidence
	// must not poison that requested version's verdict.
	if report.Verdict == componenttests.VerdictPassed {
		filtered := findings[:0]
		removedBlocking := 0
		for _, finding := range findings {
			if finding.GetCode() == "catalog.evidence_freshness" {
				if finding.GetBlocking() || strings.EqualFold(finding.GetSeverity(), "error") || finding.GetSeverity() == "" {
					removedBlocking++
				}
				continue
			}
			filtered = append(filtered, finding)
		}
		findings = filtered
		blocking -= removedBlocking
		response.Findings = findings
		if len(response.Stages) > 1 {
			gateStage := response.Stages[1]
			gateStage.Status = map[bool]string{true: "blocked", false: "passed"}[blocking > 0]
			gateStage.Detail = fmt.Sprintf("%d finding(s), %d blocking", len(findings), blocking)
		}
	}
	addStage("tests", componentTestStageStatus(report.Verdict), fmt.Sprintf("report %s (%s; reused=%t)", report.ID, report.Verdict, reused), testStart)
	packageStart := time.Now()
	packageResp, packageErr := h.runCheckGate(ctx, "dist-resolution", assetID)
	if packageErr != nil {
		addStage("package", "fault", packageErr.Error(), packageStart)
		response.Verdict = "FAULT"
		return connect.NewResponse(response), nil
	}
	findings = append(findings, packageResp.Msg.Findings...)
	for _, finding := range packageResp.Msg.Findings {
		if strings.EqualFold(finding.GetSeverity(), "error") || finding.GetSeverity() == "" {
			blocking++
		}
	}
	response.Findings = findings
	addStage("package", packageStageStatus(packageResp.Msg.Findings), fmt.Sprintf("%d package finding(s)", len(packageResp.Msg.Findings)), packageStart)
	if !preflightStage() {
		return connect.NewResponse(response), nil
	}
	if blocking > 0 {
		response.Verdict = "BLOCKED"
	} else {
		response.Verdict = "PUBLISHABLE"
	}
	if cacheKey != "" && response.GetVerdict() != "STALE_TESTS" {
		h.checkMu.Lock()
		h.checkCache[cacheKey] = proto.Clone(response).(*catalogv1.CheckAssetResponse)
		h.checkMu.Unlock()
	}
	return connect.NewResponse(response), nil
}

// runPublishPreflight runs the checks draft-publish runs before it accepts a
// version (`components check`). A handler that cannot run them fails closed: a
// verdict that promises publishability cannot be given without them.
func (h *handler) runPublishPreflight(ctx context.Context, componentID, version string) (components.CheckComponentVersionResult, error) {
	if h.checkVersion != nil {
		return h.checkVersion(ctx, componentID, version)
	}
	if authoring, ok := h.assets.(components.AuthoringService); ok {
		return authoring.CheckComponentVersion(ctx, componentID, version)
	}
	return components.CheckComponentVersionResult{}, errors.New("the component authoring service that runs the publish preflight is not configured")
}

// publishPreflightApplies reports whether the version is one draft-publish can be
// asked to accept: the asset's open draft.
func publishPreflightApplies(component components.Component, version string) bool {
	return version != "" && version == component.DraftVersion && strings.Contains(version, "-")
}

// cachedCheckStillHolds reports whether a cached response can be served. A cached
// PUBLISHABLE for a draft is trusted only while the preflight still accepts it:
// the preflight reads files outside the version's revision (the experience
// contract, the dependency closure). Any doubt, a failed run included, is a
// refusal.
func (h *handler) cachedCheckStillHolds(ctx context.Context, cached *catalogv1.CheckAssetResponse, component components.Component, version string) bool {
	if cached.GetVerdict() != "PUBLISHABLE" || !publishPreflightApplies(component, version) {
		return true
	}
	result, err := h.runPublishPreflight(ctx, component.ID, version)
	return err == nil && result.Passed
}

// publishPreflightFindings turns every refused preflight check into a blocking
// finding named for the stage that refused it.
func publishPreflightFindings(component components.Component, version string, result components.CheckComponentVersionResult) []*catalogv1.GateFinding {
	var findings []*catalogv1.GateFinding
	for _, check := range result.Checks {
		if check.Verdict == "passed" {
			continue
		}
		findings = append(findings, &catalogv1.GateFinding{
			Code:        "catalog.preflight." + check.Stage,
			Message:     fmt.Sprintf("%s@%s: the publish preflight (components check) refuses at %s: %s", component.LibraryID, version, check.Stage, check.Message),
			AssetId:     component.CatalogID,
			CatalogId:   component.CatalogID,
			LibraryId:   component.LibraryID,
			Severity:    "error",
			Blocking:    true,
			Remediation: check.Remediation,
			DocsRef:     "docs/concepts/STORY-CONTRACT.md#coverage",
		})
	}
	return findings
}

func (h *handler) buildCheckCatalog(options catalogbuild.Options) (catalogbuild.Report, error) {
	if h.checkBuild != nil {
		return h.checkBuild(h.repoRoot, options)
	}
	return catalogbuild.Build(h.repoRoot, options)
}

func (h *handler) runCheckGate(ctx context.Context, gate, assetID string) (*connect.Response[catalogv1.RunGateResponse], error) {
	ctx = context.WithValue(ctx, skipCalibrationContextKey{}, true)
	if h.checkGate != nil {
		return h.checkGate(ctx, gate, assetID)
	}
	request := &catalogv1.RunGateRequest{Gate: gate, AssetId: assetID}
	if gate == "all" {
		request.Gate, request.All = "", true
	}
	return h.RunGate(ctx, connect.NewRequest(request))
}

func (h *handler) resolveCheckAsset(ctx context.Context, assetID string) (components.Component, error) {
	if h.checkAsset != nil {
		return h.checkAsset(ctx, assetID)
	}
	return resolveAsset(ctx, h.assets, assetID)
}

func (h *handler) reusableCheckTest(ctx context.Context, req componenttests.Request) (componenttests.Report, bool, error) {
	if h.checkTest != nil {
		return h.checkTest(ctx, req)
	}
	return h.testService.Reusable(ctx, req)
}

func resolveAsset(ctx context.Context, assets components.Service, requested string) (components.Component, error) {
	if component, err := assets.Get(ctx, requested); err == nil {
		if component.LibraryID != "" && component.LibraryID != requested {
			return component, nil
		}
	}
	if component, err := assets.GetByLibraryID(ctx, requested); err == nil {
		if component.LibraryID != "" {
			return component, nil
		}
	}
	// Catalog ids are the public asset-check vocabulary, while the registry
	// service historically only exposed primary and library-id lookups. Resolve
	// the public id through the same indexed projection instead of making the
	// one-command workflow require callers to translate identifiers themselves.
	indexed, err := assets.List(ctx, components.SearchQuery{Limit: 1000})
	if err == nil {
		for _, component := range indexed {
			if component.CatalogID == requested && component.LibraryID != "" {
				return component, nil
			}
		}
	}
	return components.Component{}, fmt.Errorf("asset %q is not indexed", requested)
}

func packageStageStatus(findings []*catalogv1.GateFinding) string {
	for _, finding := range findings {
		if finding == nil || finding.GetBlocking() || strings.EqualFold(finding.GetSeverity(), "error") || finding.GetSeverity() == "" {
			return "blocked"
		}
	}
	return "passed"
}

func componentTestStageStatus(verdict componenttests.Verdict) string {
	if verdict == componenttests.VerdictPassed {
		return "passed"
	}
	return "blocked"
}

func findingCatalogID(finding gates.Finding) string {
	if finding.Scope == gates.FindingScopeCorpus || strings.HasPrefix(finding.AssetID, "__corpus__") {
		return ""
	}
	return textutil.FirstNonBlank(finding.CatalogID, finding.AssetID)
}

func findingScope(finding gates.Finding) catalogv1.FindingScope {
	if finding.Scope == gates.FindingScopeCorpus || strings.HasPrefix(finding.AssetID, "__corpus__") {
		return catalogv1.FindingScope_FINDING_SCOPE_CORPUS
	}
	return catalogv1.FindingScope_FINDING_SCOPE_ASSET
}

func findingSeverity(severity string) catalogv1.FindingSeverity {
	if severity == "info" {
		return catalogv1.FindingSeverity_FINDING_SEVERITY_INFO
	}
	if severity == "warning" {
		return catalogv1.FindingSeverity_FINDING_SEVERITY_WARNING
	}
	return catalogv1.FindingSeverity_FINDING_SEVERITY_BLOCKING
}

// report serves the coverage projection through the revision-keyed cache. The
// underlying computation executes every gate runner including the toolchain-
// spawning `types` gate, so it must not run once per request; see
// report_cache.go for the measurement that motivated this.
func (h *handler) report(ctx context.Context) (*catalogcoverage.Report, error) {
	return h.reports.get(ctx, h.repoRoot, h.computeReport)
}

func (h *handler) computeReport(ctx context.Context) (*catalogcoverage.Report, error) {
	assets, err := catalogcoverage.LoadCatalog(filepath.Join(h.repoRoot, "scenarios", "react-component-library", "catalog"))
	if err != nil {
		return nil, err
	}
	impls, err := catalogcoverage.LoadImplementations(filepath.Join(h.repoRoot, "scenarios", "react-component-library", "library"))
	if err != nil {
		return nil, err
	}
	definitions, err := catalogcoverage.LoadGateDefinitions(filepath.Join(h.repoRoot, "scenarios", "react-component-library", "catalog", "config.json"))
	if err != nil {
		return nil, err
	}
	if err := h.ensureQuarantines(definitions); err != nil {
		return nil, err
	}
	evidence, err := catalogcoverage.MergeExperienceEvidence(ctx, h.repoRoot, h.evidence, catalogexperience.Fetcher(h.repoRoot), h.gateEnvironment(ctx))
	if err != nil {
		return nil, err
	}
	return func() *catalogcoverage.Report {
		r := catalogcoverage.ComputeWithEvidence(assets, impls, evidence, definitions)
		declarations := make(map[string][]string, len(assets))
		for _, asset := range assets {
			declarations[asset.ID] = append([]string(nil), asset.Capabilities...)
		}
		r.CapabilityReport = capabilities.ReconcileDeclared(ctx, declarations)
		if mismatches, reconcileErr := catalogcoverage.ReconcileKinds(h.repoRoot, assets, impls); reconcileErr == nil {
			r.KindMismatches = mismatches
		}
		return &r
	}(), nil
}

func (h *handler) GetCoverage(ctx context.Context, _ *connect.Request[catalogv1.GetCoverageRequest]) (*connect.Response[catalogv1.GetCoverageResponse], error) {
	report, err := h.report(ctx)
	if err != nil {
		if errors.Is(err, ErrReportWarming) {
			return nil, connect.NewError(connect.CodeUnavailable, err)
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("compute catalog coverage: %w", err))
	}
	return connect.NewResponse(&catalogv1.GetCoverageResponse{Report: toProto(report)}), nil
}

func (h *handler) ListNextWork(ctx context.Context, req *connect.Request[catalogv1.ListNextWorkRequest]) (*connect.Response[catalogv1.ListNextWorkResponse], error) {
	report, err := h.report(ctx)
	if err != nil {
		if errors.Is(err, ErrReportWarming) {
			return nil, connect.NewError(connect.CodeUnavailable, err)
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("compute catalog next work: %w", err))
	}
	lane := strings.ToLower(strings.TrimSpace(req.Msg.GetLane()))
	promote, build := catalogcoverage.NextWorkLanes(*report, int(req.Msg.GetLimit()))
	rows := promote
	if lane == "build" {
		rows = build
	} else if lane == "all" {
		rows = append(append([]catalogcoverage.Row{}, promote...), build...)
	} else {
		lane = "promote"
	}
	out := make([]*catalogv1.CoverageRow, 0, len(rows))
	for i := range rows {
		out = append(out, rowProto(rows[i]))
	}
	return connect.NewResponse(&catalogv1.ListNextWorkResponse{Rows: out, Maturity: maturityProto(report), Lane: lane, Promote: rowsProto(promote), Build: rowsProto(build)}), nil
}

func minInt(left, right int) int {
	if left < right {
		return left
	}
	return right
}

func (h *handler) RunGate(ctx context.Context, req *connect.Request[catalogv1.RunGateRequest]) (*connect.Response[catalogv1.RunGateResponse], error) {
	return h.runGate(ctx, req, false)
}

func (h *handler) RecordGate(ctx context.Context, req *connect.Request[catalogv1.RunGateRequest]) (*connect.Response[catalogv1.RunGateResponse], error) {
	return h.runGate(ctx, req, true)
}

func (h *handler) runGate(ctx context.Context, req *connect.Request[catalogv1.RunGateRequest], persistEvidence bool) (*connect.Response[catalogv1.RunGateResponse], error) {
	if persistEvidence {
		h.checkMu.Lock()
		h.checkCache = map[string]*catalogv1.CheckAssetResponse{}
		h.checkMu.Unlock()
	}
	gate := strings.TrimSpace(req.Msg.GetGate())
	definitions, definitionErr := catalogcoverage.LoadGateDefinitions(filepath.Join(h.repoRoot, "scenarios", "react-component-library", "catalog", "config.json"))
	if definitionErr != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("load catalog gate definitions: %w", definitionErr))
	}
	if req.Msg.GetAll() {
		return h.runGateMatrix(ctx, req, persistEvidence, definitions)
	}
	definition, known := findGateDefinition(definitions, gate)
	if !known {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("unknown catalog gate %q", gate))
	}
	runner := h.gateRunner(gate)
	response, nonDiscriminating, _, err := h.calibrateGate(ctx, gate, definition)
	if err != nil {
		return nil, err
	}
	if req.Msg.GetCalibrationOnly() {
		return connect.NewResponse(response), nil
	}
	result, err := h.executeCatalogGate(ctx, gate, req.Msg.GetAssetId(), definition, runner, persistEvidence)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("run catalog gate %q: %w", gate, err))
	}
	result, err = h.finalizeGateResult(ctx, gate, result, nonDiscriminating)
	if err != nil {
		return nil, err
	}
	evidenceRowsWritten, err := h.persistGateEvidence(ctx, gate, definition, result, persistEvidence)
	if err != nil {
		return nil, err
	}
	buildGateResponse(ctx, gate, definition, result, response, nonDiscriminating, evidenceRowsWritten)
	return connect.NewResponse(filterGateResponse(response, req.Msg.GetAssetId())), nil
}

func (h *handler) calibrateGate(ctx context.Context, gate string, definition catalogcoverage.GateDefinition) (*catalogv1.RunGateResponse, bool, bool, error) {
	// Calibration runs against an isolated overlay. The immutable-version fixture
	// must not use the live routed database, or planted drift becomes invisible.
	skipCalibration, _ := ctx.Value(skipCalibrationContextKey{}).(bool)
	calibration := gates.CalibrationReport{}
	runner := gates.GateRunnerFor(gate)
	if runner != nil && !skipCalibration {
		var err error
		calibration, err = gates.Calibrate(h.repoRoot, gate, runner)
		if err != nil {
			return nil, false, skipCalibration, connect.NewError(connect.CodeInternal, fmt.Errorf("calibrate catalog gate %q: %w", gate, err))
		}
	}
	nonDiscriminating := definition.Blocking && calibration.NonDiscriminating
	if !skipCalibration {
		h.quarantineMu.Lock()
		if nonDiscriminating {
			h.quarantined[gate] = true
		} else {
			delete(h.quarantined, gate)
		}
		h.quarantineKnown = true
		h.quarantineMu.Unlock()
	}
	response := &catalogv1.RunGateResponse{Gate: gate, Calibration: calibrationResultsProto(calibration), NonDiscriminating: nonDiscriminating}
	return response, nonDiscriminating, skipCalibration, nil
}

func calibrationResultsProto(calibration gates.CalibrationReport) []*catalogv1.CalibrationResult {
	results := make([]*catalogv1.CalibrationResult, 0, len(calibration.Results))
	for _, item := range calibration.Results {
		results = append(results, &catalogv1.CalibrationResult{Gate: item.Gate, Fixture: item.Fixture, RequiredFailureCode: item.RequiredFailureCode, ObservedFailureCode: item.ObservedFailureCode, Status: item.Status, Message: item.Message})
	}
	return results
}

func (h *handler) executeCatalogGate(ctx context.Context, gate, assetID string, definition catalogcoverage.GateDefinition, runner gates.GateRunner, persistEvidence bool) (gates.Result, error) {
	if runner == nil {
		return gates.UnmeasuredGate(h.repoRoot)
	}
	var runtimeDB sqlExecutor
	if h.evidence != nil {
		runtimeDB = h.evidence.Database()
	}
	var versionResolver *catalogcoverage.VersionRevisionResolver
	if gate == "evidence-freshness" {
		var err error
		versionResolver, err = catalogcoverage.NewVersionRevisionResolver(h.repoRoot)
		if err != nil {
			return gates.Result{}, fmt.Errorf("prepare version revisions: %w", err)
		}
	}
	scope := gates.Scope{Context: ctx, Root: h.repoRoot, Assets: h.scopedAssetIDs(assetID), DB: runtimeDB, Revision: func(libraryID, version string) (string, error) {
		if versionResolver != nil {
			return versionResolver.Resolve(libraryID, version)
		}
		return catalogcoverage.CurrentRevisionForVersion(h.repoRoot, libraryID, version)
	}}
	scope.StoryMeasurements = h.gateEnvironment(ctx).StoryMeasurements
	if version, ok := ctx.Value(assetCheckVersionContextKey{}).(string); ok {
		scope.Version = version
	}
	if prepared, ok := ctx.Value(preparedSetsContextKey{}).(map[gates.Reads]librarywalk.Set); ok {
		if registered, found := gates.Lookup(gate); found {
			scope.Set = prepared[registered.Reads]
		}
	}
	result, _, err := gates.Run(gate, scope)
	return result, err
}

func (h *handler) finalizeGateResult(ctx context.Context, gate string, result gates.Result, nonDiscriminating bool) (gates.Result, error) {
	if err := catalogcoverage.AnnotateFindings(h.repoRoot, gate, &result); err != nil {
		return gates.Result{}, connect.NewError(connect.CodeInternal, fmt.Errorf("annotate catalog gate %q: %w", gate, err))
	}
	if gate == "version-liveness" && h.evidence != nil && h.evidence.Database() != nil {
		items, planHash, err := versionledger.NewRepository(h.evidence.Database(), filepath.Join(h.repoRoot, "scenarios", "react-component-library", "library")).PlanCleanup(ctx, versionledger.CleanupScope{})
		if err != nil {
			return gates.Result{}, connect.NewError(connect.CodeInternal, fmt.Errorf("compute version retirement plan: %w", err))
		}
		eligible := 0
		for _, item := range items {
			if item.Eligible {
				eligible++
			}
		}
		result.InformationalFindings = append(result.InformationalFindings, gates.Finding{Code: "catalog.version_retirement_plan", AssetID: "__corpus__", Message: fmt.Sprintf("retirement plan computed: %d safe candidate(s) out of %d; no versions applied without an explicit plan hash and confirmation", eligible, len(items)), Remediation: fmt.Sprintf("Review react-component-library versions reap --json (plan hash %s), then apply only with the reviewed hash and explicit confirmation.", planHash), DocsRef: "docs/concepts/ARCHITECTURE.md#version-lifecycle"})
	}
	result = gates.NormalizeResult(h.repoRoot, result)
	if nonDiscriminating {
		var err error
		result, err = gates.UnmeasuredGate(h.repoRoot)
		if err != nil {
			return gates.Result{}, connect.NewError(connect.CodeInternal, fmt.Errorf("quarantine catalog gate %q: %w", gate, err))
		}
	}
	return result, nil
}

func (h *handler) persistGateEvidence(ctx context.Context, gate string, definition catalogcoverage.GateDefinition, result gates.Result, persist bool) (int, error) {
	if !persist || h.evidence == nil {
		return 0, nil
	}
	rows, err := catalogcoverage.EvidenceFromResult(ctx, h.repoRoot, definition, result, result.InspectedAssets)
	if err != nil {
		return 0, connect.NewError(connect.CodeInternal, fmt.Errorf("derive evidence for gate %q: %w", gate, err))
	}
	// Evidence writes are cancellable and serialized to avoid SQLite writer contention in the matrix.
	h.evidenceMu.Lock()
	err = h.evidence.Save(ctx, rows)
	h.evidenceMu.Unlock()
	if err != nil {
		return 0, connect.NewError(connect.CodeInternal, fmt.Errorf("persist evidence for gate %q: %w", gate, err))
	}
	h.reports.invalidate()
	h.checkMu.Lock()
	h.checkCache = map[string]*catalogv1.CheckAssetResponse{}
	h.checkMu.Unlock()
	return len(rows), nil
}

func gateIsBlocking(ctx context.Context, configured bool) bool {
	if !configured {
		return false
	}
	profile, _ := ctx.Value(assetCheckProfileContextKey{}).(string)
	return profile != assetCheckProfileEdit
}

func buildGateResponse(ctx context.Context, gate string, definition catalogcoverage.GateDefinition, result gates.Result, response *catalogv1.RunGateResponse, nonDiscriminating bool, evidenceRowsWritten int) {
	severity := "error"
	if !gateIsBlocking(ctx, definition.Blocking) {
		severity = "warning"
	}
	response.InspectedFiles = int32(result.Inspected)
	response.EvidenceRowsWritten = int32(evidenceRowsWritten)
	for verdict, count := range result.SurfaceCounts {
		if response.SurfaceVerdictCounts == nil {
			response.SurfaceVerdictCounts = map[string]int32{}
		}
		response.SurfaceVerdictCounts[verdict] = int32(count)
	}
	if len(result.CompositionScores) > 0 {
		response.CompositionScores = make(map[string]float64, len(result.CompositionScores))
		for assetID, score := range result.CompositionScores {
			response.CompositionScores[assetID] = score
		}
		response.CompositionMedian = result.CompositionMedian
		response.BespokeEscapeCount = int32(len(result.BespokeEscapes))
		for _, escape := range result.BespokeEscapes {
			response.CompositionEscapes = append(response.CompositionEscapes, &catalogv1.CompositionEscape{AssetId: escape.AssetID, Reason: escape.Reason})
		}
	}
	response.Findings = make([]*catalogv1.GateFinding, 0, len(result.Findings)+len(result.InformationalFindings)+1)
	response.RunnerErrors = make([]*catalogv1.GateFinding, 0, len(result.RunnerError))
	if nonDiscriminating {
		response.Findings = append(response.Findings, nonDiscriminatingFinding())
	}
	for _, finding := range result.Findings {
		response.Findings = append(response.Findings, gateFindingProto(finding, severity, severity == "error"))
	}
	for _, finding := range result.InformationalFindings {
		response.Findings = append(response.Findings, gateFindingProto(finding, "info", false))
	}
	for _, finding := range result.RunnerError {
		response.RunnerErrors = append(response.RunnerErrors, gateFindingProto(finding, "error", true))
	}
}

func nonDiscriminatingFinding() *catalogv1.GateFinding {
	return &catalogv1.GateFinding{Code: "catalog.gate_non_discriminating", Message: "gate calibration passed without detecting its planted-error fixture; corpus verdict was quarantined as unmeasured", Severity: "error", Remediation: "Repair the gate runner or its calibration fixture, then rerun catalog gates --calibration-only. A green corpus result is not evidence until the named fixture fails.", DocsRef: "docs/internal/TESTING.md", Scope: catalogv1.FindingScope_FINDING_SCOPE_CORPUS, Blocking: true, Owner: "scenarios/react-component-library/catalog", SeverityClass: catalogv1.FindingSeverity_FINDING_SEVERITY_BLOCKING}
}

func gateFindingProto(finding gates.Finding, severity string, blocking bool) *catalogv1.GateFinding {
	class := findingSeverity(severity)
	if severity == "info" {
		class = catalogv1.FindingSeverity_FINDING_SEVERITY_INFO
	}
	return &catalogv1.GateFinding{Code: finding.Code, Message: finding.Message, AssetId: finding.AssetID, Severity: severity, File: finding.File, Line: int32(finding.Line), Remediation: finding.Remediation, DocsRef: finding.DocsRef, RuleSource: string(finding.RuleSource), RuleDeclaredIn: finding.RuleDeclaredIn, CatalogId: findingCatalogID(finding), LibraryId: finding.LibraryID, Scope: findingScope(finding), Blocking: blocking, Owner: finding.Owner, SeverityClass: class}
}

func filterGateResponse(response *catalogv1.RunGateResponse, assetID string) *catalogv1.RunGateResponse {
	assetID = strings.TrimSpace(assetID)
	if assetID == "" {
		return response
	}
	filtered := response.Findings[:0]
	for _, finding := range response.Findings {
		if finding.GetCode() == "catalog.gate_inspected_nothing" || sameAssetIdentity(finding.GetAssetId(), assetID) {
			filtered = append(filtered, finding)
		}
	}
	response.Findings = filtered
	filteredErrors := response.RunnerErrors[:0]
	for _, finding := range response.RunnerErrors {
		if sameAssetIdentity(finding.GetAssetId(), assetID) {
			filteredErrors = append(filteredErrors, finding)
		}
	}
	response.RunnerErrors = filteredErrors
	return response
}

type gateMatrixResult struct {
	response *connect.Response[catalogv1.RunGateResponse]
	err      error
}

func findGateDefinition(definitions []catalogcoverage.GateDefinition, gate string) (catalogcoverage.GateDefinition, bool) {
	for _, definition := range definitions {
		if definition.ID == gate {
			return definition, true
		}
	}
	return catalogcoverage.GateDefinition{}, false
}

func (h *handler) runGateMatrix(ctx context.Context, req *connect.Request[catalogv1.RunGateRequest], persistEvidence bool, definitions []catalogcoverage.GateDefinition) (*connect.Response[catalogv1.RunGateResponse], error) {
	assetID := req.Msg.GetAssetId()
	readLevel := gates.ReadsCorpus
	if strings.TrimSpace(assetID) != "" {
		readLevel = gates.ReadsClosure
	}
	set, err := librarywalk.Files(ctx, h.repoRoot, librarywalk.Scope{Assets: assetSetSlice(assetID)}, librarywalk.Reads(readLevel))
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("prepare catalog gate inputs: %w", err))
	}
	prepared := map[gates.Reads]librarywalk.Set{readLevel: set}
	ctx = context.WithValue(ctx, preparedSetsContextKey{}, prepared)
	ordered := make([]gateMatrixResult, len(definitions))
	if err := h.jobRunner.RunMatrix(ctx, len(definitions), minInt(4, len(definitions)), func(matrixCtx context.Context, index int) error {
		definition := definitions[index]
		if shouldSkipMatrixGate(definition, assetID, req.Msg.GetIncludeAdvisory()) {
			return nil
		}
		nestedCtx := context.WithValue(matrixCtx, skipCalibrationContextKey{}, true)
		nestedCtx = context.WithValue(nestedCtx, skipJobAdmissionContextKey{}, true)
		child := connect.NewRequest(&catalogv1.RunGateRequest{Gate: definition.ID, AssetId: assetID, CalibrationOnly: req.Msg.GetCalibrationOnly()})
		response, runErr := h.runGate(nestedCtx, child, persistEvidence)
		ordered[index] = gateMatrixResult{response: response, err: runErr}
		return runErr
	}); err != nil {
		h.warnMatrixCanceled(err)
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, connect.NewError(connect.CodeCanceled, err)
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}
	return aggregateGateMatrix(ordered)
}

func shouldSkipMatrixGate(definition catalogcoverage.GateDefinition, assetID string, includeAdvisory bool) bool {
	if definition.ID == "documentation" && !includeAdvisory {
		return true
	}
	if assetID == "" {
		return false
	}
	registered, ok := gates.Lookup(definition.ID)
	return ok && registered.Reads == gates.ReadsCorpus
}

func aggregateGateMatrix(ordered []gateMatrixResult) (*connect.Response[catalogv1.RunGateResponse], error) {
	aggregate := &catalogv1.RunGateResponse{Gate: "all"}
	for _, result := range ordered {
		if result.err != nil {
			if errors.Is(result.err, context.Canceled) || errors.Is(result.err, context.DeadlineExceeded) {
				return nil, connect.NewError(connect.CodeCanceled, result.err)
			}
			return nil, result.err
		}
		if result.response == nil {
			continue
		}
		mergeGateResponse(aggregate, result.response.Msg)
	}
	return connect.NewResponse(aggregate), nil
}

func mergeGateResponse(target, source *catalogv1.RunGateResponse) {
	target.InspectedFiles += source.InspectedFiles
	target.Findings = append(target.Findings, source.Findings...)
	target.RunnerErrors = append(target.RunnerErrors, source.RunnerErrors...)
	target.EvidenceRowsWritten += source.EvidenceRowsWritten
	target.Calibration = append(target.Calibration, source.Calibration...)
	target.NonDiscriminating = target.NonDiscriminating || source.NonDiscriminating
	if len(source.SurfaceVerdictCounts) == 0 {
		return
	}
	if target.SurfaceVerdictCounts == nil {
		target.SurfaceVerdictCounts = map[string]int32{}
	}
	for verdict, count := range source.SurfaceVerdictCounts {
		target.SurfaceVerdictCounts[verdict] += count
	}
}

func sameAssetIdentity(left, right string) bool {
	left = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(left), "react-component-library:"))
	right = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(right), "react-component-library:"))
	if left == right {
		return true
	}
	if index := strings.LastIndex(left, "."); index >= 0 {
		left = left[index+1:]
	}
	if index := strings.LastIndex(right, "."); index >= 0 {
		right = right[index+1:]
	}
	return left != "" && left == right
}

func assetSetSlice(assetID string) map[string]struct{} {
	if strings.TrimSpace(assetID) == "" {
		return nil
	}
	return map[string]struct{}{assetID: {}}
}

func (h *handler) scopedAssetIDs(assetID string) []string {
	assetID = strings.TrimSpace(assetID)
	if assetID == "" {
		return nil
	}
	index, err := h.graph()
	if err != nil {
		return []string{assetID}
	}
	closure, err := index.Closure(assetID)
	if err != nil {
		return []string{assetID}
	}
	ids := make([]string, 0, len(closure)+1)
	ids = append(ids, assetID)
	for _, node := range closure {
		ids = append(ids, node.ID)
	}
	return ids
}

func (h *handler) gateRunner(gate string) gates.GateRunner {
	if gate == "released-version-immutable" && h.evidence != nil && h.evidence.Database() != nil {
		return func(scope gates.Scope) (gates.Result, error) {
			scope.DB = h.evidence.Database()
			return gates.ValidateReleasedVersionImmutable(scope)
		}
	}
	return gates.GateRunnerFor(gate)
}

func (h *handler) ensureQuarantines(definitions []catalogcoverage.GateDefinition) error {
	h.quarantineMu.Lock()
	defer h.quarantineMu.Unlock()
	if h.quarantineKnown {
		return nil
	}
	for _, definition := range definitions {
	if !definition.Blocking {
			continue
		}
		calibration, err := gates.Calibrate(h.repoRoot, definition.ID, gates.GateRunnerFor(definition.ID))
		if err != nil {
			return fmt.Errorf("calibrate quarantine state for %q: %w", definition.ID, err)
		}
		if calibration.NonDiscriminating {
			h.quarantined[definition.ID] = true
		}
	}
	h.quarantineKnown = true
	return nil
}

func (h *handler) GetScoreHistory(ctx context.Context, req *connect.Request[catalogv1.GetScoreHistoryRequest]) (*connect.Response[catalogv1.GetScoreHistoryResponse], error) {
	if h.evidence == nil {
		return connect.NewResponse(&catalogv1.GetScoreHistoryResponse{}), nil
	}
	history, err := h.evidence.ScoreHistory(ctx, h.repoRoot, req.Msg.GetSince())
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("read catalog score history: %w", err))
	}
	out := make([]*catalogv1.ScoreHistoryPoint, 0, len(history))
	for _, point := range history {
		out = append(out, scoreHistoryProto(point))
	}
	return connect.NewResponse(&catalogv1.GetScoreHistoryResponse{Points: out}), nil
}

func (h *handler) GetHealthOverview(ctx context.Context, _ *connect.Request[catalogv1.GetHealthOverviewRequest]) (*connect.Response[catalogv1.GetHealthOverviewResponse], error) {
	report, err := h.report(ctx)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("compute catalog health: %w", err))
	}
	assets, err := catalogcoverage.LoadCatalog(filepath.Join(h.repoRoot, "scenarios", "react-component-library", "catalog"))
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("load catalog health assets: %w", err))
	}
	rows := map[string]catalogcoverage.Row{}
	for _, row := range report.Rows {
		if row.AssetID != "" {
			rows[row.AssetID] = row
		}
	}
	response := &catalogv1.GetHealthOverviewResponse{Coverage: toProto(report), KindMismatchCount: int32(len(report.KindMismatches))}
	response.Run = readinessRun(h.repoRoot)
	if floor, floorErr := catalogconfig.DeclaredMaturityFloor(filepath.Join(h.repoRoot, "scenarios", "react-component-library", "catalog", "config.json")); floorErr == nil {
		response.Config = readinessConfigProjection(report, floor)
		h.quarantineMu.RLock()
		response.Config.QuarantinedGates = int32(len(h.quarantined))
		h.quarantineMu.RUnlock()
	}
	for _, mismatch := range report.KindMismatches {
		response.KindMismatches = append(response.KindMismatches, &catalogv1.KindMismatch{AssetId: mismatch.AssetID, DeclaredKind: mismatch.DeclaredKind, DerivedKind: mismatch.DerivedKind, Message: mismatch.Message})
	}
	h.quarantineMu.RLock()
	for gate := range h.quarantined {
		response.QuarantinedGates = append(response.QuarantinedGates, gate)
	}
	h.quarantineMu.RUnlock()
	sort.Strings(response.QuarantinedGates)
	for _, asset := range assets {
		row := rows[asset.ID]
		health := "blocked"
		if row.Bucket == catalogcoverage.BucketPlannedBuilt && row.AssetScore >= 0.9 {
			health = "healthy"
		} else if row.Bucket == catalogcoverage.BucketPlannedBuilt && row.AssetScore >= 0.5 {
			health = "degraded"
		}
		staleness := 0.0
		if row.NewestEvidence != "" {
			if stamp, parseErr := time.Parse(time.RFC3339Nano, row.NewestEvidence); parseErr == nil {
				staleness = time.Since(stamp).Hours() / 24
			}
		}
		response.Nodes = append(response.Nodes, &catalogv1.HealthNode{Asset: &catalogv1.AssetNode{AssetId: asset.ID, Name: asset.Name, Kind: asset.Kind, Rung: int32(asset.Rung), RungName: asset.RungName, Domain: asset.Domain, DomainOrder: int32(asset.DomainOrder)}, Score: row.AssetScore * 100, Weight: row.Weight, Health: health, StalenessDays: staleness, VisualCurrent: row.VisualEvidence})
		for _, required := range asset.Requires {
			response.Edges = append(response.Edges, &catalogv1.HealthEdge{FromAssetId: asset.ID, ToAssetId: required, Relation: "requires"})
		}
		for _, suggested := range asset.Suggests {
			response.Edges = append(response.Edges, &catalogv1.HealthEdge{FromAssetId: asset.ID, ToAssetId: suggested, Relation: "suggests"})
		}
	}
	promote, _ := catalogcoverage.NextWorkLanes(*report, 0)
	for _, row := range promote {
		response.Promote = append(response.Promote, rowProto(row))
	}
	if h.evidence != nil {
		if history, historyErr := h.evidence.ScoreHistory(ctx, h.repoRoot, ""); historyErr == nil {
			for _, point := range history {
				response.History = append(response.History, scoreHistoryProto(point))
				response.InstrumentMovedCount += int32(point.InstrumentMoved)
			}
		}
	}
	return connect.NewResponse(response), nil
}

func (h *handler) CaptureEvidence(ctx context.Context, req *connect.Request[catalogv1.CaptureEvidenceRequest]) (*connect.Response[catalogv1.CaptureEvidenceResponse], error) {
	if h.captureRunner == nil || h.captureRunner.Assets == nil || h.captureRunner.Executor == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("catalog evidence capture is not wired to the BAS-backed component runner"))
	}
	assetID := strings.TrimSpace(req.Msg.GetAssetId())
	if assetID == "" && !req.Msg.GetAll() {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("asset_id is required unless all=true"))
	}
	root := filepath.Join(h.repoRoot, "scenarios", "react-component-library")
	directory := filepath.Join(root, "captures", "catalog")
	if assetID == "" {
		assetID = "all"
	}
	if assetID == "." || assetID == ".." || filepath.Base(assetID) != assetID || strings.ContainsAny(assetID, `/\\`) {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("asset_id must be a single catalog identifier"))
	}
	directory = filepath.Join(directory, assetID)
	catalogRoot := filepath.Join(root, "catalog")
	assets, assetErr := catalogcoverage.LoadCatalog(catalogRoot)
	impls, implErr := catalogcoverage.LoadImplementations(filepath.Join(root, "library"))
	if assetErr != nil || implErr != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("load capture catalog: %v %v", assetErr, implErr))
	}
	wanted := map[string]bool{}
	if req.Msg.GetAll() {
		for _, asset := range assets {
			wanted[asset.ID] = true
		}
	} else {
		wanted[assetID] = true
	}
	implByAsset := map[string]catalogcoverage.Implementation{}
	for _, impl := range impls {
		if impl.CatalogID != "" {
			implByAsset[impl.CatalogID] = impl
		}
	}
	// Catalog-wide capture is deliberately bounded. The client can resume from
	// next_offset without repeating already completed assets or exceeding the
	// Connect client deadline.
	if req.Msg.GetAll() {
		ids := make([]string, 0, len(wanted))
		for id := range wanted {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		offset := int(req.Msg.GetOffset())
		if offset < 0 || offset > len(ids) {
			return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("offset %d is outside catalog range 0..%d", offset, len(ids)))
		}
		limit := int(req.Msg.GetLimit())
		if limit <= 0 || offset+limit > len(ids) {
			limit = len(ids) - offset
		}
		wanted = map[string]bool{}
		for _, id := range ids[offset : offset+limit] {
			wanted[id] = true
		}
	}
	existing := map[string]bool{}
	if req.Msg.GetChangedOnly() && h.evidence != nil {
		if previous, listErr := h.evidence.List(ctx); listErr == nil {
			for _, item := range previous {
				if item.Gate == "visual" && item.Result == "pass" {
					existing[item.AssetID] = true
				}
			}
		}
	}
	type captureRow struct {
		AssetID      string   `json:"assetId"`
		Version      string   `json:"version"`
		StoryID      string   `json:"storyId"`
		StoryIDs     []string `json:"storyIds,omitempty"`
		ArtifactKind string   `json:"artifactKind,omitempty"`
		Result       string   `json:"result"`
		Report       any      `json:"report"`
	}
	rows := make([]captureRow, 0)
	// A bounded --all run writes one durable manifest across requests. Starting
	// at offset zero intentionally begins a fresh bounded capture; later batches
	// merge into the prior manifest so an interrupted run remains inspectable.
	if req.Msg.GetAll() && req.Msg.GetOffset() > 0 {
		if prior, readErr := os.ReadFile(filepath.Join(directory, "capture-manifest.json")); readErr == nil {
			var priorManifest struct {
				Captures []captureRow `json:"captures"`
			}
			if json.Unmarshal(prior, &priorManifest) == nil {
				rows = append(rows, priorManifest.Captures...)
			}
		}
	}
	missing := []string{}
	var evidenceRows []catalogcoverage.GateEvidence
	for id := range wanted {
		impl, ok := implByAsset[id]
		if !ok || impl.Latest == "" {
			missing = append(missing, id)
			continue
		}
		if req.Msg.GetChangedOnly() && existing[id] {
			continue
		}
		libraryID := "react-component-library:" + impl.Name
		component, getErr := h.captureRunner.Assets.GetByLibraryID(ctx, libraryID)
		if getErr != nil {
			missing = append(missing, id)
			continue
		}
		report, runErr := h.captureRunner.Run(ctx, componenttests.Request{ComponentID: component.ID, Version: impl.Latest, IncludeClosure: false})
		revision, revisionErr := catalogcoverage.CurrentRevision(h.repoRoot, id)
		if revisionErr != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("hash capture asset %q: %w", id, revisionErr))
		}
		assetTarget := "react-vite"
		for _, asset := range assets {
			if asset.ID == id && len(asset.Targets) > 0 && asset.Targets[0] != "" {
				assetTarget = asset.Targets[0]
			}
		}
		if runErr != nil {
			rows = append(rows, captureRow{AssetID: id, Version: impl.Latest, ArtifactKind: "individual", Result: "failed", Report: map[string]any{"error": runErr.Error(), "libraryId": libraryID}})
			measurement, _ := json.Marshal(map[string]any{"runner": "browser-automation-studio.ux-capture.v1", "error": runErr.Error()})
			evidenceRows = append(evidenceRows, catalogcoverage.GateEvidence{AssetID: id, Target: assetTarget, Gate: "visual", Version: impl.Latest, Result: "fail", MeasurementJSON: string(measurement), SourceRevision: revision})
			continue
		}
		assetPassed := report.Verdict == componenttests.VerdictPassed
		for _, result := range report.Results {
			if result.Stage != componenttests.StageEvidence {
				continue
			}
			storyPassed := result.Verdict == componenttests.VerdictPassed
			if !storyPassed {
				assetPassed = false
			}
			row := captureRow{AssetID: id, Version: result.Version, StoryID: result.Subject, ArtifactKind: "individual", Result: string(result.Verdict), Report: result}
			if strings.HasPrefix(result.Subject, "review-sheet:") {
				row.ArtifactKind = "review-sheet"
				row.StoryIDs = strings.Split(strings.TrimPrefix(result.Subject, "review-sheet:"), ",")
			}
			rows = append(rows, row)
		}
		measurement, _ := json.Marshal(map[string]any{"runner": "browser-automation-studio.ux-capture.v1", "reportId": report.ID, "artifacts": report.Artifacts})
		result := "fail"
		if assetPassed {
			result = "pass"
		}
		evidenceRows = append(evidenceRows, catalogcoverage.GateEvidence{AssetID: id, Target: assetTarget, Gate: "visual", Version: impl.Latest, Result: result, MeasurementJSON: string(measurement), SourceRevision: revision})
	}
	manifest := map[string]any{"asset_id": assetID, "changed_only": req.Msg.GetChangedOnly(), "runner": "browser-automation-studio.ux-capture.v1", "captured_at": time.Now().UTC().Format(time.RFC3339Nano), "captures": rows, "bounded": req.Msg.GetAll() && req.Msg.GetLimit() > 0, "offset": req.Msg.GetOffset(), "limit": req.Msg.GetLimit()}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("encode capture manifest: %w", err))
	}
	rootHandle, err := os.OpenRoot(root)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("open capture root: %w", err))
	}
	defer rootHandle.Close()
	manifestPath := filepath.Join("captures", "catalog", assetID, "capture-manifest.json")
	if err := storage.WriteFileAtomicInRoot(rootHandle, manifestPath, append(data, '\n'), 0o644); err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("write capture manifest: %w", err))
	}
	if h.evidence != nil {
		// Evidence capture is a durable write. If a CLI disconnects after BAS
		// has completed, do not discard the already-collected measurement merely
		// because the request context was canceled while the database write ran.
		persistCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := h.evidence.Save(persistCtx, evidenceRows); err != nil {
			return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("persist capture evidence: %w", err))
		}
		h.reports.invalidate()
	}
	nextOffset := int(req.Msg.GetOffset())
	if req.Msg.GetAll() {
		nextOffset += len(wanted)
	}
	complete := !req.Msg.GetAll() || nextOffset >= len(assets)
	return connect.NewResponse(&catalogv1.CaptureEvidenceResponse{AssetId: assetID, CaptureDirectory: directory, WorkbenchUrl: "/workbench?asset=" + assetID, RowsWritten: int32(len(evidenceRows)), MissingContractAssets: missing, NextOffset: int32(nextOffset), Complete: complete}), nil
}

func toProto(report *catalogcoverage.Report) *catalogv1.CoverageReport {
	out := &catalogv1.CoverageReport{Totals: map[string]int32{}, Maturity: maturityProto(report), CompositionScores: map[string]float64{}, CompositionMedian: report.CompositionMedian, BespokeEscapeCount: int32(report.BespokeEscapeCount), CompositionBlockedAssetCount: int32(report.CompositionBlockedAssetCount), DeclaredCapabilityAssetCount: int32(report.CapabilityReport.DeclaredAssetCount), DeclaredUncheckableAssetCount: int32(report.CapabilityReport.UncheckableAssetCount), UnmeasuredCapabilityAssetCount: int32(report.CapabilityReport.UnmeasuredAssetCount), CapabilityDeclarationCount: int32(report.CapabilityReport.DeclarationCount)}
	for assetID, score := range report.CompositionScores {
		out.CompositionScores[assetID] = score
	}
	for _, row := range report.Rows {
		out.Rows = append(out.Rows, rowProto(row))
	}
	for key, value := range report.Totals {
		out.Totals[string(key)] = int32(value)
	}
	for key, value := range report.ByDomain {
		out.ByDomain = append(out.ByDomain, &catalogv1.Rollup{Key: key, Planned: int32(value.Planned), Built: int32(value.Built)})
	}
	for key, value := range report.ByPriority {
		out.ByPriority = append(out.ByPriority, &catalogv1.Rollup{Key: key, Planned: int32(value.Planned), Built: int32(value.Built)})
	}
	for _, capability := range report.CapabilityReport.Capabilities {
		out.CapabilityCoverage = append(out.CapabilityCoverage, &catalogv1.DeclaredCapabilityCoverage{
			Capability:         capability.Capability,
			Title:              capability.Title,
			Status:             capability.Status,
			Checkable:          capability.Checkable,
			Unmeasured:         capability.Unmeasured,
			DeclaredAssetCount: int32(capability.DeclaredAssetCount),
			AssetIds:           capability.AssetIDs,
			Blockers:           capability.Blockers,
		})
	}
	return out
}

func rowProto(row catalogcoverage.Row) *catalogv1.CoverageRow {
	return &catalogv1.CoverageRow{AssetId: row.AssetID, Name: row.Name, Domain: row.Domain, Kind: row.Kind, Priority: row.Priority, Bucket: string(row.Bucket), Platform: row.Platform, Target: row.Target, Achieved: string(row.Achieved), Implementation: row.Implementation, BlocksDownstream: int32(row.BlocksDownstream), Rung: int32(row.Rung), RungName: row.RungName, DomainOrder: int32(row.DomainOrder), AssetScore: row.AssetScore * 100, Weight: row.Weight, PassedGates: row.PassedGates, FailedGates: row.FailedGates, NearestBlockingGate: row.NearestBlockingGate, NewestEvidence: row.NewestEvidence, VisualEvidence: row.VisualEvidence}
}

func rowsProto(rows []catalogcoverage.Row) []*catalogv1.CoverageRow {
	out := make([]*catalogv1.CoverageRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, rowProto(row))
	}
	return out
}

func maturityProto(report *catalogcoverage.Report) *catalogv1.MaturitySummary {
	m := report.Maturity
	out := &catalogv1.MaturitySummary{Total: int32(m.Total), AtOrAboveTarget: int32(m.AtOrAboveTarget), ByRung: map[string]int32{}}
	for key, value := range m.ByRung {
		out.ByRung[string(key)] = int32(value)
	}
	for key, value := range report.ByGate {
		out.ByGate = append(out.ByGate, &catalogv1.ScoreBreakdown{Key: key, Passed: int32(value.Passed), Applicable: int32(value.Applicable), Score: value.Score * 100})
	}
	for key, value := range report.ByRungScore {
		out.ByRungScore = append(out.ByRungScore, &catalogv1.ScoreBreakdown{Key: string(key), Passed: int32(value.Passed), Applicable: int32(value.Applicable), Score: value.Score * 100})
	}
	for _, value := range report.Corpus {
		out.Corpus = append(out.Corpus, &catalogv1.CorpusStatus{Gate: value.Gate, Result: value.Result, FindingCount: int32(value.FindingCount), RunnerErrorCount: int32(value.RunnerErrorCount)})
	}
	out.WeightedAssetScore = report.Score
	out.ScoreWeightNumerator = report.ScoreWeightNumerator
	out.ScoreWeightDenominator = report.ScoreWeightDenominator
	out.PassEvidence = int32(report.PassEvidence)
	out.FailEvidence = int32(report.FailEvidence)
	out.UnmeasuredEvidence = int32(report.UnmeasuredEvidence)
	out.QualityGateOptOutCount = int32(report.QualityGateOptOutCount)
	out.KindMismatchCount = int32(len(report.KindMismatches))
	out.CatalogCompletion = metricProto(m.CatalogCompletion)
	out.MandatoryGateCoverage = metricProto(m.MandatoryGateCoverage)
	out.WeightedQuality = metricProto(m.WeightedQuality)
	out.ProductionReadyCoverage = metricProto(m.ProductionReadyCoverage)
	return out
}

func scoreHistoryProto(point catalogcoverage.ScoreHistory) *catalogv1.ScoreHistoryPoint {
	out := &catalogv1.ScoreHistoryPoint{RecordedAt: point.RecordedAt, Score: point.Score, AssetsAt_100: int32(point.AssetsAt100), AssetsBelow_50: int32(point.AssetsBelow50), WeightVectorRegenerated: point.WeightVectorRegenerated, ScoringModelVersion: int32(point.ScoringModelVersion), SourceRevision: point.SourceRevision, InstrumentMovedCount: int32(point.InstrumentMoved), KindMismatchCount: int32(point.KindMismatchCount)}
	for _, event := range point.Events {
		out.Events = append(out.Events, &catalogv1.ScoreHistoryEvent{Type: event.Type, AssetId: event.AssetID, SourceRevision: event.SourceRevision, DeclaredKind: event.DeclaredKind, DerivedKind: event.DerivedKind})
	}
	return out
}

func metricProto(metric catalogcoverage.CoverageMetric) *catalogv1.CoverageMetric {
	return &catalogv1.CoverageMetric{Numerator: int32(metric.Numerator), Denominator: int32(metric.Denominator), Ratio: metric.Ratio}
}
