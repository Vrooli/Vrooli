package lifecycle

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/internal/repocontractmeta"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
	"github.com/vrooli/vrooli/internal/shell"
)

// killClaimedPortOrphansContext clears a listener that is still holding a port
// this instance claimed when stop began. A claimed port is stronger evidence
// than a process record: the registry observed the listener there while the
// instance was live, and the claim is released only after teardown. Killing is
// limited to (a) listeners still carrying this exact scenario+variant
// identity, and (b) the specific PID the claim observed on that port. A
// managed listener owned by another scenario is never touched, even when it
// occupies the same numeric port after a crash.
func (r *Runner) killClaimedPortOrphansContext(ctx context.Context, portsToCheck map[int]struct{}, claimListenerPIDs map[int][]int, key scenarioruntime.InstanceKey) error {
	if len(portsToCheck) == 0 {
		return nil
	}
	key = key.Normalize()
	deps := r.runtimeDeps()
	targets := make(map[int]struct{})
	for port := range portsToCheck {
		inspection := deps.inspectPort(port)
		if !inspection.Inspection.Available {
			continue
		}
		known := make(map[int]struct{}, len(claimListenerPIDs[port]))
		for _, pid := range claimListenerPIDs[port] {
			if pid > 0 {
				known[pid] = struct{}{}
			}
		}
		for _, listener := range inspection.Listeners {
			_, observedOnClaim := known[listener.PID]
			env, envErr := deps.readProcessEnv(listener.PID)
			if envErr == nil {
				if strings.EqualFold(strings.TrimSpace(env["VROOLI_LIFECYCLE_MANAGED"]), "true") {
					listenerKey := scenarioruntime.InstanceKey{
						Scenario: strings.TrimSpace(env["VROOLI_SCENARIO"]),
						Variant:  strings.TrimSpace(env[scenarioruntime.EnvVariant]),
					}.Normalize()
					if listenerKey != key {
						// Never reach across a scenario or variant boundary.
						continue
					}
					targets[listener.PID] = struct{}{}
					continue
				}
			}
			if observedOnClaim {
				// The process no longer carries a managed environment, but it
				// is the exact PID the claim observed listening on the port it
				// was assigned. That is this instance's orphan.
				targets[listener.PID] = struct{}{}
			}
		}
	}
	if len(targets) == 0 {
		return nil
	}
	pids := make([]int, 0, len(targets))
	for pid := range targets {
		pids = append(pids, pid)
	}
	return r.terminatePIDs(ctx, pids)
}

func (r *Runner) cleanupFixedPortOrphans(item scenario.Scenario) error {
	key := scenarioruntime.InstanceKey{Scenario: item.Slug, Variant: item.Variant}.Normalize()
	portsToCheck := liveFixedPorts(item.Manifest, key)
	if len(portsToCheck) == 0 {
		return nil
	}
	return r.killManagedScenarioListenersContext(context.Background(), portsToCheck, key)
}

// admitVariantBuild refuses a non-live build when a sibling is serving from a
// source tree that the build cannot safely isolate. Staged, variant-distinct
// artifacts and already-safe dependency installs may share the source tree;
// otherwise the refusal reports the concrete fence. RunSetupIfStopped applies
// the same rule to a standalone setup. An engaged shadow is admitted because
// its serving instance is routed to the restore-point copy.
func (r *Runner) admitVariantBuild(ctx context.Context, item scenario.Scenario, forceSetup ...bool) error {
	key := scenarioruntime.InstanceKey{Scenario: item.Slug, Variant: item.Variant}.Normalize()
	if key.IsLive() {
		return nil
	}
	if r.Engagements != nil {
		_, engaged, err := r.Engagements.Engagement(item.Slug)
		if err != nil {
			return fmt.Errorf("admit %s build: resolve engagement: %w", key.Slug(), err)
		}
		if engaged {
			return nil
		}
	}
	store, err := r.runtimeDeps().runtimeRegistry(ctx, r.Home)
	if err != nil {
		return fmt.Errorf("admit %s build: %w", key.Slug(), err)
	}
	defer store.Close()
	instances, err := store.ListInstances(ctx, scenarioruntime.InstanceFilter{
		Scenario: item.Slug,
		Statuses: append(scenarioruntime.ActiveInstanceStatuses(), scenarioruntime.StatusStopping),
	})
	if err != nil {
		return fmt.Errorf("admit %s build: %w", key.Slug(), err)
	}
	var sharing []string
	var blockers []string
	force := len(forceSetup) > 0 && forceSetup[0]
	for _, instance := range instances {
		other := scenarioruntime.InstanceKey{Scenario: instance.Scenario, Variant: instance.Variant}.Normalize()
		if other.Variant != key.Variant {
			reason := isolatedVariantBuildReason(item, instance.WorkingDir, other.Variant, r.Root, force)
			if reason == "" {
				continue
			}
			sharing = append(sharing, other.Slug())
			blockers = append(blockers, other.Slug()+": "+reason)
		}
	}
	if len(sharing) == 0 {
		return nil
	}
	slices.Sort(sharing)
	sharing = slices.Compact(sharing)
	slices.Sort(blockers)
	return fmt.Errorf("%s needs a rebuild, but cannot build safely alongside active instance(s) %s: %s; use an independent --path or wait until the serving instance is stopped",
		key.Slug(), strings.Join(sharing, ", "), strings.Join(blockers, "; "))
}

// An explicit --path can supply an independent component tree. A shared source
// tree is also safe when every component declares staged, variant-specific
// outputs and package installs are already fresh. Legacy setup scripts, forced
// installs, escaping targets, and unknown serving roots retain the refusal.
// Resolve symlinks on existing parents because a missing artifact can still
// escape through its existing parent directory.
func isolatedVariantBuild(item scenario.Scenario, servingRoot, servingVariant, repoRoot string, forceSetup bool) bool {
	return isolatedVariantBuildReason(item, servingRoot, servingVariant, repoRoot, forceSetup) == ""
}

// isolatedVariantBuildReason returns why a same-source variant build cannot
// safely proceed while a sibling is serving. Keeping output overlap separate
// from shared-install freshness avoids telling operators that staged artifacts
// collide when the actual fence is an unsafe install into the serving tree.
func isolatedVariantBuildReason(item scenario.Scenario, servingRoot, servingVariant, repoRoot string, forceSetup bool) string {
	if len(item.Manifest.Components) == 0 || strings.TrimSpace(servingRoot) == "" {
		return "scenario components or serving source root are unavailable"
	}
	if setup, ok := lookupPhase(item.Manifest, phasesSetup); ok && len(setup.Steps) != 0 {
		return "scenario setup has steps that may mutate shared source state"
	}
	root, err := filepath.EvalSymlinks(item.SourcePath())
	if err != nil {
		return "candidate source root cannot be resolved"
	}
	serving, err := filepath.EvalSymlinks(servingRoot)
	if err != nil {
		return "serving source root cannot be resolved"
	}
	if root == serving {
		if !variantOutputsAreDistinct(item, servingVariant) {
			return "declared build outputs are not staged and distinct for the candidate variant"
		}
		if forceSetup {
			return "forced setup is unsafe while another variant serves from this source tree"
		}
		deps := defaultHostProbeDeps()
		for name, component := range item.Manifest.Components {
			spec, ok := builderRegistry[strings.TrimSpace(component.Build.Kind)]
			if !ok || len(spec.Install) == 0 {
				continue
			}
			needed, reason, installErr := installNeeded(repoRoot, item.SourcePath(), component, spec, &deps)
			if installErr != nil {
				return fmt.Sprintf("component %s install safety could not be verified: %v", name, installErr)
			}
			if needed && !spec.SharedSourceInstallSafe {
				if reason == "" {
					reason = "install is required"
				}
				return fmt.Sprintf("component %s requires an install (%s), but its builder cannot refresh the shared dependency tree safely", name, reason)
			}
		}
		return ""
	}
	if pathUnderRoot(root, serving) || pathUnderRoot(serving, root) {
		return "candidate and serving source roots overlap"
	}
	confined := func(path string) bool {
		var tail []string
		for {
			resolved, err := filepath.EvalSymlinks(path)
			if err == nil {
				for i := len(tail) - 1; i >= 0; i-- {
					resolved = filepath.Join(resolved, tail[i])
				}
				return pathUnderRoot(root, resolved)
			}
			if !errors.Is(err, fs.ErrNotExist) || filepath.Dir(path) == path {
				return false
			}
			if info, statErr := os.Lstat(path); statErr == nil && info.Mode()&os.ModeSymlink != 0 {
				return false // A dangling link is not a missing, confined child.
			}
			tail = append(tail, filepath.Base(path))
			path = filepath.Dir(path)
		}
	}
	for name, component := range item.Manifest.Components {
		if component.Build.Kind == "" {
			continue
		}
		spec, ok := builderRegistry[component.Build.Kind]
		if !ok || spec.Reserved {
			return fmt.Sprintf("component %s uses a builder without an independent output contract", name)
		}
		dir := filepath.Join(root, component.Build.Dir)
		if filepath.IsAbs(component.Build.Dir) {
			dir = component.Build.Dir
		}
		if !confined(dir) || !confined(filepath.Join(dir, "node_modules")) {
			return fmt.Sprintf("component %s build or install directory escapes the candidate source tree", name)
		}
		targets, err := componentBuildTargets(name, root, item.Slug, component, spec, "", item.Variant)
		if err != nil {
			return fmt.Sprintf("component %s output paths cannot be resolved: %v", name, err)
		}
		for _, target := range targets {
			if !confined(target.Output) {
				return fmt.Sprintf("component %s output escapes the candidate source tree", name)
			}
		}
	}
	return ""
}

func variantOutputsAreDistinct(item scenario.Scenario, servingVariant string) bool {
	candidateVariant := componentVariantOutputLabel([]string{item.Variant})
	servingVariant = componentVariantOutputLabel([]string{servingVariant})
	if candidateVariant == servingVariant || !safeComponentVariant(candidateVariant) || !safeComponentVariant(servingVariant) {
		return false
	}
	if len(item.Manifest.Components) == 0 {
		return false
	}
	for name, component := range item.Manifest.Components {
		if strings.TrimSpace(component.Build.Kind) == "" {
			continue
		}
		spec, ok := builderRegistry[strings.TrimSpace(component.Build.Kind)]
		if !ok || spec.Reserved || !spec.StagedOutput {
			return false
		}
		declared := []string{component.Build.Output}
		for _, extra := range component.Build.Outputs {
			declared = append(declared, extra.Output)
		}
		for _, output := range declared {
			if !strings.Contains(output, "{variant}") {
				return false
			}
		}
		candidateTargets, err := componentBuildTargets(name, item.SourcePath(), item.Slug, component, spec, runtimeGOOS(), candidateVariant)
		if err != nil {
			return false
		}
		servingTargets, err := componentBuildTargets(name, item.SourcePath(), item.Slug, component, spec, runtimeGOOS(), servingVariant)
		if err != nil || len(candidateTargets) != len(servingTargets) {
			return false
		}
		for index := range candidateTargets {
			candidateOutput := componentPublishTarget(candidateTargets[index].Output, spec.StageDirectory)
			servingOutput := componentPublishTarget(servingTargets[index].Output, spec.StageDirectory)
			if pathUnderRoot(candidateOutput, servingOutput) || pathUnderRoot(servingOutput, candidateOutput) {
				return false
			}
		}
	}
	return true
}

// applyVariantDependencies publishes the follow list to the instance. Discovery
// (api-core) reads it through cli-core's cliutil: a listed dependency resolves
// at this instance's own variant and never falls back to live. The list is
// refused for a live instance, where "follow my variant" means live and the
// flag can only be a mistake.
func applyVariantDependencies(item scenario.Scenario, dependencies []string, envVars map[string]string) error {
	names, err := normalizeVariantDependencies(item, dependencies)
	if err != nil {
		return err
	}
	if len(names) == 0 {
		return nil
	}
	envVars[cliutil.EnvVariantDependencies] = strings.Join(names, ",")
	return nil
}

func normalizeVariantDependencies(item scenario.Scenario, dependencies []string) ([]string, error) {
	names := make([]string, 0, len(dependencies))
	for _, dependency := range dependencies {
		for _, field := range strings.FieldsFunc(dependency, func(r rune) bool { return r == ',' || r == ' ' }) {
			if trimmed := strings.TrimSpace(field); trimmed != "" {
				names = append(names, trimmed)
			}
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	key := scenarioruntime.InstanceKey{Scenario: item.Slug, Variant: item.Variant}.Normalize()
	if key.IsLive() {
		return nil, fmt.Errorf("variant dependencies (%s) require a non-live instance: %s is live", strings.Join(names, ", "), item.Slug)
	}
	for _, name := range names {
		if _, declared := item.Manifest.Dependencies.Scenarios[name]; !declared {
			return nil, fmt.Errorf("variant dependency %q is not declared in %s's dependencies.scenarios", name, item.Slug)
		}
	}
	slices.Sort(names)
	names = slices.Compact(names)
	return names, nil
}

// instanceLogName returns the name this item's lifecycle log is filed under.
// It is the instance slug ("scenario" for live, "scenario@variant" otherwise),
// which is what the log reader already resolves. Filing by the bare scenario
// slug would append a variant's lifecycle output to the live instance's log:
// the variant's own log would appear to be missing while live's log gained
// entries for work it never did.
func instanceLogName(item scenario.Scenario) string {
	return scenarioruntime.InstanceKey{Scenario: item.Slug, Variant: item.Variant}.Slug()
}

// liveFixedPorts returns the manifest's fixed ports that the instance key may
// clean up. Fixed ports are a live-only privilege (§1a / P1): a non-live
// variant never claims them, so its start and its stop must never touch them.
// Either would reach across the variant boundary and kill the live instance's
// fixed-port process.
func liveFixedPorts(manifest scenario.ServiceManifest, key scenarioruntime.InstanceKey) map[int]struct{} {
	ports := make(map[int]struct{})
	if !key.IsLive() {
		return ports
	}
	for _, portSummary := range manifest.SortedPorts() {
		if portSummary.FixedPort != nil {
			ports[*portSummary.FixedPort] = struct{}{}
		}
	}
	return ports
}

// envPortOrphanStrict disables the aggressive start-time fallback. When set
// to "true" the start path only kills listeners whose env vars positively
// identify them as this scenario's children; any other listener causes the
// usual "port already in use" error to surface so the operator can diagnose
// it. Leave unset in production — orphan children that lost env inheritance
// (node grandchildren under vite, for example) are the common real cause.
const envPortOrphanStrict = "VROOLI_PORT_ORPHAN_STRICT"

func (r *Runner) killManagedScenarioListenersContext(ctx context.Context, portsToCheck map[int]struct{}, key scenarioruntime.InstanceKey) error {
	key = key.Normalize()
	scenarioName := key.Slug()
	deps := r.runtimeDeps()
	targets := make(map[int]struct{})
	fallbackPorts := make(map[int][]int) // port -> pids seen without env match
	for port := range portsToCheck {
		inspection := deps.inspectPort(port)
		if !inspection.Inspection.Available {
			continue
		}
		for _, listener := range inspection.Listeners {
			env, err := deps.readProcessEnv(listener.PID)
			if err != nil {
				fallbackPorts[port] = append(fallbackPorts[port], listener.PID)
				continue
			}
			if !strings.EqualFold(strings.TrimSpace(env["VROOLI_LIFECYCLE_MANAGED"]), "true") {
				fallbackPorts[port] = append(fallbackPorts[port], listener.PID)
				continue
			}
			// Match on BOTH scenario and variant so orphan cleanup never reaches
			// across a scenario OR variant boundary. A listener with no
			// VROOLI_VARIANT (legacy / pre-variant process) is treated as live.
			listenerKey := scenarioruntime.InstanceKey{
				Scenario: strings.TrimSpace(env["VROOLI_SCENARIO"]),
				Variant:  strings.TrimSpace(env[scenarioruntime.EnvVariant]),
			}.Normalize()
			if listenerKey != key {
				continue
			}
			targets[listener.PID] = struct{}{}
		}
	}

	// Aggressive-fallback path: any listeners that could not be env-matched
	// are killed unless strict mode is enabled. Fixed ports are all in the
	// canonical band below 32768, so by policy no unrelated long-lived
	// process should hold them.
	if strings.EqualFold(strings.TrimSpace(os.Getenv(envPortOrphanStrict)), "true") {
		fallbackPorts = nil
	}
	for port, pids := range fallbackPorts {
		r.logWarn("Aggressive orphan kill fallback on fixed port",
			"port", port,
			"scenario", scenarioName,
			"pids", pids,
			"reason", "listener present but no VROOLI_SCENARIO env match")
		for _, pid := range pids {
			targets[pid] = struct{}{}
		}
	}

	if len(targets) == 0 {
		return nil
	}
	pids := make([]int, 0, len(targets))
	for pid := range targets {
		pids = append(pids, pid)
	}
	return r.terminatePIDs(ctx, pids)
}

func listeningPIDs(port int) ([]int, error) {
	path, err := exec.LookPath("lsof")
	if err != nil {
		return nil, nil
	}
	cmd := shell.NewCommand(path, "-tiTCP:"+strconv.Itoa(port), "-sTCP:LISTEN")
	output, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return nil, nil
		}
		return nil, err
	}

	pids := []int{}
	scanner := bufio.NewScanner(strings.NewReader(string(output)))
	for scanner.Scan() {
		pid, err := strconv.Atoi(strings.TrimSpace(scanner.Text()))
		if err == nil && pid > 0 {
			pids = append(pids, pid)
		}
	}
	return pids, scanner.Err()
}

func (r *Runner) loadScenario(name, customPath string) (scenario.Scenario, error) {
	if strings.TrimSpace(customPath) == "" {
		item, err := scenario.Load(r.Root, name, scenario.SandboxEnvFromEnv())
		if err != nil {
			if errors.Is(err, scenario.ErrNotFound) {
				return scenario.Scenario{}, fmt.Errorf("scenario %q not found", name)
			}
			return scenario.Scenario{}, err
		}
		return item, nil
	}

	resolved := customPath
	if !filepath.IsAbs(resolved) {
		abs, err := filepath.Abs(resolved)
		if err != nil {
			return scenario.Scenario{}, err
		}
		resolved = abs
	}
	servicePath := filepath.Join(resolved, repocontractmeta.ProjectConfigDir, "service.json")
	manifest, err := scenario.ReadService(servicePath)
	if err != nil {
		return scenario.Scenario{}, err
	}
	slug := name
	if slug == "" {
		slug = manifest.Service.Name
	}
	if slug == "" {
		slug = filepath.Base(resolved)
	}
	return scenario.Scenario{
		Slug:        slug,
		Path:        resolved,
		ServicePath: servicePath,
		Manifest:    manifest,
	}, nil
}

// loadScenarioVariant applies the service manifest's exact profile allowlist
// after loading the owner declaration. The caller supplies only the instance
// variant; environment values and endpoint addresses remain owner-controlled.
func (r *Runner) loadScenarioVariant(name, customPath, variant string) (scenario.Scenario, error) {
	item, err := r.loadScenario(name, customPath)
	if err != nil {
		return scenario.Scenario{}, err
	}
	return item.SelectProfile(variant)
}
