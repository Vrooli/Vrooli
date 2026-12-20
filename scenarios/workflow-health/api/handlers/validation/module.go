package validation

import (
	"context"
	"log"
	"path/filepath"
	"time"

	"workflow-health/internal/execution"
	"workflow-health/internal/module"
	internalvalidation "workflow-health/internal/validation"

	workflowrun "workflow-health/internal/validationrun"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/lifecycle"
	coremodule "github.com/vrooli/api-core/module"
	corevalidationrun "github.com/vrooli/api-core/validationrun"
	"github.com/vrooli/maturity-go/assessment"

	commonv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1/commonv1connect"
	scenariovalidationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	scenariovalidationconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1/scenariovalidationv1connect"
)

var ProtoFile = scenariovalidationv1.File_scenario_validation_v1_validation_proto

func Module(logger *log.Logger, repoRoot string, db *database.RoutedDB, seedCoordinators ...execution.SeedCoordinator) module.Module {
	spec, err := internalvalidation.LoadSpec(filepath.Join(repoRoot, "scenarios", "workflow-health"))
	if err != nil && logger != nil {
		logger.Printf("validation: maturity assessment disabled: %v", err)
	}
	var seedCoordinator execution.SeedCoordinator
	if len(seedCoordinators) > 0 {
		seedCoordinator = seedCoordinators[0]
	}
	handler := NewConnectHandler(Deps{
		Logger:       logger,
		Engine:       internalvalidation.NewEngine(),
		MaturitySpec: spec,
		RepoRoot:     repoRoot,
		Ledger:       workflowrun.Repository{DB: db},
		Seeds:        seedCoordinator,
	})
	// DescribeProvider answers readiness from this provider's own descriptor, so a
	// readiness probe no longer costs a full target analysis. A load failure yields
	// the zero Describer, which reports Unimplemented and makes consumers fall back.
	describer, _ := assessment.LoadDescriber(filepath.Join(repoRoot, "scenarios", "workflow-health"))
	connectPath, connectHandler := scenariovalidationconnect.NewScenarioValidationServiceHandler(assessment.Serve(handler, describer))
	durablePath, durableHandler := scenariovalidationconnect.NewDurableValidationRunServiceHandler(handler)
	selectedPath, selectedHandler := scenariovalidationconnect.NewSelectedValidationRunServiceHandler(handler)
	lifecyclePath, lifecycleHandler := commonv1connect.NewLifecycleMaintenanceServiceHandler(handler)
	return module.Module{
		Name: "validation",
		Mount: func(r *mux.Router) {
			connectx.RegisterServices(r, connectx.ServiceMount{Path: connectPath, Handler: connectHandler}, connectx.ServiceMount{Path: durablePath, Handler: durableHandler}, connectx.ServiceMount{Path: selectedPath, Handler: selectedHandler})
			connectx.RegisterServices(r, connectx.ServiceMount{Path: lifecyclePath, Handler: lifecycle.LoopbackOnly(lifecycleHandler)})
			r.HandleFunc("/api/v1/validation/catalog", handler.CatalogHTTP).Methods("GET")
			r.HandleFunc("/api/v1/search/scenario-phase-evidence", handler.SearchScenarioPhaseEvidence).Methods("POST")
		},
		Endpoints: Endpoints,
	}
}

func Schema() string { return "" }

// RecoverInterrupted marks unfinished provider work explicitly terminal after a
// server restart. browser execution is never replayed implicitly; operators can
// inspect the durable record and deliberately start a new idempotent request.
func RecoverInterrupted(ctx context.Context, db *database.RoutedDB) error {
	ledger := workflowrun.Repository{DB: db}
	runs, err := ledger.ListInterrupted(ctx)
	if err != nil {
		return err
	}
	for _, record := range runs {
		next, err := corevalidationrun.Transition(record.Run, corevalidationrun.EventRecoveryFailed, time.Now().UTC())
		if err != nil {
			return err
		}
		next.Version = record.Run.Version + 1
		record.Run = next
		record.ErrorCode, record.Error = string(corevalidationrun.ErrorRecoveryFailed), "workflow-health restarted before durable validation execution completed"
		if err := ledger.Update(ctx, record, next.Version-1); err != nil {
			return err
		}
	}
	return nil
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "validation_start_selected_run", Path: scenariovalidationconnect.SelectedValidationRunServiceStartSelectedValidationRunProcedure, Method: "POST", Summary: "Start a durable selected browser-case validation run", Category: "validation"},
	{ID: "validation_validate_target", Path: scenariovalidationconnect.ScenarioValidationServiceValidateTargetProcedure, Method: "POST", Summary: "Validate a first-class repository target", Category: "validation"},
	{
		ID:          "validation_validate_scenario",
		Path:        scenariovalidationconnect.ScenarioValidationServiceValidateScenarioProcedure,
		Method:      "POST",
		Summary:     "Validate scenario workflow health",
		Description: "Scans scenario-owned browser cases, flows, actions, seeds, and registry metadata, optionally executes validation cases through Device Control, and returns the shared scenario-validation response.",
		Category:    "validation",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"scenario": "string", "path": "string"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"scenario": "string", "status": "scenario_validation.v1.ValidationStatus", "assessment": "common.v1.MaturityAssessment", "native_detail": "google.protobuf.Any<google.protobuf.Struct>", "metrics": "common.v1.ExecutionMetrics"}},
		Errors:      []module.ErrorDesc{{Status: 400, Code: "invalid_argument", Description: "Scenario/path is missing, cannot be resolved, or workflow execution cannot reach Device Control"}},
		Examples: []module.Example{
			{Name: "Validate workflow assets", Curl: "curl http://localhost:${API_PORT}/vrooli.scenario_validation.v1.ScenarioValidationService/ValidateScenario -H 'Content-Type: application/json' -d '{\"scenario\":\"workflow-health\"}'"},
		},
	},
	{
		ID:          "validation_describe_provider",
		Path:        scenariovalidationconnect.ScenarioValidationServiceDescribeProviderProcedure,
		Method:      "POST",
		Summary:     "Describe this provider's identity and contract",
		Description: "Reports provider identity, backed phase, maturity spec version, contract, build provenance, and capabilities. Inspects no target, so readiness consumers can confirm this provider is live and current without paying for a full validation run.",
		Category:    "validation",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{}},
		Response: &module.Schema{Type: "object", Properties: map[string]string{
			"provider":     "string",
			"phase":        "string",
			"spec_version": "string",
			"contract":     "string",
			"build":        "scenario_validation.v1.ProviderBuild",
			"capabilities": "scenario_validation.v1.ProviderCapabilities",
		}},
		Examples: []module.Example{{Name: "Describe provider", Curl: "curl http://localhost:${API_PORT}/vrooli.scenario_validation.v1.ScenarioValidationService/DescribeProvider -H 'Content-Type: application/json' -d '{}'"}},
	},
	{
		ID:          "validation_start_run",
		Path:        scenariovalidationconnect.DurableValidationRunServiceStartValidationRunProcedure,
		Method:      "POST",
		Summary:     "Start a durable workflow validation run",
		Description: "Persists a provider-owned execution run and returns promptly with static evidence and a reattachable handle.",
		Category:    "validation",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"scenario": "string", "path": "string", "idempotency_key": "string", "parent_run_id": "string", "desktop_binding": "scenario_validation.v1.DesktopValidationBinding"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"run": "scenario_validation.v1.ValidationRun"}},
	},
	{
		ID:          "validation_get_run",
		Path:        scenariovalidationconnect.DurableValidationRunServiceGetValidationRunProcedure,
		Method:      "POST",
		Summary:     "Get a durable workflow validation run",
		Description: "Reads persisted provider-owned run state for reattachment or recovery.",
		Category:    "validation",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"run_id": "string"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"run": "scenario_validation.v1.ValidationRun"}},
	},
	{
		ID:          "validation_wait_run",
		Path:        scenariovalidationconnect.DurableValidationRunServiceWaitValidationRunProcedure,
		Method:      "POST",
		Summary:     "Wait for a durable workflow validation run",
		Description: "Blocks on provider-owned lifecycle notifications without cancelling provider work on caller timeout or disconnect.",
		Category:    "validation",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"run_id": "string", "timeout": "google.protobuf.Duration"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"run": "scenario_validation.v1.ValidationRun"}},
	},
	{
		ID:          "validation_abort_run",
		Path:        scenariovalidationconnect.DurableValidationRunServiceAbortValidationRunProcedure,
		Method:      "POST",
		Summary:     "Abort a durable workflow validation run",
		Description: "Records an explicit cancellation request and asks the provider worker to stop.",
		Category:    "validation",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"run_id": "string", "reason": "string"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"run": "scenario_validation.v1.ValidationRun"}},
	},
	{
		ID:          "validation_preview_fix",
		Path:        scenariovalidationconnect.ScenarioValidationServicePreviewFixProcedure,
		Method:      "POST",
		Summary:     "Preview deterministic workflow fixes",
		Description: "Returns candidate edits for mechanical workflow fixes such as registry rebuilds, metadata stubs, execution-mode normalization, and legacy reset normalization.",
		Category:    "validation",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"scenario": "string", "path": "string", "rule_ids": "[]string"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"scenario": "string", "applied": "bool", "candidates": "[]scenario_validation.v1.FixCandidate", "messages": "[]string"}},
		Errors:      []module.ErrorDesc{{Status: 400, Code: "invalid_argument", Description: "Scenario/path is missing or cannot be resolved"}},
	},
	{
		ID:          "validation_apply_fix",
		Path:        scenariovalidationconnect.ScenarioValidationServiceApplyFixProcedure,
		Method:      "POST",
		Summary:     "Apply deterministic workflow fixes",
		Description: "Applies workflow-health's deterministic mechanical fixes and reports the edits written to disk.",
		Category:    "validation",
		Request:     &module.Schema{Type: "object", Properties: map[string]string{"scenario": "string", "path": "string", "rule_ids": "[]string"}},
		Response:    &module.Schema{Type: "object", Properties: map[string]string{"scenario": "string", "applied": "bool", "candidates": "[]scenario_validation.v1.FixCandidate", "messages": "[]string"}},
		Errors:      []module.ErrorDesc{{Status: 400, Code: "invalid_argument", Description: "Scenario/path is missing or cannot be resolved"}},
	},
	{
		ID: "search_scenario_phase_evidence", Path: "/api/v1/search/scenario-phase-evidence", Method: "POST",
		RESTException: coremodule.OpsJSONRESTException("Operator phase-evidence reports take a JSON scenario query and return Search Hub results with the latest validation run and freshness."),
		Summary:       "Search one scenario's latest durable validation phase and findings",
		Description:   "Reads only the latest durable Workflow Health validation run for an exact scenario. Returns historical phase/findings, captured/current Test Genie source identity scopes, and freshness. Identity mismatch is STALE; missing or unqualified evidence is UNKNOWN. Current test health is always UNKNOWN because this response is not an independent current test result; an active latest run never falls back to an older run.",
		Category:      "search",
		Request:       &module.Schema{Type: "object", Properties: map[string]string{"scenario": "exact scenario slug (required)", "query": "string (required)", "limit": "integer (default 5, max 10)"}},
		Response:      &module.Schema{Type: "object", Properties: map[string]string{"currentTestHealth": "string (always UNKNOWN)", "results": "array<latest durable phase and finding evidence with per-scope captured/current identities>", "degradations": "array<{code,reason}>"}},
		Errors:        []module.ErrorDesc{{Status: 400, Code: "invalid_argument", Description: "Scenario scope, query, limit, or request body is invalid"}},
	},
}
