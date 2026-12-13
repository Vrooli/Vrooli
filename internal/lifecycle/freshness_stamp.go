package lifecycle

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/internal/scenario"
)

func (r *Runner) stampComponentFreshnessWithDeps(item scenario.Scenario, name string, component scenario.Component, deps hostProbeDeps) error {
	return r.stampComponentFreshnessWithBuildEnv(item, name, component, deps, nil)
}

func (r *Runner) stampComponentFreshnessWithBuildEnv(item scenario.Scenario, name string, component scenario.Component, deps hostProbeDeps, buildEnv map[string]string) error {
	artifacts, err := componentFreshnessArtifactsForItemWithBuildEnv(context.Background(), r.Root, item, name, component, deps, buildEnv)
	if err != nil {
		return fmt.Errorf("component %s freshness stamp spec: %w", name, err)
	}
	for _, artifact := range artifacts {
		if _, statErr := deps.stat(artifact.ArtifactPath); statErr != nil {
			return fmt.Errorf("component %s freshness stamp artifact %s: %w", name, artifact.ArtifactPath, statErr)
		}
		if err := r.stampArtifactFreshness(artifact); err != nil {
			return fmt.Errorf("component %s freshness stamp artifact %s: %w", name, artifact.ArtifactPath, err)
		}
	}
	return nil
}

// binariesFreshnessArtifacts builds the freshness contract for a "binaries"
// setup check. Inputs are expressed relative to the repo root so the module
// directory and any local replace dirs share one collision-free namespace; the
// repo-root replace (`=> ../../..`) is deliberately excluded so an edit to an
// unrelated scenario never marks this artifact stale. _test.go files and the
// recorded manifest itself are excluded from the input set.
func binariesFreshnessArtifacts(appRoot, repoRoot string, check scenario.ConditionCheck, deps hostProbeDeps) ([]artifactFreshness, error) {
	return binariesFreshnessArtifactsContext(context.Background(), appRoot, repoRoot, check, deps)
}

func binariesFreshnessArtifactsContext(ctx context.Context, appRoot, repoRoot string, check scenario.ConditionCheck, deps hostProbeDeps) ([]artifactFreshness, error) {
	root := repoRoot
	if strings.TrimSpace(root) == "" {
		root = appRoot
	}

	out := make([]artifactFreshness, 0, len(check.Targets))
	for _, target := range check.Targets {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		artifact := resolveCheckPath(appRoot, target)
		binaryDir := filepath.Dir(artifact)
		invocation, err := legacyGoBuildInvocation(root, binaryDir, artifact)
		if err != nil {
			return nil, err
		}
		projection, err := goListFreshnessProjectionForInvocationContext(ctx, invocation, root, deps)
		if err != nil {
			return nil, fmt.Errorf("legacy Go closure unavailable for %s: %w", target, err)
		}

		// The canonical builder is the sole build-command authority. Freshness
		// keys therefore follow the same declared command that setup executes.
		keyInputs := goBuildKeyInputs(deps, strings.Join(invocation.BuildArgv, " "))
		keyInputs["go_invocation"] = goBuildInvocationFingerprint(invocation, deps)
		keyInputs["go_compiler_closure"] = projection.ClosureFingerprint
		keyInputs["go_compiler_authority"] = projection.AuthorityFingerprint

		out = append(out, artifactFreshness{
			Target:       target,
			ArtifactPath: artifact,
			ManifestPath: cliutil.FreshnessManifestPath(artifact),
			CheckType:    "binaries",
			KeyInputs:    keyInputs,
			Spec: cliutil.FreshnessSpec{
				SourceRoot:      binaryDir,
				ContextRoot:     root,
				Inputs:          projection.RepositoryFiles,
				SkipFiles:       []string{filepath.Base(artifact)},
				SkipSuffixes:    []string{cliutil.FreshnessManifestSuffix},
				CaseInsensitive: deps.volumeCaseInsensitive(artifact),
			},
		})
	}
	return out, nil
}
