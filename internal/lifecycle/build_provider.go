package lifecycle

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/vrooli/internal/scenario"
)

// A provider derives the inputs and executes a target in its assigned staging
// area. Admission, retries, cancellation and publication belong to the runner.
type buildProvider interface {
	keys(BuilderSpec, hostProbeDeps) map[string]string
	inputs(context.Context, buildRequest, componentBuildTarget) (targetInputs, error)
	check(buildRequest) error
	build(context.Context, stagedBuild, func(scenario.PhaseStep) error) error
	sharedSources(context.Context, buildRequest, *sharedRootCollector) error
}

type buildRequest struct {
	root, dir, name string
	item            scenario.Scenario
	component       scenario.Component
	spec            BuilderSpec
	env             map[string]string
	deps            hostProbeDeps
}

type stagedBuild struct {
	buildRequest
	target       componentBuildTarget
	output, mode string
	stamp        artifactFreshness
	capture      EngagementInfo
}

type targetInputs struct {
	contextRoot string
	files, skip []string
	keys        map[string]string
}

// Keep the registry's published resolver names, including the closure name
// consumed by scenario-dependency-analyzer. Unknown pairs must never fall
// through to a weaker file-only freshness check.
func (s BuilderSpec) provider() (buildProvider, error) {
	switch {
	case s.ClosureResolver == closureResolverGoList && s.KeyResolver == "go_env":
		return &goProvider{}, nil
	case s.ClosureResolver == "" && s.KeyResolver == "node":
		return nodeProvider{}, nil
	case s.ClosureResolver == "" && s.KeyResolver == "protoc_descriptor":
		return descriptorProvider{}, nil
	case s.ClosureResolver == "" && s.KeyResolver == "python":
		return commandProvider{versions: pythonBuildKeyInputs}, nil
	case s.ClosureResolver == "" && s.KeyResolver == "":
		return commandProvider{}, nil
	}
	return nil, fmt.Errorf("builder %q has unsupported key and closure resolvers %q, %q", s.Kind, s.KeyResolver, s.ClosureResolver)
}

type commandProvider struct {
	versions func(hostProbeDeps) map[string]string
}

func (p commandProvider) keys(_ BuilderSpec, deps hostProbeDeps) map[string]string {
	if p.versions != nil {
		return p.versions(deps)
	}
	return map[string]string{}
}

func (commandProvider) check(buildRequest) error { return nil }

func (commandProvider) sharedSources(context.Context, buildRequest, *sharedRootCollector) error {
	return nil
}

func (commandProvider) build(_ context.Context, b stagedBuild, run func(scenario.PhaseStep) error) error {
	argv := b.spec.BuildArgv(b.mode)
	if b.spec.StagedOutput {
		argv = append(argv, b.spec.StageArgs...)
	}
	if len(argv) == 0 {
		return fmt.Errorf("component %s has no build command", b.name)
	}
	stageDir := b.output
	if !b.spec.StageDirectory {
		stageDir = filepath.Dir(stageDir)
	}
	replace := strings.NewReplacer("{dir}", b.component.Build.Dir, "{scenario}", b.item.Slug, "{component}", b.name, "{entry}", b.target.Entry, "{output}", b.output, "{stage_output_dir}", stageDir)
	for i, v := range argv {
		argv[i] = replace.Replace(v)
	}
	return run(scenario.PhaseStep{Exec: argv, CWD: filepath.ToSlash(b.component.Build.Dir), Env: cloneStringMap(b.spec.Environment)})
}

type nodeProvider struct{ commandProvider }

func (nodeProvider) keys(_ BuilderSpec, deps hostProbeDeps) map[string]string {
	return uiBuildKeyInputs(deps)
}

func (nodeProvider) check(b buildRequest) error {
	if _, err := os.Stat(filepath.Join(b.dir, "package.json")); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	drift, err := checkNodeLockfileDrift(b.dir)
	if err != nil {
		return fmt.Errorf("component %s dependency drift check: %w", b.name, err)
	}
	if len(drift) > 0 {
		return fmt.Errorf("component %s dependency drift: package.json and pnpm-lock.yaml diverge for %s; run scenario-dependency-analyzer deps resync --scenario %s --surface %s", b.name, strings.Join(drift, ", "), b.item.Slug, b.name)
	}
	return nil
}

func (nodeProvider) sharedSources(_ context.Context, b buildRequest, c *sharedRootCollector) error {
	if !b.spec.FollowsWorkspaceFileDeps {
		return nil
	}
	if err := c.addFileDependencies(b.name, filepath.Join(b.dir, "package.json"), map[string]struct{}{}); err != nil {
		return err
	}
	return c.addConfigReferences(b.name, b.dir)
}
