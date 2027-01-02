package lifecycle

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"strings"

	"github.com/vrooli/cli-core/cliutil"
)

func (b buildRequest) artifacts(ctx context.Context, p buildProvider, targets []componentBuildTarget) ([]artifactFreshness, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	spec, deps, buildDir, repoRoot, appRoot := b.spec, b.deps, b.dir, b.root, b.item.SourcePath()
	keys := p.keys(spec, deps)
	if spec.FollowsWorkspaceFileDeps {
		for key, value := range sharedPackageFreshnessKeyInputs(repoRoot, buildDir, &deps) {
			keys[key] = value
		}
	}

	artifacts := make([]artifactFreshness, 0, len(targets))
	for _, target := range targets {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		facts, err := p.inputs(ctx, b, target)
		if err != nil {
			return nil, fmt.Errorf("target %s freshness inputs: %w", target.Entry, err)
		}
		if facts.contextRoot == "" {
			facts.contextRoot = repoRoot
		}
		targetKeys := componentBuildKeyInputs(keys, target.Tags)
		if len(facts.keys) > 0 {
			if targetKeys == nil {
				targetKeys = make(map[string]string, len(facts.keys))
			}
			maps.Copy(targetKeys, facts.keys)
		}
		targetName, err := filepath.Rel(appRoot, target.Output)
		if err != nil {
			return nil, err
		}
		targetName = filepath.ToSlash(targetName)
		skipSuffixes := append([]string(nil), spec.SkipSuffixes...)
		skipSuffixes = append(skipSuffixes, cliutil.FreshnessManifestSuffix)
		artifacts = append(artifacts, artifactFreshness{
			Target:       targetName,
			ArtifactPath: target.Output,
			ManifestPath: cliutil.FreshnessManifestPath(target.Output),
			CheckType:    b.component.Build.Kind,
			KeyInputs:    targetKeys,
			Spec: cliutil.FreshnessSpec{
				SourceRoot:      buildDir,
				ContextRoot:     facts.contextRoot,
				Inputs:          facts.files,
				SkipFiles:       facts.skip,
				SkipSuffixes:    skipSuffixes,
				CaseInsensitive: deps.volumeCaseInsensitive(target.Output),
			},
		})
	}
	return artifacts, nil
}

func componentBuildKeyInputs(base map[string]string, tags []string) map[string]string {
	inputs := cloneStringMap(base)
	if len(tags) > 0 {
		if inputs == nil {
			inputs = make(map[string]string, 1)
		}
		inputs["component_build_tags"] = strings.Join(tags, ",")
	}
	return inputs
}

func (commandProvider) inputs(ctx context.Context, b buildRequest, _ componentBuildTarget) (targetInputs, error) {
	root, buildDir, spec, deps := b.root, b.dir, b.spec, b.deps
	inputs := make([]string, 0, len(spec.Inputs))
	for _, pattern := range spec.Inputs {
		pattern = strings.TrimSpace(pattern)
		if pattern == "" {
			continue
		}
		pattern = strings.ReplaceAll(pattern, "{src}", filepath.ToSlash(filepath.Join(buildDir, "src")))
		pattern = strings.ReplaceAll(pattern, "{dir}", filepath.ToSlash(buildDir))
		if !filepath.IsAbs(pattern) {
			pattern = filepath.ToSlash(filepath.Join(buildDir, filepath.FromSlash(pattern)))
		}
		inputs = append(inputs, relUnder(root, pattern))
	}
	if len(inputs) == 0 {
		inputs = []string{relUnder(root, buildDir)}
	}
	if spec.FollowsWorkspaceFileDeps {
		sourceDir := filepath.Join(buildDir, "src")
		if dependencySpecs, err := fileDependenciesWithDeps(filepath.Join(buildDir, "package.json"), deps); err == nil {
			for _, dependency := range dependencySpecs {
				resolved := resolveCheckPath(buildDir, strings.TrimPrefix(dependency.Spec, "file:"))
				dependencyInputs, dependencyErr := uiFileDependencyFreshnessInputsContext(ctx, root, sourceDir, dependency.Name, resolved, deps)
				if dependencyErr != nil {
					return targetInputs{}, dependencyErr
				}
				inputs = append(inputs, dependencyInputs...)
			}
		}
	}
	return targetInputs{files: inputs}, nil
}
