package lifecycle

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/vrooli/vrooli/internal/scenario"
)

//nolint:gocyclo // lifecycle conditions combine independent dependency and process predicates.
func stepConditionsMetWithDeps(item scenario.Scenario, condition *scenario.Condition, env map[string]string, deps hostProbeDeps) (bool, string, error) {
	if condition == nil {
		return true, "", nil
	}

	checkPath := func(target string) string {
		if strings.HasPrefix(target, "~") {
			if home, err := deps.userHomeDir(); err == nil {
				target = filepath.Join(home, strings.TrimPrefix(target, "~"))
			}
		}
		if filepath.IsAbs(target) {
			return filepath.Clean(target)
		}
		return filepath.Join(item.Path, filepath.FromSlash(target))
	}

	if condition.FileExists != "" {
		if _, err := deps.stat(checkPath(condition.FileExists)); err != nil {
			return false, fmt.Sprintf("required file %q is missing", condition.FileExists), nil
		}
	}
	if fileNotExists := condition.FileNotExists; fileNotExists != "" {
		if _, err := deps.stat(checkPath(fileNotExists)); err == nil {
			return false, fmt.Sprintf("file %q must not exist", fileNotExists), nil
		}
	}
	if condition.DirectoryExists != "" {
		info, err := deps.stat(checkPath(condition.DirectoryExists))
		if err != nil || !info.IsDir() {
			return false, fmt.Sprintf("required directory %q is missing", condition.DirectoryExists), nil
		}
	}
	if condition.ResourceEnabled != "" {
		dep, ok := item.Manifest.Dependencies.Resources[condition.ResourceEnabled]
		if !ok || !dep.Enabled {
			return false, fmt.Sprintf("resource %q is disabled", condition.ResourceEnabled), nil
		}
	}
	if jsonSpec := condition.JSONPathExists; jsonSpec != "" {
		ok, err := jsonPathExistsWithDeps(checkPath(strings.SplitN(jsonSpec, ":", lifecycleParameterA)[0]), jsonSpec, deps)
		if err != nil {
			return false, "", err
		}
		if !ok {
			return false, fmt.Sprintf("JSON path %q was not found", jsonSpec), nil
		}
	}
	if command := condition.CommandExists; command != "" {
		if _, err := deps.lookPath(command); err != nil {
			return false, fmt.Sprintf("command %q is unavailable", command), nil
		}
	}
	if binary := condition.BinaryExists; binary != "" {
		if _, err := deps.lookPath(binary); err != nil {
			return false, fmt.Sprintf("command %q is unavailable", binary), nil
		}
	}
	if key := condition.EnvVarSet; key != "" {
		if strings.TrimSpace(env[key]) == "" && strings.TrimSpace(deps.getenv(key)) == "" {
			return false, fmt.Sprintf("environment variable %q is not set", key), nil
		}
	}
	if key := condition.EnvSet; key != "" {
		if strings.TrimSpace(env[key]) == "" && (item.RetainedReleaseID != "" || strings.TrimSpace(deps.getenv(key)) == "") {
			return false, fmt.Sprintf("environment variable %q is not set", key), nil
		}
	}
	if key := condition.EnvNotSet; key != "" {
		if strings.TrimSpace(env[key]) != "" || strings.TrimSpace(deps.getenv(key)) != "" {
			return false, fmt.Sprintf("environment variable %q is set", key), nil
		}
	}
	if always := condition.Always; always != "" {
		lower := strings.ToLower(strings.TrimSpace(always))
		if lower == "false" || lower == "0" {
			return false, "step disabled by always=false", nil
		}
	}

	return true, "", nil
}
