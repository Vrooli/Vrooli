package execution

import (
	"context"
	"fmt"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"workflow-health/internal/artifacts"
	"workflow-health/internal/validation"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/workflows"
	"github.com/vrooli/cli-core/cliutil"
	basbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	basworkflows "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
)

type Service struct {
	Validator *validation.Engine
	Client    BrowserClient
	Seeds     SeedCoordinator
	Now       func() time.Time
}

func NewService(client BrowserClient) *Service {
	return &Service{
		Validator: validation.NewEngine(),
		Client:    client,
		Now:       func() time.Time { return time.Now().UTC() },
	}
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
	pinned := opts.Selector.ObserverDigest != ""
	if pinned && (opts.ElectronTarget != nil || opts.AllowFlowExecution || len(opts.InitialStore)+len(opts.InitialParams)+len(opts.Env) > 0) {
		return report, fmt.Errorf("reviewed browser cases require an isolated observer with no additional inputs")
	}
	if pinned || opts.Selector.CasesProvided || (opts.Selector.CasePaths != nil && opts.Selector.FlowPaths == nil) {
		paths, err := opts.Selector.Validate(static.Catalog)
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
	// Exclude statically refused assets from effect planning as well as
	// dispatch. They must never create a seed or divert a safe sibling.
	runnable, routed, seeded := false, false, false
	for _, asset := range selected {
		if staticRefusal(asset, static.Findings) != "" {
			continue
		}
		runnable = true
		routed = routed || opts.ElectronTarget != nil || asset.Safety.Mutating || asset.Safety.RequiresIsolation
		seeded = seeded || strings.TrimSpace(asset.Labels["seed"]) != ""
	}
	if !routed {
		opts.Isolation = nil
	}
	if runnable && s.Client == nil && !opts.DryRun {
		return report, fmt.Errorf("browser client is required when execution is enabled")
	}
	if seeded && opts.ElectronTarget != nil {
		return report, fmt.Errorf("seeded execution is not bound to a live local target")
	}
	if seeded && !opts.DryRun && s.Seeds == nil {
		return report, fmt.Errorf("workflow-health native seed owner is required for declared seeds")
	}
	var installedLeaseID string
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
			// Device Control, including explicitly routed observer workflows.
			proofErr := isolationProofError(report.Isolation, leaseID)
			if proofErr != "" {
				report.Isolation.Installed = false
				report.Isolation.InstallError = proofErr
				report.Findings = append(report.Findings, isolationFinding(report.Isolation.InstallError))
			} else {
				installedLeaseID = report.Isolation.LeaseID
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
			if installedLeaseID != "" {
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
			if seeded && installedLeaseID != "" {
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
				for _, asset := range selected {
					if staticRefusal(asset, static.Findings) != "" || strings.TrimSpace(asset.Labels["seed"]) == "" {
						continue
					}
					for _, key := range strings.Split(asset.Labels["seed_keys"], ",") {
						key = strings.TrimSpace(key)
						if key == "" {
							continue
						}
						if value, ok := seededLease.InitialParams()[key]; !ok || value == nil || value == "" {
							return report, fmt.Errorf("seed did not provide required parameter %q", key)
						}
					}
				}
				opts.InitialParams = params
			}

		}
	}
	// Resolve the target to an absolute path before it feeds workflow reads or
	// the Device Control ProjectRoot; Device Control resolves ProjectRoot against its own CWD, so a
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
		run := s.runAsset(executionCtx, writer, asset, targetDir, opts, installedLeaseID, isolationLease, scenario, static.Findings)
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

func isolationProofError(evidence IsolationEvidence, expected string) string {
	if !evidence.Installed {
		return "isolation coordinator did not report an installed routed test lease"
	}
	if strings.TrimSpace(evidence.LeaseID) == "" {
		return "isolation coordinator did not provide a lease identity"
	}
	if evidence.LeaseID != expected || strings.TrimSpace(expected) != expected {
		return "isolation coordinator returned a different lease than the requested execution"
	}
	return ""
}

func (s *Service) runAsset(ctx context.Context, writer *artifacts.Writer, asset workflows.WorkflowAsset, targetDir string, opts Options, installedLeaseID string, lease IsolationLease, runtimeScenario string, staticFindings []validation.Finding) (run WorkflowRun) {
	started := s.now()
	run = WorkflowRun{Asset: asset, StartedAt: started}
	var validationContext *ValidationContext
	defer func() {
		if run.CompletedAt.IsZero() {
			run.CompletedAt = s.now()
		}
		// Persist a per-workflow diagnostic even when Device Control rejects a request or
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
			Desktop:     validationContext,
		}
		if artifact, err := writer.WriteWorkflow(asset.ID, asset.Path, run.Timeline, latest); err == nil {
			run.Artifact = artifact
		} else {
			// A completed browser execution alone cannot substantiate a pass.
			// Preserve the original refusal or failure when both operations fail.
			run.Error = appendRunError(run.Error, "Workflow Health could not save workflow evidence. Check the owner's artifact storage.")
			if run.Success {
				run.Status = "failed"
				run.Success = false
			}
		}
	}()
	if heartbeatErr := isolationHealthError(lease); heartbeatErr != nil {
		run.Refused = true
		run.Status = "refused"
		run.Error = "isolation lease health failed: " + heartbeatErr.Error()
		return run
	}
	isolationInstalled := installedLeaseID != ""
	electronTarget, validationContext, electronErr := bindElectronValidation(asset, opts, isolationInstalled)
	if validationContext != nil && validationContext.IsolationLeaseID != installedLeaseID {
		electronErr = "Electron validation context uses another routed lease"
	}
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
	definition, err := readWorkflowDefinition(targetDir, asset)
	if err != nil {
		// A selected source must still match the validated catalog immediately
		// before dispatch, even when a sibling has already passed.
		run.Refused = true
		run.Status = "refused"
		run.Error = err.Error()
		return run
	}
	if len(definition.GetNodes()) == 0 {
		run.Refused = true
		run.Status = "refused"
		run.Error = "empty workflow has no verifiable actions"
		return run
	}
	workflows.BindInstanceNavigation(definition, runtimeScenario)
	if opts.DryRun {
		run.DryRun = true
		run.Success = true
		run.Status = "dry_run"
		return run
	}
	if validation, err := s.Client.ValidateResolved(ctx, definition); err != nil {
		run.Status = "failed"
		run.Error = fmt.Sprintf("browser validation request failed: %v", err)
		if browserUnavailable(err) {
			run.Status = "not_evaluated"
			run.NotEvaluated = true
		}
		return run
	} else if validation == nil {
		run.Status = "failed"
		run.Error = "Device Control returned no validation verdict"
		return run
	} else if !validation.Valid {
		run.Status = "failed"
		run.Error = summarizeValidationIssues(validation.Errors)
		return run
	}
	var routingAPI string
	if installedLeaseID != "" {
		// Validation can outlive an active lease. Never authorize a mutation
		// from the earlier acquisition alone.
		proof := lease.Evidence()
		routingAPI = proof.targetOrigin
		if reason := isolationProofError(proof, installedLeaseID); reason != "" {
			run.Refused, run.Status, run.Error = true, "refused", reason
			return run
		}
		if heartbeatErr := isolationHealthError(lease); heartbeatErr != nil {
			run.Refused, run.Status, run.Error = true, "refused", "isolation lease health failed: "+heartbeatErr.Error()
			return run
		}
	}
	result, err := s.Client.ExecuteAdhoc(ctx, ExecuteRequest{
		Definition:  definition,
		Name:        asset.Name,
		Description: asset.Description,
		Parameters: Parameters{
			ProjectRoot:      filepath.Join(targetDir, "bas"),
			InitialParams:    opts.InitialParams,
			InitialStore:     opts.InitialStore,
			Env:              opts.Env,
			RoutingLeaseID:   installedLeaseID,
			RoutingAPIOrigin: routingAPI,
			RoutingScenario:  runtimeScenario,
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
		if browserUnavailable(err) {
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
	if result == nil {
		run.Status = "failed"
		run.Error = "Device Control returned no execution receipt"
		return run
	}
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
		if timeline, err := s.Client.Timeline(ctx, result.ExecutionID); err == nil {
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
				run.Error = appendRunError(run.Error, "console observation could not be evaluated because the Device Control timeline was unavailable")
			}
			if collectNetwork {
				run.Success = false
				run.Status = "failed"
				run.Error = appendRunError(run.Error, "network observation could not be evaluated because the Device Control timeline was unavailable")
			}
		}
	}
	if run.Success {
		if err := workflows.CheckCompletion(definition, run.ExecutionID, run.Timeline); err != nil {
			run.Success = false
			run.Status = "failed"
			run.Error = "Device Control completion evidence is incomplete: " + err.Error()
		}
	}
	return run
}

func workflowLabelEnabled(definition *basworkflows.WorkflowDefinitionV2, label string) bool {
	return strings.EqualFold(strings.TrimSpace(definition.GetMetadata().GetLabels()[label]), "true")
}

func browserUnavailable(err error) bool {
	code := connect.CodeOf(err)
	return code == connect.CodeUnavailable || code == connect.CodeDeadlineExceeded
}

// bindElectronValidation makes the validation-cell identity concrete for one
// catalog asset. A suite may select several existing browser cases, but each Device Control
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
	if validation.ArtifactDigest != target.ArtifactDigest {
		return nil, nil, "Electron target and validation context artifact digests do not match"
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

// Validate is shared by initial acceptance and worker dispatch. A review
// binds to the exact inspected sources. ReadSource subsequently checks that
// no individual definition changed between this scan and execution.
func (s AssetSelector) Validate(catalog *workflows.ScenarioWorkflowCatalog) ([]string, error) {
	if s.ObserverDigest != "" {
		if !s.CasesProvided || s.FlowPaths != nil {
			return nil, fmt.Errorf("observer review requires an explicit case selection")
		}
		digest, err := workflows.ObserverSelectionDigest(catalog, s.CasePaths)
		if err != nil {
			return nil, err
		}
		if digest != s.ObserverDigest {
			return nil, fmt.Errorf("observer selection changed since review")
		}
	}
	return ValidateCaseSelection(catalog, s.CasePaths)
}

// ValidateCaseSelection checks the entire request before Device Control, artifact or lease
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
		if opts.Selector.FlowPaths != nil && len(caseSet) == 0 {
			continue
		}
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

func staticRefusal(asset workflows.WorkflowAsset, staticFindings []validation.Finding) string {
	for _, finding := range staticFindings {
		if finding.Severity != validation.SeverityError || finding.FilePath != asset.Path || (finding.AssetID != "" && finding.AssetID != asset.ID) {
			continue
		}
		switch finding.Code {
		case validation.CodeObserverContentUnsafe:
			return "observer workflow has a static safety error and cannot execute"
		case validation.CodeSchemaInvalid, validation.CodeExecutionModeInvalid, validation.CodeSubflowUnresolved, validation.CodeMutatingSafety, validation.CodeSeedMissing:
			return finding.Description
		}
	}
	if asset.ParseError != "" {
		return "workflow JSON did not parse; static validation must pass before execution"
	}
	return ""
}

func refusalReason(asset workflows.WorkflowAsset, isolationInstalled bool, staticFindings []validation.Finding) string {
	if reason := staticRefusal(asset, staticFindings); reason != "" {
		return reason
	}
	// A seed declaration is an execution dependency even for a read-only
	// observer. Failure to acquire it must never fall through to primary reads.
	if strings.TrimSpace(asset.Labels["seed"]) != "" && !isolationInstalled {
		return "seeded workflow execution requires a proven seed lease"
	}
	if !asset.Safety.Mutating {
		if asset.ExecutionMode != "observer" {
			return "workflow requires a known execution mode"
		}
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

func readWorkflowDefinition(scenarioDir string, asset workflows.WorkflowAsset) (*basworkflows.WorkflowDefinitionV2, error) {
	data, err := asset.ReadSource(scenarioDir, 0)
	if err != nil {
		return nil, fmt.Errorf("read workflow %s: %w", asset.Path, err)
	}
	resolved, err := workflows.DecodeDefinitionJSON(data)
	if err != nil {
		return nil, fmt.Errorf("resolve workflow %s: %w", asset.Path, err)
	}
	return resolved, nil
}

func summarizeValidationIssues(issues []ValidationIssue) string {
	if len(issues) == 0 {
		return "browser validation failed"
	}
	parts := make([]string, 0, len(issues))
	for _, issue := range issues {
		parts = append(parts, strings.TrimSpace(firstNonEmpty(issue.Code, issue.Message)))
	}
	return "browser validation failed: " + strings.Join(parts, "; ")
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
		return "Inspect browser validation, execution output, and workflow artifacts."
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
