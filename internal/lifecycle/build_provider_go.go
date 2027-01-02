package lifecycle

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/vrooli/internal/buildinfo"
	"github.com/vrooli/vrooli/internal/buildrepair"
	"github.com/vrooli/vrooli/internal/scenario"
)

// One instance serves one component resolution. All outputs observe the
// same content digest for a shared file. Nothing survives into a subsequent
// query, a compiler invocation, or the independent publication guards.
type goProvider struct{ watches *closureFingerprinter }

func (goProvider) keys(s BuilderSpec, d hostProbeDeps) map[string]string {
	return goBuildKeyInputs(d, strings.Join(s.Build, " "))
}

func (goProvider) check(b buildRequest) error {
	if !b.spec.StagedOutput {
		return fmt.Errorf("component %s Go output must be staged to verify compiler inputs before publication", b.name)
	}
	return nil
}

func (goProvider) sharedSources(ctx context.Context, b buildRequest, c *sharedRootCollector) error {
	targets, err := componentBuildTargets(b.name, c.scenarioDir, b.item.Slug, b.component, b.spec, runtimeGOOS(), b.item.Variant)
	if err != nil {
		return fmt.Errorf("component %s targets: %w", b.name, err)
	}
	for _, target := range targets {
		invocation, err := componentGoBuildInvocation(b.root, b.item, b.component, target, target.Output, b.env)
		if err != nil {
			return fmt.Errorf("component %s target %s invocation: %w", b.name, target.Entry, err)
		}
		if err := c.addGoClosure(ctx, b.name, invocation); err != nil {
			return err
		}
	}
	return nil
}

func (p *goProvider) inputs(ctx context.Context, b buildRequest, target componentBuildTarget) (targetInputs, error) {
	invocation, err := componentGoBuildInvocation(b.root, b.item, b.component, target, target.Output, b.env)
	if err != nil {
		return targetInputs{}, err
	}
	if invocation.MultiOutput && !b.deps.disableClosureCache && p.watches == nil {
		p.watches = newClosureFingerprinter(b.deps)
	}
	root := compilerSnapshotRootForItem(b.root, b.item, invocation.Dir)
	projection, err := resolveGoProjection(ctx, invocation, root, b.deps, p.watches)
	if err != nil {
		return targetInputs{}, fmt.Errorf("resolve exact Go compiler closure: %w", err)
	}
	keys := map[string]string{"go_invocation": projection.InvocationFingerprint, "go_compiler_closure": projection.ClosureFingerprint, "go_compiler_authority": projection.AuthorityFingerprint}
	if invocation.SourceIdentity != "" {
		keys["embedded_source_identity"] = invocation.SourceIdentity
	}
	return targetInputs{contextRoot: root, files: projection.RepositoryFiles, skip: []string{filepath.Base(target.Output)}, keys: keys}, nil
}

func (goProvider) build(ctx context.Context, b stagedBuild, run func(scenario.PhaseStep) error) error {
	invocation, err := componentGoBuildInvocation(b.root, b.item, b.component, b.target, b.output, b.env)
	if err != nil {
		return fmt.Errorf("prepare Go build invocation for component %s: %w", b.name, err)
	}
	// Compare the reproducible invocation before replacing GOENV with the
	// private copy. Both compiler checks must bypass the durable cache.
	if goBuildInvocationFingerprint(invocation, b.deps) != b.stamp.KeyInputs["go_invocation"] {
		return fmt.Errorf("component %s pre-build invocation changed for %s", b.name, b.target.Output)
	}
	invocation, pinned, err := pinGoBuildInvocationEnvironment(ctx, b.root, invocation)
	if err != nil {
		return fmt.Errorf("component %s pin Go environment: %w", b.name, err)
	}
	defer os.RemoveAll(pinned)
	b.deps.disableClosureCache = true
	root := b.stamp.Spec.ContextRoot
	before, err := goListFreshnessProjectionForInvocationContext(ctx, invocation, root, b.deps)
	if err != nil {
		return fmt.Errorf("component %s pre-build compiler closure: %w", b.name, err)
	}
	if b.stamp.KeyInputs["go_compiler_closure"] != before.ClosureFingerprint || b.stamp.KeyInputs["go_compiler_authority"] != before.AuthorityFingerprint {
		return fmt.Errorf("component %s pre-build compiler context did not match the freshness stamp for %s", b.name, b.target.Output)
	}
	if root != b.root {
		allowUnfrozen := b.capture.CaptureID != "" && !b.capture.SharedSourcesFrozen
		if err := bindServingCompilerInputs(root, b.root, b.item.SourcePath(), allowUnfrozen, &before); err != nil {
			return fmt.Errorf("component %s immutable compiler snapshot: %w", b.name, err)
		}
	}
	snapshot, err := captureGoBuildInputs(ctx, root, invocation, before)
	if err != nil {
		return fmt.Errorf("component %s immutable compiler snapshot: %w", b.name, err)
	}
	defer snapshot.Remove(context.WithoutCancel(ctx))
	step, err := snapshot.buildStep(invocation)
	if err != nil {
		return fmt.Errorf("component %s: %w", b.name, err)
	}
	if err := run(step); err != nil {
		drift := diagnoseGoModuleDrift(ctx, invocation)
		if len(drift) == 0 {
			return err
		}
		repair, repairErr := buildrepair.Recover(ctx, b.root, invocation.Dir, strings.Join(drift, "\n"))
		if repairErr != nil {
			return fmt.Errorf("%w; automatic repair %s failed: %v", err, repair.Action, repairErr)
		}
		if repair.Changed {
			return &buildrepair.RetryError{Action: repair.Action}
		}
		return fmt.Errorf("%w; go.mod/go.sum lag the module's import closure (%s), usually because a shared in-repo package gained a dependency; run scenario-dependency-analyzer deps reconcile --scenario %s --apply", err, strings.Join(drift, "; "), b.item.Slug)
	}
	if err := snapshot.Validate(); err != nil {
		return fmt.Errorf("component %s immutable compiler snapshot validation: %w", b.name, err)
	}
	after, err := goListFreshnessProjectionForInvocationContext(ctx, invocation, root, b.deps)
	if err != nil {
		return fmt.Errorf("component %s post-build compiler closure: %w", b.name, err)
	}
	if after.ClosureFingerprint != before.ClosureFingerprint || after.AuthorityFingerprint != before.AuthorityFingerprint {
		return fmt.Errorf("component %s compiler inputs changed during build for target %s; staged output discarded", b.name, b.target.Output)
	}
	return nil
}

func (buildSnapshot *goBuildInputSnapshot) buildStep(goInvocation goBuildInvocation) (scenario.PhaseStep, error) {
	stepEnv := make(map[string]string, len(goInvocation.Env))
	for _, entry := range buildinfo.SnapshotCompileEnvironment(goInvocation.Env) {
		if key, value, ok := strings.Cut(entry, "="); ok {
			stepEnv[key] = value
		}
	}
	stepEnv["GOROOT"] = buildSnapshot.GoRootDir
	stepEnv["GOMODCACHE"] = buildSnapshot.ModuleCacheDir
	stepEnv["GOENV"] = buildSnapshot.GoEnvConfigPath
	includes := []string{"-nostdinc"}
	for _, dir := range buildSnapshot.NativeIncludeDirs {
		includes = append(includes, "-isystem", dir)
	}
	for _, key := range []string{"CGO_CFLAGS", "CGO_CXXFLAGS"} {
		if err := appendCompilerFlags(stepEnv, key, includes...); err != nil {
			return scenario.PhaseStep{}, err
		}
	}
	for _, dir := range buildSnapshot.NativeLinkDirs {
		if err := appendCompilerFlags(stepEnv, "CGO_LDFLAGS", "-L"+dir, "-B"+dir+string(filepath.Separator)); err != nil {
			return scenario.PhaseStep{}, err
		}
	}
	argv := append([]string(nil), goInvocation.BuildArgv...)
	argv[0] = buildinfo.CompilerSnapshotGoCommand(buildSnapshot.Dir)
	return scenario.PhaseStep{Exec: argv, Env: stepEnv, CWD: filepath.ToSlash(buildSnapshot.WorkDir), InternalAbsoluteCWD: true}, nil
}

// cmd/go parses flags with cmd/internal/quoted.Split. Quote whole tokens
// (including -L or -B), leaving already encoded user flags intact. That
// parser has no escape syntax for a token containing both quote characters.
func appendCompilerFlags(env map[string]string, key string, args ...string) error {
	var flags strings.Builder
	flags.WriteString(env[key])
	for _, arg := range args {
		if flags.Len() > 0 {
			flags.WriteByte(' ')
		}
		switch {
		case !strings.ContainsAny(arg, " \t\n\r'\""):
			flags.WriteString(arg)
		case !strings.ContainsRune(arg, '\''):
			flags.WriteString("'" + arg + "'")
		case !strings.ContainsRune(arg, '"'):
			flags.WriteString("\"" + arg + "\"")
		default:
			return fmt.Errorf("%s argument %q contains both quote characters and cannot be represented safely", key, arg)
		}
	}
	env[key] = flags.String()
	return nil
}
