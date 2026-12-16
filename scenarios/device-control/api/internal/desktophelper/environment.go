package desktophelper

import (
	"device-control/internal/environment"
	"os"
	"path/filepath"
)

type desktopEnvironment struct {
	environment.Reader
	path string
}

func (e desktopEnvironment) LookupEnv(key string) (string, bool) {
	switch key {
	case "DEVICE_CONTROL_DESKTOP_OWNER_CONFIG":
		return filepath.Join(e.path, "owner.json"), true
	case "DEVICE_CONTROL_DESKTOP_HELPER_CONFIG":
		return filepath.Join(e.path, "helper.json"), true
	}
	return e.Reader.LookupEnv(key)
}

// Portal and both managed processes share one private per-login directory.
// Never combine an explicit deployment with files from another deployment.
func WithRuntimeOwner(env environment.Reader) environment.Reader {
	if environment.Value(env, "DEVICE_CONTROL_DESKTOP_OWNER_CONFIG") != "" || environment.Value(env, "DEVICE_CONTROL_DESKTOP_HELPER_CONFIG") != "" {
		return env
	}
	runtimeDir := environment.Value(env, "XDG_RUNTIME_DIR")
	if !filepath.IsAbs(runtimeDir) {
		return env
	}
	path := filepath.Join(runtimeDir, "vrooli-desktop-owner")
	if _, err := os.Lstat(path); err != nil || privateDirectory(runtimeDir) != nil || privateDirectory(path) != nil {
		return env
	}
	cfg, err := LoadOwnerBootstrap(filepath.Join(path, "owner.json"))
	if err != nil || cfg.HelperConfigPath != filepath.Join(path, "helper.json") {
		return env
	}
	return desktopEnvironment{env, path}
}
