package componenttests_test

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"react-component-library/handlers/components"
	componenttests "react-component-library/handlers/componenttests"
	internalcomponents "react-component-library/internal/components"
	domain "react-component-library/internal/componenttests"
	localdb "react-component-library/internal/database"

	db "github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/storage"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	componentsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/components/components_v1connect"
	componenttestsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/componenttests"
	testsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/componenttests/componenttests_v1connect"
	scenariovalidationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	validationconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1/scenariovalidationv1connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/structpb"
)

type passingExecutor struct{}

func (passingExecutor) ExecuteStory(context.Context, string, string, string) (domain.StoryExecution, error) {
	return domain.StoryExecution{Passed: true, AccessibilityJSON: `{"contract":"bas-accessibility-snapshot/v1"}`, Artifacts: []domain.Artifact{{Reference: "test://capture"}}, FixtureChecks: &domain.FixtureChecks{Schema: domain.FixtureChecksSchema, Checks: []domain.FixtureCheck{{ID: "render", Verdict: domain.FixtureCheckPass}}}}, nil
}

type countingFixture struct{ calls atomic.Int32 }

func (f *countingFixture) Validate(context.Context) error {
	f.calls.Add(1)
	return nil
}

type unavailableExecutor struct {
	called atomic.Bool
}

func (e *unavailableExecutor) ExecuteStory(context.Context, string, string, string) (domain.StoryExecution, error) {
	e.called.Store(true)
	return domain.StoryExecution{}, domain.ExecutorUnavailableError{Err: io.ErrUnexpectedEOF}
}

func (*unavailableExecutor) Probe(context.Context) error {
	return domain.ExecutorUnavailableError{Err: io.ErrUnexpectedEOF}
}

func TestModuleFailsValidationBeforeSchedulingWhenExecutorUnavailable(t *testing.T) {
	database := db.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), database, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(internalcomponents.Schema)))
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "components", "Button", "versions", "1.0.0"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "components", "Button", "component.json"), []byte(`{"libraryId":"rcl:Button","catalogId":"controls.button","displayName":"Button","latest":"1.0.0"}`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "components", "Button", "versions", "1.0.0", "Button.tsx"), []byte("export const Button = () => null;"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "components", "Button", "versions", "1.0.0", "story.json"), []byte(`{"schemaVersion":5,"kind":"component","args":{"fields":[]},"environment":{"fixtures":[]},"stories":[{"id":"idle","name":"Idle","args":{},"expect":[]}]}`), 0o644))
	assets, repo := components.BuildService(database, schedule.System(), root)
	router := mux.NewRouter()
	components.ModuleFromService(assets, repo, root, log.New(io.Discard, "", 0)).Mount(router)
	executor := &unavailableExecutor{}
	componenttests.ModuleWithExecutor(database, assets, root, executor, log.New(io.Discard, "", 0)).Mount(router)

	provider := call(router, validationconnect.ScenarioValidationServiceValidateScenarioProcedure, `{"scenario":"react-component-library"}`)
	require.Equal(t, http.StatusOK, provider.Code, provider.Body.String())
	require.Contains(t, provider.Body.String(), `"status":"VALIDATION_STATUS_FAILED"`)
	require.Contains(t, provider.Body.String(), `COMPONENT_TEST_RUNNER_UNAVAILABLE:`)
	require.False(t, executor.called.Load())
}

func TestListComponentTestReportsUsesRequestRoutedDBPool(t *testing.T) {
	ctx := context.Background()
	primaryDSN, err := storage.SQLiteDSNAt(filepath.Join(t.TempDir(), "primary.db"), storage.SQLiteTuning{})
	require.NoError(t, err)
	requestDB, err := apidb.Open(ctx, apidb.Config{Driver: apidb.DriverSQLite, DSN: primaryDSN, MaxOpenConns: 1, MaxIdleConns: 1})
	require.NoError(t, err)
	t.Cleanup(func() { _ = requestDB.Close() })
	ensureSchema := func(ctx context.Context, pool *sql.DB) error {
		return apidb.EnsureSchemas(ctx, pool, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(internalcomponents.Schema))
	}
	require.NoError(t, ensureSchema(ctx, requestDB.Primary()))
	requestDB.SetTestPoolInitializer(ensureSchema)
	testDSN, err := storage.SQLiteDSNAt(filepath.Join(t.TempDir(), "test.db"), storage.SQLiteTuning{})
	require.NoError(t, err)
	require.NoError(t, requestDB.InstallTestPool(ctx, testDSN, "component-tests-routing", time.Minute))

	primaryReports := domain.NewSQLiteRepository(requestDB.Primary())
	require.NoError(t, primaryReports.Save(ctx, domain.Report{ID: "primary-only", RootComponentID: "rcl:Button", RootLibraryID: "rcl:Button", RootVersion: "1.0.0", CreatedAt: time.Now().UTC(), Verdict: domain.VerdictPassed}))
	router := mux.NewRouter()
	componenttests.ModuleWithExecutor(requestDB, nil, t.TempDir(), passingExecutor{}, log.New(io.Discard, "", 0)).Mount(router)

	list := func(requestContext context.Context) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, testsconnect.ComponentTestsServiceListComponentTestReportsProcedure, strings.NewReader(`{"componentId":"rcl:Button","version":"1.0.0"}`)).WithContext(requestContext)
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		return response
	}
	primaryResponse := list(ctx)
	require.Equal(t, http.StatusOK, primaryResponse.Code, primaryResponse.Body.String())
	require.Contains(t, primaryResponse.Body.String(), "primary-only")
	testResponse := list(apidb.WithTestMode(ctx))
	require.Equal(t, http.StatusOK, testResponse.Code, testResponse.Body.String())
	require.NotContains(t, testResponse.Body.String(), "primary-only", "request context must route reads to the isolated test pool")
}

func TestValidateScenarioReportsSelectedBASRouteWithoutCapture(t *testing.T) {
	var healthGets atomic.Int32
	var capturePosts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/health":
			healthGets.Add(1)
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/browser/ux-capture/scenario":
			capturePosts.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	database := db.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), database, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(internalcomponents.Schema)))
	root := t.TempDir()
	assets, repo := components.BuildService(database, schedule.System(), root)
	router := mux.NewRouter()
	components.ModuleFromService(assets, repo, root, log.New(io.Discard, "", 0)).Mount(router)
	executor := domain.BASCaptureExecutor{BASBaseURL: server.URL, HTTPClient: server.Client()}
	componenttests.ModuleWithExecutor(database, assets, root, executor, log.New(io.Discard, "", 0)).Mount(router)

	provider := call(router, validationconnect.ScenarioValidationServiceValidateScenarioProcedure, `{"scenario":"react-component-library"}`)
	require.Equal(t, http.StatusOK, provider.Code, provider.Body.String())
	var response scenariovalidationv1.ValidateScenarioResponse
	require.NoError(t, protojson.Unmarshal(provider.Body.Bytes(), &response), provider.Body.String())
	require.NotNil(t, response.GetNativeDetail(), "provider response must include the same executor's read-only BAS selection")
	var detail structpb.Struct
	require.NoError(t, anypb.UnmarshalTo(response.GetNativeDetail(), &detail, proto.UnmarshalOptions{}))
	fields := detail.AsMap()
	require.Equal(t, server.URL, fields["bas_base_url"])
	require.Equal(t, "/api/v1/browser/ux-capture/scenario", fields["capture_path"])
	require.NotEmpty(t, fields["resolved_at"])
	require.Equal(t, "healthy", fields["health_status"])
	require.Equal(t, true, fields["inspection_only"])
	require.Equal(t, false, fields["execution_requested"])
	require.EqualValues(t, 1, healthGets.Load())
	require.Zero(t, capturePosts.Load(), "validation read must never execute a browser capture")
}

func TestValidateScenarioInspectionOnlyDoesNotRunPopulatedCatalog(t *testing.T) {
	var healthGets atomic.Int32
	var capturePosts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/health":
			healthGets.Add(1)
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/browser/ux-capture/scenario":
			capturePosts.Add(1)
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"error":"fixture capture unavailable"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	database := db.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), database, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(internalcomponents.Schema)))
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "catalog", "assets"), 0o755))
	sourceRoot := filepath.Join(root, "library")
	versionRoot := filepath.Join(sourceRoot, "components", "Button", "versions", "1.0.0")
	require.NoError(t, os.MkdirAll(versionRoot, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(sourceRoot, "components", "Button", "component.json"), []byte(`{"libraryId":"rcl:Button","catalogId":"controls.button","displayName":"Button","latest":"1.0.0"}`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(versionRoot, "Button.tsx"), []byte("export const Button = () => null;"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(versionRoot, "story.json"), []byte(`{"schemaVersion":5,"kind":"component","args":{"fields":[]},"environment":{"fixtures":[]},"stories":[{"id":"idle","name":"Idle","args":{},"expect":[]}]}`), 0o644))
	assets, repo := components.BuildService(database, schedule.System(), sourceRoot)
	router := mux.NewRouter()
	components.ModuleFromService(assets, repo, sourceRoot, log.New(io.Discard, "", 0)).Mount(router)
	fixture := &countingFixture{}
	executor := domain.BASCaptureExecutor{RCLUIBaseURL: "http://rcl-ui.test", BASBaseURL: server.URL, HTTPClient: server.Client()}
	componenttests.ModuleWithExecutorAndFixture(database, assets, sourceRoot, executor, fixture, log.New(io.Discard, "", 0)).Mount(router)
	index := call(router, componentsconnect.ComponentsServiceIndexComponentsProcedure, `{}`)
	require.Equal(t, http.StatusOK, index.Code, index.Body.String())
	byLibraryID := call(router, componentsconnect.ComponentsServiceGetComponentByLibraryIdProcedure, `{"libraryId":"rcl:Button"}`)
	require.Equal(t, http.StatusOK, byLibraryID.Code, byLibraryID.Body.String())
	idStart := strings.Index(byLibraryID.Body.String(), `"id":"`) + len(`"id":"`)
	require.Greater(t, idStart, len(`"id":"`))
	idEnd := idStart + strings.Index(byLibraryID.Body.String()[idStart:], `"`)
	componentID := byLibraryID.Body.String()[idStart:idEnd]

	inspection := call(router, validationconnect.ScenarioValidationServiceValidateScenarioProcedure, `{"scenario":"react-component-library"}`)
	require.Equal(t, http.StatusOK, inspection.Code, inspection.Body.String())
	var inspected scenariovalidationv1.ValidateScenarioResponse
	require.NoError(t, protojson.Unmarshal(inspection.Body.Bytes(), &inspected), inspection.Body.String())
	// Assert the no-effect boundary before status so a causal baseline exposes
	// any accidental catalog execution, Capture POST, report, or fixture write.
	require.Zero(t, capturePosts.Load())
	require.Zero(t, fixture.calls.Load())
	require.EqualValues(t, 1, healthGets.Load())
	require.Equal(t, scenariovalidationv1.ValidationStatus_VALIDATION_STATUS_SKIPPED, inspected.GetStatus())
	var detail structpb.Struct
	require.NoError(t, anypb.UnmarshalTo(inspected.GetNativeDetail(), &detail, proto.UnmarshalOptions{}))
	require.Equal(t, true, detail.AsMap()["inspection_only"])
	require.Equal(t, false, detail.AsMap()["execution_requested"])
	require.Contains(t, inspected.GetAssessment().GetCapabilities()[0].GetCurrentSummary(), "not evaluated")
	before := call(router, testsconnect.ComponentTestsServiceListComponentTestReportsProcedure, `{"componentId":"`+componentID+`"}`)
	require.Equal(t, http.StatusOK, before.Code, before.Body.String())
	var emptyReports componenttestsv1.ListComponentTestReportsResponse
	require.NoError(t, protojson.Unmarshal(before.Body.Bytes(), &emptyReports), before.Body.String())
	require.Empty(t, emptyReports.GetReports())

	// The existing explicit execution mode still enters the full catalog path.
	execution := call(router, validationconnect.ScenarioValidationServiceValidateScenarioProcedure, `{"scenario":"react-component-library","includeExecution":true}`)
	require.Equal(t, http.StatusOK, execution.Code, execution.Body.String())
	require.EqualValues(t, 1, capturePosts.Load())
	require.EqualValues(t, 1, fixture.calls.Load())
	var executed scenariovalidationv1.ValidateScenarioResponse
	require.NoError(t, protojson.Unmarshal(execution.Body.Bytes(), &executed), execution.Body.String())
	require.NoError(t, anypb.UnmarshalTo(executed.GetNativeDetail(), &detail, proto.UnmarshalOptions{}))
	require.Equal(t, false, detail.AsMap()["inspection_only"])
	require.Equal(t, true, detail.AsMap()["execution_requested"])
	after := call(router, testsconnect.ComponentTestsServiceListComponentTestReportsProcedure, `{"componentId":"`+componentID+`"}`)
	require.Equal(t, http.StatusOK, after.Code, after.Body.String())
	var savedReports componenttestsv1.ListComponentTestReportsResponse
	require.NoError(t, protojson.Unmarshal(after.Body.Bytes(), &savedReports), after.Body.String())
	require.NotEmpty(t, savedReports.GetReports())
}

func TestValidateScenarioReportsBASHealthFailureWithoutSensitiveNoise(t *testing.T) {
	var healthGets atomic.Int32
	var capturePosts atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/health" {
			healthGets.Add(1)
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("private BAS diagnostic token=server-secret"))
			return
		}
		if r.Method == http.MethodPost {
			capturePosts.Add(1)
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	parsed, err := url.Parse(server.URL)
	require.NoError(t, err)
	parsed.User = url.UserPassword("operator", "url-secret")
	parsed.Fragment = "fragment-secret"

	database := db.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), database, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(internalcomponents.Schema)))
	root := t.TempDir()
	assets, repo := components.BuildService(database, schedule.System(), root)
	router := mux.NewRouter()
	components.ModuleFromService(assets, repo, root, log.New(io.Discard, "", 0)).Mount(router)
	executor := domain.BASCaptureExecutor{BASBaseURL: parsed.String(), HTTPClient: server.Client()}
	componenttests.ModuleWithExecutor(database, assets, root, executor, log.New(io.Discard, "", 0)).Mount(router)

	provider := call(router, validationconnect.ScenarioValidationServiceValidateScenarioProcedure, `{"scenario":"react-component-library"}`)
	require.Equal(t, http.StatusOK, provider.Code, provider.Body.String())
	require.Contains(t, provider.Body.String(), `"status":"VALIDATION_STATUS_FAILED"`)
	require.Contains(t, provider.Body.String(), `"health_status":"unhealthy"`)
	require.Contains(t, provider.Body.String(), `"http_status_code":503`)
	require.Contains(t, provider.Body.String(), `"selection_exact":false`)
	for _, secret := range []string{"url-secret", "fragment-secret", "server-secret", "token="} {
		require.NotContains(t, provider.Body.String(), secret)
	}
	require.EqualValues(t, 1, healthGets.Load())
	require.Zero(t, capturePosts.Load(), "a failed health inspection must never try UX bundle capture")
}

func TestModuleRunsAndListsDurableContractReport(t *testing.T) {
	database := db.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), database, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(internalcomponents.Schema)))
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "catalog", "assets"), 0o755))
	sourceRoot := filepath.Join(root, "library")
	require.NoError(t, os.MkdirAll(filepath.Join(sourceRoot, "components", "Button", "versions", "1.0.0"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(sourceRoot, "components", "Button", "component.json"), []byte(`{"libraryId":"rcl:Button","catalogId":"controls.button","displayName":"Button","latest":"1.0.0"}`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(sourceRoot, "components", "Button", "versions", "1.0.0", "Button.tsx"), []byte("/**\n * @libraryId rcl:Button\n * @version 1.0.0\n */\nexport const Button = () => null;"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(sourceRoot, "components", "Button", "versions", "1.0.0", "story.json"), []byte(`{"schemaVersion":5,"kind":"component","args":{"fields":[]},"environment":{"fixtures":[]},"stories":[{"id":"idle","name":"Idle","args":{},"expect":[{"kind":"role","role":"button","name":"Button"}]}]}`), 0o644))
	assets, repo := components.BuildService(database, schedule.System(), sourceRoot)
	router := mux.NewRouter()
	components.ModuleFromService(assets, repo, sourceRoot, log.New(io.Discard, "", 0)).Mount(router)
	componenttests.ModuleWithExecutor(database, assets, sourceRoot, passingExecutor{}, log.New(io.Discard, "", 0)).Mount(router)
	index := call(router, componentsconnect.ComponentsServiceIndexComponentsProcedure, `{}`)
	require.Equal(t, http.StatusOK, index.Code, index.Body.String())
	provider := call(router, validationconnect.ScenarioValidationServiceValidateScenarioProcedure, `{"scenario":"react-component-library","includeExecution":true}`)
	require.Equal(t, http.StatusOK, provider.Code, provider.Body.String())
	require.Contains(t, provider.Body.String(), `"status":"VALIDATION_STATUS_PASSED"`)
	description := call(router, validationconnect.ScenarioValidationServiceDescribeProviderProcedure, `{}`)
	require.Equal(t, http.StatusOK, description.Code, description.Body.String())
	require.Contains(t, description.Body.String(), `"provider":"react-component-library"`)
	require.Contains(t, description.Body.String(), `"phase":"component-tests"`)
	byID := call(router, componentsconnect.ComponentsServiceGetComponentByLibraryIdProcedure, `{"libraryId":"rcl:Button"}`)
	require.Equal(t, http.StatusOK, byID.Code, byID.Body.String())
	require.Contains(t, byID.Body.String(), `"id":"`)
	// Connect JSON response has the id near the start; use an intentionally stable
	// test request from the indexed service output instead of any filesystem path.
	start := strings.Index(byID.Body.String(), `"id":"`) + 6
	end := start + strings.Index(byID.Body.String()[start:], `"`)
	id := byID.Body.String()[start:end]
	run := call(router, testsconnect.ComponentTestsServiceRunComponentTestProcedure, `{"componentId":"controls.button","version":"1.0.0","includeClosure":true}`)
	require.Equal(t, http.StatusOK, run.Code, run.Body.String())
	require.Contains(t, run.Body.String(), `"verdict":"passed"`)
	runIDStart := strings.Index(run.Body.String(), `"id":"`) + len(`"id":"`)
	runIDEnd := runIDStart + strings.Index(run.Body.String()[runIDStart:], `"`)
	runID := run.Body.String()[runIDStart:runIDEnd]
	get := call(router, testsconnect.ComponentTestsServiceGetComponentTestReportProcedure, `{"id":"`+runID+`"}`)
	require.Equal(t, http.StatusOK, get.Code, get.Body.String())
	var durable componenttestsv1.GetComponentTestReportResponse
	require.NoError(t, protojson.Unmarshal(get.Body.Bytes(), &durable), get.Body.String())
	require.NotNil(t, durable.GetReport())
	require.Equal(t, runID, durable.GetReport().GetId(), "the exact report returned by the save path must be retrievable")
	require.Equal(t, "passed", durable.GetReport().GetVerdict())
	require.True(t, durable.GetReport().GetIncludeClosure())
	require.NotEmpty(t, durable.GetReport().GetResults())
	rerun := call(router, testsconnect.ComponentTestsServiceRerunComponentTestProcedure, `{"reportId":"`+runID+`"}`)
	require.Equal(t, http.StatusOK, rerun.Code, rerun.Body.String())
	require.Contains(t, rerun.Body.String(), `"verdict":"passed"`)
	list := call(router, testsconnect.ComponentTestsServiceListComponentTestReportsProcedure, `{"componentId":"`+id+`"}`)
	require.Equal(t, http.StatusOK, list.Code, list.Body.String())
	require.Contains(t, list.Body.String(), `"reports"`)
	secondProvider := call(router, validationconnect.ScenarioValidationServiceValidateScenarioProcedure, `{"scenario":"react-component-library","includeExecution":true}`)
	require.Equal(t, http.StatusOK, secondProvider.Code, secondProvider.Body.String())
	require.Contains(t, secondProvider.Body.String(), `"reused_versions":1`)
	require.Contains(t, secondProvider.Body.String(), `"skipped_versions":1`)
}

func TestSweepResumeTransitionsBlockedRunBackToRunningAndCompletes(t *testing.T) {
	bas := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/health" {
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}))
	defer bas.Close()
	t.Setenv("RCL_DEVICE_CONTROL_API_URL", bas.URL)
	database := db.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), database, apidb.SchemaProviderFunc(localdb.SystemSchema), apidb.SchemaProviderFunc(internalcomponents.Schema)))
	root := t.TempDir()
	assets, repo := components.BuildService(database, schedule.System(), root)
	router := mux.NewRouter()
	components.ModuleFromService(assets, repo, root, log.New(io.Discard, "", 0)).Mount(router)
	componenttests.ModuleWithExecutor(database, assets, root, passingExecutor{}, log.New(io.Discard, "", 0)).Mount(router)
	sweeps := domain.NewSQLiteSweepRepository(database)
	sweep, err := sweeps.Start(context.Background(), "", false, "resume-test")
	require.NoError(t, err)
	sweep.Results["rcl:Button@1.0.0"] = "passed"
	require.NoError(t, sweeps.Save(context.Background(), sweep))
	require.NoError(t, sweep.TransitionStatus(domain.SweepBlocked))
	sweep.CompletedAt = time.Now().UTC()
	require.NoError(t, sweeps.Save(context.Background(), sweep))

	// Starting returns at once with the sweep it resumed; the work finishes on
	// the server.
	response := call(router, testsconnect.ComponentTestsServiceSweepComponentTestsProcedure, `{"resume":true}`)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), `"id":"resume-test"`)
	require.Eventually(t, func() bool {
		_, openErr := sweeps.LatestOpen(context.Background(), "")
		return errors.Is(openErr, sql.ErrNoRows)
	}, 5*time.Second, 10*time.Millisecond, "the resumed sweep completes without the request")
	var persisted string
	var completed, results string
	require.NoError(t, database.QueryRowContext(context.Background(), `SELECT status, completed_at, results_json FROM component_test_sweeps WHERE id='resume-test'`).Scan(&persisted, &completed, &results))
	require.Equal(t, string(domain.SweepComplete), persisted)
	require.NotEmpty(t, completed)
	require.Contains(t, results, `"rcl:Button@1.0.0":"passed"`)
}

func call(router *mux.Router, path, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}
