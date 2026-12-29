package lifecycle

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/vrooli/vrooli/internal/scenario"
)

// setupComponentSelection returns an explicit component subset for bounded
// repair flows. Empty means the complete declared component set. This is used
// by host safeguards that need one sidecar or native binary and must not build
// an unrelated, memory-heavy UI on a constrained host.
func setupComponentSelection(item scenario.Scenario, env map[string]string) (scenario.Scenario, error) {
	raw := strings.TrimSpace(env["VROOLI_SETUP_COMPONENTS"])
	if raw == "" {
		raw = strings.TrimSpace(os.Getenv("VROOLI_SETUP_COMPONENTS"))
	}
	if raw == "" {
		return item, nil
	}
	selected := make(map[string]scenario.Component)
	for _, name := range strings.Split(raw, ",") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		component, ok := item.Manifest.Components[name]
		if !ok {
			return scenario.Scenario{}, fmt.Errorf("VROOLI_SETUP_COMPONENTS names undeclared component %q", name)
		}
		selected[name] = component
	}
	if len(selected) == 0 {
		return scenario.Scenario{}, fmt.Errorf("VROOLI_SETUP_COMPONENTS did not select a component")
	}
	item.Manifest.Components = selected
	return item, nil
}

type setupVerdicts struct {
	Stale       bool
	ByComponent map[string]artifactVerdict
	Reason      string
}

func (v setupVerdicts) Any() bool { return v.Stale }

// forceSetupFor reports whether the scenario identified by slug should be
// force-rebuilt. A blank ForceSetupScenario means "force every scenario in this
// start"; a specific value forces only that scenario (and its self-restart).
// This is the single definition of force-setup scope, shared by the top-level
// start path and the dependency loop.
func forceSetupFor(opts StartOptions, slug string) bool {
	return opts.ForceSetup && (opts.ForceSetupScenario == "" || opts.ForceSetupScenario == slug)
}

// setupNeededCached returns component build freshness, memoized through cache.
func (r *Runner) setupNeededCached(item scenario.Scenario, force bool, session *startSession) (bool, []string, error) {
	if item.RetainedReleaseID != "" {
		if force {
			return false, nil, fmt.Errorf("retained runtime cannot be rebuilt; select source explicitly first")
		}
		return false, nil, nil
	}
	// Release bundles contain their published component artifacts. Starting a
	// release must never turn into a source build on a target host.
	if item.Packaged || carriesBuilds(item) && !force {
		return false, nil, nil
	}
	ctx := context.Background()
	if session != nil {
		ctx = session.context()
	}
	buildEnv, err := r.compilerBuildEnvironment(ctx, item)
	if err != nil {
		return false, nil, err
	}
	return r.setupNeededCachedWithBuildEnv(item, force, session, buildEnv)
}

func (r *Runner) setupNeededCachedWithBuildEnv(item scenario.Scenario, force bool, session *startSession, buildEnv map[string]string) (bool, []string, error) {
	if item.RetainedReleaseID != "" {
		if force {
			return false, nil, fmt.Errorf("retained runtime cannot be rebuilt; select source explicitly first")
		}
		return false, nil, nil
	}
	if item.Packaged || carriesBuilds(item) && !force {
		return false, nil, nil
	}
	ctx := context.Background()
	if session != nil {
		ctx = session.context()
	}
	if session == nil {
		return r.evaluateSetupChecksWithBuildEnvContext(ctx, item, force, buildEnv)
	}
	cacheKey := item.Slug + "@" + item.Variant + "|build-env=" + compilerBuildEnvironmentCacheKey(buildEnv)
	return session.setupNeeded(cacheKey, force, func() (bool, []string, error) {
		return r.evaluateSetupChecksWithBuildEnvContext(ctx, item, force, buildEnv)
	})
}

// SetupNeeded reports whether a declared component build is stale.
func (r *Runner) SetupNeeded(item scenario.Scenario, force bool) (bool, []string, error) {
	buildEnv, err := r.compilerBuildEnvironment(context.Background(), item)
	if err != nil {
		return false, nil, err
	}
	return r.evaluateSetupChecksWithBuildEnvContext(context.Background(), item, force, buildEnv)
}

func (r *Runner) evaluateSetupChecks(item scenario.Scenario, force bool) (bool, []string, error) {
	return r.evaluateSetupChecksContext(context.Background(), item, force)
}

func (r *Runner) evaluateSetupChecksContext(ctx context.Context, item scenario.Scenario, force bool) (bool, []string, error) {
	buildEnv, err := r.compilerBuildEnvironment(ctx, item)
	if err != nil {
		return false, nil, err
	}
	return r.evaluateSetupChecksWithBuildEnvContext(ctx, item, force, buildEnv)
}

func (r *Runner) evaluateSetupChecksWithBuildEnvContext(ctx context.Context, item scenario.Scenario, force bool, buildEnv map[string]string) (bool, []string, error) {
	verdicts, err := r.evaluateSetupVerdictsWithBuildEnvContext(ctx, item, force, buildEnv)
	if err != nil {
		return false, nil, err
	}
	if force && !item.Packaged {
		return true, []string{"Forced rebuild (restart)"}, nil
	}
	reasons := []string{}
	for _, verdict := range verdicts.ByComponent {
		if verdict.Stale {
			reasons = append(reasons, verdict.HumanReason)
		}
	}
	slices.Sort(reasons)
	return verdicts.Stale, reasons, nil
}

func (r *Runner) evaluateSetupVerdictsContext(ctx context.Context, item scenario.Scenario, force bool) (setupVerdicts, error) {
	buildEnv, err := r.compilerBuildEnvironment(ctx, item)
	if err != nil {
		return setupVerdicts{}, err
	}
	return r.evaluateSetupVerdictsWithBuildEnvContext(ctx, item, force, buildEnv)
}

func (r *Runner) evaluateSetupVerdictsWithBuildEnvContext(ctx context.Context, item scenario.Scenario, force bool, buildEnv map[string]string) (setupVerdicts, error) {
	// Release bundles carry their published component artifacts. Never resolve
	// compiler or host toolchain freshness inputs on a release target: the
	// artifact is the build, and a minimal host need not provide pkg-config or
	// other builders.
	if item.Packaged || carriesBuilds(item) && !force {
		return setupVerdicts{ByComponent: map[string]artifactVerdict{}}, nil
	}
	verdicts := setupVerdicts{Stale: force, ByComponent: map[string]artifactVerdict{}}
	componentNames := make([]string, 0, len(item.Manifest.Components))
	for name := range item.Manifest.Components {
		componentNames = append(componentNames, name)
	}
	slices.Sort(componentNames)
	deps := r.scenarioHostProbeDeps(item)
	for _, name := range componentNames {
		if err := ctx.Err(); err != nil {
			return setupVerdicts{}, err
		}
		component := item.Manifest.Components[name]
		artifacts, err := componentFreshnessArtifactsForItemWithBuildEnv(ctx, r.Root, item, name, component, deps, buildEnv)
		if err != nil {
			return setupVerdicts{}, fmt.Errorf("component %s freshness: %w", name, err)
		}
		for _, artifact := range artifacts {
			verdict, err := r.evaluateArtifactFreshnessContext(ctx, artifact, deps)
			if err != nil {
				return setupVerdicts{}, err
			}
			if verdict.Stale {
				verdicts.Stale = true
				if _, exists := verdicts.ByComponent[name]; !exists {
					verdicts.ByComponent[name] = artifactVerdict{Target: verdict.Target, Stale: true, Cause: verdict.Cause, File: verdict.File, HumanReason: fmt.Sprintf("Component %s: %s", name, verdict.HumanReason)}
				}
			}
		}
		if _, stale := verdicts.ByComponent[name]; !stale {
			if gap, incomplete := componentInstallGap(item, component, r.Root); incomplete {
				verdicts.Stale = true
				verdicts.ByComponent[name] = artifactVerdict{Stale: true, Cause: "incomplete install", HumanReason: fmt.Sprintf("Component %s: %s", name, gap)}
			}
		}
	}
	return verdicts, nil
}

// componentInstallGap reports a dependency install that no longer matches the
// governed shared packages it links (see incompleteSharedPackageInstall).
func componentInstallGap(item scenario.Scenario, component scenario.Component, repoRoot string) (string, bool) {
	spec, ok := builderRegistry[component.Build.Kind]
	if !ok || !spec.FollowsWorkspaceFileDeps {
		return "", false
	}
	dir, err := componentWorkingDir(item.SourcePath(), component.Build.Dir)
	if err != nil {
		return "", false
	}
	return incompleteSharedPackageInstall(repoRoot, dir)
}
