package storage

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
)

// GoSettings is cmd/go's effective cache configuration for one process.
// Non-empty process environment values take precedence over the selected GOENV
// file, which takes precedence over the platform defaults.
type GoSettings struct {
	EnvFile        string
	Cache          string
	CacheFromEnv   bool
	Program        string
	ProgramFromEnv bool
}

// GoDirs supplies the per-user directories used by cmd/go. Callers inspecting
// another process can provide directories derived from that process's env.
type GoDirs struct {
	Config func() (string, error)
	Cache  func() (string, error)
}

// HostGoDirs uses the current platform's user config and cache directories.
func HostGoDirs() GoDirs { return GoDirs{Config: os.UserConfigDir, Cache: os.UserCacheDir} }

// ResolveGoSettings resolves GOCACHE and GOCACHEPROG with cmd/go precedence.
// The supplied lookup and directories also let Linux process auditing resolve
// settings from a captured process environment without changing ownership.
func ResolveGoSettings(lookup func(string) string, dirs GoDirs) GoSettings {
	var settings GoSettings
	switch file := lookup("GOENV"); {
	case file == "off":
	case file != "":
		settings.EnvFile = file
	default:
		if dirs.Config != nil {
			if dir, err := dirs.Config(); err == nil && dir != "" {
				settings.EnvFile = filepath.Join(dir, "go", "env")
			}
		}
	}
	file := readGoEnvFile(settings.EnvFile)
	if value := lookup("GOCACHE"); value != "" {
		settings.Cache, settings.CacheFromEnv = value, true
	} else if value := file["GOCACHE"]; value != "" {
		settings.Cache = value
	} else if dirs.Cache != nil {
		if dir, err := dirs.Cache(); err == nil && dir != "" {
			settings.Cache = filepath.Join(dir, "go-build")
		}
	}
	if settings.Cache == "" {
		settings.Cache = "off"
	}
	if value := lookup("GOCACHEPROG"); value != "" {
		settings.Program, settings.ProgramFromEnv = value, true
	} else {
		settings.Program = file["GOCACHEPROG"]
	}
	return settings
}

// HostGoCache resolves the cache used by Go commands started with this
// process's environment and platform user directories.
func HostGoCache() (string, error) {
	settings := ResolveGoSettings(os.Getenv, HostGoDirs())
	return ValidateGoCache(settings.Cache)
}

// ValidateGoCache rejects disabled, unresolved, relative, and unusable cache
// roots before a caller uses one as a governed storage root.
func ValidateGoCache(cache string) (string, error) {
	if cache == "" || cache == "off" || !filepath.IsAbs(cache) || bytes.ContainsAny([]byte(cache), "$") {
		return "", errors.New("Go build cache is disabled or does not resolve to an absolute path")
	}
	cache = filepath.Clean(cache)
	info, err := os.Stat(cache)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("Go build cache path is not a directory")
	}
	return cache, nil
}

func readGoEnvFile(path string) map[string]string {
	values := map[string]string{}
	if path == "" {
		return values
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return values
	}
	for len(data) > 0 {
		line := data
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			line, data = data[:i], data[i+1:]
		} else {
			data = nil
		}
		if len(line) == 0 {
			continue
		}
		i := bytes.IndexByte(line, '=')
		if i < 0 || line[0] < 'A' || 'Z' < line[0] {
			continue
		}
		values[string(line[:i])] = string(line[i+1:])
	}
	return values
}
