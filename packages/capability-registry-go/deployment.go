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

// FindServiceManifest uses the deployment's read-only manifest. Only an
// ordinary source launch may walk up the current working directory.
func FindServiceManifest() (string, error) {
	if os.Getenv("VROOLI_RUNTIME_RELEASE_ID") != "" {
		return installedManifest(os.Getenv("SCENARIO_PATH"))
	}
	if os.Getenv("VROOLI_DESKTOP_MODE") == "true" {
		root, owner := os.Getenv("VROOLI_RESOURCE_ROOT"), os.Getenv("VROOLI_SCENARIO")
		if !filepath.IsAbs(root) || !filepath.IsLocal(owner) || owner == "." || strings.ContainsAny(owner, `/\:`) {
			return "", fmt.Errorf("desktop capability registry requires an absolute catalog and scenario identity")
		}
		return installedManifest(filepath.Join(root, "scenarios", owner))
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

func installedManifest(root string) (string, error) {
	if !filepath.IsAbs(root) {
		return "", fmt.Errorf("installed capability registry requires an absolute scenario directory")
	}
	path := filepath.Join(root, ".vrooli", "service.json")
	info, err := os.Lstat(path)
	if err != nil {
		return "", fmt.Errorf("find installed scenario service manifest: %w", err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("installed scenario service manifest %s is not a regular file", path)
	}
	return path, nil
}
