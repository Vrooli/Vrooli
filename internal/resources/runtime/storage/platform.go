package storage

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/vrooli/vrooli/internal/hostreqspec"
)

const (
	envStorageRoot    = "VROOLI_RESOURCE_STORAGE_ROOT"
	envConfigRoot     = "VROOLI_RESOURCE_CONFIG_ROOT"
	envDataRoot       = "VROOLI_RESOURCE_DATA_ROOT"
	envCredentialRoot = "VROOLI_RESOURCE_CREDENTIAL_ROOT"
	envCacheRoot      = "VROOLI_RESOURCE_CACHE_ROOT"
	envLogsRoot       = "VROOLI_RESOURCE_LOGS_ROOT"
	envStateRoot      = "VROOLI_RESOURCE_STATE_ROOT"
)

type classRoots struct {
	config      string
	data        string
	credentials string
	cache       string
	logs        string
	state       string
}

func rootsUnder(base string) classRoots {
	return classRoots{
		config:      filepath.Join(base, string(ClassConfig)),
		data:        filepath.Join(base, string(ClassData)),
		credentials: filepath.Join(base, string(ClassCredential)),
		cache:       filepath.Join(base, string(ClassCache)),
		logs:        filepath.Join(base, string(ClassLogs)),
		state:       filepath.Join(base, string(ClassState)),
	}
}

type env struct {
	get           func(string) string
	os            string
	userHomeDir   func() (string, error)
	userConfigDir func() (string, error)
	userCacheDir  func() (string, error)
}

func newEnv(cfg ResolverConfig) env {
	get := cfg.EnvGet
	if get == nil {
		get = os.Getenv
	}
	osName := cfg.RuntimeOS
	if osName == "" {
		osName = runtime.GOOS
	}
	home := cfg.UserHomeDir
	if home == nil {
		home = os.UserHomeDir
	}
	configDir := cfg.UserConfigDir
	if configDir == nil {
		configDir = os.UserConfigDir
	}
	cacheDir := cfg.UserCacheDir
	if cacheDir == nil {
		cacheDir = os.UserCacheDir
	}
	return env{get: get, os: osName, userHomeDir: home, userConfigDir: configDir, userCacheDir: cacheDir}
}

func resolveClassRoots(profile Profile, e env, rootOverride string) (classRoots, error) {
	if rootOverride != "" {
		rootOverride = strings.TrimSpace(rootOverride)
		if !filepath.IsAbs(rootOverride) {
			return classRoots{}, &Error{Kind: ErrInvalidInput, Message: "root override must be absolute", Details: rootOverride}
		}
		return rootsUnder(rootOverride), nil
	}

	if global := strings.TrimSpace(e.get(envStorageRoot)); global != "" {
		if !filepath.IsAbs(global) {
			return classRoots{}, &Error{Kind: ErrInvalidInput, Message: envStorageRoot + " must be absolute", Details: global}
		}
		return rootsUnder(global), nil
	}

	roots, err := defaultClassRoots(profile, e)
	if err != nil {
		return classRoots{}, err
	}

	for _, override := range []struct {
		name string
		root *string
	}{
		{envConfigRoot, &roots.config},
		{envDataRoot, &roots.data},
		{envCredentialRoot, &roots.credentials},
		{envCacheRoot, &roots.cache},
		{envLogsRoot, &roots.logs},
		{envStateRoot, &roots.state},
	} {
		value := strings.TrimSpace(e.get(override.name))
		if value == "" {
			continue
		}
		if !filepath.IsAbs(value) {
			return classRoots{}, &Error{Kind: ErrInvalidInput, Message: override.name + " must be absolute", Details: value}
		}
		*override.root = value
	}
	if err := refusePersonsStorage(e.os, roots); err != nil {
		return classRoots{}, err
	}

	if strings.TrimSpace(e.get(envCredentialRoot)) == "" {
		roots.credentials = filepath.Join(roots.data, "vrooli", "credentials")
	}
	return roots, nil
}

func defaultClassRoots(profile Profile, e env) (classRoots, error) {
	switch profile {
	case "", ProfileAuto, ProfileDesktop, ProfileMobile:
		return defaultUserClassRoots(e)
	case ProfileVPS:
		return classRoots{
			config:      "/etc",
			data:        "/var/lib",
			credentials: "/var/lib/vrooli-credentials",
			cache:       "/var/cache",
			logs:        "/var/log",
			state:       "/var/lib/vrooli-resource-state",
		}, nil
	default:
		return classRoots{}, &Error{Kind: ErrInvalidInput, Message: "unknown storage profile", Details: string(profile)}
	}
}

func defaultUserClassRoots(e env) (classRoots, error) {
	configDir, err := e.userConfigDir()
	if err != nil {
		return classRoots{}, &Error{Kind: ErrResolve, Message: "resolve user config dir", Err: err}
	}
	cacheDir, err := e.userCacheDir()
	if err != nil {
		return classRoots{}, &Error{Kind: ErrResolve, Message: "resolve user cache dir", Err: err}
	}
	homeDir, err := e.userHomeDir()
	if err != nil {
		return classRoots{}, &Error{Kind: ErrResolve, Message: "resolve user home dir", Err: err}
	}

	switch e.os {
	case string(hostreqspec.PlatformWindows):
		localAppData := strings.TrimSpace(e.get("LOCALAPPDATA"))
		if localAppData == "" {
			localAppData = filepath.Join(homeDir, "AppData", "Local")
		}
		return classRoots{
			config: configDir,
			data:   configDir,
			cache:  cacheDir,
			logs:   filepath.Join(localAppData, "Logs"),
			state:  filepath.Join(localAppData, "State"),
		}, nil
	case string(hostreqspec.PlatformDarwin):
		library := filepath.Join(homeDir, "Library")
		return classRoots{
			config: filepath.Join(library, "Application Support"),
			data:   filepath.Join(library, "Application Support"),
			cache:  filepath.Join(library, "Caches"),
			logs:   filepath.Join(library, "Logs"),
			state:  filepath.Join(library, "Application Support", "State"),
		}, nil
	default:
		dataHome := strings.TrimSpace(e.get("XDG_DATA_HOME"))
		if dataHome == "" {
			dataHome = filepath.Join(homeDir, ".local", "share")
		}
		stateHome := strings.TrimSpace(e.get("XDG_STATE_HOME"))
		if stateHome == "" {
			stateHome = filepath.Join(homeDir, ".local", "state")
		}
		return classRoots{
			config: configDir,
			data:   dataHome,
			cache:  cacheDir,
			logs:   filepath.Join(stateHome, "logs"),
			state:  stateHome,
		}, nil
	}
}
