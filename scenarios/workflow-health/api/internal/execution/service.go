package execution

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"workflow-health/internal/artifacts"
	"workflow-health/internal/validation"
	"workflow-health/internal/workflows"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliutil"
	basbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
)

type Service struct {
	Validator *validation.Engine
	Client    BASClient
	Seeds     SeedCoordinator
	Now       func() time.Time
}

func NewService(client BASClient) *Service {
	return &Service{
		Validator: validation.NewEngine(),
		Client:    client,
		Seeds:     NewSeedIsolation(),
		Now:       func() time.Time { return time.Now().UTC() },
	}
}

// TargetLocalSessionTokenFileEnv names the explicit validation-only binding
// used when an observer workflow targets a personal_local API. The file is
// owned by the runtime that launched the target and is never sent to BAS as a
// control-plane credential.
const TargetLocalSessionTokenFileEnv = "WORKFLOW_HEALTH_TARGET_LOCAL_SESSION_TOKEN_FILE"

func targetLocalSessionHeader(getenv func(string) string, readFile func(string) ([]byte, error)) (string, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	if readFile == nil {
		readFile = os.ReadFile
	}
	path := strings.TrimSpace(getenv(TargetLocalSessionTokenFileEnv))
	if path == "" {
		return "", nil
	}
	token, err := readFile(path)
	if err != nil {
		return "", fmt.Errorf("read target local session token file %q: %w", path, err)
	}
	value := strings.TrimSpace(string(token))
	if value == "" {
		return "", fmt.Errorf("target local session token file %q is empty", path)
	}
	return "LocalSession " + value, nil
}

func addTargetAuthHeader(headers map[string]string, authorization string) (map[string]string, error) {
	if strings.TrimSpace(authorization) == "" {
		return headers, nil
	}
	if headers == nil {
		headers = make(map[string]string)
	}
	for key, value := range headers {
		if strings.EqualFold(strings.TrimSpace(key), "Authorization") && strings.TrimSpace(value) != "" {
			return nil, fmt.Errorf("target Authorization header is already supplied; use %s as the sole target credential source", TargetLocalSessionTokenFileEnv)
		}
	}
	headers["Authorization"] = authorization
	return headers, nil
}

func (s *Service) RunScenario(ctx context.Context, scenario, path string, opts Options) (report Report, err error) {
	if s == nil {
		return Report{}, fmt.Errorf("execution service is nil")
	}
	validator := s.Validator
	if validator == nil {
		validator = validation.NewEngine()
	}
	static, err := validator.ValidateScenario(ctx, scenario, path)
	if err != nil {
		return Report{}, err
	}
	report = Report{
		Scenario:  static.Scenario,
		TargetDir: static.TargetPath,
		Static:    static,
		Catalog:   static.Catalog,
		Findings:  append([]validation.Finding(nil), static.Findings...),
	}
	if strings.TrimSpace(scenario) != "" {
		if _, target, variant, parseErr := cliutil.SplitAddress(scenario); parseErr != nil {
			return report, parseErr
		} else if variant != "" && target != static.Scenario {
			return report, fmt.Errorf("runtime instance %q does not match catalog scenario %q", scenario, static.Scenario)
		}
	}
	if opts.Selector.CasesProvided || (opts.Selector.CasePaths != nil && opts.Selector.FlowPaths == nil) {
		paths, err := ValidateCaseSelection(static.Catalog, opts.Selector.CasePaths)
		if err != nil {
			return report, err
		}
		opts.Selector.CasesProvided = true
		opts.Selector.CasePaths = paths
	}
	selected := selectAssets(static.Catalog, opts)
	report.Summary.Selected = len(selected)
	if !opts.IncludeExecution {
		report.Summary.Skipped = len(selected)
		return report, nil
	}
	// Observer workflows are explicitly read-only against the currently
	// running target. Do not divert them into an empty routed test pool: that
	// would make an existing target record appear missing and would violate the
	// execution mode declared by the workflow registry. Mutating, explicitly
	// routed, and Electron-bound executions still require provider-owned
	// isolation below.
	if !assetsRequireIsolation(selected, opts.ElectronTarget != nil) {
		opts.Isolation = nil
	}
	if s.Client == nil && !opts.DryRun {
		return report, fmt.Errorf("BAS client is required when execution is enabled")
	}
	if opts.IncludeExecution && !opts.DryRun {
		authorization, err := targetLocalSessionHeader(nil, nil)
		if err != nil {
			return report, fmt.Errorf("target authentication configuration: %w", err)
		}
		opts.ExtraHeaders, err = addTargetAuthHeader(opts.ExtraHeaders, authorization)
		if err != nil {
			return report, err
		}
	}
	seeded := false
	for _, asset := range selected {
		if strings.TrimSpace(asset.Labels["seed"]) != "" {
			seeded = true
		}
	}
	if seeded && opts.ElectronTarget != nil {
		return report, fmt.Errorf("seeded execution is not bound to a live local target")
	}
	if seeded && !opts.DryRun && s.Seeds == nil {
		return report, fmt.Errorf("Test Genie seed coordinator is required for declared seeds")
	}
	isolationInstalled := false
	executionCtx := ctx
	var isolationLease IsolationLease
	if (opts.Isolation != nil || seeded) && !opts.DryRun {
		leaseID := firstNonEmpty(opts.IsolationLeaseID, opts.RunID, fmt.Sprintf("workflow-health-%d", s.now().UnixNano()))
		var lease IsolationLease
		var err error
		if seeded {
			lease, err = s.Seeds.AcquireSeed(ctx, scenario, static.TargetPath, leaseID)
		} else {
			lease, err = opts.Isolation.Acquire(ctx, scenario, leaseID)
		}
		if err != nil {
			report.Isolation.InstallError = err.Error()
			report.Findings = append(report.Findings, isolationFinding("routed test isolation was not installed: "+err.Error()))
		} else if lease == nil {
			report.Isolation.InstallError = "isolation coordinator returned no lease"
			report.Findings = append(report.Findings, isolationFinding(report.Isolation.InstallError))
		} else {
			isolationLease = lease
			report.Isolation = lease.Evidence()
			// An acquired coordinator object is not itself proof of routed
			// isolation. Require both its installed state and a stable lease
			// identity before allowing any asset that requires isolation to reach
			// BAS, including explicitly routed observer workflows.
			proofErr := isolationProofError(report.Isolation)
			if proofErr != "" {
				report.Isolation.Installed = false
				report.Isolation.InstallError = proofErr
				report.Findings = append(report.Findings, isolationFinding(report.Isolation.InstallError))
			} else {
				isolationInstalled = true
			}
			runCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			if health, ok := lease.(leaseHealth); ok {
				go func() {
					select {
					case <-health.Done():
						cancel()
					case <-runCtx.Done():
					}
				}()
			}
			if isolationInstalled {
				if opts.ExtraHeaders == nil {
					opts.ExtraHeaders = map[string]string{}
				}
				opts.ExtraHeaders["X-Vrooli-Test-Mode"] = "1"
				opts.ExtraHeaders["X-Vrooli-Test-Lease-ID"] = report.Isolation.LeaseID
				executionCtx = runCtx
			}
			defer func() {
				installError := report.Isolation.InstallError
				report.Isolation = lease.Close(context.Background())
				if proofErr != "" {
					report.Isolation.Installed = false
					report.Isolation.InstallError = installError
				}
				if heartbeatErr := isolationHealthError(lease); heartbeatErr != nil {
					report.Isolation.HeartbeatError = heartbeatErr.Error()
					report.Findings = append(report.Findings, isolationFinding("routed test isolation heartbeat failed: "+heartbeatErr.Error()))
				}
				if report.Isolation.ClearError != "" {
					report.Findings = append(report.Findings, isolationFinding("routed test isolation cleanup failed: "+report.Isolation.ClearError))
				}
				if report.Isolation.Leaked() {
					report.Findings = append(report.Findings, isolationFinding("routed test isolation leaked primary storage requests or writes"))
				}
				validation.SortFindings(report.Findings)
			}()
			if seeded && isolationInstalled {
				seededLease, ok := lease.(SeedLease)
				if !ok {
					return report, fmt.Errorf("seed coordinator returned no seed values contract")
				}
				params := make(map[string]any, len(opts.InitialParams)+len(seededLease.InitialParams()))
				for key, value := range opts.InitialParams {
					params[key] = value
				}
				for key, value := range seededLease.InitialParams() {
					if _, exists := params[key]; exists {
						return report, fmt.Errorf("explicit input conflicts with seed-owned parameter %q", key)
					}
					params[key] = value
				}
				opts.InitialParams = params
			}

		}
	}
	// Resolve the target to an absolute path before it feeds workflow reads or
	// the BAS ProjectRoot; BAS resolves ProjectRoot against its own CWD, so a
	// relative value there loads the wrong selector manifest.
	targetDir, err := filepath.Abs(static.TargetPath)
	if err != nil {
		return Report{}, fmt.Errorf("resolve target path %q: %w", static.TargetPath, err)
	}
	writer := artifacts.NewWriter(targetDir, firstNonEmpty(opts.RunID, fmt.Sprintf("workflow-health-%d", s.now().Unix())))
	for _, asset := range selected {
		if executionCtx.Err() != nil {
			break
		}
		run := s.runAsset(executionCtx, writer, asset, targetDir, opts, isolationInstalled, isolationLease, scenario, static.Findings)
		report.Runs = append(report.Runs, run)
		switch {
		case run.Refused:
			report.Summary.Refused++
			report.Findings = append(report.Findings, executionFinding(validation.CodeExecutionRefused, run))
		case run.Skipped:
			report.Summary.Skipped++
		case run.NotEvaluated:
			report.Summary.NotEvaluated++
		case run.Success:
			report.Summary.Executed++
			report.Summary.Passed++
		default:
			report.Summary.Executed++
			report.Summary.Failed++
			report.Findings = append(report.Findings, executionFinding(validation.CodeExecutionFailed, run))
		}
	}
	validation.SortFindings(report.Findings)
	return report, nil
}

func assetsRequireIsolation(assets []workflows.WorkflowAsset, electronBound bool) bool {
	if electronBound {
		return true
	}
	for _, asset := range assets {
		if asset.Safety.Mutating || asset.Safety.RequiresIsolation {
			return true
		}
	}
	return false
}

func isolationFinding(description string) validation.Finding {
	return validation.Finding{
		Code:        validation.CodeExecutionRefused,
		Severity:    validation.SeverityError,
		Title:       "Routed test isolation unavailable",
		Description: description,
		Remediation: "Wire database.RoutedDB, test-mode middleware, and devrouting file roots on the target scenario.",
	}
}

type leaseHealth interface {
	Done() <-chan struct{}
	Err() error
}

func isolationHealthError(lease IsolationLease) error {
	if health, ok := lease.(leaseHealth); ok {
		return health.Err()
	}
	return nil
}

func isolationProofError(evidence IsolationEvidence) string {
	if !evidence.Installed {
		return "isolation coordinator did not report an installed routed test lease"
	}
	if strings.TrimSpace(evidence.LeaseID) == "" {
		return "isolation coordinator did not provide a lease identity"
	}
	return ""
}

func (s *Service) runAsset(ctx context.Context, writer *artifacts.Writer, asset workflows.WorkflowAsset, targetDir string, opts Options, isolationInstalled bool, lease IsolationLease, runtimeScenario string, staticFindings []validation.Finding) (run WorkflowRun) {
	started := s.now()
	run = WorkflowRun{Asset: asset, StartedAt: started}
	defer func() {
		if run.CompletedAt.IsZero() {
			run.CompletedAt = s.now()
		}
		// Persist a per-workflow diagnostic even when BAS rejects a request or
		// its execution-status lookup fails. Previously those early returns
		// discarded the only actionable error and left the durable provider with
		// a generic aggregate finding.
		if writer == nil || run.Artifact.Latest != "" {
			return
		}
		latest := artifacts.WorkflowLatest{
			RunID:       opts.RunID,
			AssetID:     asset.ID,
			AssetPath:   asset.Path,
			ExecutionID: run.ExecutionID,
			Status:      run.Status,
			Success:     run.Success,
			Error:       run.Error,
			StartedAt:   run.StartedAt,
			CompletedAt: run.CompletedAt,
			DurationMs:  run.CompletedAt.Sub(run.StartedAt).Milliseconds(),
			Summary:     artifacts.Counts(run.Timeline),
		}
		if artifact, err := writer.WriteWorkflow(asset.ID, asset.Path, run.Timeline, latest); err == nil {
			run.Artifact = artifact
		}
	}()
	if heartbeatErr := isolationHealthError(lease); heartbeatErr != nil {
		run.Refused = true
		run.Status = "refused"
		run.Error = "isolation lease health failed: " + heartbeatErr.Error()
		return run
	}
	electronTarget, validationContext, electronErr := bindElectronValidation(asset, opts, isolationInstalled)
	if electronErr != "" {
		run.Refused = true
		run.Status = "refused"
		run.Error = electronErr
		return run
	}
	if reason := refusalReason(asset, isolationInstalled, staticFindings); reason != "" {
		run.Refused = true
		run.Status = "refused"
		run.Error = reason
		return run
	}
	definition, err := readWorkflowDefinition(filepath.Join(targetDir, asset.Path))
	if err != nil {
		run.Skipped = true
		run.Status = "skipped"
		run.Error = err.Error()
		return run
	}
	bindInstanceNavigation(definition, runtimeScenario)
	if opts.DryRun {
		run.DryRun = true
		run.Success = true
		run.Status = "dry_run"
		return run
	}
	if validation, err := s.Client.ValidateResolved(ctx, definition); err != nil {
		run.Status = "failed"
		run.Error = fmt.Sprintf("BAS validation request failed: %v", err)
		if basUnavailable(err) {
			run.Status = "not_evaluated"
			run.NotEvaluated = true
		}
		return run
	} else if validation != nil && !validation.Valid {
		run.Status = "failed"
		run.Error = summarizeValidationIssues(validation.Errors)
		return run
	}
	result, err := s.Client.ExecuteAdhoc(ctx, ExecuteRequest{
		Definition:  definition,
		Name:        asset.Name,
		Description: asset.Description,
		Parameters: Parameters{
			ProjectRoot:   filepath.Join(targetDir, "bas"),
			InitialParams: opts.InitialParams,
			InitialStore:  opts.InitialStore,
			Env:           opts.Env,
			ExtraHeaders:  opts.ExtraHeaders,
		},
		Options: ExecuteOptions{
			CollectConsole:    opts.CollectConsole || workflowLabelEnabled(definition, "capture_console"),
			CollectNetwork:    opts.CollectNetwork || workflowLabelEnabled(definition, "capture_network"),
			CollectDOM:        opts.CollectDOM || workflowLabelEnabled(definition, "capture_dom"),
			RequiresVideo:     opts.RequiresVideo,
			RequiresTrace:     opts.RequiresTrace,
			RequiresHAR:       opts.RequiresHAR,
			ElectronTarget:    electronTarget,
			ValidationContext: validationContext,
		},
	})
	if result != nil {
		run.ExecutionID = result.ExecutionID
	}
	if err != nil {
		run.Status = "failed"
		if heartbeatErr := isolationHealthError(lease); heartbeatErr != nil {
			run.Error = "isolation lease health failed: " + heartbeatErr.Error()
		} else {
			run.Error = err.Error()
		}
		if basUnavailable(err) {
			run.Status = "not_evaluated"
			run.NotEvaluated = true
		}
		return run
	}
	if heartbeatErr := isolationHealthError(lease); heartbeatErr != nil {
		run.Status = "failed"
		run.Error = "isolation lease health failed: " + heartbeatErr.Error()
		return run
	}
	run.ExecutionID = result.ExecutionID
	run.Status = strings.ToLower(strings.TrimPrefix(result.Status.String(), "EXECUTION_STATUS_"))
	run.Success = result.Status == basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED && strings.TrimSpace(result.Error) == ""
	run.Error = strings.TrimSpace(result.Error)
	if run.Status == "" || run.Status == "unspecified" {
		if run.Success {
			run.Status = "completed"
		} else {
			run.Status = "failed"
		}
	}
	if result.ExecutionID != "" {
		collectConsole := opts.CollectConsole || workflowLabelEnabled(definition, "capture_console")
		collectNetwork := opts.CollectNetwork || workflowLabelEnabled(definition, "capture_network")
		if timeline, err := s.Client.Timeline(ctx, result.ExecutionID, opts.ExtraHeaders); err == nil {
			run.Timeline = timeline
			if collectConsole {
				if finding := consoleCaptureFinding(timeline); finding != "" {
					run.Success = false
					run.Status = "failed"
					run.Error = appendRunError(run.Error, finding)
				}
			}
			if collectNetwork {
				if finding := networkCaptureFinding(timeline); finding != "" {
					run.Success = false
					run.Status = "failed"
					run.Error = appendRunError(run.Error, finding)
				}
			}
		} else {
			if collectConsole {
				run.Success = false
				run.Status = "failed"
				run.Error = appendRunError(run.Error, "console observation could not be evaluated because the BAS timeline was unavailable")
			}
			if collectNetwork {
				run.Success = false
				run.Status = "failed"
				run.Error = appendRunError(run.Error, "network observation could not be evaluated because the BAS timeline was unavailable")
			}
		}
	}
	return run
}

func workflowLabelEnabled(definition map[string]any, label string) bool {
	metadata, ok := definition["metadata"].(map[string]any)
	if !ok {
		return false
	}
	labels, ok := metadata["labels"].(map[string]any)
	if !ok {
		return false
	}
	value, ok := labels[label].(string)
	return ok && strings.EqualFold(strings.TrimSpace(value), "true")
}

func basUnavailable(err error) bool {
	code := connect.CodeOf(err)
	return code == connect.CodeUnavailable || code == connect.CodeDeadlineExceeded
}

// bindElectronValidation makes the validation-cell identity concrete for one
// catalog asset. A suite may select several existing BAS cases, but each BAS
// execution must be independently attributable to its workflow and lease.
func bindElectronValidation(asset workflows.WorkflowAsset, opts Options, isolationInstalled bool) (*ElectronTarget, *ValidationContext, string) {
	if opts.ElectronTarget == nil {
		return nil, nil, ""
	}
	if !isolationInstalled {
		return nil, nil, "Electron workflow execution requires workflow-health-proven routed test isolation"
	}
	if opts.ValidationContext == nil || strings.TrimSpace(opts.ValidationContext.IsolationLeaseID) == "" {
		return nil, nil, "Electron workflow execution requires a lease-bound validation context"
	}
	target := *opts.ElectronTarget
	validation := *opts.ValidationContext
	if strings.TrimSpace(target.TargetID) == "" || strings.TrimSpace(target.CDPEndpoint) == "" || strings.TrimSpace(target.RendererID) == "" || strings.TrimSpace(target.ScenarioName) == "" || strings.TrimSpace(target.ArtifactDigest) == "" || strings.TrimSpace(target.ContextID) == "" || strings.TrimSpace(target.CDPTransport) == "" {
		return nil, nil, "Electron workflow execution requires complete target identity, CDP endpoint, renderer identity, artifact, context, and transport"
	}
	if strings.TrimSpace(validation.ContextID) == "" || strings.TrimSpace(validation.ScenarioName) == "" || strings.TrimSpace(validation.ArtifactDigest) == "" || strings.TrimSpace(validation.TargetID) == "" || strings.TrimSpace(validation.ProfileID) == "" {
		return nil, nil, "Electron workflow execution requires complete validation-cell identity"
	}
	if validation.TargetID != "" && validation.TargetID != target.TargetID {
		return nil, nil, "Electron target and validation context target identity do not match"
	}
	if validation.ContextID != "" && target.ContextID != "" && validation.ContextID != target.ContextID {
		return nil, nil, "Electron target and validation context IDs do not match"
	}
	// Durable desktop bindings historically carried the path when no catalog
	// UUID was available. Normalize that provider-owned alias to the selected
	// asset ID before enforcing identity, while still rejecting arbitrary IDs.
	if validation.WorkflowID == "" || validation.WorkflowID == asset.Path {
		validation.WorkflowID = asset.ID
	} else if validation.WorkflowID != asset.ID {
		return nil, nil, fmt.Sprintf("validation context workflow %q does not match selected asset %q", validation.WorkflowID, asset.ID)
	}
	if validation.ScenarioName != "" && target.ScenarioName != "" && validation.ScenarioName != target.ScenarioName {
		return nil, nil, "Electron target and validation context scenario identities do not match"
	}
	return &target, &validation, ""
}

// NormalizeCasePaths freezes a canonical set without consulting or changing
// any runtime. A present empty selection must never fall back to the suite.
func NormalizeCasePaths(values []string) ([]string, error) {
	if len(values) == 0 {
		return nil, fmt.Errorf("browser case selection must not be empty")
	}
	set := make(map[string]struct{}, len(values))
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value == "" || strings.ContainsAny(value, "\\:\x00") || path.IsAbs(value) {
			return nil, fmt.Errorf("invalid browser case path %q", raw)
		}
		for _, part := range strings.Split(value, "/") {
			if part == ".." {
				return nil, fmt.Errorf("unsafe browser case path %q", raw)
			}
		}
		value = path.Clean(value)
		if value == "." || !strings.HasPrefix(value, "bas/cases/") || !strings.HasSuffix(value, ".json") {
			return nil, fmt.Errorf("invalid browser case path %q", raw)
		}
		set[value] = struct{}{}
	}
	out := make([]string, 0, len(set))
	for value := range set {
		out = append(out, value)
	}
	sort.Strings(out)
	return out, nil
}

// ValidateCaseSelection checks the entire request before BAS, artifact or lease
// effects. A mixed known/unknown request never partially executes.
func ValidateCaseSelection(catalog *workflows.ScenarioWorkflowCatalog, values []string) ([]string, error) {
	paths, err := NormalizeCasePaths(values)
	if err != nil {
		return nil, err
	}
	known := map[string]bool{}
	if catalog != nil {
		for _, asset := range catalog.Cases {
			known[asset.Path] = true
		}
	}
	for _, value := range paths {
		if !known[value] {
			return nil, fmt.Errorf("browser case %q is not in the registered catalog", value)
		}
	}
	return paths, nil
}

func selectAssets(catalog *workflows.ScenarioWorkflowCatalog, opts Options) []workflows.WorkflowAsset {
	if catalog == nil {
		return nil
	}
	caseSet := stringSet(opts.Selector.CasePaths)
	flowSet := stringSet(opts.Selector.FlowPaths)
	var out []workflows.WorkflowAsset
	for _, c := range catalog.Cases {
		if len(caseSet) > 0 {
			if _, ok := caseSet[c.Path]; !ok {
				continue
			}
		}
		out = append(out, c.WorkflowAsset)
	}
	if !opts.Selector.CasesProvided && (opts.AllowFlowExecution || len(flowSet) > 0) {
		for _, f := range catalog.Flows {
			if len(flowSet) > 0 {
				if _, ok := flowSet[f.Path]; !ok {
					continue
				}
			} else if !opts.AllowFlowExecution {
				continue
			}
			out = append(out, f.WorkflowAsset)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

func refusalReason(asset workflows.WorkflowAsset, isolationInstalled bool, staticFindings []validation.Finding) string {
	// A seed declaration is an execution dependency even for a read-only
	// observer. Failure to acquire it must never fall through to primary reads.
	if strings.TrimSpace(asset.Labels["seed"]) != "" && !isolationInstalled {
		return "seeded workflow execution requires a proven seed lease"
	}
	for _, finding := range staticFindings {
		if finding.Code == validation.CodeObserverContentUnsafe && finding.Severity == validation.SeverityError && finding.FilePath == asset.Path && (finding.AssetID == "" || finding.AssetID == asset.ID) {
			return "observer workflow has a static safety error and cannot execute"
		}
	}
	if asset.ParseError != "" {
		return "workflow JSON did not parse; static validation must pass before execution"
	}
	if !asset.Safety.Mutating {
		if asset.Safety.RequiresIsolation && !isolationInstalled {
			return "workflow execution requires proven routed test isolation"
		}
		return ""
	}
	if !asset.Safety.RequiresConfirmation {
		return "mutating or destructive workflow execution requires metadata.labels.requires_confirmation=true"
	}
	if !asset.Safety.RequiresIsolation {
		return "mutating or destructive workflow execution requires metadata.labels.routed_isolation=true"
	}
	if !isolationInstalled {
		return "mutating workflow execution requires proven routed test isolation"
	}
	return ""
}

func readWorkflowDefinition(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read workflow %s: %w", filepath.ToSlash(path), err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parse workflow %s: %w", filepath.ToSlash(path), err)
	}
	resolved, err := workflows.ResolveBASDocument(doc)
	if err != nil {
		return nil, fmt.Errorf("resolve BAS workflow %s: %w", filepath.ToSlash(path), err)
	}
	return resolved.Definition, nil
}

// Bind only routes authored for this catalog to the same explicit instance
// that owns the routed lease. The loaded definition is request-local; no case
// source, assertion, cross-scenario route or explicit URL is rewritten.
func bindInstanceNavigation(definition map[string]any, runtimeScenario string) {
	_, scenario, variant, err := cliutil.SplitAddress(runtimeScenario)
	if err != nil || variant == "" {
		return
	}
	nodes, _ := definition["nodes"].([]any)
	for _, value := range nodes {
		node, _ := value.(map[string]any)
		action, _ := node["action"].(map[string]any)
		navigate, _ := action["navigate"].(map[string]any)
		name, _ := navigate["scenario"].(string)
		url, _ := navigate["url"].(string)
		if strings.TrimSpace(url) == "" && (name == scenario || name == "@scenario/self") {
			navigate["scenario"] = strings.TrimSpace(runtimeScenario)
		}
	}
}

func summarizeValidationIssues(issues []ValidationIssue) string {
	if len(issues) == 0 {
		return "BAS validation failed"
	}
	parts := make([]string, 0, len(issues))
	for _, issue := range issues {
		parts = append(parts, strings.TrimSpace(firstNonEmpty(issue.Code, issue.Message)))
	}
	return "BAS validation failed: " + strings.Join(parts, "; ")
}

func stringSet(values []string) map[string]struct{} {
	if len(values) == 0 {
		return nil
	}
	out := make(map[string]struct{}, len(values))
	for _, v := range values {
		if v = strings.TrimSpace(filepath.ToSlash(v)); v != "" {
			out[v] = struct{}{}
		}
	}
	return out
}

func executionFinding(code string, run WorkflowRun) validation.Finding {
	description := strings.TrimSpace(run.Error)
	if description == "" {
		description = "Workflow execution did not complete successfully."
	}
	return validation.Finding{
		Code:        code,
		Severity:    validation.SeverityError,
		Title:       executionTitle(code),
		Description: description,
		FilePath:    run.Asset.Path,
		AssetID:     run.Asset.ID,
		Remediation: executionRemediation(code),
	}
}

func executionTitle(code string) string {
	switch code {
	case validation.CodeExecutionRefused:
		return "Workflow execution refused"
	case validation.CodeExecutionFailed:
		return "Workflow execution failed"
	default:
		return code
	}
}

func executionRemediation(code string) string {
	switch code {
	case validation.CodeExecutionRefused:
		return "Confirm mutating execution only after routed isolation proof is present."
	case validation.CodeExecutionFailed:
		return "Inspect BAS validation, execution output, and workflow artifacts."
	default:
		return "Inspect and repair the workflow asset."
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func (s *Service) now() time.Time {
	if s != nil && s.Now != nil {
		return s.Now()
	}
	return time.Now().UTC()
}
