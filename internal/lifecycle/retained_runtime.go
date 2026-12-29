package lifecycle

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"

	apilifecycle "github.com/vrooli/api-core/lifecycle"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/lifecycle/retainedruntime"
	"github.com/vrooli/vrooli/internal/scenario"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

// runtimeReleaseStore is the lifecycle's artifact owner, not a second process
// launcher. It retains code only; namespaces, credentials and data stay canonical.
func (r *Runner) runtimeReleaseStore() *retainedruntime.Store {
	state, err := repocontract.RuntimeHomeEntryPath(r.Home, repocontract.HomeKeyState)
	if err != nil {
		// Keep the historical layout when the contract is unreachable; the
		// store's own operations report the resulting path in their errors.
		state = filepath.Join(r.Home, "state")
	}
	return retainedruntime.NewStore(filepath.Join(state, "scenario-releases"))
}

func (r *Runner) SelectedRuntimeReleaseID(ctx context.Context, name string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	key, err := scenarioruntime.ParseInstanceKey(name, "")
	if err != nil {
		return "", err
	}
	selection, err := r.runtimeReleaseStore().ReadSelection(key.Scenario, key.Variant)
	return selection.ReleaseID, err
}

// CaptureRuntimeRelease preserves today's declared artifact closure. It does not
// retrospectively prove loaded interpreted modules, healthy recovery, or database
// compatibility. Those remain qualification obligations of the scenario owner.
func (r *Runner) CaptureRuntimeRelease(ctx context.Context, name, customPath, artifactDir string) (retainedruntime.Release, error) {
	key, err := scenarioruntime.ParseInstanceKey(name, "")
	if err != nil {
		return retainedruntime.Release{}, err
	}
	unlock, err := r.acquireScenarioLock(key.Slug())
	if err != nil {
		return retainedruntime.Release{}, err
	}
	defer func() { unlock() }()
	item, err := r.loadScenarioVariant(key.Scenario, customPath, key.Variant)
	if err != nil {
		return retainedruntime.Release{}, err
	}
	store := r.runtimeReleaseStore()
	if err := ctx.Err(); err != nil {
		return retainedruntime.Release{}, err
	}
	selection, err := store.ReadSelection(key.Scenario, key.Variant)
	if err != nil {
		return retainedruntime.Release{}, err
	}
	if selection.ReleaseID != "" && artifactDir == "" {
		release, err := store.Verify(ctx, key.Scenario, key.Variant, selection.ReleaseID)
		if err != nil {
			return retainedruntime.Release{}, err
		}
		if _, err = r.bindRetainedRuntime(item, release); err != nil {
			return retainedruntime.Release{}, fmt.Errorf("selected runtime binding validation: %w", err)
		}
		return release, nil
	}
	view, prior, err := r.runtimeCaptureView(ctx, item, selection, artifactDir != "")
	if err != nil {
		return retainedruntime.Release{}, err
	}
	manifest, err := os.ReadFile(item.ServicePath)
	if err != nil {
		return retainedruntime.Release{}, err
	}
	forbidden := []string{"data", "logs", "tmp", "api/data"}
	for _, c := range item.Manifest.Components {
		for _, p := range append(append([]string(nil), c.Run.DataDirs...), c.Run.LogDir) {
			if strings.TrimSpace(p) != "" {
				forbidden = append(forbidden, filepath.ToSlash(filepath.Clean(p)))
			}
		}
	}
	if artifactDir != "" {
		// Staged bytes do not depend on the serving files. Do not hold up an
		// emergency lifecycle action while the store copies the private tree.
		unlock()
		unlock = func() {}
	}
	release, err := store.Capture(ctx, retainedruntime.CaptureSpec{
		Scenario:              key.Scenario,
		Variant:               key.Variant,
		SourceDir:             item.Path,
		ArtifactDir:           artifactDir,
		BuildIdentity:         view.Instance.BuildIdentity,
		SourceRuntimeIdentity: view.Instance.InstanceID,
		ServiceManifest:       manifest,
		ForbiddenPaths:        forbidden,
		MatchArtifactClosure:  prior,
	})
	if err != nil {
		return release, err
	}
	if artifactDir != "" {
		lock, err := r.acquireScenarioLock(key.Slug())
		if err != nil {
			return release, err
		}
		unlock = lock
		currentSelection, err := store.ReadSelection(key.Scenario, key.Variant)
		if err != nil {
			return release, err
		}
		if currentSelection != selection {
			return release, fmt.Errorf("runtime release selection changed during staged capture")
		}
		current, err := r.loadScenarioVariant(key.Scenario, customPath, key.Variant)
		if err != nil {
			return release, err
		}
		observed, observedPrior, err := r.runtimeCaptureView(ctx, current, currentSelection, true)
		if err != nil {
			return release, fmt.Errorf("recheck staged capture: %w", err)
		}
		if observedPrior.ID != prior.ID {
			return release, fmt.Errorf("runtime launch/data policy changed during staged capture")
		}
		if observed.Instance.InstanceID != view.Instance.InstanceID || observed.Instance.BuildIdentity != view.Instance.BuildIdentity ||
			observed.Instance.Generation != view.Instance.Generation || observed.Instance.StartOperationID != view.Instance.StartOperationID ||
			!maps.Equal(observed.Ports, view.Ports) {
			return release, fmt.Errorf("serving instance changed during staged capture")
		}
		item = current
	}
	if _, err = r.bindRetainedRuntime(item, release); err != nil {
		return release, fmt.Errorf("captured bytes remain unselected: %w", err)
	}
	// Reacquired after staged capture. No selection or rollback can race
	// withdrawal while this scenario lock is held.
	if err := store.RetainAfterCapture(ctx, release, func() ([]string, error) {
		registry, err := r.runtimeDeps().runtimeRegistry(ctx, r.Home)
		if err != nil {
			return nil, err
		}
		defer registry.Close()
		reader, ok := registry.(interface {
			RuntimeReleaseReferences(context.Context, string, string) ([]string, error)
		})
		if !ok {
			return nil, errors.New("registry cannot enumerate release references")
		}
		return reader.RuntimeReleaseReferences(ctx, key.Scenario, key.Variant)
	}); err != nil {
		r.logWarn("Runtime captured but retention incomplete", "scenario", key.Slug(), "reason", err.Error())
	}
	return release, nil
}

// runtimeCaptureView observes serving identity under the lifecycle lock. Only
// staged capture may use an already-running release whose launch policy changed.
// In that case the new archive must carry exactly the verified old closure.
func (r *Runner) runtimeCaptureView(ctx context.Context, item scenario.Scenario, selection retainedruntime.Selection, staged bool) (registryRuntimeView, retainedruntime.Release, error) {
	var prior retainedruntime.Release
	serving := item
	if selection.ReleaseID == "" {
		dir, err := r.effectiveSourceDir(item)
		if err != nil {
			return registryRuntimeView{}, prior, err
		}
		if dir != item.Path {
			return registryRuntimeView{}, prior, fmt.Errorf("capture runtime requires the canonical source, not a baseline split")
		}
	} else {
		release, err := r.verifyRuntimeSelection(ctx, item, selection)
		if err != nil {
			return registryRuntimeView{}, prior, err
		}
		serving, err = r.bindRetainedRuntime(item, release)
		if err != nil {
			if !staged || !errors.Is(err, errRetainedServicePolicyChanged) {
				return registryRuntimeView{}, prior, err
			}
			prior = release
			serving.SourceDir = release.RuntimeDir
		}
	}
	view, err := r.lookupRegistryRuntime(ctx, serving)
	if err != nil {
		return registryRuntimeView{}, prior, err
	}
	instance := view.Instance
	if !view.Authoritative || instance.Status != scenarioruntime.StatusRunning || instance.BuildIdentity == "" {
		return registryRuntimeView{}, prior, fmt.Errorf("capture runtime requires an authoritative running instance with recorded build identity")
	}
	if staged && (filepath.Clean(instance.WorkingDir) != filepath.Clean(serving.SourcePath()) || instance.RuntimeReleaseID != selection.ReleaseID ||
		selection.ReleaseID != "" && (instance.RuntimeReleaseOperationID != selection.OperationID || !validRetainedReleaseIdentity(selection.ReleaseID, instance.BuildIdentity))) {
		return registryRuntimeView{}, prior, fmt.Errorf("serving runtime does not match the current capture source or retained selection")
	}
	if prior.ID != "" {
		// A changed manifest must still prove the exact old process is healthy.
		if instance.RuntimeReleaseOperationID == "" || instance.StartOperationID == "" ||
			!r.registryRuntimeServingHealthy(ctx, serving, view, true) {
			return registryRuntimeView{}, prior, fmt.Errorf("staged capture under changed policy requires healthy serving release identity")
		}
	} else if !r.isRegistryRuntimeServingHealthy(serving, view) {
		return registryRuntimeView{}, prior, fmt.Errorf("capture runtime requires current serving health; capture is not a recovery qualification")
	}
	return view, prior, nil
}

func (r *Runner) VerifyRuntimeRelease(ctx context.Context, name, id string) (retainedruntime.Release, error) {
	key, err := scenarioruntime.ParseInstanceKey(name, "")
	if err != nil {
		return retainedruntime.Release{}, err
	}
	release, err := r.runtimeReleaseStore().Verify(ctx, key.Scenario, key.Variant, id)
	if err != nil {
		return retainedruntime.Release{}, err
	}
	// The verified release owns its capture source path, including captures made
	// with --path. Byte hashes alone do not validate current owner compatibility
	// or Node resolution outside the immutable tree.
	item, err := r.loadScenarioVariant(key.Scenario, release.SourceDir, key.Variant)
	if err != nil {
		return retainedruntime.Release{}, err
	}
	if _, err = r.bindRetainedRuntime(item, release); err != nil {
		return retainedruntime.Release{}, fmt.Errorf("retained runtime binding validation: %w", err)
	}
	return release, nil
}

// selectRequestedRuntime is called under the ordinary scenario lock, after the
// durable start operation exists and before any build, provider fence or stop.
func (r *Runner) selectRequestedRuntime(name string, opts StartOptions) (retainedruntime.SelectionChange, error) {
	if opts.RetainedReleaseID == "" {
		if opts.ExpectedRetainedReleaseID != "" {
			return retainedruntime.SelectionChange{}, fmt.Errorf("expected runtime release requires an explicit selection")
		}
		return retainedruntime.SelectionChange{}, nil
	}
	if opts.ExpectedRetainedReleaseID == "" {
		return retainedruntime.SelectionChange{}, fmt.Errorf("runtime release selection requires its expected current release (source when none)")
	}
	if opts.lifecycleOperationID == "" {
		return retainedruntime.SelectionChange{}, fmt.Errorf("runtime release selection requires a durable start-operation identity")
	}
	id, expected := opts.RetainedReleaseID, opts.ExpectedRetainedReleaseID
	if id == "source" {
		id = ""
	}
	if expected == "source" {
		expected = ""
	}
	if id != "" && opts.ForceSetup {
		return retainedruntime.SelectionChange{}, fmt.Errorf("retained runtime cannot be rebuilt; select source explicitly first")
	}
	item, err := r.loadScenarioVariant(name, opts.CustomPath, opts.Variant)
	if err != nil {
		return retainedruntime.SelectionChange{}, err
	}
	if err := r.checkRuntimeEngagement(name); err != nil {
		return retainedruntime.SelectionChange{}, err
	}
	return r.runtimeReleaseStore().SelectBound(ctxOrBackground(opts.Context), name, opts.Variant, id, expected, opts.lifecycleOperationID, func(release retainedruntime.Release) error {
		_, err := r.bindRetainedRuntime(item, release)
		return err
	})
}

// Re-read owner policy after failure. A previously valid binding may no
// longer be safe, even when the stored artifact is byte-for-byte intact.
func (r *Runner) restoreRuntimeSelection(ctx context.Context, change retainedruntime.SelectionChange, customPath string) (retainedruntime.Selection, error) {
	return r.runtimeReleaseStore().RollbackPrevious(ctx, change, func(prior retainedruntime.Release) error {
		item, err := r.loadScenarioVariant(prior.Scenario, customPath, prior.Variant)
		if err != nil {
			return err
		}
		if err := r.checkRuntimeEngagement(prior.Scenario); err != nil {
			return err
		}
		_, err = r.bindRetainedRuntime(item, prior)
		return err
	})
}

// retainedSourceLayout resolves a durable selection without mutating it. A
// missing/tampered release fails closed; it never falls back to the dirty source.
func (r *Runner) retainedSourceLayout(item scenario.Scenario) (scenario.Scenario, bool, error) {
	key := scenarioruntime.InstanceKey{Scenario: item.Slug, Variant: item.Variant}.Normalize()
	selection, err := r.runtimeReleaseStore().ReadSelection(key.Scenario, key.Variant)
	if err != nil {
		return item, false, err
	}
	if selection.ReleaseID == "" {
		if item.RetainedReleaseID != "" {
			data, readErr := os.ReadFile(item.ServicePath)
			if readErr != nil {
				return item, false, readErr
			}
			var manifest scenario.ServiceManifest
			if readErr = json.Unmarshal(data, &manifest); readErr != nil {
				return item, false, readErr
			}
			item.Manifest, item.SourceDir = manifest, ""
			item.RetainedReleaseID, item.RetainedBuildIdentity = "", ""
			item.RetainedSelectionOperationID = ""
		}
		return item, false, nil
	}
	release, err := r.verifyRuntimeSelection(context.Background(), item, selection)
	if err != nil {
		return item, false, err
	}
	item, err = r.bindRetainedRuntime(item, release)
	item.RetainedSelectionOperationID = selection.OperationID
	return item, true, err
}

func (r *Runner) checkRuntimeEngagement(name string) error {
	if r.Engagements == nil {
		return nil
	}
	info, engaged, err := r.Engagements.Engagement(name)
	if err != nil {
		return err
	}
	if engaged || info.Slug != "" {
		return fmt.Errorf("runtime release selection conflicts with a baseline engagement")
	}
	return nil
}

func (r *Runner) verifyRuntimeSelection(ctx context.Context, item scenario.Scenario, selection retainedruntime.Selection) (retainedruntime.Release, error) {
	if err := r.checkRuntimeEngagement(item.Slug); err != nil {
		return retainedruntime.Release{}, err
	}
	return r.runtimeReleaseStore().Verify(ctx, selection.Scenario, selection.Variant, selection.ReleaseID)
}

func normalizedJSON(data []byte) ([]byte, error) {
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, err
	}
	return json.Marshal(v)
}

var errRetainedServicePolicyChanged = errors.New("runtime launch/data policy changed; owner compatibility review is required before selecting this release")

func (r *Runner) bindRetainedRuntime(item scenario.Scenario, release retainedruntime.Release) (scenario.Scenario, error) {
	if filepath.Clean(item.Path) != filepath.Clean(release.SourceDir) {
		return item, fmt.Errorf("retained runtime belongs to a different canonical scenario path")
	}
	if release.BuildIdentity == "" {
		return item, fmt.Errorf("retained runtime lacks its original build identity")
	}
	current, err := os.ReadFile(item.ServicePath)
	if err != nil {
		return item, err
	}
	a, err := normalizedJSON(current)
	if err != nil {
		return item, err
	}
	hash := sha256.Sum256(a)
	if hex.EncodeToString(hash[:]) != release.ServiceManifestSHA256 {
		return item, errRetainedServicePolicyChanged
	}
	var contract struct {
		Version       int    `json:"version"`
		StateContract string `json:"state_contract"`
	}
	declaration := filepath.Join(item.Path, ".vrooli", "runtime-release.json")
	info, err := os.Lstat(declaration)
	if err != nil {
		return item, err
	}
	if !info.Mode().IsRegular() {
		return item, fmt.Errorf("runtime closure declaration must be a regular file")
	}
	data, err := os.ReadFile(declaration)
	if err != nil {
		return item, err
	}
	if err = json.Unmarshal(data, &contract); err != nil {
		return item, err
	}
	if contract.Version != 1 || strings.TrimSpace(contract.StateContract) == "" || contract.StateContract != release.StateContract {
		return item, fmt.Errorf("runtime state compatibility contract changed or is absent; data is never restored by artifact recovery")
	}
	var frozen scenario.ServiceManifest
	if err = json.Unmarshal(current, &frozen); err != nil {
		return item, err
	}
	item.SourceDir = release.RuntimeDir
	if err := bindRetainedStartHooks(&frozen, release); err != nil {
		return item, err
	}
	if _, set := frozen.Environment[apilifecycle.RetainedSidecarsEnv]; set {
		return item, fmt.Errorf("retained runtime manifest sets the lifecycle-owned sidecar environment")
	}
	item.Manifest = frozen
	interpreters := map[string]string{}
	for _, v := range release.Interpreters {
		interpreters[v.Command] = v.Path
	}
	for name, c := range item.Manifest.Components {
		if len(c.Run.DataDirs) != 0 || strings.TrimSpace(c.Run.LogDir) != "" {
			return item, fmt.Errorf("component %s declares relative mutable directories; qualify canonical external state before retaining this runtime", name)
		}
		if !retainedComponentConditionSupported(name, c) {
			return item, fmt.Errorf("component %s has unsupported conditional runtime code", name)
		}
		if _, set := c.Run.Env[apilifecycle.RetainedSidecarsEnv]; set {
			return item, fmt.Errorf("component %s sets the lifecycle-owned retained sidecar environment", name)
		}
		spec, ok := builderRegistry[strings.TrimSpace(c.Build.Kind)]
		if !ok || spec.Reserved {
			return item, fmt.Errorf("component %s has unsupported runtime artifact builder", name)
		}
		targets, e := componentBuildTargets(name, item.SourcePath(), item.Slug, c, spec, runtimeGOOS(), item.Variant)
		if e != nil {
			return item, e
		}
		for _, target := range targets {
			if e := retainedPathInside(item.SourcePath(), target.Output); e != nil {
				return item, fmt.Errorf("component %s output: %w", name, e)
			}
			if _, e = os.Stat(target.Output); e != nil {
				return item, fmt.Errorf("component %s runtime artifact absent: %w", name, e)
			}
		}
		if isAssetComponent(c) {
			if c.Run.SupervisedBy != "" {
				return item, fmt.Errorf("retained build-only component %s cannot be supervised", name)
			}
			continue
		}
		cwd, e := componentWorkingDir(item.SourcePath(), c.Run.CWD)
		if e != nil {
			return item, e
		}
		if fi, e := os.Stat(cwd); e != nil || !fi.IsDir() {
			return item, fmt.Errorf("component %s runtime working directory is absent", name)
		}
		if e := retainedPathInside(item.SourcePath(), cwd); e != nil {
			return item, fmt.Errorf("component %s cwd: %w", name, e)
		}
		if len(c.Run.Argv) == 0 {
			return item, fmt.Errorf("component %s has no runtime command", name)
		}
		command := c.Run.Argv[0]
		if owner := c.Run.SupervisedBy; owner != "" {
			parent, exists := item.Manifest.Components[owner]
			if owner == name || !exists || isAssetComponent(parent) || parent.Run.SupervisedBy != "" {
				return item, fmt.Errorf("component %s requires a directly managed retained supervisor", name)
			}
			if c.Role != "sidecar" || command != "node" || len(c.Run.Argv) != 2 {
				return item, fmt.Errorf("component %s requires a retained Node sidecar entry", name)
			}
			for _, key := range []string{"NODE_OPTIONS", "NODE_PATH"} {
				if parent.Run.Env[key] != "" {
					return item, fmt.Errorf("supervisor %s cannot override the retained Node loader with %s", owner, key)
				}
			}
		}
		if command == "{{bin."+name+"}}" {
			if len(targets) == 0 {
				return item, fmt.Errorf("component %s has no retained executable", name)
			}
			if e := validateRetainedNativeExecutable(targets[0].Output); e != nil {
				return item, fmt.Errorf("component %s: %w", name, e)
			}
			if info, e := os.Stat(targets[0].Output); e != nil || !recognizeArtifact(targets[0].Output, info).Runnable {
				return item, fmt.Errorf("component %s retained executable is not runnable", name)
			}
		} else if pinned, ok := interpreters[command]; ok {
			if e := validateRetainedNativeExecutable(pinned); e != nil {
				return item, fmt.Errorf("component %s interpreter: %w", name, e)
			}
			if command != "node" {
				return item, fmt.Errorf("component %s interpreter %s has no qualified runtime packaging contract", name, command)
			}
			for _, key := range []string{"NODE_OPTIONS", "NODE_PATH"} {
				if os.Getenv(key) != "" || frozen.Environment[key] != "" || c.Run.Env[key] != "" {
					return item, fmt.Errorf("component %s cannot use external Node loader override %s", name, key)
				}
			}
			c.Run.Argv = append([]string(nil), c.Run.Argv...)
			c.Run.Argv[0] = pinned
			if len(c.Run.Argv) < 2 || strings.HasPrefix(c.Run.Argv[1], "-") {
				return item, fmt.Errorf("component %s interpreter requires a retained entry file, not inline code", name)
			}
			entry := c.Run.Argv[1]
			if entry == "{{bin."+name+"}}" && len(targets) != 0 {
				entry, e = filepath.Rel(cwd, targets[0].Output)
				if e != nil {
					return item, fmt.Errorf("component %s runtime entry: %w", name, e)
				}
			}
			if filepath.IsAbs(entry) || strings.ContainsAny(entry, "$\x00") || strings.Contains(entry, "{{") {
				return item, fmt.Errorf("component %s interpreter entry must be a literal retained relative path", name)
			}
			script := filepath.Join(cwd, entry)
			relative, e := filepath.Rel(item.SourcePath(), script)
			if e != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
				return item, fmt.Errorf("component %s interpreter entry escapes retained runtime", name)
			}
			if info, e := os.Stat(script); e != nil || !info.Mode().IsRegular() {
				return item, fmt.Errorf("component %s interpreter entry is missing", name)
			}
			if e := retainedPathInside(item.SourcePath(), script); e != nil {
				return item, e
			}
			if e := validateRetainedNodeRuntime(item.SourcePath(), cwd, script); e != nil {
				return item, fmt.Errorf("component %s Node closure: %w", name, e)
			}
			c.Run.Argv = append([]string{pinned, "--no-global-search-paths", script}, c.Run.Argv[2:]...)
		} else {
			return item, fmt.Errorf("component %s runtime command is not a retained binary or pinned interpreter", name)
		}
		item.Manifest.Components[name] = c
	}
	item.RetainedReleaseID = release.ID
	item.RetainedBuildIdentity = "sha256:" + release.ID
	item.RetainedArtifactBuildIdentity = release.BuildIdentity
	return item, nil
}

var retainedEnvGateName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func retainedComponentConditionSupported(name string, c scenario.Component) bool {
	condition := c.Run.Condition
	if condition == nil {
		return true
	}
	return c.Role == "sidecar" && c.Run.SupervisedBy == "" &&
		len(c.Run.Argv) == 1 && c.Run.Argv[0] == "{{bin."+name+"}}" &&
		retainedEnvGateName.MatchString(condition.EnvSet) &&
		reflect.DeepEqual(condition, &scenario.Condition{EnvSet: condition.EnvSet})
}

func retainedSidecarEnvironment(item scenario.Scenario, owner string) (string, error) {
	launches := make(map[string]apilifecycle.RetainedSidecarLaunch)
	for name, child := range item.Manifest.Components {
		if child.Run.SupervisedBy != owner {
			continue
		}
		cwd, err := componentWorkingDir(item.SourcePath(), child.Run.CWD)
		if err != nil {
			return "", err
		}
		launches[name] = apilifecycle.RetainedSidecarLaunch{Argv: child.Run.Argv, CWD: cwd}
	}
	if len(launches) == 0 {
		return "", nil
	}
	data, err := json.Marshal(launches)
	return string(data), err
}

// Binding preserves the frozen argv and limits executable hooks to advisory
// foreground startup commands. Their operational dependencies and effects
// remain the scenario owner's responsibility.
func bindRetainedStartHooks(manifest *scenario.ServiceManifest, release retainedruntime.Release) error {
	for _, phase := range []*scenario.Phase{&manifest.Lifecycle.Develop, &manifest.Lifecycle.Production, &manifest.Lifecycle.Stop} {
		for i, step := range phase.Steps {
			if step.Condition != nil {
				return fmt.Errorf("retained runtime does not support conditional lifecycle hooks: %s", step.Name)
			}
			if len(step.Exec) == 0 {
				continue
			}
			command := step.Exec[0]
			if command == "" || command == "." || command == ".." || strings.ContainsAny(command, "/\\$\x00") || strings.Contains(command, "{{") {
				return fmt.Errorf("retained start hook %q requires a literal command name", step.Name)
			}
			relative := "bin/" + command
			if !slices.Contains(release.Paths, relative) || phase == &manifest.Lifecycle.Stop ||
				step.Background || stepOnError(step) != onErrorContinue || step.Retry != nil ||
				step.Timeout != 0 || step.CWD != "" || len(step.Env) != 0 || len(step.Environment) != 0 {
				return fmt.Errorf("retained lifecycle hook %q requires a pinned foreground startup command with on_error=continue", step.Name)
			}
			if _, _, isComponent := componentForStep(*manifest, step.Name); isComponent {
				return fmt.Errorf("retained lifecycle hook %q collides with a component", step.Name)
			}
			for _, arg := range step.Exec[1:] {
				if strings.ContainsAny(arg, "$\x00") || strings.Contains(arg, "{{") {
					return fmt.Errorf("retained start hook %q requires literal arguments", step.Name)
				}
			}
			executable := filepath.Join(release.RuntimeDir, filepath.FromSlash(relative))
			info, err := os.Lstat(executable)
			if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
				return fmt.Errorf("retained start hook %q requires an executable regular file", step.Name)
			}
			if err := retainedPathInside(release.RuntimeDir, executable); err != nil {
				return err
			}
			if err := validateRetainedNativeExecutable(executable); err != nil {
				return fmt.Errorf("retained start hook %q: %w", step.Name, err)
			}
			step.Exec = append([]string{executable}, step.Exec[1:]...)
			phase.Steps[i] = step
		}
	}
	return nil
}

// retainedPathInside checks physical paths, not only lexical declarations. A
// supported component never resolves an output, entry file or cwd outside the
// exact tree whose content was verified.
func retainedPathInside(root, path string) error {
	r, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	p, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(r, p)
	if err != nil || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("runtime path escapes retained tree: %s", path)
	}
	return nil
}
