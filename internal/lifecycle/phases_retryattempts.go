package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/internal/buildadmission"
	"github.com/vrooli/vrooli/internal/buildrepair"
	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/internal/logx"
	"github.com/vrooli/vrooli/internal/scenario"
)

// retryAttempts is the total number of attempts a retrying step gets,
// including the first.
func retryAttempts(step scenario.PhaseStep) int {
	if step.Retry != nil && step.Retry.MaxAttempts > 0 {
		return step.Retry.MaxAttempts
	}
	return defaultRetryAttempts
}

// retryDelay is the pause before the attempt numbered `attempt` (1-based, so
// attempt 2 is the first retry). Delay is declared in milliseconds.
func retryDelay(step scenario.PhaseStep, attempt int) time.Duration {
	base := defaultRetryDelay
	if step.Retry != nil && step.Retry.Delay > 0 {
		base = time.Duration(step.Retry.Delay) * time.Millisecond
	}
	delay := base
	if step.Retry != nil && step.Retry.Backoff == "exponential" {
		for i := 2; i < attempt; i++ {
			delay *= 2
			if delay >= maxRetryDelay {
				return maxRetryDelay
			}
		}
	}
	if delay > maxRetryDelay {
		return maxRetryDelay
	}
	return delay
}

// runStepWithRetry runs one foreground step, re-running it while its declared
// policy says to. It returns the final attempt's error.
func (r *Runner) runStepWithRetry(
	ctx context.Context,
	item scenario.Scenario,
	phaseName string,
	step scenario.PhaseStep,
	env map[string]string,
	childWriter io.Writer,
	sink *stepSink,
	logWriter io.Writer,
) error {
	stepErr := r.runForegroundStep(ctx, item, phaseName, step, env, sink)
	if stepErr == nil || stepOnError(step) != onErrorRetry {
		return stepErr
	}

	attempts := retryAttempts(step)
	for attempt := 2; attempt <= attempts; attempt++ {
		// An operator interrupt is not a transient fault.
		if errors.Is(stepErr, context.Canceled) || ctx.Err() != nil {
			return stepErr
		}
		delay := retryDelay(step, attempt)
		r.warnf(logWriter, "Step %s failed (attempt %d/%d); retrying in %s", step.Name, attempt-1, attempts, delay)
		r.logWarn("Retrying lifecycle step",
			logx.AttrScenario, item.Slug,
			logx.AttrPhase, phaseName,
			logx.AttrStep, step.Name,
			"attempt", attempt,
			"max_attempts", attempts,
			logx.AttrError, stepErr,
		)
		select {
		case <-ctx.Done():
			return stepErr
		case <-time.After(delay):
		}
		// Each attempt gets a clean sink so a replayed tail shows the attempt
		// that actually failed, not every attempt concatenated.
		sink.Reset()
		stepErr = r.runForegroundStep(ctx, item, phaseName, step, env, sink)
		if stepErr == nil {
			return nil
		}
	}
	return stepErr
}

// declaredPhaseSteps makes components the sole authority for process launch.
// Setup shell mirrors are ignored because buildDeclaredComponents derives the
// same work from build.kind. Develop shell mirrors are replaced by one typed
// background launch per component. Explicit argv provisioning steps remain.
func declaredPhaseSteps(manifest scenario.ServiceManifest, phaseName string, authored []scenario.PhaseStep) []scenario.PhaseStep {
	steps := make([]scenario.PhaseStep, 0, len(authored)+len(manifest.Components))
	for _, step := range authored {
		if phaseName != phasesSetup && phaseName != phasesDevelop || len(step.Exec) > 0 {
			steps = append(steps, step)
		}
	}
	if phaseName != phasesDevelop {
		return steps
	}
	for _, name := range orderedComponentNames(manifest.Components) {
		component := manifest.Components[name]
		// A supervised component is launched and owned by its supervisor
		// (normally the API). Launching it as an independent lifecycle step
		// closes its stdin/ownership channel and can make a healthy parent
		// fail readiness, as with protocol sidecars.
		if component.Run.SupervisedBy != "" {
			continue
		}
		// An asset component is build-only: setup installs, builds, and
		// fingerprints it, and another component serves the artifact.
		if isAssetComponent(component) {
			continue
		}
		steps = append(steps, scenario.PhaseStep{
			Name:       "start-" + name,
			Exec:       append([]string(nil), component.Run.Argv...),
			Background: true,
			Condition:  component.Run.Condition,
		})
	}
	return steps
}

func orderedComponentNames(components map[string]scenario.Component) []string {
	indegree := make(map[string]int, len(components))
	dependents := make(map[string][]string, len(components))
	for name := range components {
		indegree[name] = 0
	}
	for name, component := range components {
		dependencies := make([]string, 0, len(component.Run.DependsOn)+1)
		for _, dependency := range component.Run.DependsOn {
			dependencies = append(dependencies, dependency.Component)
		}
		if component.Run.SupervisedBy != "" {
			dependencies = append(dependencies, component.Run.SupervisedBy)
		}
		for _, dependency := range slices.Compact(slices.Sorted(slices.Values(dependencies))) {
			if _, ok := components[dependency]; !ok {
				continue
			}
			indegree[name]++
			dependents[dependency] = append(dependents[dependency], name)
		}
	}
	ready := make([]string, 0, len(components))
	for name, degree := range indegree {
		if degree == 0 {
			ready = append(ready, name)
		}
	}
	sortComponentNames(ready, components)
	ordered := make([]string, 0, len(components))
	for len(ready) > 0 {
		name := ready[0]
		ready = ready[1:]
		ordered = append(ordered, name)
		for _, dependent := range dependents[name] {
			indegree[dependent]--
			if indegree[dependent] == 0 {
				ready = append(ready, dependent)
				sortComponentNames(ready, components)
			}
		}
	}
	return ordered
}

func sortComponentNames(names []string, components map[string]scenario.Component) {
	roleOrder := map[string]int{componentRoleAsset: -1, "api": 0, "worker": 1, "sidecar": 1, "ui": uiComponentRoleOrder}
	sort.Slice(names, func(i, j int) bool {
		left, leftOK := roleOrder[components[names[i]].Role]
		right, rightOK := roleOrder[components[names[j]].Role]
		if !leftOK {
			left = 3
		}
		if !rightOK {
			right = 3
		}
		if left == right {
			return names[i] < names[j]
		}
		return left < right
	})
}

type componentBuildPlan struct {
	force    bool
	verdicts map[string]artifactVerdict
	capture  EngagementInfo
}

// buildDeclaredComponents runs independent component builds concurrently. A
// one-component serial invocation preserves the existing staging, install,
// lockfile, and atomic-publish behavior while the worker pool provides the
// proportional lifecycle boundary.
func (r *Runner) buildDeclaredComponents(ctx context.Context, item scenario.Scenario, env map[string]string, writer io.Writer, plan componentBuildPlan) (int, error) {
	names := orderedComponentNames(item.Manifest.Components)
	admissionSession := r.newBuildAdmissionSession()
	reservations := make([]int64, 0, len(names))
	for _, name := range names {
		component := item.Manifest.Components[name]
		if spec, ok := builderRegistry[component.Build.Kind]; ok {
			reservations = append(reservations, spec.MemoryReservationBytes)
		}
	}
	workers := 1
	if facts, err := hostinventory.HostMemoryFacts(); err == nil && facts.Trustworthy && facts.AvailableBytes > 0 {
		workers = buildConcurrencyBudget(int64(facts.AvailableBytes), reservations)
	}
	if workers > len(names) {
		workers = len(names)
	}
	if workers < 1 {
		workers = 1
	}
	workerCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	jobs := make(chan string)
	var logMu sync.Mutex
	var wg sync.WaitGroup
	var resultMu sync.Mutex
	executed := 0
	var firstErr error
	worker := func() {
		defer wg.Done()
		for name := range jobs {
			if workerCtx.Err() != nil {
				continue
			}
			one := componentBuildItem(item, name)
			componentLogMuWriter := lockedWriter{mu: &logMu, writer: writer, prefix: "[" + name + "] "}
			count, err := r.buildDeclaredComponentsSerial(workerCtx, one, env, componentLogMuWriter, plan, admissionSession)
			if _, retryOnly := buildrepair.RetryOnly(err); retryOnly && workerCtx.Err() == nil {
				countAgain, retryErr := r.buildDeclaredComponentsSerial(workerCtx, one, env, componentLogMuWriter, plan, admissionSession)
				count += countAgain
				err = retryErr
			}
			resultMu.Lock()
			executed += count
			if err != nil && firstErr == nil {
				firstErr = err
				// A refused build is about this computer and not about the component.
				if refused := (*buildadmission.RefusedError)(nil); !errors.As(err, &refused) {
					firstErr = fmt.Errorf("component %s: %w", name, err)
				}
				cancel()
			}
			resultMu.Unlock()
		}
	}
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go worker()
	}
	for _, name := range names {
		select {
		case jobs <- name:
		case <-workerCtx.Done():
			break
		}
	}
	close(jobs)
	wg.Wait()
	closeErr := admissionSession.close()
	if firstErr != nil {
		return executed, errors.Join(firstErr, closeErr)
	}
	if closeErr != nil {
		return executed, fmt.Errorf("close build capacity broker: %w", closeErr)
	}
	return executed, workerCtx.Err()
}

// componentBuildItem narrows the component being built while keeping the full
// authored component catalog available to source identity calculation. Other
// components' published artifacts are generated outputs too; dropping them
// here would make each component embed a different scenario identity.
func componentBuildItem(item scenario.Scenario, name string) scenario.Scenario {
	one := item
	if one.ProfileComponents == nil {
		one.ProfileComponents = item.Manifest.Components
	}
	one.Manifest = item.Manifest
	one.Manifest.Components = map[string]scenario.Component{name: item.Manifest.Components[name]}
	return one
}

type lockedWriter struct {
	mu     *sync.Mutex
	writer io.Writer
	prefix string
}

func (w lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	lines := strings.SplitAfter(string(p), "\n")
	for _, line := range lines {
		if line == "" {
			continue
		}
		if _, err := fmt.Fprint(w.writer, w.prefix, line); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

func pathContains(root, candidate string) bool {
	relative, err := filepath.Rel(filepath.Clean(root), filepath.Clean(candidate))
	return err == nil && relative != "." && filepath.IsLocal(relative)
}

func artifactManifestInsideDirectoryTarget(manifestPath string, targets []componentBuildTarget, directory bool) bool {
	if !directory {
		return false
	}
	for _, target := range targets {
		if pathContains(componentPublishTarget(target.Output, true), manifestPath) {
			return true
		}
	}
	return false
}

//nolint:gocyclo // component construction handles the manifest declared phase/component combinations.
func (r *Runner) buildDeclaredComponentsSerial(ctx context.Context, item scenario.Scenario, env map[string]string, writer io.Writer, plan componentBuildPlan, admissionSession *buildAdmissionSession) (int, error) {
	executed := 0
	deps := r.scenarioHostProbeDeps(item)
	buildMode := BuildModeForEnv(env, os.Getenv)
	for _, name := range orderedComponentNames(item.Manifest.Components) {
		component := item.Manifest.Components[name]
		ok, _, err := stepConditionsMet(item, component.Run.Condition, env)
		if err != nil {
			return executed, err
		}
		if !ok {
			continue
		}
		spec, exists := builderRegistry[component.Build.Kind]
		if !exists || spec.Reserved {
			return executed, fmt.Errorf("component %s has no executable builder %q", name, component.Build.Kind)
		}
		targets, targetErr := componentBuildTargets(name, item.SourcePath(), item.Slug, component, spec, runtimeGOOS(), item.Variant)
		if targetErr != nil {
			return executed, targetErr
		}
		if !plan.force {
			fresh := false
			if plan.verdicts != nil {
				_, stale := plan.verdicts[name]
				fresh = !stale
			} else {
				var freshnessErr error
				fresh, freshnessErr = r.componentIsFresh(ctx, item, name, component, env)
				if freshnessErr != nil {
					return executed, fmt.Errorf("component %s freshness: %w", name, freshnessErr)
				}
			}
			// A fresh artifact built against an incomplete dependency install
			// still needs the install repaired (for example a shared package
			// file added after the consumer last installed).
			if fresh {
				if gap, incomplete := componentInstallGap(item, component, r.Root); incomplete {
					fmt.Fprintf(writer, "reinstalling: %s\n", gap)
					fresh = false
				}
			}
			if fresh {
				fmt.Fprintln(writer, "skipped (fresh)")
				continue
			}
		}
		install, _, installErr := installNeeded(r.Root, item.SourcePath(), component, spec, &deps)
		if installErr != nil {
			return executed, fmt.Errorf("component %s install inputs: %w", name, installErr)
		}
		if plan.force && len(spec.Install) > 0 {
			install = true
		}
		buildDir, dirErr := componentWorkingDir(item.SourcePath(), component.Build.Dir)
		if dirErr != nil {
			return executed, fmt.Errorf("component %s build directory: %w", name, dirErr)
		}
		provider, err := spec.provider()
		if err != nil {
			return executed, err
		}
		request := buildRequest{root: r.Root, dir: buildDir, name: name, item: item, component: component, spec: spec, env: env, deps: deps}
		if err := provider.check(request); err != nil {
			return executed, err
		}
		builtCount, admissionErr := r.withBuildAdmissionSession(ctx, admissionSession, item.Slug, name, "", spec.MemoryReservationBytes, func(buildCtx context.Context) (int, error) {
			executed := 0

			if install {
				replacer := strings.NewReplacer("{dir}", component.Build.Dir, "{scenario}", item.Slug, "{component}", name)
				argv := make([]string, len(spec.Install))
				for index, value := range spec.Install {
					argv[index] = replacer.Replace(value)
				}
				stepEnv := cloneStringMap(spec.Environment)
				step := scenario.PhaseStep{
					Name: fmt.Sprintf("build-%s-%d", name, executed+1),
					Exec: argv,
					CWD:  filepath.ToSlash(component.Build.Dir),
					Env:  stepEnv,
				}
				if err := r.runBuildStep(buildCtx, item, name, step, env, writer); err != nil {
					return executed, err
				}
				if err := recordInstallDigest(r.Root, item.SourcePath(), component, spec, &deps); err != nil {
					return executed, fmt.Errorf("component %s install digest: %w", name, err)
				}
				executed++
			}
			// Publication requires fresh provider evidence, even after a cache hit during planning.
			request.deps.disableClosureCache = true
			preBuildStampArtifacts, err := request.artifacts(buildCtx, provider, targets)
			if err != nil {
				return executed, fmt.Errorf("component %s pre-build freshness manifest: %w", name, err)
			}
			var bundleTargets []artifactStageTarget
			for _, buildTarget := range targets {
				publishTarget := componentPublishTarget(buildTarget.Output, spec.StageDirectory)
				if !spec.StagedOutput {
					argv := strings.Join(spec.BuildArgv(buildMode), "\x00")
					if !strings.Contains(argv, "{output}") {
						return executed, fmt.Errorf("component %s builder %s does not expose an output path for transactional publication", name, spec.Kind)
					}
				}
				bundleTargets = append(bundleTargets, artifactStageTarget{Path: publishTarget, Directory: spec.StageDirectory})
			}
			for _, artifact := range preBuildStampArtifacts {
				if !artifactManifestInsideDirectoryTarget(artifact.ManifestPath, targets, spec.StageDirectory) {
					bundleTargets = append(bundleTargets, artifactStageTarget{Path: artifact.ManifestPath})
				}
			}
			bundle, err := stageArtifactBundle(bundleTargets)
			if err != nil {
				return executed, fmt.Errorf("stage component %s publication bundle: %w", name, err)
			}
			defer bundle.Close()
			var publications []artifactPublication
			for index, buildTarget := range targets {
				publishTarget := componentPublishTarget(buildTarget.Output, spec.StageDirectory)
				stagedOutput, staged := bundle.StagedPath(publishTarget)
				if !staged {
					return executed, fmt.Errorf("component %s output %s has no bundle stage", name, publishTarget)
				}
				target := stagedBuild{buildRequest: request, target: buildTarget, output: stagedOutput, mode: buildMode, stamp: preBuildStampArtifacts[index], capture: plan.capture}
				err := provider.build(buildCtx, target, func(step scenario.PhaseStep) error {
					step.Name = fmt.Sprintf("build-%s-%d", name, executed+1)
					return r.runBuildStep(buildCtx, item, name, step, env, writer)
				})
				if err != nil {
					return executed, err
				}
				publications = append(publications, artifactPublication{Staged: stagedOutput, Target: publishTarget})
				executed++
			}
			if err := buildCtx.Err(); err != nil {
				return executed, fmt.Errorf("component %s build canceled before freshness stamp: %w", name, err)
			}
			for _, artifact := range preBuildStampArtifacts {
				stagedManifest, bundledReceipt := bundle.StagedPath(artifact.ManifestPath)
				if artifactManifestInsideDirectoryTarget(artifact.ManifestPath, targets, spec.StageDirectory) {
					for _, buildTarget := range targets {
						publishTarget := componentPublishTarget(buildTarget.Output, spec.StageDirectory)
						if !pathContains(publishTarget, artifact.ManifestPath) {
							continue
						}
						stagedOutput, exists := bundle.StagedPath(publishTarget)
						relative, relErr := filepath.Rel(publishTarget, artifact.ManifestPath)
						if !exists || relErr != nil || !filepath.IsLocal(relative) {
							return executed, fmt.Errorf("component %s freshness manifest %s is not contained by its staged artifact directory", name, artifact.ManifestPath)
						}
						stagedManifest = filepath.Join(stagedOutput, relative)
						bundledReceipt = false
						break
					}
				}
				if strings.TrimSpace(stagedManifest) == "" {
					return executed, fmt.Errorf("component %s freshness manifest %s has no bundle stage", name, artifact.ManifestPath)
				}
				data, manifestErr := r.stagedFreshnessManifest(artifact, deps)
				if manifestErr != nil {
					return executed, fmt.Errorf("component %s freshness manifest %s: %w", name, artifact.ManifestPath, manifestErr)
				}
				if writeErr := writeStagedFreshnessManifest(stagedManifest, data, deps); writeErr != nil {
					return executed, fmt.Errorf("component %s stage freshness manifest %s: %w", name, artifact.ManifestPath, writeErr)
				}
				if bundledReceipt {
					publications = append(publications, artifactPublication{Staged: stagedManifest, Target: artifact.ManifestPath})
				}
			}
			if err := bundle.Commit(publications); err != nil {
				return executed, fmt.Errorf("component %s artifact bundle publication: %w", name, err)
			}
			return executed, nil
		})
		executed += builtCount
		if admissionErr != nil {
			return executed, admissionErr
		}
	}
	return executed, nil
}
