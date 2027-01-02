package setup

import (
	"fmt"
	"io"
	"strings"

	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/lifecycle"
	"github.com/vrooli/vrooli/internal/onboardinghandoff"
	"github.com/vrooli/vrooli/internal/operatorcapability"
	"github.com/vrooli/vrooli/internal/privilegebroker"
	"github.com/vrooli/vrooli/internal/projectstate"
	setupassets "github.com/vrooli/vrooli/internal/setup/assets"
	"github.com/vrooli/vrooli/internal/setupprivilege"
)

func (f setupFlow) completeSetup(resolved resolvedSetup) (setupCompletion, error) {
	var completion setupCompletion
	if err := f.opts.Context.Err(); err != nil {
		return completion, err
	}
	if f.opts.BootstrapOnly {
		_, _ = fmt.Fprintln(f.stdout, "[INFO]    Bootstrap-only setup applied host requirements; native CLI finalization is still required")
		return completion, nil
	}
	if err := f.applyAssetPlans(resolved); err != nil {
		return completion, err
	}
	f.progress.StartPhase(PhaseGeneratedPackages)
	if f.opts.skipGeneratedPackages() {
		f.progress.Operation("Skipping repository generated packages for this profile")
		_, _ = fmt.Fprintln(f.stdout, "[INFO]    Skipping repository package generation (profile="+f.opts.Profile+")")
	} else {
		f.progress.Operation("Generating repository packages")
		_, _ = fmt.Fprintln(f.stdout, "[INFO]    Generating repository packages needed by the control plane...")
		if err := f.provisionSetupPackages(); err != nil {
			return completion, fmt.Errorf("provision generated packages: %w", err)
		}
	}
	f.progress.CompletePhase()
	if err := f.configureCredentialsAndReportBroker(resolved.brokerStatus); err != nil {
		return completion, err
	}
	degraded, err := f.reconcileResourcesAndCLI()
	if err != nil {
		return completion, err
	}
	completion.degradedResources = degraded
	onboarding, err := f.finalizeInstall(resolved)
	if err != nil {
		return completion, err
	}
	completion.onboardingResult = onboarding
	verdict := verifySetupReadinessForOptions(f.root, f.home, resolved.report, nil, f.opts)
	completion.readinessVerdict = &verdict
	f.progress.CompletePhase()
	f.progress.StartPhase(PhaseCompletion)
	if len(degraded) > 0 {
		_, _ = fmt.Fprintf(f.stdout, "[WARN]    Setup completed with degraded optional resources: %s\n", strings.Join(degraded, ", "))
	}
	renderSetupReadinessVerdict(f.stdout, verdict, configurationAlreadyComplete(f.home, f.root))
	f.progress.CompletePhase()
	return completion, nil
}

func (f setupFlow) provisionSetupPackages() error {
	// A joined server can run the control plane without building any UI.
	// Keep the full project preflight for development and selected workloads.
	scenarios := strings.TrimSpace(f.opts.Scenarios)
	if f.opts.Environment == EnvironmentProduction && f.opts.Onboarding == onboardinghandoff.ModeNone &&
		(scenarios == "" || scenarios == setupNone) {
		return lifecycle.ProvisionControlPlanePackages(f.root, f.home, f.stdout, f.stdout)
	}
	return lifecycle.ProvisionGeneratedPackages(f.root, f.home, f.stdout, f.stdout)
}

func (f setupFlow) applyAssetPlans(resolved resolvedSetup) error {
	for _, plan := range resolved.assetPlans {
		apply := f.service.deps.applySetupAssetPlan
		if apply == nil {
			apply = setupassets.ApplyScenarioPlanWithSession
		}
		session, _ := resolved.ensure.SetupPrivilegeSession.(setupprivilege.A2AssetCommitSession)
		if err := apply(f.opts.Context, f.root, plan.name, f.opts.SudoMode, plan.baseline, f.stdout, f.stderr, session); err != nil {
			return fmt.Errorf("apply declared assets for scenario %s: %w", plan.name, err)
		}
	}
	return nil
}

func (f setupFlow) configureCredentialsAndReportBroker(brokerStatus *privilegebroker.SetupStatus) error {
	f.progress.StartPhase(PhaseCredentials)
	f.progress.Operation("Configuring the credential backend")
	_, _ = fmt.Fprintln(f.stdout, "[INFO]    Configuring the credential backend...")
	passphrase := ""
	if f.opts.CredentialPassphraseStdin {
		var err error
		passphrase, err = readCredentialPassphraseStdin()
		if err != nil {
			return err
		}
	}
	// Setup is the only one who asks, and nobody has to be there while it runs.
	// So it takes back what an earlier setup asked, and then leaves only
	// questions it can't go on without. Everything else keeps its careful
	// default and is set with `vrooli capability`.
	if err := operatorcapability.Replace(nil); err != nil {
		return fmt.Errorf("take back the questions of an earlier setup: %w", err)
	}
	if err := f.service.deps.configureCredentialBackend(f.opts.Context, f.stdout, f.stderr, passphrase); err != nil {
		return err
	}
	f.progress.CompletePhase()
	f.progress.StartPhase(PhaseCredentialCapabilities)
	if f.opts.skipScenarioCLIs() {
		f.progress.Operation("Skipping scenario CLI setup for this profile")
		_, _ = fmt.Fprintln(f.stdout, "[INFO]    Skipping scenario CLI preparation for this profile")
	} else {
		f.progress.Operation("Preparing the Scenario Authenticator setup owner")
		_, _ = fmt.Fprintln(f.stdout, "[INFO]    Preparing the Scenario Authenticator setup owner...")
		manager, err := f.service.deps.newCLIInstallManager(f.root, f.home)
		if err != nil {
			return err
		}
		if err := manager.EnsureScenarioCLI("scenario-authenticator"); err != nil {
			return fmt.Errorf("prepare Scenario Authenticator CLI for operator-consented principal setup: %w", err)
		}
	}
	f.progress.CompletePhase()
	f.progress.StartPhase(PhasePrivilegeBroker)
	f.progress.Operation("Reporting privilege broker status")
	_, _ = fmt.Fprintln(f.stdout, "[INFO]    Reporting privilege broker status...")
	if brokerStatus == nil {
		return fmt.Errorf("privilege broker status missing after setup installation phase")
	}
	renderPrivilegeBrokerStatus(f.stdout, *brokerStatus)
	f.progress.CompletePhase()
	return nil
}

func (f setupFlow) reconcileResourcesAndCLI() ([]string, error) {
	f.progress.StartPhase(PhaseGit)
	f.progress.Operation("Configuring Git defaults")
	_, _ = fmt.Fprintln(f.stdout, "[INFO]    Configuring Git defaults...")
	if err := configureGit(f.root); err != nil {
		return nil, err
	}
	f.progress.CompletePhase()
	f.progress.StartPhase(PhaseResources)
	f.progress.Operation("Reconciling selected resources")
	_, _ = fmt.Fprintln(f.stdout, "[INFO]    Reconciling selected resources...")
	degraded, err := f.service.maybeInstallResources(f.root, f.home, f.opts, f.stdout, f.stderr, f.progress.Operation)
	if err != nil {
		return nil, err
	}
	f.progress.CompletePhase()
	f.progress.StartPhase(PhaseCLI)
	if strings.TrimSpace(f.opts.Resources) == setupNone {
		f.progress.Operation("Skipping resource CLI synchronization")
		_, _ = fmt.Fprintln(f.stdout, "[INFO]    Skipping resource CLI schema synchronization (resources=none)")
	} else {
		_, _ = fmt.Fprintln(f.stdout, "[INFO]    Synchronizing resource CLI schemas...")
		if err := f.service.deps.syncResourceSchema(f.root); err != nil {
			return nil, err
		}
	}
	f.progress.CompletePhase()
	return degraded, nil
}

func (f setupFlow) finalizeInstall(resolved resolvedSetup) (*OnboardingResult, error) {
	f.progress.StartPhase(PhaseFinalize)
	if f.opts.skipScenarioCLIs() {
		f.progress.Operation("Skipping scenario and resource CLI refresh for this profile")
		_, _ = fmt.Fprintln(f.stdout, "[INFO]    Skipping scenario and resource CLI refresh (profile="+f.opts.Profile+")")
	} else {
		f.progress.Operation("Refreshing selected scenario and resource CLIs")
		_, _ = fmt.Fprintln(f.stdout, "[INFO]    Refreshing the bootstrap and selected scenario CLIs...")
		manager, err := f.service.deps.newCLIInstallManager(f.root, f.home)
		if err != nil {
			return nil, err
		}
		if err := manager.EnsureScenarioCLI("secrets-manager"); err != nil {
			return nil, fmt.Errorf("refresh secrets-manager bootstrap CLI: %w", err)
		}
		if err := installSelectedCLIs(manager, f.opts.Resources, f.opts.Scenarios, f.progress.Operation); err != nil {
			return nil, err
		}
		if err := f.provisionWaylandCompanion(resolved); err != nil {
			return nil, err
		}
	}
	if err := f.service.deps.recordProjectInstall(f.root, f.home); err != nil {
		return nil, fmt.Errorf("record project install inventory: %w", err)
	}
	if err := f.service.deps.markComplete(f.home, f.root, hostreqspec.NormalizeEnvironment(f.opts.Environment)); err != nil {
		return nil, err
	}
	result, handoffErr := f.service.runOnboardingHandoff(f.root, f.home, f.opts, f.stdout, f.stderr)
	if handoffErr != nil {
		_, _ = fmt.Fprintf(f.stderr, "[WARN]    Onboarding handoff unavailable: %v\n", handoffErr)
	}
	return result, nil
}

func renderSetupReadinessVerdict(stdout io.Writer, verdict SetupReadiness, markerPresent bool) {
	switch {
	case verdict.Source == ReadinessSourceUnavailable:
		_, _ = fmt.Fprintf(stdout, "[WARN]    Setup finished; configuration could not be verified: %s\n", verdict.Reason)
	case !markerPresent:
		// Without the marker, normal remediation can claim completion even
		// though configuration is pending.
		_, _ = fmt.Fprintln(stdout, "[INFO]    Bootstrap setup completed; configuration remains pending until onboarding reports completion.")
		action := "Finish configuration in onboarding"
		if len(verdict.Blockers) > 0 {
			action = fmt.Sprintf("Unresolved: %s. %s", strings.Join(verdict.Blockers, ", "), action)
		}
		_, _ = fmt.Fprintf(stdout, "[ACTION]  %s: `%s %s`\n", action, onboardingSlug, strings.Join(onboardinghandoff.TerminalCommand, " "))
		return
	case verdict.Status == ReadinessStatusReady:
		_, _ = fmt.Fprintln(stdout, "[INFO]    Setup completed; configuration verified ready.")
	case verdict.Status == ReadinessStatusDegraded:
		_, _ = fmt.Fprintln(stdout, "[INFO]    Setup completed; configuration verified with optional items unresolved.")
	default:
		_, _ = fmt.Fprintf(stdout, "[WARN]    Setup completed, but configuration is not verified: %s\n", strings.Join(verdict.Blockers, ", "))
	}
	if verdict.Status != ReadinessStatusReady {
		_, _ = fmt.Fprintf(stdout, "[ACTION]  %s\n", readinessRemediation(verdict))
	}
}

// finalizeSetupResultConfiguration decides setup's last word.
//
// A present marker is no longer sufficient on its own. The marker is written by
// onboarding, and trusting it alone is how a run reported success over a host
// with a required credential absent and a required safeguard unapplied. When
// the verdict contradicts the marker, the honest answer is that configuration
// is pending, and the remediation names the one command that resolves it.
func finalizeSetupResultConfiguration(result SetupResult, home, root string, runErr error, verdict *SetupReadiness) SetupResult {
	if runErr != nil {
		return result
	}
	result.Readiness = verdict
	if configurationAlreadyComplete(home, root) {
		result.ConfigurationPending = false
		if result.Status != SetupStatusSuccess {
			return result
		}
		if verdict == nil {
			result.Category = SetupCategorySuccess
			result.Remediation = "Setup and onboarding configuration are complete."
			return result
		}
		result.Remediation = readinessRemediation(*verdict)
		if verdict.Status == ReadinessStatusMissing || verdict.Status == ReadinessStatusUnsupported {
			result.Category = SetupCategoryConfigurationPending
			result.ConfigurationPending = true
		} else {
			result.Category = SetupCategorySuccess
		}
		return result
	}
	if result.Status == SetupStatusSuccess || result.Status == SetupStatusDegraded {
		result.ConfigurationPending = true
		if result.Status == SetupStatusSuccess {
			result.Category = SetupCategoryConfigurationPending
			result.Remediation = "Bootstrap completed. Continue in vrooli-onboarding to finish configuration."
			if verdict != nil && len(verdict.Blockers) > 0 {
				result.Remediation = readinessRemediation(*verdict)
			}
		}
	}
	return result
}

func installSelectedCLIs(manager cliInstallManager, resourceSelector, scenarioSelector string, onOperation ...func(string)) error {
	operation := func(label string) {}
	if len(onOperation) > 0 && onOperation[0] != nil {
		operation = onOperation[0]
	}
	resources := strings.TrimSpace(resourceSelector)
	switch resources {
	case setupNone:
	case "", "enabled":
		operation("Refreshing enabled resource CLIs")
		if err := manager.InstallEnabledResourceCLIs(); err != nil {
			return err
		}
	default:
		for _, name := range splitSelection(resources) {
			operation("Refreshing resource CLI " + name)
			if err := manager.InstallResourceCLI(name); err != nil {
				return err
			}
		}
	}

	scenarios := strings.TrimSpace(scenarioSelector)
	switch scenarios {
	case "", setupNone:
	case "all":
		operation("Refreshing all scenario CLIs")
		if err := manager.InstallAllScenarioCLIs(); err != nil {
			return err
		}
	default:
		for _, name := range splitSelection(scenarios) {
			operation("Refreshing scenario CLI " + name)
			if err := manager.InstallScenarioCLI(name); err != nil {
				return err
			}
		}
	}
	return nil
}

func splitSelection(value string) []string {
	items := make([]string, 0)
	for _, raw := range strings.Split(value, ",") {
		if name := strings.TrimSpace(raw); name != "" {
			items = append(items, name)
		}
	}
	return items
}

// bootstrapAwareRequirements makes the bootstrap contract explicit without
// coupling it to the root manifest's environment filters. git and Go are always
// required, ordered first, and installed by ensureBootstrapHostTools before any
// other requirement can invoke them. When present, rasdaemon is ordered before
// mcelog because mcelog's modern-distribution fallback can only recognize that
// it is superseded after rasdaemon is active. Docker is deliberately removed
// from the global set; selected container resources demand it later via
// preflightDockerResources.
func setupNeeded(home, root, slug string) bool {
	if forceSetupApplies(slug) {
		return true
	}
	locator, err := projectstate.NewLocator(home, root)
	if err != nil {
		return true
	}
	return !locator.HasBootstrapComplete()
}
