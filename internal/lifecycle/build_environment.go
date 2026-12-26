package lifecycle

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vrooli/vrooli/internal/ports"
	"github.com/vrooli/vrooli/internal/scenario"
)

// ResolveCompilerBuildEnvironment expands only compiler inputs needed to
// resolve source and freshness closures. Runtime authentication bindings are
// deliberately excluded: compilation must not depend on serving credentials.
// It is safe for read-only callers: it does not allocate or claim ports. A
// dynamic port placeholder that affects a compiler variable fails closed
// unless the caller resolves it from an authoritative runtime view.
func ResolveCompilerBuildEnvironment(ctx context.Context, repoRoot, home string, item scenario.Scenario) (map[string]string, error) {
	manager, err := ports.NewManager(filepath.Clean(repoRoot), filepath.Clean(home))
	if err != nil {
		return nil, fmt.Errorf("create compiler environment resolver: %w", err)
	}
	runner := &Runner{Root: filepath.Clean(repoRoot), Home: filepath.Clean(home), Ports: manager}
	return runner.compilerBuildEnvironment(ctx, item)
}

// compilerBuildEnvironment returns the same expanded scenario environment used
// to construct component build invocations. Read-only freshness and source
// closure queries need it too: manifest values such as GOFLAGS can change the
// actual Go package graph.
func (r *Runner) compilerBuildEnvironment(ctx context.Context, item scenario.Scenario) (map[string]string, error) {
	environment, err := r.compilerBuildEnvironmentWithoutAllocation(ctx, item, nil)
	if err != nil {
		return nil, fmt.Errorf("resolve compiler environment for %s: %w", item.Slug, err)
	}
	return environment, nil
}

func (r *Runner) compilerBuildEnvironmentForRuntime(ctx context.Context, item scenario.Scenario, view registryRuntimeView) (map[string]string, error) {
	return r.compilerBuildEnvironmentWithoutAllocation(ctx, item, view.Ports)
}

func (r *Runner) compilerBuildEnvironmentWithoutAllocation(ctx context.Context, item scenario.Scenario, runtimePorts map[string]int) (map[string]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r.Ports == nil {
		if len(item.Manifest.Ports) == 0 && len(item.Manifest.Environment) == 0 {
			return map[string]string{}, nil
		}
		return nil, fmt.Errorf("lifecycle ports manager is unavailable")
	}
	base := item
	base.Manifest.Ports = nil
	base.Manifest.Environment = nil
	environment, err := r.Ports.BuildEnvironment(base, nil)
	if err != nil {
		return nil, err
	}
	env := environment.EnvVars
	for name, declared := range item.Manifest.Ports {
		if strings.TrimSpace(declared.EnvVar) == "" {
			continue
		}
		if value, ok := runtimePorts[name]; ok {
			env[declared.EnvVar] = fmt.Sprint(value)
		} else if declared.Port != nil {
			env[declared.EnvVar] = fmt.Sprint(*declared.Port)
		}
	}
	for key, value := range item.Manifest.Environment {
		if !goInvocationEnvironmentKey(strings.ToUpper(strings.TrimSpace(key))) {
			continue
		}
		expanded, err := ports.ExpandTemplate(value, env)
		if err != nil {
			return nil, fmt.Errorf("environment %s: %w", key, err)
		}
		env[key] = expanded
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return env, nil
}

func compilerBuildEnvironmentCacheKey(environment map[string]string) string {
	normalized := make(map[string]string, len(environment))
	for key, value := range environment {
		key = strings.ToUpper(strings.TrimSpace(key))
		if goInvocationEnvironmentKey(key) {
			normalized[key] = value
		}
	}
	keys := make([]string, 0, len(normalized))
	for key := range normalized {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	h := sha256.New()
	for _, key := range keys {
		value := normalized[key]
		if key == "GOFLAGS" {
			value = normalizeGoFlags(value)
		}
		fmt.Fprintf(h, "%s=%s\n", key, value)
	}
	return hex.EncodeToString(h.Sum(nil))
}
