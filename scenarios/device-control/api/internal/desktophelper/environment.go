package desktophelper

import (
	"context"
	"os"
	"path/filepath"

	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/environment"
)

const (
	OwnerEnv  = "DEVICE_CONTROL_DESKTOP_OWNER_CONFIG"
	HelperEnv = "DEVICE_CONTROL_DESKTOP_HELPER_CONFIG"
)

type desktopEnvironment struct {
	environment.Reader
	owner, helper string
}

func (e desktopEnvironment) LookupEnv(key string) (string, bool) {
	switch key {
	case OwnerEnv:
		return e.owner, e.owner != ""
	case HelperEnv:
		return e.helper, e.helper != ""
	}
	return e.Reader.LookupEnv(key)
}

// RuntimeOwnerDirectory identifies the live Linux login shared by Studio,
// Portal and the lifecycle sidecar. A read must never create that directory.
// Explicit configurations, other variants and standalone bundles are separate.
func RuntimeOwnerDirectory(env environment.Reader) string {
	if environment.Value(env, OwnerEnv) != "" || environment.Value(env, HelperEnv) != "" || environment.Value(env, "VROOLI_DESKTOP_MODE") == "true" {
		return ""
	}
	if variant := environment.Value(env, cliutil.EnvInstanceVariant); variant != "" && variant != cliutil.DefaultVariant {
		return ""
	}
	root := environment.Value(env, "XDG_RUNTIME_DIR")
	if !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return ""
	}
	if _, err := os.Lstat(root); err != nil || privateDirectory(root) != nil {
		return ""
	}
	return filepath.Join(root, "vrooli-desktop-owner")
}

// WithRuntimeOwner selects an existing protected pair as a unit. Reading a
// configuration grants no access to the current screen.
func WithRuntimeOwner(env environment.Reader) environment.Reader {
	owner, helper := environment.Value(env, OwnerEnv), environment.Value(env, HelperEnv)
	if environment.Value(env, "VROOLI_DESKTOP_MODE") == "true" {
		return desktopEnvironment{Reader: env}
	}
	if owner != "" {
		cfg, err := LoadOwnerBootstrap(owner)
		if err != nil || helper != "" && helper != cfg.HelperConfigPath {
			return desktopEnvironment{Reader: env}
		}
		return desktopEnvironment{env, owner, cfg.HelperConfigPath}
	}
	if helper != "" {
		if _, err := LoadConfig(helper); err != nil {
			return desktopEnvironment{Reader: env}
		}
		return env
	}
	path := RuntimeOwnerDirectory(env)
	if path == "" {
		return env
	}
	if _, err := os.Lstat(path); err != nil || privateDirectory(path) != nil {
		return env
	}
	cfg, err := LoadOwnerBootstrap(filepath.Join(path, "owner.json"))
	if err != nil || cfg.HelperConfigPath != filepath.Join(path, "helper.json") {
		return env
	}
	return desktopEnvironment{env, filepath.Join(path, "owner.json"), cfg.HelperConfigPath}
}

// WaitForOwner lets the optional sidecar sleep until the first enrollment.
// A filesystem notification is only a hint. The same checks used in the API
// must pass again before the helper reads a protected configuration.
func WaitForOwner(ctx context.Context, env environment.Reader) (environment.Reader, error) {
	selected := WithRuntimeOwner(env)
	if environment.Value(selected, HelperEnv) != "" {
		return selected, nil
	}
	dir := RuntimeOwnerDirectory(env)
	if dir == "" {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return waitForEnrollment(ctx, dir, env)
}
