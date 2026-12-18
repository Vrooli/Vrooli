package capabilityregistry

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// URLResolver maps a dependency slug to its runtime API base URL.
type URLResolver func(context.Context, string) (string, error)

// ResourceStatusChecker reports unknown unless the deployment provides a
// resource endpoint resolver. Resource installation cannot be inferred from
// a local CLI command inside an application container.
type ResourceStatusChecker struct {
	Resource string
	Resolve  URLResolver
	Client   *http.Client
}

func (c ResourceStatusChecker) Check(ctx context.Context) (Status, string) {
	resource := strings.TrimSpace(c.Resource)
	if resource == "" || c.Resolve == nil {
		return StatusUnknown, "resource URL resolver is not configured"
	}
	return ScenarioStatusChecker{Scenario: resource, Resolve: c.Resolve, Client: c.Client}.Check(ctx)
}

// FindServiceManifest uses the canonical scenario directory supplied by the
// lifecycle owner for retained releases. Source and standalone launches locate
// their manifest by walking up from the working directory.
func FindServiceManifest() (string, error) {
	if os.Getenv("VROOLI_RUNTIME_RELEASE_ID") != "" {
		source := os.Getenv("SCENARIO_PATH")
		if !filepath.IsAbs(source) {
			return "", fmt.Errorf("retained capability registry requires an absolute SCENARIO_PATH")
		}
		path := filepath.Join(source, ".vrooli", "service.json")
		info, err := os.Stat(path)
		if err != nil {
			return "", fmt.Errorf("find retained scenario service manifest: %w", err)
		}
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("retained scenario service manifest %s is not a file", path)
		}
		return path, nil
	}
	wd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("get working directory: %w", err)
	}
	for dir := wd; ; dir = filepath.Dir(dir) {
		candidate := filepath.Join(dir, ".vrooli", "service.json")
		if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
			return candidate, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
	}
	return "", fmt.Errorf(".vrooli/service.json not found above %s", wd)
}
