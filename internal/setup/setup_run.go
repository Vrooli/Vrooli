package setup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/vrooli/vrooli/internal/config"
	"github.com/vrooli/vrooli/internal/hostreq"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/projectstate"
	setupassets "github.com/vrooli/vrooli/internal/setup/assets"
	"github.com/vrooli/vrooli/internal/setupprivilege"
)

func RunSetupWithOptions(root, home string, opts Options, stdout, stderr io.Writer) error {
	return newSetupService(defaultSetupDeps(root)).RunSetupWithOptions(root, home, opts, stdout, stderr)
}

func (s *setupService) RunSetupWithOptions(root, home string, opts Options, stdout, stderr io.Writer) (err error) {
	if opts.Context == nil {
		opts.Context = context.Background()
	}
	if err := applyProfile(&opts); err != nil {
		return err
	}
	if opts.Subcommand == "account" {
		return s.runSetupAccount(root, home, opts, stdout)
	}
	// Merge persisted Windows PATH updates so status/inspection and install
	// decisions see tools installed outside this shell. No-op on POSIX.
	hostreqkit.RefreshProcessPath()
	if opts.Subcommand == "profiles" {
		return renderSetupProfiles(opts, stdout)
	}
	if onlyLooks := opts.DryRun || opts.Subcommand == "status" || opts.Subcommand == "explain"; !onlyLooks {
		// Under sudo some steps leave files behind that belong to root, such as an
		// unpacked toolchain. Setup gives them back however it ends: the person's
		// own programs have to write there next.
		defer func() {
			if _, reclaimErr := config.ReconcileVrooliOwnership(); reclaimErr != nil {
				fmt.Fprintf(stderr, "Some files in Vrooli's folder still belong to the administrator: %v\n", reclaimErr)
			}
		}()
	}
	if opts.Subcommand == "broker" {
		return s.runSetupBroker(root, opts, stdout, stderr)
	}
	if opts.Subcommand == "scenario" {
		return s.runScenarioHostSetup(root, home, opts, stdout, stderr)
	}
	if opts.Selection == nil && strings.TrimSpace(opts.SelectionB64) != "" {
		selection, decodeErr := DecodeSelectionB64(opts.SelectionB64)
		if decodeErr != nil {
			return decodeErr
		}
		opts.Selection = selection
	}
	if opts.Selection != nil {
		if selectionErr := ValidateSelectionContract(opts.Selection); selectionErr != nil {
			return selectionErr
		}
		// Explicit argv selectors remain available for the target's complete
		// closure projection and are not silently overwritten.
		if strings.TrimSpace(opts.Scenarios) == "" {
			opts.Scenarios = strings.Join(opts.Selection.GetScenarios(), ",")
			if opts.Scenarios == "" {
				opts.Scenarios = setupNone
			}
		}
		if strings.TrimSpace(opts.Resources) == "" {
			opts.Resources = strings.Join(opts.Selection.GetOptionalResources(), ",")
			if opts.Resources == "" {
				opts.Resources = setupNone
			}
		}
	}
	if strings.TrimSpace(opts.Resources) == "" {
		defaultResources, selectionErr := defaultSetupResourceSelection(opts.Context, root, home)
		if selectionErr != nil {
			return fmt.Errorf("resolve default setup resources: %w", selectionErr)
		}
		opts.resolvedResources = &defaultResources
		opts.Resources = strings.Join(defaultResources.names, ",")
		if opts.Resources == "" {
			opts.Resources = setupNone
		}
	}
	var terminalReport hostreqkit.Report
	var terminalReportErr error
	var degradedResources []string
	var onboardingResult *OnboardingResult
	var readinessVerdict *SetupReadiness
	statePath := ""
	if locator, locatorErr := projectstate.NewLocator(home, root); locatorErr == nil {
		statePath = locator.ActiveSetupPath()
	}
	progress := newProgressCoordinator(progressWriter(stderr, stdout), progressOptions{DryRun: opts.DryRun, StatePath: statePath})
	defer func() {
		// Every terminal path carries the verdict, including a dry run and an
		// early return. Computing it only on the happy path would leave the
		// most common inspection without the one fact it exists to report.
		if readinessVerdict == nil && err == nil {
			verdict := verifySetupReadinessForOptions(root, home, terminalReport, terminalReportErr, opts)
			readinessVerdict = &verdict
		}
		result := finalizeSetupResultConfiguration(setupTerminalResult(progress.CurrentPhase(), terminalReport, err, degradedResources), home, root, err, readinessVerdict)
		result.Onboarding = onboardingResult
		if writeErr := writeSetupResult(opts.ResultPath, result); writeErr != nil && err == nil {
			err = writeErr
		}
	}()
	if err := opts.Context.Err(); err != nil {
		return err
	}
	switch opts.Subcommand {
	case "status":
		return s.runSetupStatus(root, home, opts, stdout)
	case "explain":
		return s.runSetupExplain(root, home, opts, stdout)
	}
	progress.Start()
	// Evaluate the named return value when setup exits. Passing err directly to
	// defer would capture its initial nil value, causing a failed setup (for
	// example, an incomplete ownership migration) to render as "Complete".
	defer func() { progress.Finish(err) }()
	flow := setupFlow{service: s, root: root, home: home, opts: opts, stdout: stdout, stderr: stderr, progress: progress}
	if err := flow.prepareProject(); err != nil {
		return err
	}
	resolved, err := flow.resolveRequirements()
	if err != nil {
		return err
	}
	closer, _ := resolved.ensure.SetupPrivilegeSession.(interface{ Close() error })
	if closer != nil {
		defer func() { err = errors.Join(err, closer.Close()) }()
	}
	report, stop, err := flow.applyRequirements(&resolved)
	terminalReport = report
	resolved.report = report
	if err != nil || stop {
		return err
	}
	completion, err := flow.completeSetup(resolved)
	degradedResources = completion.degradedResources
	onboardingResult = completion.onboardingResult
	readinessVerdict = completion.readinessVerdict
	return err
}

func (s *setupService) runScenarioHostSetup(root, home string, opts Options, stdout, stderr io.Writer) (resultErr error) {
	if err := opts.Context.Err(); err != nil {
		return err
	}
	name := strings.TrimSpace(opts.ScenarioName)
	if name == "" {
		return fmt.Errorf("setup scenario requires a scenario name")
	}
	resolution, err := s.deps.resolveHostRequirements(root, home, hostreq.ResolveOptions{
		ExcludeRoot: true, Environment: EnvironmentMinimal, When: "setup", Resources: setupNone,
		Scenarios: name, Platform: hostreqspec.CurrentPlatform(),
	})
	if err != nil {
		return fmt.Errorf("resolve host requirements for scenario %q: %w", name, err)
	}
	if len(resolution.Tools)+len(resolution.Safeguards) == 0 {
		return fmt.Errorf("scenario %q declares no setup host requirements", name)
	}
	assetPlan, assetPlanPath, hasAssetPlan, err := setupassets.LoadScenarioPlan(root, name)
	if err != nil {
		return err
	}
	var assetBaseline setupassets.Inspection
	opts.Environment, opts.Resources, opts.Scenarios = EnvironmentMinimal, setupNone, name
	ensure := hostreqkit.EnsureOptions{
		Context: opts.Context, Environment: EnvironmentMinimal, SudoMode: opts.SudoMode, DryRun: opts.DryRun,
		AutoInstall: true, IncludeOptional: opts.IncludeOptional, Stdout: stdout, Stderr: stderr,
	}
	if opts.DryRun {
		_, _ = fmt.Fprintf(stdout, "[INFO]    Previewing only scenario %q host requirements; no project bootstrap or unrelated requirements are included.\n", name)
	} else {
		_, _ = fmt.Fprintf(stdout, "[INFO]    Applying only scenario %q host requirements.\n", name)
	}
	if hasAssetPlan {
		// The scenario-owned asset plan pins the host tool package list too.
		// Inspect it before any package apply so changed declarations fail closed.
		previewOptions := ensure
		previewOptions.DryRun = true
		preview, previewErr := s.deps.ensureRequirements(previewOptions, resolution)
		previewRender := opts
		previewRender.DryRun = true
		renderSetupRequirementResult(stdout, previewRender, preview)
		if previewErr != nil {
			return fmt.Errorf("preview A2 host tools: %w", previewErr)
		}
		if err := setupassets.ValidateToolPreview(assetPlan, preview); err != nil {
			return err
		}
		inspect := s.deps.inspectSetupAssetPlan
		if inspect == nil {
			inspect = setupassets.Inspect
		}
		assetPreview, inspectErr := inspect(opts.Context, root, assetPlan, assetPlanPath)
		if inspectErr != nil {
			return inspectErr
		}
		assetBaseline = assetPreview
		inspectionBytes, _ := json.MarshalIndent(assetPreview, "", "  ")
		_, _ = fmt.Fprintf(stdout, "[INFO]    Scenario asset plan (review only):\n%s\n", inspectionBytes)
		if len(assetPreview.Stops) > 0 {
			return fmt.Errorf("asset plan stop condition: %s", strings.Join(assetPreview.Stops, "; "))
		}
		if err := setupassets.ValidateInitialHeadroom(assetPlan, assetPreview); err != nil {
			return err
		}
		if opts.DryRun {
			_, _ = fmt.Fprintln(stdout, "[INFO]    Dry-run complete; no host changes or image downloads were made.")
			return nil
		}
	}
	var ownedSession setupPrivilegeSession
	if ensure.SetupPrivilegeSession == nil && shouldCreateSetupPrivilegeSession(opts.SudoMode, s.deps.elevationFacts()) {
		executable, executableErr := s.deps.osExecutable()
		if executableErr != nil {
			return fmt.Errorf("resolve executable for scenario setup privilege session: %w", executableErr)
		}
		flow := setupFlow{service: s, opts: opts, stdout: stdout, stderr: stderr}
		ownedSession = flow.newSetupPrivilegeSession(executable)
		ensure.SetupPrivilegeSession = ownedSession
		defer func() { resultErr = errors.Join(resultErr, ownedSession.Close()) }()
	}
	report, err := s.deps.ensureRequirements(ensure, resolution)
	renderSetupRequirementResult(stdout, opts, report)
	if err != nil {
		return fmt.Errorf("apply host requirements for scenario %q: %w", name, err)
	}
	if hasAssetPlan {
		// The first capacity snapshot is intentionally taken before package
		// installation; asset apply compares that baseline with live capacity
		// again after packages and verified staging have consumed disk.
		apply := s.deps.applySetupAssetPlan
		if apply == nil {
			apply = setupassets.ApplyScenarioPlanWithSession
		}
		assetSession, _ := ensure.SetupPrivilegeSession.(setupprivilege.A2AssetCommitSession)
		if err := apply(opts.Context, root, name, opts.SudoMode, assetBaseline, stdout, stderr, assetSession); err != nil {
			return fmt.Errorf("apply declared scenario assets: %w", err)
		}
	}
	if opts.DryRun {
		_, _ = fmt.Fprintln(stdout, "[INFO]    Dry-run complete; no host changes were made.")
	}
	return nil
}
