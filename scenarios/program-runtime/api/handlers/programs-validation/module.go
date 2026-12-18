package programsvalidation

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	maturityassessment "github.com/vrooli/maturity-go/assessment"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	bindingsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/bindings"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/library"
	programsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/program-runtime/v1/programs"
	scenariovalidationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	scenariovalidationconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1/scenariovalidationv1connect"
	scenariomanifest "github.com/vrooli/vrooli/packages/scenario-manifest"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"
	"program-runtime/internal/bindings"
	"program-runtime/internal/contracts"
	"program-runtime/internal/module"
	programsinternal "program-runtime/internal/programs"
)

var ProtoFile = scenariovalidationv1.File_scenario_validation_v1_validation_proto

type fixtureRunner interface {
	RunDeclaredProgram(context.Context, *connect.Request[libraryv1.RunDeclaredProgramRequest]) (*connect.Response[libraryv1.RunDeclaredProgramResponse], error)
}

type portfolioReader interface {
	PortfolioStats(context.Context, *programsv1.PortfolioStatsRequest) (*programsv1.PortfolioStatsResponse, error)
}

func Module(repoRoot string, registry *bindings.Registry, runners ...fixtureRunner) module.Module {
	h := &handler{repoRoot: repoRoot, registry: registry}
	if len(runners) > 0 {
		h.runner = runners[0]
	}
	path, endpoint := scenariovalidationconnect.NewScenarioValidationServiceHandler(h)
	return module.Module{Name: "programs-validation", Mount: func(r *mux.Router) {
		connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: endpoint})
	}, Endpoints: Endpoints}
}

func ModuleWithPortfolio(repoRoot string, registry *bindings.Registry, runner fixtureRunner, portfolio portfolioReader) module.Module {
	h := &handler{repoRoot: repoRoot, registry: registry, runner: runner, portfolio: portfolio}
	path, endpoint := scenariovalidationconnect.NewScenarioValidationServiceHandler(h)
	return module.Module{Name: "programs-validation", Mount: func(r *mux.Router) {
		connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: endpoint})
	}, Endpoints: Endpoints}
}

func (*handler) DescribeProvider(context.Context, *connect.Request[scenariovalidationv1.DescribeProviderRequest]) (*connect.Response[scenariovalidationv1.DescribeProviderResponse], error) {
	return connect.NewResponse(&scenariovalidationv1.DescribeProviderResponse{Provider: "program-runtime", Phase: "programs", SpecVersion: "2.0.0", Contract: "scenario-validation/v1", Capabilities: &scenariovalidationv1.ProviderCapabilities{SupportsExecution: true, DeliveryMode: "inline", TargetKinds: []commonv1.ValidationTargetKind{commonv1.ValidationTargetKind_VALIDATION_TARGET_KIND_SCENARIO}}}), nil
}

type handler struct {
	scenariovalidationconnect.UnimplementedScenarioValidationServiceHandler
	repoRoot  string
	registry  *bindings.Registry
	runner    fixtureRunner
	portfolio portfolioReader
}

func (h *handler) ValidateScenario(ctx context.Context, req *connect.Request[scenariovalidationv1.ValidateScenarioRequest]) (*connect.Response[scenariovalidationv1.ValidateScenarioResponse], error) {
	scenario := req.Msg.GetScenario()
	if scenario == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("scenario is required"))
	}
	var diagnostics []any
	scenarioRoot := scenarioPath(h.repoRoot, scenario, req.Msg.GetPath())
	findings := validateScenarioAt(h.repoRoot, scenarioRoot, scenario, h.registry, req.Msg.GetIncludeExecution(), &diagnostics)
	// Historical portfolio debt is still a qualification finding, but cannot
	// suppress the fresh evidence needed to assess a repair. Only the current
	// static contract gates fixture execution.
	executable := len(findings) == 0
	findings = append(findings, h.portfolioFindings(ctx, scenario, &diagnostics)...)
	if executable && req.Msg.GetIncludeExecution() {
		findings = append(findings, h.executeFixtures(ctx, scenario, &diagnostics)...)
	}
	clean := len(findings) == 0
	level := "L1"
	if clean && req.Msg.GetIncludeExecution() {
		level = "L2"
	}
	if !clean {
		level = "L0"
	}
	assessmentValue, status, assessmentErr := validationAssessmentForFindings(h.repoRoot, scenario, findings, level, clean, req.Msg.GetIncludeExecution())
	if assessmentErr != nil {
		// Severity metadata is required to pass this provider phase. Preserve the
		// raw finding codes in the local assessment, fail closed, and explain why
		// normalized severity evidence could not be produced.
		diagnostics = append(diagnostics, map[string]any{"kind": "assessment_unavailable", "message": "provider finding severities could not be loaded"})
	}
	findingValues := make([]any, len(findings))
	for i, finding := range findings {
		findingValues[i] = finding
	}
	detail, _ := structpb.NewStruct(map[string]any{"findings": findingValues, "diagnostics": diagnostics, "include_execution": req.Msg.GetIncludeExecution()})
	native, _ := anypb.New(detail)
	return connect.NewResponse(&scenariovalidationv1.ValidateScenarioResponse{
		Scenario:              scenario,
		Status:                status,
		Assessment:            assessmentValue,
		NativeDetail:          native,
		Metrics:               executionMetrics(),
		FailureClassification: failureClassificationForStatus(status),
	}), nil
}

func failureClassificationForStatus(status scenariovalidationv1.ValidationStatus) string {
	switch status {
	case scenariovalidationv1.ValidationStatus_VALIDATION_STATUS_FAILED:
		return "test_failure"
	case scenariovalidationv1.ValidationStatus_VALIDATION_STATUS_ERROR:
		return "system"
	default:
		return ""
	}
}

func validationAssessmentForFindings(repoRoot, scenario string, codes []string, level string, clean, includeExecution bool) (*commonv1.MaturityAssessment, scenariovalidationv1.ValidationStatus, error) {
	status := scenariovalidationv1.ValidationStatus_VALIDATION_STATUS_ERROR
	levels := []*commonv1.LocalMaturityLevel{{Id: "L0", Name: "Program contract unavailable", StatusLabel: "Unavailable", NextUnlock: "Readable program declarations."}, {Id: "L1", Name: "Program contract inspectable", StatusLabel: "Foundation", NextUnlock: "Clear program validation findings."}, {Id: "L2", Name: "Program contract clean", StatusLabel: "Complete", CapabilitySummary: "Declared program contracts pass the requested static or execution checks."}}
	nextLevel := "L2"
	if clean && includeExecution {
		nextLevel = ""
	} else if !clean {
		nextLevel = "L1"
	}
	local := &commonv1.LocalMaturityAssessment{CurrentLevel: level, NextLevel: nextLevel, Clean: clean, BlockingFindingCodes: append([]string(nil), codes...), Levels: levels}
	fallback := &commonv1.MaturityAssessment{Scenario: scenario, Provider: "program-runtime", Phase: "programs", Version: "1.0.0", Local: local}
	spec, err := maturityassessment.LoadSpecFromScenario(filepath.Join(repoRoot, "scenarios", "program-runtime"))
	if err != nil {
		fallback.Presentation = maturityassessment.BuildPhasePresentation(fallback)
		return fallback, status, err
	}
	assessmentFindings := make([]maturityassessment.Finding, 0, len(codes))
	for _, code := range codes {
		assessmentFindings = append(assessmentFindings, maturityassessment.Finding{Code: code})
	}
	assessmentValue, err := maturityassessment.BuildProtoAssessment(maturityassessment.BuildInput{Scenario: scenario, Spec: *spec, Findings: assessmentFindings})
	if err != nil {
		fallback.Presentation = maturityassessment.BuildPhasePresentation(fallback)
		return fallback, status, err
	}
	// Keep provider-specific maturity semantics, while returning the same
	// normalized assessment whose severity counts determine phase status.
	assessmentValue.Local.CurrentLevel = local.CurrentLevel
	assessmentValue.Local.NextLevel = local.NextLevel
	assessmentValue.Local.Clean = local.Clean
	assessmentValue.Local.BlockingFindingCodes = local.BlockingFindingCodes
	assessmentValue.Local.Levels = local.Levels
	assessmentValue.Presentation = maturityassessment.BuildPhasePresentation(assessmentValue)
	return assessmentValue, maturityassessment.DeriveValidationStatus(assessmentValue), nil
}

func (h *handler) portfolioFindings(ctx context.Context, scenario string, details ...*[]any) []string {
	if h.portfolio == nil {
		return nil
	}
	index := contracts.NewIndex()
	if err := index.Load(h.repoRoot); err != nil {
		return nil
	}
	response, err := h.portfolio.PortfolioStats(ctx, &programsv1.PortfolioStatsRequest{WindowDays: 30, Scenario: scenario})
	if err != nil || response == nil {
		if len(details) > 0 && details[0] != nil {
			*details[0] = append(*details[0], map[string]any{"kind": "portfolio_unavailable", "message": "portfolio history could not be assessed"})
		}
		return []string{"programs.portfolio_unavailable"}
	}
	contractsForScenario := make([]contracts.Contract, 0)
	for _, contract := range index.List() {
		if contract.Scenario == scenario {
			contractsForScenario = append(contractsForScenario, contract)
		}
	}
	return portfolioFindings(contractsForScenario, response, details...)
}

func portfolioFindings(contractList []contracts.Contract, response *programsv1.PortfolioStatsResponse, details ...*[]any) []string {
	if response == nil {
		return nil
	}
	neverExecuted := make(map[string]struct{}, len(response.GetNeverExecuted()))
	for _, name := range response.GetNeverExecuted() {
		neverExecuted[name] = struct{}{}
	}
	rows := make(map[string]*programsv1.ProgramPortfolioRow, len(response.GetRows()))
	for _, row := range response.GetRows() {
		rows[row.GetName()] = row
	}
	findings := make([]string, 0)
	for _, contract := range contractList {
		if contract.SourceMissing {
			findings = append(findings, "programs.source_missing_for_contract")
		}
		if len(contract.Verbs) == 0 {
			findings = append(findings, "programs.verbs_absent")
		}
		if len(contract.Bindings) >= 2 {
			optional := false
			for _, binding := range contract.Bindings {
				optional = optional || binding.Optional
			}
			if !optional {
				findings = append(findings, "programs.no_optional_binding")
			}
		}
		liveFixture := false
		for _, fixture := range contract.Fixtures {
			liveFixture = liveFixture || len(fixture.Requires) > 0
		}
		if !liveFixture {
			findings = append(findings, "programs.no_live_fixture")
		}
		if row := rows[contract.ID]; row != nil && contract.WallMS > 0 && row.GetP95Millis() > contract.WallMS {
			findings = append(findings, "programs.budget_exceeded")
			if len(details) > 0 && details[0] != nil {
				*details[0] = append(*details[0], map[string]any{
					"kind": "budget_history", "program": contract.ID,
					"p95_millis": row.GetP95Millis(), "declared_wall_millis": contract.WallMS,
					"runs": row.GetRuns(), "window_start": response.GetWindowStart(), "window_end": response.GetWindowEnd(),
					"current_digest": contract.Digest, "latest_digest_drifted": row.GetDigestDrifted(),
					"message": "p95 covers runs for this program name across all digests in the window; it does not prove the current digest exceeded its budget",
				})
			}
		}
		if _, ok := neverExecuted[contract.ID]; ok {
			findings = append(findings, "programs.never_exercised")
		}
	}
	return uniqueStrings(findings)
}

// validateScenario is deliberately filesystem-first: a validation phase must
// grade the declarations that will be shipped, not a separate in-memory test
// fixture. It also uses the same binding registry and preflight analyzer as
// submitted programs, keeping the phase's definition of "callable" aligned
// with production execution.
func validateScenario(repoRoot, scenario string, registry *bindings.Registry, includeExecution bool, details ...*[]any) []string {
	return validateScenarioAt(repoRoot, filepath.Join(repoRoot, "scenarios", scenario), scenario, registry, includeExecution, details...)
}

func scenarioPath(repoRoot, scenario, explicitPath string) string {
	if explicitPath = strings.TrimSpace(explicitPath); explicitPath != "" {
		if filepath.IsAbs(explicitPath) {
			return filepath.Clean(explicitPath)
		}
		return filepath.Join(repoRoot, filepath.Clean(explicitPath))
	}
	return filepath.Join(repoRoot, "scenarios", scenario)
}

func validateScenarioAt(repoRoot, root, scenario string, registry *bindings.Registry, includeExecution bool, details ...*[]any) []string {
	if _, err := os.Stat(root); err != nil {
		return []string{"programs.scenario_missing"}
	}
	programRoot := filepath.Join(root, ".vrooli", "program-runtime")
	entries, err := os.ReadDir(programRoot)
	if err != nil {
		if os.IsNotExist(err) {
			// A scenario without declared programs is valid. Programs are earned by
			// repeated multi-operation workflows; absence is not a contract defect.
			return nil
		}
		return []string{"programs.programs_unreadable"}
	}
	if len(entries) == 0 {
		return nil
	}
	manifest, manifestErr := scenariomanifest.Load(filepath.Join(root, ".vrooli", "service.json"))
	declaredDependencies := map[string]struct{}{}
	if manifestErr == nil {
		for name, dependency := range manifest.Dependencies.Scenarios {
			if dependency.Enabled {
				declaredDependencies[normalizeScenarioName(name)] = struct{}{}
			}
		}
	}

	jsonFiles := map[string]string{}
	pyFiles := map[string]string{}
	for _, entry := range entries {
		if entry.IsDir() || entry.Name() == "note-kinds.json" || strings.HasSuffix(entry.Name(), ".output.schema.json") {
			continue
		}
		base := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		switch filepath.Ext(entry.Name()) {
		case ".json":
			jsonFiles[base] = filepath.Join(programRoot, entry.Name())
		case ".py":
			pyFiles[base] = filepath.Join(programRoot, entry.Name())
		}
	}
	findings := make([]string, 0)
	for base := range pyFiles {
		if _, ok := jsonFiles[base]; !ok {
			findings = append(findings, "programs.contract_missing")
		}
	}
	for base := range jsonFiles {
		if _, ok := pyFiles[base]; !ok {
			findings = append(findings, "programs.source_missing")
		}
	}

	index := contracts.NewIndex()
	if err := index.Load(repoRoot); err != nil {
		findings = append(findings, "programs.contract_index_unavailable")
	} else {
		for _, contract := range index.List() {
			if contract.Scenario != scenario || contract.ValidationError == "" {
				continue
			}
			findings = append(findings, "programs.contract_invalid")
		}
	}

	known := knownBindingNames(registry)
	bindingIDs := knownBindingIDs(registry)
	for base, contractPath := range jsonFiles {
		data, readErr := os.ReadFile(contractPath)
		if readErr != nil {
			continue
		}
		var contract struct {
			Bindings []struct {
				ID     string `json:"id"`
				Effect string `json:"effect"`
			} `json:"bindings"`
			Inputs map[string]struct {
				FreeText bool `json:"free_text"`
			} `json:"inputs"`
		}
		if json.Unmarshal(data, &contract) != nil {
			continue
		}
		declaredContract, hasDeclaredContract := index.Get(scenario, base)
		sourceKnown := append([]string(nil), known...)
		privateBindings := []*bindingsv1.Binding{}
		if registry != nil && hasDeclaredContract {
			privateBindings, _ = registry.ProgramPrivateBindings(context.Background(), declaredContract.ID, declaredContract.Digest, declaredContract.BindingIDs)
			for _, binding := range privateBindings {
				sourceKnown = append(sourceKnown, strings.ReplaceAll(binding.GetScenario(), "-", "_")+"."+strings.ReplaceAll(binding.GetGroup(), "-", "_")+"."+strings.ReplaceAll(strings.ReplaceAll(binding.GetCommand(), "-", "_"), "/", "."))
			}
		}
		for input, spec := range contract.Inputs {
			if spec.FreeText && len(details) > 0 && details[0] != nil {
				*details[0] = append(*details[0], map[string]any{
					"program": base, "input": input,
					"message": "free-text input is excluded from the default learning identity key; supply an explicit learn.task key when identity must distinguish it",
					"kind":    "learning_identity_warning",
				})
			}
		}
		for _, declared := range contract.Bindings {
			if _, ok := bindingIDs[declared.ID]; !ok && registry != nil {
				privateAllowed := false
				if hasDeclaredContract {
					_, privateAllowed = registry.ProgramPrivateBinding(declared.ID, declaredContract.ID, declaredContract.Digest)
				}
				if !privateAllowed {
					findings = append(findings, "programs.binding_missing")
				}
			}
		}
		sourcePath, ok := pyFiles[base]
		if !ok {
			continue
		}
		source, readErr := os.ReadFile(sourcePath)
		if readErr != nil {
			continue
		}
		if untypedLearningSchema(string(source)) && len(details) > 0 && details[0] != nil {
			*details[0] = append(*details[0], map[string]any{
				"program": base,
				"message": "learn.infer/learn.act uses an untyped string schema; provide a JSON Schema with explicit properties and types",
				"kind":    "learning_schema_warning",
			})
		}
		for _, diagnostic := range programsinternal.ResolveSource(string(source), sourceKnown, filepath.Join(repoRoot, "scenarios", "program-runtime", "kernel", "host", "analyze.py")) {
			if diagnostic.GetSeverity() == "error" {
				findings = append(findings, "programs.preflight_diagnostic")
				if len(details) > 0 && details[0] != nil {
					*details[0] = append(*details[0], map[string]any{"program": base, "line": diagnostic.GetLine(), "name": diagnostic.GetName(), "message": diagnostic.GetMessage()})
				}
				break
			}
		}
		if !hasEnvelopePrint(string(source)) {
			findings = append(findings, "programs.envelope_missing")
		}
		if hasDuplicatedHelper(string(source)) {
			findings = append(findings, "programs.duplicated_helper")
		}
		if registry != nil {
			declared := make(map[string]struct{}, len(contract.Bindings))
			for _, binding := range contract.Bindings {
				declared[binding.ID] = struct{}{}
			}
			for _, binding := range registry.List("", "") {
				if binding.GetEffect() == "read" || binding.GetId() == "" {
					continue
				}
				name := strings.ReplaceAll(binding.GetScenario(), "-", "_") + "." + strings.ReplaceAll(binding.GetGroup(), "-", "_") + "." + strings.ReplaceAll(strings.ReplaceAll(binding.GetCommand(), "-", "_"), "/", ".")
				if strings.Contains(string(source), name+"(") {
					if _, ok := declared[binding.GetId()]; !ok {
						findings = append(findings, "programs.write_undeclared")
						break
					}
				}
			}
		}
		findings = append(findings, programDependencyFindings(scenario, base, string(source), contract.Bindings, registry, declaredDependencies, declaredContract, details...)...)
		if hasDeclaredContract && index != nil {
			findings = append(findings, transitiveDependencyFindings(scenario, base, declaredContract, index.List(), registry, declaredDependencies, details...)...)
			findings = append(findings, transitiveBindingEffectFindings(base, declaredContract, index.List(), registry, details...)...)
		}
		if includeExecution && !hasFixtures(data) {
			findings = append(findings, "programs.fixture_missing")
		} else if includeExecution && !fixturesAreWellFormed(data) {
			findings = append(findings, "programs.fixture_malformed")
		}
	}
	return uniqueStrings(findings)
}

var (
	programLibraryTargetPattern  = regexp.MustCompile(`\blib\.([a-z0-9_]+)\.([a-z0-9_]+(?:\.[a-z0-9_]+)*)`)
	untypedLearningSchemaPattern = regexp.MustCompile(`learn\.(?:infer|act)\s*\([^)]*schema\s*=\s*["']str["']`)
)

func untypedLearningSchema(source string) bool {
	return untypedLearningSchemaPattern.MatchString(source)
}

func programDependencyFindings(scenario, program, source string, declaredBindings []struct {
	ID     string `json:"id"`
	Effect string `json:"effect"`
}, registry *bindings.Registry, declaredDependencies map[string]struct{}, contract contracts.Contract, details ...*[]any,
) []string {
	targets := make(map[string][]string)
	add := func(target, bindingOrCall string) {
		target = normalizeScenarioName(target)
		// The vrooli namespace is the control plane, not a scenario whose
		// service manifest can be declared as a scenario dependency.
		if target == "" || target == "vrooli" || target == normalizeScenarioName(scenario) || target == "program-runtime" {
			return
		}
		targets[target] = append(targets[target], bindingOrCall)
	}
	for _, declared := range declaredBindings {
		if registry != nil {
			binding, ok := registry.Binding(declared.ID)
			if !ok {
				binding, ok = registry.ProgramPrivateBinding(declared.ID, contract.ID, contract.Digest)
			}
			if ok {
				add(binding.GetScenario(), declared.ID)
			}
			continue
		}
		// A nil registry is used by filesystem-only validation tests. Binding IDs
		// are canonically prefixed by their owning scenario, so preserve useful
		// dependency coverage even when the live registry is unavailable.
		if prefix, _, ok := strings.Cut(declared.ID, "/"); ok {
			add(prefix, declared.ID)
		}
	}
	for _, match := range programLibraryTargetPattern.FindAllStringSubmatch(source, -1) {
		add(match[1], match[0])
	}
	if strings.Contains(source, "learn.") {
		add("vrooli-memory", "learn.*")
	}

	findings := make([]string, 0)
	for target, calls := range targets {
		if _, declared := declaredDependencies[target]; declared {
			continue
		}
		for _, bindingOrCall := range uniqueStrings(calls) {
			fix := fmt.Sprintf(`"%s": {"required": false, "startup_policy": "try_start", "purpose": "%s used by %s", "degraded_behavior": "<fill in>", "bundle_policy": "either"}`, target, bindingOrCall, program)
			message := fmt.Sprintf("%s: program %s binds %s on %s, which .vrooli/service.json does not declare; add dependencies.scenarios.%s with startup_policy try_start", scenario, program, bindingOrCall, target, target)
			findings = append(findings, "programs.dependency_undeclared")
			if len(details) > 0 && details[0] != nil {
				*details[0] = append(*details[0], map[string]any{
					"program":         program,
					"binding_or_call": bindingOrCall,
					"target_scenario": target,
					"fix":             fix,
					"message":         message,
					"kind":            "dependency",
				})
			}
		}
	}
	return findings
}

func normalizeScenarioName(name string) string {
	return strings.ReplaceAll(strings.TrimSpace(name), "_", "-")
}

func knownBindingIDs(registry *bindings.Registry) map[string]struct{} {
	result := map[string]struct{}{}
	if registry == nil {
		return result
	}
	for _, binding := range registry.List("", "") {
		result[binding.GetId()] = struct{}{}
	}
	return result
}

func knownBindingNames(registry *bindings.Registry) []string {
	// Declared execution injects inputs before running the source. Validation
	// analyzes the source alone, so include that declared-program local here;
	// ordinary submission preflight must still reject an unbound inputs name.
	names := append([]string{"inputs"}, programsinternal.RuntimeSurfaceNames()...)
	if registry == nil {
		return names
	}
	for _, binding := range registry.List("", "") {
		scenario := strings.ReplaceAll(binding.GetScenario(), "-", "_")
		group := strings.ReplaceAll(binding.GetGroup(), "-", "_")
		command := strings.ReplaceAll(strings.ReplaceAll(binding.GetCommand(), "-", "_"), "/", ".")
		if scenario != "" {
			names = append(names, scenario, scenario+"."+group+"."+command)
		}
	}
	return names
}

func hasEnvelopePrint(source string) bool {
	if strings.Contains(source, "program.report(") {
		return true
	}
	return strings.Contains(source, "print(") && strings.Contains(source, "status")
}

// hasDuplicatedHelper reports a local copy of the transport table the kernel
// now binds as `program.classify`. The copies were mandated verbatim until the
// helper existed; sixty-one programs carried one and eleven had drifted. A copy
// is now the drift the helper retired, so it is a finding rather than a style.
func hasDuplicatedHelper(source string) bool {
	return strings.Contains(source, "def classify_transport(")
}

func hasFixtures(data []byte) bool {
	var contract struct {
		Fixtures []json.RawMessage `json:"fixtures"`
	}
	return json.Unmarshal(data, &contract) == nil && len(contract.Fixtures) > 0
}

func fixturesAreWellFormed(data []byte) bool {
	var contract struct {
		Fixtures []struct {
			ID     string          `json:"id"`
			Inputs json.RawMessage `json:"inputs"`
			Expect json.RawMessage `json:"expect"`
		} `json:"fixtures"`
	}
	if json.Unmarshal(data, &contract) != nil || len(contract.Fixtures) == 0 {
		return false
	}
	for _, fixture := range contract.Fixtures {
		if strings.TrimSpace(fixture.ID) == "" || len(fixture.Expect) == 0 || len(fixture.Inputs) == 0 {
			return false
		}
	}
	return true
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func executionMetrics() *commonv1.ExecutionMetrics {
	now := time.Now()
	return &commonv1.ExecutionMetrics{StartedAt: timestamppb.New(now), CompletedAt: timestamppb.New(now)}
}

func (*handler) PreviewFix(context.Context, *connect.Request[scenariovalidationv1.FixRequest]) (*connect.Response[scenariovalidationv1.FixResponse], error) {
	return nil, connect.NewError(connect.CodeUnimplemented, fmt.Errorf("programs validation has no deterministic fixer"))
}

func (*handler) ApplyFix(context.Context, *connect.Request[scenariovalidationv1.FixRequest]) (*connect.Response[scenariovalidationv1.FixResponse], error) {
	return nil, connect.NewError(connect.CodeUnimplemented, fmt.Errorf("programs validation has no deterministic fixer"))
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "programs_validation_validate_scenario", Path: scenariovalidationconnect.ScenarioValidationServiceValidateScenarioProcedure, Method: "POST", Summary: "Validate program declarations and fixtures", Category: "validation"},
	{ID: "programs_validation_validate_target", Path: scenariovalidationconnect.ScenarioValidationServiceValidateTargetProcedure, Method: "POST", Summary: "Validate a program target", Category: "validation"},
	{ID: "programs_validation_describe_provider", Path: scenariovalidationconnect.ScenarioValidationServiceDescribeProviderProcedure, Method: "POST", Summary: "Describe the programs validation provider", Category: "validation"},
	{ID: "programs_validation_preview_fix", Path: scenariovalidationconnect.ScenarioValidationServicePreviewFixProcedure, Method: "POST", Summary: "Preview program validation fixes", Category: "validation"},
	{ID: "programs_validation_apply_fix", Path: scenariovalidationconnect.ScenarioValidationServiceApplyFixProcedure, Method: "POST", Summary: "Apply program validation fixes", Category: "validation"},
}

// Expectations are partial object assertions; status accepts a closed list of
// alternatives. Nested signals must be checked, not merely their presence.
func matchesExpectation(actual, expected any) bool {
	switch want := expected.(type) {
	case map[string]any:
		got, ok := actual.(map[string]any)
		if !ok {
			return false
		}
		for key, value := range want {
			if !matchesExpectation(got[key], value) {
				return false
			}
		}
		return true
	case []any:
		if got, ok := actual.([]any); ok {
			if len(got) != len(want) {
				return false
			}
			for i := range want {
				if !matchesExpectation(got[i], want[i]) {
					return false
				}
			}
			return true
		}
		for _, value := range want {
			if reflect.DeepEqual(actual, value) {
				return true
			}
		}
		return false
	default:
		return reflect.DeepEqual(actual, expected)
	}
}

func (h *handler) executeFixtures(ctx context.Context, scenario string, details ...*[]any) []string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	count := 0
	paths, err := filepath.Glob(filepath.Join(h.repoRoot, "scenarios", scenario, ".vrooli", "program-runtime", "*.json"))
	if err != nil {
		return []string{"programs.fixtures_unreadable"}
	}
	index := contracts.NewIndex()
	if err := index.Load(h.repoRoot); err != nil {
		return []string{"programs.contract_index_unavailable"}
	}
	findings := []string{}
	for _, path := range paths {
		if strings.HasSuffix(path, ".output.schema.json") {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			findings = append(findings, "programs.fixtures_unreadable")
			continue
		}
		var declaration struct {
			Name     string `json:"name"`
			Fixtures []struct {
				ID     string         `json:"id"`
				Inputs map[string]any `json:"inputs"`
				Expect map[string]any `json:"expect"`
			} `json:"fixtures"`
		}
		if json.Unmarshal(data, &declaration) != nil {
			findings = append(findings, "programs.fixture_malformed")
			continue
		}
		parts := strings.SplitN(declaration.Name, ".", 2)
		if len(parts) != 2 {
			continue
		}
		contract, ok := index.Get(parts[0], parts[1])
		if !ok {
			findings = append(findings, "programs.contract_missing")
			continue
		}
		for _, fixture := range declaration.Fixtures {
			count++
			if count > 128 || ctx.Err() != nil {
				return append(findings, "programs.fixture_execution_budget_exhausted")
			}
			prefix := "programs.fixture:" + declaration.Name + ":" + fixture.ID + ":"
			if h.runner == nil {
				findings = append(findings, prefix+"runner_unavailable")
				continue
			}
			input, err := structpb.NewStruct(fixture.Inputs)
			if err != nil {
				findings = append(findings, prefix+"invalid_input")
				continue
			}
			result, err := h.runner.RunDeclaredProgram(ctx, connect.NewRequest(&libraryv1.RunDeclaredProgramRequest{Name: declaration.Name, ExpectedDigest: contract.Digest, Inputs: input, Provenance: programsv1.Provenance_PROVENANCE_TEST}))
			if expected, ok := fixture.Expect["admission_error"].(string); ok {
				if expected != "invalid_argument" || err == nil || connect.CodeOf(err) != connect.CodeInvalidArgument {
					findings = append(findings, prefix+"admission_expectation_mismatch")
				}
				continue
			}
			if err != nil || result == nil || result.Msg == nil || !result.Msg.GetTerminal() || result.Msg.GetProgram().GetStatus() != programsv1.ProgramStatus_PROGRAM_STATUS_SUCCEEDED {
				findings = append(findings, prefix+"execution_unavailable")
				appendFixtureExecutionDiagnostic(details, declaration.Name, fixture.ID, result, err)
				continue
			}
			stdout := result.Msg.GetProgram().GetStdout()
			var envelope map[string]any
			if int64(len(stdout)) > contract.OutputBytes || json.Unmarshal([]byte(stdout), &envelope) != nil {
				findings = append(findings, prefix+"invalid_envelope")
				continue
			}
			if contract.OutputSchema != nil {
				if err := contract.OutputSchema.Validate(envelope); err != nil {
					findings = append(findings, prefix+"output_schema_mismatch")
					continue
				}
			}
			if !matchesExpectation(envelope, fixture.Expect) {
				findings = append(findings, prefix+"expectation_mismatch")
			}
		}
	}
	return findings
}

// appendFixtureExecutionDiagnostic exposes only bounded runtime classification.
// Fixture inputs, stdout, raw errors, and FailureDetail can contain secrets or
// private source context, so they are deliberately never copied into validation
// diagnostics.
func appendFixtureExecutionDiagnostic(details []*[]any, program, fixture string, result *connect.Response[libraryv1.RunDeclaredProgramResponse], runErr error) {
	if len(details) == 0 || details[0] == nil || len(*details[0]) >= 128 {
		return
	}
	diagnostic := map[string]any{
		"kind": "fixture_execution_unavailable", "program": program, "fixture": fixture,
		"failure_category": "runner_error", "status": "not_returned",
		"message": "fixture execution did not return a successful terminal program; inspect the runtime classification and repair the declared program or runtime prerequisite",
	}
	if runErr != nil {
		// Connect codes are a fixed protocol enum; err.Error() may contain input
		// values, provider output, or other private failure detail.
		diagnostic["connect_status"] = connect.CodeOf(runErr).String()
	} else if result == nil || result.Msg == nil {
		diagnostic["failure_category"] = "empty_response"
	} else if !result.Msg.GetTerminal() {
		diagnostic["failure_category"] = "execution_nonterminal"
		diagnostic["status"] = "nonterminal"
	} else if programResult := result.Msg.GetProgram(); programResult != nil {
		diagnostic["status"] = programResult.GetStatus().String()
		if cause := programResult.GetFailureCause(); cause != programsv1.FailureCause_FAILURE_CAUSE_UNSPECIFIED {
			diagnostic["cause"] = cause.String()
		}
		if programResult.GetStatus() == programsv1.ProgramStatus_PROGRAM_STATUS_SUCCEEDED {
			diagnostic["failure_category"] = "unexpected_program_result"
		} else if programResult.GetStatus() == programsv1.ProgramStatus_PROGRAM_STATUS_FAILED {
			diagnostic["failure_category"] = "program_failed"
		} else {
			diagnostic["failure_category"] = "program_status_unavailable"
		}
	} else {
		diagnostic["failure_category"] = "program_missing"
	}
	*details[0] = append(*details[0], diagnostic)
}
