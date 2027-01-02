// Package settings resolves the Device Control scenario configuration for
// the browser supervisor and verification workers.
package settings

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/vrooli/scenarioconfig-go"
)

// Load returns the schema-checked defaults and overrides for this scenario.
// Desktop bundles use their compiled defaults without reading a checkout.
func Load() (map[string]any, error) {
	if os.Getenv("VROOLI_RUNTIME_RELEASE_ID") != "" {
		// Lifecycle source variables still point to the checkout. The
		// captured API reads only the settings in its verified release.
		exe, err := os.Executable()
		if err != nil {
			return nil, err
		}
		return loadRetained(filepath.Join(filepath.Dir(filepath.Dir(exe)), "settings"))
	}
	if os.Getenv("VROOLI_DESKTOP_MODE") == "true" {
		// Packaged builds use the supervisor defaults and explicit bundle
		// paths. No mutable checkout configuration is needed.
		return nil, nil
	}
	scenarioRoot, err := scenarioRootDir()
	if err != nil {
		return nil, err
	}
	return scenarioconfig.Load(
		filepath.Join(scenarioRoot, ".vrooli", "config.json"),
		filepath.Join(scenarioRoot, ".vrooli", "config.schema.json"),
	)
}

func loadRetained(dir string) (map[string]any, error) {
	config, schema := filepath.Join(dir, "config.json"), filepath.Join(dir, "config.schema.json")
	// The shared loader allows config.json to be absent in development.
	// In a retained release its values include mandatory deployment policy.
	for _, path := range []string{dir, config, schema} {
		fi, err := os.Lstat(path)
		if err != nil {
			return nil, err
		}
		if (path == dir && !fi.IsDir()) || (path != dir && !fi.Mode().IsRegular()) {
			return nil, fmt.Errorf("invalid retained settings path %s", path)
		}
	}
	return scenarioconfig.Load(config, schema)
}

// scenarioRootDir resolves the scenario checkout directory. The lifecycle
// exports VROOLI_SCENARIO_DIR (and VROOLI_ROOT) to the api process; the
// runtime.Caller fallback only works for non-trimpath builds, because
// -trimpath rewrites source paths to module paths.
func scenarioRootDir() (string, error) {
	if dir := strings.TrimSpace(os.Getenv("VROOLI_SCENARIO_DIR")); dir != "" {
		return filepath.Clean(dir), nil
	}
	if root := strings.TrimSpace(os.Getenv("VROOLI_ROOT")); root != "" {
		return filepath.Join(root, "scenarios", "device-control"), nil
	}
	_, source, _, ok := runtime.Caller(0)
	if !ok || !filepath.IsAbs(source) {
		return "", fmt.Errorf("locate device-control scenario root: set VROOLI_SCENARIO_DIR")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(source), "../../..")), nil
}
