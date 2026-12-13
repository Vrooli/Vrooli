package resources

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/vrooli/internal/artifactlock"
	"github.com/vrooli/vrooli/internal/buildinfo"
	resourceenv "github.com/vrooli/vrooli/internal/resources/env"
	runtimestorage "github.com/vrooli/vrooli/internal/resources/runtime/storage"
	"github.com/vrooli/vrooli/internal/values"
)

func resourceEnv(root, home string) []string {
	env := os.Environ()
	env = values.SetEnv(env, buildinfo.SourceRootFallbackEnvVar, root)
	if strings.TrimSpace(home) != "" {
		env = values.SetEnv(env, "HOME", home)
	}
	return env
}

func resourceEnvForManifest(root, home string, manifest ResourceManifest) ([]string, error) {
	env := resourceEnvForResource(root, home, manifest.Name)
	report, err := resourceenv.ResolveResource(root, home, manifest.Name, resourceenv.ResolveOptions{})
	if err != nil {
		return nil, err
	}
	for key, value := range report.Values {
		env = values.SetEnv(env, key, value)
	}
	return env, nil
}

// StoragePaths resolves one resource through the shared runtime storage
// resolver. Resource-specific owners use this when they need multiple class
// roots so their path decisions stay aligned with resource CLI environment
// injection and storage inventory.
func (c *Controller) StoragePaths(resource string) (runtimestorage.Paths, error) {
	if c == nil {
		return runtimestorage.Paths{}, fmt.Errorf("resource storage paths require a controller")
	}
	return resourceStoragePaths(resource)
}

func resourceEnvForResource(root, home, resourceName string) []string {
	env := resourceEnv(root, home)
	resourceName = strings.TrimSpace(resourceName)
	if resourceName == "" {
		return env
	}
	paths, err := resourceStoragePaths(resourceName)
	if err != nil {
		return env
	}
	env = values.SetEnv(env, "RESOURCE_ROOT", filepath.Join(root, "resources", resourceName))
	env = values.SetEnv(env, "RESOURCE_CONFIG_DIR", paths.ConfigDir)
	env = values.SetEnv(env, "RESOURCE_DATA_DIR", paths.DataDir)
	env = values.SetEnv(env, "RESOURCE_CREDENTIAL_DIR", paths.CredentialDir)
	env = values.SetEnv(env, "RESOURCE_CACHE_DIR", paths.CacheDir)
	env = values.SetEnv(env, "RESOURCE_LOGS_DIR", paths.LogsDir)
	env = values.SetEnv(env, "RESOURCE_STATE_DIR", paths.StateDir)
	if lockPath, err := artifactlock.LockPath("resource-data:" + resourceName); err == nil {
		env = values.SetEnv(env, "RESOURCE_DATA_LOCK_PATH", lockPath)
	}
	return env
}

func ensureObject(parent map[string]any, key string) map[string]any {
	if current, ok := parent[key]; ok {
		if typed, typedOK := current.(map[string]any); typedOK {
			return typed
		}
	}
	created := map[string]any{}
	parent[key] = created
	return created
}
