package setup

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/vrooli/vrooli/internal/hostreq"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/privilegebroker"
	"github.com/vrooli/vrooli/internal/projectstate"
	"github.com/vrooli/vrooli/internal/scenario"
	setupassets "github.com/vrooli/vrooli/internal/setup/assets"
	"github.com/vrooli/vrooli/internal/setupprivilege"
)

type setupFlow struct {
	service  *setupService
	root     string
	home     string
	opts     Options
	stdout   io.Writer
	stderr   io.Writer
	progress *progressCoordinator
}

type resolvedSetup struct {
	requirements hostreq.Resolution
	executable   string
	ensure       hostreqkit.EnsureOptions
	report       hostreqkit.Report
	brokerStatus *privilegebroker.SetupStatus
	assetPlans   []scenarioAssetPlan
}

type scenarioAssetPlan struct {
	name     string
	baseline setupassets.Inspection
}

type setupCompletion struct {
	degradedResources []string
	onboardingResult  *OnboardingResult
	readinessVerdict  *SetupReadiness
}

func (f setupFlow) prepareProject() error {
	if err := f.opts.Context.Err(); err != nil {
		return err
	}
	f.progress.StartPhase(PhaseValidation)
	if err := f.service.deps.currentHost().ValidateSetup(); err != nil {
		return err
	}
	f.progress.CompletePhase()
	f.progress.StartPhase(PhaseProject)
	if _, err := f.service.deps.loadProject(f.root); err != nil {
		return err
	}
	f.progress.CompletePhase()
	if f.opts.DryRun {
		return f.provisionWaylandCompanion(resolvedSetup{})
	}
	f.progress.StartPhase(PhaseFilesystem)
	if err := ensureProjectFilesystemWithRecovery(f.opts.Context, f.root, f.home); err != nil {
		return err
	}
	locator, err := projectstate.NewLocator(f.home, f.root)
	if err != nil {
		return err
	}
	if err := runOwnershipMigration(f.opts.Context, locator, f.stdout, f.stderr); err != nil {
		return err
	}
	f.progress.CompletePhase()
	return nil
}

func (f setupFlow) resolveRequirements() (resolvedSetup, error) {
	if err := f.opts.Context.Err(); err != nil {
		return resolvedSetup{}, err
	}
	f.progress.StartPhase(PhaseResolution)
	requirements, err := f.service.deps.resolveHostRequirements(f.root, f.home, hostreq.ResolveOptions{Environment: f.opts.Environment, When: "setup", Resources: f.opts.Resources, Scenarios: f.opts.Scenarios, Platform: hostreqspec.CurrentPlatform()})
	if err != nil {
		return resolvedSetup{}, err
	}
	if err := f.opts.Context.Err(); err != nil {
		return resolvedSetup{}, err
	}
	f.progress.CompletePhase()
	requirements = bootstrapAwareRequirements(requirements, f.opts.bootstrapTools())
	if f.opts.BootstrapOnly {
		requirements = bootstrapOnlyRequirements(requirements)
	}
	executable, err := f.service.deps.osExecutable()
	if err != nil {
		return resolvedSetup{}, fmt.Errorf("resolve executable for onboarding apply grant: %w", err)
	}
	if !f.opts.BootstrapOnly && onboardingApplyGrantRequired(f.opts) {
		requirements = addOnboardingApplyPrivilegeRequirement(requirements, executable)
	}
	ensure := hostreqkit.EnsureOptions{Context: f.opts.Context, Environment: f.opts.Environment, SudoMode: f.opts.SudoMode, DryRun: f.opts.DryRun, AutoInstall: true, IncludeOptional: f.opts.IncludeOptional, MaintenanceWindow: f.opts.MaintenanceWindow, Stdout: f.stdout, Stderr: f.stderr, OnOperation: f.progress.Operation}
	assetPlans, err := f.planScenarioAssets(requirements, ensure)
	if err != nil {
		return resolvedSetup{}, err
	}
	if shouldCreateSetupPrivilegeSession(f.opts.SudoMode, f.service.deps.elevationFacts()) {
		ensure.SetupPrivilegeSession = f.newSetupPrivilegeSession(executable)
	}
	return resolvedSetup{requirements: requirements, executable: executable, ensure: ensure, assetPlans: assetPlans}, nil
}

// resolveInspectionRequirements resolves the host requirements for a read-only
// setup inspection (status/explain). It applies the same profile expansion and
// bootstrap-tool policy as the apply flow without mutating anything.
func (s *setupService) resolveInspectionRequirements(root, home string, opts Options, phase string) (hostreq.Resolution, error) {
	requirements, err := s.deps.resolveHostRequirements(root, home, hostreq.ResolveOptions{
		Environment: opts.Environment,
		When:        phase,
		Resources:   opts.Resources,
		Scenarios:   opts.Scenarios,
		Platform:    hostreqspec.CurrentPlatform(),
	})
	if err != nil {
		return hostreq.Resolution{}, err
	}
	if phase != "setup" {
		return requirements, nil
	}
	requirements = bootstrapAwareRequirements(requirements, opts.bootstrapTools())
	if opts.BootstrapOnly {
		return bootstrapOnlyRequirements(requirements), nil
	}
	if onboardingApplyGrantRequired(opts) {
		if executable, executableErr := s.deps.osExecutable(); executableErr == nil {
			requirements = addOnboardingApplyPrivilegeRequirement(requirements, executable)
		}
	}
	return requirements, nil
}

func (f setupFlow) newSetupPrivilegeSession(executable string) setupPrivilegeSession {
	if create := f.service.deps.newSetupPrivilegeSession; create != nil {
		return create(f.opts.Context, executable, f.stdout, f.stderr)
	}
	return setupprivilege.NewSession(f.opts.Context, executable, f.stdout, f.stderr)
}

// planScenarioAssets inspects signed asset plans declared by the selected
// scenarios before setup mutates the host. Generic setup leaves unselected
// scenarios untouched; a selected scenario's host tools and assets therefore
// converge through the same setup invocation.
func (f setupFlow) planScenarioAssets(requirements hostreq.Resolution, ensure hostreqkit.EnsureOptions) ([]scenarioAssetPlan, error) {
	selector := strings.TrimSpace(f.opts.Scenarios)
	if selector == "" || strings.EqualFold(selector, setupNone) {
		return nil, nil
	}
	var names []string
	if strings.EqualFold(selector, "all") {
		report, err := scenario.DiscoverReport(f.root, scenario.SandboxEnv{})
		if err != nil {
			return nil, fmt.Errorf("discover selected scenarios for setup assets: %w", err)
		}
		for _, item := range report.Items {
			names = append(names, item.Slug)
		}
	} else {
		for _, name := range strings.Split(selector, ",") {
			if name = strings.TrimSpace(name); name != "" {
				names = append(names, name)
			}
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	type candidate struct {
		name string
		plan setupassets.Plan
		path string
	}
	candidates := make([]candidate, 0, 1)
	for _, name := range names {
		plan, path, found, err := setupassets.LoadScenarioPlan(f.root, name)
		if err != nil {
			return nil, err
		}
		if !found {
			continue
		}
		if len(candidates) > 0 {
			return nil, fmt.Errorf("selected scenarios declare multiple setup asset plans; select one asset-owning scenario per setup invocation")
		}
		candidates = append(candidates, candidate{name: name, plan: plan, path: path})
	}
	if len(candidates) == 0 {
		return nil, nil
	}
	previewOptions := ensure
	previewOptions.DryRun = true
	preview, err := f.service.deps.ensureRequirements(previewOptions, requirements)
	if err != nil {
		return nil, fmt.Errorf("preview selected scenario host tools for asset plans: %w", err)
	}
	plans := make([]scenarioAssetPlan, 0, len(candidates))
	for _, candidate := range candidates {
		if err := setupassets.ValidateToolPreview(candidate.plan, preview); err != nil {
			return nil, err
		}
		inspect := f.service.deps.inspectSetupAssetPlan
		if inspect == nil {
			inspect = setupassets.Inspect
		}
		inspection, err := inspect(f.opts.Context, f.root, candidate.plan, candidate.path)
		if err != nil {
			return nil, err
		}
		inspectionJSON, _ := json.MarshalIndent(inspection, "", "  ")
		_, _ = fmt.Fprintf(f.stdout, "[INFO]    Scenario asset plan for %s (review only):\n%s\n", candidate.name, inspectionJSON)
		if len(inspection.Stops) > 0 {
			return nil, fmt.Errorf("asset plan stop condition for scenario %s: %s", candidate.name, strings.Join(inspection.Stops, "; "))
		}
		if err := setupassets.ValidateInitialHeadroom(candidate.plan, inspection); err != nil {
			return nil, err
		}
		plans = append(plans, scenarioAssetPlan{name: candidate.name, baseline: inspection})
	}
	return plans, nil
}

func shouldCreateSetupPrivilegeSession(sudoMode string, elevation hostreqkit.ElevationFacts) bool {
	return strings.EqualFold(strings.TrimSpace(sudoMode), "ask") &&
		elevation.Platform == string(hostreqspec.PlatformLinux) && !elevation.Elevated
}

func (f setupFlow) applyRequirements(resolved *resolvedSetup) (hostreqkit.Report, bool, error) {
	if !f.opts.DryRun {
		f.progress.StartPhase(PhaseBootstrap)
		bootstrapTools := f.opts.bootstrapTools()
		toolList := strings.Join(bootstrapTools, ", ")
		f.progress.Operation("Checking bootstrap tools (" + toolList + ")")
		_, _ = fmt.Fprintf(f.stdout, "[INFO]    Checking bootstrap tools (%s)...\n", toolList)
		if err := f.service.deps.ensureBootstrapTools(f.home, resolved.ensure, bootstrapTools); err != nil {
			return hostreqkit.Report{}, false, err
		}
		if err := f.opts.Context.Err(); err != nil {
			return hostreqkit.Report{}, false, err
		}
		f.progress.CompletePhase()
		// The remote deployment owner uses the privilege broker to apply the
		// remaining host requirements. Install it as soon as the native CLI is
		// available so a first setup cannot deadlock behind a later safeguard
		// that needs source or services delivered by the deployment itself.
		brokerOptions := f.opts
		if session, ok := resolved.ensure.SetupPrivilegeSession.(privilegebroker.SetupPrivilegeSession); ok {
			brokerOptions.setupPrivilegeSession = session
		}
		status, err := f.service.deps.installPrivilegeBroker(f.opts.Context, resolved.executable, brokerOptions, f.stdout, f.stderr)
		if err != nil {
			return hostreqkit.Report{}, false, fmt.Errorf("install privilege broker before host requirements: %w", err)
		}
		resolved.brokerStatus = &status
	}
	f.progress.StartPhase(PhaseRequirements)
	f.progress.Operation("Applying selected host requirements")
	_, _ = fmt.Fprintln(f.stdout, "[INFO]    Applying selected host requirements...")
	report, err := f.service.deps.ensureRequirements(resolved.ensure, resolved.requirements)
	renderSetupRequirementResult(f.stdout, f.opts, report)
	if err != nil && !f.opts.DryRun {
		return report, false, err
	}
	f.progress.CompletePhase()
	if f.opts.DryRun {
		_, _ = fmt.Fprintln(f.stdout, "[INFO]    Dry-run mode skips git configuration, resource installation, and setup completion markers")
		return report, true, nil
	}
	return report, false, nil
}
